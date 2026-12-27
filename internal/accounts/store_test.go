package accounts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/looks"
	"github.com/atrinik/server/internal/privatedir"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
)

const goodPassword = "a long password"

// writeVersion1 makes a store as the server of step 2 left it, with accounts of
// these names. It returns the open database.
func writeVersion1(t *testing.T, state string, names ...string) *sql.DB {
	t.Helper()
	if err := privatedir.Ensure(filepath.Join(state, "accounts")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(state, "accounts", fileName)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	database, err := connect(path, "&_pragma=journal_mode(wal)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	for _, statement := range []string{
		`CREATE TABLE account (id INTEGER PRIMARY KEY, name TEXT NOT NULL, name_key TEXT NOT NULL UNIQUE, password TEXT NOT NULL, created_at INTEGER NOT NULL) STRICT`,
		`CREATE TABLE character (id INTEGER PRIMARY KEY, account_id INTEGER NOT NULL REFERENCES account (id), name TEXT NOT NULL,
			name_key TEXT NOT NULL UNIQUE, created_at INTEGER NOT NULL) STRICT`,
		`CREATE INDEX character_account ON character (account_id)`, "PRAGMA application_id = 0x4154524b", "PRAGMA user_version = 1",
	} {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range names {
		addVersion1(t, database, name)
	}
	return database
}

func addVersion1(t *testing.T, database *sql.DB, name string) {
	t.Helper()
	for _, statement := range []string{
		"INSERT INTO account (name, name_key, password, created_at) VALUES (?1, lower(?1), ?2, 5)",
		"INSERT INTO character (id, account_id, name, name_key, created_at) SELECT id + 100, id, ?1, lower(?1), 5 FROM account WHERE name = ?1 AND ?2 != ''",
	} {
		if _, err := database.Exec(statement, name, hashPassword(goodPassword)); err != nil {
			t.Fatal(err)
		}
	}
}

func files(t *testing.T, directory, pattern string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(directory, pattern))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestUpgradeKeepsAccountsAndHidesTheirNames(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	older := writeVersion1(t, state, "Login Name", "other")
	store := open(t, state)
	account, err := store.Authenticate(t.Context(), "login name", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	all, err := store.Characters(t.Context(), account)
	if err != nil || len(all) != 1 || !reflect.DeepEqual(all[0], Character{ID: session.Character(account) + 100}) {
		t.Fatalf("%+v, %v", all, err)
	}
	if err := store.NameCharacter(t.Context(), account, all[0].ID, "Login Name"); err != nil {
		t.Fatal(err)
	}
	// The older program has the file open, and does no harm.
	if err := older.Close(); err != nil {
		t.Fatal(err)
	}
	copies := files(t, filepath.Dir(store.Upgraded()), "accounts-version-1-*.db")
	if len(copies) != 1 || copies[0] != store.Upgraded() {
		t.Fatal("copies:", copies, store.Upgraded())
	}
	if information, err := os.Stat(copies[0]); err != nil || runtime.GOOS != "windows" && information.Mode().Perm() != 0o600 {
		t.Fatal(information, err)
	}
	copied, err := sql.Open("sqlite3", copies[0])
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = copied.Close() }()
	var version, characters int
	if err := errors.Join(copied.QueryRow("PRAGMA user_version").Scan(&version), copied.QueryRow("SELECT count(*) FROM character WHERE name IN ('Login Name', 'other')").Scan(&characters)); err != nil || version != 1 || characters != 2 {
		t.Fatal(version, characters, err)
	}
	if again := open(t, state); again.Upgraded() != "" {
		t.Fatal("upgraded twice")
	}
}

func TestSeveralUpgradeAtOnce(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	writeVersion1(t, state, "one")
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() {
			store, err := Open(context.Background(), state)
			if err != nil {
				t.Error(err)
				return
			}
			_ = store.Close()
		})
	}
	wait.Wait()
	if copies := files(t, filepath.Join(state, "accounts"), "accounts-version-1-*.db"); len(copies) != 1 {
		t.Fatal(copies)
	}
}

func TestUpgradeNoticesALateChange(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	older := writeVersion1(t, state, "one")
	database, err := connect(filepath.Join(state, "accounts", fileName), "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()
	connection, err := database.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	version, changes, err := versionOf(t.Context(), connection)
	if err != nil {
		t.Fatal(err)
	}
	addVersion1(t, older, "late")
	if err := upgrade(t.Context(), connection, version, changes, nil); !errors.Is(err, errChanged) {
		t.Fatal("an account that the copy lacks was not noticed:", err)
	}
}

func TestInvites(t *testing.T) {
	t.Parallel()
	store := open(t, t.TempDir())
	code, err := store.AddInvite(t.Context(), 2, time.Now().Add(time.Hour))
	if err != nil || len(code) != 19 {
		t.Fatal(err)
	}
	var stored []byte
	if err := store.database.QueryRow("SELECT code_hash FROM invite").Scan(&stored); err != nil || len(stored) != 32 || strings.Contains(string(stored), code[:4]) {
		t.Fatal("the code itself is stored")
	}
	for _, written := range []string{code, strings.ToLower(code), " " + strings.ReplaceAll(code, "-", " "), strings.NewReplacer("0", "o", "1", "l").Replace(code)} {
		if err := store.CheckInvite(t.Context(), written); err != nil {
			t.Fatal(err)
		}
	}
	for _, wrong := range []string{"", "-", code + "A", code[:18]} {
		if err := store.CheckInvite(t.Context(), wrong); !errors.Is(err, ErrInvite) {
			t.Fatal(err)
		}
	}
	// What fails does not use the code up.
	for _, one := range []struct {
		name, password string
		want           error
	}{{"a;b", goodPassword, ErrName}, {"someone", "short", ErrPassword}, {"someone", goodPassword, nil}, {"SomeOne", goodPassword, ErrNameTaken}, {"other", goodPassword, nil}, {"third", goodPassword, ErrInvite}} {
		if _, err := store.Register(t.Context(), code, one.name, one.password); !errors.Is(err, one.want) {
			t.Fatalf("%s: %v", one.name, err)
		}
	}
	if _, err := store.Authenticate(t.Context(), "third", goodPassword); !errors.Is(err, ErrDenied) {
		t.Fatal("made without a code:", err)
	}
	if err := store.CheckInvite(t.Context(), code); !errors.Is(err, ErrInvite) {
		t.Fatal(err)
	}
	late, err := store.AddInvite(t.Context(), 1, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.database.Exec("UPDATE invite SET ends_at = ?", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Register(t.Context(), late, "third", goodPassword); !errors.Is(err, ErrInvite) {
		t.Fatal("too old:", err)
	}
	for _, accounts := range []int{0, MostInvitedAccounts + 1} {
		if _, err := store.AddInvite(t.Context(), accounts, time.Now().Add(time.Hour)); err == nil {
			t.Fatal("a code for", accounts)
		}
	}
	if _, err := store.AddInvite(t.Context(), 1, time.Now()); err == nil {
		t.Fatal("a code that has ended")
	}
}

func TestOneCodeForManyAtOnce(t *testing.T) {
	t.Parallel()
	store := open(t, t.TempDir())
	code, err := store.AddInvite(t.Context(), 3, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	results := make([]error, 8)
	for index := range results {
		wait.Go(func() { _, results[index] = store.Register(t.Context(), code, fmt.Sprint("name", index), goodPassword) })
	}
	wait.Wait()
	made := 0
	for _, err := range results {
		if err == nil {
			made++
		} else if !errors.Is(err, ErrInvite) {
			t.Error(err)
		}
	}
	if made != 3 {
		t.Fatal(made, "accounts")
	}
}

// account makes one and returns it.
func account(t *testing.T, store *Store, name string) session.Account {
	t.Helper()
	if err := store.Add(t.Context(), name, goodPassword); err != nil {
		t.Fatal(err)
	}
	account, err := store.Authenticate(t.Context(), name, goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	return account
}

func TestCharacterNames(t *testing.T) {
	t.Parallel()
	store := open(t, t.TempDir())
	store.RefuseNames([]string{"Bad-Word", "", " "})
	one, two := account(t, store, "Login"), account(t, store, "Other")
	// As from before there were names.
	var nameless session.Character
	if err := store.database.QueryRowContext(t.Context(), "INSERT INTO character (account_id, look, created_at) VALUES (?, '', 1) RETURNING id", one).Scan(&nameless); err != nil {
		t.Fatal(err)
	}
	first, err := store.MakeCharacter(t.Context(), one, "Mira O'Test", "dwarf_female", nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]error{
		"mira o'test": ErrNameTaken, "Mir": ErrName, "Mira  Test": ErrName, "Mira ": ErrName, "Mirä": ErrName, "": ErrName,
		"A bad word": ErrName, "Xbad-WORDx": ErrName, "Bad Wort": nil, "Login": nil, // A login name is not a character's.
	} {
		if _, err := store.MakeCharacter(t.Context(), two, name, "human_male", nil); !errors.Is(err, want) {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, try := range []struct {
		account session.Account
		id      session.Character
		name    string
		want    error
	}{{one, nameless, "MIRA O'TEST", ErrNameTaken}, {one, nameless, "", ErrName}, {two, nameless, "Newname", ErrNotNameless}, {one, first, "Newname", ErrNotNameless}, {one, first, "Bad Wort", ErrNotNameless},
		{one, 999, "Newname", ErrNotNameless}, {one, nameless, "Newname", nil}, {one, nameless, "Newer Name", ErrNotNameless}} {
		if err := store.NameCharacter(t.Context(), try.account, try.id, try.name); !errors.Is(err, try.want) {
			t.Errorf("%+v: %v", try, err)
		}
	}
	all, err := store.Characters(t.Context(), one)
	if want := []Character{{ID: nameless, Name: "Newname"}, {ID: first, Name: "Mira O'Test", Look: "dwarf_female"}}; err != nil || !reflect.DeepEqual(all, want) {
		t.Fatalf("%+v, %v", all, err)
	}
	for index := range MostCharacters - 2 {
		if _, err := store.MakeCharacter(t.Context(), one, fmt.Sprint("Name ", index), "", nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.MakeCharacter(t.Context(), one, "One more", "", nil); !errors.Is(err, ErrTooMany) {
		t.Fatal(err)
	}
}

func TestReadingGoesOnWhileAWriteHangs(t *testing.T) {
	t.Parallel()
	store := open(t, t.TempDir())
	one := account(t, store, "one")
	ctx, stop := context.WithCancel(t.Context())
	hangs, all := make(chan struct{}), sync.WaitGroup{}
	all.Go(func() {
		_ = store.change(ctx, func(*sql.Tx) error { close(hangs); <-ctx.Done(); return ctx.Err() })
	})
	<-hangs
	for index := range 10 {
		all.Go(func() {
			if _, err := store.MakeCharacter(ctx, one, fmt.Sprint("Name ", index), "", nil); err == nil {
				t.Error("two wrote at once")
			}
		})
	}
	time.Sleep(20 * time.Millisecond) // Until they wait.
	started := time.Now()
	if _, err := store.Characters(t.Context(), one); err != nil || time.Since(started) > 2*time.Second {
		t.Error("reading took", time.Since(started), err)
	}
	stop()
	all.Wait()
	if _, err := store.MakeCharacter(t.Context(), one, "Name", "", nil); err != nil {
		t.Fatal(err)
	}
}

func state(x int32) character.State {
	return character.State{Self: &character.Self{At: character.Place{Plane: "overworld", X: x}}}
}

func TestSaveAndLoad(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	store := open(t, directory)
	one := account(t, store, "one")
	var ids []session.Character
	for _, name := range []string{"First", "Second"} {
		id, err := store.MakeCharacter(t.Context(), one, name, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if empty, err := store.Load(t.Context(), ids[0]); err != nil || empty != (character.State{}) {
		t.Fatal(empty, err)
	}
	first := state(7)
	first.Self.Money, first.Self.Rooms = 12, []character.Tile{{Plane: "overworld", Level: -1, X: 3, Y: 4}}
	first.Items = &character.Items{List: []character.Item{{Definition: "unknown", Count: 2, QuickSlot: 32, Fields: character.Fields{"text": "ä", "weight": json.Number("0.10")}}}}
	first.Effects = &character.Effects{List: []character.Effect{{Name: "depletion"}}}
	before := time.Now().Add(-time.Second)
	if err := store.Save(t.Context(), []saving.Saved{{ID: ids[0], State: first, Changed: character.All}, {ID: ids[1], State: state(8), Changed: character.All}}); err != nil {
		t.Fatal(err)
	}
	// Only what has changed is written, and what is over goes.
	second := first
	second.Self, second.Effects = state(9).Self, nil
	second.Items = nil // The set does not have it, so it stays.
	if err := store.Save(t.Context(), []saving.Saved{{ID: ids[0], State: second, Changed: 1 | 1<<5}}); err != nil {
		t.Fatal(err)
	}
	store = open(t, directory)
	second.Items = first.Items
	if loaded, err := store.Load(t.Context(), ids[0]); err != nil || !reflect.DeepEqual(loaded, second) {
		t.Fatalf("%+v, %v", loaded, err)
	}
	all, err := store.Characters(t.Context(), one)
	if err != nil || all[0].At == nil || all[0].At.X != 9 || all[1].At.X != 8 || all[0].Saved.Before(before) {
		t.Fatalf("%+v, %v", all, err)
	}
	// All or nothing.
	for _, broken := range []saving.Saved{{ID: 999, State: state(1), Changed: 1}, {ID: ids[1], State: character.State{Self: &character.Self{}}, Changed: 1}} {
		if err := store.Save(t.Context(), []saving.Saved{{ID: ids[0], State: state(1), Changed: 1}, broken}); err == nil {
			t.Fatal("saved", broken)
		}
	}
	if loaded, err := store.Load(t.Context(), ids[0]); err != nil || loaded.Self.At.X != 9 {
		t.Fatal(loaded, err)
	}
	// What cannot be read is not taken for nothing.
	if _, err := store.database.Exec(`UPDATE character_part SET data = '{"later":1}' WHERE part = 'items'`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(t.Context(), ids[0]); err == nil || strings.Contains(err.Error(), "later") {
		t.Fatal(err)
	}
}

// What was chosen for a new character is there as soon as its name is, or not at
// all.
func TestCharacterWithALook(t *testing.T) {
	t.Parallel()
	store := open(t, t.TempDir())
	one := account(t, store, "one")
	self := &character.Self{At: character.Place{Plane: "somewhere", X: 7}, Facing: 128, Fields: character.Fields{"choice.3": json.Number("7"), "choice.12": json.Number("16777216")}}
	id, err := store.MakeCharacter(t.Context(), one, "Mira", "human_male", self)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(t.Context(), id)
	if err != nil || !reflect.DeepEqual(loaded, character.State{Self: self}) {
		t.Fatal(loaded.Self, err)
	}
	all, err := store.Characters(t.Context(), one)
	if err != nil || len(all) != 1 || *all[0].At != self.At || !slices.Equal(all[0].Chosen, looks.Choices{{Option: 3, Value: 7}, {Option: 12, Value: 1 << 24}}) || !all[0].Saved.IsZero() {
		t.Fatal(all, err)
	}
	if _, err := store.MakeCharacter(t.Context(), one, "mira", "human_male", self); !errors.Is(err, ErrNameTaken) {
		t.Fatal(err)
	}
	// If the look cannot be written, there is no character either.
	bad := &character.Self{}
	if _, err := store.MakeCharacter(t.Context(), one, "Theo", "human_male", bad); err == nil {
		t.Fatal("made without a place")
	}
	if all, err = store.Characters(t.Context(), one); err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
}

func TestFullDisk(t *testing.T) {
	t.Parallel()
	store := open(t, t.TempDir())
	one := account(t, store, "one")
	id, err := store.MakeCharacter(t.Context(), one, "Name", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(t.Context(), []saving.Saved{{ID: id, State: state(1), Changed: 1}}); err != nil {
		t.Fatal(err)
	}
	limit := func(pages string) {
		store.database.SetMaxOpenConns(1)
		if _, err := store.database.Exec("PRAGMA max_page_count = " + pages); err != nil {
			t.Fatal(err)
		}
	}
	limit("1") // SQLite takes the present size instead.
	large := state(2)
	large.Items = &character.Items{List: []character.Item{{Definition: "book", Count: 1, Fields: character.Fields{"text": strings.Repeat("a", 1<<20)}}}}
	if err := store.Save(t.Context(), []saving.Saved{{ID: id, State: large, Changed: character.All}}); err == nil {
		t.Fatal("saved on a full disk")
	}
	if loaded, err := store.Load(t.Context(), id); err != nil || loaded.Self.At.X != 1 || loaded.Items != nil {
		t.Fatal(loaded, err)
	}
	limit("1000000")
	if err := store.Save(t.Context(), []saving.Saved{{ID: id, State: large, Changed: character.All}}); err != nil {
		t.Fatal(err)
	}
}

func TestBackup(t *testing.T) {
	t.Parallel()
	directory, target := t.TempDir(), filepath.Join(t.TempDir(), "my backup #1.db")
	if err := Backup(t.Context(), directory, target); err == nil {
		t.Fatal("a backup of nothing")
	}
	store := open(t, directory)
	one := account(t, store, "one")
	if _, err := store.MakeCharacter(t.Context(), one, "Name", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := Backup(t.Context(), directory, target); err != nil {
		t.Fatal(err)
	}
	if err := Backup(t.Context(), directory, target); err == nil {
		t.Fatal("a backup was replaced")
	}
	if found := files(t, filepath.Dir(target), "*"); len(found) != 1 {
		t.Fatal("left behind:", found)
	}
	if information, err := os.Stat(target); err != nil || runtime.GOOS != "windows" && information.Mode().Perm() != 0o600 {
		t.Fatal(information, err)
	}
	restored := t.TempDir()
	if err := privatedir.Ensure(filepath.Join(restored, "accounts")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(target, filepath.Join(restored, "accounts", fileName)); err != nil {
		t.Fatal(err)
	}
	if all, err := open(t, restored).Characters(t.Context(), one); err != nil || len(all) != 1 || all[0].Name != "Name" {
		t.Fatal(all, err)
	}
	// An older version is copied as it is.
	older := t.TempDir()
	writeVersion1(t, older, "one")
	if err := Backup(t.Context(), older, target); err != nil {
		t.Fatal(err)
	}
	if found := files(t, filepath.Join(older, "accounts"), "accounts-version-*"); len(found) != 0 {
		t.Fatal("a backup has changed the store")
	}
}

func TestOneServerForAState(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	unlock, err := Lock(t.Context(), state)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(t.Context(), state); !errors.Is(err, ErrInUse) {
		t.Fatal(err)
	}
	open(t, state) // Commands may use it meanwhile.
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	if unlock, err = Lock(t.Context(), state); err != nil {
		t.Fatal(err)
	}
	_ = unlock()
}
