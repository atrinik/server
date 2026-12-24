// Package world holds what players may know of the world: pieces cut from a
// compiled pack, and where each belongs. It never changes after loading.
package world

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/atrinik/protocol/play"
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

func (position Position) tile() twpiece.Tile {
	at := walk.Position{X: int64(position.X), Y: int64(position.Y)}.Tile()
	return twpiece.Tile{Plane: position.Plane, Layer: position.Level, X: at.X, Y: at.Y}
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
	start  Position
	place  Place
}

// Load checks a pack, cuts it into pieces and finds the hidden rooms. Its
// errors are for the operator only.
func Load(ctx context.Context, path string) (*World, error) {
	var world *World
	err := cut(ctx, path, func(pack *twpack.Pack, start twpiece.Tile, cut *twpiece.World) error {
		var err error
		world, err = arrange(ctx, pack, start, cut)
		return err
	})
	if err != nil {
		return nil, err
	}
	return world, nil
}

// Secrets says what is hidden in a pack, so that mistakes can be found. Only
// the operator may see it.
func Secrets(ctx context.Context, path string) (rooms []twpiece.Room, report twpiece.Report, err error) {
	err = cut(ctx, path, func(_ *twpack.Pack, _ twpiece.Tile, cut *twpiece.World) error {
		rooms, report = cut.Rooms, cut.Report
		return nil
	})
	return rooms, report, err
}

// cut checks and cuts a pack, and uses the result while the pack is open.
func cut(ctx context.Context, path string, use func(*twpack.Pack, twpiece.Tile, *twpiece.World) error) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("the world cannot be loaded: %w", err)
		}
	}()
	rules, err := twpiece.ParseRules(rulesDocument)
	if err != nil {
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
	world, err := twpiece.Cut(ctx, pack, rules)
	if err != nil {
		return err
	}
	// A rule for a field that nothing has hides nothing. It is probably
	// misspelled, or the field has a new name.
	if unused := world.Report.UnusedFields; len(unused) > 0 {
		return fmt.Errorf("nothing in the pack has these fields of the piece rules: %q", unused)
	}
	return use(pack, rules.Starts[0], world)
}

func arrange(ctx context.Context, pack *twpack.Pack, start twpiece.Tile, cut *twpiece.World) (*World, error) {
	cut.Report = twpiece.Report{} // It names secrets.
	world := &World{cut: cut, pieces: make(map[Name]Piece), chunks: make(map[twpiece.Position][]placed)}
	if err := world.add(cut.Pieces, ordinary); err != nil {
		return nil, err
	}
	for index, room := range cut.Rooms {
		if err := world.add(room.Pieces, index); err != nil {
			return nil, err
		}
	}
	world.start = Position{Plane: start.Plane, Level: start.Layer, X: middle(start.X), Y: middle(start.Y)}
	var err error
	world.place, err = findPlace(ctx, pack, start)
	return world, err
}

// middle is the middle of a tile. The chunk of the tile was checked.
func middle(tile int64) int32 { return int32(tile*walk.UnitsPerTile + walk.UnitsPerTile/2) }

func (world *World) add(pieces []twpiece.Placed, room int) error {
	const lastChunk = play.MaximumTile / ChunkTiles
	for _, piece := range pieces {
		at := piece.Position
		if min(at.CX, at.CY) < -lastChunk-1 || max(at.CX, at.CY) > lastChunk || len(at.Plane) > play.MaximumTextBytes {
			return errors.New("a chunk is further away, or a plane's name longer, than browsers can be told")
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

// findPlace reads the zone of a tile. The pack has been verified.
func findPlace(ctx context.Context, pack *twpack.Pack, tile twpiece.Tile) (Place, error) {
	chunk, found, err := pack.Chunk(ctx, tile.Plane, tile.Layer, tile.X>>5, tile.Y>>5)
	if err != nil || !found {
		return Place{}, errors.Join(errors.New("the start has no chunk"), err)
	}
	zone := ""
	if cell := chunk.Zones[tile.Y&31*ChunkTiles+tile.X&31]; cell != 0 {
		if zone, _, err = pack.String(ctx, chunk.Palette[cell-1]); err != nil {
			return Place{}, err
		}
	} else {
		plane, _, err := pack.Plane(ctx, tile.Plane)
		if err != nil {
			return Place{}, err
		}
		var document struct {
			DefaultZone string `json:"default_zone"`
		}
		if err := json.Unmarshal([]byte(plane.Document), &document); err != nil {
			return Place{}, err
		}
		zone = document.DefaultZone
	}
	var place Place
	// A zone has the music of the one around it, unless it has its own. The
	// name is that of the innermost zone with one.
	for zone != "" && (place.Name == "" || place.Music == "") {
		row, found, err := pack.Zone(ctx, tile.Plane, zone)
		if err != nil || !found {
			return Place{}, errors.Join(errors.New("the start's zone is not there"), err)
		}
		var document struct {
			Name       string `json:"name"`
			Properties struct {
				Music string `json:"music"`
			} `json:"properties"`
		}
		if err := json.Unmarshal([]byte(row.Document), &document); err != nil {
			return Place{}, err
		}
		place = Place{cmp.Or(place.Name, document.Name), cmp.Or(place.Music, document.Properties.Music)}
		zone = row.Parent
	}
	if max(len(place.Name), len(place.Music)) > play.MaximumTextBytes {
		return Place{}, errors.New("the name or music of the start is too long")
	}
	return place, nil
}

// Start is where players begin.
func (world *World) Start() Position { return world.start }

// StartPlace is the place where players begin.
func (world *World) StartPlace() Place { return world.place }

// Piece returns a piece. It also finds those of hidden rooms: a name can be
// known only to who was told it, or already has the content.
func (world *World) Piece(name Name) (Piece, bool) {
	piece, found := world.pieces[name]
	return piece, found
}

// Around lists the pieces around a player, near ones first. Of hidden rooms it
// has only the one that the player is in.
func (world *World) Around(position Position) []Chunk {
	tile := position.tile()
	inside, isHidden := world.cut.RoomAt(tile)
	if !isHidden {
		inside = ordinary
	}
	var chunks []Chunk
	center := twpiece.Position{Plane: tile.Plane, Layer: tile.Layer, CX: tile.X >> 5, CY: tile.Y >> 5}
	for level := -reachLevels; level <= reachLevels; level++ {
		for y := -reachChunks; y <= reachChunks; y++ {
			for x := -reachChunks; x <= reachChunks; x++ {
				at := center
				at.Layer, at.CX, at.CY = at.Layer+int32(level), at.CX+int64(x), at.CY+int64(y)
				var names []Name
				for _, piece := range world.chunks[at] {
					if piece.room == ordinary || piece.room == inside {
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
