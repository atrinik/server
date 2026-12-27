package game

import (
	"slices"

	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/weather"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

const (
	// warmTiles is how close to a fire one gets warm.
	warmTiles = 3

	// Cold is counted in tenths. A second changes it by so much where it does not
	// get colder: outside, under a roof, and by a fire.
	coldPoint = 10
	thaws     = 1 * coldPoint
	thawsIn   = 2 * coldPoint
	thawsFire = 4 * coldPoint

	// From tiring on, nothing comes back outside. From numbing on, everything
	// takes longer as well.
	tiring   = 50
	numbing  = 80
	numbs    = 15 // percent
	numbStep = numbs / (50 / items.SlowSteps)

	// chillTicks is how long it is remembered how cold somebody was who has left.
	chillTicks = 10 * 60 * ticksPerSecond

	// A torch burns this long in the rain.
	shortestFlame = 60 * ticksPerSecond
	longestFlame  = 180 * ticksPerSecond
)

// Cold is how cold the player's character is, and what that moves towards.
type Cold struct{ Now, Goal uint8 }

// outside is what the weather has done to somebody.
type outside struct {
	// cold is in tenths, and moves towards goal, in whole points. inCold: it does
	// something where the character is.
	cold, goal int
	inCold     bool
	snow       int // steps that deep snow makes slower
	// drowns is the tick in which the rain puts out what burns in the hand, or 0.
	drowns uint32
	// warmth is that of the clothes in dressed.
	warmth  int64
	dressed *items.Carried
}

// chill is how cold somebody was who has left.
type chill struct {
	cold  int
	until uint32
}

func (outside *outside) told() Cold {
	return Cold{Now: uint8(outside.cold / coldPoint), Goal: uint8(outside.goal)}
}

// isTired says whether it is so cold that nothing comes back. Creatures never get cold.
func (outside *outside) isTired() bool { return outside.isAt(tiring) }

func (outside *outside) isNumb() bool { return outside.isAt(numbing) }

func (outside *outside) isAt(cold int) bool {
	return outside != nil && outside.inCold && outside.cold >= cold*coldPoint
}

// air is the weather of an area, as far as it does anything.
type air struct {
	weather.Effects
	weather.Here
	sight int64
}

// newAirs is for the areas of a world, or nil if the weather does nothing in any of them.
func newAirs(areas []weather.Area) []air {
	if !slices.ContainsFunc(areas, func(area weather.Area) bool { return area.Effects.Any() }) {
		return nil
	}
	airs := make([]air, len(areas))
	for index := range areas {
		airs[index].Effects, airs[index].sight = areas[index].Effects, sightTiles
	}
	return airs
}

// breathe finds out what the weather does in this tick. Where all effects are switched
// off there is nothing to find out.
func (game *Game) breathe() {
	game.sightChanged, game.isShort = false, false
	for index := range game.airs {
		air := &game.airs[index]
		before := air.sight
		air.sight = sightTiles
		if air.Any() {
			air.Here = game.here(index)
			if air.LimitsSight {
				air.sight = air.Sight()
			}
		}
		game.sightChanged = game.sightChanged || air.sight != before
		game.isShort = game.isShort || air.sight < sightTiles
	}
	if game.tick%chillTicks == 0 {
		for id, chill := range game.chills {
			if game.tick >= chill.until {
				delete(game.chills, id)
			}
		}
		for id, next := range game.callers {
			if game.tick >= next {
				delete(game.callers, id)
			}
		}
	}
}

// airAt is the weather of a tile, or nil where there is none that does anything.
func (game *Game) airAt(plane string, level int32, at walk.TileXY) (*air, weather.Floor) {
	if game.airs == nil {
		return nil, weather.Bare
	}
	outside := game.options.World.Level(plane, level).Outside(at.X, at.Y)
	if outside.Area == 0 {
		return nil, weather.Bare
	}
	return &game.airs[outside.Area-1], outside.Floor
}

// sightAt is how far one sees from a tile, and is seen there, in tiles.
func (game *Game) sightAt(plane string, level int32, at walk.TileXY) int64 {
	if !game.isShort {
		return sightTiles
	}
	if air, _ := game.airAt(plane, level, at); air != nil {
		return air.sight
	}
	return sightTiles
}

func (game *Game) sightOf(one *character) int64 {
	return game.sightAt(one.plane, one.level, one.at.Tile())
}

// isInSight says whether a place is near enough to be seen. It says nothing about what is
// in between.
func (game *Game) isInSight(one *character, level int32, at walk.Position) bool {
	return isWithin(one.at, at, float64(min(game.sightOf(one), game.sightAt(one.plane, level, at.Tile()))))
}

// feel is what the weather does to a player's character in a second.
func (game *Game) feel(one *character) {
	if game.airs == nil {
		return
	}
	outside := one.outside
	air, floor := game.airAt(one.plane, one.level, one.at.Tile())
	outside.snow = 0
	if air != nil && air.SnowSlows {
		outside.snow = air.SnowSteps(floor)
	}
	if outside.dressed != one.carried {
		outside.warmth, outside.dressed = one.carried.Warmth(), one.carried
	}
	outside.inCold = air != nil && air.Chills
	goal, changes := 0, thawsIn
	if air != nil {
		changes = thaws
	}
	if outside.inCold {
		var seconds float64
		if goal, seconds = air.Chill(outside.warmth); goal > 0 {
			changes = int(coldPoint / seconds)
		}
	}
	if (outside.cold > 0 || goal > 0) && game.isByFire(one) {
		goal, changes = 0, thawsFire
	}
	if outside.goal = goal; outside.cold < goal*coldPoint {
		outside.cold = min(outside.cold+changes, goal*coldPoint)
	} else {
		outside.cold = max(outside.cold-changes, goal*coldPoint)
	}
	game.drown(one, air)
}

// slowness is all that makes a character slower, together never by more than half.
func (one *character) slowness() int {
	slow := one.load.Slowness() + one.outside.snow
	if one.outside.isNumb() {
		slow += numbStep
	}
	return min(slow, items.SlowSteps)
}

// numbed is how long something takes with cold hands.
func (one *character) numbed(delay uint32) uint32 {
	if one.outside.isNumb() {
		return (delay*(100+numbs) + 99) / 100
	}
	return delay
}

// isByFire says whether a fire warms a character. One that it cannot see does not, or it
// would learn of a hidden room.
func (game *Game) isByFire(one *character) bool {
	level, at, isWarm := game.options.World.Level(one.plane, one.level), one.at.Tile(), false
	level.Fires(at.X-warmTiles, at.Y-warmTiles, at.X+warmTiles, at.Y+warmTiles, func(x, y int64) {
		fire := walk.Position{X: x*walk.UnitsPerTile + walk.UnitsPerTile/2, Y: y*walk.UnitsPerTile + walk.UnitsPerTile/2}
		isWarm = isWarm || isWithin(one.at, fire, warmTiles) && game.options.World.IsKnown(one.plane, one.level, x, y, one.found) &&
			game.gridOf(one.plane).isFree(one.level, one.at, one.level, fire)
	})
	return isWarm
}

// isTooWet says whether an item is a flame that does not burn where the character is.
func (game *Game) isTooWet(one *character, key uint64) bool {
	stack := one.carried.Find(key)
	if stack == nil || !stack.IsOpenFlame() || stack.Slot == items.Light {
		return false
	}
	air, _ := game.airAt(one.plane, one.level, one.at.Tile())
	return air != nil && air.ChangesHarm && air.PutsOutFlames()
}

// drown puts out a flame that is in the rain for long.
func (game *Game) drown(one *character, air *air) {
	outside := one.outside
	key, isBurning := one.carried.OpenFlame()
	if !isBurning || air == nil || !air.ChangesHarm || !air.PutsOutFlames() {
		outside.drowns = 0
		return
	}
	if outside.drowns == 0 {
		outside.drowns = game.tick + shortestFlame + uint32(game.random().IntN(longestFlame-shortestFlame+1))
	}
	if game.tick < outside.drowns {
		return
	}
	outside.drowns = 0
	if after, refusal := one.carried.TakeOff(key); refusal == items.None {
		one.carried = after
	}
}

// bodyOf is somebody who is hit now, in the weather that they are in.
func (game *Game) bodyOf(target *character) *fight.Body {
	body := &target.fighter.Body
	if game.airs == nil {
		return body
	}
	body.Exposed = fight.Percents{}
	if air, _ := game.airAt(target.plane, target.level, target.at.Tile()); air != nil && air.ChangesHarm {
		body.Exposed[fight.Fire], body.Exposed[fight.Cold], body.Exposed[fight.Electricity] = air.Harm()
	}
	return body
}

// trudge slows a creature in deep snow, or lets it go on as usual.
func (game *Game) trudge(one *character) {
	creature := one.creature
	if game.airs == nil || creature.kind.IsOverSnow || int(game.tick%ticksPerSecond) != creature.den.number%ticksPerSecond {
		return
	}
	snow := 0
	if air, floor := game.airAt(one.plane, one.level, one.at.Tile()); air != nil && air.SnowSlows {
		snow = air.SnowSteps(floor)
	}
	if snow != creature.snow {
		creature.snow = snow
		game.setGaits(creature)
	}
}

// setGaits says how fast a creature moves. In snow it takes shorter steps on the ways
// that it finds anyway.
func (game *Game) setGaits(creature *creature) {
	speed := creature.kind.Speed
	calm, fast := game.gaitOf(speed), game.gaitOf(chaseTimes*speed)
	if creature.snow > 0 {
		slowed := func(usual *gait) *gait {
			slow := game.gaitOf(usual.step * ticksPerSecond * (1 - float64(creature.snow)/(2*items.SlowSteps)))
			return &gait{walker: slow.walker, finder: usual.finder, step: slow.step}
		}
		calm, fast = slowed(calm), slowed(fast)
	}
	// With the finder of the fast one, a way that it has begun goes on without a step back.
	creature.calm, creature.fast, creature.near = calm, fast, &gait{walker: calm.walker, finder: fast.finder, step: calm.step}
}

// remember keeps how cold somebody is who leaves, so that nobody gets warm by it.
func (game *Game) remember(one *character) {
	if one.outside.cold > 0 {
		game.chills[one.id] = chill{one.outside.cold, game.tick + chillTicks}
	}
}

// recall is for somebody who comes back.
func (game *Game) recall(id session.Character) int {
	chill := game.chills[id]
	delete(game.chills, id)
	if game.tick >= chill.until {
		return 0
	}
	return chill.cold
}
