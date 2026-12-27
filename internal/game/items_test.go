package game

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

var loadItems = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/items.twpack")
})

// carrier is a player who keeps the books like a browser.
type carrier struct {
	*testing.T
	game     *Game
	id       session.Character
	visit    *Visit
	request  uint32
	things   map[uint32]Thing
	carried  map[uint32]ItemState
	contents map[uint32]ItemState
	open     uint32
	money    int64
	load     LoadState
	updates  []Update
	answer   *Answer
}

func newItems(t testing.TB) *Game {
	t.Helper()
	town, err := loadItems()
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{World: town, Seed: [2]uint64{1, 2}})
}

// enterWith lets somebody in who has these items. Nil is somebody new.
func enterWith(t *testing.T, game *Game, id session.Character, list []saved.Item) *carrier {
	t.Helper()
	carrier := &carrier{T: t, game: game, id: id}
	state := &saved.State{}
	if list != nil {
		state.Items = &saved.Items{List: list}
	}
	carrier.enter(state)
	return carrier
}

func (carrier *carrier) enter(state *saved.State) {
	carrier.Helper()
	carrier.things, carrier.carried, carrier.contents = map[uint32]Thing{}, map[uint32]ItemState{}, map[uint32]ItemState{}
	carrier.visit = carrier.game.Enter(Entry{ID: carrier.id, Seat: 1, State: state, Strength: 4, StartingItems: "start", SeesItems: true, KnowsSpeed: true})
	carrier.game.Tick()
	carrier.hear()
}

func (carrier *carrier) me() *character { return carrier.game.find(carrier.id) }

// hear takes in what was told, and checks that it makes sense.
func (carrier *carrier) hear() {
	carrier.Helper()
	updates, err := carrier.visit.Take()
	if err != nil {
		carrier.Fatal(err)
	}
	take := func(all map[uint32]ItemState, isStart bool, states []ItemState, gone []uint32) {
		if isStart {
			clear(all)
		}
		for _, one := range states {
			all[one.ID] = one
		}
		for _, id := range gone {
			if _, isKnown := all[id]; !isKnown {
				carrier.Fatal("gone, but was never there:", id)
			}
			delete(all, id)
		}
	}
	carrier.updates, carrier.answer = updates, nil
	for _, update := range updates {
		if update.Arrived != nil {
			clear(carrier.things)
			clear(carrier.contents)
			carrier.open = 0
		}
		if update.Sight != nil {
			for _, one := range update.Sight.Things {
				carrier.things[one.ID] = one
			}
			for _, id := range update.Sight.Gone {
				delete(carrier.things, id)
			}
		}
		if inventory := update.Inventory; inventory != nil {
			take(carrier.carried, inventory.IsStart, inventory.Items, inventory.Gone)
			if inventory.Money != nil {
				carrier.money = inventory.Money.Copper
			}
			if inventory.Load != nil {
				carrier.load = *inventory.Load
			}
		}
		if update.Closed != 0 {
			if update.Closed != carrier.open {
				carrier.Fatal("closed", update.Closed, "but open is", carrier.open)
			}
			carrier.open = 0
			clear(carrier.contents)
		}
		if contents := update.Contents; contents != nil {
			if !contents.IsStart && contents.Thing != carrier.open {
				carrier.Fatal("contents of", contents.Thing, "but open is", carrier.open)
			}
			carrier.open = contents.Thing
			take(carrier.contents, contents.IsStart, contents.Items, contents.Gone)
		}
		if update.Answer != nil {
			carrier.answer = update.Answer
			carrier.visit.Answered()
		}
	}
}

// ask makes a request and returns the refusal.
func (carrier *carrier) ask(request Request) items.Refusal {
	carrier.Helper()
	carrier.request++
	request.Number = carrier.request
	carrier.visit.Ask(request)
	carrier.game.Tick()
	carrier.hear()
	if carrier.answer == nil || carrier.answer.Request != carrier.request {
		carrier.Fatal("no answer to", request)
	}
	return carrier.answer.Refusal
}

func (carrier *carrier) must(request Request) {
	carrier.Helper()
	if refusal := carrier.ask(request); refusal != items.None {
		carrier.Fatalf("%+v is refused with %d", request, refusal)
	}
}

// at finds a thing in sight by its tile.
func (carrier *carrier) at(x, y int32) Thing {
	for _, one := range carrier.things {
		if one.Position.X>>10 == x && one.Position.Y>>10 == y {
			return one
		}
	}
	return Thing{}
}

// one finds an item by its name.
func one(all map[uint32]ItemState, name string) ItemState {
	var found ItemState
	for id, state := range all {
		if state.Name == name && (found.ID == 0 || id < found.ID) {
			found = state
		}
	}
	return found
}

func list(all map[uint32]ItemState) string {
	var texts []string
	for _, state := range all {
		text := fmt.Sprintf("%d %s", state.Count, state.Name)
		if state.Copper > 0 {
			text = fmt.Sprintf("%d copper", state.Copper)
		}
		if state.Worn != items.NoSlot {
			text += " worn"
		}
		texts = append(texts, text)
	}
	slices.Sort(texts)
	return strings.Join(texts, ", ")
}

func (carrier *carrier) expect(all map[uint32]ItemState, want string) {
	carrier.Helper()
	if got := list(all); got != want {
		carrier.Fatalf("%q, not %q", got, want)
	}
}

func (carrier *carrier) put(x, y float64) {
	carrier.Helper()
	me := carrier.me()
	me.at = walk.Position{X: int64(x * unit), Y: int64(y * unit)}
	carrier.game.Tick()
	carrier.hear()
}

// This is what row S3 is for: pick up, wear, into a chest and out again, drop,
// and still have the rest later.
func TestCarrying(t *testing.T) {
	t.Parallel()
	game, kept := newItems(t), &kept{states: make(map[session.Character]saved.State)}
	game.options.Save = kept.take
	player := enterWith(t, game, 1, nil)
	player.expect(player.carried, "1 apple, 1 helmet worn, 1 sack")
	if first := player.updates[0].Inventory; first == nil || !first.IsStart || first.Money == nil || first.Load == nil || len(first.Groups) != 10 {
		t.Fatalf("%+v", first)
	}
	apples := player.at(37, 1651)
	if apples.Kind != LooseItem || apples.Name != "apple" || apples.Count != 3 || apples.Others != 0 {
		t.Fatalf("%+v", apples)
	}
	player.must(Request{Act: Take, Thing: apples.ID, Count: 2})
	player.expect(player.carried, "1 helmet worn, 1 sack, 3 apple")
	if left := player.at(37, 1651); left.ID != apples.ID || left.Count != 1 {
		t.Fatalf("%+v", left)
	}
	player.must(Request{Act: Take, Thing: apples.ID, Count: 9})
	if left := player.at(37, 1651); left.ID != 0 {
		t.Fatalf("%+v", left)
	}
	if refusal := player.ask(Request{Act: Take, Thing: apples.ID}); refusal != items.Gone {
		t.Fatal(refusal)
	}

	chest := player.at(35, 1651)
	player.must(Request{Act: Open, Thing: chest.ID})
	player.expect(player.contents, "1 sword, 2 apple, 7 copper")
	player.must(Request{Act: Take, Item: one(player.contents, "sword").ID})
	sword := one(player.carried, "sword")
	player.must(Request{Act: Wear, Item: sword.ID})
	player.expect(player.carried, "1 helmet worn, 1 sack, 1 sword worn, 4 apple")
	player.must(Request{Act: Put, Item: sword.ID, Thing: chest.ID})
	player.expect(player.contents, "1 sword, 2 apple, 7 copper")
	player.must(Request{Act: TakeAll, Thing: chest.ID})
	player.expect(player.contents, "")
	player.expect(player.carried, "1 helmet worn, 1 sack, 1 sword, 6 apple")
	if player.money != 7 {
		t.Fatal(player.money)
	}
	player.must(Request{Act: DropCash, Count: 3})
	player.must(Request{Act: Drop, Item: one(player.carried, "apple").ID, Count: 4})
	mine := player.at(36, 1651)
	if mine.Name != "apple" || mine.Count != 4 || mine.Others != 1 {
		t.Fatalf("%+v", mine)
	}
	player.must(Request{Act: Close, Thing: chest.ID})

	game.Remove(1)
	game.Tick()
	state := kept.states[1]
	back := enterWith(t, newItems(t), 1, state.Items.List)
	back.expect(back.carried, "1 helmet worn, 1 sack, 1 sword, 2 apple")
	if state.Self.Money != 4 {
		t.Fatal(state.Self.Money)
	}
}

func TestOnlyOneGetsIt(t *testing.T) {
	t.Parallel()
	game := newItems(t)
	one, two := enterWith(t, game, 1, []saved.Item{}), enterWith(t, game, 2, []saved.Item{})
	one.hear()
	wins := make(map[int]int)
	for range 20 {
		apples := [2]Thing{one.at(37, 1651), two.at(37, 1651)}
		for index, player := range []*carrier{one, two} {
			player.request++
			player.visit.Ask(Request{Number: player.request, Act: Take, Thing: apples[index].ID})
		}
		game.Tick()
		one.hear()
		two.hear()
		winner, loser, number := one, two, 0
		if one.answer.Refusal != items.None {
			winner, loser, number = two, one, 1
		}
		wins[number]++
		if winner.answer.Refusal != items.None || loser.answer.Refusal != items.Gone || len(loser.carried) != 0 {
			t.Fatal(winner.answer, loser.answer, loser.carried)
		}
		winner.expect(winner.carried, "3 apple")
		// Back to where it was.
		winner.put(37.5, 1651.5)
		for _, stack := range winner.carried {
			winner.must(Request{Act: Drop, Item: stack.ID})
		}
		winner.put(36.5, 1651.5)
		loser.hear()
		if wins[0]+wins[1] < 10 {
			game.Tick() // Then the other one is first.
		}
	}
	if len(wins) != 2 {
		t.Fatal("always the same one:", wins)
	}
}

func TestReach(t *testing.T) {
	t.Parallel()
	player := enterWith(t, newItems(t), 1, []saved.Item{})
	apples, chest := player.at(37, 1651), player.at(35, 1651)
	player.must(Request{Act: Open, Thing: chest.ID})
	player.put(39.2, 1651.5)
	if player.open != 0 || !slices.ContainsFunc(player.updates, func(update Update) bool { return update.Closed == chest.ID }) {
		t.Fatal("still open")
	}
	for _, request := range []Request{{Act: Take, Thing: apples.ID}, {Act: Open, Thing: chest.ID}} {
		if refusal := player.ask(request); refusal != items.OutOfReach {
			t.Fatal(request, refusal)
		}
	}
	for _, request := range []Request{{Act: Take, Thing: 9999}, {Act: Take, Item: 1}, {Act: Take, Thing: chest.ID}, {Act: TakeAll, Thing: chest.ID}, {Act: Open, Thing: 1},
		{Act: Drop, Item: 5}, {Act: Put, Item: 5, Thing: chest.ID}, {Act: Wear, Item: 7}, {Act: TakeOff}, {Act: UseBag, Item: 3}, {Act: UseItem, Item: 3},
		{Act: Examine, Item: 3}, {Act: DropCash, Count: 1}, {Act: UseItem, Item: 3, OnThing: chest.ID}} {
		if refusal := player.ask(request); refusal != items.Gone {
			t.Fatal(request, refusal)
		}
	}
	player.must(Request{Act: Close, Thing: 1234})
	// The wall of the test world runs along y 1654. Nobody reaches or sees through it.
	player.put(45.5, 1655.4)
	if apple := player.at(45, 1656); apple.ID == 0 || player.ask(Request{Act: Open, Thing: apple.ID}) != items.None {
		t.Fatal("cannot reach the apple", apple)
	}
	if refusal := player.ask(Request{Act: Close, Thing: player.open}); refusal != items.None {
		t.Fatal(refusal)
	}
	player.put(45.5, 1653.5)
	if apple := player.at(45, 1656); apple.ID != 0 {
		t.Fatal("seen through the wall", apple)
	}
}

func TestChests(t *testing.T) {
	t.Parallel()
	game := newItems(t)
	player := enterWith(t, game, 1, []saved.Item{{Definition: "iron_key", Count: 1}, {Definition: "token", Count: 1}, {Definition: "bond", Count: 1}, {Definition: "stone_block", Count: 1}})
	open := func(x, y int32) items.Refusal { return player.ask(Request{Act: Open, Thing: player.at(x, y).ID}) }
	// Nobody is told what a chest is like before it is tried.
	for _, thing := range player.things {
		if thing.Kind == Chest && (thing.Name != "" || thing.Count != 0) {
			t.Fatalf("%+v", thing)
		}
	}
	if refusal := open(35, 1652); refusal != items.Locked {
		t.Fatal("what cannot be opened yet:", refusal)
	}
	if refusal := open(35, 1650); refusal != items.None {
		t.Fatal("the key does not fit:", refusal)
	}
	player.expect(player.contents, "1 apple, 1 great axe")
	// What the world only shows there stays.
	apple := one(player.contents, "apple").ID
	if refusal := player.ask(Request{Act: Take, Item: apple}); refusal != items.NotPossible {
		t.Fatal(refusal)
	}
	player.must(Request{Act: Examine, Item: apple})
	player.must(Request{Act: TakeAll, Thing: player.open})
	if refusal := player.ask(Request{Act: TakeAll, Thing: player.open}); refusal != items.NotPossible {
		t.Fatal(refusal)
	}
	player.expect(player.contents, "1 apple")
	// An equal one that somebody puts there stays apart, and can be taken.
	player.must(Request{Act: Take, Thing: player.at(37, 1651).ID})
	player.must(Request{Act: Put, Item: one(player.carried, "apple").ID, Thing: player.open})
	player.expect(player.contents, "1 apple, 3 apple")
	player.must(Request{Act: TakeAll, Thing: player.open})
	player.expect(player.contents, "1 apple")
	player.must(Request{Act: Drop, Item: one(player.carried, "apple").ID})
	player.must(Request{Act: Drop, Item: one(player.carried, "great axe").ID})
	if refusal := open(36, 1650); refusal != items.Trapped || player.open == 0 {
		t.Fatal(refusal, "or the other one is closed")
	}
	if refusal := open(36, 1650); refusal != items.None {
		t.Fatal(refusal)
	}
	player.expect(player.contents, "10000 copper")
	corpse := player.at(36, 1652)
	if corpse.Kind != Corpse {
		t.Fatalf("%+v", corpse)
	}
	player.must(Request{Act: Open, Thing: corpse.ID})
	for name, want := range map[string]items.Refusal{"token": items.CannotPut, "bond": items.CannotPut, "block of stone": items.CannotPut} {
		if refusal := player.ask(Request{Act: Put, Item: one(player.carried, name).ID, Thing: corpse.ID}); refusal != want {
			t.Fatal(name, refusal)
		}
	}
	if refusal := player.ask(Request{Act: Drop, Item: one(player.carried, "bond").ID}); refusal != items.CannotDrop {
		t.Fatal(refusal)
	}
	axe := player.at(36, 1651)
	player.must(Request{Act: Drop, Item: one(player.carried, "token").ID})
	if thing := player.at(36, 1651); thing != axe {
		t.Fatal("others can get a quest item", thing)
	}
	// Without the key it is locked.
	player.must(Request{Act: Drop, Item: one(player.carried, "iron key").ID})
	if refusal := open(35, 1650); refusal != items.Locked {
		t.Fatal(refusal)
	}
	player.expect(player.carried, "1 block of stone, 1 bond")

	// It is as new an hour after the last change, but not while it is open.
	chest := player.at(35, 1651)
	player.must(Request{Act: Open, Thing: chest.ID})
	player.must(Request{Act: Take, Item: one(player.contents, "apple").ID})
	game.tick += renewTicks
	other := enterWith(t, game, 2, []saved.Item{})
	player.hear()
	other.must(Request{Act: Open, Thing: other.at(35, 1651).ID})
	other.expect(other.contents, "1 sword, 7 copper")
	player.must(Request{Act: Close, Thing: chest.ID})
	other.must(Request{Act: Close, Thing: other.open})
	player.must(Request{Act: Open, Thing: chest.ID})
	player.expect(player.contents, "1 sword, 2 apple, 7 copper")
}

func TestSeveralLookIntoOneChest(t *testing.T) {
	t.Parallel()
	game := newItems(t)
	one, two := enterWith(t, game, 1, []saved.Item{}), enterWith(t, game, 2, []saved.Item{{Definition: "arrow", Count: 5}})
	one.hear()
	one.must(Request{Act: Open, Thing: one.at(35, 1651).ID})
	two.hear()
	two.must(Request{Act: Open, Thing: two.at(35, 1651).ID})
	one.hear()
	var arrows ItemState
	for _, state := range two.carried {
		arrows = state
	}
	two.must(Request{Act: Put, Item: arrows.ID, Thing: two.open, Count: 2})
	one.hear()
	one.expect(one.contents, "1 sword, 2 apple, 2 arrow, 7 copper")
	two.expect(two.carried, "3 arrow")
	one.must(Request{Act: TakeAll, Thing: one.open})
	two.hear()
	two.expect(two.contents, "")
	if len(one.carried) != 3 || one.money != 7 {
		t.Fatal(list(one.carried))
	}
}

func TestHeaps(t *testing.T) {
	t.Parallel()
	game := newItems(t)
	player := enterWith(t, game, 1, []saved.Item{{Definition: "arrow", Count: 9}, {Definition: "secret_ring", Count: 1}, {Definition: "secret_ring", Count: 1}, {Definition: "apple", Count: 1}})
	drop := func(name string, count int64) {
		player.must(Request{Act: Drop, Item: one(player.carried, name).ID, Count: count})
	}
	drop("arrow", 4)
	first := player.at(36, 1651)
	drop("ring", 0)
	drop("ring", 0)
	second := player.at(36, 1651)
	if second.ID == first.ID || second.Others != 2 {
		t.Fatalf("%+v %+v", first, second)
	}
	// Equal ones join, and then lie on top.
	drop("arrow", 1)
	if top := player.at(36, 1651); top.Name != "arrow" || top.Count != 5 || top.Others != 2 || top.ID == first.ID || top.ID == second.ID {
		t.Fatalf("%+v", top)
	}
	thing := player.at(36, 1651).ID
	player.must(Request{Act: Open, Thing: thing})
	player.expect(player.contents, "1 ring, 1 ring, 5 arrow")
	player.must(Request{Act: Take, Item: one(player.contents, "arrow").ID})
	if player.open != thing || player.at(36, 1651).ID == thing {
		t.Fatal("what is open has another number now")
	}
	player.must(Request{Act: Put, Item: one(player.carried, "apple").ID, Thing: thing})
	player.must(Request{Act: TakeAll, Thing: thing})
	game.Tick()
	player.hear()
	if player.open != 0 || player.at(36, 1651).ID != 0 {
		t.Fatal("nothing is there any more, but it is open")
	}
	player.expect(player.carried, "1 apple, 1 ring, 1 ring, 9 arrow")

	// Ten minutes later it is gone, unless something joined it.
	drop("arrow", 1)
	drop("apple", 1)
	game.tick += lieTicks / 2
	drop("arrow", 1)
	game.tick += lieTicks / 2
	game.Tick()
	player.hear()
	if left := player.at(36, 1651); left.Name != "arrow" || left.Count != 2 || left.Others != 0 || game.piles.dropped != 1 {
		t.Fatalf("%+v", left)
	}
	game.tick += lieTicks / 2
	game.Tick()
	player.hear()
	if player.at(36, 1651).ID != 0 || game.piles.dropped != 0 || len(game.piles.expiries) != 0 {
		t.Fatal("it still lies there")
	}
	// What was in the world comes back.
	player.must(Request{Act: Take, Thing: player.at(37, 1651).ID})
	game.tick += renewTicks
	game.Tick()
	player.hear()
	if apples := player.at(37, 1651); apples.Count != 3 {
		t.Fatalf("%+v", apples)
	}
}

func TestLimitsOfTheGround(t *testing.T) {
	t.Parallel()
	game := newItems(t)
	rings := make([]saved.Item, mostInHeap+1)
	for index := range rings {
		rings[index] = saved.Item{Definition: "secret_ring", Count: 1}
	}
	player := enterWith(t, game, 1, rings)
	for range mostInHeap {
		player.must(Request{Act: Drop, Item: one(player.carried, "ring").ID})
	}
	if refusal := player.ask(Request{Act: Drop, Item: one(player.carried, "ring").ID}); refusal != items.CannotDrop || len(player.carried) != 1 {
		t.Fatal(refusal)
	}
	player.must(Request{Act: Open, Thing: player.at(36, 1651).ID})
	if len(player.contents) != mostInHeap {
		t.Fatal(len(player.contents))
	}
	game.piles.mostDropped = 100
	player.put(36.5, 1649.5)
	player.must(Request{Act: Drop, Item: one(player.carried, "ring").ID})
	if game.piles.dropped != 100 || player.at(36, 1649).ID == 0 || player.at(36, 1651).Others != 98 {
		t.Fatal(game.piles.dropped, player.at(36, 1651))
	}
}

func TestSpeedOfTheOverloaded(t *testing.T) {
	t.Parallel()
	game := newItems(t)
	player := enterWith(t, game, 1, []saved.Item{{Definition: "stone_block", Count: 1}})
	thing := game.heapAt(player.me().position())
	game.lay(thing, game.options.World.Items().Item("stone_block", nil), 3)
	steps := uint32(0)
	walkOn := func(count int) float64 {
		before := player.me().at.X
		for range count {
			steps++
			player.visit.Steps(steps, []Direction{{127, 0}})
			game.Tick()
			player.hear()
		}
		return float64(player.me().at.X-before) / float64(count) / unit
	}
	if speed := walkOn(3); math.Abs(speed-StepTiles) > 0.01 {
		t.Fatal(speed)
	}
	// 40 kg of 20: half as fast, from a step on that is still ahead.
	player.must(Request{Act: Take, Thing: player.at(36, 1651).ID})
	var change *SpeedChange
	for _, update := range player.updates {
		if update.Sight != nil && update.Sight.Speed != nil {
			change = update.Sight.Speed
		}
	}
	if change == nil || change.From != steps+speedAhead || change.Speed != StepTiles/2 || player.load.Grams != 40_000 {
		t.Fatalf("%+v %+v", change, player.load)
	}
	if speed := walkOn(speedAhead - 1); math.Abs(speed-StepTiles) > 0.01 {
		t.Fatal("slower too early:", speed)
	}
	if speed := walkOn(5); math.Abs(speed-StepTiles/2) > 0.01 {
		t.Fatal(speed)
	}
	// Another plane, or a new connection, begins with the speed of now.
	blocks := one(player.carried, "block of stone").ID
	player.must(Request{Act: Drop, Item: blocks, Count: 1})
	player.me().view.arrives = true
	game.Tick()
	player.hear()
	if arrived := player.updates[0].Arrived; arrived == nil || arrived.Speed != game.speeds[5+1] || player.me().slower != nil {
		t.Fatalf("%+v", arrived)
	}
	player.expect(player.carried, "3 block of stone")
	if refusal := player.ask(Request{Act: Wear, Item: blocks}); refusal != items.CannotWear {
		t.Fatal("the numbers of items have ended with the plane:", refusal)
	}
}

func TestSecretsOfTheGround(t *testing.T) {
	t.Parallel()
	game := newItems(t)
	town := game.options.World
	player := enterWith(t, game, 1, []saved.Item{{Definition: "apple", Count: 1}})
	me := player.me()
	me.level = -1
	// Outside the hidden room, right beside its secret door.
	player.put(59.5, 1658.5)
	if player.at(60, 1658).ID != 0 || player.at(63, 1658).ID != 0 {
		t.Fatal("something in a secret place is in sight")
	}
	player.put(60.5, 1658.5) // In the passage.
	if len(player.things) != 0 {
		t.Fatal(player.things)
	}
	if refusal := player.ask(Request{Act: Drop, Item: one(player.carried, "apple").ID}); refusal != items.CannotDrop {
		t.Fatal("an apple gives the passage away:", refusal)
	}
	player.put(62.5, 1658.5)
	game.Tick() // The room is found in one tick, and seen in the next.
	player.hear()
	if len(me.found) != 1 || player.at(63, 1658).ID == 0 {
		t.Fatal("nothing in the room", len(town.Loose()))
	}
}

func TestUsingThings(t *testing.T) {
	t.Parallel()
	game := newItems(t)
	player := enterWith(t, game, 1, []saved.Item{{Definition: "letter", Count: 1}, {Definition: "lamp", Count: 2}, {Definition: "oil", Count: 1}, {Definition: "sack", Count: 1},
		{Definition: "sword", Count: 1, Fields: saved.Fields{"artifact": "secret_blade", "quality_percent": json.Number("55")}}})
	use := func(name string) items.Refusal {
		return player.ask(Request{Act: UseItem, Item: one(player.carried, name).ID})
	}
	if refusal := use("letter"); refusal != items.None || len(player.answer.Text) != 5200 || player.answer.Title != "letter" {
		t.Fatal(refusal, player.answer)
	}
	use("lamp")
	player.expect(player.carried, "1 lamp, 1 lamp worn, 1 letter, 1 oil, 1 sack, 1 sword")
	for range 5 * burnTicks {
		game.Tick()
	}
	player.hear()
	player.must(Request{Act: UseItem, Item: one(player.carried, "oil").ID, OnItem: one(player.carried, "lamp").ID})
	for range 11 * burnTicks {
		game.Tick()
	}
	player.hear()
	player.expect(player.carried, "1 burnt lamp, 1 lamp, 1 letter, 1 sack, 1 sword")
	sword := one(player.carried, "sword").ID
	player.must(Request{Act: Examine, Item: sword})
	if details := player.answer.Details; details.Copper != 100 || details.Description != "" || details.Facts != nil {
		t.Fatalf("%+v", details)
	}
	for _, one := range []struct {
		request Request
		want    items.Refusal
	}{
		{Request{Act: UseItem, Item: sword}, items.CannotUse}, {Request{Act: UseItem, Item: sword, OnThing: 9999}, items.Gone},
		{Request{Act: UseItem, Item: sword, OnThing: player.at(35, 1651).ID}, items.CannotUse}, {Request{Act: UseItem, Item: sword, OnTile: true, Arrival: 77}, items.Gone},
		{Request{Act: UseItem, Item: sword, OnTile: true, Arrival: 1}, items.CannotUse}, {Request{Act: UseBag, Item: sword, Group: items.Food}, items.NotForGroup},
		{Request{Act: UseBag, Item: one(player.carried, "sack").ID, Group: items.Weapons}, items.None},
	} {
		if refusal := player.ask(one.request); refusal != one.want {
			t.Error(one.request, refusal)
		}
	}
	game.Enter(Entry{ID: 2, Seat: 1, State: &saved.State{}})
	game.Tick()
	player.hear()
	if refusal := player.ask(Request{Act: UseItem, Item: sword, OnThing: player.me().view.others[0].newest.ID}); refusal != items.CannotUse {
		t.Fatal("on another player:", refusal)
	}
	// On the ground it says no more either.
	player.must(Request{Act: Drop, Item: sword})
	if thing := player.at(36, 1651); strings.Contains(fmt.Sprint(thing), "secret") || thing.Name != "sword" {
		t.Fatalf("%+v", thing)
	}
}

// Nothing in what a player is told of an item that is not identified may name
// what it is.
func TestNothingSaysASecret(t *testing.T) {
	t.Parallel()
	game := newItems(t)
	player := enterWith(t, game, 1, []saved.Item{{Definition: "secret_ring", Count: 1}, {Definition: "secret_blade", Count: 1}, {Definition: "gone_from_the_world", Count: 1}})
	check := func() {
		t.Helper()
		for _, update := range player.updates {
			text, err := json.Marshal(update)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(text), "secret") || strings.Contains(string(text), "gone_from") {
				t.Fatal(string(text))
			}
		}
	}
	check()
	for id := range player.carried {
		player.ask(Request{Act: Examine, Item: id})
		check()
	}
	player.must(Request{Act: Open, Thing: player.at(37, 1650).ID})
	check()
	for id := range player.contents {
		player.ask(Request{Act: Examine, Item: id})
		check()
	}
}

func TestPagesWithoutItems(t *testing.T) {
	t.Parallel()
	game := newItems(t)
	visit := game.Enter(Entry{ID: 1, Seat: 1, State: &saved.State{}, Strength: 4, StartingItems: "start"})
	for number := range uint32(10) {
		visit.Steps(number, []Direction{{127, 0}})
		game.Tick()
	}
	updates, err := visit.Take()
	if err != nil || len(updates) == 0 {
		t.Fatal(err)
	}
	for _, update := range updates {
		if update.Inventory != nil || update.Contents != nil || update.Sight != nil && (len(update.Sight.Things) > 0 || update.Sight.Speed != nil) {
			t.Fatalf("%+v", update)
		}
	}
	if len(game.find(1).carried.Stacks) != 3 {
		t.Fatal("the character has no starting items")
	}
}

// A mistake ends a visit, but what has changed hands stays so.
func TestAMistakeDoublesNothing(t *testing.T) {
	t.Parallel()
	game, kept := newItems(t), &kept{states: make(map[session.Character]saved.State)}
	game.options.Save = kept.take
	player := enterWith(t, game, 1, []saved.Item{{Definition: "apple", Count: 3}})
	player.must(Request{Act: Drop, Item: one(player.carried, "apple").ID, Count: 2})
	player.put(37.5, 1651.5)
	player.must(Request{Act: Take, Thing: player.at(38, 1652).ID, Count: 2})
	if list := kept.states[1].Items.List; len(list) != 1 || list[0].Count != 3 {
		t.Fatal("already saved", list)
	}
	player.me().look = math.MaxUint16
	player.me().holding.stacks = nil
	game.contain(player.me(), func(*character) { panic("a mistake") })
	game.Tick()
	if _, err := player.visit.Take(); err == nil || game.find(1) != nil {
		t.Fatal("goes on after a mistake")
	}
	if list := kept.states[1].Items.List; len(list) != 2 || list[0].Count != 1 || list[1].Definition != "secret_ring" {
		t.Fatalf("%+v", list)
	}
}

// Many players take, drop and put at random. Nothing is ever doubled or lost,
// neither in the world nor in what is saved, and every page knows exactly what
// is there.
func TestNothingIsDoubled(t *testing.T) {
	t.Parallel()
	for seed := range uint64(4) {
		game, random := newItems(t), rand.New(rand.NewPCG(seed, 7))
		states := make(map[session.Character]saved.State)
		game.options.Save = func(all []saving.Saved) {
			for _, one := range all {
				states[one.ID] = one.State
			}
		}
		want := map[string]int64{"money": 0}
		count := func(item *items.Item, count int64, into map[string]int64) {
			if name := item.Definition(); name != "" {
				into[name] += count
			} else {
				into["money"] += count
			}
		}
		ground := func(into map[string]int64) {
			for _, near := range game.piles.near {
				for _, pile := range near {
					for index := range pile.stacks {
						count(pile.stacks[index].Item, pile.stacks[index].Count, into)
					}
				}
			}
			for _, back := range game.piles.comebacks {
				loose := game.options.World.Loose()[back.loose-1]
				count(loose.Item, 0, into)
			}
		}
		var players []*carrier
		for id := range session.Character(8) {
			players = append(players, enterWith(t, game, id+1, []saved.Item{{Definition: "arrow", Count: 50}, {Definition: "secret_ring", Count: 1}, {Definition: "sword", Count: 1}, {Definition: "sack", Count: 1}}))
		}
		for _, chest := range game.options.World.Chests() {
			for _, near := range game.piles.near {
				for _, pile := range near {
					if pile.chest != nil && pile.chest.At == chest.At {
						game.fill(pile)
					}
				}
			}
		}
		all := func() map[string]int64 {
			have := map[string]int64{"money": 0}
			ground(have)
			for _, player := range players {
				for _, stack := range player.me().carried.Stacks {
					count(stack.Item, stack.Count, have)
				}
				have["money"] += player.me().carried.Money
			}
			return have
		}
		want = all()
		for round := range 1500 {
			for _, player := range players {
				player.hear()
				if player.request > 0 && player.answer == nil {
					continue
				}
				pick := func(all map[uint32]ItemState) uint32 {
					ids := make([]uint32, 0, len(all))
					for id := range all {
						ids = append(ids, id)
					}
					if len(ids) == 0 {
						return 1
					}
					slices.Sort(ids)
					return ids[random.IntN(len(ids))]
				}
				var thing uint32
				for id := range player.things {
					thing = max(thing, id)
				}
				if random.IntN(2) == 0 {
					thing = player.at(35+int32(random.IntN(3)), 1650+int32(random.IntN(3))).ID
				}
				request := Request{Act: Act(random.IntN(int(Close) + 1)), Thing: thing, Item: pick(player.carried), Count: random.Int64N(5), Group: items.Weapons}
				switch request.Act {
				case Take:
					if random.IntN(2) == 0 {
						request.Thing, request.Item = 0, pick(player.contents)
					}
				case TakeAll, Put:
					request.Thing = player.open
				case DropCash:
					request.Count = 1 + random.Int64N(20)
				case UseItem:
					request.OnTile, request.Arrival = true, 1
				}
				player.request++
				request.Number = player.request
				player.visit.Ask(request)
			}
			game.Tick()
			if have := all(); fmt.Sprint(have) != fmt.Sprint(want) {
				t.Fatalf("seed %d, round %d: %v, not %v", seed, round, have, want)
			}
			if round%100 != 0 {
				continue
			}
			for _, player := range players {
				player.hear()
				if got, want := len(player.carried), len(player.me().carried.Stacks); got != want {
					t.Fatal("the page knows of", got, "of", want)
				}
				for _, told := range player.me().holding.stacks {
					if player.carried[told.id].View != player.me().carried.Find(told.stack.Key).View() {
						t.Fatal("the page knows it wrong")
					}
				}
				seen := make(map[uint32]Thing)
				for index := range player.me().view.piles {
					one := &player.me().view.piles[index]
					seen[one.id] = one.thing()
				}
				if len(seen) != len(player.things) {
					t.Fatal("the page sees", player.things, "not", seen)
				}
				for id, thing := range seen {
					if player.things[id] != thing {
						t.Fatal("the page sees", player.things[id], "not", thing)
					}
				}
				if open := player.me().view.open; open != nil && len(open.stacks) != len(player.contents) {
					t.Fatal("the page knows of", len(player.contents), "in what is open, not", len(open.stacks))
				}
			}
		}
		// After a crash everybody is back at one moment: what is saved has never
		// more than there was.
		game.mustSave = true
		game.Tick()
		have := map[string]int64{"money": 0}
		ground(have)
		for _, state := range states {
			for _, item := range state.Items.List {
				have[item.Definition] += item.Count
			}
			have["money"] += state.Self.Money
		}
		if fmt.Sprint(have) != fmt.Sprint(want) {
			t.Fatalf("saved are %v, not %v", have, want)
		}
	}
}

// What piles up if somebody goes on for days must stay small.
func TestNothingPilesUp(t *testing.T) {
	t.Parallel()
	game := newItems(t)
	player := enterWith(t, game, 1, []saved.Item{{Definition: "stone_block", Count: 4}})
	for range 1500 {
		player.must(Request{Act: Drop, Item: one(player.carried, "block of stone").ID, Count: 2})
		player.must(Request{Act: Take, Thing: player.at(36, 1651).ID})
		if count := len(player.me().slower); count > 1 {
			t.Fatal("changes of speed ahead:", count)
		}
	}
	if count := len(game.piles.expiries); count > 1100 {
		t.Fatal(count, "ends of things that are gone")
	}
}

func TestLampsBurnInSilence(t *testing.T) {
	t.Parallel()
	game := newItems(t)
	player := enterWith(t, game, 1, []saved.Item{{Definition: "lamp", Count: 1}})
	player.must(Request{Act: UseItem, Item: one(player.carried, "lamp").ID})
	before := player.me().carried
	for range 3 * burnTicks {
		game.Tick()
	}
	player.hear()
	if player.me().carried == before {
		t.Fatal("it does not burn")
	}
	for _, update := range player.updates {
		if update.Inventory != nil {
			t.Fatalf("%+v", update.Inventory)
		}
	}
}

// Players and items that go in one tick are told in the order of their numbers,
// so that no position of somebody who is gone is left.
func TestGoneIsInOrder(t *testing.T) {
	t.Parallel()
	// The players go a moment later, so one time the item goes with them.
	for later := range 12 {
		game := newItems(t)
		player := enterWith(t, game, 1, []saved.Item{})
		for id := range session.Character(3) {
			game.Enter(Entry{ID: 10 + id, Seat: 1, State: &saved.State{}})
		}
		game.Tick()
		player.hear()
		for id := range session.Character(3) {
			game.Remove(10 + id)
		}
		for range later {
			game.Tick()
		}
		player.request++
		player.visit.Ask(Request{Number: player.request, Act: Take, Thing: player.at(37, 1651).ID})
		for range 12 {
			game.Tick()
		}
		player.hear()
		for _, update := range player.updates {
			if update.Sight != nil && !slices.IsSorted(update.Sight.Gone) {
				t.Fatal(update.Sight.Gone)
			}
		}
	}
}
