package accounts

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
)

const crashVariable = "ATRINIK_TEST_SAVE_UNTIL_KILLED"

// TestMain lets the test's own program be the one that is killed, too.
func TestMain(m *testing.M) {
	if state := os.Getenv(crashVariable); state != "" {
		if err := saveUntilKilled(state); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

const crashCharacters = 160

// saveUntilKilled saves everybody at the same place again and again, each time
// further on, and says how far it got.
func saveUntilKilled(state string) error {
	store, err := Open(context.Background(), state)
	if err != nil {
		return err
	}
	first, err := store.Load(context.Background(), 1)
	if err != nil {
		return err
	}
	x := int32(0)
	if first.Self != nil {
		x = first.Self.At.X
	}
	for {
		x++
		var all []saving.Saved
		for id := range session.Character(crashCharacters) {
			all = append(all, saving.Saved{ID: id + 1, State: crashState(x), Changed: character.All})
		}
		if err := store.Save(context.Background(), all); err != nil {
			return err
		}
		fmt.Println(x)
	}
}

func crashState(x int32) character.State {
	made := state(x)
	made.Items = &character.Items{List: []character.Item{{Definition: "book", Count: 1, Fields: character.Fields{"text": strings.Repeat(fmt.Sprint(x, " "), 200)}}}}
	return made
}

func TestKilledWhileSaving(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	store := open(t, directory)
	for number := range crashCharacters / MostCharacters {
		owner := account(t, store, fmt.Sprint("owner", number))
		for index := range MostCharacters {
			if _, err := store.MakeCharacter(t.Context(), owner, fmt.Sprint("Name ", number, " ", index), "", nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	last := int32(0)
	for round := range 6 {
		command := exec.CommandContext(t.Context(), os.Args[0])
		command.Env = append(os.Environ(), crashVariable+"="+directory)
		output, err := command.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		lines := bufio.NewScanner(output)
		for range 3 {
			if !lines.Scan() {
				t.Fatal("it does not save")
			}
		}
		time.Sleep(time.Duration(round) * 2 * time.Millisecond) // In the middle of something.
		_ = command.Process.Kill()
		for more := true; more; more = lines.Scan() {
			if _, err := fmt.Sscan(lines.Text(), &last); err != nil {
				t.Fatal(lines.Text())
			}
		}
		_ = command.Wait()
		store := open(t, directory)
		var result string
		if err := store.database.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil || result != "ok" {
			t.Fatal(result, err)
		}
		// All are at the same place, and what was reported as saved is there.
		at := int32(0)
		for id := range session.Character(crashCharacters) {
			loaded, err := store.Load(t.Context(), id+1)
			if err != nil {
				t.Fatal(err)
			}
			if id == 0 {
				at = loaded.Self.At.X
			}
			if loaded.Self.At.X != at || loaded.Items.List[0].Fields["text"] != crashState(at).Items.List[0].Fields["text"] {
				t.Fatal("some are at", at, "and others at", loaded.Self.At.X)
			}
		}
		if at < last || at > last+1 {
			t.Fatal("saved", last, "but found", at)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
