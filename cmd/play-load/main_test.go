package main

import (
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/world"
)

// TestMain lets the test's own program be the simulated players, too.
func TestMain(m *testing.M) {
	if slices.Contains(os.Args, "-connect") {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestMeasure(t *testing.T) {
	t.Parallel()
	for name, arguments := range map[string][]string{"crowd": {"-crowd"}, "free": nil, "items": {"-crowd", "-items"}, "fights": {"-fights"},
		"talks":  {"-talks", "-pack", "../../internal/world/testdata/talks.twpack"},
		"trades": {"-trades", "-pack", "../../internal/world/testdata/talks.twpack"},
		"shots":  {"-shots", "-pack", "../../internal/world/testdata/shots.twpack"},
		"dress":  {"-crowd", "-dress", "-pack", "../../internal/world/testdata/looks.twpack"},
		"dyes":   {"-crowd", "-dyes", "-pack", "../../internal/world/testdata/dyes.twpack"},
		"rests":  {"-crowd", "-rests"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var output, problems strings.Builder
			err := run(t.Context(), append([]string{"-pack", "../../internal/world/testdata/items.twpack", "-players", "5", "-time", "1s"}, arguments...), &output, &problems)
			if err != nil {
				t.Fatal(err, problems.String())
			}
			for _, wanted := range []string{"5 players for 1s", "tick:      half within", "connections lost: 0, mistakes: 0", "; 0 failed"} {
				if !strings.Contains(output.String(), wanted) {
					t.Errorf("no %q in %s", wanted, output.String())
				}
			}
			if strings.Contains(output.String(), " 0.0 kB/s") {
				t.Error("nobody was told anything:", output.String())
			}
			if name == "items" && (!strings.Contains(output.String(), "requests: ") || strings.Contains(output.String(), ": 0 done")) {
				t.Error("nobody has taken or dropped anything:", output.String())
			}
			if name == "trades" && (!strings.Contains(output.String(), "trades: ") || strings.Contains(output.String(), " 0 messages about a trade")) {
				t.Error("nobody has traded:", output.String())
			}
			if name == "shots" && (!strings.Contains(output.String(), "shots: ") || strings.Contains(output.String(), "shots: 0 ") || strings.Contains(output.String(), " 0 spells") ||
				strings.Contains(output.String(), "requests: 0 done")) {
				t.Error("nobody has shot or cast anything:", output.String())
			}
			if name == "rests" && (!strings.Contains(output.String(), "requests: ") || strings.Contains(output.String(), "requests: 0 done") || !strings.Contains(output.String(), " done, 0 refused")) {
				t.Error("nobody has sat down:", output.String())
			}
			if name == "dress" && (!strings.Contains(output.String(), "requests: ") || strings.Contains(output.String(), "requests: 0 done") || !strings.Contains(output.String(), " done, 0 refused")) {
				t.Error("not everybody has changed clothes:", output.String())
			}
			if name == "dyes" && (!strings.Contains(output.String(), "requests: ") || strings.Contains(output.String(), "requests: 0 done")) {
				t.Error("nobody has dyed anything:", output.String())
			}
			if name == "talks" && (!strings.Contains(output.String(), "talks: ") || strings.Contains(output.String(), "talks: 0 ")) {
				t.Error("nobody has said anything:", output.String())
			}
		})
	}
	if err := run(t.Context(), []string{"-players", "5", "-dyes", "-pack", "../../internal/world/testdata/looks.twpack"}, os.Stdout, os.Stderr); err == nil {
		t.Error("dyes without a dye")
	}
	if err := run(t.Context(), []string{"-players", "5", "-gear", "-pack", "../../internal/world/testdata/items.twpack"}, os.Stdout, os.Stderr); err == nil {
		t.Error("measures looks in a world without them")
	}
	if err := run(t.Context(), []string{"-players", "5"}, os.Stdout, os.Stderr); err == nil {
		t.Error("measures without a world")
	}
}

func TestSummary(t *testing.T) {
	t.Parallel()
	var took []time.Duration
	for number := range 1000 {
		took = append(took, time.Duration(1000-number)*time.Millisecond/10) // 0.1 to 100 ms
	}
	const want = "half within 50.1 ms, 99 of 100 within 99.1 ms, 999 of 1000 within 100.0 ms, longest 100.0 ms; 900 over 10 ms, 500 over 50 ms"
	if text := summary(took); text != want {
		t.Error(text)
	}
}

// A crowd stays where it is.
func TestCrowdStays(t *testing.T) {
	t.Parallel()
	random, walker := rand.New(rand.NewPCG(1, 1)), walker{crowd: true}
	x, y := 0, 0
	for range 1000 {
		for range 4 {
			way := walker.next(random)
			x, y = x+int(way.X), y+int(way.Y)
		}
		if x != 0 || y != 0 {
			t.Fatal(x, y)
		}
	}
}

// Things that push each other out must not leave a player with only these two to
// change. This also takes the pack that ATRINIK_TEST_PACK names.
func TestClothesKeepChanging(t *testing.T) {
	t.Parallel()
	packs := []string{"../../internal/world/testdata/looks.twpack"}
	if pack := os.Getenv("ATRINIK_TEST_PACK"); pack != "" {
		packs = append(packs, pack)
	}
	for _, path := range packs {
		places, err := world.Load(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		gear := outfit(places)
		carried := items.Bring(places.Items(), &character.Items{List: gear}, 0, 1000)
		var keys items.NewKeys
		carried.Number(&keys)
		hands := &hands{isDressing: true, worn: make(map[uint32]*playv1alpha1.Item), carried: make(map[uint32]bool), random: rand.New(rand.NewPCG(1, 2))}
		tell := func() {
			clear(hands.worn)
			for _, stack := range carried.Stacks {
				view := stack.View()
				hands.worn[uint32(stack.Key)] = &playv1alpha1.Item{Id: uint32(stack.Key), Worn: playv1alpha1.Slot(view.Worn), Fits: playv1alpha1.Slot(view.Fits)}
			}
			hands.isWaiting = false
		}
		tell()
		const rounds = 1000
		changes, slots, on := 0, make(map[items.Slot]int), 0
		for range rounds {
			before := places.ItemLooks().Figure(carried).Print
			var refusal items.Refusal
			message := hands.next()
			if off := message.GetTakeOff(); off != nil {
				carried, refusal = carried.TakeOff(uint64(off.GetItem()))
			} else {
				carried, refusal = carried.Wear(&keys, uint64(message.GetWear().GetItem()), items.Slot(message.GetWear().GetSlot()), 1)
			}
			if refusal != items.None {
				t.Fatal(path, message, refusal)
			}
			if places.ItemLooks().Figure(carried).Print != before {
				changes++
			}
			for _, stack := range carried.Stacks {
				if stack.Slot != items.NoSlot {
					slots[stack.Slot]++
					on++
				}
			}
			tell()
		}
		if changes < rounds*3/4 || on < rounds*len(gear)*3/4 {
			t.Errorf("%s: %d changes of the figure, and %d of %d things worn on average", path, changes, on/rounds, len(gear))
		}
		for slot, count := range slots {
			if count == rounds {
				t.Errorf("%s: what is worn at %d never came off", path, slot)
			}
		}
		if len(slots) != len(gear) {
			t.Errorf("%s: %d slots of %d", path, len(slots), len(gear))
		}
	}
}
