package playserver

import (
	"math/rand/v2"
	"os"
	"testing"

	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
)

// BenchmarkTraffic measures what each player is sent a second while everybody
// walks. Set ATRINIK_TEST_PACK to a compiled world to measure that one.
func BenchmarkTraffic(b *testing.B) {
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		pack = "../world/testdata/town.twpack"
	}
	places, err := world.LoadFrom(b.Context(), pack, world.Brynknot())
	if err != nil {
		b.Fatal(err)
	}
	for name, players := range map[string]int{"2 players": 2, "100 players": 100, "500 players": 500} {
		b.Run(name, func(b *testing.B) {
			running := game.New(game.Options{World: places})
			random := rand.New(rand.NewPCG(1, 2))
			visits, ways := make([]*game.Visit, players), make([]game.Direction, players)
			for index := range visits {
				visits[index] = running.Enter(game.Entry{ID: session.Character(index + 1), Seat: uint64(index + 1), State: &character.State{}})
			}
			const spread = 1200 // They all begin on one spot.
			bytes, sent := 0, 0
			for number := range spread + b.N {
				for index, visit := range visits {
					if random.IntN(20) == 0 {
						ways[index] = game.Direction{X: int8(random.IntN(255) - 127), Y: int8(random.IntN(255) - 127)}
					}
					visit.Steps(uint32(number+1), []game.Direction{ways[index]})
				}
				running.Tick()
				for _, visit := range visits {
					updates, err := visit.Take()
					if err != nil {
						b.Fatal(err)
					}
					if number < spread {
						continue
					}
					for index := range updates {
						for _, message := range messages(&updates[index], places) {
							data, err := play.EncodeServer(message)
							if err != nil {
								b.Fatal(err)
							}
							bytes += len(data)
							sent++
						}
					}
				}
			}
			seconds := float64(b.N) * game.TickTime.Seconds() * float64(players)
			b.ReportMetric(float64(bytes)/seconds/1000, "kB/s-each")
			b.ReportMetric(float64(sent)/seconds, "messages/s-each")
		})
	}
}
