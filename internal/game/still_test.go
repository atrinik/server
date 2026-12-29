package game

import (
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/seraphinastudios/tilewright-world/go/walk"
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
		"a bow":      {[]saved.Item{worn("bow", "ranged", 1), worn("arrow", "ammunition", 5)}, func(runner *runner) { runner.begin(ahead) }, drawTicks + shotTicks - 1},
		"a crossbow": {[]saved.Item{{Definition: "bow", Count: 1, Slot: "ranged", Fields: bolts}, worn("bolt", "ammunition", 5)}, func(runner *runner) { runner.begin(ahead) }, shotTicks - 1},
		"a star":     {[]saved.Item{worn("star", "ranged", 5)}, func(runner *runner) { runner.begin(ahead) }, shotTicks - 1},
		"a wand":     {[]saved.Item{worn("dart_wand", "ranged", 1)}, func(runner *runner) { runner.begin(ahead) }, shotTicks - 1},
		"a spell": {nil, func(runner *runner) {
			runner.begin(Request{Act: Cast, Spell: runner.spell("magic dart"), HasDirection: true})
		}, castTicks - 1},
		"a scroll": {[]saved.Item{worn("dart_scroll", "", 1)}, func(runner *runner) {
			runner.ask(Request{Act: Aim, Thing: runner.foe2()})
			if refusal := runner.ask(Request{Act: UseItem, Item: one(runner.carried, "scroll").ID}); refusal != items.None {
				runner.Fatal(refusal)
			}
		}, castTicks - 1},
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

// Browsers count on these numbers, so they cannot change here alone.
func TestHowLongOneStands(t *testing.T) {
	if drawTicks != 8 || shotTicks != 6 || castTicks != 12 {
		t.Error(drawTicks, shotTicks, castTicks)
	}
}

// Who helps with a spell stands as well, but not who uses a thing that helps.
func TestStandingToHelp(t *testing.T) {
	t.Parallel()
	state := caster("secret_mend")
	state.Items = archer(worn("mend_scroll", "", 1)).Items
	runner := newRunner(t, state)
	if refusal := runner.ask(Request{Act: UseItem, Item: one(runner.carried, "scroll").ID}); refusal != items.None {
		t.Fatal(refusal)
	}
	if ticks := runner.stands(); ticks != 0 {
		t.Error("stands for", ticks, "ticks after a scroll that helps")
	}
	if refusal := runner.ask(Request{Act: Cast, Spell: runner.spell("mend")}); refusal != items.None {
		t.Fatal(refusal)
	}
	if ticks := runner.stands(); ticks != castTicks-1 {
		t.Error("stands for", ticks, "ticks after a spell that helps")
	}
}

// Whoever sits down right after a shot with the key held gets up when they could walk again.
func TestSittingWhileStandingStill(t *testing.T) {
	t.Parallel()
	runner := newRunner(t, archer(worn("star", "ranged", 5)))
	runner.game.awake[0].who.fighter.Damage = 0 // A bite would make them stand up.
	runner.begin(Request{Act: Shoot, HasDirection: true, Direction: 128})
	if refusal := runner.ask(Request{Act: Rest, Down: true}); refusal != items.None {
		t.Fatal(refusal)
	}
	for range shotTicks - 2 {
		if runner.run() || !runner.me().isSitting() {
			t.Fatal("does not sit")
		}
	}
	if !runner.run() || runner.me().isSitting() {
		t.Error("still sits")
	}
}

// Whoever comes back on a new connection does not stand still for what was before.
func TestComingBackAfterAShot(t *testing.T) {
	t.Parallel()
	runner := newRunner(t, archer(worn("star", "ranged", 5)))
	runner.begin(Request{Act: Shoot, HasDirection: true, Direction: 128})
	runner.enter(nil, Entry{})
	if runner.me().standsStill(runner.game.tick) {
		t.Error("still stands")
	}
}

// A talk that goes on does not let a creature walk earlier than its spell does.
func TestTalkingToWhoeverCasts(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	player := customer(t, game, 1, 1000)
	player.goTo(39.5, 1648.5)
	player.visitShop("priest")
	priest := player.me().shop.keeper.creature
	until := game.tick + castTicks - 1
	priest.stay(until)
	player.tick()
	if priest.listens != until {
		t.Error("stays", until-priest.listens, "ticks less")
	}
	for game.tick <= until {
		player.tick()
	}
	if priest.listens != game.tick+1 && priest.listens != game.tick {
		t.Error("does not listen any more")
	}
}

// In the pause between two arrows the archer runs, also after a press that is too early, and stops only to draw.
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
	if refusal := runner.ask(ahead); refusal != items.Interrupted {
		t.Fatal("too early:", refusal)
	}
	for runner.game.tick < ready-drawTicks-1 {
		if !runner.run() {
			t.Fatal("stands", ready-runner.game.tick, "ticks before the end of the pause")
		}
	}
	runner.begin(ahead)
	if !runner.me().isDrawing() || runner.me().facing != 128 {
		t.Fatal("does not draw, or looks to", runner.me().facing)
	}
	if ticks := runner.stands(); ticks != drawTicks+shotTicks-1 || runner.game.tick != ready+shotTicks {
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

// The same holds for a scroll. It turns whoever uses it, like all that lets
// something fly, but a spell that helps turns nobody.
func TestTurningToWhatFlies(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		weapon saved.Item
		does   func(runner *runner) Request
		facing uint8
	}{
		"a star":  {worn("star", "ranged", 5), func(*runner) Request { return Request{Act: Shoot} }, 128},
		"a wand":  {worn("dart_wand", "ranged", 1), func(*runner) Request { return Request{Act: Shoot} }, 128},
		"a spell": {worn("star", "ranged", 5), func(runner *runner) Request { return Request{Act: Cast, Spell: runner.spell("magic dart")} }, 128},
		"a scroll": {worn("dart_scroll", "", 1), func(runner *runner) Request {
			return Request{Act: UseItem, Item: one(runner.carried, "scroll").ID}
		}, 128},
		"a spell that helps": {worn("star", "ranged", 5), func(runner *runner) Request { return Request{Act: Cast, Spell: runner.spell("mend")} }, 64},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state := caster("secret_magic_dart", "secret_mend")
			state.Items = archer(test.weapon).Items
			runner := newRunner(t, state)
			rat := runner.game.awake[0].who
			rat.fighter.Damage, rat.fighter.MaxHealth, rat.fighter.health = 0, 1e9, 1e9
			runner.ask(Request{Act: Aim, Thing: runner.foe2()})
			runner.run()
			runner.me().late = 0
			east := Direction{X: 127}
			runner.visit.Steps(runner.last+3, []Direction{east, east, east})
			before := runner.me().at.X
			runner.begin(test.does(runner))
			first := runner.me().at.X - before
			for range 3 {
				runner.tick()
			}
			if walked := runner.me().at.X - before; first <= 0 || walked != 3*first {
				t.Error("has walked", walked, "after", first)
			}
			// The rat follows, so it is not quite in the south any more.
			if turn := int8(runner.me().facing - test.facing); turn < -32 || turn > 32 {
				t.Error("looks to", runner.me().facing)
			}
		})
	}
}

// An archer turns again to a target that has moved while the bow was drawn.
func TestTurningWithTheTarget(t *testing.T) {
	t.Parallel()
	runner := newRunner(t, archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 5)))
	rat, me := runner.game.awake[0].who, runner.me()
	rat.fighter.Damage, rat.fighter.MaxHealth, rat.fighter.health = 0, 1e9, 1e9
	runner.begin(Request{Act: Shoot, Thing: runner.foe2()})
	if me.facing != 128 {
		t.Fatal("draws to", me.facing)
	}
	for me.isDrawing() {
		rat.at.X, rat.at.Y = me.at.X-walk.UnitsPerTile, me.at.Y
		runner.tick()
	}
	if len(runner.shots()) != 1 || me.facing != 192 {
		t.Error("shoots over the shoulder:", me.facing)
	}
}

// Steps from the drawing do not count when a spell takes its place.
func TestStepsFromBeforeASpell(t *testing.T) {
	t.Parallel()
	state := caster("secret_magic_dart")
	state.Items = archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 5)).Items
	runner := newRunner(t, state)
	runner.begin(Request{Act: Shoot, HasDirection: true, Direction: 128})
	before := runner.me().at.X
	runner.me().late = -1 // So they are still there when the spell comes.
	east := Direction{X: 127}
	runner.visit.Steps(4, []Direction{east, east, east, east})
	runner.begin(Request{Act: Cast, Spell: runner.spell("magic dart"), HasDirection: true})
	if runner.me().isDrawing() || runner.me().lastStep == 4 {
		t.Fatal("still draws, or the last step is", runner.me().lastStep)
	}
	for range castTicks - 1 {
		runner.tick()
	}
	if runner.me().lastStep != 4 || runner.me().at.X != before {
		t.Error("has walked", runner.me().at.X-before, "by step", runner.me().lastStep)
	}
}

// Steps that wait when the arrow flies came while the archer stood, so they lead nowhere.
func TestStepsFromTheDrawing(t *testing.T) {
	t.Parallel()
	runner := newRunner(t, archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 5)))
	runner.begin(Request{Act: Shoot, HasDirection: true, Direction: 128})
	before := runner.me().at.X
	for range drawTicks - 1 {
		runner.tick()
	}
	runner.me().late = -1 // So they are still there in the tick of the arrow.
	east := Direction{X: 127}
	runner.visit.Steps(4, []Direction{east, east, east, east})
	runner.tick()
	if len(runner.shots()) != 1 || runner.me().lastStep == 4 {
		t.Fatal(len(runner.shots()), "shots; the last step is", runner.me().lastStep)
	}
	for range shotTicks - 1 {
		runner.tick()
	}
	if runner.me().lastStep != 4 || runner.me().at.X != before {
		t.Error("has walked", runner.me().at.X-before, "by step", runner.me().lastStep)
	}
}

// A shot right after a spell does not end its movement earlier.
func TestAShotAfterASpell(t *testing.T) {
	t.Parallel()
	state := caster("secret_magic_dart")
	state.Items = archer(worn("star", "ranged", 5)).Items
	runner := newRunner(t, state)
	runner.begin(Request{Act: Cast, Spell: runner.spell("magic dart"), HasDirection: true})
	until := runner.game.tick + castTicks
	runner.me().fighter.ready = 0
	runner.begin(Request{Act: Shoot, HasDirection: true})
	if len(runner.shots()) != 1 {
		t.Fatal("no shot")
	}
	if runner.stands(); runner.game.tick != until {
		t.Error("stands until", runner.game.tick, "instead of", until)
	}
}
