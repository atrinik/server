package game

import (
	"cmp"
	"context"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/weather"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/nav"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

const (
	// noticeTicks is how often a calm creature looks for players, and
	// turnTicks how often one that stands turns to its target.
	noticeTicks = ticksPerSecond / 5
	turnTicks   = ticksPerSecond / 4
	// restTicks is how often it is checked whether a creature may sleep.
	restTicks = ticksPerSecond

	// A creature stops this close to its target, and goes on once the target
	// is out of reach.
	closeTiles = 1.0
	reachTiles = 1.5

	// chaseTimes is how much faster a creature is after somebody. In Classic it
	// is 2. Here nobody shoots it without a risk.
	chaseTimes = 4

	// A creature gives up when its target was out of sight for so long, or
	// when it is this far from its place.
	giveUpTicks = 5 * ticksPerSecond
	giveUpTiles = 20
	// lostTicks is how long a creature looks for a way back. After that it is
	// put back as soon as nobody sees it.
	lostTicks = 5 * ticksPerSecond

	// wanderTiles is how far a creature wanders from its place if the world
	// names no limit.
	wanderTiles = 10

	// A search for a way looks at so many places at most, and all those of a
	// tick together at so many. One that finds its way at once still costs
	// something.
	searchPlaces = 4_000
	tickPlaces   = 2 * searchPlaces
	leastPlaces  = 100
	// searchTicks is the time from one search of a creature to its next.
	searchTicks = ticksPerSecond / 2
	// againTicks is after how long a creature that got as near as it can looks
	// again whether there is a way now.
	againTicks = 5 * ticksPerSecond
	// heldTicks is after how many ticks without getting on a way is no good.
	heldTicks = 5
)

// never is a tick that does not come.
const never = math.MaxUint32

// den is a place where creatures appear, with the one that is there.
type den struct {
	number int
	spawn  *world.Spawn
	at     walk.Position
	inRoom bool // is in a hidden room
	// random is the den's own, so that nothing a creature does depends on how
	// many others there are.
	random *rand.Rand
	// due is the tick in which the next creature appears, if there is none.
	due uint32
	// isCertain: nothing was here yet, and the first try succeeds.
	isCertain bool

	isAwake bool
	who     *character
}

type mood uint8

const (
	calm mood = iota
	hunting
	returning
)

// creature is what only creatures have.
type creature struct {
	den  *den
	kind *world.Creature
	// calm and fast move it when it is calm and when it is after somebody,
	// near for the last bit to them.
	calm, fast, near *gait
	// snow is how many steps deep snow makes it slower.
	snow int

	mood   mood
	target *character
	// last is where the target was when it was last seen, in the tick seenAt.
	last    walk.Position
	seenAt  uint32
	inReach bool

	way way
	// lost counts ticks without a way back.
	lost int
	// wandering: steps are left in a direction, and then a rest until a tick.
	steps  int
	dx, dy int32
	until  uint32

	// shares are what others have done to it, and loot what it has. noWay counts
	// the ticks since it was hurt and could not get nearer to whom it is after.
	shares []share
	loot   []items.Found
	finds  []*story.Find
	// listens is the last tick in which it stays because somebody talks to it, or
	// because it casts for them.
	listens uint32
	// silentUntil is the tick from which others hear again what it says aloud.
	silentUntil uint32
	noWay       int

	// watched is the last tick in which a player saw it.
	watched uint32
}

// gait is how creatures of one speed move.
type gait struct {
	walker walk.Walker
	finder *nav.Finder
	step   float64 // in tiles
}

// way is a creature's way to a goal.
type way struct {
	isSet  bool // there is a goal
	goal   walk.Position
	points []walk.Position
	next   int
	held   int // ticks without getting on
	// left is how far from the goal the way ends, squared. hasMore: a longer
	// search might get nearer.
	left    int64
	hasMore bool
	isWhole bool // it leads to the goal

	searched uint32 // the tick of the last search
	wanted   uint32 // since when the next one is wanted, or 0
}

// Effort is how much creatures had to do in a tick.
type Effort struct {
	// Awake are all creatures that do not sleep, and Hunting those of them
	// that are after somebody.
	Awake, Hunting int
	// Searches looked at Places. Waited are those left for the next tick.
	Searches, Places, Waited int
	// Paths is the time for the searches.
	Paths time.Duration
}

// populate prepares the places where creatures appear. All of them sleep.
func (game *Game) populate(spawns []world.Spawn) {
	seeds := rand.New(rand.NewPCG(game.options.Seed[0], game.options.Seed[1]))
	for index := range spawns {
		spawn := &spawns[index]
		one := &den{number: index, spawn: spawn, at: walk.Position{X: int64(spawn.At.X), Y: int64(spawn.At.Y)},
			random: rand.New(rand.NewPCG(seeds.Uint64(), seeds.Uint64()))}
		x, y := spawn.At.Tile()
		one.inRoom = game.options.World.Level(spawn.At.Plane, spawn.At.Level).Cell(x, y).Hidden
		ground := one.ground(game)
		tile := ground.WalkTile(x, y)
		if tile.Solid || spawn.Every <= 0 {
			continue // Nobody can stand there, or nothing makes them appear.
		}
		one.at.Z = tile.Height
		// The first try comes at any moment.
		one.due = uint32(one.random.Int64N(int64(spawn.Every/TickTime) + 1))
		if !spawn.FirstIsCertain {
			one.wait(one.due)
		} else if one.isCertain = true; slices.ContainsFunc(spawn.Creatures, func(kind world.Creature) bool { return kind.Talk != "" }) {
			one.due = 0 // A new player may need them right after the server started.
		}
		at := area{spawn.At.Plane, x >> 5, y >> 5}
		game.dens[at] = append(game.dens[at], one)
	}
}

// wait finds out which try succeeds, the first of which is in a tick.
func (den *den) wait(first uint32) {
	due, every := float64(first), max(float64(den.spawn.Every/TickTime), 1)
	if den.spawn.OneIn > 1 {
		// How often it fails before, without trying each time.
		due += every * math.Floor(math.Log(1-den.random.Float64())/math.Log1p(-1/float64(den.spawn.OneIn)))
	}
	den.due = uint32(min(due, never))
}

// appear lets a new creature be there, one of those whose hours it is. If there is
// none, the den waits.
func (game *Game) appear(den *den) bool {
	all, now := 0, weather.Moment(0)
	if game.options.Sky != nil {
		now = game.options.Sky.Now()
	}
	for index := range den.spawn.Creatures {
		if kind := &den.spawn.Creatures[index]; game.isOut(den, kind, now) {
			all += kind.Weight
		}
	}
	if all == 0 {
		game.waitForHours(den, game.tick)
		return false
	}
	rolled := den.random.IntN(all)
	var kind *world.Creature
	for index := range den.spawn.Creatures {
		if one := &den.spawn.Creatures[index]; game.isOut(den, one, now) {
			if kind, rolled = one, rolled-one.Weight; rolled < 0 {
				break
			}
		}
	}
	den.isCertain = false
	den.who = &character{plane: den.spawn.At.Plane, level: den.spawn.At.Level, at: den.at, facing: facingSouth, look: kind.Look,
		idle: 2 * stoppedTicks, creature: &creature{den: den, kind: kind}}
	den.who.takeSeat(game.tick, 0)
	game.setGaits(den.who.creature)
	game.arm(den.who)
	return true
}

// gaitOf returns how to move at so many tiles a second. Whoever is slower or
// faster than the path finder allows goes as slowly or fast as it does.
func (game *Game) gaitOf(speed float64) *gait {
	step := min(max(speed/ticksPerSecond, nav.MinSpeed), nav.MaxSpeed)
	if known := game.gaits[step]; known != nil {
		return known
	}
	body := walk.Body{Radius: BodyRadius, Speed: step, MaxClimb: MaximumStep}
	walker, err := walk.New(body)
	if err != nil {
		panic(err) // The speed is within the bounds.
	}
	finder, err := nav.New(body)
	if err != nil {
		panic(err)
	}
	made := &gait{walker: walker, finder: finder, step: step}
	game.gaits[step] = made
	return made
}

// creatureGround is the ground for creatures. A secret passage is as solid as
// any other wall, and so is the border of a hidden room, or a creature would
// show where they are.
type creatureGround struct {
	ground
	inRoom bool
	// opensDoors takes closed doors that the creature can open as open.
	opensDoors bool
}

func (den *den) ground(game *Game) creatureGround {
	return creatureGround{ground: ground{game: game, level: game.options.World.Level(den.spawn.At.Plane, den.spawn.At.Level)}, inRoom: den.inRoom}
}

func (ground *creatureGround) WalkTile(x, y int64) walk.Tile {
	tile := ground.ground.WalkTile(x, y)
	cell := ground.cells.Cell(ground.level, x, y)
	if ground.opensDoors && cell.Spot && !cell.Solid && canOpen(ground.level.Spot(x, y)) {
		tile.Solid = !cell.Ground
	}
	// By the rules of the world, every passage blocks sight.
	tile.Solid = tile.Solid || cell.Opaque || cell.Hidden != ground.inRoom
	return tile
}

// canOpen says whether a door opens for creatures that open doors.
func canOpen(spot *world.Spot) bool {
	return spot.Door == world.Touched && !spot.Barred && !spot.Secret
}

// wake wakes all creatures around players who have come to another area. It
// happens before anybody is told anything, so nobody sees one asleep.
func (game *Game) wake() {
	for _, player := range game.characters {
		at := areaOf(player)
		if at == player.wakes {
			continue
		}
		player.wakes = at
		for y := at.y - 1; y <= at.y+1; y++ {
			for x := at.x - 1; x <= at.x+1; x++ {
				for _, den := range game.dens[area{at.plane, x, y}] {
					if !den.isAwake {
						den.isAwake = true
						index, _ := slices.BinarySearchFunc(game.awake, den.number, byNumber)
						game.awake = slices.Insert(game.awake, index, den)
					}
				}
			}
		}
	}
}

func byNumber(den *den, number int) int { return cmp.Compare(den.number, number) }

// hasCompany says whether a player is in the area around a position, or in
// the next ones. Whoever is not is more than 32 tiles away.
func (game *Game) hasCompany(plane string, at walk.Position) bool {
	tile := at.Tile()
	for y := tile.Y>>5 - 1; y <= tile.Y>>5+1; y++ {
		for x := tile.X>>5 - 1; x <= tile.X>>5+1; x++ {
			// Players come before all creatures.
			if there := game.areas[area{plane, x, y}]; len(there) > 0 && there[0].creature == nil {
				return true
			}
		}
	}
	return false
}

// live lets all creatures that are awake do something. Their order is always
// the same, whoever woke first.
func (game *Game) live() {
	game.effort = Effort{}
	game.wake()
	game.awake = slices.DeleteFunc(game.awake, func(den *den) bool {
		if den.who != nil && den.who.broken {
			den.who = nil
			den.wait(game.tick + max(uint32(den.spawn.Every/TickTime), 1))
		}
		if int(game.tick%restTicks) != den.number%restTicks || game.hasCompany(den.spawn.At.Plane, den.at) ||
			den.who != nil && game.hasCompany(den.who.plane, den.who.at) {
			return false
		}
		// Who sleeps is at its place and has forgotten everybody.
		den.isAwake = false
		if den.who != nil {
			den.who.calmDown()
			den.who.recover()
			den.who.at, den.who.apart = den.at, 0
			den.who.takeSeat(game.tick, 0)
		}
		return true
	})
	for _, den := range game.awake {
		if den.who == nil {
			game.skipHours(den)
			if game.tick < den.due || !game.appear(den) {
				continue
			}
		} else if game.goesHome(den) {
			continue
		} else {
			game.contain(den.who, game.act)
		}
		game.effort.Awake++
		if den.who.creature.mood == hunting {
			game.effort.Hunting++
		}
	}
	game.search()
}

func (one *character) calmDown() {
	creature := one.creature
	creature.mood, creature.target, creature.inReach, creature.lost, creature.steps = calm, nil, false, 0, 0
	creature.way = way{searched: creature.way.searched}
}

// act is what a creature does in a tick.
func (game *Game) act(one *character) {
	one.moved, one.jumped = false, false
	one.idle++
	creature := one.creature
	game.trudge(one)
	if creature.mood == calm && creature.kind.Notices > 0 && int(game.tick%noticeTicks) == creature.den.number%noticeTicks {
		if two := game.notice(one); two != nil {
			one.calmDown()
			creature.mood, creature.target = hunting, two
		}
	}
	if creature.mood != calm {
		one.standUp()
	}
	if creature.mood == hunting {
		game.hunt(one)
	}
	switch creature.mood {
	case calm:
		if creature.kind.Sits {
			one.takeSeat(game.tick, sitDownTicks)
			return
		}
		game.wander(one)
	case returning:
		game.goBack(one)
	}
}

// stand says that a creature stands on purpose, as a step without a direction
// does for a player.
func (one *character) stand() { one.idle = max(one.idle, stoppedTicks) }

// notice returns the nearest player whom a creature notices.
func (game *Game) notice(one *character) *character {
	at := areaOf(one)
	var found *character
	reach := int64(min(one.creature.kind.Notices, sightTiles)) * walk.UnitsPerTile
	nearest := reach*reach + 1
	for y := at.y - 1; y <= at.y+1; y++ {
		for x := at.x - 1; x <= at.x+1; x++ {
			for _, two := range game.areas[area{at.plane, x, y}] {
				if two.creature != nil {
					break // Players come first.
				}
				if away := squared(one.at, two.at); away < nearest && game.sees(one, two) {
					found, nearest = two, away
				}
			}
		}
	}
	return found
}

// squared is the square of the distance.
func squared(one, two walk.Position) int64 {
	x, y := one.X-two.X, one.Y-two.Y
	return x*x + y*y
}

func isWithin(one, two walk.Position, tiles float64) bool {
	reach := tiles * walk.UnitsPerTile
	return float64(squared(one, two)) <= reach*reach
}

// sees says whether a creature sees a player, on its own level. It knows
// nothing of who is in a secret passage or on the other side of the border of
// a hidden room, because what it does would tell others.
func (game *Game) sees(one, two *character) bool {
	if two.hasLeft || two.broken || two.inWall || two.inRoom != one.creature.den.inRoom || two.level != one.level || two.plane != one.plane ||
		!game.isInSight(one, two.level, two.at) {
		return false
	}
	return game.gridOf(one.plane).isFree(one.level, one.at, two.level, two.at)
}

// hunt follows the target. Once that is out of sight, a creature goes to where
// it saw it last, and knows no more.
func (game *Game) hunt(one *character) {
	creature := one.creature
	isSeen := game.sees(one, creature.target)
	if isSeen {
		creature.last, creature.seenAt = creature.target.at, game.tick
	}
	if game.tick-creature.seenAt >= giveUpTicks || !isWithin(one.at, creature.den.at, giveUpTiles) {
		one.giveUp()
		return
	}
	if creature.noWay >= noWayTicks {
		one.giveUp()
		return
	}
	reach := closeTiles
	if creature.inReach {
		reach = reachTiles
		if one.apart > 0 {
			reach += apart // Others need the room, so there is no rest if it comes back.
		}
	}
	creature.inReach = isSeen && isWithin(one.at, creature.last, reach)
	if creature.inReach || len(creature.shares) == 0 || game.canStrike(one, creature.target) {
		creature.noWay = 0
	} else {
		creature.noWay++
	}
	if creature.inReach || creature.kind.StandsStill {
		creature.way.forget()
		one.stand()
		if isSeen && int(game.tick%turnTicks) == creature.den.number%turnTicks {
			one.turnTo(creature.last)
		}
		return
	}
	gait, before := creature.fast, one.at
	if isSeen && isWithin(one.at, creature.last, closeTiles+gait.step) {
		gait = creature.near // so that it does not end up too near
	}
	if game.follow(one, gait, creature.last); one.at != before {
		creature.noWay = 0
	}
}

// turnTo turns somebody who stands, but not for every little step of who is
// beside it.
func (one *character) turnTo(at walk.Position) {
	x, y := at.X-one.at.X, at.Y-one.at.Y
	longest := max(x, -x, y, -y)
	if longest == 0 {
		return
	}
	to := facing(int8(x*127/longest), int8(y*127/longest))
	if turn := int8(to - one.facing); turn >= 16 || turn <= -16 {
		one.facing = to
	}
}

// goBack leads a creature back to its place. Where there is no way, because it
// came down a ledge or a door has closed, it is put there once nobody sees it.
func (game *Game) goBack(one *character) {
	creature := one.creature
	way := &creature.way
	// Where something round stands in its place, it cannot get any nearer.
	isNear := way.isSet && way.wanted == 0 && way.next >= len(way.points) && !way.hasMore && isWithin(one.at, creature.den.at, 1)
	if creature.kind.StandsStill || isNear || isWithin(one.at, creature.den.at, max(creature.calm.step, 0.1)) {
		one.calmDown()
		one.stand()
		return
	}
	if creature.lost >= lostTicks && !game.isWatched(creature) {
		one.calmDown()
		one.at, one.jumped, one.apart = creature.den.at, true, 0
		return
	}
	before := one.at
	game.follow(one, creature.calm, creature.den.at)
	if one.at == before {
		creature.lost++
	}
}

// isWatched says whether a player sees the creature, or did so recently that
// their browser may still show it.
func (game *Game) isWatched(creature *creature) bool {
	return creature.watched != 0 && game.tick-creature.watched <= lingerTicks+1
}

// wander takes a few steps straight ahead from time to time.
func (game *Game) wander(one *character) {
	creature := one.creature
	kind, random := creature.kind, creature.den.random
	if !kind.Wanders || kind.StandsStill {
		return
	}
	if game.tick <= creature.listens {
		one.stand()
		creature.steps = 0
		return
	}
	if creature.steps == 0 {
		if one.stand(); game.tick < creature.until {
			return
		}
		creature.until = game.tick + uint32(2*ticksPerSecond+random.IntN(6*ticksPerSecond))
		creature.dx, creature.dy = int32(random.IntN(255)-127), int32(random.IntN(255)-127)
		if kind.WanderX == 0 && kind.WanderY != 0 {
			creature.dx = 0
		}
		if kind.WanderY == 0 && kind.WanderX != 0 {
			creature.dy = 0
		}
		creature.steps = int((1 + 2*random.Float64()) / creature.calm.step)
	}
	creature.steps--
	ground := creature.den.ground(game)
	after, touched := creature.calm.walker.Step(&ground, one.at, creature.dx, creature.dy)
	if len(touched) > 0 || creature.isTooFar(one.at, after) || isLedge(ground.level, one.at, after) {
		creature.steps = 0
		return
	}
	one.moveTo(after, creature.dx, creature.dy)
}

// isTooFar says whether a step leads out of where a creature wanders. One that
// is outside may come nearer.
func (creature *creature) isTooFar(before, after walk.Position) bool {
	home, limitX, limitY := creature.den.at, creature.kind.WanderX, creature.kind.WanderY
	if limitX == 0 && limitY == 0 {
		limitX, limitY = wanderTiles, wanderTiles
	}
	away := func(before, after, home int64, limit int) bool {
		now := max(after-home, home-after)
		return now > int64(limit)*walk.UnitsPerTile && now > max(before-home, home-before)
	}
	return away(before.X, after.X, home.X, min(limitX, giveUpTiles/2)) || away(before.Y, after.Y, home.Y, min(limitY, giveUpTiles/2))
}

// isLedge says whether a step leads to ground from which there is no step back.
func isLedge(level *world.Level, before, after walk.Position) bool {
	from, to := before.Tile(), after.Tile()
	return from != to && abs(level.Cell(to.X, to.Y).Height-level.Cell(from.X, from.Y).Height) > MaximumStep
}

func (one *character) moveTo(after walk.Position, dx, dy int32) {
	if dx != 0 || dy != 0 {
		one.facing = facing(int8(dx), int8(dy))
	}
	if after.X != one.at.X || after.Y != one.at.Y {
		one.moved, one.idle, one.apart = true, 0, 0
	}
	one.at = after
}

func (way *way) forget() { *way = wayAfter(way) }

// wayAfter is the empty way after another one.
func wayAfter(last *way) way { return way{searched: last.searched} }

// follow makes one step on the way to a goal, and asks for a search if it needs
// one.
func (game *Game) follow(one *character, gait *gait, goal walk.Position) {
	way := &one.creature.way
	isAtEnd := way.next >= len(way.points)
	if !way.isSet || !isWithin(way.goal, goal, 1) ||
		isAtEnd && (way.isWhole && way.goal != goal || game.tick-way.searched >= againTicks) {
		// The old way is still about right until the new one is found. At its
		// end every little step of the goal counts, if it led there. If not, a
		// door may have opened since.
		way.isSet, way.goal, way.left, way.hasMore, way.held = true, goal, math.MaxInt64, true, 0
		way.want(game.tick)
	}
	if way.next >= len(way.points) {
		if way.hasMore {
			way.want(game.tick)
		}
		return
	}
	creature := one.creature
	dx, dy, next := gait.finder.Steer(way.points, way.next, one.at)
	way.next = next
	if dx == 0 && dy == 0 {
		return
	}
	ground := creature.den.ground(game)
	after, touched := gait.walker.Step(&ground, one.at, dx, dy)
	if creature.kind.OpensDoors {
		for _, tile := range touched {
			if spot := ground.level.Spot(tile.X, tile.Y); spot != nil && canOpen(spot) {
				game.open(spot)
			}
		}
	}
	if way.held++; !isWithin(one.at, after, gait.step/8) {
		way.held = 0
	}
	one.moveTo(after, dx, dy)
	if way.held >= heldTicks {
		way.held, way.hasMore, way.left = 0, true, math.MaxInt64
		way.want(game.tick)
	}
}

func (way *way) want(tick uint32) {
	if way.wanted == 0 {
		way.wanted = tick
	}
}

// search finds the ways that creatures want. Those that a player sees come
// first, so that nobody can tell by their waiting that there are others out of
// sight. Then those who have waited longest.
func (game *Game) search() {
	wants := game.wants[:0]
	for _, den := range game.awake {
		if one := den.who; one != nil && !one.broken {
			if way := &one.creature.way; way.wanted != 0 && (way.searched == 0 || game.tick-way.searched >= searchTicks) {
				wants = append(wants, one)
			}
		}
	}
	game.wants = wants
	rank := func(one *character) int {
		if game.isWatched(one.creature) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(wants, func(one, two *character) int {
		return cmp.Or(cmp.Compare(rank(one), rank(two)), cmp.Compare(one.creature.way.wanted, two.creature.way.wanted))
	})
	start := time.Now()
	for index, one := range wants {
		if game.effort.Places+searchPlaces > tickPlaces {
			game.effort.Waited = len(wants) - index
			break
		}
		game.contain(one, game.findWay)
	}
	clear(wants)
	game.effort.Paths = time.Since(start)
}

func (game *Game) findWay(one *character) {
	creature := one.creature
	way := &creature.way
	way.searched, way.wanted = game.tick, 0
	gait := creature.fast
	if creature.mood == returning {
		gait = creature.calm
	}
	ground := creature.den.ground(game)
	ground.opensDoors = creature.kind.OpensDoors
	path, err := gait.finder.Find(context.Background(), &ground, nav.Query{From: one.at, To: way.goal, Limit: searchPlaces}, &game.scratch)
	if err != nil {
		panic(err) // Only a wrong question has an error.
	}
	game.effort.Searches++
	if way.isWhole = path.Outcome == nav.Reached; way.isWhole {
		creature.lost = 0
	}
	game.effort.Places += max(path.Work, leastPlaces)
	end := one.at
	if len(path.Points) > 0 {
		end = path.Points[len(path.Points)-1]
	}
	left := squared(end, way.goal)
	way.points, way.next, way.held = path.Points, 0, 0
	// A search that gave up still leads nearer. If the next one leads no
	// further, there is no way.
	way.hasMore = path.Outcome == nav.Limited && left < way.left
	if path.Outcome == nav.Limited && !way.hasMore {
		way.points = nil
	}
	way.left = left
}
