package main

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atrinik/server/internal/accounts"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

// itemNumber finds an item that the guest carries.
func (guest *guest) itemNumber(pattern string) int {
	guest.t.Helper()
	return guest.must1(guest.do("items"), `^  (\d+): `+pattern)
}

// gatherMushrooms takes all that the cave has for the guest, and returns how
// many that are.
func (guest *guest) gatherMushrooms() int {
	guest.t.Helper()
	pile := regexp.MustCompile(`(?m)^  (\d+): .*wild white mushroom.* at tile (-?\d+),(-?\d+) `)
	for tried := map[string]bool{}; ; {
		piles := pile.FindAllStringSubmatch(guest.do("things"), -1)
		next := slices.IndexFunc(piles, func(one []string) bool { return !tried[one[1]] })
		if next < 0 {
			break
		}
		tried[piles[next][1]] = true
		guest.do("go %s %s", piles[next][2], piles[next][3])
		guest.do("take %s", piles[next][1])
	}
	return guest.mushrooms()
}

func (guest *guest) mushrooms() int {
	said := guest.do("items")
	if found := find(said, `^  \d+: (\d+) wild white mushrooms`); found != nil {
		return found[0]
	}
	return 0
}

// TestPlayIsland plays the quest of the Deserted Island at the command line, in
// the pack that ATRINIK_TEST_PACK names: from waking up on the ship to Melanye's
// thanks. One guest logs out after each step, and the server starts anew too.
// Two others are there at the same time.
func TestPlayIsland(t *testing.T) {
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		t.Skip("no pack")
	}
	const password = "a long password"
	ship := &twpiece.Tile{Plane: "deserted_tutorial_island.ship_lower_deck", X: 1, Y: 2}
	if _, err := loadOnce(pack, ship); err != nil {
		t.Fatal(err)
	}
	// begin lets somebody make a character and wake up.
	begin := func(t *testing.T, address string, store *accounts.Store, name string) *guest {
		code, err := store.AddInvite(t.Context(), 2, time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		new := arrive(t, address, name, code, password, password)
		time.Sleep(time.Second)
		new.must(fmt.Sprintf("make %d %s", new.must1(new.do("look"), `(\d+) human male`), name), "1: "+name)
		new.must("enter 1", "Lower Deck")
		return new
	}
	t.Run("alone", func(t *testing.T) {
		t.Parallel()
		state := t.TempDir()
		var log lockedBuffer
		address, store, stop := serveFrom(t, state, pack, ship, &log)
		defer func() { stop() }()
		playIsland(t, begin(t, address, store, "Mira"), func(new *guest) *guest {
			stop()
			new.input.Close()
			<-new.ended
			address, _, stop = serveFrom(t, state, pack, ship, &log)
			new = arrive(t, address, "Mira", password)
			time.Sleep(time.Second)
			new.must("enter 1", "You are in")
			return new
		})
	})
	t.Run("together", func(t *testing.T) {
		t.Parallel()
		var log lockedBuffer
		address, store, stop := serveFrom(t, t.TempDir(), pack, ship, &log)
		t.Cleanup(stop) // After both.
		for _, name := range []string{"Anna", "Bert"} {
			new := begin(t, address, store, name)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				new.t = t
				playIsland(t, new, func(new *guest) *guest { return new })
			})
		}
	})
}

// playIsland plays the quest from the deck on. Between its steps, restart may
// bring another guest who goes on.
func playIsland(t *testing.T, new *guest, restart func(*guest) *guest) {
	again := func() {
		t.Helper()
		new = restart(new)
	}

	// Up the stairs to Sam.
	new.must("go 1 6", "overworld")
	if level, x, y := new.at(); level != 0 || x != -160 || y != 1838 {
		t.Fatal("on deck at", level, x, y)
	}
	sam := func(answers ...string) string {
		t.Helper()
		new.walk(-159, 1835, 0) // The mast hides Sam from other places.
		said := new.talk("Sam Goodberry", answers...)
		new.do("bye")
		return said
	}
	sam("Who are you", "I don't remember", "Deserted island", "Should we", "What if I")
	new.must("items", "compass", "torches")
	new.must("journal", "Clean Water Source: running")
	again()

	// The lake is found by walking there.
	new.walk(-124, 1840, 0)
	new.must("journal", "Clean Water Source: completed", "Reporting To Sam Goodberry: running")
	again()
	sam()
	new.must("journal", "Reporting To Sam Goodberry: completed", "Collecting Clean Water: running")
	again()

	// The barrel, first where there is no water, then on water that is too far.
	barrel := new.itemNumber(`empty barrel`)
	if said := new.do("useitem %d", barrel); !strings.Contains(said, "Done.") || strings.Contains(said, "water barrel") {
		t.Fatal(said)
	}
	new.walk(-124, 1840, 0)
	for _, far := range []string{"-122 1840", "-120 1845", "2000000 -2000000", "36 1651"} {
		new.must(fmt.Sprintf("useitem %d on %s", new.itemNumber(`empty barrel`), far), "REASON_OUT_OF_REACH")
	}
	new.do("useitem %d on %d %d", new.itemNumber(`empty barrel`), -124, 1840) // The own tile does not count.
	new.must("items", "empty barrel")
	new.do("go -123 1840")
	new.must(fmt.Sprintf("useitem %d on -122 1841", new.itemNumber(`empty barrel`)), "Done.", "with the clean water")
	new.must("items", "barrel")
	if said := new.do("items"); strings.Contains(said, "empty barrel") {
		t.Fatal(said)
	}
	again()
	sam("Can't we", "What about", "I'll go")
	new.must("journal", "Collecting Mushrooms: running")
	again()

	// Dropped mushrooms are gone, and the cave has new ones for whoever comes back.
	new.walk(-107, 1845, 0)
	new.do("go -108 1845")
	new.must("look", "mushroom_cavern")
	new.must("go 7 3", "You find an abundance of mushrooms")
	if count := new.gatherMushrooms(); count != 70 {
		t.Fatal(count, "mushrooms")
	}
	new.do("drop %d 25", new.itemNumber(`70 wild`))
	if count := new.gatherMushrooms(); count < 70 {
		// Those that are still there are not enough, or just so.
		t.Log("after dropping 25 there are", count)
	}
	new.do("drop %d", new.itemNumber(`\d+ wild`))
	if count := new.gatherMushrooms(); count >= 70 {
		t.Fatal(count, "mushrooms after dropping all")
	}
	again()
	new.do("go 11 3") // Whoever stayed until now goes out and in again.
	new.must("look", "overworld")
	new.walk(-107, 1845, 0)
	new.do("go -108 1845")
	if count := new.gatherMushrooms(); count < 70 {
		t.Fatal(count, "mushrooms after coming back")
	}
	again()
	new.do("go 11 3")
	new.must("look", "overworld")
	sam("How do we", "I saw some")
	new.must("items", "saw")
	again()

	// The saw at a tree.
	new.must(fmt.Sprintf("useitem %d", new.itemNumber(`.*saw`)), "Done.")
	if said := new.do("items"); strings.Contains(said, "branches") {
		t.Fatal(said)
	}
	new.walk(-122, 1838, 0)
	new.do("useitem %d", new.itemNumber(`.*saw`))
	new.must("items", "10 branches")
	new.do("useitem %d", new.itemNumber(`.*saw`)) // There are enough.
	new.must("items", "10 branches")
	again()
	sam("Where are", "Let's go", "Alright then")
	new.must("journal", "Escaping the Deserted Island: completed")
	if level, x, y := new.at(); level != 0 || x != 1 || y != 1694 {
		t.Fatal("the boat went to", level, x, y)
	}
	again()
	if said := new.do("items"); strings.Contains(said, "saw") || strings.Contains(said, "branches") {
		t.Fatal(said)
	}
	new.walk(30, 1627, 2)
	new.talk("Melanye", "Why are you asking", "How did you know", "Your enchanted", "Sure")
	new.must("journal", "Melanye")
}
