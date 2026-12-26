package game

import (
	"cmp"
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
		pack = "../world/testdata/creatures.twpack"
	}
	places, err := world.LoadFrom(b.Context(), pack, world.Brynknot())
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
		// among: everybody begins at a place of creatures near the start, one
		// level below it if some are there, and all creatures are there.
		among bool
	}{
		{name: "2 walk", players: 2, wait: 1200, way: roam},
		{name: "100 walk", players: 100, wait: 1200, way: roam},
		{name: "500 walk", players: 500, wait: 1200, way: roam},
		{name: "500 walk among creatures", players: 500, wait: 200, way: roam, among: true},
		{name: "500 stand among creatures", players: 500, wait: 200, among: true, way: func(*rand.Rand, int, Direction) Direction { return Direction{} }},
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
					visits[index] = game.enter(session.Character(index+1), uint64(tick+2))
				}
			}},
	} {
		b.Run(scene.name, func(b *testing.B) {
			game := New(Options{World: places})
			random := rand.New(rand.NewPCG(1, 2))
			visits, ways := make([]*Visit, scene.players), make([]Direction, scene.players)
			for index := range visits {
				visits[index] = game.enter(session.Character(index+1), 1)
			}
			if scene.among {
				goAmongCreatures(game)
			}
			took, efforts := make([]time.Duration, 0, b.N), make([]Effort, 0, b.N)
			for tick := range scene.wait + b.N {
				if tick == scene.wait {
					took, efforts = took[:0], efforts[:0]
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
				took, efforts = append(took, time.Since(start)), append(efforts, game.effort)
			}
			b.StopTimer()
			slices.Sort(took)
			for name, at := range map[string]int{"p50-ms": len(took) / 2, "p99-ms": len(took) * 99 / 100, "max-ms": len(took) - 1} {
				b.ReportMetric(float64(took[at].Microseconds())/1000, name)
			}
			slices.SortFunc(efforts, func(one, two Effort) int { return cmp.Compare(one.Paths, two.Paths) })
			b.ReportMetric(float64(efforts[len(efforts)*99/100].Paths.Microseconds())/1000, "paths-p99-ms")
			all := Effort{}
			for _, effort := range efforts {
				all.Awake, all.Hunting, all.Waited = all.Awake+effort.Awake, all.Hunting+effort.Hunting, all.Waited+effort.Waited
			}
			b.ReportMetric(float64(all.Awake)/float64(b.N), "awake/tick")
			b.ReportMetric(float64(all.Hunting)/float64(b.N), "hunting/tick")
			b.ReportMetric(float64(all.Waited)/float64(b.N), "waiting/tick")
		})
	}
}

func goAmongCreatures(game *Game) {
	game.Tick()
	var above, below []*den
	start := game.characters[0]
	for _, dens := range game.dens {
		for _, den := range dens {
			den.due = 0
			if den.spawn.At.Plane != start.plane || !isWithin(den.at, start.at, 48) || den.inRoom {
				continue
			}
			switch den.spawn.At.Level {
			case start.level:
				above = append(above, den)
			case start.level - 1:
				below = append(below, den)
			}
		}
	}
	if len(below) == 0 {
		below = above
	}
	slices.SortFunc(below, func(one, two *den) int { return cmp.Compare(one.number, two.number) })
	for index, one := range game.characters {
		den := below[index%len(below)]
		one.level, one.at, one.view.arrives = den.spawn.At.Level, den.at, true
	}
}
