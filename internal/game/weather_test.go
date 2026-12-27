package game

import (
	"context"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/weather"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

var loadWeather = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/weather.twpack")
})

// newSky is a game with weather that begins at a date.
func newSky(t *testing.T, date weather.Date, forced ...weather.Forced) *Game {
	t.Helper()
	places, err := loadWeather()
	if err != nil {
		t.Fatal(err)
	}
	sky, err := weather.New(places.WeatherAreas(), weather.Secret{1}, places.Calendar("overworld").When(date), forced)
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{World: places, Sky: sky, Seed: [2]uint64{1, 2}})
}

// watcher is a page that works out the weather from what it is told, and nothing else.
type watcher struct {
	*testing.T
	game     *Game
	id       session.Character
	visit    *Visit
	calendar *CalendarTold
	known    map[string]*knownArea
	flashes  []Flash
	pieces   map[Tile][]world.Name
	told     int
}

type knownArea struct {
	ground weather.Ground
	tick   int32
	warmer int64
	lines  [weather.Wind + 1][]weather.Point // by tick
}

func (game *Game) watch(t *testing.T, id session.Character) *watcher {
	return &watcher{T: t, game: game, id: id, visit: game.Enter(Entry{ID: id, Seat: uint64(id), State: &saved.State{}, SeesWeather: true}), known: make(map[string]*knownArea), pieces: make(map[Tile][]world.Name)}
}

func (watcher *watcher) me() *character { return watcher.game.find(watcher.id) }

// hear takes in what is new. The game has made its tick.
func (watcher *watcher) hear() {
	watcher.Helper()
	updates, err := watcher.visit.Take()
	if err != nil {
		watcher.Fatal(err)
	}
	for _, update := range updates {
		if update.Arrived != nil {
			watcher.calendar, watcher.known, watcher.pieces = nil, make(map[string]*knownArea), make(map[Tile][]world.Name)
		} else if update.Calendar != nil {
			watcher.Fatal("a calendar without an arrival")
		}
		if update.Calendar != nil {
			watcher.calendar = update.Calendar
		}
		for _, chunk := range update.Chunks {
			at := Tile{chunk.Level, chunk.X, chunk.Y}
			if watcher.pieces[at] = chunk.Names; len(chunk.Names) == 0 {
				delete(watcher.pieces, at)
			}
		}
		if update.Weather != nil {
			watcher.told++
			watcher.learn(update.Weather)
		}
		for _, flash := range update.Flashes {
			if watcher.known[flash.Area] == nil {
				watcher.Fatal("lightning in an unknown area")
			}
			if tile := flash.Tile; tile != nil && len(watcher.pieces[chunkOf(*tile)]) == 0 {
				watcher.Fatal("lightning over an unknown piece")
			}
			watcher.flashes = append(watcher.flashes, flash)
		}
	}
}

func (watcher *watcher) learn(told *WeatherTold) {
	watcher.Helper()
	for _, name := range told.Gone {
		if watcher.known[name] == nil {
			watcher.Fatal(name, "goes, but was not known")
		}
		delete(watcher.known, name)
	}
	for _, one := range told.Areas {
		area := watcher.known[one.Name]
		if (area == nil) != (one.Start != nil) {
			watcher.Fatal(one.Name, "begins twice or not at all")
		}
		if area == nil {
			area = &knownArea{ground: one.Start.Ground, tick: one.Start.Tick, warmer: one.Start.Warmer}
			watcher.known[one.Name] = area
		}
		for kind, points := range one.Lines {
			for _, point := range points {
				area.lines[kind] = append(area.lines[kind], weather.Point{At: weather.Moment(point.Tick), Strength: point.Strength, Direction: point.Direction})
			}
		}
	}
}

// check compares what the page works out with what the server has.
func (watcher *watcher) check() {
	watcher.Helper()
	sky, areas := watcher.game.options.Sky, watcher.game.options.World.WeatherAreas()
	for index, kind := range areas {
		area := watcher.known[kind.ID]
		if area == nil {
			continue
		}
		state := sky.State(index)
		for area.tick < sky.Tick(state.Stepped) {
			area.tick += weather.StepTicks
			at := weather.Moment(area.tick)
			area.ground = area.ground.Step(weather.StrengthAt(area.lines[weather.Rain], at), weather.StrengthAt(area.lines[weather.Snow], at),
				kind.Calendar.Temperature(sky.Moment(0)+at)+area.warmer)
		}
		if area.ground != state.Ground {
			watcher.Fatalf("%s: the page has %+v, the server %+v", kind.ID, area.ground, state.Ground)
		}
		for line := range area.lines {
			if page, server := weather.StrengthAt(area.lines[line], weather.Moment(watcher.game.tick)), weather.StrengthAt(state.Lines[line], sky.Now()); page != server {
				watcher.Fatalf("%s: the page has %d of %d, the server %d", kind.ID, page, line, server)
			}
		}
	}
}

func (watcher *watcher) names() []string {
	var names []string
	for name := range watcher.known {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (watcher *watcher) goTo(plane string, level int32, x, y float64) {
	me := watcher.me()
	me.putAt(place{plane: plane, level: level, x: x, y: y})
	me.view.arrives = true
}

// Two pages work out the same as the server for a whole day of the game, one from the start
// and one that comes in the middle of it.
func TestPagesWorkOutTheWeather(t *testing.T) {
	t.Parallel()
	game := newSky(t, weather.Date{Year: 3, Month: 1, Day: 2, Hour: 5})
	first := game.watch(t, 1)
	old := game.enter(2, 2) // without the feature
	var late *watcher
	places := []func(){
		func() { first.goTo("overworld", 0, 66, 1651) },
		func() { first.goTo("overworld", 0, 195, 1640) },
		func() { first.goTo("hall", 0, 34, 1634) },
		func() { first.goTo("overworld", 0, 36, 1651) },
	}
	fell := false
	for tick := 1; tick <= 90_000; tick++ {
		if tick%9_000 == 0 {
			places[tick/9_000%len(places)]()
		}
		if tick == 40_123 {
			late = game.watch(t, 3)
		}
		game.Tick()
		first.hear()
		if late != nil {
			late.hear()
		}
		if tick%50 == 0 {
			first.check()
			if late != nil {
				late.check()
			}
		}
		updates, err := old.Take()
		if err != nil {
			t.Fatal(err)
		}
		for _, update := range updates {
			if update.Calendar != nil || update.Weather != nil || update.Flashes != nil {
				t.Fatal("somebody is told of the weather who did not ask for it")
			}
		}
		for _, area := range first.known {
			fell = fell || weather.StrengthAt(area.lines[weather.Snow], weather.Moment(tick)) > 0
		}
	}
	if !fell {
		t.Error("it never snowed, so this shows nothing")
	}
	if first.told > 400 {
		t.Errorf("the weather was told %d times", first.told)
	}
}

func TestCalendarAndAreasThatComeAndGo(t *testing.T) {
	t.Parallel()
	game := newSky(t, weather.Date{Year: 2, Month: 12, Day: 24, Hour: 18, Minute: 30})
	page := game.watch(t, 1)
	see := func(names ...string) {
		t.Helper()
		game.Tick()
		page.hear()
		page.check()
		if got := page.names(); !slices.Equal(got, names) {
			t.Fatalf("knows %q instead of %q", got, names)
		}
	}
	see("village", "wood")
	calendar := page.calendar
	if calendar == nil || calendar.Date.Year != 2 || calendar.Date.Month != 12 || calendar.Date.Day != 24 || calendar.Date.Hour != 18 || calendar.Midnight >= 0 || calendar.Midnight < -90_000 {
		t.Fatalf("%+v", calendar)
	}
	page.goTo("overworld", 0, 200, 1640)
	see("mountains")
	page.goTo("hall", 0, 34, 1634)
	see("darkness")
	if page.calendar == nil || page.calendar.FixedHour == nil {
		t.Error("the hall has no night")
	}
	// The room below has weather of its own. Nobody is told of it before they stand in it.
	page.goTo("overworld", -1, 53, 1651)
	game.Tick()
	page.hear()
	if page.known["secret_vault"] != nil {
		t.Fatal("told of the area of a hidden room")
	}
	page.goTo("overworld", -1, 62, 1658)
	game.Tick()
	page.hear()
	if page.known["secret_vault"] == nil {
		t.Fatal("not told of the area around")
	}
	page.check()
}

func TestLightning(t *testing.T) {
	t.Parallel()
	game := newSky(t, weather.Date{Year: 2, Month: 6, Day: 1}, weather.Forced{Area: "wood", Strengths: [weather.Wind]uint8{100, 0, 0}}, weather.Forced{Area: "secret_vault", Strengths: [weather.Wind]uint8{100, 0, 0}})
	page := game.watch(t, 1)
	withTile := 0
	for range 40_000 {
		game.Tick()
		page.hear() // which checks what may be told
	}
	for _, flash := range page.flashes {
		if flash.Area == "secret_vault" {
			t.Fatal("told of lightning in a hidden room")
		}
		if flash.Tile != nil {
			withTile++
		}
	}
	if len(page.flashes) < 20 || withTile == 0 {
		t.Errorf("%d flashes, %d of them near", len(page.flashes), withTile)
	}
}

func nightly(at place) world.Spawn {
	bat := rat()
	bat.Hours = &weather.Hours{From: 19 * 60, To: 7 * 60}
	return spawnAt(at, bat)
}

// Whoever has hours comes with them, and goes after them as soon as nobody sees it.
func TestCreaturesKeepTheirHours(t *testing.T) {
	t.Parallel()
	near, bed := place{plane: "overworld", x: 36.5, y: 1651.5}, place{plane: "overworld", x: 39.5, y: 1651.5}
	begin := func(date weather.Date) (*Game, *watcher) {
		game := newSky(t, date)
		game.dens = make(map[area][]*den)
		game.populate([]world.Spawn{nightly(bed)})
		page := game.watch(t, 1)
		page.game.Tick()
		page.goTo(near.plane, near.level, near.x, near.y)
		return game, page
	}
	run := func(game *Game, ticks int) {
		for range ticks {
			game.Tick()
		}
	}
	date := weather.Date{Year: 2, Month: 6, Day: 1, Hour: 18, Minute: 50}
	game, _ := begin(date)
	run(game, 500) // up to 18:58
	if game.creature(0) != nil {
		t.Fatal("it comes too early")
	}
	run(game, 200)
	if game.creature(0) == nil {
		t.Fatal("it does not come in the evening")
	}

	date.Hour, date.Minute = 6, 50
	game, page := begin(date)
	run(game, 20)
	bat := game.creature(0)
	if bat == nil {
		t.Fatal("it is not there at night")
	}
	run(game, 800)
	if game.creature(0) != bat {
		t.Fatal("it vanishes in front of somebody")
	}
	page.goTo(near.plane, near.level, near.x, near.y)
	bat.calmDown() // It has noticed the player.
	bat.at = walk.Position{X: 60*unit + unit/2, Y: 1651*unit + unit/2}
	run(game, 400)
	if game.creature(0) != nil {
		t.Error("it stays by day although nobody sees it")
	}

	// Nobody has gone there for a day. In the morning nothing waits.
	den := game.dens[areaOfDen(game)][0]
	if den.due <= game.tick {
		t.Error("the next one comes by day")
	}
}

// Nobody sees it by day, and yet it stays as long as it fights or somebody talks to it.
func TestCreaturesStayForAFightOrATalk(t *testing.T) {
	t.Parallel()
	game := newSky(t, weather.Date{Year: 2, Month: 6, Day: 1, Hour: 12})
	bed := place{plane: "overworld", x: 39.5, y: 1651.5}
	den := &den{spawn: &world.Spawn{}, random: rand.New(rand.NewPCG(1, 2))}
	*den.spawn = nightly(bed)
	game.Tick()
	den.who = &character{creature: &creature{kind: &den.spawn.Creatures[0], den: den}}
	bat := den.who.creature
	for what, set := range map[string]func(){
		"a fight": func() { bat.mood = hunting }, "the way back": func() { bat.mood = returning }, "a talk": func() { bat.listens = game.tick }, "somebody who sees it": func() { bat.watched = game.tick },
	} {
		set()
		if game.goesHome(den) {
			t.Fatal("it leaves in spite of", what)
		}
		bat.mood, bat.listens, bat.watched = calm, 0, 0
	}
	if !game.goesHome(den) || den.who != nil || den.due <= game.tick {
		t.Error("it stays without a reason")
	}
}

// Whoever comes in the evening finds no more than if they had been there all day.
func TestNothingWaitsForTheEvening(t *testing.T) {
	t.Parallel()
	game := newSky(t, weather.Date{Year: 2, Month: 6, Day: 1, Hour: 7, Minute: 1})
	spawns := make([]world.Spawn, 4000)
	for index := range spawns {
		spawns[index] = nightly(place{plane: "overworld", x: 39.5, y: 1651.5})
		spawns[index].Every, spawns[index].OneIn, spawns[index].FirstIsCertain = 100*TickTime, 20, false
	}
	game.dens = make(map[area][]*den)
	game.populate(spawns)
	calendar := game.options.World.Calendar("overworld")
	evening := uint32(calendar.When(weather.Date{Year: 2, Month: 6, Day: 1, Hour: 19}) - game.options.Sky.Moment(0))
	game.tick = evening + 350 // which is time for four tries
	there := 0
	for _, den := range game.dens[areaOfDen(game)] {
		if game.skipHours(den); den.due <= game.tick {
			if den.due < evening {
				t.Fatal("it came by day")
			}
			there++
		}
	}
	if percent := 100 * there / len(spawns); percent < 15 || percent > 22 { // 1 - 0.95^4 is 18.5 %
		t.Errorf("%d %% are there", percent)
	}
}

func areaOfDen(game *Game) area {
	for at := range game.dens {
		return at
	}
	return area{}
}
