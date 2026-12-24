package world

import (
	"context"
	"math/rand/v2"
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
				real.Spot, real.Hidden = false, false // Only the server knows.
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

// Every tile of a hidden room is marked, and no other.
func TestHiddenTilesAreMarked(t *testing.T) {
	t.Parallel()
	world := loadTown(t)
	hidden := 0
	for plane, levels := range world.planes {
		for number := int32(-8); number <= 8; number++ {
			for y := int64(1600); y < 1700; y++ {
				for x := int64(-40); x < 110; x++ {
					isHidden := levels[number].Cell(x, y).Hidden
					if isHidden == world.IsKnown(plane, number, x, y, nil) {
						t.Fatal(plane, number, x, y, isHidden)
					}
					if isHidden {
						hidden++
					}
				}
			}
		}
	}
	if hidden < 10 {
		t.Fatal("only", hidden, "hidden tiles")
	}
}

// Lookup and its short cuts say the same as asking for each tile, wherever it
// was asked before.
func TestLookup(t *testing.T) {
	t.Parallel()
	world := loadTown(t)
	random := rand.New(rand.NewPCG(3, 4))
	var lookup Lookup
	x, y, number := int64(36), int64(1651), int32(0)
	clear, dark := 0, 0
	for range 100_000 {
		switch random.IntN(50) {
		case 0:
			x, y = int64(random.IntN(200)-60), 1580+int64(random.IntN(130))
		case 1:
			number = int32(random.IntN(5) - 2)
		default:
			x, y = x+int64(random.IntN(41)-20), y+int64(random.IntN(41)-20)
		}
		x, y = min(max(x, 0), 100), min(max(y, 1610), 1680)
		level := world.Level("overworld", number)
		if found, want := *lookup.Cell(level, x, y), level.Cell(x, y); found != want {
			t.Fatal(number, x, y, found, want)
		}
		toX, toY := x+int64(random.IntN(20)), y+int64(random.IntN(20))
		want := true
		for tileY := y; tileY <= toY; tileY++ {
			for tileX := x; tileX <= toX; tileX++ {
				cell := level.Cell(tileX, tileY)
				want = want && !cell.Opaque && !cell.OpaqueDoor
			}
		}
		if lookup.IsClear(level, x, y, toX, toY) != want {
			t.Fatal(number, x, y, toX, toY, !want)
		}
		if want && level.Cell(x, y).Ground {
			clear++
		} else if !want {
			dark++
		}
	}
	if min(clear, dark) < 1000 {
		t.Fatal(clear, "clear", dark, "dark")
	}
}
