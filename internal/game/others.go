package game

import (
	"math"
	"slices"

	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/sight"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

const (
	// lingerTicks is how long somebody stays who went out of sight. Where
	// they are meanwhile is not said.
	lingerTicks = ticksPerSecond / 4

	// Characters who stand closer than this are moved apart, by this much a
	// tick, and for at most so many ticks after they last walked.
	apart      = 2 * BodyRadius
	apartStep  = 0.04
	apartTicks = 5 * ticksPerSecond
)

// Other is somebody else, or where they are now.
type Other struct {
	ID       uint32
	Position world.Position
	Facing   uint8
}

// other is what a player was told of somebody.
type other struct {
	character *character
	id        uint32
	seen      uint32 // the last tick in which they were in sight
	// newest is what was said last. It is loose if only as a position, which
	// may get lost.
	newest  Other
	isLoose bool
}

// area is a part of a plane, on all levels. Whoever is further away than the
// next one is out of sight.
type area struct {
	plane string
	x, y  int64
}

func areaOf(character *character) area {
	at := character.at.Tile()
	return area{character.plane, at.X >> 5, at.Y >> 5}
}

// gather finds out who is near whom.
func (game *Game) gather() {
	clear(game.areas)
	for index, character := range game.characters {
		character.index = index
		character.inSight = character.inSight[:0]
		at := areaOf(character)
		game.areas[at] = append(game.areas[at], character)
	}
}

// near calls visit for everybody around who comes later in the list, so that
// each pair is met once.
func (game *Game) near(one *character, visit func(*character)) {
	at := areaOf(one)
	for y := at.y - 1; y <= at.y+1; y++ {
		for x := at.x - 1; x <= at.x+1; x++ {
			for _, two := range game.areas[area{at.plane, x, y}] {
				if two.index > one.index {
					visit(two)
				}
			}
		}
	}
}

// hasStopped says whether the character stands, or is only pushed.
func (character *character) hasStopped() bool {
	return !character.moved && character.idle >= stoppedTicks
}

// isStanding says whether the character has stood for a moment. Saying after
// every step that one stops is not enough.
func (character *character) isStanding() bool {
	return character.hasStopped() && character.idle >= 2*stoppedTicks
}

// push notes in which direction a character has to go to stand apart.
func (game *Game) push(one *character) {
	if !one.isStanding() {
		return
	}
	const reach = apart * walk.UnitsPerTile
	together := 0
	game.near(one, func(two *character) {
		if !two.isStanding() || one.level != two.level {
			return
		}
		x, y := float64(two.at.X-one.at.X), float64(two.at.Y-one.at.Y)
		away := math.Hypot(x, y)
		if away >= reach || !game.mayPush(one, two) {
			return
		}
		if away == 0 {
			// On one spot everybody goes another way. It must depend on nothing
			// but who is there, or it would show how many players there are.
			together++
			y, x = math.Sincos(float64(together) * 2.4)
			away = 1
		}
		strength := (reach - away) / away
		one.pushX -= x * strength
		one.pushY -= y * strength
		two.pushX += x * strength
		two.pushY += y * strength
	})
}

// mayPush says whether two people so close together know of each other. Being
// pushed by somebody unseen would show that a secret passage or room is there.
// No wall is thin enough to stand this close on both sides of it.
func (game *Game) mayPush(one, two *character) bool {
	grid := &sightGrid{game: game, plane: one.plane}
	places, from, to := game.options.World, one.at.Tile(), two.at.Tile()
	return !grid.isInWall(one) && !grid.isInWall(two) &&
		places.IsKnown(one.plane, two.level, to.X, to.Y, one.found) &&
		places.IsKnown(one.plane, one.level, from.X, from.Y, two.found)
}

// plainGround is the ground for those who are pushed: a secret passage is as
// solid as any other wall. Whoever is pushed must not find it.
type plainGround struct{ ground }

func (plain *plainGround) WalkTile(x, y int64) walk.Tile {
	tile := plain.ground.WalkTile(x, y)
	tile.Solid = tile.Solid || plain.level.Cell(x, y).Opaque
	return tile
}

// standApart moves a character a little to where it was pushed. That never
// opens a door, leads down a ledge, or finds a room. An exit under it does nothing, as only
// steps use exits.
func (game *Game) standApart(character *character) {
	x, y := character.pushX, character.pushY
	character.pushX, character.pushY = 0, 0
	most := max(math.Abs(x), math.Abs(y))
	if most < apartStep*walk.UnitsPerTile || character.apart >= apartTicks {
		return
	}
	character.apart++
	level := game.options.World.Level(character.plane, character.level)
	after, _ := game.pusher.Step(&plainGround{ground{game, level}}, character.at, int32(math.Round(x/most*127)), int32(math.Round(y/most*127)))
	from, to := character.at.Tile(), after.Tile()
	if from != to {
		if abs(level.Cell(to.X, to.Y).Height-level.Cell(from.X, from.Y).Height) > MaximumStep {
			return
		}
		// A room can also be found from the corner of a tree beside it.
		rooms := game.options.World.RoomsAt(world.Position{Plane: character.plane, Level: character.level, X: int32(after.X), Y: int32(after.Y)})
		if slices.ContainsFunc(rooms, func(room int) bool { return !slices.Contains(character.found, room) }) {
			return
		}
	}
	if after.X != character.at.X || after.Y != character.at.Y {
		character.at, character.moved = after, true
	}
}

func abs(value int32) int32 { return max(value, -value) }

// look finds out who sees whom. Two people see each other, or neither does,
// except that nobody learns of a hidden room by seeing somebody in it.
func (game *Game) look(one *character) {
	grid := &sightGrid{game: game, plane: one.plane}
	if grid.isInWall(one) {
		return
	}
	places := game.options.World
	from := one.at.Tile()
	game.near(one, func(two *character) {
		if one.visit == nil && two.visit == nil || abs(one.level-two.level) > sightLevels {
			return
		}
		x, y := one.at.X-two.at.X, one.at.Y-two.at.Y
		if x*x+y*y > (sightTiles*walk.UnitsPerTile)*(sightTiles*walk.UnitsPerTile) || grid.isInWall(two) ||
			!sight.Clear(grid, sight.Point{Layer: one.level, X: one.at.X, Y: one.at.Y}, sight.Point{Layer: two.level, X: two.at.X, Y: two.at.Y}) {
			return
		}
		to := two.at.Tile()
		if one.visit != nil && places.IsKnown(one.plane, two.level, to.X, to.Y, one.found) {
			one.inSight = append(one.inSight, two)
		}
		if two.visit != nil && places.IsKnown(one.plane, one.level, from.X, from.Y, two.found) {
			two.inSight = append(two.inSight, one)
		}
	})
}

// isInWall says whether somebody is in a secret passage. They see nobody and
// nobody sees them, because that would show where the passage is.
func (grid *sightGrid) isInWall(character *character) bool {
	at := character.at.Tile()
	return grid.cell(character.level, at.X, at.Y).Opaque
}

// tellOthers tells who came into sight, moved, and went out of sight.
func (game *Game) tellOthers(character *character, update *Update) {
	view := &character.view
	for _, one := range character.inSight {
		if known := view.others[one]; known != nil {
			known.seen = game.tick
			continue
		}
		if update.Sight != nil && len(update.Sight.Others) >= game.mostOthers {
			continue // The rest follows in the next tick.
		}
		view.lastID++
		now := Other{view.lastID, one.position(), one.facing}
		known := &other{character: one, id: view.lastID, seen: game.tick, newest: now}
		view.others[one] = known
		view.inOrder = append(view.inOrder, known)
		update.sight().Others = append(update.sight().Others, now)
	}
	view.inOrder = slices.DeleteFunc(view.inOrder, func(known *other) bool {
		if known.seen != game.tick {
			if game.tick-known.seen <= lingerTicks || update.Sight != nil && len(update.Sight.Gone) >= game.mostOthers {
				return false
			}
			update.sight().Gone = append(update.sight().Gone, known.id)
			delete(view.others, known.character)
			return true
		}
		one := known.character
		now := Other{known.id, one.position(), one.facing}
		inOrder := one.jumped || one.hasStopped()
		switch {
		case inOrder && (known.isLoose || now != known.newest) && (update.Sight == nil || len(update.Sight.Moved) < game.mostOthers):
			known.newest, known.isLoose = now, false
			update.sight().Moved = append(update.sight().Moved, now)
		case now != known.newest:
			known.newest, known.isLoose = now, true
			update.Moved = append(update.Moved, now)
		}
		return false
	})
}
