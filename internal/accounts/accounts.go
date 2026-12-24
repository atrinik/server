// Package accounts stores accounts, their passwords and their characters.
package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/atrinik/server/internal/session"
)

const (
	// MinimumPasswordCharacters applies to new passwords.
	MinimumPasswordCharacters = 8
	maximumPasswordBytes      = 256
)

var (
	// ErrDenied means that the name or the password is wrong.
	ErrDenied = errors.New("name or password is wrong")
	// ErrBusy means that too many passwords are being checked.
	ErrBusy = errors.New("too many passwords are being checked")
	// ErrInvite means that an invite code is unknown, too old or used up.
	ErrInvite = errors.New("the invite code does not work")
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

// Store keeps the accounts and characters in SQLite. Another process may use the
// same store, but only one may play with it: see Lock.
type Store struct {
	database *sql.DB
	gate     *gate
	writing  chan struct{} // has room for one, so that others can read
	upgraded string
	// refused has words, in the form of wordsOf, that no character's name may
	// have in it.
	refused []string
}

// Close closes the store. Call it when nothing uses it any more.
func (store *Store) Close() error { return store.database.Close() }

// Upgraded returns the file with a copy of the store as it was, if opening it
// has changed it to a newer version.
func (store *Store) Upgraded() string { return store.upgraded }

// change runs statements that belong together. It takes the right to write at
// once, so that what it reads stays true until the end. Others of this program
// wait here and not with a connection, which those who only read would lack.
func (store *Store) change(ctx context.Context, act func(*sql.Tx) error) error {
	timer := time.NewTimer(longestWait)
	defer timer.Stop()
	select {
	case store.writing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errors.New("something else is being written for too long")
	}
	defer func() { <-store.writing }()
	transaction, err := store.database.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer func() { _ = transaction.Rollback() }()
	if err := act(transaction); err != nil {
		return err
	}
	return transaction.Commit()
}

func checkAccount(name, password string) error {
	if !allowedName.MatchString(name) {
		return ErrName
	}
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < MinimumPasswordCharacters || len(password) > maximumPasswordBytes {
		return ErrPassword
	}
	return nil
}

// Add creates an account without a character.
func (store *Store) Add(ctx context.Context, name, password string) error {
	if err := checkAccount(name, password); err != nil {
		return err
	}
	hashed := hashPassword(password)
	return wrap("add account", store.change(ctx, func(transaction *sql.Tx) error {
		_, err := insertAccount(ctx, transaction, name, hashed)
		return err
	}))
}

func insertAccount(ctx context.Context, transaction *sql.Tx, name, hashed string) (session.Account, error) {
	var account session.Account
	err := transaction.QueryRowContext(ctx,
		"INSERT INTO account (name, name_key, password, created_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING RETURNING id",
		name, NameKey(name), hashed, time.Now().Unix()).Scan(&account)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNameTaken
	}
	return account, err
}

// wrap says what failed, unless the error is one of this package, which says so
// itself.
func wrap(what string, err error) error {
	for _, own := range []error{nil, ErrInvite, ErrName, ErrNameTaken, ErrPassword, ErrBusy, ErrDenied, ErrTooMany, ErrNotNameless} {
		if errors.Is(err, own) {
			return err
		}
	}
	return fmt.Errorf("%s: %w", what, err)
}

// Register creates an account with an invite code. The caller has asked
// CheckInvite before. No error contains the code, the name or the password.
func (store *Store) Register(ctx context.Context, code, name, password string) (session.Account, error) {
	if !allowedName.MatchString(name) {
		return 0, ErrName
	}
	// The work for the password is only done for a name that is free.
	err := store.database.QueryRowContext(ctx, "SELECT 1 FROM account WHERE name_key = ?", NameKey(name)).Scan(new(int))
	if err == nil {
		return 0, ErrNameTaken
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, wrap("read account", err)
	}
	if err := checkAccount(name, password); err != nil {
		return 0, err
	}
	hashed, err := store.hash(ctx, password)
	if err != nil {
		return 0, err
	}
	var account session.Account
	err = store.change(ctx, func(transaction *sql.Tx) error {
		if account, err = insertAccount(ctx, transaction, name, hashed); err != nil {
			return err
		}
		return useInvite(ctx, transaction, code)
	})
	if err != nil {
		return 0, wrap("register", err)
	}
	return account, nil
}

func (store *Store) hash(ctx context.Context, password string) (string, error) {
	if err := store.gate.enter(ctx); err != nil {
		return "", err
	}
	defer store.gate.leave()
	return hashPassword(password), nil
}

// Authenticate returns the account. A name that does not exist takes the same
// work as a wrong password. No error contains either.
func (store *Store) Authenticate(ctx context.Context, name, password string) (session.Account, error) {
	if err := store.gate.enter(ctx); err != nil {
		return 0, err
	}
	defer store.gate.leave()
	var account session.Account
	var stored string
	err := store.database.QueryRowContext(ctx, "SELECT password, id FROM account WHERE name_key = ?", NameKey(name)).Scan(&stored, &account)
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
	return account, nil
}
