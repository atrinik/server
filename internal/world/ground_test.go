package world

import (
	"context"
	"os"
	"testing"

	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

// disagreements compares what the server walks on with what the pieces tell
// browsers, tile by tile. Only a passage may differ.
func disagreements(t *testing.T, world *World) (differ, passages, tiles int) {
	t.Helper()
	for at, placements := range world.chunks {
		level := world.Level(at.Plane, at.Layer)
		for _, placed := range placements {
			piece, err := twpiece.Decode(world.pieces[placed.name].Plain)
			if err != nil {
				t.Fatal(err)
			}
			var cells [ChunkTiles * ChunkTiles]Cell
			add := func(tile int, look twpiece.Look) {
				found := verdict{ground: look.Tag == "ground", square: look.Body == twpiece.BodySquare, round: look.Body == twpiece.BodyRound, opaque: look.Opaque}
				if look.Tag == "door" {
					found.door = Touched
				}
				cells[tile].add(found)
			}
			for _, grid := range piece.Ground {
				for tile, look := range grid {
					if look != 0 {
						add(tile, piece.Looks[look-1])
						cells[tile].Ground = true
					}
				}
			}
			for _, thing := range piece.Things {
				add(int(thing.Tile), piece.Looks[thing.Look])
			}
			for tile, told := range cells {
				if !told.Ground {
					continue // Only a roof, or nothing.
				}
				told.Height = piece.Heights[tile]
				x, y := at.CX*ChunkTiles+int64(tile%ChunkTiles), at.CY*ChunkTiles+int64(tile/ChunkTiles)
				real := level.Cell(x, y)
				real.Spot = false
				tiles++
				if told == real {
					continue
				}
				if told.Solid && !real.Solid && told.Opaque == real.Opaque && told.Height == real.Height {
					passages++
					continue
				}
				if differ++; differ < 20 {
					t.Logf("%s,%d,%d,%d: browsers are told %+v, but it is %+v", at.Plane, at.Layer, x, y, told, real)
				}
			}
		}
	}
	return differ, passages, tiles
}

// TestServerAndPiecesAgree also takes the pack that ATRINIK_TEST_PACK names,
// to look for mistakes in the real world.
func TestServerAndPiecesAgree(t *testing.T) {
	t.Parallel()
	differ, passages, tiles := disagreements(t, loadTown(t))
	if differ != 0 || passages != 3 || tiles < 3000 {
		t.Error(differ, "differ,", passages, "passages,", tiles, "tiles")
	}
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		return
	}
	world, err := Load(context.Background(), pack)
	if err != nil {
		t.Fatal(err)
	}
	differ, passages, tiles = disagreements(t, world)
	t.Log(differ, "differ,", passages, "passages,", tiles, "tiles")
}
