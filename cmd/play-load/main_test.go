package main

import (
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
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
		"dress":  {"-crowd", "-dress", "-pack", "../../internal/world/testdata/looks.twpack"}} {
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
			if name == "dress" && (!strings.Contains(output.String(), "requests: ") || strings.Contains(output.String(), "requests: 0 done")) {
				t.Error("nobody has changed clothes:", output.String())
			}
			if name == "talks" && (!strings.Contains(output.String(), "talks: ") || strings.Contains(output.String(), "talks: 0 ")) {
				t.Error("nobody has said anything:", output.String())
			}
		})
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
