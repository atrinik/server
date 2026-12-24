package game

import (
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
)

// BenchmarkTick measures a tick of the game. Set ATRINIK_TEST_PACK to a
// compiled world to measure that one. All players begin on one spot.
func BenchmarkTick(b *testing.B) {
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		pack = "../world/testdata/town.twpack"
	}
	places, err := world.Load(b.Context(), pack)
	if err != nil {
		b.Fatal(err)
	}
	anywhere := func(random *rand.Rand) Direction {
		return Direction{int8(random.IntN(255) - 127), int8(random.IntN(255) - 127)}
	}
	roam := func(random *rand.Rand, tick int, way Direction) Direction {
		if tick == 0 || random.IntN(20) == 0 {
			return anywhere(random)
		}
		return way
	}
	// Two ticks one way and two back, so that all stay on the spot.
	mill := func(random *rand.Rand, tick int, way Direction) Direction {
		switch tick % 4 {
		case 0:
			return anywhere(random)
		case 2:
			return Direction{-way.X, -way.Y}
		}
		return way
	}
	for _, scene := range []struct {
		name          string
		players, wait int // ticks before measuring
		// way is where somebody goes next.
		way func(random *rand.Rand, tick int, way Direction) Direction
		// before is called before each measured tick.
		before func(game *Game, visits []*Visit, tick int)
	}{
		{name: "2 walk", players: 2, wait: 1200, way: roam},
		{name: "100 walk", players: 100, wait: 1200, way: roam},
		{name: "500 walk", players: 500, wait: 1200, way: roam},
		{name: "500 walk on one spot", players: 500, wait: 20, way: mill},
		{name: "500 stand on one spot", players: 500, wait: 20, way: func(*rand.Rand, int, Direction) Direction { return Direction{} },
			before: func(game *Game, _ []*Visit, _ int) {
				for _, character := range game.characters {
					character.apart = 0 // They are pushed for as long as this lasts.
				}
			}},
		{name: "500 walk and stop on one spot", players: 500, wait: 20, way: func(random *rand.Rand, tick int, way Direction) Direction {
			if tick/4%2 == 1 {
				return Direction{}
			}
			return mill(random, tick, way)
		}},
		{name: "500 return on one spot", players: 500, wait: 20, way: mill,
			before: func(game *Game, visits []*Visit, tick int) {
				if tick%10 != 0 {
					return
				}
				for index := range visits {
					visits[index] = game.Enter(session.Character(index+1), uint64(tick+2))
				}
			}},
	} {
		b.Run(scene.name, func(b *testing.B) {
			game := New(Options{World: places})
			random := rand.New(rand.NewPCG(1, 2))
			visits, ways := make([]*Visit, scene.players), make([]Direction, scene.players)
			for index := range visits {
				visits[index] = game.Enter(session.Character(index+1), 1)
			}
			took := make([]time.Duration, 0, b.N)
			for tick := range scene.wait + b.N {
				if tick == scene.wait {
					took = took[:0]
					b.ResetTimer()
				}
				if tick >= scene.wait && scene.before != nil {
					scene.before(game, visits, tick)
				}
				for index, visit := range visits {
					ways[index] = scene.way(random, tick, ways[index])
					visit.Steps(uint32(tick+1), []Direction{ways[index]})
					if _, err := visit.Take(); err != nil {
						b.Fatal(err)
					}
				}
				start := time.Now()
				game.Tick()
				took = append(took, time.Since(start))
			}
			b.StopTimer()
			slices.Sort(took)
			for name, at := range map[string]int{"p50-ms": len(took) / 2, "p99-ms": len(took) * 99 / 100, "max-ms": len(took) - 1} {
				b.ReportMetric(float64(took[at].Microseconds())/1000, name)
			}
		})
	}
}
