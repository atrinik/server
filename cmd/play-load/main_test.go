package main

import (
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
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
		"looks":  {"-crowd", "-dress", "-looks", "-pack", "../../internal/world/testdata/choices.twpack"},
		"rests":  {"-crowd", "-rests"},
		// Everybody walks, so all know the storm.
		"weather": {"-weather", "-pack", "../../internal/world/testdata/weather.twpack"},
		"snow":    {"-snow", "-pack", "../../internal/world/testdata/winter.twpack"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var output, problems strings.Builder
			err := run(t.Context(), append([]string{"-pack", "../../internal/world/testdata/items.twpack", "-players", "5", "-time", "1s"}, arguments...), &output, &problems)
			if err != nil {
				t.Fatal(err, problems.String())
			}
			// The tool waits until something of each kind has happened.
			wanted := []string{"5 players for ", "tick:      half within", "connections lost: 0, mistakes: 0", "; 0 failed"}
			switch name {
			case "items", "dyes":
				wanted = append(wanted, "requests: ")
			case "dress", "looks", "rests":
				wanted = append(wanted, "requests: ", " done, 0 refused")
			case "talks", "trades", "shots", "weather":
				wanted = append(wanted, name+": ")
			case "snow":
				wanted = append(wanted, "weather: ")
			}
			for _, wanted := range wanted {
				if !strings.Contains(output.String(), wanted) {
					t.Errorf("no %q in %s", wanted, output.String())
				}
			}
			if name != "talks" && name != "trades" && strings.Contains(output.String(), "requests: 0 done") {
				t.Error("nobody got anything done:", output.String())
			}
			for _, nothing := range []string{"talks: 0 speeches", "trades: 0 ", " 0 messages about a trade", "shots: 0 ", " 0 for spells", " and 0 about lightning"} {
				if strings.Contains(output.String(), nothing) && (name != "trades" || nothing != "talks: 0 speeches") && (name != "snow" || nothing != " and 0 about lightning") {
					t.Errorf("%q in %s", nothing, output.String())
				}
			}
		})
	}
	for wrong, why := range map[string]string{"-shots -players=1": "too few", "-talks -players=4": "too few", "-trades -dyes": "does two", "-shots -rests": "does two", "-items -fights": "does two"} {
		err := run(t.Context(), append([]string{"-pack", "../../internal/world/testdata/shots.twpack"}, strings.Fields(wrong)...), os.Stdout, os.Stderr)
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Error(wrong, "is not refused:", err)
		}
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

func TestWaitsUntilSomethingHappened(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		begun := time.Now()
		after := func(moment time.Duration) func() uint64 {
			return func() uint64 { return uint64(time.Since(begun) / moment) }
		}
		wait := func(duration time.Duration) error { time.Sleep(duration); return t.Context().Err() }
		if err := waitForAll(map[string]func() uint64{"shoot": after(20 * time.Second), "walk": after(time.Second)}, time.Minute, wait); err != nil || time.Since(begun) != 20*time.Second {
			t.Error(err, time.Since(begun))
		}
		err := waitForAll(map[string]func() uint64{"shoot": after(time.Hour), "walk": after(time.Second)}, time.Minute, wait)
		if err == nil || !strings.Contains(err.Error(), "nobody could shoot") || time.Since(begun) != 80*time.Second {
			t.Error(err, time.Since(begun))
		}
	})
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
