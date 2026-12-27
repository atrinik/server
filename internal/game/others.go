package game

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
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

	// mostLookers is how many goroutines find who sees whom and tell of others, at most.
	mostLookers = 4
)

// Other is somebody else, or where they are now. In a crowd there are very
// many of these, so they are small and point to nothing.
type Other struct {
	ID       uint32
	Position Point
	Facing   uint8
}

// Newcomer is somebody else who has come into sight, or looks different now.
type Newcomer struct {
	Other
	IsPlayer bool
	// Name is that of a player's character. That of a creature is in its look.
	Name string
	// Look is for World.Look.
	Look uint16
	// Health is in steps of 5 percent, or 0 for whom nobody can hurt. Danger is
	// that of a creature for this player.
	Health        uint8
	Danger        fight.Danger
	CanBeAttacked bool
	// CanTalk: it says something, at least sometimes.
	CanTalk bool
	// Figure is nil for creatures, and if the page does not know about it.
	Figure     *items.Figure
	Conditions Conditions
	Sitting    Sitting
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
	names   uint32 // that of the character when its name was told
	health  uint8  // as it was told
	danger  fight.Danger
	// conditions and print are as they were told, and waits is the tick since
	// which a new figure waits.
	conditions Conditions
	sits       Sitting
	waits      uint32
	print      uint64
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
	if character.isSitting() || most < apartStep*walk.UnitsPerTile || character.apart >= apartTicks {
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

// look finds out who sees whom. That is the longest part of a tick and changes
// nothing, so a few goroutines share it while the loop waits. What they found is
// then noted in the usual order, so it does not matter how many they are.
func (game *Game) look() {
	if game.isShort {
		for _, one := range game.everybody {
			one.sight = uint8(game.sightOf(one))
		}
	}
	for len(game.glances) < len(game.characters) {
		game.glances = append(game.glances, nil)
	}
	game.share(func(looker, index int) {
		grid := &game.grid
		if looker > 0 {
			grid = &game.grids[looker-1]
		}
		game.glancePiles(grid, game.characters[index])
		game.glances[index] = game.glance(grid, game.characters[index], game.glances[index][:0])
	})
	for _, character := range game.characters {
		game.contain(character, game.noteSight)
	}
}

// share lets a few goroutines work for all players, by their index, while the
// loop waits. The work for one must change nothing that is not that player's or
// that looker's own. Where it made a mistake, failed says so.
func (game *Game) share(work func(looker, index int)) {
	const least = 32 // players for more than one goroutine
	game.failed = append(game.failed[:0], make([]bool, len(game.characters))...)
	try := func(looker, index int) {
		defer func() { game.failed[index] = recover() != nil }()
		work(looker, index)
	}
	var next atomic.Int64
	workAs := func(looker int) {
		for index := int(next.Add(1)) - 1; index < len(game.characters); index = int(next.Add(1)) - 1 {
			try(looker, index)
		}
	}
	var workers sync.WaitGroup
	if len(game.characters) >= least {
		for looker := 1; looker < game.lookers; looker++ {
			workers.Go(func() { workAs(looker) })
		}
	}
	workAs(0)
	workers.Wait()
}

// noteSight notes whom a player sees, and who sees them. A mistake is made again
// here, where it is contained.
func (game *Game) noteSight(one *character) {
	if game.failed[one.index] {
		game.glancePiles(&game.grid, one)
		game.glances[one.index] = game.glance(&game.grid, one, nil)
	}
	for _, seen := range game.glances[one.index] {
		two := game.everybody[seen.who]
		if seen.sees {
			one.inSight = append(one.inSight, two)
			if two.creature != nil {
				two.creature.watched = game.tick
			}
		}
		if seen.isSeen {
			two.inSight = append(two.inSight, one)
		}
	}
}

// glance is what a player has to do with somebody later in the list.
type glance struct {
	who          int32 // in Game.everybody
	sees, isSeen bool
}

// glance finds whom a player sees among those later in the list. Two people see
// each other, or neither does, except that nobody learns of a hidden room by
// seeing somebody in it. It only reads, because several run at once.
func (game *Game) glance(grid **sightGrid, one *character, found []glance) []glance {
	if one.inWall {
		return found
	}
	sight := game.gridIn(grid, one.plane)
	game.near(one, func(two *character) {
		if one.visit == nil && two.visit == nil || abs(one.level-two.level) > sightLevels || two.inWall {
			return
		}
		x, y := one.at.X-two.at.X, one.at.Y-two.at.Y
		reach := int64(sightTiles)
		if game.isShort {
			reach = int64(min(one.sight, two.sight))
		}
		if reach *= walk.UnitsPerTile; x*x+y*y > reach*reach || !sight.isFree(one.level, one.at, two.level, two.at) {
			return
		}
		seen := glance{who: int32(two.index), sees: one.visit != nil && game.mayKnow(one, two), isSeen: two.visit != nil && game.mayKnow(two, one)}
		if seen.sees || seen.isSeen {
			found = append(found, seen)
		}
	})
	return found
}

// isFree says whether nothing is between two people, or somebody and something.
func (grid *sightGrid) isFree(oneLevel int32, one walk.Position, twoLevel int32, two walk.Position) bool {
	if from, to := one.Tile(), two.Tile(); oneLevel == twoLevel &&
		grid.at(oneLevel).isClear(min(from.X, to.X), min(from.Y, to.Y), max(from.X, to.X), max(from.Y, to.Y)) {
		return true
	}
	return !grid.isStopped(oneLevel, one, twoLevel, two) &&
		sight.Clear(grid, sight.Point{Layer: oneLevel, X: one.X, Y: one.Y}, sight.Point{Layer: twoLevel, X: two.X, Y: two.Y})
}

// isStopped looks at a few places on the line between two people. Most lines
// lead through a wall or a floor, and this finds it sooner than following them.
// False says nothing.
func (grid *sightGrid) isStopped(oneLevel int32, one walk.Position, twoLevel int32, two walk.Position) bool {
	// The line changes its level halfway between one and the next, and must not
	// meet a floor there.
	levels := abs(twoLevel - oneLevel)
	for changed := range levels {
		level := oneLevel - changed // the higher one of the two
		if twoLevel > oneLevel {
			level = oneLevel + changed + 1
		}
		if at, isInside := onLine(one, two, int64(2*changed+1), int64(2*levels)); isInside && grid.cell(level, at.X, at.Y).Ground {
			return true
		}
	}
	if levels > 1 {
		return false
	}
	from, to := one.Tile(), two.Tile()
	for _, part := range [...]int64{4, 2, 6, 1, 3, 5, 7} {
		level := oneLevel
		if part == 4 && levels != 0 {
			continue
		} else if part > 4 {
			level = twoLevel
		}
		at, isInside := onLine(one, two, part, 8)
		// The tiles that the two are on never count.
		if isInside && grid.cell(level, at.X, at.Y).Opaque && (level != oneLevel || at != from) && (level != twoLevel || at != to) {
			return true
		}
	}
	return false
}

// onLine returns the tile that a line is in after part of parts, exactly. If
// that is between two tiles, the line may pass through either.
func onLine(from, to walk.Position, part, parts int64) (at walk.TileXY, isInside bool) {
	tile := parts * walk.UnitsPerTile
	x, y := from.X*parts+(to.X-from.X)*part, from.Y*parts+(to.Y-from.Y)*part
	insideX, insideY := x%tile, y%tile
	at = walk.TileXY{X: x / tile, Y: y / tile}
	if insideX < 0 {
		at.X--
	}
	if insideY < 0 {
		at.Y--
	}
	return at, insideX != 0 && insideY != 0
}

// desk is room to work for tellOthers. Each looker has its own. In late are the
// players who are new, and in waiting those whose new figures wait.
type desk struct {
	known   []int32
	moved   []Other
	late    []*character
	waiting []int
}

// tellOthers tells who came into sight, moved, and went out of sight. It runs for
// several players at once: only what is the player's own may change here.
func (game *Game) tellOthers(player *character, update *Update, desk *desk) {
	view := &player.view
	hasNewLevel := player.seesFights && view.level != player.fighter.level
	view.level = player.fighter.level
	// describe adds what the player may know for a fight.
	describe := func(one *character, known *other) Newcomer {
		told := one.newcomer(known.newest)
		known.names, known.isLoose = one.names, false
		told.CanTalk = player.seesTalks && one.talks()
		if player.seesFights {
			known.health, known.danger = one.health, game.dangerOf(player, one)
			told.Health, told.Danger, told.CanBeAttacked = known.health, known.danger, one.isPrey()
		}
		if player.rest.seesResting {
			known.sits, told.Sitting = one.sits, one.sits
		}
		if player.seesFigures {
			told.Figure, told.Conditions = player.sees(one.figure), one.conditions
			known.print, known.conditions, known.waits = player.printOf(one), one.conditions, 0
		}
		return told
	}
	// enter tells of somebody new. If there is no room, they follow later.
	enter := func(one *character) {
		if one.creature == nil && view.isBehind || !game.hasRoom(player, update, one) {
			return
		}
		view.lastID++
		view.others = append(view.others, other{character: one, seen: game.tick, newest: one.as(view.lastID)})
		update.sight().Others = append(update.sight().Others, describe(one, &view.others[len(view.others)-1]))
	}
	// known has for everybody in the world, by index, which of view.others
	// they are, counted from 1.
	known := slices.Grow(desk.known[:0], len(game.everybody))[:len(game.everybody)]
	clear(known)
	desk.known = known
	for index := range view.others {
		// Whoever has left the world has an index that is not theirs any more.
		if one := view.others[index].character; one.index < len(known) && game.everybody[one.index] == one {
			known[one.index] = int32(index + 1)
		}
	}
	late, waiting := desk.late[:0], desk.waiting[:0]
	for _, one := range player.inSight {
		index := known[one.index]
		if index == 0 {
			if one.creature == nil {
				late = append(late, one)
			} else {
				enter(one)
			}
			continue
		}
		known := &view.others[index-1]
		known.seen = game.tick
		isDifferent := known.names != one.names || hasNewLevel && known.danger != game.dangerOf(player, one)
		if isDifferent && game.hasRoom(player, update, one) {
			known.newest = one.as(known.newest.ID)
			update.sight().Others = append(update.sight().Others, describe(one, known))
			continue
		}
		if isDifferent && hasNewLevel {
			view.level = 0 // The rest follows in the next tick.
		}
		if player.seesFights && known.health != one.health && (update.Sight == nil || len(update.Sight.Health) < game.mostOthers) {
			known.health = one.health
			update.sight().Health = append(update.sight().Health, Health{known.newest.ID, known.health})
		}
		if known.sits != one.sits && player.rest.seesResting && (update.Sight == nil || len(update.Sight.Sitting) < game.mostOthers) && view.takes(SittingBytes) {
			known.sits = one.sits
			update.sight().Sitting = append(update.sight().Sitting, NewSitting{known.newest.ID, known.sits})
		}
		if !player.seesFigures {
			continue
		}
		if known.conditions != one.conditions && (update.Sight == nil || len(update.Sight.Conditions) < game.mostOthers) {
			known.conditions = one.conditions
			update.sight().Conditions = append(update.sight().Conditions, NewConditions{known.newest.ID, known.conditions})
		}
		if known.print == player.printOf(one) {
			known.waits = 0
		} else {
			if known.waits == 0 {
				known.waits = game.tick
			}
			waiting = view.wait(waiting, int(index-1))
		}
	}
	// Creatures come first, because they can attack.
	for _, one := range late {
		enter(one)
	}
	for _, index := range waiting {
		known := &view.others[index]
		if figure := player.sees(known.character.figure); !view.isBehind && view.takes(FigureBytes(figure)) {
			known.print, known.waits = figure.Print, 0
			sight := update.sight()
			if sight.Figures == nil {
				sight.Figures = make([]NewFigure, 0, len(waiting))
			}
			sight.Figures = append(sight.Figures, NewFigure{known.newest.ID, figure})
		}
	}
	clear(late)
	desk.late, desk.waiting = late[:0], waiting[:0]
	moved, stay := desk.moved[:0], 0
	for index := range view.others {
		known := &view.others[index]
		one := known.character
		if known.seen != game.tick {
			// Whoever dies in sight is gone at once.
			isDead := one.hasLeft && one.creature != nil && known.seen+1 == game.tick
			if (isDead || game.tick-known.seen > lingerTicks) && (update.Sight == nil || len(update.Sight.Gone) < game.mostOthers) {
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
	desk.moved = moved
	if len(moved) > 0 {
		update.Moved = slices.Clone(moved)
	}
}

// dangerOf is how dangerous a creature is for a player, if it is one that fights.
func (game *Game) dangerOf(player, one *character) fight.Danger {
	if !one.isPrey() {
		return fight.Grey
	}
	return game.options.World.Levels().Danger(player.fighter.level, one.fighter.level)
}

// as says where the character is, under a number.
func (character *character) as(id uint32) Other {
	return Other{id, Point{character.level, int32(character.at.X), int32(character.at.Y)}, character.facing}
}

// newcomer adds to it what somebody who has not seen the character needs.
func (character *character) newcomer(other Other) Newcomer {
	return Newcomer{Other: other, IsPlayer: character.creature == nil, Name: character.name, Look: character.look}
}
