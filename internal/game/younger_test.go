package game

import (
	"context"
	"sync"
	"testing"

	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

var loadYounger = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/younger.twpack")
})

// person is a child, a teen or an adult of a world that gives all three the same
// values, those of an enemy.
func person(t testing.TB, age string) world.Creature {
	t.Helper()
	places, err := loadYounger()
	if err != nil {
		t.Fatal(err)
	}
	for _, spawn := range places.Spawns() {
		for _, one := range spawn.Creatures {
			if places.Look(one.Look).Name == age {
				one.Weight, one.Wanders = 1, false
				return one
			}
		}
	}
	t.Fatal("nobody of the age", age)
	return world.Creature{}
}

func newPlayground(t testing.TB, spawns ...world.Spawn) *Game {
	t.Helper()
	places, err := loadYounger()
	if err != nil {
		t.Fatal(err)
	}
	game := New(Options{World: places, Seed: [2]uint64{1, 2}})
	clear(game.dens)
	for index := range spawns {
		spawns[index].Every = 60 * 60 * ticksPerSecond * TickTime
	}
	game.populate(spawns)
	for _, dens := range game.dens {
		for _, den := range dens {
			den.due = 1
		}
	}
	return game
}

// Each way to do harm, tried on somebody of each age. The adult shows that the way
// works at all. A new way to do harm belongs into this list.
func TestNobodyHarmsTheYounger(t *testing.T) {
	t.Parallel()
	use := func(hero *speaker, definition string) items.Refusal {
		for _, one := range hero.me().holding.stacks {
			if one.stack.Definition() == definition {
				return hero.ask(Request{Act: UseItem, Item: one.id})
			}
		}
		hero.Fatal("no", definition)
		return items.None
	}
	for name, harm := range map[string]struct {
		away float64
		try  func(hero *speaker, thing uint32, one *character) items.Refusal
		// isSilent: nothing is refused, because it is not aimed at anybody.
		isSilent bool
	}{
		"a strike": {1, func(hero *speaker, thing uint32, _ *character) items.Refusal {
			return hero.ask(Request{Act: Aim, Thing: thing, Attack: true})
		}, false},
		"a strike at whom one looks at": {1, func(hero *speaker, thing uint32, _ *character) items.Refusal {
			hero.ask(Request{Act: Aim, Attack: true})
			hero.ask(Request{Act: Aim, Thing: thing})
			return hero.ask(Request{Act: Aim, Thing: thing, Attack: true})
		}, false},
		"a strike that no request can ask for": {1, func(hero *speaker, _ uint32, one *character) items.Refusal {
			hero.me().hero.target, hero.me().hero.attacks = one, true
			return items.None
		}, true},
		"an arrow": {4, func(hero *speaker, thing uint32, _ *character) items.Refusal {
			return hero.ask(Request{Act: Shoot, Thing: thing})
		}, false},
		"an arrow in a direction": {4, func(hero *speaker, _ uint32, _ *character) items.Refusal {
			return hero.ask(Request{Act: Shoot, HasDirection: true, Direction: 64})
		}, true},
		"a spell": {4, func(hero *speaker, thing uint32, _ *character) items.Refusal {
			return hero.ask(Request{Act: Cast, Spell: hero.spell("magic dart"), Thing: thing})
		}, false},
		"a spell in a direction": {4, func(hero *speaker, _ uint32, _ *character) items.Refusal {
			return hero.ask(Request{Act: Cast, Spell: hero.spell("magic dart"), HasDirection: true, Direction: 64})
		}, true},
		"a scroll": {4, func(hero *speaker, thing uint32, _ *character) items.Refusal {
			hero.ask(Request{Act: Aim, Thing: thing})
			return use(hero, "dart_scroll")
		}, false},
	} {
		for _, age := range []string{"child", "teen", "adult"} {
			isYounger := age != "adult"
			t.Run(name+", "+age, func(t *testing.T) {
				t.Parallel()
				game := newPlayground(t, spawnAt(beside(harm.away, 0), person(t, age)))
				state := caster("secret_magic_dart")
				state.Items = archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 50), worn("dart_scroll", "", 1)).Items
				hero := shooter(t, game, 1, arena, state)
				hero.tick()
				thing, one := hero.foe(), game.creature(0)
				if seen := hero.others[thing]; seen.CanBeAttacked == isYounger || (seen.Health == 0) != isYounger {
					t.Fatalf("%+v", seen)
				}
				refusal := harm.try(hero, thing, one)
				if (refusal == items.WrongTarget) != (isYounger && !harm.isSilent) || refusal != items.None && refusal != items.WrongTarget {
					t.Fatal("the answer is", refusal)
				}
				isHit, home := false, one.at
				for range 10 * ticksPerSecond {
					hero.me().fighter.health = hero.me().fighter.MaxHealth
					for _, happened := range hero.fights {
						for _, hit := range happened.Hits {
							isHit = isHit || hit.On == thing
						}
					}
					hero.tick()
				}
				if isHit == isYounger || (one.fighter == nil) != isYounger {
					t.Error("is hit:", isHit)
				}
				if isYounger && (one.creature.mood != calm || one.at != home || one.hasLeft || hero.me().hero.hasFought) {
					t.Errorf("mood %d, at %v, was at %v", one.creature.mood, one.at, home)
				}
			})
		}
	}
}

// What is meant for an enemy behind a child flies past the child.
func TestShotsPassTheYounger(t *testing.T) {
	t.Parallel()
	for _, age := range []string{"child", "teen"} {
		enemy := person(t, "adult")
		enemy.StandsStill = true
		game := newPlayground(t, spawnAt(beside(2, 0), person(t, age)), spawnAt(beside(5, 0), enemy))
		hero := shooter(t, game, 1, arena, archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 50)))
		hero.tick()
		if refusal := hero.ask(Request{Act: Shoot, Thing: hero.foe2()}); refusal != items.None {
			t.Fatal(refusal)
		}
		if target := game.flights[0].target; target != game.creature(1) {
			t.Error("the arrow does not go to the enemy behind the", age)
		}
	}
}

// Creatures go for players, also where a child stands in the way.
func TestCreaturesLeaveTheYoungerAlone(t *testing.T) {
	t.Parallel()
	for _, age := range []string{"child", "teen"} {
		game := newPlayground(t, spawnAt(beside(1, 0), person(t, age)), spawnAt(beside(2, 0), person(t, "adult")))
		hero := shooter(t, game, 1, arena, archer())
		one, enemy, isStruck := game.creature(0), game.creature(1), false
		for range 20 * ticksPerSecond {
			hero.me().fighter.health = hero.me().fighter.MaxHealth
			hero.tick()
			if enemy.creature.target != nil && enemy.creature.target != hero.me() || one.creature.target != nil || one.creature.mood != calm || one.fighter != nil {
				t.Fatal("somebody is after the wrong one")
			}
			for _, happened := range hero.fights {
				for _, hit := range happened.Hits {
					if hit.On != hero.me_ {
						t.Fatalf("%+v", hit)
					}
					isStruck = true
				}
			}
		}
		if !isStruck {
			t.Error("the enemy did nothing, so this shows nothing")
		}
	}
}

// They walk as fast as the pictures of their steps are drawn for.
func TestThePaceOfTheYounger(t *testing.T) {
	t.Parallel()
	way := func(age string) float64 {
		game := newPlayground(t, spawnAt(beside(0, 3), person(t, age)))
		hero := shooter(t, game, 1, arena, archer())
		hero.tick()
		one := game.creature(0)
		one.creature.mood = calm
		before := one.at
		ground := one.creature.den.ground(game)
		at := before
		for range 2 * ticksPerSecond {
			at, _ = one.creature.calm.walker.Step(&ground, at, 127, 0)
		}
		return float64(at.X-before.X) / walk.UnitsPerTile
	}
	grown := way("adult")
	for age, pace := range map[string]float64{"child": 0.66, "teen": 0.88} {
		if part := way(age) / grown; part < pace-0.02 || part > pace+0.02 {
			t.Errorf("a %s walks at %.3f of the speed of an adult", age, part)
		}
	}
}
