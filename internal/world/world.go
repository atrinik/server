// Package world holds what players may know of the world: pieces cut from a
// compiled pack, and where each belongs. It never changes after loading.
package world

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"slices"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/looks"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/trade"
	"github.com/seraphinastudios/tilewright-world/go/twpack"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

// rulesDocument says what may be sent. Whatever it does not list stays here.
//
//go:embed rules.json
var rulesDocument []byte

const (
	// ChunkTiles is how long and wide a chunk is.
	ChunkTiles = 32

	// tileBits is that of walk.UnitsPerTile.
	tileBits = 10

	// A player is told of the pieces this many chunks each way, and levels up
	// and down.
	reachChunks = 2
	reachLevels = 6

	// The converted world has 6 MB and decodes to far less than this.
	maximumPackBytes    = 1 << 30
	maximumDecodedBytes = 4 << 30
)

// Name is the name of a piece.
type Name = twpiece.Name

// Position is a place in the world. X and Y count 1/1024 tile.
type Position struct {
	Plane string
	Level int32
	X, Y  int32
}

// Tile returns the tile that holds the position.
func (position Position) Tile() (x, y int64) {
	return int64(position.X >> tileBits), int64(position.Y >> tileBits)
}

func (position Position) tile() twpiece.Tile {
	x, y := position.Tile()
	return twpiece.Tile{Plane: position.Plane, Layer: position.Level, X: x, Y: y}
}

// Place is what a player is told about where they are. Either may be empty.
type Place struct{ Name, Music string }

// Chunk lists the pieces of one chunk. Where several hold the same tile, the
// last one counts.
type Chunk struct {
	Level int32
	X, Y  int32
	Names []Name
}

// Piece is a piece's data.
type Piece struct{ Plain, Gzip []byte }

type placed struct {
	name Name
	room int // the hidden room it belongs to, or ordinary
}

const ordinary = -1

// World is a loaded world. It may be used from several goroutines.
type World struct {
	cut    *twpiece.World
	pieces map[Name]Piece
	chunks map[twpiece.Position][]placed
	planes map[string]Plane
	places []Place
	spawns []Spawn
	items  *items.Catalog
	// itemLooks is what others see of items.
	itemLooks *items.Looks
	chests    []Chest
	loose     []Loose
	looks     []Look // by number; the first is empty
	// players are what a player can look like, by name.
	players []PlayerLook
	// peoples are nil if the world does not say what players can choose, and
	// offers are for browsers.
	peoples map[uint32]*looks.People
	offers  []*playv1alpha1.PeopleChoices
	start   Position
	levels  fight.Levels
	skills  []Skill
	unarmed fight.Weapon
	poison  Look
	stories *story.Book
	trades  map[string]*trade.Trade
	// marks has the tiles of all things that an item can be used on, each with
	// the hidden rooms that show it, or ordinary.
	marks map[mark]map[twpiece.Tile][]int
	// beginning is where new characters begin.
	beginning Position
	climate   climate
}

// island is where new characters begin in a world that has it: on Sam's ship,
// from which they get to Brynknot with a quest.
var island = twpiece.Tile{Plane: "deserted_tutorial_island.ship_lower_deck", X: 1, Y: 2}

// Brynknot is the start of every world, and where new characters begin without
// the island.
func Brynknot() *twpiece.Tile { return &twpiece.Tile{Plane: "overworld", X: 36, Y: 1651} }

// Load checks a pack, cuts it into pieces and finds the hidden rooms. Its
// errors are for the operator only.
func Load(ctx context.Context, path string) (*World, error) { return LoadFrom(ctx, path, nil) }

// LoadFrom is Load, but new characters begin on another tile, unless that is
// nil. It has to be known before, because whatever nobody can get to is a hidden
// room.
func LoadFrom(ctx context.Context, path string, beginning *twpiece.Tile) (*World, error) {
	var world *World
	err := cut(ctx, path, beginning, island, func(pack *twpack.Pack, rules *twpiece.Rules, cut *twpiece.World) error {
		var err error
		world, err = arrange(ctx, pack, rules, cut)
		return err
	})
	if err != nil {
		return nil, err
	}
	return world, nil
}

// Secrets says what is hidden in a pack, so that mistakes can be found. Only
// the operator may see it.
func Secrets(ctx context.Context, path string, beginning *twpiece.Tile) (rooms []twpiece.Room, report twpiece.Report, err error) {
	err = cut(ctx, path, beginning, island, func(_ *twpack.Pack, _ *twpiece.Rules, cut *twpiece.World) error {
		rooms, report = cut.Rooms, cut.Report
		return nil
	})
	return rooms, report, err
}

// cut checks and cuts a pack, and uses the result while the pack is open. Without
// a beginning it is the usual one, if the pack has its plane.
func cut(ctx context.Context, path string, beginning *twpiece.Tile, usual twpiece.Tile, use func(*twpack.Pack, *twpiece.Rules, *twpiece.World) error) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("the world cannot be loaded: %w", err)
		}
	}()
	rules, err := twpiece.ParseRules(rulesDocument)
	if err != nil {
		return err
	}
	if err := checkRules(rules); err != nil {
		return err
	}
	limits := twpack.Limits{MaxPackBytes: maximumPackBytes, MaxDecodedBytes: maximumDecodedBytes}
	pack, err := twpack.Open(ctx, path, limits)
	if err != nil {
		return err
	}
	defer pack.Close()
	if _, err := pack.Verify(ctx, limits); err != nil {
		return err
	}
	if err := addWeatherRules(ctx, pack, rules); err != nil {
		return err
	}
	if beginning == nil {
		// Small worlds for tests and older ones do not have the island.
		if _, isThere, err := pack.Plane(ctx, usual.Plane); err != nil {
			return err
		} else if isThere {
			beginning = &usual
		}
	}
	if beginning != nil {
		rules.Starts = append(rules.Starts, *beginning)
	}
	world, err := twpiece.Cut(ctx, pack, rules)
	if err != nil {
		return err
	}
	// A rule for a field that nothing has hides nothing. It is probably
	// misspelled, or the field has a new name.
	if unused := world.Report.UnusedFields; len(unused) > 0 {
		return fmt.Errorf("nothing in the pack has these fields of the piece rules: %q", unused)
	}
	return use(pack, rules, world)
}

func arrange(ctx context.Context, pack *twpack.Pack, rules *twpiece.Rules, cut *twpiece.World) (*World, error) {
	cut.Report = twpiece.Report{} // It names secrets.
	world := &World{cut: cut, pieces: make(map[Name]Piece), chunks: make(map[twpiece.Position][]placed), planes: make(map[string]Plane), looks: make([]Look, 1)}
	if err := world.add(cut.Pieces, ordinary); err != nil {
		return nil, err
	}
	for index, room := range cut.Rooms {
		if err := world.add(room.Pieces, index); err != nil {
			return nil, err
		}
	}
	surveyor := &surveyor{ctx: ctx, pack: pack, rules: rules, world: world, strings: make(map[uint32]string),
		definitions: make(map[string]*definition), zones: make(map[levelZone]uint16), placeIndex: make(map[Place]uint16),
		lookIndex: make(map[Look]uint16), factions: make(map[string]*bool), corpses: make(map[string]uint16)}
	if err := surveyor.readStories(); err != nil {
		return nil, err
	}
	if err := surveyor.readItems(); err != nil {
		return nil, err
	}
	if err := surveyor.readItemLooks(); err != nil {
		return nil, err
	}
	if err := world.stories.CheckGifts(); err != nil {
		return nil, err
	}
	if err := surveyor.prepareTrades(); err != nil {
		return nil, err
	}
	if err := surveyor.readLevels(); err != nil {
		return nil, err
	}
	if err := surveyor.readWeather(); err != nil {
		return nil, err
	}
	if err := surveyor.survey(); err != nil {
		return nil, err
	}
	if err := surveyor.findSky(); err != nil {
		return nil, err
	}
	if err := world.checkAreas(); err != nil {
		return nil, err
	}
	if err := world.checkMarks(); err != nil {
		return nil, err
	}
	if err := world.addShownMarks(); err != nil {
		return nil, err
	}
	if err := world.stories.Moves(world.checkMove); err != nil {
		return nil, err
	}
	if err := surveyor.findPlayers(); err != nil {
		return nil, err
	}
	if err := surveyor.readChoices(); err != nil {
		return nil, err
	}
	start, beginning := rules.Starts[0], rules.Starts[len(rules.Starts)-1]
	world.start, world.beginning = At(start.Plane, start.Layer, start.X, start.Y), At(beginning.Plane, beginning.Layer, beginning.X, beginning.Y)
	return world, world.checkBeginning()
}

// At is the middle of a tile.
func At(plane string, level int32, x, y int64) Position {
	return Position{Plane: plane, Level: level, X: middle(x), Y: middle(y)}
}

// middle is the middle of a tile. The chunk of the tile was checked.
func middle(tile int64) int32 { return int32(tile*walk.UnitsPerTile + walk.UnitsPerTile/2) }

func (world *World) add(pieces []twpiece.Placed, room int) error {
	for _, piece := range pieces {
		at := piece.Position
		if isFar(at.CX, at.CY) {
			return errFar
		}
		if len(at.Plane) > play.MaximumTextBytes {
			return errors.New("the name of a plane is longer than browsers can be told")
		}
		world.chunks[at] = append(world.chunks[at], placed{piece.Name, room})
		if _, known := world.pieces[piece.Name]; known {
			continue
		}
		plain := world.cut.Data(piece.Name)
		packed, err := compress(plain)
		if err != nil {
			return err
		}
		world.pieces[piece.Name] = Piece{Plain: plain, Gzip: packed}
	}
	return nil
}

func compress(data []byte) ([]byte, error) {
	var buffer bytes.Buffer
	writer, err := gzip.NewWriterLevel(&buffer, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := writer.Write(data); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return bytes.Clone(buffer.Bytes()), nil
}

// Start is where somebody gets who would be nowhere: whoever dies without a safe
// place, or was in a place that is gone.
func (world *World) Start() Position { return world.start }

// Beginning is where new characters begin: where LoadFrom was told, or on the
// Deserted Island, or at the start if the world has no such island.
func (world *World) Beginning() Position { return world.beginning }

func (world *World) checkBeginning() error {
	at := world.beginning
	x, y := at.Tile()
	level := world.Level(at.Plane, at.Level)
	if cell, spot := level.Cell(x, y), level.Spot(x, y); !cell.Ground || cell.Solid || spot != nil && (spot.Barred || spot.Door != NoDoor) {
		return fmt.Errorf("new characters cannot begin at %d,%d on level %d of %q, where nobody can stand", x, y, at.Level, at.Plane)
	}
	return nil
}

// Piece returns a piece. It also finds those of hidden rooms: a name can be
// known only to who was told it, or already has the content.
func (world *World) Piece(name Name) (Piece, bool) {
	piece, found := world.pieces[name]
	return piece, found
}

// IsKnown says whether a tile is in no hidden room, or in one that the player
// has found.
func (world *World) IsKnown(plane string, level int32, x, y int64, found []int) bool {
	room, isHidden := world.cut.RoomAt(twpiece.Tile{Plane: plane, Layer: level, X: x, Y: y})
	return !isHidden || slices.Contains(found, room)
}

// Room returns the hidden room that a tile is in, if it is in one.
func (world *World) Room(tile character.Tile) (int, bool) {
	return world.cut.RoomAt(twpiece.Tile{Plane: tile.Plane, Layer: tile.Level, X: tile.X, Y: tile.Y})
}

// RoomTile returns a tile of a hidden room. Unlike the room's number, it leads
// to the room in later versions of the world too.
func (world *World) RoomTile(room int) character.Tile {
	first := world.cut.Rooms[room].First
	return character.Tile{Plane: first.Plane, Level: first.Layer, X: first.X, Y: first.Y}
}

// RoomsAt returns the hidden rooms that somebody sees from inside or from the
// next tile, which is how one looks out of a passage.
func (world *World) RoomsAt(position Position) []int {
	var rooms []int
	for _, side := range [...][2]int64{{0, 0}, {-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
		tile := position.tile()
		tile.X, tile.Y = tile.X+side[0], tile.Y+side[1]
		if room, isHidden := world.cut.RoomAt(tile); isHidden && !slices.Contains(rooms, room) {
			rooms = append(rooms, room)
		}
	}
	return rooms
}

// Around lists the pieces around a player, near ones first. Of hidden rooms it
// has only those that the player has found.
func (world *World) Around(position Position, found []int) []Chunk {
	tile := position.tile()
	var chunks []Chunk
	center := twpiece.Position{Plane: tile.Plane, Layer: tile.Layer, CX: tile.X >> 5, CY: tile.Y >> 5}
	for level := -reachLevels; level <= reachLevels; level++ {
		for y := -reachChunks; y <= reachChunks; y++ {
			for x := -reachChunks; x <= reachChunks; x++ {
				at := center
				at.Layer, at.CX, at.CY = at.Layer+int32(level), at.CX+int64(x), at.CY+int64(y)
				var names []Name
				for _, piece := range world.chunks[at] {
					if piece.room == ordinary || slices.Contains(found, piece.room) {
						names = append(names, piece.name)
					}
				}
				if len(names) > 0 {
					chunks = append(chunks, Chunk{Level: at.Layer, X: int32(at.CX), Y: int32(at.CY), Names: names})
				}
			}
		}
	}
	distance := func(chunk Chunk) int64 {
		away := func(a, b int64) int64 { return max(a-b, b-a) }
		return away(int64(chunk.Level), int64(center.Layer)) + away(int64(chunk.X), center.CX) + away(int64(chunk.Y), center.CY)
	}
	slices.SortStableFunc(chunks, func(a, b Chunk) int { return cmp.Compare(distance(a), distance(b)) })
	return chunks
}
