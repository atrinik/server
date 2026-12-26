package game

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/trade"
	"github.com/atrinik/server/internal/world"
)

var loadLooks = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/looks.twpack")
})

func newGallery(t testing.TB) *Game {
	t.Helper()
	places, err := loadLooks()
	if err != nil {
		t.Fatal(err)
	}
	game := New(Options{World: places, Seed: [2]uint64{1, 2}})
	clear(game.dens)
	return game
}

var gallery = place{"overworld", 0, 36.5, 1649.5}

// onlooker keeps what a page knows about how others look.
type onlooker struct {
	*testing.T
	game       *Game
	id         session.Character
	visit      *Visit
	own        uint32
	known      map[uint32]*items.Figure
	conditions map[uint32]Conditions
	isPlayer   map[uint32]bool
	things     map[uint32]Thing
	updates    []Update
	// figures is how many figures of others came in the last tick, bytes how
	// much was new.
	figures, bytes int
}

func dressed(list ...saved.Item) *saved.State { return at(archer(list...), gallery) }

func (game *Game) comes(t *testing.T, id session.Character, seesFigures bool, state *saved.State) *onlooker {
	t.Helper()
	one := &onlooker{T: t, game: game, id: id}
	one.visit = game.Enter(Entry{ID: id, Seat: uint64(id), State: state, Strength: 100, Name: fmt.Sprint("Hero ", id), Fighter: game.options.World.PlayerLook("human_male").Fighter,
		SeesItems: true, SeesFights: true, SeesFigures: seesFigures})
	return one
}

func (one *onlooker) me() *character { return one.game.find(one.id) }

func (one *onlooker) hear() {
	one.Helper()
	updates, err := one.visit.Take()
	if err != nil {
		one.Fatal(err)
	}
	one.updates, one.figures, one.bytes = updates, 0, 0
	for index := range updates {
		update := &updates[index]
		if update.Answer != nil {
			if update.Answer.Refusal != items.None {
				one.Fatal("refused:", update.Answer.Refusal)
			}
			one.visit.Answered()
		}
		if update.Arrived != nil {
			one.own, one.known, one.conditions = update.Arrived.Own, map[uint32]*items.Figure{}, map[uint32]Conditions{}
			one.isPlayer, one.things = map[uint32]bool{}, map[uint32]Thing{}
		}
		sight := update.Sight
		if sight == nil {
			continue
		}
		if own := sight.Own; own != nil && own.New {
			one.known[own.ID], one.conditions[own.ID], one.isPlayer[own.ID] = own.Figure, own.Conditions, true
		}
		isNew := map[uint32]bool{}
		for _, other := range sight.Others {
			if other.IsPlayer && !one.me().seesFigures != (other.Figure == nil) || !other.IsPlayer && other.Figure != nil {
				one.Fatalf("%+v", other)
			}
			one.known[other.ID], one.conditions[other.ID], one.isPlayer[other.ID] = other.Figure, other.Conditions, other.IsPlayer
			isNew[other.ID] = true
			if one.bytes += 40 + len(other.Name); other.Figure != nil {
				one.bytes += other.Figure.Bytes
			}
		}
		for _, thing := range sight.Things {
			one.things[thing.ID] = thing
			one.bytes += 40 + len(thing.Name)
		}
		for _, id := range sight.Gone {
			delete(one.known, id)
			delete(one.things, id)
		}
		for _, figure := range sight.Figures {
			if !one.isPlayer[figure.ID] || isNew[figure.ID] || one.known[figure.ID] != nil && one.known[figure.ID].Print == figure.Figure.Print {
				one.Fatalf("a figure too much: %+v", figure)
			}
			if one.known[figure.ID] = figure.Figure; figure.ID != one.own {
				one.figures++
				one.bytes += figure.Figure.Bytes
			}
		}
		for _, now := range sight.Conditions {
			if isNew[now.ID] || one.conditions[now.ID] == now.Conditions {
				one.Fatalf("conditions too much: %+v", now)
			}
			one.conditions[now.ID] = now.Conditions
		}
		if one.figures > mostFigures || one.bytes > mostSightBytes || len(sight.Conditions) > one.game.mostOthers+1 {
			one.Fatal("too much at once:", one.figures, one.bytes, len(sight.Conditions))
		}
	}
}

// as is what the page knows of somebody.
func (one *onlooker) of(two *character) (*items.Figure, uint32) {
	if two.id == one.id {
		return one.known[one.own], one.own
	}
	known := one.me().view.of(two)
	if known == nil {
		return nil, 0
	}
	return one.known[known.newest.ID], known.newest.ID
}

func (one *onlooker) wear(definition string, isOn bool) {
	one.Helper()
	act := Request{Act: TakeOff}
	if isOn {
		act = Request{Act: Wear, Slot: one.game.options.World.Items().Look(definition).Fits}
	}
	one.does(act, definition, !isOn)
}

func (one *onlooker) drop(definition string) {
	one.Helper()
	one.does(Request{Act: Drop, Count: 1}, definition, false)
}

// does asks for something with an item that is worn, or is not.
func (one *onlooker) does(act Request, definition string, isWorn bool) {
	one.Helper()
	for _, told := range one.me().holding.stacks {
		if told.stack.Definition() == definition && (told.stack.Slot != items.NoSlot) == isWorn {
			act.Number, act.Item = 1, told.id
			one.visit.Ask(act)
			return
		}
	}
	one.Fatal("has no", definition)
}

func names(figure *items.Figure) string {
	if figure == nil {
		return "none"
	}
	all := ""
	for _, part := range figure.Parts {
		all += part.Name + " "
	}
	return all
}

func pass(ticks int, all ...*onlooker) {
	for range ticks {
		all[0].game.Tick()
		for _, one := range all {
			one.hear()
		}
	}
}

func TestOthersSeeWhatIsWorn(t *testing.T) {
	t.Parallel()
	game := newGallery(t)
	me := game.comes(t, 1, true, dressed(worn("plate_mail", "body", 1), worn("cape", "", 1), worn("whip", "", 1)))
	pass(3, me)
	other, blind := game.comes(t, 2, true, dressed()), game.comes(t, 3, false, dressed())
	pass(3, me, other, blind)
	expect := func(who *onlooker, whom *onlooker, want string) {
		t.Helper()
		if figure, _ := who.of(whom.me()); names(figure) != want {
			t.Fatalf("%q, not %q", names(figure), want)
		}
	}
	expect(me, me, "plate pauldrons ")
	expect(other, me, "plate pauldrons ")
	expect(me, other, "")
	expect(blind, me, "none")
	expect(blind, blind, "none")
	pass(figureTicks, me, other, blind)
	me.wear("cape", true)
	pass(1, me, other, blind)
	expect(me, me, "cape plate pauldrons ")
	expect(other, me, "cape plate pauldrons ")
	// The next one is told to oneself, and to others a second after the last.
	me.wear("plate_mail", false)
	pass(1, me, other, blind)
	expect(me, me, "cape ")
	pass(figureTicks-2, me, other, blind)
	expect(other, me, "cape plate pauldrons ")
	pass(1, me, other, blind)
	expect(other, me, "cape ")
	// What is as before is not told, nor what does not show.
	pass(figureTicks, me, other, blind)
	me.wear("whip", true)
	pass(1, me, other, blind)
	if len(me.updates) != 1 || len(me.updates[0].Sight.sees()) != 0 || len(other.updates) != 0 {
		t.Fatalf("%+v %+v", me.updates, other.updates)
	}
	// Off and on within a second, right after a change.
	me.wear("plate_mail", true)
	pass(1, me, other, blind)
	expect(other, me, "cape plate pauldrons ")
	me.wear("cape", false)
	pass(1, me, other, blind)
	me.wear("cape", true)
	pass(1, me, other, blind)
	for range 2 * figureTicks {
		if pass(1, me, other, blind); len(other.updates) != 0 {
			t.Fatalf("%+v", other.updates[0].Sight)
		}
	}
	expect(other, me, "cape plate pauldrons ")
	// Somebody who comes now sees at once what the others see.
	late := game.comes(t, 4, true, dressed())
	pass(1, me, other, blind, late)
	expect(late, me, "cape plate pauldrons ")
}

func (sight *Sight) sees() []NewFigure {
	if sight == nil {
		return nil
	}
	return sight.Figures
}

func TestOthersSeeConditions(t *testing.T) {
	t.Parallel()
	game := newGallery(t)
	me, other, blind := game.comes(t, 1, true, dressed()), game.comes(t, 2, true, dressed()), game.comes(t, 3, false, dressed())
	pass(3, me, other, blind)
	expect := func(want Conditions) {
		t.Helper()
		_, seen := other.of(me.me())
		if me.conditions[me.own] != want || other.conditions[seen] != want {
			t.Fatal(me.conditions, other.conditions, want)
		}
		for _, told := range blind.conditions {
			if told != 0 {
				t.Fatal(blind.conditions)
			}
		}
	}
	expect(0)
	hero, fighter := me.me().hero, me.me().fighter
	fighter.poison = poison{each: 1, left: 2}
	pass(1, me, other, blind)
	expect(IsPoisoned)
	hero.weak = 60
	pass(1, me, other, blind)
	expect(IsPoisoned | IsWeak)
	pass(45, me, other, blind)
	expect(IsWeak)
	late := game.comes(t, 4, true, dressed())
	pass(1, me, other, blind, late)
	if _, seen := late.of(me.me()); late.conditions[seen] != IsWeak {
		t.Fatal(late.conditions)
	}
	pass(20, me, other, blind, late)
	expect(0)
	for range 100 {
		pass(1, me, other, blind, late)
		for _, update := range other.updates {
			if update.Sight != nil && len(update.Sight.Conditions) != 0 {
				t.Fatal("told without need")
			}
		}
	}
}

// The same is true of creatures, which never have a figure.
func TestOthersSeeAPoisonedRat(t *testing.T) {
	t.Parallel()
	game := newGallery(t)
	game.populate([]world.Spawn{{At: world.At("overworld", 0, 37, 1650), FirstIsCertain: true, OneIn: 1, Creatures: []world.Creature{prey(t)}, Every: 60 * 60 * ticksPerSecond * TickTime}})
	for _, dens := range game.dens {
		dens[0].due = 1
	}
	me := game.comes(t, 1, true, dressed())
	pass(3, me)
	var rat *character
	for index := range me.me().view.others {
		rat = me.me().view.others[index].character
	}
	if rat == nil || rat.creature == nil {
		t.Fatal("no rat")
	}
	rat.fighter.poison = poison{each: 1, left: 100}
	pass(1, me)
	if _, id := me.of(rat); id == 0 || me.conditions[id] != IsPoisoned || me.known[id] != nil {
		t.Fatal(me.conditions, me.known)
	}
}

// In a crowd that changes clothes all the time, everybody gets a turn.
func TestACrowdChangesClothes(t *testing.T) {
	t.Parallel()
	game := newGallery(t)
	me := game.comes(t, 1, true, dressed())
	crowd := []*onlooker{me}
	for index := range 40 {
		crowd = append(crowd, game.comes(t, session.Character(index+2), index%2 == 0, dressed(worn("cape", "cloak", 1), worn("plate_mail", "body", 1))))
	}
	pass(figureTicks+2, crowd...)
	last, longest := map[uint32]uint32{}, uint32(0)
	for round := range 10 * figureTicks {
		if round%4 == 0 {
			for _, one := range crowd[1:] {
				one.wear("cape", round%8 != 0)
			}
		}
		pass(1, crowd...)
		for _, update := range me.updates {
			for _, one := range update.Sight.sees() {
				if before, isKnown := last[one.ID]; isKnown {
					if longest = max(longest, game.tick-before); game.tick-before < figureTicks/4 {
						t.Fatal("told again after", game.tick-before)
					}
				}
				last[one.ID] = game.tick
			}
		}
	}
	if len(last) != 40 || longest > 4*figureTicks {
		t.Fatal(len(last), "were told of, after at most", longest)
	}
	pass(3*figureTicks, crowd...)
	for _, one := range crowd {
		if !one.me().seesFigures {
			continue
		}
		for _, two := range crowd {
			if figure, _ := one.of(two.me()); figure == nil || figure.Print != two.me().ownFigure.Print {
				t.Fatalf("%d sees %s of %d", one.id, names(figure), two.id)
			}
		}
	}
}

// Whoever wears a lot takes room, so that a crowd comes in several updates, and
// creatures come first.
func TestACrowdComesInParts(t *testing.T) {
	t.Parallel()
	rat := prey(t)
	rat.Fighter = nil
	var spawns []world.Spawn
	for index := range 5 {
		spawns = append(spawns, world.Spawn{At: world.At("overworld", 0, int64(34+index), 1650), FirstIsCertain: true, OneIn: 1, Creatures: []world.Creature{rat}, Every: 60 * 60 * ticksPerSecond * TickTime})
	}
	game := newGallery(t)
	game.populate(spawns)
	for _, dens := range game.dens {
		for _, den := range dens {
			den.due = 1
		}
	}
	gear := []saved.Item{worn("plate_mail", "body", 1), worn("cape", "cloak", 1), worn("helmet", "head", 1), worn("greaves", "legs", 1), worn("boots", "feet", 1),
		worn("ring", "right_ring", 1), worn("ring", "left_ring", 1), worn("ice_blade", "weapon", 1), worn("buckler", "shield", 1), worn("bow", "ranged", 1)}
	var crowd []*onlooker
	for index := range 300 {
		crowd = append(crowd, game.comes(t, session.Character(index+2), false, dressed(gear...)))
	}
	pass(3, crowd...)
	me := game.comes(t, 1, true, dressed(gear...))
	pass(1, me)
	creatures := 0
	for id := range me.known {
		if !me.isPlayer[id] {
			creatures++
		}
	}
	if creatures != 5 || len(me.known) > 200 {
		t.Fatal(creatures, "creatures of", len(me.known))
	}
	ticks := 1
	for ; len(me.known) < 306; ticks++ {
		if pass(1, me); ticks > 20 {
			t.Fatal("only", len(me.known))
		}
	}
	if ticks < 3 || ticks > 8 {
		t.Fatal(ticks, "ticks")
	}
}

// For a slow connection players wait, and creatures do not. Nobody is named
// whom the page does not know.
func TestSlowConnectionsSeePlayersLater(t *testing.T) {
	t.Parallel()
	game := newGallery(t)
	me := game.comes(t, 1, true, dressed(worn("cape", "", 1)))
	pass(2, me)
	other := game.comes(t, 2, true, dressed(worn("plate_mail", "body", 1), worn("cape", "", 1), worn("apple", "", 1)))
	slow := func() {
		me.visit.mu.Lock()
		me.visit.waiting = mostWaitingBytes / 2
		me.visit.mu.Unlock()
	}
	for range 5 {
		slow()
		pass(1, me, other)
		if known := me.me().view.of(other.me()); known != nil {
			t.Fatalf("%+v", known)
		}
		if me.me().view.finds(other.me()) != 0 {
			t.Fatal("is named")
		}
	}
	if _, id := other.of(me.me()); id == 0 {
		t.Fatal("the other connection waits, too")
	}
	// The own figure and conditions come at once.
	slow()
	me.wear("cape", true)
	me.me().hero.weak = 1000
	pass(1, me, other)
	if figure, _ := me.of(me.me()); names(figure) != "cape " || me.conditions[me.own] != IsWeak {
		t.Fatal(names(figure), me.conditions)
	}
	pass(1, me, other)
	if figure, _ := me.of(other.me()); names(figure) != "plate pauldrons " {
		t.Fatal(names(figure))
	}
	// Neither do new figures and things on the ground come, but conditions do.
	pass(figureTicks, me, other)
	other.wear("cape", true)
	other.me().hero.weak = 1000
	things := len(me.things)
	slow()
	pass(1, me, other)
	other.drop("apple")
	for range 5 {
		slow()
		pass(1, me, other)
		if figure, id := me.of(other.me()); names(figure) != "plate pauldrons " || me.conditions[id] != IsWeak || len(me.things) != things {
			t.Fatal(names(figure), me.conditions, len(me.things))
		}
	}
	pass(1, me, other)
	if figure, _ := me.of(other.me()); names(figure) != "cape plate pauldrons " || len(me.things) != things+1 {
		t.Fatal(names(figure), len(me.things))
	}
}

// Pages that do not know about figures get none, and no dyes. The others see the
// dyes of things that are not identified as well.
func TestDyesAreTold(t *testing.T) {
	t.Parallel()
	game := newGallery(t)
	dyed := saved.Item{Definition: "secret_plate", Count: 1, Fields: saved.Fields{"dye.2": "black", "dye.3": "no such dye"}}
	for id, seesFigures := range map[session.Character]bool{1: true, 2: false} {
		one := game.comes(t, id, seesFigures, dressed(dyed))
		pass(1, one)
		var item ItemState
		for _, update := range one.updates {
			if update.Inventory != nil && len(update.Inventory.Items) > 0 {
				item = update.Inventory.Items[0]
			}
		}
		want := [4]string{}
		if seesFigures {
			want[1] = "black"
		}
		if item.IsIdentified || item.Dyes != want || item.IsMagical {
			t.Errorf("%+v", item)
		}
		list := one.me().carried.Saved().List
		if len(list) != 1 || list[0].Fields["dye.2"] != "black" || list[0].Fields["dye.3"] != "no such dye" {
			t.Errorf("%+v", list)
		}
		game.Remove(id)
	}
}

// Only pages that can show dyes hear of an item that was dyed.
func TestDyeingIsToldOnce(t *testing.T) {
	t.Parallel()
	places, err := loadLooks()
	if err != nil {
		t.Fatal(err)
	}
	cape := func(fields saved.Fields) []items.Stack {
		list := saved.Items{List: []saved.Item{{Definition: "cape", Count: 1, Fields: fields}}}
		return items.Bring(places.Items(), &list, 0, 100).Stacks // All with the same key.
	}
	for _, seesDyes := range []bool{true, false} {
		holding := &holding{seesDyes: seesDyes}
		before, _, _ := holding.compare(nil, cape(nil))
		_, changed, gone := holding.compare(before, cape(saved.Fields{"dye.1": "black"}))
		if (len(changed) == 1) != seesDyes || len(gone) != 0 {
			t.Error(seesDyes, changed, gone)
		}
	}
}

// The same goes for shops and for talks.
func TestDyesInShopsAndTalks(t *testing.T) {
	t.Parallel()
	game := newGallery(t)
	list := saved.Items{List: []saved.Item{{Definition: "cape", Count: 1, Fields: saved.Fields{"dye.1": "black"}}}}
	stack := items.Bring(game.options.World.Items(), &list, 0, 100).Stacks[0]
	for id, seesFigures := range map[session.Character]bool{1: true, 2: false} {
		one := game.comes(t, id, seesFigures, dressed())
		pass(1, one)
		me := one.me()
		want := [4]string{}
		if seesFigures {
			want[0] = "black"
		}
		var change TradeChange
		me.shop = &shop{}
		game.compareOffers(me, []*trade.Good{{Item: stack.Item, Gives: 1, Costs: []items.Stack{stack}}}, &change)
		me.shop = nil
		if len(change.Offers) != 1 || change.Offers[0].Item.Dyes != want || change.Offers[0].Costs[0].Dyes != want {
			t.Errorf("%+v", change)
		}
		var update Update
		view := stack.View()
		me.seesTalks, me.talk, me.speech = true, &talk{}, &story.Speech{Title: "A cape", Parts: []story.SpeechPart{{Item: &view}}}
		game.tellStory(me, &update)
		me.seesTalks, me.talk = false, nil
		if update.Speech == nil || update.Speech.Parts[0].Item.Dyes != want {
			t.Errorf("%+v", update.Speech)
		}
		game.Remove(id)
	}
}

func TestWorldsWithoutLooksTellNoFigures(t *testing.T) {
	t.Parallel()
	game := newRange(t)
	clear(game.dens)
	one := game.comes(t, 1, true, dressed(worn("sword", "weapon", 1)))
	pass(3, one)
	if one.me().seesFigures || one.known[one.own] != nil {
		t.Fatal("has a figure")
	}
}

// It makes no difference how many goroutines tell of the others, whatever these
// wear, have, and do.
func TestTellersAgree(t *testing.T) {
	t.Parallel()
	play := func(lookers int) string {
		game := newGallery(t)
		game.lookers = lookers
		random := rand.New(rand.NewPCG(5, 5))
		visits := make([]*Visit, 70)
		for index := range visits {
			id := session.Character(index + 1)
			state := at(archer(saved.Item{Definition: "cape", Slot: "cloak", Count: 1}, saved.Item{Definition: "ice_blade", Slot: "weapon", Count: 1}), gallery)
			visits[index] = game.Enter(Entry{ID: id, Seat: 1, State: state, Strength: 100, Name: fmt.Sprint("Hero ", id), Fighter: game.options.World.PlayerLook("human_male").Fighter,
				SeesItems: true, SeesFights: index%5 != 0, SeesFigures: index%3 != 0})
		}
		all, figures, health, conditions, acts := sha256.New(), 0, 0, 0, 0
		for tick := range uint32(150) {
			for index, visit := range visits {
				visit.Steps(tick+1, []Direction{{int8(random.IntN(255) - 127), int8(random.IntN(255) - 127)}})
				one := game.find(session.Character(index + 1))
				if one == nil {
					continue // It enters with the first tick.
				}
				switch stack := random.IntN(2); random.IntN(12) {
				case 0:
					request := Request{Number: tick, Act: TakeOff, Item: one.holding.stacks[stack].id}
					if one.carried.Stacks[stack].Slot == items.NoSlot {
						request.Act = Wear
					}
					visit.Ask(request)
				case 1:
					one.fighter.health = 1 + random.Int64N(one.fighter.MaxHealth)
				case 2:
					one.hero.weak = random.IntN(2) * 1000
				case 3:
					one.struck, one.act, game.struckAt = game.tick+1, casts, game.tick+1 // In the coming tick.
				}
			}
			game.Tick()
			for _, visit := range visits {
				said, err := visit.Take()
				if err != nil {
					t.Fatal(err)
				}
				visit.Answered()
				for _, update := range said {
					if update.Sight != nil {
						figures, health, conditions = figures+len(update.Sight.Figures), health+len(update.Sight.Health), conditions+len(update.Sight.Conditions)
					}
					if update.Fight != nil {
						acts += len(update.Fight.Acts)
					}
				}
				told, err := json.Marshal(said)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = all.Write(told)
			}
		}
		if min(figures, health, conditions, acts) < 1000 {
			t.Error("too little happens:", figures, health, conditions, acts)
		}
		return string(all.Sum(nil))
	}
	if one := play(1); one != play(2) || one != play(mostLookers) {
		t.Error("they do not agree")
	}
}

// Several goroutines tell of the others. A mistake in one of them costs only the
// player that is told.
func TestMistakeWhileTelling(t *testing.T) {
	t.Parallel()
	usesNil(t)
	game := newGallery(t)
	var stacks []string
	game.options.Panicked = func() { stacks = append(stacks, string(debug.Stack())) }
	var all []*onlooker
	for id := range session.Character(40) {
		all = append(all, game.comes(t, id+1, true, dressed()))
	}
	game.Tick()
	for _, one := range all {
		one.hear()
	}
	broken := []*onlooker{all[20], all[30]}
	for _, one := range broken {
		one.me().view.others[3].character = nil
	}
	game.Tick()
	for _, one := range all {
		if slices.Contains(broken, one) {
			if _, err := one.visit.Take(); !errors.Is(err, ErrBroken) || one.me() != nil {
				t.Error(err)
			}
			continue
		}
		one.hear()
		if len(one.me().view.others) != 39 {
			t.Error(one.id, len(one.me().view.others))
		}
	}
	// The report is made while one can still see where it was.
	if len(stacks) != 2 || !strings.Contains(stacks[0], ".tellOthers(") || !strings.Contains(stacks[1], ".tellOthers(") {
		t.Error(len(stacks), stacks)
	}
}
