package game

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

func rat() world.Creature {
	return world.Creature{Weight: 1, Look: 7, Level: 1, Speed: 0.848, Notices: 3}
}

// spawnAt is a place with one kind of creature, whose first try comes soon.
func spawnAt(at place, creature world.Creature) world.Spawn {
	return world.Spawn{At: world.Position{Plane: at.plane, Level: at.level, X: int32(at.x * unit), Y: int32(at.y * unit)},
		Every: TickTime, OneIn: 1, FirstIsCertain: true, Creatures: []world.Creature{creature}}
}

func newWild(t testing.TB, spawns ...world.Spawn) *Game {
	t.Helper()
	game := newGame(t)
	game.options.Seed = [2]uint64{1, 2}
	game.populate(spawns)
	return game
}

// enterWild puts a player beside creatures that are there already.
func enterWild(t *testing.T, at place, spawns ...world.Spawn) *player {
	t.Helper()
	player := &player{T: t, game: newWild(t, spawns...)}
	player.visit = player.game.enter(1, 1)
	player.tick()
	player.me().putAt(at)
	player.me().view.arrives = true
	player.tick()
	player.tick()
	player.tick()
	return player
}

func (game *Game) creature(number int) *character {
	for _, dens := range game.dens {
		for _, den := range dens {
			if den.number == number {
				return den.who
			}
		}
	}
	return nil
}

func tilesApart(one, two *character) float64 {
	return math.Sqrt(float64(squared(one.at, two.at))) / unit
}

func (player *player) until(what string, ticks int, done func() bool) {
	player.Helper()
	for range ticks {
		if done() {
			return
		}
		player.tick()
	}
	player.Fatal("not in", ticks, "ticks:", what)
}

// However fast it is and wherever it comes from, it ends up about one tile away.
func TestWhereItStops(t *testing.T) {
	t.Parallel()
	for number := range 12 {
		kind := rat()
		kind.Speed = 0.5 + 0.26*float64(number%4) // up to 5.1 tiles a second after somebody
		player := enterWild(t, place{"overworld", 0, 43 - 0.07*float64(number), 1652.5 + 0.1*float64(number%5)}, spawnAt(place{"overworld", 0, 40.5, 1652.5}, kind))
		one := player.game.creature(0)
		player.until("comes", 300, func() bool { return one.creature.inReach })
		if away := tilesApart(one, player.me()); away > closeTiles || away < closeTiles-0.2 {
			t.Error(number, "stops", away, "tiles away")
		}
	}
}

// Behind somebody who walks slowly it changes its pace, but never turns round.
func TestBehindASlowWalker(t *testing.T) {
	t.Parallel()
	for _, speed := range []float64{0.8, 1.6, 2, 2.4} { // tiles a second
		player := enterWild(t, place{"overworld", 0, 42.5, 1652.5}, spawnAt(place{"overworld", 0, 40.5, 1652.5}, rat()))
		one, me := player.game.creature(0), player.me()
		player.until("notices", noticeTicks+2, func() bool { return one.creature.mood == hunting })
		for range 100 {
			me.at.X += int64(speed / ticksPerSecond * unit)
			before := one.at
			if player.tick(); one.at.X < before.X || one.facing != 64 {
				t.Fatal(speed, "tiles a second: goes from", before, "to", one.at, "facing", one.facing)
			}
		}
		if away := tilesApart(one, me); away > reachTiles+0.1 {
			t.Error(speed, "tiles a second:", away, "tiles behind")
		}
	}
}

func TestARatNoticesFollowsAndGivesUp(t *testing.T) {
	t.Parallel()
	home := place{"overworld", 0, 40.5, 1652.5}
	player := enterWild(t, place{"overworld", 0, 46.5, 1652.5}, spawnAt(home, rat()))
	rat, me := player.game.creature(0), player.me()
	if rat == nil || len(me.view.others) != 1 || me.view.others[0].character.look != 7 {
		t.Fatal("no rat in sight")
	}
	at := rat.at
	for range 100 {
		if player.tick(); rat.at != at || rat.creature.mood != calm || len(player.seen) != 0 {
			t.Fatal("it does not stand still")
		}
	}
	me.at.X = 43*unit + 700 // 3.2 tiles away
	player.tick()
	for range 2 * noticeTicks {
		if player.tick(); rat.creature.mood != calm {
			t.Fatal("noticed from too far")
		}
	}
	me.at.X = 43 * unit
	player.until("notices", noticeTicks+1, func() bool { return rat.creature.mood == hunting })
	from, started := rat.at, player.game.tick
	player.until("comes near", 40, func() bool { return tilesApart(rat, me) < closeTiles+0.35 })
	// Four times as fast as when calm, and it turns to where it goes.
	seconds := float64(player.game.tick-started) / ticksPerSecond
	if speed := float64(rat.at.X-from.X) / unit / seconds; speed < 2.8 || speed > 3.5 || rat.facing != 64 {
		t.Error("goes", speed, "tiles a second, facing", rat.facing)
	}
	player.until("comes", 10, func() bool { return rat.creature.inReach })
	if away := tilesApart(rat, me); away > closeTiles || away < closeTiles-0.1 {
		t.Error("stops", away, "tiles away")
	}
	// It stands as long as the player is in reach, and turns with them.
	stands := rat.at
	me.at = walk.Position{X: rat.at.X, Y: rat.at.Y + 14*unit/10}
	for range 2 * turnTicks {
		player.tick()
	}
	if rat.at != stands || rat.facing != 128 {
		t.Error("moved, or faces", rat.facing)
	}
	// It follows until it is too far from its place, and then goes back though the player
	// is right there. Only there does it notice anybody again.
	furthest := 0.0
	player.until("gives up", 2000, func() bool {
		if away := tilesApart(rat, me); away < 1.6 { // so far that it comes after them
			player.walk(1, 127, 0)
		}
		furthest = max(furthest, float64(rat.at.X)/unit-home.x)
		return rat.creature.mood == returning
	})
	if furthest < giveUpTiles-0.2 || furthest > giveUpTiles+0.2 {
		t.Error("gave up", furthest, "tiles away")
	}
	player.until("is back", 25*ticksPerSecond, func() bool { return rat.creature.mood != returning })
	if !isWithin(rat.at, walk.Position{X: int64(home.x * unit), Y: int64(home.y * unit)}, 0.2) || rat.creature.target != nil {
		t.Error("ends at", rat.position())
	}
}

// Going out of sight in any way looks the same to a creature: it goes to where
// it saw the player last, waits, and goes home.
func TestLosingACreature(t *testing.T) {
	t.Parallel()
	where := make(map[string][]walk.Position)
	for name, leave := range map[string]func(*player){
		"by an exit":     func(player *player) { player.me().putAt(place{"hall", 0, 36.5, 1635.5}) },
		"to a cellar":    func(player *player) { player.me().putAt(place{"overworld", -1, 56.5, 1658.5}) },
		"out of reach":   func(player *player) { player.me().putAt(place{"overworld", 0, 63.5, 1633.5}) },
		"log out":        func(player *player) { player.game.Remove(1) },
		"into a passage": func(player *player) { player.me().putAt(place{"overworld", -1, 60.5, 1658.5}) },
	} {
		player := enterWild(t, place{"overworld", 0, 43, 1652.5}, spawnAt(place{"overworld", 0, 40.5, 1652.5}, rat()))
		// Somebody else keeps it awake, and is never noticed.
		player.game.enter(2, 2)
		player.tick()
		player.game.find(2).putAt(place{"overworld", 0, 40.5, 1662.5})
		rat := player.game.creature(0)
		player.until("comes", 40, func() bool { return rat.moved })
		if leave(player); name == "log out" {
			player.me().visit = nil // It leaves at the beginning of the next tick, like the others.
		}
		for range 2 * giveUpTicks {
			player.game.Tick()
			where[name] = append(where[name], rat.at)
		}
		if name != "log out" {
			_, _ = player.visit.Take()
		}
		if rat.creature.mood == hunting {
			t.Error(name, "still hunting")
		}
		if furthest := slices.MaxFunc(where[name], func(a, b walk.Position) int { return int(a.X - b.X) }); furthest.X < 42*unit || furthest.X > 43*unit+100 {
			t.Error(name, "went to", furthest)
		}
	}
	for name, way := range where {
		if !slices.Equal(way, where["by an exit"]) {
			t.Error(name, "differs")
		}
	}
}

// A broken line does not end a hunt.
func TestCreaturesFollowThoseWithoutALine(t *testing.T) {
	t.Parallel()
	player := enterWild(t, place{"overworld", 0, 43, 1652.5}, spawnAt(place{"overworld", 0, 40.5, 1652.5}, rat()))
	player.game.Leave(player.visit)
	for range 60 {
		player.game.Tick()
	}
	if !player.game.creature(0).creature.inReach {
		t.Error("the rat did not come")
	}
}

func TestWhoIsLeftAlone(t *testing.T) {
	t.Parallel()
	peaceful, still := rat(), rat()
	peaceful.Notices = 0
	still.StandsStill = true
	home := place{"overworld", 0, 40.5, 1652.5}
	for name, test := range map[string]struct {
		creature world.Creature
		home, at place
		hunts    bool
	}{
		"peaceful":           {peaceful, home, place{"overworld", 0, 41.5, 1652.5}, false},
		"stands still":       {still, home, place{"overworld", 0, 42.5, 1652.5}, true},
		"on another level":   {rat(), place{"overworld", 0, 56.5, 1658.5}, place{"overworld", -1, 56.5, 1657.5}, false},
		"behind a wall":      {rat(), place{"overworld", 0, 43.5, 1636.5}, place{"overworld", 0, 41.5, 1636.5}, false},
		"in a passage":       {rat(), place{"overworld", -1, 58.5, 1658.5}, place{"overworld", -1, 60.5, 1658.5}, false},
		"in a hidden room":   {rat(), place{"overworld", -1, 63.5, 1658.5}, place{"overworld", -1, 65.5, 1658.5}, true},
		"out of hidden room": {rat(), place{"overworld", -1, 62.5, 1658.5}, place{"overworld", -1, 61.5, 1660.5}, false},
	} {
		player := enterWild(t, test.at, spawnAt(test.home, test.creature))
		one := player.game.creature(0)
		before := one.at
		for range 40 {
			player.tick()
		}
		if hunts := one.creature.mood == hunting; hunts != test.hunts || (hunts && !test.creature.StandsStill) == (one.at == before) {
			t.Error(name, one.creature.mood, one.position())
		}
	}
}

func TestDoorsForCreatures(t *testing.T) {
	t.Parallel()
	for _, opens := range []bool{false, true} {
		guard := rat()
		guard.OpensDoors, guard.Notices = opens, 6
		// It sees the player through the open door, which then closes.
		player := enterWild(t, place{"overworld", 0, 48.5, 1636.5}, spawnAt(place{"overworld", 0, 43.5, 1636.5}, guard))
		one := player.game.creature(0)
		door := player.game.options.World.Level("overworld", 0).Spot(46, 1636)
		player.game.open(door)
		player.until("notices", 10, func() bool { return one.creature.mood == hunting })
		one.at.X = 43*unit + unit/2
		delete(player.game.doors, door)
		out := false
		for range 80 {
			player.tick()
			out = out || one.at.X > 47*unit
		}
		if out != opens {
			t.Error("opens doors:", opens, "came out:", out)
		}
	}
	// What is locked, closed by a lever or barred stops them all.
	guard := rat()
	guard.OpensDoors, guard.Notices = true, 6
	for _, x := range []float64{38.5, 40.5, 44.5} {
		player := enterWild(t, place{"overworld", 0, x, 1653.5}, spawnAt(place{"overworld", 0, x, 1655.5}, guard))
		one := player.game.creature(0)
		one.creature.mood, one.creature.target, one.creature.seenAt, one.creature.last = hunting, player.me(), player.game.tick, player.me().at
		for range 60 {
			if player.tick(); one.at.Tile() == (walk.TileXY{X: int64(x), Y: 1654}) {
				t.Fatal("passed at", x) // The way round the wall is free.
			}
		}
	}
}

// A creature without a way back is put back, but nobody sees that. If there is
// a way later, it goes itself.
func TestNoWayBack(t *testing.T) {
	t.Parallel()
	for _, opens := range []bool{false, true} {
		// Its place is outside, and the door of the hut is closed.
		player := enterWild(t, place{"overworld", 0, 43.5, 1637.5}, spawnAt(place{"overworld", 0, 50.5, 1636.5}, rat()))
		one := player.game.creature(0)
		one.at, one.creature.mood = walk.Position{X: 44*unit + 100, Y: 1636*unit + 500}, returning
		moved := 0
		for range 2 * lostTicks {
			before := one.at
			if player.tick(); !isWithin(before, one.at, 0.1) || one.at.X > 46*unit {
				t.Fatal("got out while somebody watched")
			}
			if before != one.at {
				moved++
			}
		}
		if one.creature.mood != returning || moved > lostTicks {
			t.Fatal(one.creature.mood, "moved in", moved)
		}
		if opens {
			door := player.game.options.World.Level("overworld", 0).Spot(46, 1636)
			player.until("goes home", againTicks+15*ticksPerSecond, func() bool {
				player.game.open(door)
				return one.creature.mood == calm
			})
			if one.jumped {
				t.Error("did not walk")
			}
			continue
		}
		one.apart = apartTicks
		player.me().putAt(place{"overworld", 0, 40.5, 1652.5})
		left := player.game.tick
		player.until("is put back", 3*lingerTicks, func() bool { return one.creature.mood == calm })
		if one.at != one.creature.den.at || one.apart != 0 || player.game.tick-left <= lingerTicks {
			t.Error(one.position(), "after", player.game.tick-left)
		}
	}
}

// A creature comes back into reach of somebody who stands still, wherever its
// last way ended.
func TestComesIntoReach(t *testing.T) {
	t.Parallel()
	for index := range 40 {
		player := enterWild(t, place{"overworld", 0, 43, 1652.5}, spawnAt(place{"overworld", 0, 40.5, 1652.5}, rat()))
		one := player.game.creature(0)
		player.until("comes", 40, func() bool { return one.moved })
		player.me().at.X += int64(index) * unit / 20 // up to two tiles on
		player.until("is there", 100, func() bool { return one.creature.inReach })
		one.at.X -= int64(index) * unit / 20
		one.apart = 0
		player.until("is there again", 100, func() bool { return one.creature.inReach && isWithin(one.at, player.me().at, reachTiles) })
	}
}

// Somebody out of reach who does not stand quite still is no reason to search
// all the time.
func TestOutOfReachIsNotSearchedForAllTheTime(t *testing.T) {
	t.Parallel()
	player := enterWild(t, place{"overworld", 0, 43.5, 1637.5}, spawnAt(place{"overworld", 0, 50.5, 1636.5}, rat()))
	one := player.game.creature(0).creature
	searches := 0
	for tick := range int64(30 * ticksPerSecond) {
		// It sees them, but the door is closed.
		one.mood, one.target, one.seenAt = hunting, player.me(), player.game.tick
		one.last = walk.Position{X: 43*unit + tick%20, Y: 1637 * unit}
		player.tick()
		searches += player.game.effort.Searches
	}
	if searches < 5 || searches > 12 {
		t.Error(searches, "searches in 30 seconds")
	}
}

// Something round in the middle of its place keeps nobody from coming home.
func TestHomeInATree(t *testing.T) {
	t.Parallel()
	tree := place{"overworld", 0, 39.5, 1640.5}
	player := enterWild(t, place{"overworld", 0, 45.5, 1645.5}, spawnAt(tree, rat()))
	one := player.game.creature(0)
	one.at.X, one.creature.mood = one.at.X+3*unit, returning
	player.until("is home", 200, func() bool { return one.creature.mood == calm })
	if one.jumped {
		t.Error("was put there")
	}
}

// One that wanders never goes where it cannot come back from.
func TestWanderersStayOnTheirLedge(t *testing.T) {
	t.Parallel()
	wasp := world.Creature{Weight: 1, Look: 9, Speed: 8, Wanders: true} // so fast that it is over the edge in one step
	player := enterWild(t, place{"overworld", 0, 49.5, 1643.5}, spawnAt(place{"overworld", 0, 52.5, 1643.5}, wasp))
	one := player.game.creature(0)
	level := player.game.options.World.Level("overworld", 0)
	left := false
	for range 6000 {
		before := one.at
		player.tick()
		if isLedge(level, before, one.at) {
			t.Fatal("went from", before, "to", one.at)
		}
		left = left || level.Cell(one.at.Tile().X, one.at.Tile().Y).Height == 0
	}
	if !left {
		t.Error("never went down the slope")
	}
}

// Whatever would show a passage or a hidden room is solid for creatures.
func TestCreatureGround(t *testing.T) {
	t.Parallel()
	game := newWild(t, spawnAt(place{"overworld", -1, 57.5, 1657.5}, rat()), spawnAt(place{"overworld", -1, 63.5, 1658.5}, rat()))
	passages, rooms := 0, 0
	for _, dens := range game.dens {
		for _, den := range dens {
			ground := den.ground(game)
			for y := int64(1656); y < 1663; y++ {
				for x := int64(54); x < 68; x++ {
					cell, tile := ground.level.Cell(x, y), ground.WalkTile(x, y)
					if cell.Opaque && !cell.Solid {
						passages++
					}
					if cell.Hidden {
						rooms++
					}
					if !tile.Solid && (cell.Opaque || cell.Hidden != den.inRoom) {
						t.Errorf("%d,%d is free: %+v", x, y, cell)
					}
				}
			}
		}
	}
	if passages == 0 || rooms == 0 {
		t.Error(passages, rooms)
	}
}

// Those in sight do not wait for others, or waiting would show that there are some.
func TestSearchesOfThoseInSightComeFirst(t *testing.T) {
	t.Parallel()
	player := enterWild(t, place{"overworld", 0, 40.5, 1645.5}, slices.Repeat([]world.Spawn{spawnAt(place{"overworld", 0, 43.5, 1645.5}, rat())}, 60)...)
	game := player.game
	for number := range 60 {
		one := game.creature(number).creature
		one.way, one.watched = way{isSet: true, goal: walk.Position{X: 43 * unit, Y: 1636 * unit}, left: math.MaxInt64, wanted: 1}, 0
	}
	seen := game.creature(59).creature
	seen.way.wanted, seen.watched = game.tick, game.tick
	game.effort = Effort{}
	if game.search(); game.effort.Waited == 0 || seen.way.searched != game.tick || game.creature(0).creature.way.searched != game.tick {
		t.Errorf("%+v %+v", game.effort, seen.way)
	}
}

// Creatures never stand in a wall, a passage or on the other side of the border
// of a hidden room, wherever players lead them, and wander no further than
// they may. No player is sent anything wrong either.
func TestCreaturesStayWhereTheyMay(t *testing.T) {
	t.Parallel()
	wasp := world.Creature{Weight: 1, Look: 9, Level: 1, Speed: 1.6, Wanders: true, WanderX: 4, WanderY: 2}
	random := rand.New(rand.NewPCG(5, 5))
	var spawns []world.Spawn
	starts := []place{{"overworld", 0, 40.5, 1652.5}, {"overworld", 0, 50.5, 1645.5}, {"overworld", 0, 43.5, 1636.5}, {"overworld", 0, 47.5, 1636.5},
		{"overworld", -1, 57.5, 1657.5}, {"overworld", -1, 63.5, 1658.5}, {"overworld", -1, 61.5, 1660.5}, {"hall", 0, 35.5, 1635.5}, {"overworld", 0, 38.5, 1656.5}}
	for index := range 45 {
		kind := rat()
		kind.OpensDoors, kind.Notices = index%2 == 0, 6
		if index%5 == 0 {
			kind = wasp
		}
		spawns = append(spawns, spawnAt(starts[index%len(starts)], kind))
	}
	game := newWild(t, spawns...)
	const people = 12
	visits, all, ways := make([]*Visit, people), make([]*watched, people), make([]Direction, people)
	for index := range visits {
		visits[index], all[index] = game.enter(session.Character(index+1), 1), &watched{TB: t}
	}
	game.Tick()
	for index := range visits {
		one := game.find(session.Character(index + 1))
		one.putAt(starts[index%len(starts)])
		one.view.arrives = true
	}
	hunted, saw := 0, 0
	found := make([]int, people)
	before := make(map[*character]walk.Position)
	for tick := range uint32(6000) {
		for index, visit := range visits {
			if random.IntN(15) == 0 {
				ways[index] = Direction{int8(random.IntN(255) - 127), int8(random.IntN(255) - 127)}
				if random.IntN(3) == 0 {
					ways[index] = Direction{}
				}
			}
			visit.Steps(tick+1, []Direction{ways[index]})
			found[index] = len(game.find(session.Character(index + 1)).found)
		}
		game.Tick()
		slept := before
		before = make(map[*character]walk.Position)
		for _, den := range game.awake {
			one := den.who
			if one == nil {
				continue
			}
			at := one.at.Tile()
			cell := game.options.World.Level(one.plane, one.level).Cell(at.X, at.Y)
			if cell.Solid || cell.Opaque || !cell.Ground || cell.Hidden != den.inRoom {
				t.Fatalf("%v is in %+v", one.position(), cell)
			}
			if spot := game.options.World.Level(one.plane, one.level).Spot(at.X, at.Y); spot != nil && spot.Barred {
				t.Fatal(one.position(), "is barred")
			}
			if last, known := slept[one]; known && !one.jumped && !isWithin(last, one.at, chaseTimes*one.creature.kind.Speed/ticksPerSecond+apartStep+0.01) {
				t.Fatal(one.position(), "came too fast from", last)
			}
			before[one] = one.at
			if !isWithin(one.at, den.at, giveUpTiles+1) {
				t.Fatal(one.position(), "is too far away")
			}
			if one.creature.kind.Wanders {
				if x, y := one.at.X-den.at.X, one.at.Y-den.at.Y; max(x, -x) > 5*unit || max(y, -y) > 3*unit {
					t.Fatal(one.position(), "wandered too far")
				}
			} else if one.creature.mood == hunting {
				hunted++
			}
		}
		if game.effort.Places > tickPlaces+leastPlaces {
			t.Fatalf("%+v", game.effort)
		}
		for index, visit := range visits {
			updates, err := visit.Take()
			if err != nil {
				t.Fatal(err)
			}
			all[index].hear(updates)
			me := game.find(session.Character(index + 1))
			for _, known := range me.view.others {
				if told := all[index].known[known.newest.ID]; known.seen == game.tick {
					if saw++; !maySee(game, me, known.character) || told.Position != known.character.as(0).Position || all[index].looks[known.newest.ID] != known.character.look {
						t.Fatalf("told %+v of %v", told, known.character.position())
					}
				}
			}
			for _, other := range game.everybody {
				if len(me.found) != found[index] {
					break // They found a room after looking around.
				}
				if other != me && maySee(game, me, other) && !slices.ContainsFunc(me.view.others, func(known known) bool { return known.character == other }) {
					t.Fatal("not told of", other.position())
				}
			}
		}
	}
	if hunted < 1000 || saw < 10_000 {
		t.Fatal("too little happened:", hunted, saw)
	}
}

type known = other

// Whatever creatures do out of sight, a player is told exactly the same, at
// the same moment and with the same numbers.
func TestNothingShowsCreaturesOutOfSight(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ viewer, bait, hidden place }{
		"in the hut":       {place{"overworld", 0, 40.5, 1640.5}, place{"overworld", 0, 44.5, 1635.5}, place{"overworld", 0, 43.5, 1637.5}},
		"below":            {place{"overworld", 0, 56.5, 1658.5}, place{"overworld", -1, 55.5, 1657.5}, place{"overworld", -1, 57.5, 1658.5}},
		"in a hidden room": {place{"overworld", -1, 57.5, 1658.5}, place{"overworld", -1, 65.5, 1658.5}, place{"overworld", -1, 63.5, 1658.5}},
		"at its corner":    {place{"overworld", -1, 59.5, 1661.5}, place{"overworld", -1, 65.5, 1657.5}, place{"overworld", -1, 63.5, 1659.5}},
	} {
		tell := func(others int, swap bool) []Update {
			// The one in sight comes after those that are not, and sometimes before.
			seen := spawnAt(place{test.viewer.plane, test.viewer.level, test.viewer.x + 2, test.viewer.y}, rat())
			var spawns []world.Spawn
			for range others {
				kind := rat()
				kind.OpensDoors = false
				spawns = append(spawns, spawnAt(test.hidden, kind))
			}
			own := len(spawns)
			if spawns = append(spawns, seen); swap {
				own, spawns = 0, slices.Concat(spawns[others:], spawns[:others])
			}
			game := newWild(t, spawns...)
			// Its chance is its own, so it gets the same as without the others.
			for _, dens := range game.dens {
				for _, den := range dens {
					if den.number == own {
						den.random, den.due = rand.New(rand.NewPCG(8, 9)), 3
					}
				}
			}
			visit := game.enter(1, 1)
			game.enter(2, 2) // Who is with the others, and nobody sees either.
			game.later(func() {
				game.find(1).putAt(test.viewer)
				game.find(2).putAt(test.bait)
			})
			var told []Update
			busy := 0
			for tick := range uint32(400) {
				visit.Steps(tick+1, []Direction{{0, int8(30 - tick/10%2*60)}})
				game.Tick()
				busy += game.effort.Hunting
				updates, err := visit.Take()
				if err != nil {
					t.Fatal(name, err)
				}
				told = append(told, updates...)
			}
			if others > 0 && busy < 400 {
				t.Error(name, "nobody hunts out of sight")
			}
			return told
		}
		without := tell(0, false)
		if !slices.ContainsFunc(without, func(update Update) bool { return len(update.Moved) > 0 }) {
			t.Error(name, "the one in sight does nothing")
		}
		for _, swap := range []bool{false, true} {
			with := tell(60, swap)
			for index := range max(len(with), len(without)) {
				if index >= len(with) || index >= len(without) || !reflect.DeepEqual(with[index], without[index]) {
					t.Errorf("%s: update %d differs: %s, not %s", name, index, show(with, index), show(without, index))
					break
				}
			}
		}
	}
}

// The same seed and the same steps give the same world.
func TestCreaturesRepeat(t *testing.T) {
	t.Parallel()
	play := func(seed uint64) string {
		wasp := rat()
		wasp.Wanders, wasp.Notices = true, 0
		both := spawnAt(place{"overworld", 0, 41.5, 1645.5}, wasp)
		both.Creatures, both.Every, both.OneIn, both.FirstIsCertain = append(both.Creatures, rat()), 10*TickTime, 3, false
		spawns := []world.Spawn{both, both, spawnAt(place{"overworld", 0, 44.5, 1652.5}, rat()), spawnAt(place{"overworld", 0, 48.5, 1648.5}, wasp)}
		game := newGame(t)
		game.options.Seed = [2]uint64{seed, 2}
		game.populate(spawns)
		steps := rand.New(rand.NewPCG(3, 3))
		visits := []*Visit{game.enter(1, 1), game.enter(2, 1)}
		text := ""
		for tick := range uint32(800) {
			for _, visit := range visits {
				visit.Steps(tick+1, []Direction{{int8(steps.IntN(255) - 127), int8(steps.IntN(255) - 127)}})
			}
			game.Tick()
			for _, visit := range visits {
				updates, _ := visit.Take()
				said, err := json.Marshal(updates)
				if err != nil {
					t.Fatal(err)
				}
				text += string(said)
			}
			for _, one := range game.everybody {
				text += fmt.Sprint(one.at, one.facing)
			}
		}
		return text
	}
	first := play(1)
	if again := play(1); again != first {
		t.Error("the same input gives something else")
	}
	if play(2) == first {
		t.Error("chance does nothing")
	}
}

// Creatures sleep where nobody is near. They are awake and at their place in
// the very tick in which somebody arrives, and stay so.
func TestSleep(t *testing.T) {
	t.Parallel()
	home := place{"overworld", 0, 40.5, 1652.5}
	player := enterWild(t, place{"hall", 0, 36.5, 1635.5}, spawnAt(home, rat()), spawnAt(place{"overworld", 0, 41.5, 1652.5}, rat()))
	for range 2 * restTicks {
		player.tick()
	}
	if len(player.game.awake) != 0 || len(player.game.everybody) != 1 {
		t.Fatal("awake with nobody there:", len(player.game.awake))
	}
	me := player.me()
	me.putAt(place{"overworld", 0, 42.8, 1652.5})
	me.view.arrives = true
	if player.tick(); len(player.seen[0].Sight.Others) != 2 || player.game.effort.Awake != 2 {
		t.Fatalf("%+v", player.seen[0].Sight)
	}
	one := player.game.creature(0)
	player.until("comes", 40, func() bool { return one.moved })
	for range 10 {
		player.tick()
	}
	// Just far enough to be out of the next area as well, or not.
	me.putAt(place{"overworld", 0, 95.5, 1652.5})
	for range giveUpTicks / 2 {
		player.tick()
	}
	if !one.creature.den.isAwake || one.creature.mood != hunting {
		t.Fatal("asleep though somebody is in the next area")
	}
	one.apart = apartTicks // as if it had been pushed for long
	me.putAt(place{"overworld", 0, 96.5, 1652.5})
	for range restTicks {
		player.tick()
	}
	if len(player.game.awake) != 0 || one.at != one.creature.den.at || one.creature.mood != calm || one.apart != 0 {
		t.Fatal("not asleep at its place")
	}
}

// Many creatures that come to one player spread out, and leave the
// player alone where they stand.
func TestACrowdOfCreatures(t *testing.T) {
	t.Parallel()
	for _, many := range []int{12, 24} {
		crowdOfCreatures(t, many)
	}
}

func crowdOfCreatures(t *testing.T, many int) {
	t.Helper()
	home := place{"overworld", 0, 40.5, 1652.5}
	player := enterWild(t, place{"overworld", 0, 42.5, 1652.5}, slices.Repeat([]world.Spawn{spawnAt(home, rat())}, many)...)
	at := player.me().at
	for range 10 * ticksPerSecond {
		if player.tick(); player.me().at != at {
			t.Fatal("the player was pushed")
		}
	}
	close := 0
	for one := range many {
		if away := tilesApart(player.game.creature(one), player.me()); away > reachTiles+apart+0.1 {
			t.Error("a creature is", away, "tiles away")
		}
		for two := range one {
			if tilesApart(player.game.creature(one), player.game.creature(two)) < 0.2 {
				close++
			}
		}
	}
	if close > 10 {
		t.Error(close, "pairs stand on one spot")
	}
	for range 60 {
		if player.tick(); len(player.seen) != 0 {
			t.Fatalf("no rest of %d: %+v", many, player.seen[0].Sight)
		}
	}
}

// Those who lose their creature by a mistake in the server get a new one after
// the time that the world says.
func TestANewCreatureAppears(t *testing.T) {
	t.Parallel()
	usesNil(t)
	spawn := spawnAt(place{"overworld", 0, 40.5, 1652.5}, rat())
	spawn.Every = 10 * TickTime
	spawn.Creatures = append(spawn.Creatures, world.Creature{Weight: 3, Look: 8, Speed: 0.1})
	player := enterWild(t, place{"overworld", 0, 46.5, 1652.5}, spawn)
	mistakes, looks := 0, make(map[uint16]int)
	player.game.options.Panicked = func() { mistakes++ }
	for range 400 {
		player.until("appears", 11, func() bool { return player.game.creature(0) != nil })
		one := player.game.creature(0)
		looks[one.look]++
		one.creature.den = nil
		player.tick()
		if !one.broken {
			t.Fatal("nothing happened")
		}
		one.creature.den = nil
		player.tick()
		if player.game.creature(0) != nil {
			t.Fatal("back at once")
		}
	}
	if mistakes != 400 || looks[7] < 70 || looks[7] > 130 || looks[7]+looks[8] != 400 {
		t.Error(mistakes, looks)
	}
}

func TestWaiting(t *testing.T) {
	t.Parallel()
	spawn := world.Spawn{Every: 20 * time.Second, OneIn: 8}
	den := &den{spawn: &spawn, random: rand.New(rand.NewPCG(1, 1))}
	sum := 0
	for range 4000 {
		if den.wait(100); (den.due-100)%400 != 0 {
			t.Fatal(den.due)
		}
		sum += int(den.due-100) / 400
	}
	if average := float64(sum) / 4000; average < 6.6 || average > 7.4 {
		t.Error("fails", average, "times before it succeeds")
	}
	spawn.OneIn = 1 << 40
	if den.wait(100); den.due < 1<<20 { // and at once
		t.Error(den.due)
	}
}

// Many who want a way share what a tick may cost, and everybody gets one.
func TestSearchesShareATick(t *testing.T) {
	t.Parallel()
	far := rat()
	far.Notices = 6
	// The goal is in the hut, so that each search looks at the whole field.
	player := enterWild(t, place{"overworld", 0, 40.5, 1645.5}, slices.Repeat([]world.Spawn{spawnAt(place{"overworld", 0, 45.5, 1645.5}, far)}, 30)...)
	for number := range 30 {
		one := player.game.creature(number)
		one.calmDown()
		one.creature.mood, one.creature.target, one.creature.seenAt = hunting, player.me(), player.game.tick
		one.creature.last = walk.Position{X: 43 * unit, Y: 1636 * unit}
		one.creature.way.searched = 0
	}
	player.me().putAt(place{"overworld", 0, 58.5, 1640.5})
	player.me().inWall = true
	waited, searched := 0, make(map[int]bool)
	for range 60 {
		player.tick()
		if player.game.effort.Places > tickPlaces {
			t.Fatalf("%+v", player.game.effort)
		}
		waited += player.game.effort.Waited
		for number := range 30 {
			if player.game.creature(number).creature.way.searched != 0 {
				searched[number] = true
			}
		}
	}
	if waited == 0 || len(searched) != 30 {
		t.Error(waited, "waited,", len(searched), "searched")
	}
}
