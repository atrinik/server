package game

import (
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
)

// runner is a shooter whose player holds the key to the east all the time.
type runner struct {
	*speaker
	last uint32
}

func newRunner(t *testing.T, state *saved.State) *runner {
	t.Helper()
	game := newRange(t, spawnAt(beside(0, 1), prey(t)))
	one := &runner{speaker: shooter(t, game, 1, arena, state)}
	one.tick()
	return one
}

// run makes one step in a tick, and says whether that has led anywhere.
func (runner *runner) run() bool {
	runner.Helper()
	before := runner.me().at.X
	runner.last++
	runner.steps(runner.last, 127)
	runner.tick()
	if runner.me().lastStep != runner.last {
		runner.Fatal("step", runner.last, "is not used up, but", runner.me().lastStep)
	}
	return runner.me().at.X != before
}

// stands is for how many ticks the character stays where it is.
func (runner *runner) stands() int {
	runner.Helper()
	for ticks := range 60 {
		if runner.run() {
			return ticks
		}
	}
	runner.Fatal("does not run on")
	return 0
}

// TestWhoeverShootsStands has somebody who shoots, casts and strikes on the run.
func TestWhoeverShootsStands(t *testing.T) {
	t.Parallel()
	ahead := Request{Act: Shoot, HasDirection: true, Direction: 128}
	bolts := saved.Fields{"weapon.ammunition_type": "bolts"}
	for name, test := range map[string]struct {
		list  []saved.Item
		does  func(runner *runner)
		ticks int
	}{
		"a bow":      {[]saved.Item{worn("bow", "ranged", 1), worn("arrow", "ammunition", 5)}, func(runner *runner) { runner.begin(ahead) }, drawTicks + stillTicks - 1},
		"a crossbow": {[]saved.Item{{Definition: "bow", Count: 1, Slot: "ranged", Fields: bolts}, worn("bolt", "ammunition", 5)}, func(runner *runner) { runner.begin(ahead) }, stillTicks - 1},
		"a star":     {[]saved.Item{worn("star", "ranged", 5)}, func(runner *runner) { runner.begin(ahead) }, stillTicks - 1},
		"a wand":     {[]saved.Item{worn("dart_wand", "ranged", 1)}, func(runner *runner) { runner.begin(ahead) }, stillTicks - 1},
		"a spell": {nil, func(runner *runner) {
			runner.begin(Request{Act: Cast, Spell: runner.spell("magic dart"), HasDirection: true})
		}, stillTicks - 1},
		"a scroll": {[]saved.Item{worn("dart_scroll", "", 1)}, func(runner *runner) {
			runner.ask(Request{Act: Aim, Thing: runner.foe2()})
			if refusal := runner.ask(Request{Act: UseItem, Item: one(runner.carried, "scroll").ID}); refusal != items.None {
				runner.Fatal(refusal)
			}
		}, stillTicks - 1},
		"a blow": {nil, func(runner *runner) { runner.ask(Request{Act: Aim, Thing: runner.foe2(), Attack: true}) }, 0},
		"a shot that cannot be": {[]saved.Item{worn("bow", "ranged", 1)}, func(runner *runner) {
			if refusal := runner.ask(ahead); refusal != items.NoAmmunition {
				runner.Fatal(refusal)
			}
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state := caster("secret_magic_dart")
			state.Items = archer(test.list...).Items
			runner := newRunner(t, state)
			for range 3 {
				if !runner.run() {
					t.Fatal("does not run")
				}
			}
			test.does(runner)
			if ticks := runner.stands(); ticks != test.ticks {
				t.Error("stands for", ticks, "more ticks instead of", test.ticks)
			}
		})
	}
}

// While the arrow waits for the end of the pause, the archer runs, and stops only to draw.
func TestRunningBetweenArrows(t *testing.T) {
	t.Parallel()
	runner := newRunner(t, archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 5)))
	ahead := Request{Act: Shoot, HasDirection: true, Direction: 128}
	runner.begin(ahead)
	runner.stands()
	if runner.me().facing != 64 {
		t.Fatal("runs and looks to", runner.me().facing)
	}
	ready := runner.me().fighter.ready
	runner.begin(ahead)
	for runner.game.tick < ready-drawTicks {
		if !runner.run() {
			t.Fatal("stands", ready-runner.game.tick, "ticks before the end of the pause")
		}
	}
	if !runner.me().isDrawing() || runner.me().facing != 128 {
		t.Fatal("does not draw, or looks to", runner.me().facing)
	}
	if ticks := runner.stands(); ticks != drawTicks+stillTicks-1 || runner.game.tick != ready+stillTicks {
		t.Error("stands for", ticks)
	}
	if runner.countOf("arrow") != 3 {
		t.Error(runner.countOf("arrow"), "arrows left")
	}
}

// Whoever does not shoot after all can walk at once.
func TestRunningAfterNothing(t *testing.T) {
	t.Parallel()
	for name, happens := range map[string]func(runner *runner){
		"the bow put away": func(runner *runner) {
			after, refusal := runner.me().carried.TakeOff(runner.me().carried.Stacks[0].Key)
			if refusal != items.None {
				runner.Fatal(refusal)
			}
			runner.me().carried = after
			runner.run()
		},
		"another place": func(runner *runner) { runner.me().arrive() },
	} {
		runner := newRunner(t, archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 5)))
		runner.begin(Request{Act: Shoot, HasDirection: true, Direction: 128})
		if runner.run() {
			t.Fatal(name, "does not stand")
		}
		if happens(runner); !runner.run() {
			t.Error(name, "still stands")
		}
	}
	// Nor does somebody who has shot stand where they wake up or arrive.
	for name, happens := range map[string]func(one *character, game *Game){
		"death":         func(one *character, game *Game) { game.die(one, nil) },
		"another plane": func(one *character, _ *Game) { one.arrive() },
	} {
		runner := newRunner(t, archer(worn("star", "ranged", 5)))
		runner.begin(Request{Act: Shoot, HasDirection: true, Direction: 128})
		if happens(runner.me(), runner.game); runner.me().standsStill(runner.game.tick) {
			t.Error(name, "still stands")
		}
	}
}

// Steps that came before the shot count, although their turn is later. But the
// character does not look away from where it shoots.
func TestStepsFromBeforeTheShot(t *testing.T) {
	t.Parallel()
	runner := newRunner(t, archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 5)))
	for range 3 {
		runner.run()
	}
	runner.me().late = 0
	east := Direction{X: 127}
	runner.visit.Steps(runner.last+3, []Direction{east, east, east})
	before := runner.me().at.X
	runner.begin(Request{Act: Shoot, HasDirection: true, Direction: 128}) // One of them is made in this tick.
	first := runner.me().at.X
	runner.visit.Steps(runner.last+4, []Direction{east})
	for range 4 {
		runner.tick()
	}
	if walked := runner.me().at.X - first; first == before || walked != 2*(first-before) {
		t.Error("has walked", walked, "after", first-before)
	}
	if runner.me().lastStep != runner.last+4 || runner.me().facing != 128 {
		t.Error("the last step is", runner.me().lastStep, "and it looks to", runner.me().facing)
	}
}
