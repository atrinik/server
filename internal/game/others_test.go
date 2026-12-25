package game

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/atrinik/server/internal/session"
	"github.com/seraphinastudios/tilewright-world/go/sight"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

// place is where a test puts somebody.
type place struct {
	plane string
	level int32
	x, y  float64
}

func (one *character) putAt(place place) {
	one.plane, one.level = place.plane, place.level
	one.at = walk.Position{X: int64(place.x * unit), Y: int64(place.y * unit)}
}

// watched is what a browser knows after some updates.
type watched struct {
	testing.TB
	own    uint32
	sights uint32
	known  map[uint32]Other
	looks  map[uint32]uint16
	names  map[uint32]string
	last   uint32
}

func (watched *watched) hear(updates []Update) {
	watched.Helper()
	for _, update := range updates {
		if update.Arrived != nil {
			watched.own, watched.last = update.Arrived.Own, update.Arrived.Own
			watched.known, watched.sights = make(map[uint32]Other), 0
			watched.looks, watched.names = make(map[uint32]uint16), make(map[uint32]string)
		}
		if sight := update.Sight; sight != nil {
			watched.sights++
			for _, one := range sight.Others {
				if _, isKnown := watched.known[one.ID]; !isKnown {
					if watched.last++; one.ID != watched.last {
						watched.Fatalf("number %d follows %d", one.ID, watched.last-1)
					}
				}
				watched.known[one.ID], watched.looks[one.ID], watched.names[one.ID] = one.Other, one.Look, one.Name
			}
			for _, one := range sight.Moved {
				if _, ok := watched.known[one.ID]; !ok {
					watched.Fatal("moved, but unknown:", one)
				}
				watched.known[one.ID] = one
			}
			for _, id := range sight.Gone {
				if _, ok := watched.known[id]; !ok {
					watched.Fatal("gone, but unknown:", id)
				}
				delete(watched.known, id)
			}
		}
		if update.hasPositions() && update.Sights != watched.sights {
			watched.Fatal("positions after", update.Sights, "sights, not", watched.sights)
		}
		for _, one := range update.Moved {
			if _, ok := watched.known[one.ID]; !ok {
				watched.Fatal("has moved, but unknown:", one)
			}
			watched.known[one.ID] = one
		}
	}
}

func TestComeWalkAndGo(t *testing.T) {
	t.Parallel()
	player := enter(t)
	watched := &watched{TB: t}
	watched.hear(player.seen)
	player.game.enter(2, 2)
	next := func() []Update {
		player.tick()
		watched.hear(player.seen)
		return player.seen
	}
	next()
	other := player.game.find(2)
	want := func(id uint32) {
		t.Helper()
		if one := watched.known[id]; len(watched.known) != 1 || one.Position != other.as(0).Position || one.Facing != other.facing {
			t.Fatalf("knows %+v, not %+v", watched.known, other.position())
		}
	}
	want(2)
	number := uint32(0)
	goes := func(x, y int8) {
		number++
		other.visit.Steps(number, []Direction{{x, y}})
		next()
	}
	for range 20 {
		goes(127, 20)
		want(2)
	}
	// A stop is told in order.
	goes(0, 0)
	if sight := player.seen[0].Sight; sight == nil || len(sight.Moved) != 1 {
		t.Fatalf("%+v", player.seen)
	}
	want(2)
	for range 20 {
		if len(next()) != 0 {
			t.Fatalf("%+v", player.seen)
		}
	}
	// Out of sight, they stay for a quarter of a second, and where is not said.
	other.putAt(place{"overworld", 0, 60.5, 1651.5})
	for range lingerTicks {
		if len(next()) != 0 {
			t.Fatalf("%+v", player.seen)
		}
	}
	if next(); len(watched.known) != 0 || len(player.seen) != 1 {
		t.Fatalf("%+v", player.seen)
	}
	other.putAt(place{"overworld", 0, 40.5, 1651.5})
	next()
	want(3) // A new number.

	// A cut line changes nothing for others, and neither does coming back.
	player.game.Leave(other.visit)
	for range 20 {
		if len(next()) != 0 {
			t.Fatalf("%+v", player.seen)
		}
	}
	player.game.enter(2, 3)
	for range 20 {
		if len(next()) != 0 {
			t.Fatalf("%+v", player.seen)
		}
	}
	// Leaving the world looks like going out of sight.
	player.game.Remove(2)
	for range lingerTicks {
		if len(next()) != 0 {
			t.Fatalf("%+v", player.seen)
		}
	}
	if next(); len(watched.known) != 0 {
		t.Fatal("still there")
	}
	// Whoever arrives on another plane is told of everybody there anew.
	player.game.enter(3, 4)
	next()
	player.game.find(3).putAt(place{"hall", 0, 34.5, 1635.5})
	player.me().putAt(place{"hall", 0, 36.5, 1635.5})
	player.me().view.arrives = true
	if next(); watched.own != 5 || len(watched.known) != 1 {
		t.Fatalf("%+v", watched)
	}
}

func TestExitsInSight(t *testing.T) {
	t.Parallel()
	player := enter(t)
	player.game.enter(2, 2)
	player.put("overworld", 0, 50.5, 1649.5)
	other := player.game.find(2)
	walkOnto := func(from place) []Update {
		other.putAt(from)
		player.tick()
		var told []Update
		for number := range uint32(20) {
			other.visit.Steps(number+1+other.lastStep, []Direction{{127, 0}})
			player.tick()
			told = append(told, player.seen...)
		}
		return told
	}
	told := walkOnto(place{"overworld", 0, 51.5, 1651.5}) // onto the hidden pad, two tiles further
	if other.level != -1 {
		t.Fatal("not taken along")
	}
	gone := 0
	for _, update := range told {
		for _, moved := range update.Moved {
			if moved.Position.Level != 0 {
				t.Fatal("told where the exit leads")
			}
		}
		if update.Sight != nil {
			gone += len(update.Sight.Gone)
			if len(update.Sight.Moved)+len(update.Sight.Others) != 0 {
				t.Fatalf("%+v", update.Sight)
			}
		}
	}
	if gone != 1 {
		t.Fatal(gone, "are gone")
	}
}

// Everything somebody is told is the same with and without a person whom they
// must not know of: no message, no number, no moment differs.
func TestNothingShowsWhoIsOutOfSight(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ viewer, hidden place }{
		"far away":          {place{"overworld", 0, 36.5, 1651.5}, place{"overworld", 0, 60.5, 1651.5}},
		"in the hut":        {place{"overworld", 0, 39.5, 1636.5}, place{"overworld", 0, 44.5, 1636.5}},
		"below":             {place{"overworld", 0, 56.5, 1658.5}, place{"overworld", -1, 56.5, 1658.5}},
		"above":             {place{"overworld", -1, 56.5, 1658.5}, place{"overworld", 0, 56.5, 1658.5}},
		"on another plane":  {place{"overworld", 0, 36.5, 1637.5}, place{"hall", 0, 34.5, 1637.5}},
		"in a hidden room":  {place{"overworld", -1, 58.5, 1658.5}, place{"overworld", -1, 63.5, 1658.5}},
		"in a passage":      {place{"overworld", -1, 58.5, 1658.5}, place{"overworld", -1, 60.5, 1658.5}},
		"behind the corner": {place{"overworld", 0, 41.4, 1633.5}, place{"overworld", 0, 47.8, 1637.5}},
	} {
		tell := func(isThere bool) []Update {
			game := newGame(t)
			visit := game.enter(1, 1)
			if isThere {
				game.enter(2, 2)
			}
			game.enter(3, 3) // Somebody else, who comes into sight later.
			game.later(func() {
				game.find(1).putAt(test.viewer)
				game.find(3).putAt(place{"hall", 0, 39.5, 1634.5})
				if isThere {
					game.find(2).putAt(test.hidden)
				}
			})
			game.Tick()
			hidden, later := game.find(2), game.find(3)
			var told []Update
			for tick := range uint32(80) {
				if isThere && tick < 60 {
					// To and fro, so that they stay out of sight.
					hidden.visit.Steps(tick+1, []Direction{{int8(60 - tick/2%2*120), 0}})
				}
				if tick == 40 {
					later.plane, later.level, later.at = game.find(1).plane, game.find(1).level, game.find(1).at
				}
				if tick >= 40 {
					continueStanding(game, visit, &told, t)
					continue
				}
				visit.Steps(tick+1, []Direction{{int8(60 - tick/2%2*120), 0}})
				game.Tick()
				updates, err := visit.Take()
				if err != nil {
					t.Fatal(name, err)
				}
				told = append(told, updates...)
			}
			return told
		}
		with, without := tell(true), tell(false)
		for index := range max(len(with), len(without)) {
			if index >= len(with) || index >= len(without) || !reflect.DeepEqual(with[index], without[index]) {
				t.Errorf("%s: update %d differs: %s, not %s", name, index, show(with, index), show(without, index))
				break
			}
		}
	}
}

// of returns what a player was told of somebody, or nil.
func (view *view) of(one *character) *other {
	for index := range view.others {
		if view.others[index].character == one {
			return &view.others[index]
		}
	}
	return nil
}

// maySee is written anew, so that it can check the game.
func maySee(game *Game, viewer, other *character) bool {
	x, y := viewer.at.X-other.at.X, viewer.at.Y-other.at.Y
	if viewer.plane != other.plane || math.Hypot(float64(x), float64(y)) > sightTiles*unit {
		return false
	}
	grid := game.gridOf(viewer.plane)
	from, to := viewer.at.Tile(), other.at.Tile()
	places := game.options.World
	if places.Level(viewer.plane, viewer.level).Cell(from.X, from.Y).Opaque || places.Level(other.plane, other.level).Cell(to.X, to.Y).Opaque {
		return false
	}
	return places.IsKnown(other.plane, other.level, to.X, to.Y, viewer.found) &&
		sight.Clear(grid, sight.Point{Layer: viewer.level, X: viewer.at.X, Y: viewer.at.Y}, sight.Point{Layer: other.level, X: other.at.X, Y: other.at.Y})
}

// Somebody who has left the world does not stand in for whoever is in their
// place in the list now.
func TestLeavingMixesUpNobody(t *testing.T) {
	t.Parallel()
	for leaves := range 4 {
		player := enter(t)
		visit := player.game.enter(9, 9) // sees all of them, and is last
		for id := range session.Character(4) {
			player.game.enter(id+2, uint64(id+2))
		}
		player.tick()
		_, _ = visit.Take()
		view := &player.game.find(9).view
		before := slices.Clone(view.others)
		gone := before[leaves].character
		player.game.Remove(gone.id)
		for range lingerTicks {
			player.tick()
			updates, _ := visit.Take()
			for _, update := range updates {
				if update.Sight != nil && len(update.Sight.Others)+len(update.Sight.Gone) > 0 {
					t.Fatalf("%+v", update.Sight)
				}
			}
		}
		player.tick()
		updates, _ := visit.Take()
		if len(updates) != 1 || updates[0].Sight == nil || !slices.Equal(updates[0].Sight.Gone, []uint32{before[leaves].newest.ID}) {
			t.Fatalf("%+v", updates)
		}
		for index, known := range slices.Delete(before, leaves, leaves+1) {
			if now := view.others[index]; now.character != known.character || now.newest.ID != known.newest.ID {
				t.Fatalf("%+v, not %+v", now, known)
			}
		}
	}
}

// The short cut for an empty place does not change who sees whom.
func TestFreeSight(t *testing.T) {
	t.Parallel()
	game := newGame(t)
	random := rand.New(rand.NewPCG(5, 6))
	anywhere := func() *character {
		return &character{plane: "overworld", level: int32(random.IntN(3) - 1), at: walk.Position{
			X: 30*unit + int64(random.IntN(40*unit)), Y: 1630*unit + int64(random.IntN(35*unit))}}
	}
	grid, free := game.gridOf("overworld"), 0
	for range 50_000 {
		one, two := anywhere(), anywhere()
		if random.IntN(4) == 0 {
			one.at.X, one.at.Y = one.at.X&^(unit-1), two.at.Y&^(unit-1) // along the edges of tiles
		}
		want := sight.Clear(game.gridOf("overworld"), sight.Point{Layer: one.level, X: one.at.X, Y: one.at.Y}, sight.Point{Layer: two.level, X: two.at.X, Y: two.at.Y})
		if grid.isFree(one.level, one.at, two.level, two.at) != want {
			t.Fatal(one.position(), two.position(), !want)
		}
		if want {
			free++
		}
	}
	if free < 1000 || free > 49_000 {
		t.Fatal(free)
	}
}

// Many people walk everywhere, connections come and go, and some browsers are
// slow. Everybody knows exactly those whom they see.
func TestEverybodyKnowsWhomTheySee(t *testing.T) {
	t.Parallel()
	const people = 40
	random := rand.New(rand.NewPCG(7, 7))
	game := newGame(t)
	starts := []place{{"overworld", 0, 36.5, 1651.5}, {"overworld", 0, 43.5, 1636.5}, {"overworld", -1, 57.5, 1658.5}, {"overworld", -1, 63.5, 1658.5},
		{"overworld", 0, 50.5, 1651.5}, {"hall", 0, 34.5, 1635.5}, {"overworld", 0, 36.5, 1656.5}}
	visits, all := make([]*Visit, people), make([]*watched, people)
	numbers, ways := make([]uint32, people), make([]Direction, people)
	seat := uint64(0)
	join := func(index int) {
		seat++
		visits[index], numbers[index], all[index] = game.enter(session.Character(index+1), seat), 0, &watched{TB: t}
	}
	for index := range visits {
		join(index)
	}
	game.Tick()
	for index := range visits {
		game.find(session.Character(index + 1)).putAt(starts[index%len(starts)])
		game.find(session.Character(index + 1)).view.arrives = true
	}
	saw := 0
	for range 3000 {
		for index := range visits {
			switch random.IntN(400) {
			case 0:
				game.Leave(visits[index])
				join(index)
			case 1, 2, 3, 4, 5, 6, 7, 8:
				ways[index] = Direction{} // Stand still for a while.
			case 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20:
				ways[index] = Direction{int8(random.IntN(255) - 127), int8(random.IntN(255) - 127)}
			}
			if ways[index] != (Direction{}) {
				numbers[index]++
				visits[index].Steps(numbers[index], []Direction{ways[index]})
			}
		}
		rooms := make([]int, people)
		for index := range visits {
			if me := game.find(session.Character(index + 1)); me != nil {
				rooms[index] = len(me.found)
			}
		}
		game.Tick()
		for index := range visits {
			me := game.find(session.Character(index + 1))
			if index%4 == 0 && random.IntN(30) != 0 {
				continue // A slow browser.
			}
			updates, err := visits[index].Take()
			if err != nil {
				t.Fatal(err)
			}
			all[index].hear(updates)
			for _, known := range me.view.others {
				one, isKnown := all[index].known[known.newest.ID]
				isSeen := known.seen == game.tick
				if !isKnown || isSeen && (one.Position != known.character.as(0).Position || one.Facing != known.character.facing) {
					t.Fatalf("%d thinks %+v of %+v", index, one, known.character.position())
				}
			}
			if len(all[index].known) != len(me.view.others) {
				t.Fatal("knows somebody who is gone")
			}
			for _, other := range game.characters {
				if other == me {
					continue
				}
				known := me.view.of(other)
				// A room counts from the tick after it was found.
				if sees := maySee(game, me, other); !sees && known != nil && known.seen == game.tick || sees && known == nil && rooms[index] == len(me.found) {
					t.Fatalf("%v sees %v: %v", me.position(), other.position(), sees)
				} else if sees {
					saw++
				}
			}
		}
	}
	if saw < 10_000 {
		t.Fatal("only", saw, "meetings")
	}
}

func TestNobodyFlickersAtTheBorder(t *testing.T) {
	t.Parallel()
	player := enter(t)
	player.put("overworld", 0, 33.5, 1649.5)
	player.game.enter(2, 2)
	player.tick()
	other := player.game.find(2)
	other.putAt(place{"overworld", 0, 51.4, 1649.5})
	for range lingerTicks + 2 {
		player.tick()
	}
	for range 10 {
		for _, x := range []float64{51.6, 51.4} {
			other.putAt(place{"overworld", 0, x, 1649.5})
			for range lingerTicks {
				player.tick()
				for _, update := range player.seen {
					if sight := update.Sight; sight != nil && len(sight.Others)+len(sight.Gone) > 0 {
						t.Fatalf("%+v", sight)
					}
					for _, moved := range append(update.Moved, sightMoved(update)...) {
						if moved.Position.X > int32(51.5*unit) {
							t.Fatal("told where somebody out of sight is")
						}
					}
				}
			}
		}
	}
}

func sightMoved(update Update) []Other {
	if update.Sight == nil {
		return nil
	}
	return update.Sight.Moved
}

func (one *character) awayFrom(two *character) float64 {
	return math.Hypot(float64(one.at.X-two.at.X), float64(one.at.Y-two.at.Y)) / unit
}

func TestStandingApart(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		place  place
		people int
	}{
		"two":                {place{"overworld", 0, 36.5, 1649.5}, 2},
		"two almost at once": {place{"overworld", 0, 36.5, 1649.5}, 2},
		"many":               {place{"overworld", 0, 40.5, 1648.5}, 60},
		"in the hut":         {place{"overworld", 0, 43.5, 1636.5}, 6},
		"at a passage":       {place{"overworld", -1, 59.6, 1658.5}, 4},
		"beside a pad":       {place{"overworld", 0, 47.6, 1651.5}, 4},
		"on a ledge":         {place{"overworld", 0, 52.4, 1643.5}, 4},
	} {
		game := newGame(t)
		for index := range test.people {
			game.enter(session.Character(index+1), uint64(index+1))
		}
		game.Tick()
		for index, one := range game.characters {
			one.putAt(test.place)
			if name == "two almost at once" {
				one.at.X += int64(index)
			}
		}
		height := game.options.World.Level(test.place.plane, test.place.level).Cell(int64(test.place.x), int64(test.place.y)).Height
		still := 0
		for range apartTicks + 2*stoppedTicks + 50 {
			before := make([]walk.Position, len(game.characters))
			for index, one := range game.characters {
				before[index] = one.at
			}
			game.Tick()
			still++
			for index, one := range game.characters {
				if x, y := one.at.X-before[index].X, one.at.Y-before[index].Y; x != 0 || y != 0 {
					still = 0
					if math.Hypot(float64(x), float64(y)) > apartStep*unit+2 {
						t.Fatal(name, "went too fast")
					}
				}
			}
		}
		if still < 40 {
			t.Error(name, "never stand still")
		}
		for index, one := range game.characters {
			at := one.at.Tile()
			level := game.options.World.Level(one.plane, one.level)
			cell := level.Cell(at.X, at.Y)
			if one.plane != test.place.plane || one.level != test.place.level || len(one.found) != 0 || !cell.Ground || cell.Solid || cell.Opaque || abs(cell.Height-height) > MaximumStep {
				t.Errorf("%s: moved to %+v", name, one.position())
			}
			for _, two := range game.characters[index+1:] {
				if away := one.awayFrom(two); away < apart-4*apartStep && (name == "two" || name == "two almost at once" || name == "many") {
					t.Errorf("%s: only %.2f apart", name, away)
				}
			}
		}
	}

	// Whoever walks is not moved, and passes through.
	player := enter(t)
	player.game.enter(2, 2)
	player.put("overworld", 0, 34.5, 1649.5)
	other := player.game.find(2)
	other.putAt(place{"overworld", 0, 36.5, 1649.5})
	for range 12 {
		player.walk(1, 127, 0)
	}
	if at := player.me().at; other.at.X != int64(36.5*unit) || at.Y != int64(1649.5*unit) || at.X < 38*unit {
		t.Fatal(at, other.at)
	}
}

// Somebody just inside a secret passage does not push whoever stands before it.
func TestNobodyUnseenPushes(t *testing.T) {
	t.Parallel()
	for viewer := range 2 {
		game := newGame(t)
		game.enter(1, 1)
		game.enter(2, 2)
		game.Tick()
		game.characters[viewer].putAt(place{"overworld", -1, 59.75, 1658.5})
		game.characters[1-viewer].putAt(place{"overworld", -1, 60.125, 1658.5})
		before := game.characters[viewer].at
		for range apartTicks {
			game.Tick()
		}
		if at := game.characters[viewer].at; at.X != before.X || at.Y != before.Y {
			t.Error(at, before)
		}
	}
}

// Many who arrive at once do not make anybody disappear who was there before.
func TestArrivalsHideNobody(t *testing.T) {
	t.Parallel()
	game := newGame(t)
	game.mostOthers = 1
	for index := range 10 {
		game.enter(session.Character(index+2), uint64(index+2))
	}
	visit := game.enter(1, 1)
	game.enter(50, 50) // The last in every list.
	game.Tick()
	for _, one := range game.characters {
		if one.id != 1 && one.id != 50 {
			one.putAt(place{"overworld", 0, 60.5, 1651.5})
		}
	}
	for range 30 {
		game.Tick()
	}
	number := game.find(1).view.of(game.find(50)).newest.ID
	_, _ = visit.Take()
	for _, one := range game.characters {
		if one.id != 1 && one.id != 50 {
			one.putAt(place{"overworld", 0, 36.5, 1649.5})
		}
	}
	for range 15 {
		game.Tick()
		updates, _ := visit.Take()
		for _, update := range updates {
			if update.Sight != nil && slices.Contains(update.Sight.Gone, number) {
				t.Fatal("gone, though in sight all the time")
			}
		}
	}
	if len(game.find(1).view.others) != 11 {
		t.Fatal(len(game.find(1).view.others))
	}
}

func TestManyComeInSeveralTicks(t *testing.T) {
	t.Parallel()
	game := newGame(t)
	game.mostOthers = 3
	visit := game.enter(1, 1)
	var others []*Visit
	for index := range 10 {
		others = append(others, game.enter(session.Character(index+2), uint64(index+2)))
	}
	watched := &watched{TB: t}
	hear := func(ticks int) {
		for range ticks {
			game.Tick()
			updates, err := visit.Take()
			if err != nil {
				t.Fatal(err)
			}
			for _, update := range updates {
				if sight := update.Sight; sight != nil && max(len(sight.Others), len(sight.Moved), len(sight.Gone)) > 3 {
					t.Fatal("too many at once")
				}
			}
			watched.hear(updates)
		}
	}
	if hear(4); len(watched.known) != 10 {
		t.Fatal(len(watched.known))
	}
	// All of them walk a little, and stop at once. Pushing them apart then is
	// told as walking is.
	for index, visit := range others {
		visit.Steps(2, []Direction{{int8(20 * (index - 5)), 100}, {}})
	}
	hear(apartTicks + 30)
	for _, known := range game.find(1).view.others {
		if watched.known[known.newest.ID].Position != known.character.as(0).Position || known.isLoose {
			t.Fatalf("%+v", known)
		}
	}
	for index := range 10 {
		game.Remove(session.Character(index + 2))
	}
	if hear(lingerTicks + 5); len(watched.known) != 0 {
		t.Fatal(len(watched.known), "stay")
	}
}

// What a slow browser gets later is what it would know by now.
func TestKeepingPositions(t *testing.T) {
	t.Parallel()
	at := func(id uint32, x int32) Other { return Other{ID: id, Position: Point{X: x}} }
	visit := newVisit()
	visit.give(Update{Tick: 1, Self: &Self{LastStep: 1}, Moved: []Other{at(2, 1), at(3, 1), at(4, 1), at(5, 1)}})
	visit.give(Update{Tick: 2, Sight: &Sight{Moved: []Other{at(3, 2)}, Gone: []uint32{4}}, Moved: []Other{at(1, 2), at(5, 2), at(7, 2)}})
	visit.give(Update{Tick: 3, Sights: 1, Moved: []Other{at(2, 3)}})
	updates, _ := visit.Take()
	if len(updates) != 2 || updates[0].hasPositions() || updates[1].Self.LastStep != 1 ||
		!slices.Equal(updates[1].Moved, []Other{at(1, 2), at(2, 3), at(5, 2), at(7, 2)}) {
		t.Fatalf("%+v", updates)
	}
	// Of 9 positions, 5 have arrived.
	if dropped := visit.TakeDropped(); dropped != 4 {
		t.Error(dropped, "dropped")
	}
	visit.give(Update{Tick: 4, Self: &Self{}, Moved: []Other{at(2, 1)}})
	visit.give(Update{Tick: 5, Arrived: &Arrived{}})
	if dropped := visit.TakeDropped(); dropped != 2 || visit.TakeDropped() != 0 {
		t.Error(dropped, "dropped")
	}
	if updates, _ := visit.Take(); len(updates) != 1 || updates[0].hasPositions() {
		t.Fatalf("%+v", updates)
	}
	// Somebody whose look or danger is told anew has a place there too, and those
	// are in no order.
	visit.give(Update{Tick: 6, Moved: []Other{at(3, 1), at(4, 1), at(8, 1)}})
	visit.give(Update{Tick: 7, Sight: &Sight{Others: []Newcomer{{Other: at(8, 2)}, {Other: at(3, 2)}}}})
	if updates, _ := visit.Take(); len(updates) != 1 || !slices.Equal(updates[0].Moved, []Other{at(4, 1)}) {
		t.Fatalf("%+v", updates)
	}
}

// continueStanding makes a tick in which the viewer does nothing, so that those
// who stand together are moved apart.
func continueStanding(game *Game, visit *Visit, told *[]Update, t *testing.T) {
	game.Tick()
	updates, err := visit.Take()
	if err != nil {
		t.Fatal(err)
	}
	*told = append(*told, updates...)
}

func show(updates []Update, index int) string {
	if index >= len(updates) {
		return "nothing"
	}
	update := updates[index]
	return fmt.Sprintf("tick %d, self %+v, sight %+v, moved %+v, %d chunks", update.Tick, update.Self, update.Sight, update.Moved, len(update.Chunks))
}

// Those who are pushed towards a secret passage stop where the wall beside it
// stops them, and nobody falls down a ledge or is taken along by an exit.
func TestPushingShowsNoSecret(t *testing.T) {
	t.Parallel()
	crowd := func(place place) *Game {
		game := newGame(t)
		for index := range 8 {
			game.enter(session.Character(index+1), uint64(index+1))
		}
		game.Tick()
		for _, one := range game.characters {
			one.putAt(place)
		}
		for range apartTicks {
			game.Tick()
		}
		return game
	}
	furthest := func(game *Game) (most int64) {
		for _, one := range game.characters {
			most = max(most, one.at.X)
		}
		return most
	}
	passage, wall := furthest(crowd(place{"overworld", -1, 59.5, 1658.5})), furthest(crowd(place{"overworld", -1, 59.5, 1657.5}))
	if limit := int64(59.75 * unit); passage > limit || wall > limit || wall < 59*unit+unit/2 {
		t.Error("at the passage", passage, "at the wall", wall)
	}
	town := crowd(place{"overworld", 0, 52.125, 1643.5})
	for _, one := range town.characters {
		at, level := one.at.Tile(), town.options.World.Level("overworld", 0)
		if abs(level.Cell(at.X, at.Y).Height-level.Cell(52, 1643).Height) > MaximumStep {
			t.Error("fell to", at)
		}
	}
	// The hidden room is behind a tree, whose corner is free.
	for _, one := range crowd(place{"overworld", -1, 61.9375, 1660.9375}).characters {
		if len(one.found) != 0 {
			t.Error("found a room at", one.position())
		}
	}
	isOnPad := false
	for _, one := range crowd(place{"overworld", 0, 53.875, 1651.5}).characters {
		isOnPad = isOnPad || one.at.Tile() == walk.TileXY{X: 54, Y: 1651}
		if one.level != 0 {
			t.Error("taken along")
		}
	}
	if !isOnPad {
		t.Error("the hidden pad stops people")
	}
}

// Even with nothing in between, nobody is told of, or pushed by, somebody in a
// room that they have not found.
func TestUnfoundRoomHidesPeople(t *testing.T) {
	t.Parallel()
	for viewer := range 2 {
		game := newGame(t)
		game.enter(1, 1)
		game.enter(2, 2)
		game.Tick()
		one, two := game.characters[viewer], game.characters[1-viewer]
		one.putAt(place{"overworld", -1, 63.5, 1658.5})
		two.putAt(place{"overworld", -1, 63.625, 1658.5})
		two.found = game.options.World.RoomsAt(two.position())
		if len(two.found) == 0 {
			t.Fatal("no room")
		}
		game.gather()
		game.look()
		if len(one.inSight) != 0 || len(two.inSight) != 1 {
			t.Error("sees", len(one.inSight), len(two.inSight))
		}
		one.idle, two.idle = apartTicks, apartTicks
		game.push(game.characters[0])
		if one.pushX != 0 || two.pushX != 0 {
			t.Error("pushed")
		}
	}
}

// It makes no difference how many goroutines look around.
func TestLookersAgree(t *testing.T) {
	t.Parallel()
	play := func(lookers int) string {
		game := newWild(t, spawnAt(place{"overworld", 0, 40.5, 1652.5}, rat()), spawnAt(place{"overworld", -1, 57.5, 1657.5}, rat()))
		game.lookers = lookers
		random := rand.New(rand.NewPCG(4, 4))
		visits := make([]*Visit, 80)
		for index := range visits {
			visits[index] = game.enter(session.Character(index+1), 1)
		}
		all := sha256.New()
		for tick := range uint32(200) {
			for _, visit := range visits {
				visit.Steps(tick+1, []Direction{{int8(random.IntN(255) - 127), int8(random.IntN(255) - 127)}})
			}
			game.Tick()
			for _, visit := range visits {
				said, err := visit.Take()
				if err != nil {
					t.Fatal(err)
				}
				told, err := json.Marshal(said)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = all.Write(told)
			}
		}
		return string(all.Sum(nil))
	}
	if one := play(1); one != play(2) || one != play(mostLookers) {
		t.Error("they do not agree")
	}
}

func TestOnLine(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		from, to    walk.Position
		part, parts int64
		x, y        int64
		isInside    bool
	}{
		{walk.Position{X: -3 * unit, Y: unit / 2}, walk.Position{X: unit, Y: 2 * unit}, 1, 8, -3, 0, true},
		{walk.Position{X: -unit / 2, Y: -unit / 2}, walk.Position{X: unit / 4, Y: -5 * unit / 2}, 1, 2, -1, -2, true},
		{walk.Position{X: -unit / 2, Y: 100}, walk.Position{X: unit / 2, Y: 300}, 1, 2, 0, 0, false},
		{walk.Position{X: 100, Y: -2 * unit}, walk.Position{X: 300, Y: 0}, 1, 2, 0, -1, false},
	} {
		at, isInside := onLine(test.from, test.to, test.part, test.parts)
		if isInside != test.isInside || at != (walk.TileXY{X: test.x, Y: test.y}) {
			t.Errorf("%+v: %v %v", test, at, isInside)
		}
	}
}

// Several goroutines look around for the players. A mistake in one of them
// costs only the player that it is about.
func TestMistakeWhileLooking(t *testing.T) {
	t.Parallel()
	usesNil(t)
	game := newGame(t)
	mistakes := 0
	game.options.Panicked = func() { mistakes++ }
	for id := range session.Character(100) {
		game.enter(id+1, 1)
	}
	game.Tick()
	broken := game.characters[50]
	broken.putAt(place{"hall", 0, 36.5, 1635.5})
	game.gather()
	at := areaOf(broken)
	game.areas[at] = append(game.areas[at], nil)
	game.look()
	for _, one := range game.characters {
		if one.broken != (one == broken) || one != broken && len(one.inSight) != 98 {
			t.Fatal(one.id, one.broken, len(one.inSight))
		}
	}
	if mistakes != 1 {
		t.Error(mistakes)
	}
}

func TestSightLevels(t *testing.T) {
	t.Parallel()
	player := enter(t)
	player.game.enter(2, 2)
	player.put("overworld", 0, 36.5, 1649.5)
	for level, want := range map[int32]int{sightLevels: 1, sightLevels + 1: 0} {
		player.game.gather()
		player.game.find(2).putAt(place{"overworld", level, 36.5, 1649.5})
		player.game.gather()
		if player.game.look(); len(player.me().inSight) != want {
			t.Error(level, len(player.me().inSight))
		}
	}
}

// What must not get lost is said in order.
func TestJumpsAndStopsAreOrdered(t *testing.T) {
	t.Parallel()
	player := enter(t)
	visit := player.game.enter(2, 2)
	player.tick()
	other := player.game.find(2)

	// An exit to a place in sight.
	player.game.tick++
	other.at.X += 3 * unit
	other.moved, other.jumped = true, true
	player.me().inSight = []*character{other}
	var update Update
	player.game.tellOthers(player.me(), &update, &player.game.desks[0])
	if update.Sight == nil || len(update.Sight.Moved) != 1 || len(update.Moved) != 0 {
		t.Fatalf("%+v", update)
	}

	// Whoever is being pushed has not stopped.
	player.game.tick++
	other.at.X += unit / 25
	other.moved, other.jumped, other.idle = true, false, apartTicks
	player.me().inSight = []*character{other}
	update = Update{}
	if player.game.tellOthers(player.me(), &update, &player.game.desks[0]); update.Sight != nil || len(update.Moved) != 1 {
		t.Fatalf("%+v", update)
	}

	// A stop where the last one was.
	for range 10 {
		player.tick()
	}
	at := other.at
	stops := 0
	for number, way := range []Direction{{127, 0}, {-127, 0}, {}, {}, {}} {
		visit.Steps(uint32(number+1), []Direction{way})
		player.tick()
		for _, update := range player.seen {
			stops += len(sightMoved(update))
		}
	}
	if other.at.X != at.X || stops == 0 {
		t.Fatal(other.at, at, stops)
	}
}

// Whoever says after every step that they stop still walks.
func TestWalkersDoNotPush(t *testing.T) {
	t.Parallel()
	for walker := range 2 {
		game := newGame(t)
		visits := []*Visit{game.enter(1, 1), game.enter(2, 2)}
		game.Tick()
		standing := game.characters[1-walker]
		game.characters[walker].putAt(place{"overworld", 0, 36.5, 1649.5})
		standing.putAt(place{"overworld", 0, 36.625, 1649.5})
		standing.apart = 7
		before := standing.at
		for number := range uint32(40) {
			way := []Direction{{127, 0}, {}, {-127, 0}, {}}[number%4]
			visits[walker].Steps(number+1, []Direction{way})
			game.Tick()
		}
		if standing.at.X != before.X || standing.at.Y != before.Y || standing.apart != 7 {
			t.Error(standing.at, before)
		}
		visits[1-walker].Steps(1, []Direction{{0, 127}})
		game.Tick()
		if standing.apart != 0 {
			t.Error("walking does not count")
		}
	}
}

// Who may see somebody after a push depends on the tile they are on then.
func TestPushingNotesTheTile(t *testing.T) {
	t.Parallel()
	game := newGame(t)
	game.enter(1, 1)
	game.Tick()
	one := game.characters[0]
	one.putAt(place{"overworld", -1, 63.5, 1658.5})
	one.found = game.options.World.RoomsAt(one.position())
	one.inRoom, one.inWall = false, true // as if they had come from elsewhere
	one.pushX = unit
	before := one.at
	if game.standApart(one); one.at.X == before.X || !one.inRoom || one.inWall {
		t.Fatal(one.at, before, one.inRoom, one.inWall)
	}
}

// A connection that takes nothing is woken to hear that this ends it.
func TestTooSlowIsWoken(t *testing.T) {
	t.Parallel()
	player := enter(t)
	select {
	case <-player.visit.Wake():
	default:
	}
	player.visit.waiting = mostWaitingBytes
	player.game.enter(2, 2)
	player.game.Tick()
	select {
	case <-player.visit.Wake():
	default:
		t.Fatal("not woken")
	}
	if _, err := player.visit.Take(); err != ErrSlow {
		t.Fatal(err)
	}
}
