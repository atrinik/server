package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/atrinik/server/internal/privatedir"
	"github.com/ncruces/go-sqlite3"
	_ "github.com/ncruces/go-sqlite3/driver" // the database/sql driver "sqlite3"
)

const (
	// schemaVersion also counts for the parts of characters: whoever adds a
	// field there must raise it, because an older server would lose the field.
	schemaVersion = 2
	applicationID = 0x4154524b // "ATRK"

	fileName = "accounts.db"
)

// ErrInUse means that another server plays with the same state.
var ErrInUse = errors.New("another server uses this state directory")

var accountTable = `CREATE TABLE account (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	name_key TEXT NOT NULL UNIQUE,
	password TEXT NOT NULL,
	created_at INTEGER NOT NULL
) STRICT`

// tables are those that version 1 does not have, or has in another form.
var tables = []string{
	// A character without a name gets one from its player before it can enter.
	// An empty look is the usual one.
	`CREATE TABLE character (
		id INTEGER PRIMARY KEY,
		account_id INTEGER NOT NULL REFERENCES account (id),
		name TEXT,
		name_key TEXT UNIQUE,
		look TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		saved_at INTEGER,
		CHECK ((name IS NULL) = (name_key IS NULL))
	) STRICT`,
	`CREATE INDEX character_account ON character (account_id)`,
	`CREATE TABLE character_part (
		character_id INTEGER NOT NULL REFERENCES character (id),
		part TEXT NOT NULL,
		data TEXT NOT NULL,
		PRIMARY KEY (character_id, part)
	) STRICT, WITHOUT ROWID`,
	`CREATE TABLE invite (
		id INTEGER PRIMARY KEY,
		code_hash BLOB NOT NULL UNIQUE,
		accounts_left INTEGER NOT NULL,
		created_at INTEGER NOT NULL,
		ends_at INTEGER NOT NULL
	) STRICT`,
	fmt.Sprintf("PRAGMA user_version = %d", schemaVersion),
}

// Open opens the store in the state directory. It creates it if it is missing,
// and changes an older one to this version after making a copy beside it.
func Open(ctx context.Context, stateDirectory string) (*Store, error) {
	directory := filepath.Join(stateDirectory, "accounts")
	if err := privatedir.Ensure(directory); err != nil {
		return nil, fmt.Errorf("open accounts directory: %w", err)
	}
	path := filepath.Join(directory, fileName)
	// The directory protects the files here; their own modes protect copies.
	// SQLite gives its log the mode of this file.
	empty, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open accounts: %w", err)
	}
	if err := empty.Close(); err != nil {
		return nil, fmt.Errorf("open accounts: %w", err)
	}
	database, err := connect(path, "&_pragma=journal_mode(wal)&_pragma=synchronous(full)&_pragma=foreign_keys(on)")
	if err != nil {
		return nil, fmt.Errorf("open accounts: %w", err)
	}
	upgraded, err := prepare(ctx, database, path)
	// SQLite does not wait when two programs create the same store at once.
	for started := time.Now(); errors.Is(err, sqlite3.BUSY) && time.Since(started) < longestWait; {
		time.Sleep(10 * time.Millisecond)
		upgraded, err = prepare(ctx, database, path)
	}
	if err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("open accounts: %w", err)
	}
	return &Store{database: database, gate: newGate(), writing: make(chan struct{}, 1), upgraded: upgraded}, nil
}

// connect opens a file that exists. A program that writes to it has to wait
// for another one for a moment.
func connect(path, more string) (*sql.DB, error) {
	file := url.URL{Path: filepath.ToSlash(path)}
	database, err := sql.Open("sqlite3", "file:"+file.EscapedPath()+
		"?_pragma=busy_timeout(5000)&_pragma=trusted_schema(off)&modeof="+strings.ReplaceAll(url.QueryEscape(path), "+", "%20")+more)
	if err != nil {
		return nil, err
	}
	// One can be busy writing; the rest is for those who read.
	database.SetMaxOpenConns(checksAtOnce + 2)
	return database, nil
}

// prepare brings the store to this version. It returns the file with the copy,
// if it made one.
func prepare(ctx context.Context, database *sql.DB, path string) (string, error) {
	connection, err := database.Conn(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = connection.Close() }()
	for {
		version, changes, err := versionOf(ctx, connection)
		if err != nil {
			return "", err
		}
		switch version {
		case schemaVersion:
			return "", nil
		case 0:
			err := upgrade(ctx, connection, version, changes, append([]string{accountTable, fmt.Sprintf("PRAGMA application_id = %d", applicationID)}, tables...))
			if errors.Is(err, errChanged) {
				continue
			}
			return "", err
		case 1:
			copied, err := copyBeside(ctx, connection, path, version)
			if err != nil {
				return "", err
			}
			// Characters from then have the name for logging in, which is nobody
			// else's business. So they lose it, and their players name them.
			statements := append([]string{"DROP INDEX character_account", "ALTER TABLE character RENAME TO character_1"}, tables...)
			err = upgrade(ctx, connection, version, changes, append(statements,
				"INSERT INTO character (id, account_id, look, created_at) SELECT id, account_id, '', created_at FROM character_1", "DROP TABLE character_1"))
			if err != nil {
				_ = os.Remove(copied)
			}
			if errors.Is(err, errChanged) {
				continue
			}
			if err != nil {
				return "", err
			}
			return copied, nil
		default:
			return "", fmt.Errorf("the accounts have version %d, and this server knows %d", version, schemaVersion)
		}
	}
}

// versionOf also returns a number that is another one after somebody else has
// changed the store.
func versionOf(ctx context.Context, source interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (version, changes int, err error) {
	err = source.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version)
	if err == nil {
		err = source.QueryRowContext(ctx, "PRAGMA data_version").Scan(&changes)
	}
	return version, changes, err
}

var errChanged = errors.New("somebody else has changed the accounts")

// upgrade runs statements if the store is still as it was, or returns
// errChanged.
func upgrade(ctx context.Context, connection *sql.Conn, version, changes int, statements []string) error {
	transaction, err := connection.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer func() { _ = transaction.Rollback() }()
	versionNow, changesNow, err := versionOf(ctx, transaction)
	if err != nil {
		return err
	}
	if versionNow != version || changesNow != changes {
		return errChanged
	}
	for _, statement := range statements {
		if _, err := transaction.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return transaction.Commit()
}

// copyBeside makes a copy that only its owner can read, and returns its path.
func copyBeside(ctx context.Context, connection *sql.Conn, path string, version int) (string, error) {
	pattern := fmt.Sprintf("accounts-version-%d-%s-*.db", version, time.Now().UTC().Format("20060102-150405"))
	file, err := os.CreateTemp(filepath.Dir(path), pattern)
	if err != nil {
		return "", err
	}
	if err := errors.Join(file.Close(), copyInto(ctx, connection, file.Name())); err != nil {
		_ = os.Remove(file.Name())
		return "", fmt.Errorf("the accounts were not changed, because they could not be copied before: %w", err)
	}
	return file.Name(), nil
}

// copyInto copies the store into an empty file, and does not return before the
// copy is on the disk. Others may read and write meanwhile.
func copyInto(ctx context.Context, connection *sql.Conn, path string) error {
	if _, err := connection.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return err
	}
	if err := checkCopy(ctx, path); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close(), syncDirectory(filepath.Dir(path)))
}

func checkCopy(ctx context.Context, path string) error {
	database, err := connect(path, "&mode=ro&immutable=1")
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	var application int
	var result string
	if err := database.QueryRowContext(ctx, "PRAGMA application_id").Scan(&application); err != nil {
		return err
	}
	if err := database.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}
	if application != applicationID || result != "ok" {
		return errors.New("the accounts are damaged")
	}
	return nil
}

func syncDirectory(path string) error {
	if runtime.GOOS == "windows" { // It has no such thing.
		return nil
	}
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}

// Backup copies the accounts and characters into a new file while a server may
// be running. It changes nothing, so it also copies older versions.
func Backup(ctx context.Context, stateDirectory, path string) (err error) {
	source := filepath.Join(stateDirectory, "accounts", fileName)
	if information, err := os.Stat(source); err != nil || information.Size() == 0 {
		return errors.New("there are no accounts in this state directory")
	}
	if path, err = filepath.Abs(path); err != nil {
		return errors.New("the file for the backup cannot be used")
	}
	// The name is taken at once, but its content comes last. So a file of this
	// name that is not empty is always a whole backup.
	taken, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return errors.New("the file for the backup exists already")
	} else if err != nil {
		return errors.New("the file for the backup cannot be created")
	}
	part, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".part-*")
	if err != nil {
		return errors.Join(errors.New("the file for the backup cannot be created"), taken.Close(), os.Remove(path))
	}
	defer func() {
		if err != nil {
			err = fmt.Errorf("the backup failed: %w", err)
			_, _ = os.Remove(part.Name()), os.Remove(path)
		}
	}()
	if err := errors.Join(taken.Close(), part.Close()); err != nil {
		return err
	}
	database, err := connect(source, "")
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	connection, err := database.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = connection.Close() }()
	if err := copyInto(ctx, connection, part.Name()); err != nil {
		return err
	}
	if err := os.Rename(part.Name(), path); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

// Lock makes sure that no other server plays with this state. Both would save
// the same characters. The lock ends with unlock, and also if the program does.
func Lock(ctx context.Context, stateDirectory string) (unlock func() error, err error) {
	directory := filepath.Join(stateDirectory, "accounts")
	if err := privatedir.Ensure(directory); err != nil {
		return nil, fmt.Errorf("open accounts directory: %w", err)
	}
	path := filepath.Join(directory, "serving.db")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("lock accounts: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("lock accounts: %w", err)
	}
	database, err := connect(path, "&_pragma=busy_timeout(0)")
	if err != nil {
		return nil, fmt.Errorf("lock accounts: %w", err)
	}
	connection, err := database.Conn(ctx)
	if err == nil {
		if _, err = connection.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
			_ = connection.Close() // Otherwise the file stays open.
		}
	}
	if err != nil {
		_ = database.Close()
		if errors.Is(err, sqlite3.BUSY) {
			return nil, ErrInUse
		}
		return nil, fmt.Errorf("lock accounts: %w", err)
	}
	return func() error {
		_, err := connection.ExecContext(context.Background(), "ROLLBACK")
		return errors.Join(err, connection.Close(), database.Close())
	}, nil
}
