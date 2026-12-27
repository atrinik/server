package game

import (
	"cmp"
	"slices"

	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/sight"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

const (
	// sightTiles is how far one sees, from one centre to the other, and
	// sightLevels how many levels up and down.
	sightTiles  = 18
	sightLevels = 6
	// stoppedTicks is after how many ticks without a step a character has
	// stopped.
	stoppedTicks = 5
)

// Update is what a player is told after a tick, in the order of the fields.
type Update struct {
	Tick    uint32
	Fight   *Fight
	Died    *Died
	Arrived *Arrived
	// Calendar is there after an Arrived.
	Calendar *CalendarTold
	// Chunks lists what is new or different. One without names is gone.
	Chunks  []world.Chunk
	Weather *WeatherTold
	Flashes []Flash
	Called  []CallTold
	Place   *world.Place
	Sight   *Sight
	// Inventory is what has changed about what the player has. Closed is the
	// number of what is not open any more, or 0, and Contents what has changed
	// in what is open now.
	Inventory *Inventory
	Own       *OwnState
	Targeted  *Target
	Closed    uint32
	Contents  *Contents
	Journal   *JournalChange
	Trade     *TradeChange
	// TradeEnded: the trade window that was open is closed.
	TradeEnded bool
	Lines      []Line
	Speech     *Speech
	// TalkEnded: the talk that was open is over.
	TalkEnded bool
	// Later are answers to shots and spells that have waited. They come before
	// Answer.
	Later  []Answer
	Answer *Answer
	// Self is where the player's character is.
	Self *Self
	// Moved is where others are who have moved.
	Moved []Other
	// Arrival and Sights are those of the positions.
	Arrival, Sights uint32
}

// Arrived starts the picture of a plane.
type Arrived struct {
	Self Self
	// Own is the number of the player's character.
	Own uint32
	// Speed is in tiles a step.
	Speed float64
}

// Self is where the player's character is, and after which step.
type Self struct {
	LastStep uint32
	Position world.Position
	// Arrival is the number of the Arrived this belongs to, and Sights how
	// many updates with a Sight came since.
	Arrival, Sights uint32
}

// Sight is what has changed in sight.
type Sight struct {
	// Own is the player's character, if it is new or was moved.
	Own *Own
	// Others are new. Moved have stopped, or were moved in another way than by
	// walking. Gone are the numbers of those who are not in sight any more.
	Others []Newcomer
	Moved  []Other
	Gone   []uint32
	// Tiles are doors, tiles that stop this player, and exits that take players
	// along.
	Tiles []TileState
	// Things are chests and items that are new or have changed.
	Things []Thing
	// Speed is there if it changes.
	Speed *SpeedChange
	// Health is that of others about whom nothing else is new.
	Health []Health
	// Figures and Conditions are for whoever only looks different now, the
	// player's character included.
	Figures    []NewFigure
	Conditions []NewConditions
	// Sitting is for whoever has only sat down or stood up, the same.
	Sitting []NewSitting
}

// NewFigure is what somebody looks like now.
type NewFigure struct {
	ID     uint32
	Figure *items.Figure
}

// NewConditions are all that somebody has now.
type NewConditions struct {
	ID         uint32
	Conditions Conditions
}

// Health is that of somebody, in steps of 5 percent.
type Health struct {
	ID      uint32
	Percent uint8
}

// Own is the player's character.
type Own struct {
	ID       uint32
	New      bool
	Position world.Position
	Facing   uint8
	// Name and Look are there if it is new.
	Name string
	Look uint16
	// Figure is nil if the page does not know about it.
	Figure     *items.Figure
	Conditions Conditions
	Sitting    Sitting
}

// TileState is how a tile differs from its piece.
type TileState struct {
	Tile    Tile
	Door    bool
	Open    bool
	Blocked bool
	// TakesAlong: the player has seen an exit here that takes along whoever steps on it.
	TakesAlong bool
}

func (update *Update) isEmpty() bool {
	return update.Arrived == nil && len(update.Chunks) == 0 && update.Calendar == nil && update.Weather == nil && len(update.Flashes) == 0 && len(update.Called) == 0 && update.Place == nil && update.Sight == nil &&
		update.Fight == nil && update.Died == nil && update.Own == nil && update.Targeted == nil && update.Inventory == nil && update.Closed == 0 && update.Contents == nil && update.Answer == nil && len(update.Later) == 0 &&
		update.Journal == nil && len(update.Lines) == 0 && update.Speech == nil && !update.TalkEnded && update.Trade == nil && !update.TradeEnded && !update.hasPositions()
}

func (update *Update) hasPositions() bool { return update.Self != nil || len(update.Moved) > 0 }

func (update *Update) positions() int {
	if update.Self != nil {
		return len(update.Moved) + 1
	}
	return len(update.Moved)
}

// size is about how many bytes the update has as messages.
func (update *Update) size() int {
	bytes := 0
	for _, chunk := range update.Chunks {
		bytes += 16 + 18*len(chunk.Names)
	}
	if update.Sight != nil {
		// Whoever is new comes with names.
		bytes += 32 + 20*len(update.Sight.Tiles) + 96*len(update.Sight.Others) + 32*len(update.Sight.Moved) + 4*len(update.Sight.Gone) + 96*len(update.Sight.Things) + 8*len(update.Sight.Health)
	}
	if sight := update.Sight; sight != nil {
		for index := range sight.Others {
			if figure := sight.Others[index].Figure; figure != nil {
				bytes += figure.Bytes
			}
		}
		for index := range sight.Figures {
			bytes += FigureBytes(sight.Figures[index].Figure)
		}
		bytes += 16*len(sight.Conditions) + SittingBytes*len(sight.Sitting)
	}
	if update.Fight != nil {
		bytes += 24*len(update.Fight.Hits) + 12*len(update.Fight.Acts) + 64*len(update.Fight.Shots)
	}
	if update.Own != nil {
		bytes += 64 + 32*len(update.Own.Facts) + 128*(len(update.Own.Skills)+len(update.Own.Effects)+len(update.Own.Slots))
		for index := range update.Own.Spells {
			bytes += 64 + len(update.Own.Spells[index].Text)
		}
	}
	// A player gets a whole list, or many items at once, only for an answer, and
	// there is only one answer at a time.
	if update.Contents != nil && update.Answer == nil {
		bytes += 32 + 96*len(update.Contents.Items) + 4*len(update.Contents.Gone)
	}
	if update.Trade != nil && update.Answer == nil {
		bytes += 64 + 160*len(update.Trade.Offers) + 12*len(update.Trade.Prices) + 4*(len(update.Trade.Gone)+len(update.Trade.NoPrices))
	}
	for index := range update.Lines {
		bytes += 64 + len(update.Lines[index].Text)
	}
	if update.Arrived != nil || update.Place != nil {
		bytes += 256
	}
	if update.Calendar != nil {
		bytes += 48 * len(update.Calendar.Months)
	}
	if update.Weather != nil {
		bytes += update.Weather.size()
	}
	bytes += 48 * len(update.Flashes)
	for index := range update.Called {
		bytes += 16 + len(update.Called[index].Area) + len(update.Called[index].By)
	}
	return bytes
}

// view is what a connection has been told.
type view struct {
	arrives bool // to be told everything anew

	arrival, sights, lastID uint32
	own                     uint32
	told                    world.Position // where the last Sight or Arrived had the character

	tile    world.Position        // of the last look around, on the corner of its tile
	center  Tile                  // its chunk
	rooms   int                   // how many the player had found then
	chunks  map[Tile][]world.Name // by level and chunk
	areas   []int                 // those of the weather in the chunks
	place   world.Place
	tiles   map[*world.Spot]TileState
	hasMore bool

	others []other // by number
	// figure and conditions are the player's own, as they were told.
	figure     uint64
	conditions Conditions
	sits       Sitting // the same
	// room is how many bytes this update may still have for what is new or looks
	// different in sight. isBehind: only creatures come now.
	room     int
	isBehind bool
	level    int64 // that of the player, for which their danger was told

	// piles are those in sight, by the number of the pile. morePiles: there are
	// more to tell of. All were looked at from pilesFrom, with pilesRooms rooms
	// found.
	piles      []shownPile
	pilesFrom  Tile
	pilesRooms int
	morePiles  bool
	open       *opened
	closed     uint32 // the thing that was closed, until the player knows
}

// tell says to every player what has changed since the last tick. In a crowd
// the longest part is about the others, so a few goroutines share that one.
func (game *Game) tell() {
	game.updates = slices.Grow(game.updates[:0], len(game.characters))[:len(game.characters)]
	for index, player := range game.characters {
		if player.visit != nil {
			game.contain(player, func(player *character) { game.updates[index] = game.tellPlace(player) })
		}
	}
	game.share(func(looker, index int) {
		if player := game.characters[index]; player.visit != nil {
			// Contained here, so that the place of a mistake can be reported.
			game.contain(player, func(player *character) { game.tellOthers(player, &game.updates[index], &game.desks[looker]) })
		}
	})
	for index, player := range game.characters {
		if player.visit != nil {
			game.contain(player, func(player *character) { game.tellRest(player, &game.updates[index]) })
		}
	}
	clear(game.updates)
}

// tellPlace begins an update with what has happened to a player, and where the
// player is.
func (game *Game) tellPlace(character *character) Update {
	view, update := &character.view, Update{Tick: game.tick}
	position := character.position()
	game.tellFight(character, &update)
	if view.arrives {
		*view = viewAfter(view)
		view.told = position
		character.own.target = Target{}
		character.settleSpeed()
		update.Arrived = &Arrived{Self: character.self(), Own: view.own, Speed: game.speeds[character.slow]}
		own := &Own{ID: view.own, New: true, Position: position, Facing: character.facing, Name: character.name, Look: character.look}
		if character.seesFigures {
			own.Figure, own.Conditions = character.sees(character.ownFigure), character.conditions
			view.figure, view.conditions = own.Figure.Print, own.Conditions
		}
		if character.rest.seesResting {
			own.Sitting, view.sits = character.sits, character.sits
		}
		update.sight().Own = own
	}
	corner := position
	corner.X, corner.Y = corner.X&^(walk.UnitsPerTile-1), corner.Y&^(walk.UnitsPerTile-1)
	hasMoved := corner != view.tile
	if hasMoved {
		view.tile = corner
		for _, room := range game.options.World.RoomsAt(position) {
			if !slices.Contains(character.found, room) {
				character.found = append(character.found, room)
				character.unsavedRooms++
			}
		}
		game.tellPieces(character, &update)
		if place := game.options.World.PlaceAt(position); place != view.place || update.Arrived != nil {
			view.place = place
			update.Place = &place
		}
	}
	game.tellWeather(character, &update)
	if hasMoved || game.doorsChanged || game.sightChanged || view.hasMore {
		game.tellTiles(character, &update)
	}
	stopped := character.hasStopped()
	if update.Arrived == nil && (character.jumped || stopped && view.told != position) {
		update.sight().Own = &Own{ID: view.own, Position: position, Facing: character.facing}
		view.told = position
	}
	game.tellOwnLook(character, &update)
	return update
}

// tellRest ends the update after all that is about others, and hands it over.
func (game *Game) tellRest(character *character, update *Update) {
	view := &character.view
	game.tellPiles(character, update)
	if update.Sight != nil {
		slices.Sort(update.Sight.Gone) // keep searches in it.
	}
	if character.newSpeed != nil {
		update.sight().Speed, character.newSpeed = character.newSpeed, nil
	}
	game.tellItems(character, update)
	game.tellOwn(character, update)
	game.tellTrade(character, update)
	game.tellStory(character, update)
	if update.Sight != nil {
		view.sights++
	}
	if character.visit.takeAsked() || character.moved {
		self := character.self()
		update.Self = &self
	}
	update.Arrival, update.Sights = view.arrival, view.sights
	if !update.isEmpty() {
		character.visit.give(*update)
		character.isTold = true
	}
}

// viewAfter is the empty view for the next Arrived. Numbers are never used
// twice.
func viewAfter(last *view) view {
	return view{
		arrival: last.arrival + 1, lastID: last.lastID + 1, own: last.lastID + 1,
		chunks: make(map[Tile][]world.Name), tiles: make(map[*world.Spot]TileState),
	}
}

func (character *character) self() Self {
	return Self{LastStep: character.lastStep, Position: character.position(), Arrival: character.view.arrival, Sights: character.view.sights}
}

func (update *Update) sight() *Sight {
	if update.Sight == nil {
		update.Sight = &Sight{}
	}
	return update.Sight
}

// tellPieces lists the pieces around the player that are new, and the chunks
// that are gone.
func (game *Game) tellPieces(character *character, update *Update) {
	view := &character.view
	position := character.position()
	center := chunkOf(Tile{position.Level, position.X >> 10, position.Y >> 10})
	if update.Arrived == nil && center == view.center && len(character.found) == view.rooms {
		return
	}
	view.center, view.rooms = center, len(character.found)
	around := game.options.World.Around(position, character.found)
	near := make(map[Tile]bool, len(around))
	for _, chunk := range around {
		at := Tile{chunk.Level, chunk.X, chunk.Y}
		near[at] = true
		if !slices.Equal(view.chunks[at], chunk.Names) {
			view.chunks[at] = chunk.Names
			update.Chunks = append(update.Chunks, chunk)
		}
	}
	var gone []Tile
	for at := range view.chunks {
		if !near[at] {
			gone = append(gone, at)
		}
	}
	slices.SortFunc(gone, func(a, b Tile) int {
		return cmp.Or(cmp.Compare(a.Level, b.Level), cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X))
	})
	for _, at := range gone {
		delete(view.chunks, at)
		update.Chunks = append(update.Chunks, world.Chunk{Level: at.Level, X: at.X, Y: at.Y})
	}
	// What was said about the tiles of a chunk goes with it.
	for spot := range view.tiles {
		if !near[chunkOf(Tile{spot.Level, spot.X, spot.Y})] {
			delete(view.tiles, spot)
		}
	}
}

func chunkOf(tile Tile) Tile { return Tile{tile.Level, tile.X >> 5, tile.Y >> 5} }

// tellTiles tells of doors, barriers and exits in sight that are new or have
// changed.
func (game *Game) tellTiles(character *character, update *Update) {
	view, places := &character.view, game.options.World
	view.hasMore = false
	at := character.at.Tile()
	eye := sight.Point{Layer: character.level, X: character.at.X, Y: character.at.Y}
	grid, own := game.gridOf(character.plane), game.sightOf(character)
	for number := character.level - sightLevels; number <= character.level+sightLevels; number++ {
		level := grid.at(number).level
		level.Spots(at.X-sightTiles, at.Y-sightTiles, at.X+sightTiles, at.Y+sightTiles, func(spot *world.Spot) {
			center := sight.Center(spot.Level, int64(spot.X), int64(spot.Y))
			x, y := center.X-eye.X, center.Y-eye.Y
			if reach := min(own, game.sightAt(character.plane, spot.Level, walk.TileXY{X: int64(spot.X), Y: int64(spot.Y)})) * walk.UnitsPerTile; x*x+y*y > reach*reach {
				return
			}
			told, known := view.tiles[spot]
			state, differs := game.stateOf(spot, level)
			state.TakesAlong = told.TakesAlong || spot.TakesAlong() && grid.showsExit(eye, spot, character.found)
			if !differs && !state.TakesAlong || known && told == state {
				return
			}
			if !places.Shows(spot, character.found) || !grid.isSeen(eye, spot, character.found) {
				return
			}
			if update.Sight != nil && len(update.Sight.Tiles) >= game.mostTiles {
				view.hasMore = true
				return
			}
			view.tiles[spot] = state
			update.sight().Tiles = append(update.sight().Tiles, state)
		})
	}
}

// stateOf says how a tile differs from its piece, if a player may know. What
// is in a passage stays unsaid, because that would give the passage away.
func (game *Game) stateOf(spot *world.Spot, level *world.Level) (state TileState, differs bool) {
	state.Tile = Tile{spot.Level, spot.X, spot.Y}
	switch {
	case spot.Secret:
		return state, false
	case spot.Door != world.NoDoor:
		state.Door, state.Open = true, game.isOpen(spot)
		state.Blocked = spot.Barred || spot.Door == world.Moved && !state.Open
		return state, true
	default:
		state.Blocked = spot.Barred
		return state, spot.Barred && !level.Cell(int64(spot.X), int64(spot.Y)).Solid
	}
}

// sightGrid is what stops sight on a plane.
type sightGrid struct {
	game  *Game
	name  string
	plane world.Plane
	// layers are the levels asked for lately, by their number. Sight spans fewer
	// than there is room for.
	layers [16]layer
}

// layer is a level of a sightGrid.
type layer struct {
	isSet  bool
	number int32
	level  *world.Level
	lookup world.Lookup
}

func (layer *layer) isClear(fromX, fromY, toX, toY int64) bool {
	return layer.lookup.IsClear(layer.level, fromX, fromY, toX, toY)
}

// gridOf returns the last one again if it is of this plane. It depends on
// nothing that changes.
func (game *Game) gridOf(plane string) *sightGrid {
	return game.gridIn(&game.grid, plane)
}

// gridIn is gridOf for a goroutine with a grid of its own.
func (game *Game) gridIn(grid **sightGrid, plane string) *sightGrid {
	if *grid == nil || (*grid).name != plane {
		*grid = &sightGrid{game: game, name: plane, plane: game.options.World.Plane(plane)}
	}
	return *grid
}

// at returns a level.
func (grid *sightGrid) at(number int32) *layer {
	layer := &grid.layers[number&int32(len(grid.layers)-1)]
	if layer.number != number || !layer.isSet {
		layer.isSet, layer.number, layer.level, layer.lookup = true, number, grid.plane[number], world.Lookup{}
	}
	return layer
}

func (grid *sightGrid) cell(number int32, x, y int64) *world.Cell {
	layer := grid.at(number)
	return layer.lookup.Cell(layer.level, x, y)
}

// isSeen says whether one sees a tile, or a tile beside it from which one
// would. A door in the side wall of a corridor is seen from the whole
// corridor, though the wall is in the way of its middle. A tile in a hidden room counts only
// if the player has found the room, or the door would hint at it.
func (grid *sightGrid) isSeen(eye sight.Point, spot *world.Spot, found []int) bool {
	x, y := int64(spot.X), int64(spot.Y)
	if sight.Clear(grid, eye, sight.Center(spot.Level, x, y)) {
		return true
	}
	for _, side := range [...][2]int64{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
		x, y := x+side[0], y+side[1]
		if grid.Ground(spot.Level, x, y) && !grid.Opaque(spot.Level, x, y) && sight.Clear(grid, eye, sight.Center(spot.Level, x, y)) &&
			grid.game.options.World.IsKnown(grid.name, spot.Level, x, y, found) {
			return true
		}
	}
	return false
}

// showsExit says whether one sees the exit on a tile. That is stricter than
// isSeen: the tile itself has to be in sight, with no closed door on it, and in
// no hidden room that the player has not found.
func (grid *sightGrid) showsExit(eye sight.Point, spot *world.Spot, found []int) bool {
	x, y := int64(spot.X), int64(spot.Y)
	return !grid.Opaque(spot.Level, x, y) && grid.game.options.World.IsKnown(grid.name, spot.Level, x, y, found) &&
		sight.Clear(grid, eye, sight.Center(spot.Level, x, y))
}

func (grid *sightGrid) Opaque(number int32, x, y int64) bool {
	cell := grid.cell(number, x, y)
	return cell.Opaque || cell.OpaqueDoor && !grid.game.isOpen(grid.at(number).level.Spot(x, y))
}

func (grid *sightGrid) Ground(number int32, x, y int64) bool { return grid.cell(number, x, y).Ground }
