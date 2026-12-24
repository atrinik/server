package accounts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func open(t *testing.T, state string) *Store {
	t.Helper()
	store, err := Open(t.Context(), state)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestAccountsLastAndCaseDoesNotMatter(t *testing.T) {
	t.Parallel()
	// Characters that mean something in a database address.
	state := filepath.Join(t.TempDir(), "state #1 50% a+b")
	store := open(t, state)
	if err := store.Add(t.Context(), "Mary-Ann O'Hara", "a long password"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(state, "accounts", "accounts.db")); err != nil {
		t.Fatal(err)
	}
	store = open(t, state)
	first, err := store.Authenticate(t.Context(), "Mary-Ann O'Hara", "a long password")
	if err != nil || first == 0 {
		t.Fatal(first, err)
	}
	if again, err := store.Authenticate(t.Context(), " mary-ann o'hara ", "a long password"); err != nil || again != first {
		t.Fatal(again, err)
	}
	for name, password := range map[string]string{"Mary-Ann O'Hara": "A long password", "nobody": "a long password", "": "", "' OR 1=1 --": "a long password"} {
		if _, err := store.Authenticate(t.Context(), name, password); !errors.Is(err, ErrDenied) {
			t.Fatalf("%q: %v", name, err)
		}
	}
}

func TestAddRefusesBadInputAndTakenNames(t *testing.T) {
	t.Parallel()
	store := open(t, t.TempDir())
	for _, name := range []string{"", " a", "a ", "-a", "a\nb", "ä", strings.Repeat("a", 33), "a;b"} {
		if err := store.Add(t.Context(), name, "a long password"); !errors.Is(err, ErrName) {
			t.Fatalf("name %q: %v", name, err)
		}
	}
	for _, password := range []string{"", "1234567", "äöüß", "12345678\xff", strings.Repeat("a", 257)} {
		if err := store.Add(t.Context(), "someone", password); !errors.Is(err, ErrPassword) {
			t.Fatalf("password of %d bytes: %v", len(password), err)
		}
	}
	if err := store.Add(t.Context(), "Someone", strings.Repeat("ä", 128)); err != nil {
		t.Fatal(err)
	}
	if err := store.Add(t.Context(), "sOMEONE", "another password"); !errors.Is(err, ErrNameTaken) {
		t.Fatal(err)
	}
	if _, err := store.Authenticate(t.Context(), "someone", strings.Repeat("ä", 128)); err != nil {
		t.Fatal("the first account changed:", err)
	}
}

func TestTwoStoresAtTheSameTime(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	stores := make([]*Store, 4)
	var wait sync.WaitGroup
	for index := range stores { // Also creating it is safe.
		wait.Go(func() {
			store, err := Open(context.Background(), state)
			if err != nil {
				t.Error(err)
				return
			}
			stores[index] = store
			if err := store.Add(context.Background(), string(rune('a'+index)), "a long password"); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	if t.Failed() {
		return
	}
	for index, store := range stores {
		if _, err := stores[0].Authenticate(t.Context(), string(rune('a'+index)), "a long password"); err != nil {
			t.Error(index, err)
		}
		if err := store.Close(); err != nil && index != 0 {
			t.Error(err)
		}
		if index == 0 {
			stores[0] = open(t, state)
		}
	}
}

func TestRefusesNewerAndOpenStores(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	store := open(t, state)
	if _, err := store.database.Exec("PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	if other, err := Open(t.Context(), state); err == nil {
		_ = other.Close()
		t.Fatal("opened accounts of a newer server")
	}
	state = t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "accounts"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), state); err == nil {
		t.Fatal("opened a file as a directory")
	}
}

func TestStoredPasswords(t *testing.T) {
	t.Parallel()
	stored := hashPassword("a long password")
	if !strings.HasPrefix(stored, "$argon2id$v=19$m=19456,t=2,p=1$") || stored == hashPassword("a long password") {
		t.Fatal(stored)
	}
	if matches, err := checkPassword(stored, "a long password"); !matches || err != nil {
		t.Fatal(matches, err)
	}
	for _, password := range []string{"", "a long password ", "A long password"} {
		if matches, err := checkPassword(stored, password); matches || err != nil {
			t.Fatal(password, matches, err)
		}
	}
	// The decoy takes the same work as a real one.
	if strings.Join(strings.Split(decoy, "$")[:4], "$") != strings.Join(strings.Split(stored, "$")[:4], "$") || len(decoy) != len(stored) {
		t.Fatal("the decoy differs:", decoy)
	}
	parts := strings.Split(stored, "$")
	change := func(index int, value string) string {
		changed := append([]string(nil), parts...)
		changed[index] = value
		return strings.Join(changed, "$")
	}
	for _, damaged := range []string{
		"", "plain", "$2b$12$abc", change(1, "argon2i"), change(2, "v=16"), change(3, "m=4294967295,t=2,p=1"),
		change(3, "m=19456,t=0,p=1"), change(3, "m=19456,t=99,p=1"), change(3, "m=19456,t=2,p=0"), change(3, "m=1,t=2,p=1"),
		change(3, "m=19456,t=2,p=1,x=1"), change(3, "m=019456,t=2,p=1"), change(4, "!"), change(4, ""), change(5, ""), stored + "$",
	} {
		if matches, err := checkPassword(damaged, "a long password"); matches || !errors.Is(err, errPasswordMethod) {
			t.Fatalf("%q: %v, %v", damaged, matches, err)
		}
	}
}

func TestFewPasswordChecksAtOnce(t *testing.T) {
	t.Parallel()
	gate := newGate()
	for range checksAtOnce {
		if err := gate.enter(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	waiting := make(chan error, checksWaiting)
	for range checksWaiting {
		go func() { waiting <- gate.enter(ctx) }()
	}
	for len(gate.admitted) < cap(gate.admitted) {
		time.Sleep(time.Millisecond)
	}
	if err := gate.enter(t.Context()); !errors.Is(err, ErrBusy) {
		t.Fatal("no limit on waiting:", err)
	}
	gate.leave() // One of them may go on.
	if err := <-waiting; err != nil {
		t.Fatal(err)
	}
	cancel()
	for range checksWaiting - 1 {
		if err := <-waiting; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	for range checksAtOnce {
		gate.leave()
	}
	if len(gate.admitted) != 0 || len(gate.running) != 0 {
		t.Fatal("left something behind")
	}
}

func TestFilesAndSettings(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	store := open(t, state)
	if err := store.Add(t.Context(), "someone", "a long password"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"journal_mode": "wal", "synchronous": "2", "foreign_keys": "1", "trusted_schema": "0"} {
		var value string
		if err := store.database.QueryRow("PRAGMA " + name).Scan(&value); err != nil || value != want {
			t.Error(name, value, err)
		}
	}
	for _, name := range []string{"accounts.db", "accounts.db-wal"} {
		information, err := os.Stat(filepath.Join(state, "accounts", name))
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && information.Mode().Perm() != 0o600 {
			t.Error(name, information.Mode())
		}
	}
}
