package game

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
)

var loadShots = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/shots.twpack")
})

// newRange is a game with the people of the shooting world, or only these creatures.
func newRange(t testing.TB, spawns ...world.Spawn) *Game {
	t.Helper()
	places, err := loadShots()
	if err != nil {
		t.Fatal(err)
	}
	game := New(Options{World: places, Seed: [2]uint64{1, 2}})
	if len(spawns) == 0 {
		return game
	}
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

// prey is a rat of this world, with nothing special about it.
func prey(t testing.TB) world.Creature {
	t.Helper()
	places, err := loadShots()
	if err != nil {
		t.Fatal(err)
	}
	for _, spawn := range places.Spawns() {
		for _, one := range spawn.Creatures {
			if one.Fighter != nil && places.Look(one.Look).Name == "big rat" {
				one.Weight, one.Wanders = 1, false
				return one
			}
		}
	}
	t.Fatal("no rat")
	return world.Creature{}
}

func worn(definition, slot string, count int64) saved.Item {
	return saved.Item{Definition: definition, Count: count, Slot: slot}
}

func archer(list ...saved.Item) *saved.State {
	return &saved.State{Items: &saved.Items{List: list}}
}

func caster(spells ...string) *saved.State {
	state := archer()
	state.Spells = &saved.Spells{}
	for _, name := range spells {
		state.Spells.List = append(state.Spells.List, saved.Spell{Name: name})
	}
	return state
}

// at gives somebody a place to be.
func at(state *saved.State, place place) *saved.State {
	state.Self = &saved.Self{At: saved.Place{Plane: place.plane, Level: place.level, X: int32(place.x * unit), Y: int32(place.y * unit)}}
	return state
}

func shooter(t *testing.T, game *Game, id session.Character, place place, state *saved.State) *speaker {
	t.Helper()
	return talkWith(t, game, id, place, at(state, place))
}

// begin asks without waiting for an answer, and lets one tick pass.
func (speaker *speaker) begin(request Request) uint32 {
	speaker.Helper()
	speaker.request++
	request.Number = speaker.request
	speaker.visit.Ask(request)
	speaker.tick()
	return request.Number
}

// loose shoots, and waits until the shot is on its way or refused.
func (speaker *speaker) loose(request Request) items.Refusal {
	speaker.Helper()
	request.Act = Shoot
	number := speaker.begin(request)
	for range 60 {
		if speaker.answer != nil && speaker.answer.Request == number {
			return speaker.answer.Refusal
		}
		if refusal, isThere := speaker.laterAnswer(number); isThere {
			return refusal
		}
		speaker.tick()
	}
	speaker.Fatal("no answer to a shot")
	return items.None
}

// drawings are how long each drawing takes that began in this tick, by who
// draws.
func (speaker *speaker) drawings() map[uint32]uint32 {
	all := map[uint32]uint32{}
	for _, happened := range speaker.fights {
		for _, act := range happened.Acts {
			if act.Kind == draws {
				all[act.Thing] = act.Ticks
			} else if act.Ticks != 0 {
				speaker.Fatalf("%+v", act)
			}
		}
	}
	return all
}

// laterAnswer is the answer to a request that has waited, if it came in this tick.
func (speaker *speaker) laterAnswer(number uint32) (items.Refusal, bool) {
	for index := range speaker.updates {
		for _, answer := range speaker.updates[index].Later {
			if answer.Request == number {
				return answer.Refusal, true
			}
		}
	}
	return items.None, false
}

func (speaker *speaker) shots() []Shot {
	var all []Shot
	for index := range speaker.fights {
		all = append(all, speaker.fights[index].Shots...)
	}
	return all
}

// spell is the number of a spell by its name.
func (speaker *speaker) spell(name string) uint32 {
	speaker.Helper()
	index := slices.IndexFunc(speaker.me().own.known, func(one SpellState) bool { return one.Name == name })
	if index < 0 {
		speaker.Fatal("does not know", name)
	}
	return speaker.me().own.known[index].Number
}

func (speaker *speaker) countOf(name string) int64 {
	var count int64
	for _, one := range speaker.carried {
		if one.Name == name {
			count += one.Count
		}
	}
	return count
}

func lyingAt(game *Game, name string) int64 {
	var count int64
	for _, pile := range game.piles.heaps {
		for index := range pile.stacks {
			if view := pile.stacks[index].View(); view.Name == name {
				count += view.Count
			}
		}
	}
	return count
}

func TestABowShootsARat(t *testing.T) {
	t.Parallel()
	game := newRange(t, spawnAt(beside(6, 0), prey(t)))
	hero := shooter(t, game, 1, arena, archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 200)))
	watcher := shooter(t, game, 2, beside(0, 1), archer())
	hero.tick()
	foe := hero.foe2()
	if refusal := hero.ask(Request{Act: Shoot}); refusal != items.NoTarget {
		t.Fatal(refusal)
	}
	if refusal := hero.ask(Request{Act: Aim, Thing: foe}); refusal != items.None {
		t.Fatal(refusal)
	}
	if refusal := hero.loose(Request{}); refusal != items.None {
		t.Fatal(refusal)
	}
	shots := hero.shots()
	if len(shots) != 1 || shots[0].Image != "arrow.111" || shots[0].Animation != "arrow" || shots[0].Ticks != 8 || shots[0].From.X != int32(arena.x*unit) {
		t.Fatalf("%+v", shots)
	}
	if watcher.hear(); len(watcher.fights) != 2 || watcher.fights[0].Acts[0].Kind != draws {
		t.Fatalf("%+v", watcher.fights)
	}
	if seen := watcher.shots(); len(seen) != 1 || seen[0].Ticks != 8 {
		t.Fatalf("%+v", seen)
	}
	if hero.me().hero.busy != 0 || hero.me().fighter.ready-game.tick != 30 {
		t.Fatal("bow and arrow take 1.5 seconds, not", hero.me().fighter.ready-game.tick, "ticks")
	}
	if hero.countOf("arrow") != 199 || lyingAt(game, "arrow") != 0 {
		t.Fatal("the arrow is not in the air")
	}
	for range 7 {
		hero.tick()
		if len(hero.fights) > 0 {
			t.Fatal("it has arrived too early")
		}
	}
	hero.tick()
	if len(hero.fights) != 1 || len(hero.fights[0].Hits) != 1 || hero.fights[0].Hits[0].On != foe || lyingAt(game, "arrow") != 1 {
		t.Fatalf("%+v", hero.fights)
	}
	hero.until("the rat is dead", 2000, func() bool {
		if hero.others[foe].ID == 0 {
			return true
		}
		if game.tick >= hero.me().fighter.ready {
			hero.me().fighter.health = hero.me().fighter.MaxHealth
			hero.loose(Request{Thing: foe})
		}
		return false
	})
	if hero.skills["bow archery"].Experience == 0 || len(hero.skills) != 1 {
		t.Fatalf("%+v", hero.skills)
	}
	for range 20 {
		hero.tick()
	}
	if all := hero.countOf("arrow") + lyingAt(game, "arrow"); all != 200 {
		t.Fatal(all, "arrows of 200")
	}
}

// foe2 is the creature in sight that can be attacked.
func (speaker *speaker) foe2() uint32 {
	speaker.Helper()
	for id, one := range speaker.others {
		if one.CanBeAttacked {
			return id
		}
	}
	speaker.Fatal("no creature in sight")
	return 0
}

func TestWhatOneShootsWith(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		list    []saved.Item
		refusal items.Refusal
		item    string
		left    int64 // carried afterwards
		lies    int64
	}{
		"nothing":         {refusal: items.NothingToShoot},
		"a sword":         {list: []saved.Item{worn("sword", "weapon", 1)}, refusal: items.NothingToShoot},
		"no arrow":        {list: []saved.Item{worn("bow", "ranged", 1)}, refusal: items.NoAmmunition},
		"a bolt":          {list: []saved.Item{worn("bow", "ranged", 1), worn("bolt", "ammunition", 5)}, refusal: items.NoAmmunition, item: "bolt", left: 5},
		"arrows in bag":   {list: []saved.Item{worn("bow", "ranged", 1), worn("arrow", "", 5)}, refusal: items.NoAmmunition, item: "arrow", left: 5},
		"arrows":          {list: []saved.Item{worn("bow", "ranged", 1), worn("arrow", "ammunition", 2)}, item: "arrow", left: 1, lies: 1},
		"glass":           {list: []saved.Item{worn("bow", "ranged", 1), worn("glass_arrow", "ammunition", 2)}, item: "glass arrow", left: 1},
		"stars":           {list: []saved.Item{worn("star", "ranged", 3)}, item: "star", left: 2, lies: 1},
		"the last star":   {list: []saved.Item{worn("star", "ranged", 1)}, item: "star", lies: 1},
		"one comes back":  {list: []saved.Item{worn("returning_star", "ranged", 1)}, item: "returning star", left: 1},
		"one that breaks": {list: []saved.Item{{Definition: "returning_star", Count: 3, Slot: "ranged", Fields: saved.Fields{"weapon.break_chance_one_in": 1.0}}}, item: "returning star", left: 2},
		"unidentified":    {list: []saved.Item{{Definition: "returning_star", Count: 3, Slot: "ranged", Fields: saved.Fields{"is_identified": false}}}, item: "returning star", left: 3},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			game := newRange(t, spawnAt(beside(30, 0), prey(t)))
			hero := shooter(t, game, 1, arena, archer(test.list...))
			if refusal := hero.loose(Request{HasDirection: true, Direction: 0}); refusal != test.refusal {
				t.Fatal(refusal)
			}
			for range 40 {
				hero.tick()
			}
			if test.item != "" && (hero.countOf(test.item) != test.left || lyingAt(game, test.item) != test.lies) {
				t.Fatal(hero.countOf(test.item), "carried,", lyingAt(game, test.item), "on the ground")
			}
			if strings.HasPrefix(test.item, "returning") {
				hero.me().fighter.ready = 0
				if refusal := hero.ask(Request{Act: Shoot, HasDirection: true}); refusal != items.None || len(hero.carried) > 1 {
					t.Fatal("cannot be thrown again:", refusal, hero.carried)
				}
			}
		})
	}
}

// What comes back is neither lost nor there twice when its owner leaves or the
// server stops while it flies.
func TestLeavingWhileItFlies(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(game *Game){
		"leaves": func(game *Game) { game.Remove(1); game.Tick() },
		"stops": func(game *Game) {
			ended, stop := context.WithCancel(context.Background())
			stop()
			game.Run(ended)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			game := newRange(t, spawnAt(beside(30, 0), prey(t)))
			kept := &kept{states: map[session.Character]saved.State{}}
			hero := shooter(t, game, 1, arena, archer(worn("returning_star", "ranged", 1)))
			game.options.Save = kept.take
			if refusal := hero.ask(Request{Act: Shoot, HasDirection: true}); refusal != items.None {
				t.Fatal(refusal)
			}
			leave(game)
			if list := kept.states[1].Items.List; len(list) != 1 || list[0].Slot != "ranged" || list[0].Count != 1 {
				t.Fatalf("%+v", list)
			}
			for range 40 {
				game.Tick()
			}
			if lyingAt(game, "returning star") != 0 {
				t.Fatal("it is there twice")
			}
		})
	}
}

func TestDyingWhileShooting(t *testing.T) {
	t.Parallel()
	game := newRange(t, spawnAt(beside(8, 0), prey(t)))
	hero := shooter(t, game, 1, arena, archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 5)))
	hero.tick()
	foe := hero.foe2()
	hero.loose(Request{Thing: foe})
	hero.me().fighter.ready = 0
	second := hero.begin(Request{Act: Shoot, Thing: foe})
	game.die(hero.me(), nil)
	hero.me().hero.hasFought = false
	hero.tick()
	if refusal, isThere := hero.laterAnswer(second); !isThere || refusal != items.Interrupted {
		t.Fatal(refusal, isThere)
	}
	for range 40 {
		hero.tick()
		if _, isThere := hero.laterAnswer(second); isThere {
			t.Fatal("answered twice")
		}
	}
	if hero.countOf("arrow") != 4 || lyingAt(game, "arrow") != 1 || hero.me().hero.hasFought {
		t.Fatal(hero.countOf("arrow"), lyingAt(game, "arrow"))
	}
}

func TestWallsStopShots(t *testing.T) {
	t.Parallel()
	game := newRange(t, spawnAt(beside(1, 5.5), prey(t)))
	hero := shooter(t, game, 1, beside(1, 0), archer(worn("star", "ranged", 3)))
	hero.tick()
	// South of the arena is a wall, and the rat behind it.
	if refusal := hero.ask(Request{Act: Shoot, HasDirection: true, Direction: 128}); refusal != items.None {
		t.Fatal(refusal)
	}
	shots := hero.shots()
	if len(shots) != 1 || shots[0].To.Y >= int32(1655*unit) || shots[0].To.Y <= int32(1652.5*unit) {
		t.Fatalf("%+v", shots)
	}
	if game.flights[0].target != nil {
		t.Fatal("it goes through the wall")
	}
	for range 20 {
		hero.tick()
	}
	if lyingAt(game, "star") != 1 {
		t.Fatal("the star is gone")
	}
}

func TestTheFirstOneInTheWayIsHit(t *testing.T) {
	t.Parallel()
	game := newRange(t, spawnAt(beside(3, 0.2), prey(t)), spawnAt(beside(6, 0), prey(t)))
	hero := shooter(t, game, 1, arena, archer(worn("star", "ranged", 3)))
	friend := shooter(t, game, 2, beside(1.5, 0), archer())
	hero.tick()
	far := uint32(0)
	for id, one := range hero.others {
		if one.CanBeAttacked && one.Position.X > int32((arena.x+5)*unit) {
			far = id
		}
	}
	if refusal := hero.ask(Request{Act: Shoot, Thing: far}); refusal != items.None {
		t.Fatal(refusal)
	}
	if target := game.flights[0].target; target == nil || target.at.X > int64((arena.x+4)*unit) {
		t.Fatal("not the first one")
	}
	// Nobody shoots at people, or at things.
	if refusal := hero.ask(Request{Act: Shoot, Thing: hero.numberOf(friend)}); refusal != items.WrongTarget {
		t.Fatal(refusal)
	}
	if refusal := hero.ask(Request{Act: Shoot, Thing: hero.me_}); refusal != items.WrongTarget {
		t.Fatal(refusal)
	}
	if refusal := hero.ask(Request{Act: Shoot, Thing: 9999}); refusal != items.Gone {
		t.Fatal(refusal)
	}
}

func (speaker *speaker) numberOf(other *speaker) uint32 { return speaker.me().view.finds(other.me()) }

// Nothing waits for the last action to be over, and what comes too early changes
// nothing.
func TestAShotThatComesTooEarly(t *testing.T) {
	t.Parallel()
	bolts := saved.Fields{"weapon.ammunition_type": "bolts"}
	ahead := Request{Act: Shoot, HasDirection: true}
	for name, test := range map[string]struct {
		list    []saved.Item
		request func(hero *speaker) Request
		early   uint32 // so much earlier it can come
	}{
		"a bow":      {[]saved.Item{worn("bow", "ranged", 1), worn("arrow", "ammunition", 9)}, func(*speaker) Request { return ahead }, drawTicks},
		"a crossbow": {[]saved.Item{{Definition: "bow", Count: 1, Slot: "ranged", Fields: bolts}, worn("bolt", "ammunition", 9)}, func(*speaker) Request { return ahead }, 0},
		"a star":     {[]saved.Item{worn("star", "ranged", 9)}, func(*speaker) Request { return ahead }, 0},
		"a wand":     {[]saved.Item{worn("dart_wand", "ranged", 1)}, func(*speaker) Request { return ahead }, 0},
		"a spell": {nil, func(hero *speaker) Request {
			return Request{Act: Cast, Spell: hero.spell("magic dart"), HasDirection: true}
		}, 0},
		"a helping spell": {nil, func(hero *speaker) Request { return Request{Act: Cast, Spell: hero.spell("mend")} }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			game := newRange(t, spawnAt(beside(30, 0), prey(t)))
			state := caster("secret_magic_dart", "secret_mend")
			state.Items = archer(test.list...).Items
			hero := shooter(t, game, 1, arena, state)
			hero.tick()
			if refusal := hero.ask(Request{Act: Rest, Down: true}); refusal != items.None {
				t.Fatal(refusal)
			}
			me, request := hero.me(), test.request(hero)
			me.fighter.ready = game.tick + test.early + 5
			ready, mana, carried := me.fighter.ready, me.hero.mana, me.carried
			for game.tick < ready-test.early-1 { // The request is handled in the coming tick.
				if refusal := hero.ask(request); refusal != items.Interrupted {
					t.Fatal(ready-game.tick, "ticks too early:", refusal)
				}
				if !me.isSitting() || me.isDrawing() || me.fighter.ready != ready || me.hero.mana < mana || me.carried != carried || len(hero.shots())+len(hero.drawings())+len(hero.fights) != 0 {
					t.Fatal("something has come of it")
				}
			}
			// None of them comes back later.
			for range 10 + drawTicks {
				if hero.tick(); len(hero.fights) != 0 {
					t.Fatal("it has waited")
				}
			}
			me.fighter.ready = game.tick + 1 + test.early
			hero.begin(request)
			if me.fighter.ready == game.tick && !me.isDrawing() || me.isSitting() {
				t.Error("nothing comes of one that is not too early")
			}
		})
	}
}

// What else is wrong counts more than that it is too early.
func TestTooEarlyForAnotherReason(t *testing.T) {
	t.Parallel()
	hero := shooter(t, newRange(t, spawnAt(beside(30, 0), prey(t))), 1, arena, caster("secret_magic_dart"))
	hero.tick()
	dart := Request{Act: Cast, Spell: hero.spell("magic dart")}
	hero.me().fighter.ready = hero.game.tick + 10
	if refusal := hero.ask(dart); refusal != items.NoTarget {
		t.Error("nobody to hit:", refusal)
	}
	hero.me().hero.mana, dart.HasDirection = 0, true
	if refusal := hero.ask(dart); refusal != items.TooLittleMana {
		t.Error("no mana:", refusal)
	}
}

// A bow that is drawn in the pause does not make room for anything else before
// that is over.
func TestASpellWhileDrawingInThePause(t *testing.T) {
	t.Parallel()
	state := caster("secret_magic_dart")
	state.Items = archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 9)).Items
	hero := shooter(t, newRange(t, spawnAt(beside(30, 0), prey(t))), 1, arena, state)
	hero.tick()
	hero.me().fighter.ready = hero.game.tick + 5
	number := hero.begin(Request{Act: Shoot, HasDirection: true})
	dart := Request{Act: Cast, Spell: hero.spell("magic dart"), HasDirection: true}
	if refusal := hero.ask(dart); refusal != items.Interrupted || !hero.me().isDrawing() {
		t.Fatal("too early, and the bow is drawn:", refusal, hero.me().isDrawing())
	}
	hero.until("the arrow", drawTicks, func() bool { return len(hero.shots()) == 1 })
	if refusal, isThere := hero.laterAnswer(number); !isThere || refusal != items.None {
		t.Error(refusal, isThere)
	}
}

// The next blow comes as soon as the last one is over, so whoever strikes has to
// stop before they can cast. A bow can be drawn at the end of the pause.
func TestCastingInAMelee(t *testing.T) {
	t.Parallel()
	state := caster("secret_mend")
	state.Items = archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 9)).Items
	hero := shooter(t, newRange(t, spawnAt(beside(1, 0), prey(t))), 1, arena, state)
	hero.tick()
	me, rat := hero.me(), hero.game.awake[0].who
	rat.fighter.MaxHealth, rat.fighter.health, rat.fighter.Damage = 1e9, 1e9, 0
	mend := Request{Act: Cast, Spell: hero.spell("mend")}
	hero.ask(Request{Act: Aim, Thing: hero.foe2(), Attack: true})
	hero.until("a blow", 5, func() bool { return me.act == strikes && me.fighter.ready > hero.game.tick })
	blows, last := 0, me.struck
	for range 100 {
		if refusal := hero.ask(mend); refusal != items.Interrupted {
			t.Fatal("casts between two blows:", refusal)
		}
		if me.struck != last {
			blows, last = blows+1, me.struck
		}
	}
	if blows < 2 {
		t.Fatal("only", blows, "blows")
	}
	// The bow.
	for me.fighter.ready-hero.game.tick != drawTicks+1 {
		hero.tick()
	}
	ready, last := me.fighter.ready, me.struck
	hero.begin(Request{Act: Shoot, HasDirection: true, Direction: 192})
	if !me.isDrawing() || me.struck != last && me.act != draws {
		t.Fatal("does not draw")
	}
	hero.until("the arrow", drawTicks+1, func() bool { return len(hero.shots()) == 1 })
	if hero.game.tick != ready || me.act != shoots {
		t.Error("the arrow flies", hero.game.tick-ready, "ticks after the pause")
	}
	// Whoever stops can cast when the pause is over.
	hero.ask(Request{Act: Aim, Thing: hero.foe2()})
	for hero.game.tick < me.fighter.ready-1 {
		if refusal := hero.ask(mend); refusal != items.Interrupted {
			t.Fatal("too early:", refusal)
		}
	}
	if refusal := hero.ask(mend); refusal != items.None {
		t.Error("cannot cast after stopping:", refusal)
	}
}

// Whoever has just arrived shoots when the page knows the place.
func TestShootingOnArrival(t *testing.T) {
	t.Parallel()
	hero := shooter(t, newRange(t, spawnAt(beside(30, 0), prey(t))), 1, arena, archer(worn("star", "ranged", 9)))
	hero.me().arrive()
	if refusal := hero.ask(Request{Act: Shoot, HasDirection: true}); refusal != items.Interrupted || len(hero.shots()) != 0 {
		t.Fatal("before the page knows the place:", refusal)
	}
	if refusal := hero.ask(Request{Act: Shoot, HasDirection: true}); refusal != items.None || len(hero.shots()) != 1 {
		t.Fatal(refusal)
	}
}

// TestDrawingABow has an archer who shoots, presses in the pause and shoots after
// it, and somebody who watches.
func TestDrawingABow(t *testing.T) {
	t.Parallel()
	game := newRange(t, spawnAt(beside(6, 0), prey(t)))
	hero := shooter(t, game, 1, arena, archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 20)))
	watcher := shooter(t, game, 2, beside(0, 1), archer())
	hero.tick()
	watcher.hear()
	tick := func() { hero.tick(); watcher.hear() }
	ahead := Request{Act: Shoot, HasDirection: true, Direction: 0}
	// flies lets time pass until the arrow flies, and returns the tick.
	flies := func(number uint32) uint32 {
		t.Helper()
		for range drawTicks {
			if len(hero.shots())+len(watcher.shots()) > 0 {
				t.Fatal("it flies too early")
			}
			tick()
			if len(hero.drawings()) > 0 {
				t.Fatal("it is drawn twice")
			}
		}
		refusal, isThere := hero.laterAnswer(number)
		if !isThere || refusal != items.None || len(hero.shots()) != 1 || len(watcher.shots()) != 1 {
			t.Fatal(refusal, isThere, len(hero.shots()), len(watcher.shots()))
		}
		return game.tick
	}
	begins := func() {
		t.Helper()
		if own, seen := hero.drawings(), watcher.drawings(); own[hero.me_] != drawTicks || seen[watcher.numberOf(hero)] != drawTicks {
			t.Fatal("it is not drawn:", own, seen)
		}
	}

	// The first is drawn at once.
	number := hero.begin(ahead)
	watcher.hear()
	begins()
	if hero.countOf("arrow") != 20 || hero.me().hero.busy != 0 || hero.own.Busy != 0 {
		t.Fatal("the arrow is gone before it flies, or the pause begins")
	}
	first := flies(number)
	if hero.countOf("arrow") != 19 || hero.me().fighter.ready != first+30 {
		t.Fatal(hero.countOf("arrow"), "arrows; the pause takes", hero.me().fighter.ready-first)
	}

	// One in the pause is refused, but its end is enough to draw the bow.
	for game.tick < first+29-drawTicks {
		if refusal := hero.ask(ahead); refusal != items.Interrupted || len(hero.drawings()) > 0 {
			t.Fatal(refusal, "at", game.tick-first)
		}
		watcher.hear()
	}
	number = hero.begin(ahead)
	watcher.hear()
	begins()
	if second := flies(number); second != first+30 {
		t.Fatal("the next arrow comes after", second-first)
	}
	// One that comes a little later takes its time all the same.
	last := game.tick
	for game.tick < last+27 {
		tick()
	}
	number = hero.begin(ahead)
	watcher.hear()
	begins()
	if third := flies(number); third != last+28+drawTicks {
		t.Fatal("it has flown after", third-last)
	}
}

// Everybody turns to where the arrow is to go when the drawing begins, and again
// when that changes.
func TestTurningToDraw(t *testing.T) {
	t.Parallel()
	game := newRange(t, spawnAt(beside(6, 0), prey(t)))
	hero := shooter(t, game, 1, arena, archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 20)))
	for range stoppedTicks + 1 {
		hero.tick()
	}
	looks := func(want uint8) {
		t.Helper()
		if facing := hero.me().facing; facing != want || len(hero.shots()) != 0 {
			t.Error("looks to", facing, "instead of", want)
		}
	}
	hero.begin(Request{Act: Shoot, Thing: hero.foe2()})
	looks(64)
	hero.begin(Request{Act: Shoot, HasDirection: true, Direction: 192})
	looks(192)
	hero.begin(Request{Act: Shoot, HasDirection: true, Direction: 195}) // Every little turn counts.
	looks(195)
	// So does whoever has walked until then.
	hero.me().idle = 0
	hero.begin(Request{Act: Shoot, HasDirection: true, Direction: 0})
	looks(0)
	hero.until("the arrow", drawTicks, func() bool { return len(hero.shots()) == 1 })
	if hero.me().facing != 0 {
		t.Error("shoots over the shoulder:", hero.me().facing)
	}
}

// TestWhatEndsADrawing says when an arrow flies all the same. None is ever lost.
func TestWhatEndsADrawing(t *testing.T) {
	t.Parallel()
	const quiver = 20
	change := func(hero *speaker, definition string, how func(carried *items.Carried, key uint64) (*items.Carried, items.Refusal)) {
		index := slices.IndexFunc(hero.me().carried.Stacks, func(stack items.Stack) bool { return stack.Definition() == definition })
		after, refusal := how(hero.me().carried, hero.me().carried.Stacks[index].Key)
		if refusal != items.None {
			hero.Fatal(refusal)
		}
		hero.me().carried = after
	}
	takeOff := func(hero *speaker, definition string) {
		change(hero, definition, func(carried *items.Carried, key uint64) (*items.Carried, items.Refusal) { return carried.TakeOff(key) })
	}
	wear := func(hero *speaker, definition string) {
		change(hero, definition, func(carried *items.Carried, key uint64) (*items.Carried, items.Refusal) {
			return carried.Wear(&hero.game.piles.keys, key, 0, 1)
		})
	}
	for name, test := range map[string]struct {
		happens func(hero *speaker)
		refusal items.Refusal
		isAway  bool // nobody hears the answer
	}{
		"nothing": {happens: func(*speaker) {}},
		"walking": {happens: func(hero *speaker) { hero.steps(1, -127) }},
		"a hit": {happens: func(hero *speaker) {
			hero.me().hero.hurts = append(hero.me().hero.hurts, hurt{1000, fight.Percents{fight.Internal: 100}})
		}},
		"no more target":    {happens: func(hero *speaker) { hero.me().hero.target = nil }},
		"the target dies":   {happens: func(hero *speaker) { hero.game.slay(hero.game.awake[0].who) }, refusal: items.Gone},
		"sitting down":      {happens: func(hero *speaker) { hero.ask(Request{Act: Rest, Down: true}) }, refusal: items.Interrupted},
		"death":             {happens: func(hero *speaker) { hero.game.die(hero.me(), nil) }, refusal: items.Interrupted},
		"another place":     {happens: func(hero *speaker) { hero.me().arrive() }, refusal: items.Interrupted},
		"the bow put away":  {happens: func(hero *speaker) { takeOff(hero, "bow") }, refusal: items.NothingToShoot},
		"no arrows":         {happens: func(hero *speaker) { takeOff(hero, "arrow") }, refusal: items.NoAmmunition},
		"stars instead":     {happens: func(hero *speaker) { wear(hero, "star") }, refusal: items.Interrupted},
		"a lost connection": {happens: func(hero *speaker) { hero.game.Leave(hero.visit) }, isAway: true},
		"a new shot":        {happens: func(hero *speaker) { hero.begin(Request{Act: Shoot, HasDirection: true}) }, refusal: items.Interrupted},
		"a spell in between": {happens: func(hero *speaker) {
			hero.begin(Request{Act: Cast, Spell: hero.spell("magic dart"), HasDirection: true})
		}, refusal: items.Interrupted},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			game := newRange(t, spawnAt(beside(6, 0), prey(t)))
			state := caster("secret_magic_dart")
			state.Items = archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", quiver), worn("star", "", 5)).Items
			hero := shooter(t, game, 1, arena, state)
			hero.tick()
			foe := hero.foe2()
			number := hero.begin(Request{Act: Shoot, Thing: foe})
			begun := game.tick
			if hero.drawings()[hero.me_] != drawTicks {
				t.Fatal("no drawing")
			}
			hero.tick()
			if name == "no more target" {
				hero.must(Request{Act: Aim, Thing: foe})
			}
			test.happens(hero)
			shots, arrows, isAnswered := 0, 0, test.isAway
			hear := func() {
				if refusal, isThere := hero.laterAnswer(number); isThere {
					if isAnswered || refusal != test.refusal {
						t.Fatal("answered with", refusal)
					}
					isAnswered = true
					if refusal == items.Interrupted && game.tick >= begun+drawTicks {
						t.Error("the answer comes only when the arrow would fly")
					}
				}
				for _, shot := range hero.shots() {
					if shots++; shot.Animation == "arrow" {
						if arrows++; game.tick != begun+drawTicks {
							t.Error("it flies after", game.tick-begun)
						}
					}
				}
			}
			hear()
			for range 60 {
				if test.isAway {
					game.Tick()
					continue
				}
				hero.tick()
				if hear(); len(hero.drawings()) > 0 {
					t.Error("it is drawn again")
				}
			}
			if name == "walking" && hero.me().at.X != int64(arena.x*unit) {
				t.Error("somebody walks and draws")
			}
			isShot := 0
			if test.refusal == items.None && !test.isAway || name == "a new shot" {
				isShot = 1
			}
			if left := int64(0); !isAnswered || arrows != isShot {
				t.Error("answered:", isAnswered, "arrows:", arrows)
			} else {
				for index := range hero.me().carried.Stacks {
					if stack := &hero.me().carried.Stacks[index]; stack.Definition() == "arrow" {
						left += stack.Count
					}
				}
				if left != quiver-int64(isShot) || lyingAt(game, "arrow") != int64(isShot) || lyingAt(game, "star") != 0 {
					t.Error(left, "arrows left,", lyingAt(game, "arrow"), "on the ground")
				}
			}
			if name == "a spell in between" && shots != 1 {
				t.Error("no spell")
			}
		})
	}
}

// Only a bow is drawn. Everything else flies in the tick in which it is asked for.
func TestWhatIsNotDrawn(t *testing.T) {
	t.Parallel()
	bolts := saved.Fields{"weapon.ammunition_type": "bolts"}
	for name, list := range map[string][]saved.Item{
		"a crossbow": {{Definition: "bow", Count: 1, Slot: "ranged", Fields: bolts}, worn("bolt", "ammunition", 5)},
		"a star":     {worn("star", "ranged", 5)},
		"a wand":     {worn("dart_wand", "ranged", 1)},
	} {
		game := newRange(t, spawnAt(beside(30, 0), prey(t)))
		hero := shooter(t, game, 1, arena, archer(list...))
		if refusal := hero.ask(Request{Act: Shoot, HasDirection: true}); refusal != items.None || len(hero.shots()) != 1 || len(hero.drawings()) != 0 {
			t.Error(name, refusal, len(hero.shots()), hero.drawings())
		}
		for range 100 {
			if hero.tick(); len(hero.drawings()) != 0 {
				t.Error(name, "is drawn")
			}
		}
	}
}

// Whoever draws a bow does nothing else.
func TestNothingElseWhileDrawing(t *testing.T) {
	t.Parallel()
	game := newRange(t, spawnAt(beside(1, 0), prey(t)))
	hero := shooter(t, game, 1, arena, archer(worn("bow", "ranged", 1), worn("arrow", "ammunition", 20), worn("dart_scroll", "", 2)))
	hero.tick()
	foe := hero.foe2()
	hero.begin(Request{Act: Shoot, Thing: foe})
	if refusal := hero.ask(Request{Act: Aim, Thing: foe, Attack: true}); refusal != items.None {
		t.Fatal(refusal)
	}
	if refusal := hero.ask(Request{Act: UseItem, Item: one(hero.carried, "scroll").ID}); refusal != items.NotPossible {
		t.Fatal("a scroll:", refusal)
	}
	for hero.me().isDrawing() {
		for _, happened := range hero.fights {
			for _, act := range happened.Acts {
				if act.Thing == hero.me_ {
					t.Fatalf("%+v", act)
				}
			}
		}
		hero.tick()
	}
	if len(hero.shots()) != 1 {
		t.Fatal("no arrow")
	}
	hero.until("it strikes", 40, func() bool {
		return slices.ContainsFunc(hero.fights, func(happened Fight) bool {
			return slices.Contains(happened.Acts, Acted{Thing: hero.me_, Kind: strikes})
		})
	})
}

func TestASpellHitsARat(t *testing.T) {
	t.Parallel()
	game := newRange(t, spawnAt(beside(8, 0), prey(t)))
	hero := shooter(t, game, 1, arena, caster("secret_magic_dart", "secret_comets", "unknown_spell"))
	hero.tick()
	dart, foe := hero.spell("magic dart"), hero.foe2()
	if known := hero.me().own.known[0]; known.Mana != 4 || known.Tiles != 12 || len(hero.me().own.known) != 2 {
		t.Fatalf("%+v", known)
	}
	if refusal := hero.ask(Request{Act: Cast, Spell: 99, Thing: foe}); refusal != items.Gone {
		t.Fatal(refusal)
	}
	if refusal := hero.ask(Request{Act: Cast, Spell: dart}); refusal != items.NoTarget {
		t.Fatal(refusal)
	}
	if refusal := hero.ask(Request{Act: Cast, Spell: hero.spell("comet"), Thing: foe}); refusal != items.NotPossible {
		t.Fatal(refusal)
	}
	if refusal := hero.ask(Request{Act: Cast, Spell: dart, Thing: foe}); refusal != items.None {
		t.Fatal(refusal)
	}
	if hero.own.Vitals.Mana != 12 || hero.me().fighter.ready-game.tick != 20 || len(hero.shots()) != 1 || hero.shots()[0].Image != "dart.111" ||
		!slices.Contains(hero.fights[0].Acts, Acted{Thing: hero.me_, Kind: casts}) {
		t.Fatalf("%+v %+v", hero.own.Vitals, hero.fights)
	}
	hero.until("it is dead", 400, func() bool {
		if hero.others[foe].ID == 0 {
			return true
		}
		if game.tick >= hero.me().fighter.ready {
			hero.me().hero.mana, hero.me().fighter.health = hero.me().fighter.MaxMana, hero.me().fighter.MaxHealth
			hero.ask(Request{Act: Cast, Spell: dart, Thing: foe})
			for _, happened := range hero.fights {
				for _, hit := range happened.Hits {
					if hit.By == hero.me_ && hit.Result != uint8(Hurt) {
						t.Fatal("a spell misses")
					}
				}
			}
		}
		return false
	})
	if hero.skills["wizardry spells"].Experience == 0 {
		t.Fatalf("%+v", hero.skills)
	}
	hero.me().hero.mana, hero.me().fighter.ready = 3000, 0
	if refusal := hero.ask(Request{Act: Cast, Spell: dart, HasDirection: true}); refusal != items.TooLittleMana {
		t.Fatal(refusal)
	}
}

func TestMending(t *testing.T) {
	t.Parallel()
	game := newRange(t, spawnAt(beside(30, 0), prey(t)))
	hero := shooter(t, game, 1, arena, caster("secret_mend", "secret_antidote"))
	friend := shooter(t, game, 2, beside(1, 0), archer())
	away := shooter(t, game, 3, beside(-5, 0), archer())
	hero.tick()
	hero.hear()
	mend := hero.spell("mend")
	cast := func(to uint32) items.Refusal {
		hero.me().fighter.ready, hero.me().hero.mana = 0, hero.me().fighter.MaxMana
		return hero.ask(Request{Act: Cast, Spell: mend, Thing: to})
	}
	hero.me().fighter.health, friend.me().fighter.health = 1000, 31_000
	if refusal := cast(0); refusal != items.None || hero.me().fighter.health < 9000 || hero.me().fighter.health > 14_000 {
		t.Fatal(refusal, hero.me().fighter.health)
	}
	if refusal := cast(hero.numberOf(friend)); refusal != items.None || friend.me().fighter.health != 32_000 {
		t.Fatal(refusal, friend.me().fighter.health)
	}
	// Nobody learns how much another one has missed.
	if len(hero.fights) == 0 || len(hero.fights[0].Hits) != 1 || hero.fights[0].Hits[0].Amount < 8 || hero.fights[0].Hits[0].Result != uint8(Healed) {
		t.Fatalf("%+v", hero.fights)
	}
	friend.me().fighter.health, hero.me().fighter.ready, hero.me().hero.mana = 1000, 0, hero.me().fighter.MaxMana
	hero.ask(Request{Act: Aim, Thing: hero.numberOf(friend)})
	if refusal := hero.ask(Request{Act: Cast, Spell: mend, HasDirection: true}); refusal != items.None || friend.me().fighter.health < 9000 {
		t.Fatal(refusal, "a direction counts more than a player")
	}
	if refusal := cast(hero.numberOf(away)); refusal != items.OutOfReach {
		t.Fatal(refusal)
	}
	friend.me().fighter.poison.add(9000, nil, "")
	hero.me().fighter.ready, hero.me().hero.mana = 0, hero.me().fighter.MaxMana
	if refusal := hero.ask(Request{Act: Cast, Spell: hero.spell("antidote"), Thing: hero.numberOf(friend)}); refusal != items.None || friend.me().fighter.poison.left != 0 {
		t.Fatal(refusal)
	}
}

func TestScrollsPotionsAndWands(t *testing.T) {
	t.Parallel()
	game := newRange(t, spawnAt(beside(6, 0), prey(t)))
	hero := shooter(t, game, 1, arena, archer(worn("dart_wand", "ranged", 1), worn("mend_scroll", "", 2), worn("dart_scroll", "", 1), worn("comet_scroll", "", 1),
		worn("antidote_potion", "", 1), worn("dull_potion", "", 1)))
	hero.tick()
	foe, me := hero.foe2(), hero.me()
	use := func(definition string) items.Refusal {
		for _, one := range me.holding.stacks {
			if one.stack.Definition() == definition {
				return hero.ask(Request{Act: UseItem, Item: one.id})
			}
		}
		t.Fatal("no", definition)
		return items.None
	}
	me.fighter.health = 1000
	if refusal := use("mend_scroll"); refusal != items.None || me.fighter.health < 9000 || hero.own.Vitals.Mana != 16 {
		t.Fatal(refusal, me.fighter.health)
	}
	me.fighter.poison.add(9000, nil, "")
	if refusal := use("antidote_potion"); refusal != items.None || me.fighter.poison.left != 0 {
		t.Fatal(refusal)
	}
	for _, definition := range []string{"comet_scroll", "dull_potion"} {
		if refusal := use(definition); refusal != items.CannotUse {
			t.Fatal(definition, refusal)
		}
	}
	if refusal := use("dart_scroll"); refusal != items.NoTarget {
		t.Fatal(refusal)
	}
	hero.ask(Request{Act: Aim, Thing: foe})
	if refusal := use("dart_scroll"); refusal != items.None || len(hero.shots()) != 1 {
		t.Fatal(refusal)
	}
	if len(me.carried.Stacks) != 4 {
		t.Fatal(len(me.carried.Stacks), "stacks are left")
	}
	for range 2 {
		me.fighter.ready = 0
		if refusal := hero.ask(Request{Act: Shoot, HasDirection: true}); refusal != items.None || len(hero.shots()) != 1 || hero.own.Vitals.Mana != 16 {
			t.Fatal(refusal)
		}
	}
	me.fighter.ready = 0
	if refusal := hero.ask(Request{Act: Shoot, HasDirection: true}); refusal != items.NoAmmunition {
		t.Fatal(refusal)
	}
}

func TestLearning(t *testing.T) {
	t.Parallel()
	game := newRange(t)
	kept := &kept{states: map[session.Character]saved.State{}}
	state := at(archer(), place{"overworld", 0, 43.5, 1650.5})
	state.Self.Money = 12_000
	hero := talkWith(t, game, 1, place{}, state)
	hero.who("teacher")
	game.options.Save = kept.take
	hero.visitShop("teacher")
	if refusal := hero.buy("hard dart", 1); refusal != items.LevelTooLow {
		t.Fatal(refusal)
	}
	if refusal := hero.buy("comet", 1); refusal != items.NotPossible {
		t.Fatal(refusal)
	}
	if refusal := hero.buy("magic dart", 2); refusal != items.NotPossible || hero.money != 12_000 {
		t.Fatal(refusal)
	}
	if refusal := hero.buy("magic dart", 1); refusal != items.None {
		t.Fatal(refusal)
	}
	if one := kept.states[1]; one.Self.Money != 6000 || !one.Spells.Knows("secret_magic_dart") {
		t.Fatal("money and spell are not saved together")
	}
	if number := hero.spell("magic dart"); number != hero.offered("magic dart").Spell.Number {
		t.Fatal("another number")
	}
	if refusal := hero.buy("magic dart", 1); refusal != items.AlreadyKnown || hero.money != 6000 {
		t.Fatal(refusal)
	}
	if hero.me().knows("secret_mend") {
		t.Fatal("knows it already")
	}
	hero.must(Request{Act: Talk, Thing: hero.who("teacher")})
	hero.must(Request{Act: AnswerTalk, Speech: hero.speech.Number, Choice: 1})
	if len(hero.speech.Parts) != 1 || hero.speech.Parts[0].Text != "You have learned to mend." || !kept.states[1].Spells.Knows("secret_mend") {
		t.Fatalf("%+v", hero.speech)
	}
	hero.must(Request{Act: Talk, Thing: hero.who("teacher")})
	if hero.speech.Parts[0].Text != "You know it." {
		t.Fatalf("%+v", hero.speech)
	}
	hero.me().fighter.health = 1000
	hero.must(Request{Act: AnswerTalk, Speech: hero.speech.Number, Choice: 2})
	if hero.me().fighter.health < 9000 {
		t.Fatal("not healed")
	}
	hero.must(Request{Act: Talk, Thing: hero.who("teacher")})
	if refusal := hero.ask(Request{Act: AnswerTalk, Speech: hero.speech.Number, Choice: 3}); refusal != items.NotPossible || hero.me().knows("secret_comets") {
		t.Fatal(refusal)
	}
}

func TestQuickSlots(t *testing.T) {
	t.Parallel()
	game := newRange(t, spawnAt(beside(30, 0), prey(t)))
	kept := &kept{states: map[session.Character]saved.State{}}
	state := caster("secret_magic_dart", "secret_mend")
	state.Items.List = []saved.Item{worn("apple", "", 2), worn("mend_scroll", "", 2), worn("star", "ranged", 1)}
	hero := shooter(t, game, 1, arena, state)
	game.options.Save = kept.take
	slots := map[uint8]SlotState{}
	follow := func() {
		for index := range hero.updates {
			if own := hero.updates[index].Own; own != nil {
				if own.IsStart {
					clear(slots)
				}
				for _, one := range own.Slots {
					slots[one.Slot] = one
				}
			}
		}
	}
	item := func(definition string) uint32 {
		for _, one := range hero.me().holding.stacks {
			if one.stack.Definition() == definition {
				return one.id
			}
		}
		return 0
	}
	set := func(request Request) items.Refusal {
		request.Act = SetQuickSlot
		refusal := hero.ask(request)
		follow()
		return refusal
	}
	apple, scroll, star := item("apple"), item("mend_scroll"), item("star")
	for _, one := range []Request{{Quick: 1, Item: apple}, {Quick: 2, Spell: hero.spell("magic dart")}, {Quick: 3, Item: scroll}, {Quick: 32, Item: star}} {
		if refusal := set(one); refusal != items.None {
			t.Fatal(refusal)
		}
	}
	if len(slots) != 4 || slots[1].Item != apple || slots[2].Spell != hero.spell("magic dart") || slots[32].Item != star {
		t.Fatalf("%+v", slots)
	}
	for _, one := range []Request{{Quick: 0, Item: apple}, {Quick: 33, Item: apple}} {
		if refusal := set(one); refusal != items.NotPossible {
			t.Fatal(refusal)
		}
	}
	if refusal := set(Request{Quick: 4, Item: 9999}); refusal != items.Gone {
		t.Fatal(refusal)
	}
	if refusal := set(Request{Quick: 4, Spell: 9999}); refusal != items.Gone {
		t.Fatal(refusal)
	}
	// It moves, and a spell takes the place of an item.
	set(Request{Quick: 5, Item: apple})
	set(Request{Quick: 32, Spell: hero.spell("mend")})
	if slots[1] != (SlotState{Slot: 1}) || slots[5].Item != apple || slots[32].Spell != hero.spell("mend") || slots[32].Item != 0 {
		t.Fatalf("%+v", slots)
	}
	// Used up, it is told by its name. The kind of something unidentified is not kept.
	for range 2 {
		hero.ask(Request{Act: UseItem, Item: apple})
		follow()
		hero.ask(Request{Act: UseItem, Item: scroll})
		follow()
	}
	if slots[5] != (SlotState{Slot: 5, Name: "apple", Image: "apple.111"}) || slots[3] != (SlotState{Slot: 3}) {
		t.Fatalf("%+v", slots)
	}
	for range saveTicks {
		hero.tick()
	}
	after := kept.states[1]
	game = newRange(t, spawnAt(beside(30, 0), prey(t)))
	hero = talkWith(t, game, 1, arena, &after)
	follow()
	if len(slots) != 3 || slots[5].Name != "apple" || slots[2].Spell == 0 || slots[32].Spell == 0 {
		t.Fatalf("%+v", slots)
	}
	// There is one again.
	one := hero.me()
	one.carried = one.carried.Give(&game.piles.keys, game.options.World.Items().Item("apple", nil), 1)
	hero.tick()
	follow()
	if slots[5].Item == 0 || slots[5].Name != "" {
		t.Fatalf("%+v", slots)
	}
	// Two stacks become one, which has one slot.
	one.carried = one.carried.Give(&game.piles.keys, game.options.World.Items().Item("star", nil), 1)
	hero.tick()
	follow()
	bag, worn := uint32(0), uint32(0)
	for _, stack := range one.holding.stacks {
		if stack.stack.Definition() == "star" && stack.stack.Slot == items.NoSlot {
			bag = stack.id
		} else if stack.stack.Definition() == "star" {
			worn = stack.id
		}
	}
	set(Request{Quick: 7, Item: bag})
	set(Request{Quick: 8, Item: worn})
	hero.must(Request{Act: TakeOff, Item: worn})
	follow()
	if (slots[7].Item == 0) == (slots[8].Item == 0) || slots[7].Name != "" || slots[8].Name != "" {
		t.Fatalf("%+v", slots)
	}
	set(Request{Quick: 5})
	if slots[5] != (SlotState{Slot: 5}) {
		t.Fatalf("%+v", slots)
	}
}

// What the world does not know keeps its slot, and the page hears nothing of it.
func TestUnknownThingsKeepTheirSlots(t *testing.T) {
	t.Parallel()
	game := newRange(t, spawnAt(beside(30, 0), prey(t)))
	kept := &kept{states: map[session.Character]saved.State{}}
	state := caster("from_another_world")
	state.Spells.List[0].QuickSlot = 3
	at(state, arena)
	state.Self.Fields = saved.Fields{"quick_slot.5": `{"definition":"gone_from_the_world"}`}
	hero := talkWith(t, game, 1, arena, state)
	game.options.Save = kept.take
	for range saveTicks + 1 {
		hero.tick()
		for index := range hero.updates {
			if own := hero.updates[index].Own; own != nil {
				for _, one := range own.Slots {
					if one.Spell != 0 || one.Name != "" {
						t.Fatalf("%+v", one)
					}
				}
			}
		}
	}
	if one := kept.states[1]; one.Self.Fields["quick_slot.5"] != `{"definition":"gone_from_the_world"}` || one.Spells.List[0].QuickSlot != 3 {
		t.Fatalf("%+v %+v", one.Self, one.Spells)
	}
}
