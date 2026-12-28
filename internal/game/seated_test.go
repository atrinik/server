package game

import (
	"testing"

	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

// west and north are where somebody faces.
const north, west = 0, 192

func seated(t *testing.T, age string, faces uint8) world.Creature {
	t.Helper()
	one := person(t, age)
	one.Sits, one.Faces, one.Wanders = true, faces, true
	return one
}

// People of every age sit from the start, stay where they are, and look where the
// world says.
func TestTownspeopleSit(t *testing.T) {
	t.Parallel()
	for age, faces := range map[string]uint8{"child": west, "teen": north, "adult": west} {
		one := seated(t, age, faces)
		one.Notices = 0
		game := newPlayground(t, spawnAt(beside(2, 0), one))
		hero := shooter(t, game, 1, arena, archer())
		hero.tick()
		thing, sitter := hero.others[hero.foe()], game.creature(0)
		if thing.Facing != faces || thing.Sitting.From == 0 || thing.Sitting.From != thing.Sitting.Seated || hero.sits[thing.ID] != sitter.sits {
			t.Fatalf("%s: %+v", age, thing)
		}
		since, home := sitter.sits, sitter.at
		for range 30 * ticksPerSecond {
			hero.tick()
		}
		if sitter.sits != since || sitter.at != home || sitter.facing != faces {
			t.Errorf("%s: sits %+v at %v and faces %d", age, sitter.sits, sitter.at, sitter.facing)
		}
	}
}

// Whoever has a reason to fight stands up before anything else, and sits down again
// once it is over.
func TestTownspeopleStandUpToFight(t *testing.T) {
	t.Parallel()
	for name, start := range map[string]func(game *Game, one, hero *character){
		"noticed a player": func(_ *Game, one, _ *character) { one.creature.kind.Notices = 3 },
		"was missed":       func(game *Game, one, hero *character) { one.provoke(game, hero) },
		"was hit": func(game *Game, one, hero *character) {
			one.takesBlow(1)
			one.provoke(game, hero)
		},
	} {
		kind := seated(t, "adult", west)
		kind.Notices = 0
		game := newPlayground(t, spawnAt(beside(3, 0), kind))
		hero := shooter(t, game, 1, arena, archer())
		hero.tick()
		id, one := hero.foe(), game.creature(0)
		home := one.at
		own := *one.creature.kind
		one.creature.kind = &own
		start(game, one, hero.me())
		for ticks := 0; one.creature.mood != hunting; ticks++ {
			if hero.tick(); ticks > ticksPerSecond {
				t.Fatal(name, "and does nothing")
			}
		}
		hero.tick()
		if one.isSitting() || hero.sits[id] != (Sitting{}) {
			t.Fatal(name, "and still sits", one.sits, hero.sits[id])
		}
		hero.until("it comes nearer", 2*ticksPerSecond, func() bool { return !isWithin(one.at, home, 0.5) })
		own.Notices = 0
		one.giveUp()
		hero.until("it sits again", 20*ticksPerSecond, one.isSitting)
		if hero.sits[id] != one.sits || one.sits.Seated != one.sits.From+sitDownTicks || one.facing != west || !isWithin(one.at, home, 1) {
			t.Errorf("%s: %+v, told %+v, faces %d at %v", name, one.sits, hero.sits[id], one.facing, one.at)
		}
	}
}

// Whoever loses the reason to fight at once still walks home on foot.
func TestTownspeopleDoNotSlideHome(t *testing.T) {
	t.Parallel()
	kind := seated(t, "adult", west)
	kind.Notices = 0
	game := newPlayground(t, spawnAt(beside(3, 0), kind))
	hero := shooter(t, game, 1, arena, archer())
	hero.tick()
	one := game.creature(0)
	one.at.X -= walk.UnitsPerTile * 4 / 5
	one.provoke(game, hero.me())
	one.giveUp()
	before := one.at
	hero.until("it is home", 5*ticksPerSecond, func() bool {
		if one.at != before && one.isSitting() {
			t.Fatal("it slides")
		}
		before = one.at
		return isWithin(one.at, one.creature.den.at, 0.15)
	})
}

// Who sleeps while nobody is there sits again when somebody comes.
func TestTownspeopleSitAfterSleep(t *testing.T) {
	t.Parallel()
	kind := seated(t, "adult", west)
	kind.Notices = 0
	game := newPlayground(t, spawnAt(beside(3, 0), kind))
	hero := shooter(t, game, 1, arena, archer())
	hero.tick()
	one := game.creature(0)
	one.provoke(game, hero.me())
	hero.tick()
	if one.isSitting() {
		t.Fatal("still sits")
	}
	hero.me().at.X += 200 * walk.UnitsPerTile
	hero.until("it sleeps", 5*ticksPerSecond, func() bool { return !one.creature.den.isAwake })
	if !one.isSitting() || one.sits.Seated > game.tick || one.facing != west || one.at != one.creature.den.at {
		t.Errorf("%+v in tick %d", one.sits, game.tick)
	}
}

func TestTalkingToWhoeverSits(t *testing.T) {
	t.Parallel()
	for _, sits := range []bool{false, true} {
		game, _ := newTown(t)
		one := talkWith(t, game, 1, place{plane: "overworld", x: 36.5, y: 1649.5}, nil)
		id, speaker := one.who("old woman"), (*character)(nil)
		for _, den := range game.awake {
			if den.who != nil && one.me().view.finds(den.who) == id {
				speaker = den.who
			}
		}
		if speaker.facing = 80; sits { // Nobody stands exactly there.
			speaker.sits = Sitting{From: 1, Seated: 1}
		}
		one.must(Request{Act: Talk, Thing: id})
		if one.speech == nil || (speaker.facing == 80) != sits || speaker.isSitting() != sits {
			t.Errorf("sits: %v, faces %d", sits, speaker.facing)
		}
	}
}
