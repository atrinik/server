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

// BenchmarkTick measures a tick in which everybody walks. Set
// ATRINIK_TEST_PACK to a compiled world to measure that one.
func BenchmarkTick(b *testing.B) {
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		pack = "../world/testdata/town.twpack"
	}
	places, err := world.Load(b.Context(), pack)
	if err != nil {
		b.Fatal(err)
	}
	for name, players := range map[string]int{"2 players": 2, "100 players": 100, "500 players": 500} {
		b.Run(name, func(b *testing.B) {
			game := New(Options{World: places})
			random := rand.New(rand.NewPCG(1, 2))
			visits, ways := make([]*Visit, players), make([]Direction, players)
			for index := range visits {
				visits[index] = game.Enter(session.Character(index+1), uint64(index+1))
			}
			const spread = 1200 // They all begin on one spot.
			took := make([]time.Duration, 0, b.N)
			for number := range spread + b.N {
				if number == spread {
					took = took[:0]
					b.ResetTimer()
				}
				for index, visit := range visits {
					if random.IntN(20) == 0 {
						ways[index] = Direction{int8(random.IntN(255) - 127), int8(random.IntN(255) - 127)}
					}
					visit.Steps(uint32(number+1), []Direction{ways[index]})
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
			b.ReportMetric(float64(took[len(took)*99/100].Microseconds()), "p99-µs")
			b.ReportMetric(float64(took[len(took)-1].Microseconds()), "max-µs")
		})
	}
}
