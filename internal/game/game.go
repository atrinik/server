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

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/looks"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/trade"
	"github.com/atrinik/server/internal/weather"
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
	// LeaveAfterFight is how long somebody has to stay who wants to leave in a
	// fight. It is 30 s if it is 0.
	LeaveAfterFight time.Duration
	World           *world.World
	// Sky is the weather. It is nil in a world without a calendar.
	Sky *weather.Sky
	// Seed is where chance comes from. It must be another one at each start,
	// and nobody may learn it.
	Seed [2]uint64
	// Save gets the characters that have changed, all as they are at the end of
	// the same tick. It must not wait. Without it nothing is saved.
	Save func([]saving.Saved)
	// Unknown is called with how many stacks of a character the world does not
	// know any more. They are kept.
	Unknown func(count int)
	// Ticked is called after each tick. It must not wait.
	Ticked func(Ticked)
	// Panicked is called from a deferred function while a mistake is being
	// contained.
	Panicked func()
	// Fought is called with the level of a creature that players have beaten, or
	// of a character that has died. It must not wait.
	Fought func(level int64, isWon bool)
	// Dyed is called with how many items were dyed or washed. It must not wait.
	Dyed func(isWashed bool, count int64)
	// Changed is called when somebody has changed a look. It must not wait.
	Changed func()
	// Now is the time by the clock, for quests that can begin again. It is
	// time.Now if it is nil.
	Now func() time.Time
}

// Ticked says how long the parts of a tick took, and what creatures did in it.
type Ticked struct {
	Weather, Walking, Fights, Creatures, Items, Telling, Saving time.Duration
	// Effort has the time for finding ways, which is not part of Creatures.
	Effort
	// Dropped is how many stacks lie on the ground for a while, and Early how
	// many of them have vanished before their time, because there were too many.
	Dropped, Early int
}

// All is how long the whole tick took.
func (ticked *Ticked) All() time.Duration {
	return ticked.Weather + ticked.Walking + ticked.Fights + ticked.Creatures + ticked.Paths + ticked.Items + ticked.Telling + ticked.Saving
}

// Game is the world and everybody in it.
type Game struct {
	options Options
	// walkers and speeds are for each slowness.
	walkers [items.SlowSteps + 1]walk.Walker
	speeds  [items.SlowSteps + 1]float64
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
	// struckAt is the last tick in which anybody struck, shot or cast.
	struckAt uint32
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
	piles      piles
	flights    []*flight               // what is in the air, in the order in which it was shot
	stocks     map[string]*trade.Stock // by the name of the trade
	stockNames []string                // in order
	dens       map[area][]*den
	awake      []*den
	gaits      map[float64]*gait
	effort     Effort
	scratch    nav.Scratch
	// changes are what is new about the weather in this tick, and flashes the lightning.
	changes []areaChange
	flashes []flash
	// airs is the weather of each area, or nil if it does nothing anywhere. isShort: one
	// sees less far somewhere, and sightChanged: that is different since the last tick.
	airs                  []air
	here                  func(area int) weather.Here
	isShort, sightChanged bool
	chills                map[session.Character]chill
	// callers has the tick from which on somebody can call the weather again who has. called
	// is what has been called in this tick.
	callers map[session.Character]uint32
	called  []called
	grid    *sightGrid // the last one that was asked for
	// glances has for each player whom they see, failed where that made a
	// mistake, and grids is what the other goroutines work with.
	glances [][]glance
	failed  []bool
	grids   [mostLookers - 1]*sightGrid
	// lookers is how many goroutines look, and tell of others.
	lookers int
	wants   []*character

	// mustSave: somebody came, went or lost the connection in this tick. Those
	// who went are in gone, and those who wait for the end of the tick in syncs.
	mustSave bool
	gone     []saving.Saved
	syncs    []chan struct{}

	// updates are what the players are told in this tick, by their index.
	updates []Update
	desks   [mostLookers]desk
	// reporting lets one goroutine at a time call Panicked.
	reporting sync.Mutex
}

// New creates a game with nobody in it.
func New(options Options) *Game {
	if options.Now == nil {
		options.Now = time.Now
	}
	pusher, err := walk.New(walk.Body{Radius: BodyRadius, Speed: apartStep, MaxClimb: MaximumStep})
	if err != nil {
		panic(err) // The values are written above.
	}
	game := &Game{options: options, pusher: pusher, mostOthers: 200, areas: make(map[area][]*character), doors: make(map[*world.Spot]uint32), mostTiles: 512,
		dens: make(map[area][]*den), gaits: make(map[float64]*gait), lookers: min(runtime.GOMAXPROCS(0), mostLookers)}
	for slow := range game.walkers {
		game.speeds[slow] = StepTiles * (1 - float64(slow)/(2*items.SlowSteps))
		if game.walkers[slow], err = walk.New(walk.Body{Radius: BodyRadius, Speed: game.speeds[slow], MaxClimb: MaximumStep}); err != nil {
			panic(err)
		}
	}
	if options.Sky != nil {
		game.airs, game.chills, game.here = newAirs(options.World.WeatherAreas()), make(map[session.Character]chill), options.Sky.Here
		game.callers = make(map[session.Character]uint32)
	}
	game.furnish()
	game.populate(options.World.Spawns())
	game.openStocks()
	return game
}

// Run is the loop. It ends with ctx, after a last tick in which everybody is
// saved.
func (game *Game) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	next := time.Now()
	for {
		select {
		case <-ctx.Done():
			game.mustSave = true
			game.Tick()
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
	game.doorsChanged = false
	for _, arrive := range arrivals {
		arrive()
	}
	game.tick++
	came := time.Now()
	game.blow()
	blown := time.Now()
	for _, character := range game.characters {
		game.contain(character, game.walk)
	}
	stepped := time.Now()
	game.fights()
	fought := time.Now()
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
	game.handle()
	handled := time.Now()
	for _, character := range game.everybody {
		game.contain(character, game.dress)
	}
	game.look()
	game.tell()
	// Connections wake up only now, so that their work does not slow down the
	// tick.
	for _, character := range game.characters {
		if character.isTold {
			character.isTold = false
			character.visit.signal()
		}
	}
	game.piles.changed = game.piles.changed[:0]
	for _, character := range game.characters {
		if character.broken {
			game.rescue(character)
		}
	}
	game.characters = slices.DeleteFunc(game.characters, func(character *character) bool { return character.broken })
	told := time.Now()
	game.save()
	if game.options.Ticked != nil {
		game.options.Ticked(Ticked{Weather: blown.Sub(came), Walking: came.Sub(start) + stepped.Sub(blown) + walked.Sub(fought) + stood.Sub(lived), Fights: fought.Sub(stepped), Creatures: lived.Sub(walked) - game.effort.Paths,
			Items: handled.Sub(stood), Telling: told.Sub(handled), Saving: time.Since(told), Effort: game.effort,
			Dropped: game.piles.dropped, Early: game.piles.early})
		game.piles.early = 0
	}
}

// contain keeps a mistake with one character away from the others. The
// character leaves the world, and its connection ends. In share, several can be
// contained at once.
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
			game.reporting.Lock()
			defer game.reporting.Unlock()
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

// Entry is a character that a connection enters with.
type Entry struct {
	ID session.Character
	// Seat counts upwards: an older one takes nothing away from a newer one.
	Seat uint64
	// Name is what others see. Look is for World.Look.
	Name string
	Look uint16
	// State is how the character was saved, empty for one that never was. It is
	// nil if the character must still be in the world. Whoever is there goes on
	// as they are now.
	State *saved.State
	// Strength is that of the character without items, and StartingItems the
	// treasure list for one that never had any.
	Strength      int64
	StartingItems string
	// Fighter is how the character fights without items and levels.
	Fighter fight.Player
	// SeesItems, KnowsSpeed and SeesFights say whether the page knows about
	// items, that the speed can change, and about fights.
	SeesItems, KnowsSpeed, SeesFights bool
	// SeesTalks says the same about talks and the journal.
	SeesTalks bool
	// SeesTrade is about the trade window.
	SeesTrade bool
	// SeesWeather is about the calendar and the weather.
	SeesWeather bool
	// SeesFigures is about what others wear, and what is the matter with them.
	SeesFigures bool
	// SeesDyes is about dyeing items. It needs SeesFigures.
	SeesDyes bool
	// SeesChoices is about what players choose for their looks. It needs
	// SeesFigures.
	SeesChoices bool
	// People says what this character can choose, or is nil if the world does not.
	People *looks.People
	// SeesResting is about sitting down, and who sits.
	SeesResting bool
	// IsMale and IsFemale are for how people speak to the character.
	IsMale, IsFemale bool
	// LastStep, Arrivals, Things and Items are the highest numbers that the
	// connection has used so far, for steps, for Arrived, for things and for
	// items. Speeches, Offers, Quests and QuestParts are the same for these.
	LastStep, Arrivals, Things, Items uint32
	Speeches, Offers                  uint32
	Quests, QuestParts                uint32

	carried *items.Carried
}

// Enter shows the world to a connection.
func (game *Game) Enter(entry Entry) *Visit {
	visit := newVisit()
	visit.received = entry.LastStep
	if entry.State != nil {
		// That can be a lot, so the loop does not do it.
		var money int64
		if entry.State.Self != nil {
			money = entry.State.Self.Money
		}
		entry.carried = items.Bring(game.options.World.Items(), entry.State.Items, money, entry.Strength)
		if count := entry.carried.Unusable(); count > 0 && game.options.Unknown != nil {
			game.options.Unknown(count)
		}
	}
	game.later(func() {
		current := game.find(entry.ID)
		if current == nil {
			if entry.State == nil {
				visit.fail(ErrBroken) // It was, and the player has not heard yet.
				return
			}
			current = game.bring(&entry)
			game.characters = append(game.characters, current)
		}
		if current.visit != nil && current.seat > entry.Seat {
			return
		}
		if current.name != entry.Name {
			current.name = entry.Name
			current.names++
		}
		current.visit, current.seat, current.use = visit, entry.Seat, nil
		current.taken = nil
		current.view = view{arrives: true, arrival: entry.Arrivals, lastID: entry.Things}
		current.holding = holding{last: entry.Items, speeches: entry.Speeches, offers: entry.Offers, journal: journal{lastQuest: entry.Quests, lastPart: entry.QuestParts}}
		current.talk, current.speech, current.lines, current.talkEnded = nil, nil, nil, false
		current.shop, current.shopEnded, current.seesTrade = nil, false, entry.SeesTrade
		current.seesTalks, current.isMale, current.isFemale = entry.SeesTalks, entry.IsMale, entry.IsFemale
		current.seesItems, current.knowsSpeed, current.seesFights = entry.SeesItems, entry.KnowsSpeed, entry.SeesFights
		current.seesFigures = entry.SeesFigures && game.options.World.ItemLooks() != nil
		current.seesChoices = current.seesFigures && entry.SeesChoices
		if current.holding.seesDyes = current.seesFigures; current.seesFigures && entry.SeesDyes {
			current.holding.looks = game.options.World.ItemLooks()
		}
		// Whoever comes back still sits. The steps count anew.
		current.seesWeather = entry.SeesWeather
		current.rest = rest{seesResting: entry.SeesResting}
		if !entry.SeesResting {
			current.standUp()
		}
		current.own = ownTold{}
		current.hero.target, current.hero.attacks, current.hero.hits, current.hero.busy = nil, false, nil, 0
		current.hero.isAimless, current.hero.waiting, current.later = false, nil, nil
		current.hero.stillUntil = 0
		current.settleSpeed()
		current.lastStep = entry.LastStep
		current.mustSave, game.mustSave = true, true
	})
	return visit
}

// Leave ends a visit. The character stays.
func (game *Game) Leave(visit *Visit) {
	game.later(func() {
		for _, character := range game.characters {
			if character.visit == visit {
				character.visit, character.use = nil, nil
				character.hero.waiting, character.later, character.rest.wish = nil, nil, nil
				game.mustSave = true
			}
		}
	})
}

// Remove takes a character out of the world.
func (game *Game) Remove(id session.Character) {
	game.later(func() {
		if one := game.find(id); one != nil {
			one.hasLeft = true
			game.remember(one)
			if !one.broken {
				game.gone = append(game.gone, game.copyOf(one))
			}
			game.mustSave = true
			game.characters = slices.DeleteFunc(game.characters, func(character *character) bool { return character == one })
		}
	})
}
