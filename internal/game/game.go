// Package game moves everything in the world, twenty times a second. One
// goroutine owns it all. Connections hand it what players want and take away
// what players are told, and neither side waits for the other.
package game

import (
	"context"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/nav"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

const (
	// TickTime is how long one tick lasts.
	TickTime = time.Second / ticksPerSecond

	ticksPerSecond = 20
	// A loop that is further behind leaves ticks out.
	mostTicksBehind = 5
)

// How characters walk. Classic's speed is 6.8 tiles a second.
const (
	BodyRadius  = 0.3
	StepTiles   = 6.8 / ticksPerSecond
	MaximumStep = 12 // height units
	ThingRadius = 0.35
)

// Options are what a game needs.
type Options struct {
	World *world.World
	// Seed is where chance comes from. It must be another one at each start,
	// and nobody may learn it.
	Seed [2]uint64
	// Ticked is called after each tick. It must not wait.
	Ticked func(Ticked)
	// Panicked is called from a deferred function while a mistake is being
	// contained.
	Panicked func()
}

// Ticked says how long the parts of a tick took, and what creatures did in it.
type Ticked struct {
	Walking, Creatures, Telling time.Duration
	// Effort has the time for finding ways, which is not part of Creatures.
	Effort
}

// All is how long the whole tick took.
func (ticked *Ticked) All() time.Duration {
	return ticked.Walking + ticked.Creatures + ticked.Paths + ticked.Telling
}

// Game is the world and everybody in it.
type Game struct {
	options Options
	walker  walk.Walker
	pusher  walk.Walker // for those who stand too close together

	mu       sync.Mutex
	arrivals []func()

	// Only the loop uses the rest.
	tick uint32
	// characters are those of players.
	characters []*character
	// everybody has the players of this tick, and after them the creatures
	// that are awake.
	everybody []*character
	// doors has the tick in which each open door closes.
	doors        map[*world.Spot]uint32
	doorsChanged bool
	// mostTiles is how many tiles one update speaks of. The next has more.
	mostTiles int
	// mostOthers is how many come, stop or go in one update, each.
	mostOthers int
	// areas has everybody by where they are, in this tick, players first.
	areas map[area][]*character

	// dens has the places of creatures by area, and awake those where
	// somebody is near, by number.
	dens    map[area][]*den
	awake   []*den
	gaits   map[float64]*gait
	effort  Effort
	scratch nav.Scratch
	grid    *sightGrid // the last one that was asked for
	// glances has for each player whom they see, failed where that made a
	// mistake, and grids is what the other goroutines work with.
	glances [][]glance
	failed  []bool
	grids   [mostLookers - 1]*sightGrid
	// lookers is how many goroutines look.
	lookers int
	wants   []*character

	// known and moved are room to work for tellOthers.
	known []int32
	moved []Other
}

// New creates a game with nobody in it.
func New(options Options) *Game {
	walker, err := walk.New(walk.Body{Radius: BodyRadius, Speed: StepTiles, MaxClimb: MaximumStep})
	if err != nil {
		panic(err) // The values are written above.
	}
	pusher, err := walk.New(walk.Body{Radius: BodyRadius, Speed: apartStep, MaxClimb: MaximumStep})
	if err != nil {
		panic(err)
	}
	game := &Game{options: options, walker: walker, pusher: pusher, mostOthers: 200, areas: make(map[area][]*character), doors: make(map[*world.Spot]uint32), mostTiles: 512,
		dens: make(map[area][]*den), gaits: make(map[float64]*gait), lookers: min(runtime.GOMAXPROCS(0), mostLookers)}
	game.populate(options.World.Spawns())
	return game
}

// Run is the loop. It ends with ctx.
func (game *Game) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	next := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		game.Tick()
		next = nextTick(next, time.Now())
		timer.Reset(time.Until(next))
	}
}

// nextTick says when the tick after the one of last is due.
func nextTick(last, now time.Time) time.Time {
	next := last.Add(TickTime)
	if now.Sub(next) > mostTicksBehind*TickTime {
		return now
	}
	return next
}

// Tick moves the world by one tick. Run calls it.
func (game *Game) Tick() {
	start := time.Now()
	game.mu.Lock()
	arrivals := game.arrivals
	game.arrivals = nil
	game.mu.Unlock()
	for _, arrive := range arrivals {
		arrive()
	}
	game.tick++
	game.doorsChanged = false
	for _, character := range game.characters {
		game.contain(character, game.walk)
	}
	game.gather()
	walked := time.Now()
	game.live()
	game.join()
	lived := time.Now()
	for _, character := range game.everybody {
		game.contain(character, game.push)
	}
	for _, character := range game.everybody {
		game.contain(character, game.standApart)
	}
	game.closeDoors()
	stood := time.Now()
	game.look()
	for _, character := range game.characters {
		if character.visit != nil {
			game.contain(character, game.tell)
		}
	}
	// Connections wake up only now, so that their work does not slow down the
	// tick.
	for _, character := range game.characters {
		if character.isTold {
			character.isTold = false
			character.visit.signal()
		}
	}
	game.characters = slices.DeleteFunc(game.characters, func(character *character) bool { return character.broken })
	if game.options.Ticked != nil {
		game.options.Ticked(Ticked{Walking: walked.Sub(start) + stood.Sub(lived), Creatures: lived.Sub(walked) - game.effort.Paths,
			Telling: time.Since(stood), Effort: game.effort})
	}
}

// contain keeps a mistake with one character away from the others. The
// character leaves the world, and its connection ends.
func (game *Game) contain(character *character, act func(*character)) {
	if character.broken {
		return
	}
	defer func() {
		if recover() == nil {
			return
		}
		character.broken = true
		if character.visit != nil {
			character.visit.fail(ErrBroken)
		}
		if game.options.Panicked != nil {
			game.options.Panicked()
		}
	}()
	act(character)
}

// later lets the loop do something at its next tick, in order.
func (game *Game) later(act func()) {
	game.mu.Lock()
	defer game.mu.Unlock()
	game.arrivals = append(game.arrivals, act)
}

func (game *Game) find(id session.Character) *character {
	index := slices.IndexFunc(game.characters, func(character *character) bool { return character.id == id })
	if index < 0 {
		return nil
	}
	return game.characters[index]
}

// Enter shows the world to a connection that has got a character. The
// character goes on where it was, or begins at the start. Seats count upwards:
// an older one takes nothing away from a newer one.
func (game *Game) Enter(id session.Character, seat uint64) *Visit {
	visit := newVisit()
	game.later(func() {
		current := game.find(id)
		if current == nil {
			start := game.options.World.Start()
			current = &character{id: id, facing: facingSouth, plane: start.Plane, level: start.Level,
				at: walk.Position{X: int64(start.X), Y: int64(start.Y)}}
			game.characters = append(game.characters, current)
		}
		if current.visit != nil && current.seat > seat {
			return
		}
		current.visit, current.seat, current.use = visit, seat, nil
		current.view = view{arrives: true}
		current.lastStep = 0 // Each connection counts anew.
	})
	return visit
}

// Leave ends a visit. The character stays.
func (game *Game) Leave(visit *Visit) {
	game.later(func() {
		for _, character := range game.characters {
			if character.visit == visit {
				character.visit, character.use = nil, nil
			}
		}
	})
}

// Remove takes a character out of the world.
func (game *Game) Remove(id session.Character) {
	game.later(func() {
		if one := game.find(id); one != nil {
			one.hasLeft = true
			game.characters = slices.DeleteFunc(game.characters, func(character *character) bool { return character == one })
		}
	})
}
