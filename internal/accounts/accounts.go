// Package accounts stores accounts, their passwords and their characters.
package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/atrinik/server/internal/privatedir"
	"github.com/atrinik/server/internal/session"
	"github.com/ncruces/go-sqlite3"
	_ "github.com/ncruces/go-sqlite3/driver" // the database/sql driver "sqlite3"
)

const (
	// MinimumPasswordCharacters applies to new passwords.
	MinimumPasswordCharacters = 8
	maximumPasswordBytes      = 256

	schemaVersion = 1
	applicationID = 0x4154524b // "ATRK"
)

var (
	// ErrDenied means that the name or the password is wrong.
	ErrDenied = errors.New("name or password is wrong")
	// ErrBusy means that too many passwords are being checked.
	ErrBusy = errors.New("too many passwords are being checked")
	// ErrName means that a new account cannot have this name.
	ErrName = errors.New("a name has 1 to 32 letters, digits, spaces, hyphens, underscores or apostrophes, and starts and ends with a letter or digit")
	// ErrNameTaken means that the name exists, perhaps in other case.
	ErrNameTaken = errors.New("the name is taken")
	// ErrPassword means that a new account cannot have this password.
	ErrPassword = fmt.Errorf("a password has at least %d characters and at most %d bytes", MinimumPasswordCharacters, maximumPasswordBytes)
)

var allowedName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9 '_-]{0,30}[A-Za-z0-9])?$`)

// NameKey is the same for all ways to write one name: case does not matter, and
// neither do spaces around it, which phones like to add.
func NameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// Store keeps the accounts in SQLite. Another process may use the same store.
type Store struct {
	database *sql.DB
	gate     *gate
}

// Open opens the store in the state directory and creates it if it is missing.
func Open(ctx context.Context, stateDirectory string) (*Store, error) {
	directory := filepath.Join(stateDirectory, "accounts")
	if err := privatedir.Ensure(directory); err != nil {
		return nil, fmt.Errorf("open accounts directory: %w", err)
	}
	path := filepath.Join(directory, "accounts.db")
	// The directory protects the files here; their own modes protect copies.
	// SQLite gives its log the mode of this file.
	empty, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open accounts: %w", err)
	}
	if err := empty.Close(); err != nil {
		return nil, fmt.Errorf("open accounts: %w", err)
	}
	file := url.URL{Path: filepath.ToSlash(path)}
	database, err := sql.Open("sqlite3", "file:"+file.EscapedPath()+
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(wal)&_pragma=synchronous(full)"+
		"&_pragma=foreign_keys(on)&_pragma=trusted_schema(off)&modeof="+strings.ReplaceAll(url.QueryEscape(path), "+", "%20"))
	if err != nil {
		return nil, fmt.Errorf("open accounts: %w", err)
	}
	database.SetMaxOpenConns(checksAtOnce)
	err = migrate(ctx, database)
	// SQLite does not wait when two programs create the same store at once.
	for started := time.Now(); errors.Is(err, sqlite3.BUSY) && time.Since(started) < longestWait; {
		time.Sleep(10 * time.Millisecond)
		err = migrate(ctx, database)
	}
	if err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("open accounts: %w", err)
	}
	return &Store{database: database, gate: newGate()}, nil
}

// Close closes the store. Call it when nothing uses it any more.
func (store *Store) Close() error { return store.database.Close() }

func migrate(ctx context.Context, database *sql.DB) error {
	transaction, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = transaction.Rollback() }()
	var version int
	if err := transaction.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case schemaVersion:
		return nil
	case 0:
	default:
		return fmt.Errorf("the accounts have version %d, and this server knows %d", version, schemaVersion)
	}
	for _, statement := range []string{
		`CREATE TABLE account (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			name_key TEXT NOT NULL UNIQUE,
			password TEXT NOT NULL,
			created_at INTEGER NOT NULL
		) STRICT`,
		`CREATE TABLE character (
			id INTEGER PRIMARY KEY,
			account_id INTEGER NOT NULL REFERENCES account (id),
			name TEXT NOT NULL,
			name_key TEXT NOT NULL UNIQUE,
			created_at INTEGER NOT NULL
		) STRICT`,
		`CREATE INDEX character_account ON character (account_id)`,
		fmt.Sprintf("PRAGMA application_id = %d", applicationID),
		fmt.Sprintf("PRAGMA user_version = %d", schemaVersion),
	} {
		if _, err := transaction.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return transaction.Commit()
}

// Add creates an account with one character of the same name.
func (store *Store) Add(ctx context.Context, name, password string) error {
	if !allowedName.MatchString(name) {
		return ErrName
	}
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < MinimumPasswordCharacters || len(password) > maximumPasswordBytes {
		return ErrPassword
	}
	hashed := hashPassword(password)
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("add account: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()
	key, now := NameKey(name), time.Now().Unix()
	var account int64
	err = transaction.QueryRowContext(ctx,
		"INSERT INTO account (name, name_key, password, created_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING RETURNING id",
		name, key, hashed, now).Scan(&account)
	if err == nil {
		err = transaction.QueryRowContext(ctx,
			"INSERT INTO character (account_id, name, name_key, created_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING RETURNING id",
			account, name, key, now).Scan(new(int64))
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNameTaken
	}
	if err != nil {
		return fmt.Errorf("add account: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("add account: %w", err)
	}
	return nil
}

// Authenticate returns the character of the account. A name that does not exist
// takes the same work as a wrong password. No error contains either.
func (store *Store) Authenticate(ctx context.Context, name, password string) (session.Character, error) {
	if err := store.gate.enter(ctx); err != nil {
		return 0, err
	}
	defer store.gate.leave()
	var character int64
	var stored string
	err := store.database.QueryRowContext(ctx,
		`SELECT account.password, character.id FROM account JOIN character ON character.account_id = account.id
		 WHERE account.name_key = ? ORDER BY character.id LIMIT 1`, NameKey(name)).Scan(&stored, &character)
	missing := errors.Is(err, sql.ErrNoRows)
	if missing {
		stored = decoy
	} else if err != nil {
		return 0, fmt.Errorf("read account: %w", err)
	}
	matches, err := checkPassword(stored, password)
	if err != nil {
		return 0, err
	}
	if missing || !matches {
		return 0, ErrDenied
	}
	return session.Character(character), nil
}
