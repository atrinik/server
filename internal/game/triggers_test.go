package game

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

var loadTriggers = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/triggers.twpack")
})

func newYard(t *testing.T) *Game {
	t.Helper()
	places, err := loadTriggers()
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{World: places, Seed: [2]uint64{1, 2}})
}

// choring is somebody with these parts of the chores begun, and these items.
func choring(parts string, list ...saved.Item) *saved.State {
	for index := range list {
		list[index].Count = max(list[index].Count, 1)
	}
	state := &saved.State{Items: &saved.Items{List: list}}
	if parts != "" {
		quest := saved.Quest{Name: "chores", State: "begun"}
		for name := range strings.FieldsSeq(parts) {
			quest.Parts = append(quest.Parts, saved.QuestPart{Name: name, State: "begun"})
		}
		state.Quests = &saved.Quests{List: []saved.Quest{quest}}
	}
	return state
}

func (speaker *speaker) tells(want ...string) {
	speaker.Helper()
	var got []string
	for _, line := range speaker.lines {
		got = append(got, line.Text)
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		speaker.Fatalf("told %q, not %q", got, want)
	}
}

// go_ walks so many steps, and returns all lines that come of it.
func (speaker *speaker) go_(x, y int8, steps int) string {
	speaker.Helper()
	var all []string
	for range steps {
		speaker.visit.Steps(speaker.me().lastStep+1, []Direction{{x, y}})
		speaker.tick()
		for _, line := range speaker.lines {
			all = append(all, line.Text)
		}
	}
	return strings.Join(all, "|")
}

// takeAll opens the heap on a tile and takes all of it.
func (speaker *speaker) takeAll(x int32) {
	speaker.Helper()
	thing := speaker.at(x, 1653).ID
	speaker.must(Request{Act: Open, Thing: thing})
	speaker.must(Request{Act: TakeAll, Thing: thing})
}

func spot(x, y float64) place { return place{"overworld", 0, x, y} }

func TestReachingAPlace(t *testing.T) {
	t.Parallel()
	game := newYard(t)
	hero, other := talkWith(t, game, 1, spot(35.5, 1652.5), choring("secret_find")), talkWith(t, game, 2, spot(35.5, 1651.5), nil)
	if said := hero.go_(-127, 0, 30); said != "There is the well, Hero 1." {
		t.Error(said)
	}
	hero.reads("Chores completed: Find completed")
	if x := hero.me().at.Tile().X; x >= 33 {
		t.Error("only got to", x)
	}
	// It counts once, and others hear nothing.
	if said := hero.go_(127, 0, 15) + hero.go_(-127, 0, 15); said != "" {
		t.Error(said)
	}
	other.hear()
	if other.lines != nil || len(other.quests) != 0 {
		t.Error(other.lines, other.quests)
	}
}

// Nothing starts for whoever stands there already, turns, or logs in.
func TestStandingOnAPlace(t *testing.T) {
	t.Parallel()
	game := newYard(t)
	hero := talkWith(t, game, 1, spot(33.5, 1652.5), choring("secret_find"))
	hero.tells()
	if said := hero.go_(127, 0, 1) + hero.go_(-127, 0, 1) + hero.go_(0, 0, 3); said != "" {
		t.Error(said)
	}
	hero.reads("Chores begun: Find begun")
}

func TestTheDirectionOfAStep(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		from place
		x, y int8
		want string
	}{
		{spot(39.5, 1652.5), -127, 0, "You feel a draught."}, {spot(37.5, 1652.5), 127, 0, ""},
		{spot(38.5, 1653.5), 0, -127, "It is colder here."}, {spot(38.5, 1651.5), 0, 127, ""}, {spot(39.4, 1651.6), -90, 90, ""},
	} {
		if said := talkWith(t, newYard(t), 1, test.from, nil).go_(test.x, test.y, 9); said != test.want {
			t.Errorf("from %v: %q", test.from, said)
		}
	}
}

func TestAPlaceThatSendsAway(t *testing.T) {
	t.Parallel()
	game := newYard(t)
	hero := talkWith(t, game, 1, spot(39.5, 1652.5), choring("", saved.Item{Definition: "idol"}))
	other := talkWith(t, game, 2, spot(39.5, 1652.5), nil)
	if said := hero.go_(127, 0, 9); said != "You fall." {
		t.Error(said)
	}
	if me := hero.me(); me.plane != "hall" || me.state.Self.Safe == nil || me.state.Self.Safe.Plane != "hall" {
		t.Errorf("%+v", me.position())
	}
	if other.go_(127, 0, 9); other.me().plane != "overworld" {
		t.Error("fell too")
	}
}

func TestUsingAnItemOnSomething(t *testing.T) {
	t.Parallel()
	game := newYard(t)
	bucket := func(at place) *speaker {
		return talkWith(t, game, 1, at, choring("secret_fill", saved.Item{Definition: "bucket"}, saved.Item{Definition: "apple"}))
	}
	hero := bucket(spot(35.5, 1650.5))
	use := func(change func(*Request)) (string, items.Refusal) {
		t.Helper()
		request := Request{Act: UseItem, Item: carriedOne(hero.carried, "bucket").ID}
		change(&request)
		refusal := hero.ask(request)
		said := ""
		for _, line := range hero.lines {
			said += line.Text
		}
		return said, refusal
	}
	on := func(x, y int32) func(*Request) {
		return func(request *Request) {
			request.OnTile, request.Arrival, request.Tile = true, hero.me().view.arrival, Tile{X: x, Y: y}
		}
	}
	const dry = "There is no water here."
	for _, test := range []struct {
		what    string
		change  func(*Request)
		said    string
		refusal items.Refusal
	}{
		{"two tiles away", func(*Request) {}, dry, items.None},
		{"on a well too far away", on(33, 1650), "", items.OutOfReach},
		{"on the next tile", on(34, 1650), dry, items.None},
		{"on the own tile", on(35, 1650), dry, items.None},
		{"on the end of the world", on(-1<<31, 1<<31-1), "", items.OutOfReach},
		{"on another level", func(request *Request) { on(34, 1650)(request); request.Tile.Level = 1 << 30 }, "", items.OutOfReach},
		{"on a tile of another arrival", func(request *Request) { on(34, 1650)(request); request.Arrival++ }, "", items.Gone},
		{"on oneself", func(request *Request) { request.OnThing = hero.me_ }, dry, items.None},
		{"on nobody", func(request *Request) { request.OnThing = 1 << 31 }, "", items.Gone},
		{"on an apple", func(request *Request) { request.OnItem = carriedOne(hero.carried, "apple").ID }, dry, items.None},
		{"on an item that is not there", func(request *Request) { request.OnItem = 1 << 31 }, "", items.Gone},
		{"on a pile that is too far away", func(request *Request) { request.OnThing = hero.at(35, 1653).ID }, "", items.OutOfReach},
	} {
		if said, refusal := use(test.change); said != test.said || refusal != test.refusal {
			t.Errorf("%s: %q, refused with %d", test.what, said, refusal)
		}
		hero.expect(hero.carried, "1 apple, 1 bucket")
	}
	// Each of these is beside the well, also with a corner in between.
	for _, beside := range []struct {
		at     place
		change func(*Request)
	}{
		{spot(34.5, 1650.5), func(*Request) {}}, {spot(34.9, 1651.9), func(*Request) {}}, {spot(34.9, 1651.9), on(33, 1650)}, {spot(33.5, 1649.5), on(33, 1650)},
	} {
		game = newYard(t)
		hero = bucket(beside.at)
		if said, refusal := use(beside.change); said != "You fill the bucket." || refusal != items.None {
			t.Errorf("%v: %q, refused with %d", beside.at, said, refusal)
		}
		hero.reads("Chores begun: Fill begun 1/1 full bucket")
		hero.expect(hero.carried, "1 apple, 1 full bucket")
	}
}

// Without prevents, an item also does what it always does.
func TestUsingAnItemInItsUsualWay(t *testing.T) {
	t.Parallel()
	hero := talkWith(t, newYard(t), 1, spot(36.5, 1651.5), choring("", saved.Item{Definition: "herb", Count: 3}))
	hero.must(Request{Act: UseItem, Item: carriedOne(hero.carried, "herb").ID})
	hero.tells("It smells good.")
	hero.expect(hero.carried, "2 herb")
}

func TestPickingSomethingUp(t *testing.T) {
	t.Parallel()
	game := newYard(t)
	hero := talkWith(t, game, 1, spot(37.5, 1652.5), choring("", saved.Item{Definition: "apple"}))
	idol := hero.at(37, 1653).ID
	hero.must(Request{Act: Take, Thing: idol})
	hero.tells("Your hands are full.")
	hero.expect(hero.carried, "1 apple")
	hero.must(Request{Act: UseItem, Item: carriedOne(hero.carried, "apple").ID})
	hero.must(Request{Act: Take, Thing: idol})
	hero.tells("It is cold.")
	hero.expect(hero.carried, "1 cold idol")
	hero.reads("Chores begun: Find begun")
	if hero.at(37, 1653).ID != 0 {
		t.Error("still there")
	}
	// What is dropped has left its trigger behind.
	hero.must(Request{Act: Drop, Item: carriedOne(hero.carried, "cold idol").ID})
	other := talkWith(t, game, 2, spot(37.5, 1652.5), choring("", saved.Item{Definition: "apple"}))
	other.must(Request{Act: Take, Thing: other.at(37, 1652).ID})
	other.tells()
	other.expect(other.carried, "1 apple, 1 cold idol")
}

func TestWhatStaysForOthers(t *testing.T) {
	t.Parallel()
	game := newYard(t)
	both := []*speaker{talkWith(t, game, 1, spot(36.5, 1652.5), choring("secret_pick")), talkWith(t, game, 2, spot(36.5, 1652.5), choring("secret_pick"))}
	first, second := both[0], both[1]
	first.tick()
	second.hear()
	left := func(hero *speaker, x int32) uint32 { return hero.at(x, 1653).Count }
	if first.at(36, 1653).Others != 1 {
		t.Errorf("%+v", first.at(36, 1653))
	}
	take := func(hero *speaker, x int32, count int64) items.Refusal {
		t.Helper()
		refusal := hero.ask(Request{Act: Take, Thing: hero.at(x, 1653).ID, Count: count})
		for _, one := range both {
			one.hear()
		}
		return refusal
	}
	if refusal := take(first, 35, 2); refusal != items.None || left(first, 35) != 1 || left(second, 35) != 3 {
		t.Fatal(refusal, left(first, 35), left(second, 35))
	}
	first.reads("Chores begun: Pick begun 2/5 cress")
	pile := first.at(35, 1653).ID
	if refusal := take(first, 35, 1000); refusal != items.None || first.at(35, 1653).ID != 0 || left(second, 35) != 3 {
		t.Fatal(refusal, first.at(35, 1653), left(second, 35))
	}
	if refusal := first.ask(Request{Act: Take, Thing: pile}); refusal != items.Gone {
		t.Error(refusal)
	}
	first.expect(first.carried, "3 cress")
	// All of a heap is taken at once, and the other still sees it.
	first.takeAll(36)
	first.expect(first.carried, "1 apple, 6 cress")
	first.reads("Chores begun: Pick begun 5/5 cress")
	second.hear()
	if first.at(36, 1653).ID != 0 || left(second, 36) != 3 || second.at(36, 1653).Others != 0 {
		t.Errorf("%+v, %+v", first.at(36, 1653), second.at(36, 1653))
	}
	second.takeAll(36)
	second.expect(second.carried, "3 cress")
	// Quest items vanish when they are dropped. New ones are there for whoever
	// comes back, also by logging in, but not for whoever has enough.
	first.hear()
	first.must(Request{Act: Drop, Item: carriedOne(first.carried, "cress").ID, Count: 4})
	first.reads("Chores begun: Pick begun 2/5 cress")
	if first.at(35, 1653).ID != 0 || first.at(36, 1653).ID != 0 {
		t.Error("somebody can take more without leaving")
	}
	first.enter(first.saved(), Entry{})
	first.goTo(36.5, 1652.5) // The other one stands there too.
	if left(first, 35) != 3 {
		t.Error(left(first, 35))
	}
	first.must(Request{Act: Take, Thing: first.at(35, 1653).ID})
	first.must(Request{Act: Take, Thing: first.at(36, 1653).ID})
	first.tells("You do not need any cress.")
	first.expect(first.carried, "1 apple, 5 cress")
	if left(first, 36) != 3 {
		t.Error("something is gone")
	}
	// Going to another plane and back does it as well.
	second.hear()
	if left(second, 36) != 0 {
		t.Error(left(second, 36))
	}
	second.me().arrive()
	second.tick()
	if left(second, 36) != 3 {
		t.Error(left(second, 36))
	}
}

// Whoever drops the same kind of thing there does not get more of what stays.
func TestNothingJoinsWhatStays(t *testing.T) {
	t.Parallel()
	game := newYard(t)
	hero := talkWith(t, game, 1, spot(35.5, 1653.5), choring("secret_pick", saved.Item{Definition: "cress", Count: 2}))
	hero.must(Request{Act: Drop, Item: carriedOne(hero.carried, "cress").ID})
	if pile := hero.at(35, 1653); pile.Count != 2 || pile.Others != 1 {
		t.Errorf("%+v", pile)
	}
	other := talkWith(t, game, 2, spot(35.5, 1653.5), choring("secret_pick"))
	other.takeAll(35)
	hero.hear()
	if pile := hero.at(35, 1653); pile.Count != 3 || pile.Others != 0 {
		t.Errorf("%+v", pile)
	}
}

// Whoever looks into a pile sees what is left for them.
func TestLookingIntoWhatStays(t *testing.T) {
	t.Parallel()
	hero := talkWith(t, newYard(t), 1, spot(36.5, 1652.5), choring("secret_pick"))
	hero.must(Request{Act: Open, Thing: hero.at(36, 1653).ID})
	hero.expect(hero.contents, "1 apple, 3 cress")
	hero.must(Request{Act: Take, Item: carriedOne(hero.contents, "cress").ID, Count: 1})
	hero.expect(hero.contents, "1 apple, 2 cress")
	hero.must(Request{Act: Take, Item: carriedOne(hero.contents, "cress").ID})
	hero.expect(hero.contents, "1 apple")
}

// A pick-up that does not fit changes nothing, neither here nor there.
func TestPickingUpWithoutRoom(t *testing.T) {
	t.Parallel()
	hero := talkWith(t, newYard(t), 1, spot(37.5, 1652.5), choring("", saved.Item{Definition: "stone_block", Count: 5000}))
	before := hero.saved()
	if refusal := hero.ask(Request{Act: Take, Thing: hero.at(37, 1653).ID}); refusal != items.TooHeavy || hero.at(37, 1653).ID == 0 {
		t.Error(refusal, hero.at(37, 1653))
	}
	hero.tells()
	if after := hero.saved(); !reflect.DeepEqual(before.Items, after.Items) || after.Quests != before.Quests {
		t.Error("something has changed")
	}
}

// What a player is told never has the name of a trigger or a part, and no place.
func TestTriggersTellNoSecret(t *testing.T) {
	t.Parallel()
	hero := talkWith(t, newYard(t), 1, spot(35.5, 1652.5), choring("secret_find secret_pick", saved.Item{Definition: "bucket"}))
	for _, thing := range hero.things {
		if thing.Position.X>>10 == 33 {
			t.Errorf("%+v", thing)
		}
	}
	check := func() {
		t.Helper()
		for _, update := range hero.updates {
			if update.Journal != nil {
				for index := range update.Journal.Parts {
					update.Journal.Parts[index].ID = "" // It is not sent.
				}
			}
			if text := fmt.Sprintf("%+v", update); strings.Contains(text, "secret") {
				t.Error(text)
			}
		}
	}
	hero.must(Request{Act: UseItem, Item: carriedOne(hero.carried, "bucket").ID})
	check()
	hero.must(Request{Act: Take, Thing: hero.at(35, 1653).ID})
	check()
	for range 30 {
		hero.go_(-127, 0, 1)
		check()
	}
}

// Only somebody who never was anywhere begins at the beginning, and wakes up
// there until there is another safe place. All others keep the start.
func TestWhereNewCharactersBegin(t *testing.T) {
	t.Parallel()
	places, err := world.LoadFrom(t.Context(), "../world/testdata/triggers.twpack", &twpiece.Tile{Plane: "hall", X: 36, Y: 1636})
	if err != nil {
		t.Fatal(err)
	}
	game := New(Options{World: places, Seed: [2]uint64{1, 2}})
	hall, start := world.At("hall", 0, 36, 1636), places.Start()
	enter := func(id session.Character, state *saved.State) *character {
		game.Enter(Entry{ID: id, Seat: 1, State: state, Strength: 5})
		game.Tick()
		return game.find(id)
	}
	new := enter(1, &saved.State{})
	if safe := new.state.Self.Safe; new.position() != hall || safe == nil || world.Position(*safe) != hall {
		t.Errorf("%+v, safe at %+v", new.position(), safe)
	}
	if again := game.copyOf(new).State; again.Self == nil || world.Position(again.Self.At) != hall || *again.Self.Safe != saved.Place(hall) {
		t.Errorf("%+v", again.Self)
	}
	old := enter(2, &saved.State{Self: &saved.Self{At: saved.Place(world.At("overworld", 0, 40, 1650))}})
	if old.position() == hall || old.state.Self.Safe != nil {
		t.Errorf("%+v", old.position())
	}
	if lost := enter(3, &saved.State{Self: &saved.Self{At: saved.Place{Plane: "gone"}}}); lost.plane != start.Plane {
		t.Errorf("%+v", lost.position())
	}
}

// Somebody whom an exit takes to a place gets there on foot. Whoever is sent
// there does not.
func TestComingToAPlace(t *testing.T) {
	t.Parallel()
	hero := talkWith(t, newYard(t), 1, place{"hall", 0, 35.8, 1637.5}, nil)
	if said := hero.go_(127, 0, 8); !strings.HasPrefix(said, "It echoes.") || hero.me().plane != "overworld" {
		t.Error(said, hero.me().position())
	}
	hero = talkWith(t, newYard(t), 1, spot(39.5, 1652.5), choring("", saved.Item{Definition: "token"}))
	said := ""
	for range 9 {
		if said += hero.go_(127, 0, 1); hero.me().at.X > 45*unit {
			break
		}
	}
	if x, _ := hero.me().position().Tile(); said != "You slip." || x != 52 {
		t.Error(said, hero.me().position())
	}
}

// A well behind a corner is no well. Nothing says that it is there.
func TestThingsOutOfSight(t *testing.T) {
	t.Parallel()
	hero := talkWith(t, newYard(t), 1, spot(47.5, 1640.5), choring("", saved.Item{Definition: "bucket"}))
	bucket := carriedOne(hero.carried, "bucket").ID
	hero.must(Request{Act: UseItem, Item: bucket})
	hero.tells("There is no water here.")
	if refusal := hero.ask(Request{Act: UseItem, Item: bucket, OnTile: true, Arrival: hero.me().view.arrival, Tile: Tile{X: 48, Y: 1641}}); refusal != items.OutOfReach {
		t.Error(refusal)
	}
}

// One in a hidden room is one only for whoever has found the room, also if it is
// in sight from outside.
func TestThingsInHiddenRooms(t *testing.T) {
	t.Parallel()
	for hasFound, text := range map[bool]string{false: "It rings.", true: "It hums."} {
		game := newYard(t)
		hero := talkWith(t, game, 1, place{"overworld", -1, 61.8, 1660.6}, choring("", saved.Item{Definition: "bond"}))
		if room, isHidden := game.options.World.Room(saved.Tile{Plane: "overworld", Level: -1, X: 64, Y: 1657}); !isHidden || len(hero.me().found) > 0 {
			t.Fatal("the room of the test is not as it should be")
		} else if hasFound {
			hero.me().found = append(hero.me().found, room)
		}
		hero.must(Request{Act: UseItem, Item: carriedOne(hero.carried, "bond").ID})
		hero.tells(text)
	}
}

// If something has come of it, an item without a usual way is not refused.
func TestUsingAnItemWithoutAnotherUse(t *testing.T) {
	t.Parallel()
	hero := talkWith(t, newYard(t), 1, spot(39.5, 1651.5), choring("", saved.Item{Definition: "bond"}))
	hero.must(Request{Act: UseItem, Item: carriedOne(hero.carried, "bond").ID})
	hero.tells("It rings.")
	hero.must(Request{Act: UseItem, Item: carriedOne(hero.carried, "bond").ID, OnThing: hero.me_})
	hero.tells("It rings.")
}

// What the usual way refuses is still said, and whatever comes to nothing looks
// like an item that is of no use.
func TestUsingAnItemWithAnotherUse(t *testing.T) {
	t.Parallel()
	hero := talkWith(t, newYard(t), 1, spot(39.5, 1651.5), choring("", saved.Item{Definition: "oil", Count: 5}, saved.Item{Definition: "lamp"}, saved.Item{Definition: "stone_block"}))
	fill := func(on string) items.Refusal {
		refusal := hero.ask(Request{Act: UseItem, Item: carriedOne(hero.carried, "oil").ID, OnItem: carriedOne(hero.carried, on).ID})
		hero.tells("It drips.")
		return refusal
	}
	if first := fill("lamp"); first != items.None {
		t.Error(first)
	}
	for range 2 {
		fill("lamp")
	}
	if full, block := fill("lamp"), fill("block of stone"); full != items.CannotUse || block != items.CannotUse {
		t.Error(full, block)
	}
	for _, request := range []Request{{Act: UseItem}, {Act: UseItem, OnThing: hero.me_}} {
		request.Item = carriedOne(hero.carried, "block of stone").ID
		if refusal := hero.ask(request); refusal != items.CannotUse {
			t.Error(refusal)
		}
	}
}

func TestTakingAllWithTriggers(t *testing.T) {
	t.Parallel()
	// What prevented one thing does not hide why another one stays.
	hero := talkWith(t, newYard(t), 1, spot(36.5, 1652.5), choring("", saved.Item{Definition: "stone_block", Count: 5000}))
	heap := hero.at(36, 1653).ID
	hero.must(Request{Act: Open, Thing: heap})
	if refusal := hero.ask(Request{Act: TakeAll, Thing: heap}); refusal != items.TooHeavy {
		t.Error(refusal)
	}
	hero.tells("You do not need any cress.")
	// So it is if the other one has a trigger, too.
	game := newYard(t)
	for _, pile := range game.piles.heaps {
		for index := range pile.stacks {
			if stack := &pile.stacks[index]; pile.tile.X == 36 && stack.trigger == nil {
				stack.trigger = &story.Trigger{When: story.PickUp}
			}
		}
	}
	hero = talkWith(t, game, 1, spot(36.5, 1652.5), choring("", saved.Item{Definition: "stone_block", Count: 5000}))
	heap = hero.at(36, 1653).ID
	hero.must(Request{Act: Open, Thing: heap})
	if refusal := hero.ask(Request{Act: TakeAll, Thing: heap}); refusal != items.TooHeavy {
		t.Error("with another trigger:", refusal)
	}
	// Whoever is sent away takes nothing more from there.
	game = newYard(t)
	for _, pile := range game.piles.heaps {
		for index := range pile.stacks {
			if stack := &pile.stacks[index]; pile.tile.X == 36 && stack.trigger != nil {
				stack.trigger = &story.Trigger{When: story.PickUp, Cases: []story.Case{{Steps: []story.Step{{Do: "send_to", Plane: "overworld", X: 45, Y: 1651}}}}}
				pile.stays = false
			}
		}
	}
	hero = talkWith(t, game, 1, spot(36.5, 1652.5), nil)
	hero.takeAll(36)
	if x, _ := hero.me().position().Tile(); x != 45 {
		t.Error(hero.me().position())
	}
	hero.expect(hero.carried, "3 cress")
}
