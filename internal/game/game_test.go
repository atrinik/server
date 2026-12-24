package game

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/sight"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

const (
	unit = walk.UnitsPerTile
	// oneStep is the length of a step. Each may be a unit longer, as positions
	// are whole.
	oneStep = StepTiles * unit
)

var loadTown = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/town.twpack")
})

// player is somebody in a game whose ticks the test makes.
type player struct {
	*testing.T
	game   *Game
	visit  *Visit
	number uint32
	seen   []Update // everything told since the last tick
}

func newGame(t testing.TB) *Game {
	t.Helper()
	town, err := loadTown()
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{World: town})
}

// enter lets a character in that was never saved.
func (game *Game) enter(id session.Character, seat uint64) *Visit {
	return game.Enter(Entry{ID: id, Seat: seat, State: &saved.State{}})
}

func enter(t *testing.T) *player {
	t.Helper()
	player := &player{T: t, game: newGame(t)}
	player.visit = player.game.enter(1, 1)
	player.tick()
	return player
}

func (player *player) me() *character { return player.game.find(1) }

func (player *player) tick() {
	player.Helper()
	player.game.Tick()
	updates, err := player.visit.Take()
	if err != nil {
		player.Fatal(err)
	}
	player.seen = updates
}

// put moves the character to a place on a tile, without walking there.
func (player *player) put(plane string, level int32, x, y float64) {
	me := player.me()
	me.plane, me.level = plane, level
	me.at = walk.Position{X: int64(x * unit), Y: int64(y * unit)}
	player.tick()
}

// walk makes steps, one a tick, and returns everything that was told.
func (player *player) walk(steps int, x, y int8) []Update {
	player.Helper()
	var told []Update
	for range steps {
		player.number++
		player.visit.Steps(player.number, []Direction{{x, y}})
		player.tick()
		told = append(told, player.seen...)
	}
	return told
}

func (player *player) tile() Tile {
	at := player.me().at.Tile()
	return Tile{player.me().level, int32(at.X), int32(at.Y)}
}

// said finds what was said last about a tile.
func said(updates []Update, x, y int32) *TileState {
	var found *TileState
	for _, update := range updates {
		if update.Sight != nil {
			for index, state := range update.Sight.Tiles {
				if state.Tile.X == x && state.Tile.Y == y {
					found = &update.Sight.Tiles[index]
				}
			}
		}
	}
	return found
}

func TestWalking(t *testing.T) {
	t.Parallel()
	player := enter(t)
	arrived := player.seen[0]
	if arrived.Arrived == nil || arrived.Arrived.Own != 1 || arrived.Arrived.Self.Arrival != 1 || len(arrived.Chunks) != 3 ||
		*arrived.Place != (world.Place{Name: "Test Town", Music: "calm.ogg"}) || arrived.Sight.Own == nil || !arrived.Sight.Own.New || arrived.Self != nil {
		t.Fatalf("%+v", arrived)
	}
	from := player.me().at
	told := player.walk(20, 127, 0)
	if got := player.me().at; math.Abs(float64(got.X-from.X)-20*oneStep) > 20 || got.Y != from.Y {
		t.Fatal("20 steps ended at", got)
	}
	last, sights := told[len(told)-1].Self, uint32(1)
	for _, update := range told {
		if update.Sight != nil {
			sights++ // More doors come into sight on the way.
		}
	}
	if len(told) != 20 || last == nil || last.LastStep != 20 || last.Position != player.me().position() || last.Sights != sights || player.me().facing != 64 {
		t.Fatalf("%+v", last)
	}
	// Every direction is equally fast, however long the numbers are.
	for _, way := range []Direction{{1, 1}, {-100, 40}, {0, -3}} {
		before := player.me().at
		player.walk(1, way.X, way.Y)
		after := player.me().at
		if length := math.Hypot(float64(after.X-before.X), float64(after.Y-before.Y)); math.Abs(length-oneStep) > 1.5 {
			t.Error(way, "went", length)
		}
	}
	// A stop is told in order, once, and then all is quiet.
	told = player.walk(3, 0, 0)
	owns := 0
	for _, update := range told {
		if update.Sight != nil && update.Sight.Own != nil && !update.Sight.Own.New && update.Sight.Own.Position == player.me().position() {
			owns++
		}
	}
	if owns != 1 || len(told) != 3 {
		t.Fatalf("%d times in %+v", owns, told)
	}
	for range 40 {
		if player.tick(); len(player.seen) != 0 {
			t.Fatalf("%+v", player.seen)
		}
	}
	// Steps that are not new are answered, because the answer may be lost.
	player.visit.Steps(player.number, []Direction{{127, 0}})
	if player.tick(); len(player.seen) != 1 || player.seen[0].Self.LastStep != player.number || player.me().moved {
		t.Fatalf("%+v", player.seen)
	}
}

func TestFacing(t *testing.T) {
	t.Parallel()
	for way, want := range map[Direction]uint8{{0, -1}: 0, {127, 0}: 64, {0, 5}: 128, {-1, 0}: 192, {50, -50}: 32, {-3, -127}: 255, {-1, -127}: 0} {
		if got := facing(way.X, way.Y); got != want {
			t.Error(way, got, want)
		}
	}
}

// Whatever a client sends, it gets one step a tick and the small catch-up.
func TestNobodyGetsFaster(t *testing.T) {
	t.Parallel()
	const ticks = 60
	many := func(count int) []Direction { return slices.Repeat([]Direction{{127, 0}}, count) }
	for name, send := range map[string]func(*Visit, uint32){
		"twice as many": func(visit *Visit, tick uint32) { visit.Steps(2*tick, many(2)) },
		"far too many":  func(visit *Visit, tick uint32) { visit.Steps(100*tick, many(100)) },
		"in bursts": func(visit *Visit, tick uint32) {
			if tick%10 == 0 {
				visit.Steps(10*tick, many(100))
			}
		},
		"large numbers": func(visit *Visit, tick uint32) { visit.Steps(math.MaxUint32-ticks+tick-1, many(8)) },
		"repeated":      func(visit *Visit, tick uint32) { visit.Steps(tick, many(min(8, int(tick)))) },
		"many messages": func(visit *Visit, tick uint32) {
			for number := range uint32(50) {
				visit.Steps(50*tick+number, many(1))
			}
		},
	} {
		player := enter(t)
		player.put("overworld", 0, 33.5, 1649.5) // Nothing is in the way for 30 tiles.
		for range 100 {
			player.tick() // Waiting saves up no more than the catch-up.
		}
		from := player.me().at
		for tick := uint32(1); tick <= ticks; tick++ {
			before := player.me().at.X
			send(player.visit, tick)
			player.tick()
			if went := float64(player.me().at.X - before); went > mostStepsPerTick*(oneStep+1) {
				t.Fatalf("%s: %v units in one tick", name, went)
			}
			if went, most := float64(player.me().at.X-from.X), float64(tick+mostLateSteps)*(oneStep+1); went > most {
				t.Fatalf("%s: %v units in %d ticks, more than %v", name, went, tick, most)
			}
		}
		if name == "repeated" && math.Abs(float64(player.me().at.X-from.X)-ticks*oneStep) > ticks {
			t.Error("repeated steps count more than once, or not at all")
		}
	}
}

func TestStepsThatComeLateAreCaughtUp(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		missed int
		made   int
	}{{3, 3}, {5, 5}, {12, 5}} {
		player := enter(t)
		player.walk(5, 127, 0)
		from := player.me().at.X
		for range test.missed {
			player.tick()
		}
		player.number += uint32(test.missed)
		player.visit.Steps(player.number, slices.Repeat([]Direction{{127, 0}}, test.missed))
		for range 6 {
			player.tick()
		}
		// One that was left out counts as answered too.
		if player.me().lastStep != player.number {
			t.Error(test, "the last step is", player.me().lastStep)
		}
		if made := int(math.Round(float64(player.me().at.X-from) / oneStep)); made < test.made || made > test.made+mostStepsPerTick {
			t.Error(test, "made", made)
		}
	}
	// Numbers that never come are no reason to wait.
	player := enter(t)
	player.visit.Steps(3, []Direction{{127, 0}})
	player.tick()
	player.visit.Steps(9, []Direction{{127, 0}, {127, 0}})
	player.tick()
	player.tick()
	if player.me().lastStep != 9 {
		t.Error("waits after step", player.me().lastStep)
	}
}

// Somebody who sends whatever they like, for a long time, is never inside
// something and never past what is locked.
func TestNobodyWalksThroughAnything(t *testing.T) {
	t.Parallel()
	for seed := range uint64(12) {
		random := rand.New(rand.NewPCG(seed, 1))
		player := enter(t)
		starts := [][2]float64{{36.5, 1653.5}, {38.5, 1653.5}, {40.5, 1653.5}, {44.5, 1653.5}, {43.5, 1636.5}}
		start := starts[seed%uint64(len(starts))]
		player.put("overworld", 0, start[0], start[1])
		way := Direction{0, 127}
		for range 4000 {
			if random.IntN(12) == 0 {
				way = Direction{int8(random.IntN(255) - 127), int8(random.IntN(255) - 127)}
			}
			count := random.IntN(8) + 1
			player.number += uint32(random.IntN(count + 1))
			if player.number < uint32(count) {
				player.number = uint32(count)
			}
			player.visit.Steps(player.number, slices.Repeat([]Direction{way}, count))
			before := *player.me()
			player.tick()
			me := player.me()
			if me.plane != before.plane || me.level != before.level {
				player.put("overworld", 0, start[0], start[1])
				continue
			}
			level := player.game.options.World.Level(me.plane, me.level)
			at := me.at.Tile()
			for y := at.Y - 1; y <= at.Y+1; y++ {
				for x := at.X - 1; x <= at.X+1; x++ {
					spot := level.Spot(x, y)
					isBarred := spot != nil && (spot.Barred || spot.Door == world.Moved && !spot.Open)
					if cell := level.Cell(x, y); (isBarred || !cell.Ground || cell.Solid) && distance(me.at, x, y) < float64(bodyUnits)-1 { // Positions are whole.
						t.Fatalf("seed %d: at %v, inside tile %d,%d", seed, me.at, x, y)
					}
				}
			}
		}
	}
}

// distance is that of a position from a tile.
func distance(at walk.Position, x, y int64) float64 {
	return math.Hypot(float64(max(x*unit-at.X, at.X-(x+1)*unit, 0)), float64(max(y*unit-at.Y, at.Y-(y+1)*unit, 0)))
}

func TestDoor(t *testing.T) {
	t.Parallel()
	player := enter(t)
	// The door is three tiles south of the start, and was told on arrival.
	if door := said(player.seen, 36, 1654); door == nil || !door.Door || door.Open || door.Blocked {
		t.Fatalf("%+v", door)
	}
	for door := (*TileState)(nil); door == nil; door = said(player.seen, 36, 1654) {
		before := player.me().at.Y
		player.walk(1, 0, 127)
		if player.number > 12 {
			t.Fatal("the door does not open")
		}
		if door := said(player.seen, 36, 1654); door != nil {
			if !door.Open || float64(player.me().at.Y-before) >= math.Floor(oneStep) || player.me().at.Tile().Y != 1653 {
				t.Fatalf("%+v, from %d to %d", door, before, player.me().at.Y)
			}
			// What is told of a tick includes the step that did it.
			if player.seen[0].Self.LastStep != player.number || player.seen[0].Self.Sights != 2 {
				t.Fatalf("%+v", player.seen[0].Self)
			}
		}
	}
	player.walk(2, 0, 127)
	if player.tile().Y != 1654 {
		t.Fatal("not in the door, but at", player.tile())
	}
	// It stays open while somebody is in it, even with an arm.
	for range 100 {
		player.tick()
	}
	player.put("overworld", 0, 36.5, 1655.25)
	for range 100 {
		if player.tick(); said(player.seen, 36, 1654) != nil {
			t.Fatal("the door closed on somebody")
		}
	}
	// Then it takes its half second and a quarter, or up to a whole round more.
	player.put("overworld", 0, 36.5, 1656.5)
	closed := 0
	for ; closed < 40 && said(player.seen, 36, 1654) == nil; closed++ {
		player.tick()
	}
	if door := said(player.seen, 36, 1654); door == nil || door.Open || closed > 16 {
		t.Fatalf("after %d ticks: %+v", closed, door)
	}
}

func TestADoorOpensForItsTime(t *testing.T) {
	t.Parallel()
	player := enter(t)
	spot := player.game.options.World.Level("overworld", 0).Spot(36, 1654)
	player.game.open(spot)
	ticks := 0
	for ; player.game.isOpen(spot); ticks++ {
		player.tick()
	}
	if ticks != 15 { // 0.5 s and the quarter second for closing
		t.Fatal(ticks)
	}
}

func TestWhatIsClosedStaysClosed(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		x      int32
		passes bool
		want   *TileState
	}{
		"a locked door": {38, false, &TileState{Door: true, Blocked: true}},
		"a closed gate": {40, false, &TileState{Door: true, Blocked: true}},
		"an open gate":  {42, true, &TileState{Door: true, Open: true}},
		"a barrier":     {44, false, &TileState{Blocked: true}},
		// Whoever may pass hears nothing of it.
		"a barrier for others": {46, true, nil},
		"a wall":               {45, false, nil},
	} {
		player := enter(t)
		player.put("overworld", 0, float64(test.x)+0.5, 1652.5)
		told := append(player.seen, player.walk(30, 0, 127)...)
		if passed := player.tile().Y > 1654; passed != test.passes {
			t.Errorf("%s: ended at %+v", name, player.tile())
		}
		got := said(told, test.x, 1654)
		if test.want != nil {
			test.want.Tile = Tile{0, test.x, 1654}
			if got == nil {
				// It was in sight at the start.
				state, _ := player.game.stateOf(player.game.options.World.Level("overworld", 0).Spot(int64(test.x), 1654), player.game.options.World.Level("overworld", 0))
				got = &state
				if known := player.me().view.tiles; len(known) == 0 {
					t.Errorf("%s was never told", name)
				}
			}
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: told %+v, want %+v", name, got, test.want)
		}
	}
}

func TestDoorsAreToldWhenSeen(t *testing.T) {
	t.Parallel()
	player := enter(t)
	// The south side of the wall is in the open. The door is 18 tiles west and
	// 9 north: too far away.
	player.put("overworld", 0, 54.5, 1663.5)
	if said(player.seen, 36, 1654) != nil {
		t.Fatal("told too early")
	}
	clear(player.me().view.tiles)
	player.put("overworld", 0, 53.5, 1662.5)
	if said(player.seen, 36, 1654) != nil || said(player.seen, 46, 1654) != nil {
		t.Fatal("told too early, or of an open barrier")
	}
	player.put("overworld", 0, 50.5, 1662.5)
	if said(player.seen, 36, 1654) == nil {
		t.Fatal("not told")
	}
	// One that is close to the wall sees the doors in it from the side.
	clear(player.me().view.tiles)
	player.put("overworld", 0, 47.5, 1655.4)
	if said(player.seen, 36, 1654) == nil || said(player.seen, 44, 1654) == nil {
		t.Fatalf("%+v", player.seen)
	}
	// But not those behind it.
	clear(player.me().view.tiles)
	player.put("overworld", 0, 44.5, 1635.5)
	if said(player.seen, 36, 1654) != nil {
		t.Fatal("seen from inside the hut")
	}
}

func TestTilesAreForgottenWithTheirChunk(t *testing.T) {
	t.Parallel()
	player := enter(t)
	player.put("overworld", 0, 6.5*32, 1651.5)
	gone := 0
	for _, update := range player.seen {
		if !slices.IsSortedFunc(update.Chunks[1:], func(a, b world.Chunk) int { return int(a.Level - b.Level) }) {
			t.Error("not sorted")
		}
		for _, chunk := range update.Chunks {
			if len(chunk.Names) == 0 {
				gone++
			}
		}
	}
	if gone != 3 || len(player.me().view.chunks) != 1 {
		t.Fatalf("%d chunks are gone in %+v", gone, player.seen)
	}
	player.put("overworld", 0, 36.5, 1651.5)
	if said(player.seen, 36, 1654) == nil {
		t.Fatal("not told again")
	}
}

func TestManyTilesTakeSeveralTicks(t *testing.T) {
	t.Parallel()
	game := newGame(t)
	game.mostTiles = 2
	visit := game.enter(1, 1)
	told := 0
	for range 10 {
		game.Tick()
		updates, _ := visit.Take()
		for _, update := range updates {
			if update.Sight != nil {
				if told += len(update.Sight.Tiles); len(update.Sight.Tiles) > 2 {
					t.Fatal("too many at once")
				}
			}
		}
	}
	if all := len(enter(t).me().view.tiles); told != all || all < 4 {
		t.Fatal(told, "of", all)
	}
}

func TestSeenFromBeside(t *testing.T) {
	t.Parallel()
	grid := newGame(t).gridOf("overworld")
	eye := func(x, y int64) sight.Point { return sight.Center(-1, x, y) }
	// The hidden room's south wall, seen from the far end of the room.
	wall := &world.Spot{Plane: "overworld", Level: -1, X: 64, Y: 1660}
	if !grid.isSeen(eye(66, 1659), wall, []int{0}) {
		t.Error("the tile in front of it is in sight, but it is not")
	}
	if grid.isSeen(eye(66, 1659), wall, nil) {
		t.Error("it hints at a room that is not found")
	}
	// Seeing a wall does not show what is behind it.
	if grid.isSeen(eye(64, 1658), &world.Spot{Plane: "overworld", Level: -1, X: 64, Y: 1661}, []int{0}) {
		t.Error("seen through a wall")
	}
}

// What is in a hidden room stays unsaid, whatever one sees.
func TestNothingIsSaidOfARoomBeforeItIsFound(t *testing.T) {
	t.Parallel()
	player := enter(t)
	player.put("overworld", -1, 62.5, 1658.5)
	if said(player.seen, 65, 1657) == nil {
		t.Fatal("the door is not told inside the room")
	}
	me := player.me()
	me.found = nil
	clear(me.view.tiles)
	me.view.hasMore = true // Look again.
	if player.tick(); len(player.seen) != 0 {
		t.Fatalf("%+v", player.seen)
	}
}

func TestAnExitIntoAWallDoesNothing(t *testing.T) {
	t.Parallel()
	player := enter(t)
	player.put("overworld", 0, 53.5, 1654.5)
	if player.walk(5, 127, 0); player.tile() != (Tile{0, 55, 1654}) {
		t.Fatal(player.tile())
	}
}

func TestLateTicksAreLeftOut(t *testing.T) {
	t.Parallel()
	last := time.Now()
	for late, want := range map[time.Duration]time.Duration{
		0: TickTime, 3 * TickTime: TickTime, 6 * TickTime: TickTime, time.Minute: time.Minute,
	} {
		if got := nextTick(last, last.Add(late)).Sub(last); got != want {
			t.Error(late, got)
		}
	}
}

func TestALedgeIsClimbedOnlyBySlope(t *testing.T) {
	t.Parallel()
	player := enter(t)
	player.put("overworld", 0, 50.5, 1643.5)
	if player.walk(10, 127, 0); player.tile().X != 51 {
		t.Fatal("climbed to", player.tile())
	}
	player.put("overworld", 0, 54.5, 1643.5)
	if player.walk(6, -127, 0); player.tile().X != 52 && player.tile().X != 53 {
		t.Fatal("the slope ends at", player.tile())
	}
}

func hasHiddenRoom(updates []Update) bool {
	return slices.ContainsFunc(updates, func(update Update) bool {
		return slices.ContainsFunc(update.Chunks, func(chunk world.Chunk) bool {
			return chunk.Level == -1 && (chunk.X == 2 && len(chunk.Names) > 0 || len(chunk.Names) > 1)
		})
	})
}

func TestSecretPassage(t *testing.T) {
	t.Parallel()
	player := enter(t)
	player.put("overworld", -1, 57.5, 1658.5)
	told := player.seen
	// The wall lets people pass from tile 60 on. Nothing says so before.
	for player.tile().X < 61 {
		if hasHiddenRoom(told) || len(player.me().found) != 0 {
			t.Fatal("the room is given away at", player.tile())
		}
		for _, update := range told {
			if update.Sight != nil && len(update.Sight.Tiles) > 0 {
				t.Fatalf("told of %+v", update.Sight.Tiles)
			}
		}
		if told = player.walk(1, 127, 0); player.number > 30 {
			t.Fatal("stopped at", player.tile())
		}
	}
	// From its inner half one looks in.
	if !hasHiddenRoom(told) || told[0].Self == nil {
		t.Fatalf("the room is not told: %+v", told)
	}
	// Outside, it is remembered.
	if told := player.walk(10, -127, 0); hasHiddenRoom(told) {
		t.Fatalf("told again: %+v", told)
	}
	player.visit = player.game.enter(1, 2)
	if player.tick(); !hasHiddenRoom(player.seen) {
		t.Fatal("forgotten after a short break")
	}
	player.game.Remove(1)
	player.visit = player.game.enter(1, 3)
	if player.tick(); hasHiddenRoom(player.seen) || player.tile() != (Tile{0, 36, 1651}) {
		t.Fatal("remembered for ever")
	}
}

func TestExits(t *testing.T) {
	t.Parallel()
	player := enter(t)
	// A pad takes along whoever steps on it, to another plane.
	told := player.walk(40, 127, 0)
	index := slices.IndexFunc(told, func(update Update) bool { return update.Arrived != nil })
	if index < 0 {
		t.Fatal("still at", player.tile())
	}
	arrived := told[index]
	if at := arrived.Arrived.Self.Position; at.Plane != "hall" || at.X != 37*unit+unit/2 || at.Y != 1637*unit+unit/2 {
		t.Fatalf("%+v", at)
	}
	if arrived.Arrived.Own != 2 || arrived.Arrived.Self.Arrival != 2 || arrived.Arrived.Self.LastStep != uint32(index+1) ||
		len(arrived.Chunks) != 1 || arrived.Place == nil || arrived.Self.Arrival != 2 || arrived.Self.Sights != 1 {
		t.Fatalf("%+v", arrived)
	}
	// It ends on the pad back, which is not stepping on it. The rest of the
	// steps went on from there.
	if player.me().plane != "hall" {
		t.Fatal("bounced back")
	}
	player.put("hall", 0, 36.5, 1637.5)
	if player.walk(2, 127, 0); player.me().plane != "overworld" {
		t.Fatal("the way back does not work from", player.tile())
	}

	// A hidden one leads into the hidden room, which is found by that. On the
	// same plane nothing starts anew.
	player.put("overworld", 0, 53.5, 1651.5)
	told = player.walk(5, 127, 0)
	if player.tile().Level != -1 || !hasHiddenRoom(told) || slices.ContainsFunc(told, func(update Update) bool { return update.Arrived != nil }) {
		t.Fatal("at", player.tile())
	}
	if !slices.ContainsFunc(told, func(update Update) bool {
		return update.Sight != nil && update.Sight.Own != nil && update.Sight.Own.Position.Level == -1
	}) {
		t.Fatal("the jump is not told in order")
	}
}

func TestUseExit(t *testing.T) {
	t.Parallel()
	ladder := Tile{0, 38, 1658}
	player := enter(t)
	player.put("overworld", 0, 36.5, 1658.5)
	arrival := player.me().view.arrival
	// Walking over a ladder does nothing.
	player.walk(12, 127, 0)
	if player.tile().Level != 0 || player.tile().X <= 38 {
		t.Fatal(player.tile())
	}
	// The wish waits for the steps that lead there.
	player.put("overworld", 0, 36.5, 1658.5)
	player.visit.UseExit(arrival, ladder)
	player.walk(12, 127, 0)
	if player.tile().Level != -1 {
		t.Fatal("not used:", player.tile())
	}
	// It is used up, also a second one that was on its way.
	player.put("overworld", 0, 38.5, 1658.5)
	if player.tick(); player.tile().Level != 0 {
		t.Fatal("used twice")
	}
	for name, use := range map[string]func(){
		"another arrival": func() { player.visit.UseExit(arrival+1, ladder) },
		"another level":   func() { player.visit.UseExit(arrival, Tile{1, 38, 1658}) },
		"another tile":    func() { player.visit.UseExit(arrival, Tile{0, 39, 1658}) },
	} {
		use()
		if player.tick(); player.tile() != ladder {
			t.Fatal(name, "worked")
		}
		player.me().use = nil
	}
	// It waits a second and no longer.
	player.put("overworld", 0, 36.5, 1658.5)
	player.visit.UseExit(arrival, ladder)
	for range useTicks + 1 {
		player.tick()
	}
	player.put("overworld", 0, 38.5, 1658.5)
	if player.tile() != ladder {
		t.Fatal("waited too long")
	}
	// Nobody learns of a hidden one by asking.
	player.put("overworld", 0, 54.5, 1651.5)
	player.visit.UseExit(arrival, Tile{0, 54, 1651})
	if player.tick(); player.tile().Level != 0 || len(player.seen) != 0 {
		t.Fatal("a hidden exit answers")
	}
}

func TestComingBackAndSeats(t *testing.T) {
	t.Parallel()
	player := enter(t)
	player.walk(10, 127, 0)
	at := player.me().at
	player.game.Leave(player.visit)
	player.game.Tick()
	if player.me().visit != nil {
		t.Fatal("still there")
	}
	newer := player.game.enter(1, 3)
	older := player.game.enter(1, 2) // It was slower than the newer one.
	player.game.Leave(older)
	player.game.Tick()
	updates, _ := newer.Take()
	if len(updates) != 1 || updates[0].Arrived.Self.LastStep != 0 || updates[0].Arrived.Self.Position.X != int32(at.X) || updates[0].Arrived.Own != 1 {
		t.Fatalf("%+v", updates)
	}
	if updates, _ := older.Take(); len(updates) != 0 {
		t.Fatalf("%+v", updates)
	}
	// Its steps count from 1 again.
	newer.Steps(1, []Direction{{0, 127}})
	player.game.Tick()
	if player.me().lastStep != 1 || player.me().at.Y == at.Y {
		t.Fatal(player.me().lastStep)
	}
}

func TestSlowConnection(t *testing.T) {
	t.Parallel()
	player := enter(t)
	give := func(count int) {
		for index := range count {
			player.visit.Steps(uint32(index+1), []Direction{{0, 0}})
			player.game.Tick()
		}
	}
	// Only the newest position waits.
	give(1000)
	updates, err := player.visit.Take()
	if err != nil || len(updates) != 1 || updates[0].Self.LastStep != 1000 {
		t.Fatal(len(updates), err)
	}
	// What is told in order waits too, up to a limit.
	for range 20_000 {
		player.visit.give(Update{Sight: &Sight{}, Self: &Self{}})
	}
	if updates, err := player.visit.Take(); !errors.Is(err, ErrSlow) || len(updates) != 0 {
		t.Fatal(len(updates), err)
	}
}

// usesNil skips a test that recovers from using a nil pointer on Windows. There
// Go can end the whole program instead, depending on the processor:
// https://go.dev/issue/81238. Remove this once the Go in go.mod has the fix.
func usesNil(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Go may crash here on Windows: go.dev/issue/81238")
	}
}

func TestAMistakeStaysWithOneCharacter(t *testing.T) {
	t.Parallel()
	reported := 0
	game := newGame(t)
	game.options.Panicked = func() { reported++ }
	first, second := game.enter(1, 1), game.enter(2, 2)
	game.Tick()
	game.find(1).view.tiles = nil // A mistake: writing to it panics.
	game.find(1).view.chunks = nil
	game.find(1).level = -1
	second.Steps(1, []Direction{{127, 0}})
	game.Tick()
	if _, err := first.Take(); !errors.Is(err, ErrBroken) || reported != 1 {
		t.Fatal(err, reported)
	}
	if _, err := second.Take(); err != nil || game.find(1) != nil || game.find(2).lastStep != 1 {
		t.Fatal(err)
	}
}

func TestRunKeepsItsPace(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	ticks, done := 0, make(chan struct{})
	game := newGame(t)
	game.options.Ticked = func(Ticked) { ticks++ }
	start := time.Now()
	go func() { defer close(done); game.Run(ctx) }()
	time.Sleep(600 * time.Millisecond)
	stop()
	<-done
	// A busy computer may leave some out, but there are never too many. One is
	// the first, and one the last, which saves.
	if most := int(time.Since(start)/TickTime) + 2; ticks > most || ticks < 3 {
		t.Fatal(ticks, "ticks, at most", most)
	}
}
