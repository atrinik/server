package game

import (
	"context"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"sync"
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

var loadFights = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/fights.twpack")
})

// arena is a place in the open where nothing is in the way.
var arena = place{"overworld", 0, 44.5, 1652.5}

func beside(x, y float64) place { return place{arena.plane, arena.level, arena.x + x, arena.y + y} }

// newArena is a game with only these creatures, each once.
func newArena(t testing.TB, spawns ...world.Spawn) *Game {
	t.Helper()
	places, err := loadFights()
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

// kindOf returns a creature of the world by its name.
func kindOf(t testing.TB, name string) world.Creature {
	t.Helper()
	places, err := loadFights()
	if err != nil {
		t.Fatal(err)
	}
	var found *world.Creature
	for _, spawn := range places.Spawns() {
		for index := range spawn.Creatures {
			if one := &spawn.Creatures[index]; places.Look(one.Look).Name == name && (found == nil || one.Fighter != nil && len(one.Fighter.Carries) > len(found.Fighter.Carries)) {
				found = one
			}
		}
	}
	made := *found
	made.Weight, made.Wanders = 1, false
	return made
}

// warrior is a player who fights, and keeps the books like a browser.
type warrior struct {
	*carrier
	seat     uint64
	own      OwnState
	skills   map[string]SkillState
	effects  map[EffectKind]EffectState
	facts    map[string]int32
	others   map[uint32]Newcomer
	target   Target
	sits     map[uint32]Sitting // of whoever sits, the character included
	fights   []Fight
	died     []Died
	me_      uint32
	position world.Position
}

func fightWith(t *testing.T, game *Game, id session.Character, at place, state *saved.State) *warrior {
	t.Helper()
	if state == nil {
		state = &saved.State{Items: &saved.Items{}}
	}
	state.Self = &saved.Self{At: saved.Place{Plane: at.plane, Level: at.level, X: int32(at.x * unit), Y: int32(at.y * unit)}}
	warrior := &warrior{carrier: &carrier{T: t, game: game, id: id}}
	warrior.enter(state)
	return warrior
}

func (warrior *warrior) enter(state *saved.State) {
	warrior.Helper()
	warrior.seat++
	warrior.things, warrior.carried, warrior.contents = map[uint32]Thing{}, map[uint32]ItemState{}, map[uint32]ItemState{}
	warrior.skills, warrior.effects, warrior.facts, warrior.others = map[string]SkillState{}, map[EffectKind]EffectState{}, map[string]int32{}, map[uint32]Newcomer{}
	warrior.own, warrior.target, warrior.open = OwnState{}, Target{}, 0
	places := warrior.game.options.World
	warrior.visit = warrior.game.Enter(Entry{ID: warrior.id, Seat: warrior.seat, Name: fmt.Sprint("Hero ", warrior.id), State: state, Strength: 100,
		Fighter: places.PlayerLook("human_male").Fighter, SeesItems: true, KnowsSpeed: true, SeesFights: true, SeesResting: true})
	warrior.game.Tick()
	warrior.hear()
	if !warrior.own.IsStart || warrior.own.Vitals == nil || warrior.own.Progress == nil {
		warrior.Fatalf("the first state is not whole: %+v", warrior.own)
	}
}

// hear takes in what was told, in the order of the protocol, and checks it.
func (warrior *warrior) hear() {
	warrior.Helper()
	warrior.carrier.hear()
	warrior.fights, warrior.died = nil, nil
	knows := func(id uint32, what string) {
		if _, isKnown := warrior.others[id]; !isKnown && id != warrior.me_ {
			warrior.Fatal(what, "somebody unknown:", id)
		}
	}
	for _, update := range warrior.updates {
		if update.Fight != nil {
			warrior.fights = append(warrior.fights, *update.Fight)
			for _, hit := range update.Fight.Hits {
				knows(hit.On, "a hit on")
				if hit.By != 0 {
					knows(hit.By, "a hit by")
				}
				if hit.By != warrior.me_ && hit.On != warrior.me_ {
					warrior.Fatalf("a hit between others: %+v", hit)
				}
			}
			for _, one := range update.Fight.Acts {
				knows(one.Thing, "an act of")
			}
		}
		if update.Died != nil {
			warrior.died = append(warrior.died, *update.Died)
		}
		if update.Arrived != nil {
			clear(warrior.others)
			warrior.sits = map[uint32]Sitting{}
			warrior.me_, warrior.target, warrior.position = update.Arrived.Own, Target{}, update.Arrived.Self.Position
		}
		if sight := update.Sight; sight != nil {
			if sight.Own != nil {
				warrior.position = sight.Own.Position
				if sight.Own.New && sight.Own.Sitting != (Sitting{}) {
					warrior.sits[sight.Own.ID] = sight.Own.Sitting
				}
			}
			for _, one := range sight.Others {
				warrior.others[one.ID] = one
				if delete(warrior.sits, one.ID); one.Sitting != (Sitting{}) {
					warrior.sits[one.ID] = one.Sitting
				}
				if one.IsPlayer && (one.CanBeAttacked || one.Danger != 0) || one.CanBeAttacked != (one.Danger != 0 || one.CanBeAttacked) {
					warrior.Fatalf("%+v", one)
				}
			}
			for _, id := range sight.Gone {
				delete(warrior.others, id)
				delete(warrior.sits, id)
			}
			for _, one := range sight.Sitting {
				knows(one.ID, "sitting of")
				if warrior.sits[one.ID] == one.Sitting {
					warrior.Fatalf("told twice: %+v", one)
				}
				if delete(warrior.sits, one.ID); one.Sitting != (Sitting{}) {
					warrior.sits[one.ID] = one.Sitting
				}
			}
			for _, one := range sight.Health {
				knows(one.ID, "health of")
				now := warrior.others[one.ID]
				if now.Health == one.Percent || one.Percent == 0 || one.Percent%5 != 0 {
					warrior.Fatalf("%+v of %+v", one, now)
				}
				now.Health = one.Percent
				warrior.others[one.ID] = now
			}
		}
		if own := update.Own; own != nil {
			warrior.own.IsStart = warrior.own.IsStart || own.IsStart
			if own.Vitals != nil {
				warrior.own.Vitals = own.Vitals
				if own.Vitals.Health == 0 || own.Vitals.Health > own.Vitals.MaxHealth || own.Vitals.Mana > own.Vitals.MaxMana {
					warrior.Fatalf("%+v", own.Vitals)
				}
			}
			if own.Progress != nil {
				warrior.own.Progress = own.Progress
			}
			for _, skill := range own.Skills {
				warrior.skills[skill.Name] = skill
			}
			for _, effect := range own.Effects {
				warrior.effects[effect.Kind] = effect
			}
			for _, id := range own.Gone {
				isKnown := false
				for kind, effect := range warrior.effects {
					if effect.ID == id {
						isKnown = true
						delete(warrior.effects, kind)
					}
				}
				if !isKnown {
					warrior.Fatal("an unknown effect is gone:", id)
				}
			}
			for _, fact := range own.Facts {
				warrior.facts[fact.Name] = fact.Number
			}
		}
		if update.Targeted != nil {
			if warrior.target = *update.Targeted; warrior.target.ID != 0 {
				knows(warrior.target.ID, "the target is")
			}
		}
	}
	if len(warrior.updates) > 0 && warrior.target.ID != 0 {
		knows(warrior.target.ID, "the target is still")
	}
}

func (warrior *warrior) tick() {
	warrior.Helper()
	warrior.game.Tick()
	warrior.hear()
}

func (warrior *warrior) until(what string, ticks int, done func() bool) {
	warrior.Helper()
	for range ticks {
		if done() {
			return
		}
		warrior.tick()
	}
	warrior.Fatal("not in", ticks, "ticks:", what)
}

// ask lets a request be done, and says whether it was refused.
func (warrior *warrior) ask(request Request) items.Refusal {
	warrior.Helper()
	warrior.request++
	request.Number = warrior.request
	warrior.visit.Ask(request)
	warrior.tick()
	if warrior.answer == nil || warrior.answer.Request != request.Number {
		warrior.Fatalf("no answer to %+v", request)
	}
	warrior.visit.Answered()
	return warrior.answer.Refusal
}

// foe returns the number of the only creature in sight.
func (warrior *warrior) foe() uint32 {
	warrior.Helper()
	found := uint32(0)
	for id, one := range warrior.others {
		if !one.IsPlayer {
			if found != 0 {
				warrior.Fatal("more than one creature")
			}
			found = id
		}
	}
	if found == 0 {
		warrior.Fatal("no creature in sight")
	}
	return found
}

func (warrior *warrior) attack() {
	warrior.Helper()
	if refusal := warrior.ask(Request{Act: Aim, Thing: warrior.foe(), Attack: true}); refusal != items.None {
		warrior.Fatal(refusal)
	}
}

func (warrior *warrior) corpse() Thing {
	warrior.Helper()
	for _, thing := range warrior.things {
		if thing.Kind == Corpse && warrior.game.options.World.Look(thing.Look).Name == "dead rat" {
			return thing
		}
	}
	warrior.Fatal("no corpse in sight")
	return Thing{}
}

func TestAPlayerBeatsARat(t *testing.T) {
	t.Parallel()
	game := newArena(t, spawnAt(beside(2, 0), kindOf(t, "big rat")))
	won := []int64{}
	game.options.Fought = func(level int64, isWon bool) {
		if isWon {
			won = append(won, level)
		}
	}
	kept := &kept{states: map[session.Character]saved.State{}}
	hero := fightWith(t, game, 1, arena, nil)
	game.options.Save = kept.take
	if *hero.own.Vitals != (Vitals{32, 32, 16, 16}) || *hero.own.Progress != (Progress{1, 0, 0, 2000}) || len(hero.skills)+len(hero.effects) != 0 ||
		hero.facts["strength"] != 13_000 || hero.facts["damage"] != 1375 || hero.facts["armor_class"] != 1000 || hero.facts["attack.impact"] != 100_000 {
		t.Fatalf("%+v %+v %v", hero.own.Vitals, hero.own.Progress, hero.facts)
	}
	hero.tick()
	foe := hero.foe()
	if one := hero.others[foe]; one.Health != 100 || one.Danger != fight.Yellow || !one.CanBeAttacked {
		t.Fatalf("%+v", one)
	}
	hero.attack()
	if hero.target != (Target{foe, true}) || hero.updates[len(hero.updates)-1].Targeted == nil {
		t.Fatalf("%+v", hero.target)
	}
	misses, hits, got, last := 0, 0, 0, uint32(0)
	harm := uint32(0)
	for hero.others[foe].ID != 0 {
		hero.tick()
		for _, happened := range hero.fights {
			for _, hit := range happened.Hits {
				switch {
				case hit.On == hero.me_:
					got++
				case hit.Result == uint8(Missed):
					misses++
				default:
					hits++
					harm += hit.Amount
				}
				if hit.By == hero.me_ {
					if last != 0 && game.tick-last < ticksPerSecond {
						t.Fatal("strikes again after", game.tick-last)
					}
					last = game.tick
					if !slices.Contains(happened.Acts, Acted{Thing: hero.me_, Kind: strikes}) {
						t.Fatal("nobody saw it")
					}
				}
			}
		}
		if hero.own.Busy = 0; game.tick > 60*ticksPerSecond {
			t.Fatal("not after a minute")
		}
	}
	if hits == 0 || misses == 0 || got == 0 || harm < 11 || harm > 20 {
		t.Error(hits, "hits,", misses, "misses,", got, "got; harm", harm)
	}
	if hero.target.ID != 0 || len(won) != 1 || won[0] != 1 || hero.own.Progress.Experience != 102 || hero.skills["unarmed"].Experience != 102 || hero.skills["unarmed"].Level != 1 {
		t.Errorf("%+v %v %+v %+v", hero.target, won, hero.own.Progress, hero.skills)
	}
	corpse := hero.corpse()
	if !corpse.Opens || game.options.World.Look(corpse.Look).Name != "dead rat" || len(hero.contents) != 0 {
		t.Errorf("%+v", corpse)
	}
	hero.put(float64(corpse.Position.X)/unit, float64(corpse.Position.Y)/unit)
	if refusal := hero.ask(Request{Act: Open, Thing: corpse.ID}); refusal != items.None {
		t.Fatal(refusal)
	}
	names := map[string]int64{}
	for _, one := range hero.contents {
		names[one.Name] += one.Count
	}
	if names["sword"] != 1 || names["apple"] != 1 || len(names) < 3 || names["bond"] != 0 {
		t.Error(names)
	}
	hero.must(Request{Act: Take, Item: one(hero.contents, "apple").ID})
	if refusal := hero.ask(Request{Act: Put, Thing: corpse.ID, Item: one(hero.carried, "apple").ID}); refusal != items.CannotPut {
		t.Error("into a corpse:", refusal)
	}
	if refusal := hero.ask(Request{Act: TakeAll, Thing: corpse.ID}); refusal != items.None || len(hero.contents) != 0 || len(hero.carried) == 0 {
		t.Fatal(refusal, hero.contents)
	}
	hero.until("saved", saveTicks+1, func() bool { return kept.states[1].Skills != nil })
	if state := kept.states[1]; state.Skills.List[0].Name != "skill_unarmed" || state.Skills.List[0].Experience != 102 || state.Self.Health == nil || state.Effects != nil {
		t.Errorf("%+v %+v", state.Skills, state.Self)
	}
}

// Only who has said that they attack gets whoever strikes them as target. Being hit
// changes nothing for anybody else.
func TestBeingHitStartsNoFight(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		attacks, hasTarget, isSelf bool
	}{
		"at peace": {}, "ready": {attacks: true, isSelf: true},
		"looks at another": {hasTarget: true}, "attacks another": {attacks: true, hasTarget: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			game := newArena(t, spawnAt(beside(1, 0), kindOf(t, "big rat")))
			hero := fightWith(t, game, 1, arena, nil)
			friend := fightWith(t, game, 2, beside(-3, 0), nil)
			hero.until("a rat", 5, func() bool { return game.awake != nil && game.awake[0].who != nil })
			rat, me := game.awake[0].who, hero.me()
			me.hero.attacks = test.attacks
			var before *character
			if test.hasTarget {
				before = friend.me()
			}
			me.hero.target = before
			game.strike(rat, me, fight.Blow{IsHit: true, Harm: 10}, "")
			if test.isSelf {
				before = rat
			}
			if me.hero.target != before || me.hero.attacks != test.attacks {
				t.Error("the target is another now, or", me.hero.attacks)
			}
		})
	}
}

func TestARatBeatsAPlayer(t *testing.T) {
	t.Parallel()
	game := newArena(t, spawnAt(beside(2, 0), kindOf(t, "big rat")))
	lost := 0
	game.options.Fought = func(_ int64, isWon bool) {
		if !isWon {
			lost++
		}
	}
	hero := fightWith(t, game, 1, arena, nil)
	hero.until("is struck", 200, func() bool { return hero.me().hero.hasFought })
	if hero.tick(); hero.target != (Target{}) || hero.me().hero.attacks {
		t.Errorf("has a target without being asked: %+v", hero.target)
	}
	rat := game.creature(0)
	hero.until("dies", 180*ticksPerSecond, func() bool { return len(hero.died) > 0 })
	if lost != 1 || hero.died[0].By != "" || game.options.World.Look(hero.died[0].Look).Name != "big rat" || hero.died[0].IsLate {
		t.Errorf("%d %+v", lost, hero.died)
	}
	// All of it comes in one update.
	update := hero.updates[len(hero.updates)-1]
	if update.Died == nil || update.Fight == nil || update.Sight == nil || update.Sight.Own == nil || update.Own == nil || update.Targeted == nil || update.Targeted.ID != 0 {
		t.Fatalf("%+v", update)
	}
	if hero.position != game.options.World.Start() || *hero.own.Vitals != (Vitals{26, 26, 16, 16}) || hero.effects[Weakness].Seconds != 300 || hero.facts["damage"] != 1100 {
		t.Errorf("%+v %+v %+v", hero.position, hero.own.Vitals, hero.effects)
	}
	if rat.creature.mood != returning || rat.fighter.health != rat.fighter.MaxHealth {
		t.Error("the rat still fights")
	}
	// It only passes while the player is there.
	for range 100 {
		hero.tick()
	}
	game.Leave(hero.visit)
	for range 200 {
		game.Tick()
	}
	hero.enter(nil)
	if seconds := hero.effects[Weakness].Seconds; seconds != 295 {
		t.Error(seconds, "seconds left")
	}
	hero.until("is strong again", 295*ticksPerSecond+2, func() bool { return len(hero.effects) == 0 })
	if hero.own.Vitals.MaxHealth != 32 || hero.facts["damage"] != 1375 {
		t.Errorf("%+v", hero.own.Vitals)
	}
}

// The safe place counts, on another plane too, and whoever is not there hears
// of it later.
func TestDyingWithoutALine(t *testing.T) {
	t.Parallel()
	strong := kindOf(t, "big rat")
	strong.Level, strong.MostLevel = 15, 15
	game := newArena(t, spawnAt(beside(1, 0), strong))
	hero := fightWith(t, game, 1, arena, nil)
	safe := saved.Place{Plane: "hall", X: 34*unit + 512, Y: 1650*unit + 512}
	if !game.makeWay(world.Position(safe)) {
		safe = saved.Place(game.options.World.Start())
		t.Log("nobody can stand in the hall there")
	}
	self := *hero.me().state.Self
	self.Safe = &safe
	hero.me().state.Self = &self
	hero.attack()
	game.Leave(hero.visit)
	game.Tick()
	rat := game.creature(0)
	health := rat.fighter.health
	for range 300 {
		if game.Tick(); hero.me().hero.died != nil {
			break
		}
	}
	if hero.me().hero.died == nil || rat.fighter.health != health {
		t.Fatal("not dead, or it struck back")
	}
	if hero.me().position() != world.Position(safe) {
		t.Error(hero.me().position())
	}
	hero.enter(nil)
	if len(hero.died) != 1 || !hero.died[0].IsLate || hero.position != world.Position(safe) || hero.effects[Weakness].Seconds != 300 {
		t.Errorf("%+v %+v", hero.died, hero.position)
	}
	if hero.tick(); len(hero.died) != 0 {
		t.Error("told twice")
	}
}

func TestSharing(t *testing.T) {
	t.Parallel()
	tough := kindOf(t, "big rat")
	tough.Level, tough.MostLevel = 3, 3
	game := newArena(t, spawnAt(beside(1, 0), tough))
	sword := func() *saved.State {
		return &saved.State{Items: &saved.Items{List: []saved.Item{{Definition: "sword", Count: 1, Slot: "weapon"}}}}
	}
	one, two, third := fightWith(t, game, 1, arena, sword()), fightWith(t, game, 2, beside(1, 1), nil), fightWith(t, game, 3, beside(3, 1), nil)
	all := []*warrior{one, two, third}
	tick := func() {
		game.Tick()
		for _, warrior := range all {
			warrior.hear()
		}
	}
	tick()
	foe := game.creature(0)
	for _, warrior := range all[:2] {
		warrior.visit.Ask(Request{Number: 1, Act: Aim, Thing: warrior.foe(), Attack: true})
	}
	harm := map[session.Character]int64{}
	for range 200 * ticksPerSecond {
		for _, warrior := range all[:2] {
			warrior.me().fighter.health = warrior.me().fighter.MaxHealth // Nobody dies here.
		}
		before := foe.creature.shares
		if tick(); foe.hasLeft {
			break
		}
		if len(before) > len(foe.creature.shares) {
			t.Fatal("shares are lost")
		}
		clear(harm)
		for _, share := range foe.creature.shares {
			harm[share.who.id] += share.harm
		}
		for _, happened := range third.fights {
			if len(happened.Hits) > 0 {
				t.Fatalf("told of hits of others: %+v", happened)
			}
		}
	}
	if !foe.hasLeft || harm[1] == 0 || harm[2] == 0 {
		t.Fatal("not beaten by both:", harm)
	}
	reward := game.options.World.Levels().Reward(102, 3, 1)
	first, second := one.own.Progress.Experience, two.own.Progress.Experience
	if first+second > reward || first+second < reward-2 || third.own.Progress.Experience != 0 || (first > second) != (harm[1] > harm[2]) {
		t.Error("of", reward, "they got", first, second, "for", harm)
	}
	if one.skills["slash weapons"].Experience != first || two.skills["unarmed"].Experience != second {
		t.Errorf("%+v %+v", one.skills, two.skills)
	}
	for _, warrior := range all {
		at := warrior.corpse().Position
		warrior.me().at = walk.Position{X: int64(at.X), Y: int64(at.Y)}
	}
	tick()
	open := func(warrior *warrior) items.Refusal {
		return warrior.ask(Request{Act: Open, Thing: warrior.corpse().ID})
	}
	if !one.corpse().Opens || !two.corpse().Opens || third.corpse().Opens {
		t.Error("shown as open to the wrong ones")
	}
	if first, second, other := open(one), open(two), open(third); first != items.None || second != items.None || other != items.NotYours || third.open != 0 {
		t.Error(first, second, other)
	}
	for !third.corpse().Opens {
		tick()
	}
	if after := game.tick - game.piles.corpses[0].opensAt + keepTicks; after != keepTicks {
		t.Error("open for all after", after)
	}
	if refusal := open(third); refusal != items.None {
		t.Error(refusal)
	}
	corpse := game.piles.corpses[0]
	for !corpse.isRemoved {
		tick()
	}
	if game.tick != corpse.vanishesAt || third.open != 0 || len(game.piles.corpses) != 0 || game.piles.opened != 0 {
		t.Error("the corpse is still open")
	}
	for _, warrior := range all {
		for _, thing := range warrior.things {
			if thing.Kind == Corpse && thing.Look == corpse.chest.Look {
				t.Error("the corpse is still in sight")
			}
		}
	}
}

// TestALootedCorpse looks at when corpses go: at once when they are looted, and
// after their time when they never had anything.
func TestALootedCorpse(t *testing.T) {
	t.Parallel()
	rat := kindOf(t, "big rat")
	game := newArena(t, spawnAt(beside(1, 0), rat), spawnAt(beside(0, 1), rat), spawnAt(beside(1, 1), rat))
	one, two := fightWith(t, game, 1, arena, nil), fightWith(t, game, 2, arena, nil)
	both := []*warrior{one, two}
	catalog := game.options.World.Items()
	// The first has two things, the second nothing, and the third one thing.
	var corpses []*pile
	for index, loot := range [][]items.Found{{{Item: catalog.Item("apple", nil), Count: 2}, {Item: catalog.Money(), Count: 3}}, nil, {{Item: catalog.Item("apple", nil), Count: 1}}} {
		foe := game.creature(index)
		foe.creature.loot, foe.creature.finds = loot, nil
		foe.creature.shares = []share{{who: one.me(), skill: items.Unarmed, harm: 1}, {who: two.me(), skill: items.Unarmed, harm: 1}}
		game.slay(foe)
		corpses = append(corpses, game.piles.corpses[index])
	}
	tick := func() {
		game.Tick()
		one.hear()
		two.hear()
	}
	tick()
	number := func(warrior *warrior, pile *pile) uint32 {
		if index, isKnown := warrior.me().view.findPile(pile); isKnown {
			return warrior.things[warrior.me().view.piles[index].id].ID
		}
		return 0
	}
	for _, warrior := range both {
		warrior.must(Request{Act: Open, Thing: number(warrior, corpses[0])})
	}
	two.hear()
	one.must(Request{Act: Take, Item: carriedOne(one.contents, "apple").ID, Count: 1})
	one.must(Request{Act: Take, Item: carriedOne(one.contents, "apple").ID})
	if two.hear(); corpses[0].isRemoved || number(two, corpses[0]) == 0 || two.open == 0 {
		t.Fatal("it is gone before it is looted")
	}
	one.must(Request{Act: TakeAll, Thing: one.open})
	if two.hear(); number(one, corpses[0])+number(two, corpses[0]) != 0 || one.money != 3 {
		t.Fatal("it is still there")
	}
	if tick(); one.open+two.open != 0 || len(two.contents) != 0 {
		t.Error("it is still open")
	}
	// Nobody has taken anything out of the second.
	one.must(Request{Act: Open, Thing: number(one, corpses[1])})
	one.ask(Request{Act: TakeAll, Thing: one.open})
	if two.hear(); corpses[1].isRemoved || number(one, corpses[1]) == 0 {
		t.Error("an empty one is gone at once")
	}
	for corpses[1].owners != nil {
		tick()
	}
	if game.piles.opened != 2 {
		t.Fatal(game.piles.opened, "are open for all")
	}
	// Something in the third is for whoever has none yet. Both have one then, but
	// somebody else is away.
	game.addFind(corpses[2], &story.Find{Items: []story.Given{{Item: catalog.Item("apple", nil), Count: 1}}})
	corpses[2].finders = append(slices.Clone(corpses[2].finders), 99)
	two.must(Request{Act: Open, Thing: number(two, corpses[2])})
	two.must(Request{Act: TakeAll, Thing: two.open})
	if one.hear(); corpses[2].isRemoved || len(corpses[2].stacks) != 0 || !game.awaitsFinder(corpses[2]) {
		t.Fatal("it does not wait for somebody who is away")
	}
	corpses[2].finders = corpses[2].finders[:2]
	two.ask(Request{Act: TakeAll, Thing: two.open})
	if one.hear(); !corpses[2].isRemoved || number(one, corpses[2]) != 0 || game.piles.opened != 1 || len(game.piles.corpses) != 1 {
		t.Error("the last one is still there,", game.piles.opened, "are open for all")
	}
	for !corpses[1].isRemoved {
		tick()
	}
	if game.tick != corpses[1].vanishesAt || len(game.piles.corpses) != 0 || game.piles.opened != 0 || number(one, corpses[1]) != 0 {
		t.Error("the empty one went after", corpses[1].vanishesAt-game.tick)
	}
}

func TestAFightRepeats(t *testing.T) {
	t.Parallel()
	wasp := kindOf(t, "giant wasp")
	wasp.Notices = 4
	play := func(extra bool, seed uint64) []Update {
		spawns := []world.Spawn{spawnAt(beside(2, 0), kindOf(t, "big rat")), spawnAt(beside(-2, 1), wasp)}
		if extra {
			// Somebody far away fights as well.
			spawns = append(spawns, spawnAt(place{"overworld", 0, 200.5, 1652.5}, kindOf(t, "big rat")))
		}
		game := newArena(t, spawns...)
		game.options.Seed[0] = seed
		clear(game.dens)
		game.populate(spawns)
		for _, dens := range game.dens {
			for _, den := range dens {
				den.due = 1
			}
		}
		hero := fightWith(t, game, 1, arena, &saved.State{Items: &saved.Items{List: []saved.Item{{Definition: "sword", Count: 1, Slot: "weapon"}, {Definition: "buckler", Count: 1, Slot: "shield"}}}})
		if extra {
			fightWith(t, game, 2, place{"overworld", 0, 199.5, 1652.5}, nil)
		} else {
			hero.tick()
		}
		var told []Update
		for range 1200 {
			if hero.target.ID == 0 || !hero.target.Attacks {
				for id := uint32(0); id < 100; id++ {
					if one, isKnown := hero.others[id]; isKnown && one.CanBeAttacked {
						hero.visit.Ask(Request{Number: 9, Act: Aim, Thing: id, Attack: true})
						break
					}
				}
			}
			game.Tick()
			hero.hear()
			if hero.answer != nil {
				hero.visit.Answered()
			}
			told = append(told, hero.updates...)
		}
		return told
	}
	first := play(false, 1)
	hits := 0
	for _, update := range first {
		if update.Fight != nil {
			hits += len(update.Fight.Hits)
		}
	}
	if hits < 10 {
		t.Fatal("only", hits, "hits")
	}
	if !reflect.DeepEqual(first, play(false, 1)) {
		t.Error("not the same with the same seed")
	}
	if reflect.DeepEqual(first, play(false, 5)) {
		t.Error("the same with another seed")
	}
	if !reflect.DeepEqual(first, play(true, 1)) {
		t.Error("somebody else changes it")
	}
}

func TestWhoeverGivesUpHeals(t *testing.T) {
	t.Parallel()
	game := newArena(t, spawnAt(beside(1, 0), kindOf(t, "big rat")))
	hero := fightWith(t, game, 1, arena, nil)
	hero.tick()
	hero.attack()
	rat := game.creature(0)
	hero.until("is hurt", 400, func() bool { return len(rat.creature.shares) > 0 && !rat.hasLeft })
	// It cannot get to where the hero is, and does not know that it could wait.
	hero.me().hero.attacks = false
	hero.me().at = walk.Position{X: rat.at.X + 4*unit, Y: rat.at.Y}
	rat.creature.kind = &world.Creature{Weight: 1, StandsStill: true, Fighter: rat.creature.kind.Fighter}
	for range noWayTicks - 1 {
		hero.tick()
	}
	if rat.creature.mood != hunting || len(rat.creature.shares) == 0 {
		t.Fatal("gave up too soon")
	}
	hero.tick()
	hero.tick()
	if len(rat.creature.shares) != 0 || rat.fighter.health != rat.fighter.MaxHealth || rat.creature.mood == hunting {
		t.Errorf("still fights: %+v", rat.creature.mood)
	}
	// Nobody hurts one on its way back.
	hero.me().at = walk.Position{X: rat.at.X + unit, Y: rat.at.Y}
	hero.me().hero.target, hero.me().hero.attacks = rat, true
	for range 60 {
		rat.creature.mood = returning
		rat.creature.kind.StandsStill = false
		rat.creature.den.at = walk.Position{X: rat.at.X + 9*unit, Y: rat.at.Y}
		if hero.tick(); rat.fighter.health != rat.fighter.MaxHealth {
			t.Fatal("hurt on its way back")
		}
	}
}

func TestPoisonAndFood(t *testing.T) {
	t.Parallel()
	wasp := kindOf(t, "giant wasp")
	wasp.Notices = 4
	game := newArena(t, spawnAt(beside(1, 0), wasp))
	hero := fightWith(t, game, 1, arena, &saved.State{Items: &saved.Items{List: []saved.Item{{Definition: "apple", Count: 5}}}})
	hero.until("poisoned", 400, func() bool { return len(hero.effects) > 0 })
	if effect := hero.effects[Poisoned]; effect.Name != "poison" || effect.Image != "poisoning.111" || effect.Seconds != poisonSeconds {
		t.Errorf("%+v", effect)
	}
	// It goes on without the wasp.
	game.contain(game.creature(0), func(one *character) { game.slay(one) })
	pulses := 0
	health := hero.me().fighter.health
	for range (poisonSeconds + 1) * ticksPerSecond {
		hero.tick()
		for _, happened := range hero.fights {
			for _, hit := range happened.Hits {
				if hit.Damage != "poison" || hit.On != hero.me_ || hit.Amount == 0 {
					t.Errorf("%+v", hit)
				}
				pulses++
			}
		}
	}
	if pulses != poisonSeconds || len(hero.effects) != 0 || hero.me().fighter.health == health {
		t.Error(pulses, hero.effects)
	}
	me := hero.me()
	me.fighter.health = 5 * fight.Whole
	if refusal := hero.ask(Request{Act: UseItem, Item: one(hero.carried, "apple").ID}); refusal != items.None {
		t.Fatal(refusal)
	}
	game.eat(me, items.Meal{Health: 3000, Mana: -1e9})
	if hero.tick(); me.hero.mana > 1000 || me.fighter.health < 8*fight.Whole || len(hero.fights) != 1 || hero.fights[0].Hits[0] != (Hit{By: hero.me_, On: hero.me_, Result: uint8(Healed), Amount: 3}) {
		t.Errorf("%+v", hero.fights)
	}
	// One can die of what one eats.
	game.eat(me, items.Meal{Health: -100_000})
	if hero.tick(); len(hero.died) != 1 || hero.died[0].By != "" || hero.died[0].Look != 0 {
		t.Errorf("%+v", hero.died)
	}
}

func TestATrap(t *testing.T) {
	t.Parallel()
	game := newArena(t)
	hero := fightWith(t, game, 1, place{"overworld", 0, 36.5, 1651.5}, nil)
	for _, pile := range game.piles.near[areaOf(hero.me())] {
		if pile.chest != nil && pile.chest.Look != 0 && len(pile.chest.Treasures) > 0 {
			game.fill(pile)
			pile.trap, pile.trapLevel = "needle", 1
			id := hero.at(int32(pile.tile.X), int32(pile.tile.Y)).ID
			hero.me().at = walk.Position{X: pile.at.X, Y: pile.at.Y}
			if refusal := hero.ask(Request{Act: Open, Thing: id}); refusal != items.Trapped {
				t.Fatal(refusal)
			}
			if hero.tick(); len(hero.effects) != 1 || hero.me().fighter.poison.each == 0 {
				t.Error("the needle did nothing")
			}
			if refusal := hero.ask(Request{Act: Open, Thing: id}); refusal != items.None {
				t.Error(refusal)
			}
			return
		}
	}
	t.Fatal("no chest")
}

func TestAiming(t *testing.T) {
	t.Parallel()
	guard := kindOf(t, "guard")
	guard.Notices = 0
	game := newArena(t, spawnAt(beside(1, 0), guard))
	hero, friend := fightWith(t, game, 1, arena, nil), fightWith(t, game, 2, beside(0, 1), nil)
	hero.tick()
	guarded := hero.foe()
	if one := hero.others[guarded]; one.Health != 0 || one.CanBeAttacked || one.Danger != 0 {
		t.Errorf("%+v", one)
	}
	var other uint32
	for id, one := range hero.others {
		if one.IsPlayer {
			other = id
			if one.Health != 100 {
				t.Errorf("%+v", one)
			}
		}
	}
	lying := game.heapAt(hero.me().position())
	game.lay(lying, game.options.World.Items().Item("apple", nil), 1)
	hero.tick()
	thing := hero.at(44, 1652).ID
	for _, one := range []struct {
		request Request
		refusal items.Refusal
		target  Target
	}{
		{Request{Thing: guarded}, items.None, Target{guarded, false}},
		{Request{Thing: guarded, Attack: true}, items.WrongTarget, Target{guarded, false}},
		{Request{Thing: other, Attack: true}, items.WrongTarget, Target{guarded, false}},
		{Request{Thing: other}, items.None, Target{other, false}},
		{Request{Thing: thing}, items.WrongTarget, Target{other, false}},
		{Request{Thing: 12345, Attack: true}, items.Gone, Target{other, false}},
		{Request{Thing: hero.me_}, items.None, Target{hero.me_, false}},
		{Request{Thing: hero.me_, Attack: true}, items.WrongTarget, Target{hero.me_, false}},
		{Request{Attack: true}, items.None, Target{0, true}},
		{Request{}, items.None, Target{}},
		{Request{Act: Shoot}, items.NothingToShoot, Target{}},
		{Request{Act: Cast}, items.Gone, Target{}},
		{Request{Act: SetQuickSlot}, items.NotPossible, Target{}},
	} {
		if one.request.Act == 0 {
			one.request.Act = Aim
		}
		if refusal := hero.ask(one.request); refusal != one.refusal || hero.target != one.target {
			t.Errorf("%+v: %v, %+v", one.request, refusal, hero.target)
		}
	}
	// Whoever goes out of sight is no target any more, and the plane ends all.
	if refusal := hero.ask(Request{Act: Aim, Thing: other}); refusal != items.None {
		t.Fatal(refusal)
	}
	friend.me().at.X += 60 * unit
	hero.until("out of sight", lingerTicks+3, func() bool { return hero.target.ID == 0 })
	hero.ask(Request{Act: Aim, Attack: true})
	hero.me().plane = "hall"
	hero.me().arrive()
	if hero.tick(); hero.target != (Target{}) || hero.me().hero.attacks {
		t.Errorf("%+v", hero.target)
	}
}

func TestLeavingAFight(t *testing.T) {
	t.Parallel()
	game := newArena(t, spawnAt(beside(1, 0), kindOf(t, "big rat")))
	hero := fightWith(t, game, 1, arena, nil)
	wait := func(id session.Character) string {
		channel := game.WaitToLeave(id)
		hero.tick()
		return (<-channel).String()
	}
	if got := wait(1); got != "0s" {
		t.Error("before the fight:", got)
	}
	hero.until("is struck", 200, func() bool { return hero.me().hero.hasFought })
	if got := wait(1); got != "30s" {
		t.Error("in the fight:", got)
	}
	if got := wait(2); got != "0s" {
		t.Error("somebody who is not there:", got)
	}
	game.contain(game.creature(0), func(one *character) { game.slay(one) })
	for range dangerTicks + 1 {
		hero.tick()
	}
	if got := wait(1); got != "0s" {
		t.Error("after the fight:", got)
	}
}

// Whoever has a page that knows nothing of fights is told nothing, and nothing
// strikes them.
func TestPagesWithoutFights(t *testing.T) {
	t.Parallel()
	game := newArena(t, spawnAt(beside(2, 0), kindOf(t, "big rat")))
	carrier := &carrier{T: t, game: game, id: 1}
	at := saved.Place{Plane: arena.plane, X: int32(arena.x * unit), Y: int32(arena.y * unit)}
	carrier.enter(&saved.State{Items: &saved.Items{}, Self: &saved.Self{At: at}})
	fighter := fightWith(t, game, 2, beside(1, 1), nil)
	for range 600 {
		game.Tick()
		fighter.hear()
		carrier.hear()
		if fighter.target.ID == 0 || !fighter.target.Attacks {
			fighter.me().hero.target, fighter.me().hero.attacks = game.creature(0), true
		}
		for _, update := range carrier.updates {
			if update.Fight != nil || update.Own != nil || update.Targeted != nil || update.Died != nil {
				t.Fatalf("%+v", update)
			}
			if update.Sight != nil {
				for _, one := range update.Sight.Others {
					if one.Health != 0 || one.Danger != 0 || one.CanBeAttacked {
						t.Fatalf("%+v", one)
					}
				}
				if len(update.Sight.Health) > 0 {
					t.Fatal("told of health")
				}
			}
		}
	}
	game.eat(carrier.me(), items.Meal{Health: -1000})
	game.Tick()
	if me := carrier.me(); me.fighter.health != me.fighter.MaxHealth {
		t.Error("struck")
	}
	if fighter.me().hero.total == 0 {
		t.Error("nobody has fought")
	}
}

func TestFightsAreSaved(t *testing.T) {
	t.Parallel()
	game := newArena(t)
	left, forever, health, mana := int64(100_000), int64(4_000), int64(7_500), int64(1_250)
	state := &saved.State{Items: &saved.Items{},
		Skills:  &saved.Skills{List: []saved.Skill{{Name: "skill_unarmed", Experience: 4500, QuickSlot: 3}, {Name: "skill_of_nobody", Experience: 1e6}, {Name: "skill_literacy", Experience: 1e6}, {Name: "skill_find_traps", Experience: 10_000}}},
		Effects: &saved.Effects{List: []saved.Effect{{Name: "a blessing", Strength: 2}, {Name: "weakness", Left: &left}, {Name: "poisoning", Strength: 100, Left: &forever}}}}
	hero := fightWith(t, game, 1, arena, state)
	me := hero.me()
	// 4500 and a fifth of 10,000, which is level 3; unarmed alone is too.
	if me.hero.total != 6500 || me.fighter.level != 3 || hero.own.Progress.Level != 3 || len(hero.skills) != 3 || hero.skills["literacy"].Level != 10 || hero.effects[Weakness].Seconds != 100 || hero.effects[Poisoned].Seconds != 4 {
		t.Errorf("%+v %+v %+v", me.hero.total, hero.skills, hero.effects)
	}
	me.fighter.health, me.hero.mana, me.hero.weak = health, mana, 20
	me.fighter.poison = poison{}
	copied := game.copyOf(me).State
	if *copied.Self.Health != health || *copied.Self.Mana != mana || len(copied.Effects.List) != 2 || copied.Effects.List[0].Name != "a blessing" || *copied.Effects.List[1].Left != 1000 ||
		copied.Skills != state.Skills {
		t.Errorf("%+v %+v", copied.Self, copied.Effects)
	}
	for range 25 {
		hero.tick()
	}
	if copied = game.copyOf(me).State; len(copied.Effects.List) != 1 {
		t.Errorf("%+v", copied.Effects)
	}
	before := copied.Skills
	game.learn(me, "skill_slash_weapons", 10)
	if copied = game.copyOf(me).State; len(copied.Skills.List) != 5 || len(before.List) != 4 || copied.Skills.List[0].QuickSlot != 3 {
		t.Errorf("%+v", copied.Skills)
	}
	if again := game.copyOf(me).State; again.Skills != copied.Skills || again.Effects != copied.Effects {
		t.Error("the same is saved again")
	}
	// All of it is there again after a restart.
	other := newArena(t)
	copied.Self.Health = &health
	next := &warrior{carrier: &carrier{T: t, game: other, id: 1}}
	next.enter(&copied)
	if two := next.me(); two.fighter.health != health || two.hero.total != me.hero.total || two.fighter.level != me.fighter.level {
		t.Errorf("%+v", two.fighter)
	}
}

func TestANewLevelIsSavedAtOnce(t *testing.T) {
	t.Parallel()
	game := newArena(t, spawnAt(beside(3, 0), kindOf(t, "giant wasp")))
	hero := fightWith(t, game, 1, arena, nil)
	kept := &kept{states: map[session.Character]saved.State{}}
	hero.tick()
	game.options.Save = kept.take
	danger := hero.others[hero.foe()].Danger
	game.learn(hero.me(), "skill_unarmed", 8000)
	if hero.tick(); kept.times != 1 || kept.states[1].Skills.List[0].Experience != 8000 {
		t.Error("not saved")
	}
	if now := hero.others[hero.foe()].Danger; now >= danger || hero.own.Progress.Level != 4 {
		t.Error("the wasp is as dangerous as before:", danger, now)
	}
}

// What somebody wears counts, and only that.
func TestWhatIsWornCounts(t *testing.T) {
	t.Parallel()
	game := newArena(t)
	hero := fightWith(t, game, 1, arena, &saved.State{Items: &saved.Items{List: []saved.Item{{Definition: "sword", Count: 1}, {Definition: "buckler", Count: 1}}}})
	before := hero.me().fighter.Body
	for _, one := range hero.carried {
		if refusal := hero.ask(Request{Act: Wear, Item: one.ID}); refusal != items.None {
			t.Fatal(one.Name, refusal)
		}
	}
	after := hero.me().fighter.Body
	if after.Damage <= before.Damage || after.Attack[fight.Slash] == 0 || after.Attack[fight.Impact] != 0 || after.Delay != 2*before.Delay || after.Armor <= before.Armor || after.Block != 20 || after.Protection[fight.Cleave] == 0 {
		t.Errorf("%+v", after)
	}
	if hero.facts["damage"] != int32(after.Damage) || hero.facts["block"] != 20_000 || hero.facts["attack.impact"] != 0 {
		t.Errorf("%v", hero.facts)
	}
}

// TestManyFight lets many people fight, come and go, and checks all that they
// are told.
func TestManyFight(t *testing.T) {
	t.Parallel()
	var spawns []world.Spawn
	for index := range 12 {
		kind := kindOf(t, []string{"big rat", "giant wasp"}[index%2])
		kind.Notices, kind.Level, kind.MostLevel, kind.Wanders = 4, 1, 2, true
		spawns = append(spawns, spawnAt(beside(float64(index%4)*3-4, float64(index/4)*3-3), kind))
	}
	game := newArena(t, spawns...)
	for _, dens := range game.dens {
		for _, den := range dens {
			spawn := *den.spawn
			spawn.Every = 100 * TickTime
			den.spawn = &spawn
		}
	}
	broken := 0
	game.options.Panicked = func() { broken++ }
	random := rand.New(rand.NewPCG(3, 4))
	won, lost := 0, 0
	game.options.Fought = func(_ int64, isWon bool) {
		if isWon {
			won++
		} else {
			lost++
		}
	}
	var all []*warrior
	for id := range session.Character(8) {
		all = append(all, fightWith(t, game, id+1, beside(random.Float64()*8-4, random.Float64()*6-3), &saved.State{Items: &saved.Items{List: []saved.Item{{Definition: "sword", Count: 1, Slot: "weapon"}}},
			Skills: &saved.Skills{List: []saved.Skill{{Name: "skill_slash_weapons", Experience: 5000}}}}))
		for _, other := range all[:id] {
			other.hear()
		}
	}
	for tick := range 12_000 {
		for _, warrior := range all {
			if warrior.answer != nil {
				warrior.visit.Answered()
			}
			if random.IntN(20) == 0 {
				ids := []uint32{0, 9999, warrior.me_}
				for id := range warrior.others {
					ids = append(ids, id, id, id)
				}
				slices.Sort(ids)
				warrior.visit.Ask(Request{Number: 1, Act: Aim, Thing: ids[random.IntN(len(ids))], Attack: random.IntN(5) > 0})
			}
			if random.IntN(40) == 0 {
				for id := range warrior.things {
					warrior.visit.Ask(Request{Number: 2, Act: []Act{Open, TakeAll}[random.IntN(2)], Thing: id})
					break
				}
			}
			if me := warrior.me(); random.IntN(100) == 0 || !isWithin(me.at, walk.Position{X: int64(arena.x * unit), Y: int64(arena.y * unit)}, 12) {
				at := beside(random.Float64()*8-4, random.Float64()*6-3)
				me.at, me.jumped = walk.Position{X: int64(at.x * unit), Y: int64(at.y * unit)}, true
			}
		}
		game.Tick()
		for _, warrior := range all {
			warrior.hear()
		}
		if tick%500 == 499 {
			one := all[random.IntN(len(all))]
			game.Leave(one.visit)
			for range random.IntN(50) {
				game.Tick()
				for _, other := range all {
					if other != one {
						other.hear()
					}
				}
			}
			one.answer = nil
			one.enter(nil)
			for _, other := range all {
				if other != one {
					other.hear()
				}
			}
		}
	}
	if broken > 0 || won < 20 || lost == 0 {
		t.Error(broken, "mistakes,", won, "won,", lost, "lost")
	}
	if len(game.piles.corpses) > won+12 {
		t.Error(len(game.piles.corpses), "corpses")
	}
	t.Log(won, "won,", lost, "lost")
}

func TestDyingAgainRenewsTheWeakness(t *testing.T) {
	t.Parallel()
	game := newArena(t)
	hero := fightWith(t, game, 1, arena, nil)
	die := func() { game.contain(hero.me(), func(one *character) { game.die(one, nil) }) }
	die()
	hero.tick()
	for range 100 * ticksPerSecond {
		hero.tick()
	}
	die()
	delete(hero.effects, Weakness)
	hero.tick()
	if hero.effects[Weakness].Seconds != 300 {
		t.Errorf("%+v", hero.effects)
	}
	// Whatever else changes, that time passes is not told, of poison neither.
	hero.me().fighter.poison = poison{each: 1, left: poisonSeconds}
	hero.me().changeState()
	hero.tick()
	for kind, effect := range hero.effects {
		effect.Name = "known"
		hero.effects[kind] = effect
	}
	for range (poisonSeconds - 1) * ticksPerSecond {
		hero.me().changeState()
		hero.tick()
		if len(hero.effects) != 2 || hero.effects[Weakness].Name != "known" || hero.effects[Poisoned].Name != "known" {
			t.Fatalf("%+v", hero.effects)
		}
	}
}

// One that stands still fights whom it can strike, though it comes no closer.
func TestWhoeverStandsStillKeepsFighting(t *testing.T) {
	t.Parallel()
	game := newArena(t, spawnAt(beside(1, 0), kindOf(t, "big rat")))
	hero := fightWith(t, game, 1, arena, nil)
	hero.tick()
	rat := game.creature(0)
	rat.creature.kind = &world.Creature{Weight: 1, StandsStill: true, Notices: 4, Fighter: rat.creature.kind.Fighter}
	hero.me().at = walk.Position{X: rat.at.X + 13*unit/10, Y: rat.at.Y}
	rat.fighter.MaxHealth, rat.fighter.health = 1e9, 1e9
	hero.me().fighter.MaxHealth, hero.me().fighter.health = 1e9, 1e9
	hero.attack()
	hero.until("is hurt", 400, func() bool { return rat.fighter.health < rat.fighter.MaxHealth })
	for range 3 * noWayTicks {
		if hero.tick(); rat.creature.mood != hunting || rat.fighter.health == rat.fighter.MaxHealth {
			t.Fatal("gave up")
		}
	}
}

// Somebody whom creatures do not strike does not keep them busy for others.
func TestNobodyIsADecoy(t *testing.T) {
	t.Parallel()
	game := newArena(t, spawnAt(beside(1, 0), kindOf(t, "big rat")))
	decoy := &carrier{T: t, game: game, id: 1}
	decoy.enter(&saved.State{Items: &saved.Items{}, Self: &saved.Self{At: saved.Place{Plane: arena.plane, X: int32(arena.x * unit), Y: int32(arena.y * unit)}}})
	rat := game.creature(0)
	for range 100 {
		game.Tick()
		decoy.hear()
	}
	if rat.creature.target != decoy.me() {
		t.Fatal("does not follow")
	}
	hero := fightWith(t, game, 2, beside(1, 1), nil)
	rat.fighter.MaxHealth, rat.fighter.health = 1e9, 1e9
	hero.attack()
	hero.until("is struck", 600, func() bool { return hero.me().hero.hasFought && rat.creature.target == hero.me() && rat.struck > 0 })
}

// Another page is no way out of a fight.
func TestChangingThePageInAFight(t *testing.T) {
	t.Parallel()
	game := newArena(t, spawnAt(beside(1, 0), kindOf(t, "big rat")))
	hero := fightWith(t, game, 1, arena, nil)
	hero.until("is struck", 200, func() bool { return hero.me().hero.hasFought })
	fought := hero.me().hero.fought
	page := &carrier{T: t, game: game, id: 1}
	page.visit = game.Enter(Entry{ID: 1, Seat: 2, Strength: 4, SeesItems: true, KnowsSpeed: true})
	page.things, page.carried, page.contents = map[uint32]Thing{}, map[uint32]ItemState{}, map[uint32]ItemState{}
	channel := game.WaitToLeave(1)
	game.Tick()
	page.hear()
	if wait := <-channel; wait != leaveTicks*TickTime {
		t.Error("may leave after", wait)
	}
	rat, last := game.creature(0), uint32(0)
	for range 2 * dangerTicks {
		game.Tick()
		page.hear()
		if rat.struck > fought {
			last = rat.struck
		}
	}
	if last == 0 || last >= fought+dangerTicks {
		t.Errorf("struck last at %d after a fight at %d", last, fought)
	}
}

// Who walked out of a secret passage in this tick can strike in it.
func TestWhereSomebodyIsCountsAtOnce(t *testing.T) {
	t.Parallel()
	game := newArena(t, spawnAt(beside(1, 0), kindOf(t, "big rat")))
	hero := fightWith(t, game, 1, arena, nil)
	hero.tick()
	hero.attack()
	for range 100 {
		hero.me().inWall = true
		hero.tick()
	}
	if hero.me().struck == 0 {
		t.Error("strikes only a tick later")
	}
}
