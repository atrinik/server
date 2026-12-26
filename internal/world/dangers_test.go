package world

import (
	"context"
	"os"
	"testing"
)

// TestRealDangers takes the pack that ATRINIK_TEST_PACK names and looks at
// every way that somebody new can go on foot, without a key. The sewers under
// Brynknot also hold creatures of level 50 and places of difficulty 60. If a
// new map opens a way to them, this says so.
func TestRealDangers(t *testing.T) {
	t.Parallel()
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		t.Skip("no pack")
	}
	world, err := Load(context.Background(), pack)
	if err != nil {
		t.Fatal(err)
	}
	type tile struct {
		plane string
		level int32
		x, y  int64
	}
	at := func(place Position) tile {
		x, y := place.Tile()
		return tile{place.Plane, place.Level, x, y}
	}
	start := at(world.Start())
	away := func(to tile) int64 { return max(to.x-start.x, start.x-to.x, to.y-start.y, start.y-to.y) }
	const (
		// climb is the highest step that anybody can take.
		climb = 12
		// farthest keeps the search on the start's side of the world.
		farthest = 1300
		sewers   = 90
	)
	reached, queue := map[tile]bool{start: true}, []tile{start}
	// A talk may send somebody anywhere.
	if err := world.Stories().Moves(func(plane string, level int32, x, y int64) error {
		to := tile{plane, level, x, y}
		reached[to], queue = true, append(queue, to)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for ; len(queue) > 0; queue = queue[1:] {
		from := queue[0]
		level := world.Level(from.plane, from.level)
		var next []tile
		if spot := level.Spot(from.x, from.y); spot != nil {
			for _, exit := range spot.Exits {
				next = append(next, at(exit.To))
			}
		}
		height := level.Cell(from.x, from.y).Height
		for _, step := range [][2]int64{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {1, 1}, {1, -1}, {-1, 1}, {-1, -1}} {
			to := tile{from.plane, from.level, from.x + step[0], from.y + step[1]}
			cell, spot := level.Cell(to.x, to.y), level.Spot(to.x, to.y)
			isShut := spot != nil && (spot.Barred || spot.Door == Moved && !spot.Open)
			if step[0] != 0 && step[1] != 0 && (level.Cell(to.x, from.y).Solid || level.Cell(from.x, to.y).Solid) {
				continue // Between two round things one can pass, but not between walls.
			}
			if cell.Ground && !cell.Solid && !cell.Round && cell.Height-height <= climb && !isShut {
				next = append(next, to)
			}
		}
		for _, to := range next {
			if !reached[to] && (to.plane != start.plane || away(to) < farthest) {
				reached[to] = true
				queue = append(queue, to)
			}
		}
	}
	strongest, weak, behind := 0, 0, 0
	for _, spawn := range world.Spawns() {
		place := at(spawn.At)
		if place.plane != start.plane || place.level >= 0 || place.level < -2 || away(place) > sewers {
			continue
		}
		for _, kind := range spawn.Creatures {
			switch {
			case kind.Fighter == nil:
			case !reached[place]:
				if kind.Level >= 40 {
					behind++
				}
			case kind.MostLevel > 10:
				t.Error("somebody new can walk to", world.Look(kind.Look).Name, "of level", kind.Level, "to", kind.MostLevel, "at", place)
			default:
				strongest = max(strongest, kind.MostLevel)
				weak++
			}
		}
	}
	t.Log(len(reached), "tiles can be reached;", weak, "creatures up to level", strongest, "in the sewers, and", behind, "of level 40 or more behind something shut")
	if weak == 0 || behind == 0 {
		t.Error("this looks at the wrong places")
	}
}
