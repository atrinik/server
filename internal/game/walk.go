package game

import (
	"math"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

const (
	// A character gets one step a tick. Steps that came late are caught up:
	// at most this many in all, and this many in one tick.
	mostLateSteps    = 5
	mostStepsPerTick = 2

	// closingTicks is how long a door takes to close, after its time.
	closingTicks = ticksPerSecond / 4
	// useTicks is how long the wish to use an exit waits for the steps that
	// lead there.
	useTicks = ticksPerSecond

	facingSouth = 128
)

// character is somebody in the world.
type character struct {
	// What everybody who sees the character needs in every tick comes first,
	// so that it is close together in memory.

	at     walk.Position
	level  int32
	facing uint8
	moved  bool
	jumped bool  // was moved by an exit in this tick
	inWall bool  // is in a secret passage
	inRoom bool  // is in a hidden room
	sight  uint8 // in tiles, if isShort
	idle   int   // ticks without a step, or since it stopped
	index  int   // in Game.everybody, in this tick
	visit  *Visit
	look   uint16
	names  uint32 // how often the name has changed
	// print is that of figure, or 0 for a creature, and conditions what is the
	// matter with the character.
	print      uint64
	conditions Conditions
	sits       Sitting
	health     uint8  // percent() in this tick, once everybody is dressed
	struck     uint32 // the last tick in which the character struck, shot or cast
	act        ActKind
	actTicks   uint8 // until the arrow flies, if act is that it draws a bow
	// flight is what the character has shot in this tick.
	flight *flight
	// fighter is nil for whom nobody can hurt.
	fighter *fighter
	// creature is nil for the character of a player.
	creature *creature

	id     session.Character
	name   string // of a player's
	seat   uint64
	broken bool
	// hasLeft: the character is not in the world any more.
	hasLeft bool
	plane   string
	// wakes is the area whose creatures the player has woken.
	wakes area

	// late counts the steps that may still be made, this tick's included.
	late     int
	lastStep uint32
	use      *use

	// found has the hidden rooms that the player knows, and state all that is
	// saved, as it was at copyOf. What was handed over last is in saved.
	found        []int
	unsavedRooms int // at the end of found, not in state
	state, saved saved.State

	// carried is what the character has, and savedItems the same as it is in
	// state. load is what weighed weighs.
	carried, savedItems, weighed *items.Carried
	load                         items.Load
	burning                      int // ticks since the lamp has burnt down a little
	hero                         *hero
	// figure is what others see of what the character wears, since the tick
	// figured, and ownFigure what it is now, for what was carried as dressed.
	figure, ownFigure *items.Figure
	figured           uint32
	dressed           *items.Carried
	body              *body
	// slow is how slow the character is now, and slower has what is ahead.
	slow   int
	slower []slowness

	view                  view
	holding               holding
	seesItems, knowsSpeed bool
	seesWeather           bool
	// seesFights: the page can show a fight. Creatures strike nobody who would
	// not know what happens.
	seesFights bool
	// seesTalks: the page can show a talk and the journal.
	seesTalks bool
	// seesFigures: the page can show what others wear, and what is the matter
	// with them.
	seesFigures bool
	// seesChoices: the page can show what somebody has chosen for a look.
	seesChoices bool
	// mustSave: it has entered, which is to be saved even if nothing changed.
	mustSave bool
	rest     rest
	// outside is nil for a creature.
	outside *outside
	own     ownTold

	// piles are those that the player sees, of all if allPiles is set, and of
	// those that have changed otherwise. They were looked at from pilesFrom, with
	// pilesRooms rooms found.
	piles []*pile
	// taken is how many the player has, by lying.loose, of what is there for each
	// player anew. Whoever comes to a plane or logs in finds all of it again.
	taken      map[int]int64
	allPiles   bool
	pilesFrom  Tile
	pilesRooms int
	answer     *Answer
	// later are answers to shots and spells that have waited.
	later []Answer
	talk  *talk
	// speech, lines and talkEnded are what the player is to be told of talks.
	speech *story.Speech
	lines  []line
	// shop is the trade window that is open, and shopEnded says that it has just
	// closed by itself. seesTrade: the page can show one.
	shop                 *shop
	shopEnded, seesTrade bool
	talkEnded            bool
	isMale, isFemale     bool
	newSpeed             *SpeedChange

	// The rest is for a single tick, except how many ticks the character was
	// moved to stand apart since it last walked.
	inSight      []*character
	isTold       bool
	pushX, pushY float64
	apart        int
}

// use is the wish to use an exit.
type use struct {
	exit  Tile
	until uint32
}

func (character *character) position() world.Position {
	return world.Position{Plane: character.plane, Level: character.level, X: int32(character.at.X), Y: int32(character.at.Y)}
}

// ground says what stops characters on a level.
type ground struct {
	game  *Game
	level *world.Level
	cells world.Lookup
}

func (ground *ground) WalkTile(x, y int64) walk.Tile {
	cell := ground.cells.Cell(ground.level, x, y)
	tile := walk.Tile{Height: cell.Height, Solid: !cell.Ground || cell.Solid}
	if cell.Round {
		tile.Radius = thingUnits
	}
	if cell.Spot && !tile.Solid {
		tile.Solid = !ground.game.isPassable(ground.level.Spot(x, y))
	}
	return tile
}

var (
	thingUnits = walk.Units(ThingRadius)
	bodyUnits  = walk.Units(BodyRadius)
)

func (game *Game) isOpen(spot *world.Spot) bool {
	if spot.Door == world.Touched {
		_, open := game.doors[spot]
		return open
	}
	return spot.Open
}

func (game *Game) isPassable(spot *world.Spot) bool {
	return !spot.Barred && (spot.Door == world.NoDoor || game.isOpen(spot))
}

// walk moves a character by the steps that have arrived. The clock decides
// how many of them count.
func (game *Game) walk(character *character) {
	character.moved, character.jumped = false, false
	character.idle++
	character.late = min(character.late+1, mostLateSteps)
	if character.visit == nil {
		return
	}
	wish := character.visit.takeWish()
	if wish != nil && wish.arrival == character.view.arrival && !character.view.arrives {
		character.use = &use{exit: wish.tile, until: game.tick + useTicks}
	}
	for range mostStepsPerTick {
		if character.late == 0 || game.useExit(character) {
			break
		}
		step, ok := character.visit.takeStep()
		if !ok {
			break
		}
		character.late--
		character.lastStep = step.number
		if game.step(character, step) {
			break
		}
	}
	game.useExit(character)
	defer game.sitDown(character)
	if left := character.visit.leaveOut(mostLateSteps); left != 0 {
		character.lastStep = left
	}
}

// step makes one step. It says whether an exit took the character along.
func (game *Game) step(character *character, step step) bool {
	x, y, slow := step.x, step.y, character.slownessAt(step.number)
	standsStill := character.standsStill(game.tick)
	if x == 0 && y == 0 || standsStill && step.number > character.hero.lastFree {
		character.idle = max(character.idle, stoppedTicks)
		return false
	}
	if !character.walksOff(step.number) {
		return false
	}
	level := game.options.World.Level(character.plane, character.level)
	before := character.at
	after, touched := game.walkers[slow].Step(&ground{game: game, level: level}, before, int32(x), int32(y))
	character.at = after
	if !standsStill {
		character.facing = facing(x, y)
	}
	character.idle, character.apart = 0, 0
	character.moved = character.moved || after.X != before.X || after.Y != before.Y
	for _, tile := range touched {
		if spot := level.Spot(tile.X, tile.Y); spot != nil && spot.Door == world.Touched && !spot.Barred {
			game.open(spot)
		}
	}
	if after.Tile() == before.Tile() {
		return false
	}
	if game.reach(character) {
		return true
	}
	return game.leaveBy(character, func(exit world.Exit) bool { return exit.Automatic })
}

// facing has 256 steps for a full turn: 0 is north, 64 east.
func facing(x, y int8) uint8 {
	turn := math.Atan2(float64(x), -float64(y)) / (2 * math.Pi)
	return uint8(int(math.Round(turn*256)) & 255)
}

// useExit uses the exit that the player has asked for, once the character
// stands on it.
func (game *Game) useExit(character *character) bool {
	use := character.use
	if use == nil {
		return false
	}
	if at := character.at.Tile(); character.level != use.exit.Level || at.X != int64(use.exit.X) || at.Y != int64(use.exit.Y) {
		if game.tick >= use.until {
			character.use = nil
		}
		return false
	}
	character.use = nil
	return game.leaveBy(character, func(exit world.Exit) bool { return !exit.Hidden })
}

// leaveBy uses the first exit of the character's tile that will do. One that
// leads into something solid does nothing.
func (game *Game) leaveBy(character *character, use func(world.Exit) bool) bool {
	places, at := game.options.World, character.at.Tile()
	spot := places.Level(character.plane, character.level).Spot(at.X, at.Y)
	if spot == nil {
		return false
	}
	for _, exit := range spot.Exits {
		if !use(exit) {
			continue
		}
		to := exit.To
		target := ground{game: game, level: places.Level(to.Plane, to.Level)}
		tile := target.WalkTile(to.Tile())
		if tile.Solid {
			continue
		}
		if character.plane != to.Plane {
			character.arrive()
		}
		character.standUp()
		character.jumped = true
		character.plane, character.level = to.Plane, to.Level
		character.at = walk.Position{X: int64(to.X), Y: int64(to.Y), Z: tile.Height}
		character.moved = true
		character.use = nil
		game.reach(character)
		return true
	}
	return false
}

// arrive begins a new picture, because the character is on another plane now.
// It ends the fight.
func (character *character) arrive() {
	character.view.arrives = true
	character.taken = nil
	character.hero.target, character.hero.attacks = nil, false
	character.interrupt()
	character.hero.stillUntil = 0
}

func (game *Game) open(spot *world.Spot) {
	if _, open := game.doors[spot]; !open {
		game.doorsChanged = true
		game.doors[spot] = game.closesAt(spot)
	}
}

func (game *Game) closesAt(spot *world.Spot) uint32 {
	return game.tick + uint32(spot.StaysOpen/TickTime) + closingTicks
}

// closeDoors closes doors whose time is over. Its time starts again while
// somebody is in the way.
func (game *Game) closeDoors() {
	for spot, closes := range game.doors {
		if game.tick < closes {
			continue
		}
		if game.isInTheWay(spot) {
			game.doors[spot] = game.closesAt(spot)
			continue
		}
		delete(game.doors, spot)
		game.doorsChanged = true
	}
}

func (game *Game) isInTheWay(spot *world.Spot) bool {
	for _, character := range game.everybody {
		if character.plane == spot.Plane && character.level == spot.Level && character.isAt(spot) {
			return true
		}
	}
	return false
}

// isAt says whether the character's body is on the tile of a spot, or touches
// it.
func (character *character) isAt(spot *world.Spot) bool {
	away := func(at int64, tile int32) int64 {
		from := int64(tile) * walk.UnitsPerTile
		return max(from-at, at-from-walk.UnitsPerTile, 0)
	}
	x, y, reach := away(character.at.X, spot.X), away(character.at.Y, spot.Y), int64(bodyUnits)
	return x*x+y*y <= reach*reach
}
