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

// Other is somebody else, or where they are now. In a crowd there are very
// many of these, so they are small and point to nothing.
type Other struct {
	ID       uint32
	Position Point
	Facing   uint8
	// Look is what a creature looks like, for World.Look. It is 0 for a player.
	Look uint16
}

// Point is a position on the plane that the player is on.
type Point struct{ Level, X, Y int32 }

// other is what a player was told of somebody.
type other struct {
	character *character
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

// gather finds out which players are near whom.
func (game *Game) gather() {
	clear(game.areas)
	game.everybody = game.everybody[:0]
	for _, character := range game.characters {
		character.inSight = character.inSight[:0]
		game.add(character)
	}
}

// join adds the creatures, which move after the players.
func (game *Game) join() {
	for _, den := range game.awake {
		if den.who != nil {
			game.add(den.who)
		}
	}
}

func (game *Game) add(character *character) {
	character.index = len(game.everybody)
	game.everybody = append(game.everybody, character)
	game.noteTile(character)
	at := areaOf(character)
	game.areas[at] = append(game.areas[at], character)
}

// noteTile keeps what seeing and pushing need to know about the tile somebody
// is on, because they ask for every pair.
func (game *Game) noteTile(character *character) {
	at := character.at.Tile()
	cell := game.options.World.Level(character.plane, character.level).Cell(at.X, at.Y)
	character.inWall, character.inRoom = cell.Opaque, cell.Hidden
}

// mayKnow says whether somebody may learn that two is where they are: not if
// that is a hidden room that one has not found.
func (game *Game) mayKnow(one, two *character) bool {
	if !two.inRoom {
		return true
	}
	at := two.at.Tile()
	return game.options.World.IsKnown(two.plane, two.level, at.X, at.Y, one.found)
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
		// Creatures only make room for each other.
		if !two.isStanding() || one.level != two.level || (one.creature == nil) != (two.creature == nil) {
			return
		}
		x, y := float64(two.at.X-one.at.X), float64(two.at.Y-one.at.Y)
		if x*x+y*y >= reach*reach || !game.mayPush(one, two) {
			return
		}
		away := math.Hypot(x, y)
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
	if one.creature != nil {
		return one.inRoom == two.inRoom // They are never in a passage.
	}
	return !one.inWall && !two.inWall && game.mayKnow(one, two) && game.mayKnow(two, one)
}

// plainGround is the ground for those who are pushed: a secret passage is as
// solid as any other wall. Whoever is pushed must not find it.
type plainGround struct{ ground }

func (plain *plainGround) WalkTile(x, y int64) walk.Tile {
	tile := plain.ground.WalkTile(x, y)
	tile.Solid = tile.Solid || plain.cells.Cell(plain.level, x, y).Opaque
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
	var floor walk.Ground = &plainGround{ground{game: game, level: level}}
	if character.creature != nil {
		own := character.creature.den.ground(game)
		floor = &own
	}
	after, _ := game.pusher.Step(floor, character.at, int32(math.Round(x/most*127)), int32(math.Round(y/most*127)))
	from, to := character.at.Tile(), after.Tile()
	if from != to {
		if abs(level.Cell(to.X, to.Y).Height-level.Cell(from.X, from.Y).Height) > MaximumStep {
			return
		}
		// A room can also be found from the corner of a tree beside it.
		rooms := game.options.World.RoomsAt(world.Position{Plane: character.plane, Level: character.level, X: int32(after.X), Y: int32(after.Y)})
		if character.creature == nil && slices.ContainsFunc(rooms, func(room int) bool { return !slices.Contains(character.found, room) }) {
			return
		}
	}
	if after.X != character.at.X || after.Y != character.at.Y {
		character.at, character.moved = after, true
		game.noteTile(character)
	}
}

func abs(value int32) int32 { return max(value, -value) }

// look finds out who sees whom. Two people see each other, or neither does,
// except that nobody learns of a hidden room by seeing somebody in it.
func (game *Game) look(one *character) {
	if one.inWall {
		return
	}
	grid := game.gridOf(one.plane)
	game.near(one, func(two *character) {
		if one.visit == nil && two.visit == nil || abs(one.level-two.level) > sightLevels || two.inWall {
			return
		}
		x, y := one.at.X-two.at.X, one.at.Y-two.at.Y
		if x*x+y*y > (sightTiles*walk.UnitsPerTile)*(sightTiles*walk.UnitsPerTile) || !grid.isFree(one, two) {
			return
		}
		if one.visit != nil && game.mayKnow(one, two) {
			one.inSight = append(one.inSight, two)
			if two.creature != nil {
				two.creature.watched = game.tick
			}
		}
		if two.visit != nil && game.mayKnow(two, one) {
			two.inSight = append(two.inSight, one)
		}
	})
}

// isFree says whether nothing is between two people.
func (grid *sightGrid) isFree(one, two *character) bool {
	if from, to := one.at.Tile(), two.at.Tile(); one.level == two.level &&
		grid.lookup.IsClear(grid.at(one.level), min(from.X, to.X), min(from.Y, to.Y), max(from.X, to.X), max(from.Y, to.Y)) {
		return true
	}
	return !grid.isStopped(one, two) &&
		sight.Clear(grid, sight.Point{Layer: one.level, X: one.at.X, Y: one.at.Y}, sight.Point{Layer: two.level, X: two.at.X, Y: two.at.Y})
}

// isStopped looks at a few places on the line between two people. Most lines
// lead through a wall, and this finds it sooner than following them. False
// says nothing.
func (grid *sightGrid) isStopped(one, two *character) bool {
	const parts, tile = 8, 8 * walk.UnitsPerTile
	levels := two.level - one.level
	if abs(levels) > 1 {
		return false
	}
	from, to := one.at.Tile(), two.at.Tile()
	for _, part := range [...]int64{4, 2, 6, 1, 3, 5, 7} {
		// In eighths of a unit, this is exact.
		x, y := one.at.X*parts+(two.at.X-one.at.X)*part, one.at.Y*parts+(two.at.Y-one.at.Y)*part
		if x%tile == 0 || y%tile == 0 {
			continue // It is between two tiles, and may pass through either.
		}
		at := walk.TileXY{X: x >> 13, Y: y >> 13}
		level := one.level
		if levels != 0 && part == parts/2 {
			// Here the line changes its level, and must not meet a floor.
			if grid.cell(max(one.level, two.level), at.X, at.Y).Ground {
				return true
			}
			continue
		}
		if part > parts/2 {
			level = two.level
		}
		// The tiles that the two are on never count.
		if grid.cell(level, at.X, at.Y).Opaque && (level != one.level || at != from) && (level != two.level || at != to) {
			return true
		}
	}
	return false
}

// tellOthers tells who came into sight, moved, and went out of sight.
func (game *Game) tellOthers(character *character, update *Update) {
	view := &character.view
	// known has for everybody in the world, by index, which of view.others
	// they are, counted from 1.
	known := slices.Grow(game.known[:0], len(game.everybody))[:len(game.everybody)]
	clear(known)
	game.known = known
	for index := range view.others {
		// Whoever has left the world has an index that is not theirs any more.
		if one := view.others[index].character; one.index < len(known) && game.everybody[one.index] == one {
			known[one.index] = int32(index + 1)
		}
	}
	for _, one := range character.inSight {
		if index := known[one.index]; index != 0 {
			view.others[index-1].seen = game.tick
			continue
		}
		if update.Sight != nil && len(update.Sight.Others) >= game.mostOthers {
			continue // The rest follows in the next tick.
		}
		view.lastID++
		now := one.as(view.lastID)
		view.others = append(view.others, other{character: one, seen: game.tick, newest: now})
		update.sight().Others = append(update.sight().Others, now)
	}
	moved, stay := game.moved[:0], 0
	for index := range view.others {
		known := &view.others[index]
		one := known.character
		if known.seen != game.tick {
			if game.tick-known.seen > lingerTicks && (update.Sight == nil || len(update.Sight.Gone) < game.mostOthers) {
				update.sight().Gone = append(update.sight().Gone, known.newest.ID)
				continue
			}
		} else if now, inOrder := one.as(known.newest.ID), one.jumped || one.hasStopped(); inOrder && (known.isLoose || now != known.newest) &&
			(update.Sight == nil || len(update.Sight.Moved) < game.mostOthers) {
			known.newest, known.isLoose = now, false
			update.sight().Moved = append(update.sight().Moved, now)
		} else if now != known.newest {
			known.newest, known.isLoose = now, true
			moved = append(moved, now)
		}
		if stay != index {
			view.others[stay] = *known
		}
		stay++
	}
	clear(view.others[stay:])
	view.others = view.others[:stay]
	game.moved = moved
	if len(moved) > 0 {
		update.Moved = slices.Clone(moved)
	}
}

// as says where the character is, under a number.
func (character *character) as(id uint32) Other {
	return Other{id, Point{character.level, int32(character.at.X), int32(character.at.Y)}, character.facing, character.look}
}
