package game

import (
	"slices"

	"github.com/atrinik/server/internal/weather"
	"github.com/atrinik/server/internal/world"
)

// CalendarTold is the time on the plane where a player arrives.
type CalendarTold struct {
	*weather.Calendar
	Date weather.Date
	// Midnight is the tick in which the day began.
	Midnight int32
}

// WeatherTold is what is new about the weather of areas.
type WeatherTold struct {
	Areas []AreaTold
	// Gone are the names of those of which no piece is left.
	Gone []string
}

// AreaTold is an area anew, or how its lines go on.
type AreaTold struct {
	Name  string
	Start *AreaStart
	// Lines are by weather.Kind.
	Lines [weather.Wind + 1][]LinePoint
}

// AreaStart is what a player has to know of an area at first.
type AreaStart struct {
	Warmer      int64
	IsInsideToo bool
	Effects     weather.Effects
	Ground      weather.Ground
	// Tick is that of the ground's last step.
	Tick int32
}

// LinePoint says how strong something is in a tick.
type LinePoint struct {
	Tick                int32
	Strength, Direction uint8
}

// Flash is lightning in this tick.
type Flash struct {
	Area string
	// Tile is there if the player has been told of its piece.
	Tile *Tile
}

// flash is lightning somewhere.
type flash struct {
	area    int
	plane   string
	tile    Tile
	hasTile bool
}

// blow lets the weather go on by a tick.
func (game *Game) blow() {
	game.changes, game.flashes, game.called = game.changes[:0], game.flashes[:0], game.called[:0]
	if game.options.Sky == nil {
		return
	}
	news, flashing := game.options.Sky.Advance(game.tick)
	game.breathe()
	areas := game.options.World.WeatherAreas()
	for _, one := range news {
		if one.IsAnew {
			game.changes = append(game.changes, areaChange{one.Area, game.areaAnew(one.Area)})
			continue
		}
		game.changes = append(game.changes, areaChange{one.Area, AreaTold{Name: areas[one.Area].ID, Lines: game.points(one.Lines)}})
	}
	for _, area := range flashing {
		strikes := flash{area: area}
		strikes.plane, strikes.tile.Level, strikes.tile.X, strikes.tile.Y, strikes.hasTile = game.options.World.OpenTile(area, game.random())
		game.flashes = append(game.flashes, strikes)
	}
}

type areaChange struct {
	area int
	told AreaTold
}

func (game *Game) points(lines [weather.Wind + 1][]weather.Point) (told [weather.Wind + 1][]LinePoint) {
	for kind, points := range lines {
		for _, point := range points {
			told[kind] = append(told[kind], LinePoint{game.options.Sky.Tick(point.At), point.Strength, point.Direction})
		}
	}
	return told
}

// tellWeather tells of the areas in the pieces that the player has been told of, and
// of no others.
func (game *Game) tellWeather(player *character, update *Update) {
	sky, view := game.options.Sky, &player.view
	if sky == nil || !player.seesWeather {
		return
	}
	areas := game.options.World.WeatherAreas()
	if update.Arrived != nil {
		if calendar := game.options.World.Calendar(player.plane); calendar != nil {
			date := calendar.At(sky.Now())
			update.Calendar = &CalendarTold{Calendar: calendar, Date: date, Midnight: sky.Tick(date.Midnight)}
		}
	}
	told := func() *WeatherTold {
		if update.Weather == nil {
			update.Weather = &WeatherTold{}
		}
		return update.Weather
	}
	known := view.areas
	if len(update.Chunks) > 0 {
		view.areas = game.areasIn(view.chunks)
		for _, area := range known {
			if !slices.Contains(view.areas, area) {
				told().Gone = append(told().Gone, areas[area].ID)
			}
		}
		for _, area := range view.areas {
			if slices.Contains(known, area) {
				continue
			}
			told().Areas = append(told().Areas, game.areaAnew(area))
		}
	}
	for index := range game.changes {
		// Whoever has just been told of the area knows this already.
		if change := &game.changes[index]; slices.Contains(known, change.area) && slices.Contains(view.areas, change.area) {
			told().Areas = append(told().Areas, change.told)
		}
	}
	for _, strikes := range game.flashes {
		if !slices.Contains(view.areas, strikes.area) {
			continue
		}
		flash := Flash{Area: areas[strikes.area].ID}
		if tile := strikes.tile; strikes.hasTile && strikes.plane == player.plane && len(view.chunks[chunkOf(tile)]) > 0 {
			flash.Tile = &tile
		}
		update.Flashes = append(update.Flashes, flash)
	}
	for _, called := range game.called {
		if game.outsideOf(player).Area == uint8(called.area+1) {
			update.Called = append(update.Called, CallTold{areas[called.area].ID, called.by, called.call})
		}
	}
}

// areaAnew is all that a player has to know of an area.
func (game *Game) areaAnew(area int) AreaTold {
	sky, kind := game.options.Sky, &game.options.World.WeatherAreas()[area]
	state := sky.State(area)
	return AreaTold{Name: kind.ID, Lines: game.points(state.Lines), Start: &AreaStart{
		Warmer: kind.Climate.Warmer, IsInsideToo: kind.Climate.IsInsideToo, Effects: kind.Effects, Ground: state.Ground, Tick: sky.Tick(state.Stepped)}}
}

// areasIn returns the areas of the pieces, in order.
func (game *Game) areasIn(chunks map[Tile][]world.Name) []int {
	var all []int
	for _, names := range chunks {
		for _, name := range names {
			for _, area := range game.options.World.AreasIn(name) {
				if !slices.Contains(all, area) {
					all = append(all, area)
				}
			}
		}
	}
	slices.Sort(all)
	return all
}

// size is about how many bytes it has as a message.
func (told *WeatherTold) size() int {
	bytes := 16
	for index := range told.Areas {
		bytes += 48 + len(told.Areas[index].Name)
		for _, points := range told.Areas[index].Lines {
			bytes += 16 * len(points)
		}
	}
	for _, name := range told.Gone {
		bytes += 4 + len(name)
	}
	return bytes
}

// isOut says whether a moment is one of the hours of a creature. In a world without
// a calendar each is.
func (game *Game) isOut(den *den, kind *world.Creature, moment weather.Moment) bool {
	return kind.Hours == nil || game.options.Sky == nil || kind.Hours.Has(game.options.World.Calendar(den.spawn.At.Plane), moment)
}

// skipHours moves on the try that succeeds as long as it falls into hours of none of the
// den's creatures. Whoever comes in the evening finds no more than if they had been
// there all day.
func (game *Game) skipHours(den *den) {
	if game.options.Sky == nil {
		return
	}
	for game.tick >= den.due {
		moment := game.options.Sky.Moment(den.due)
		if slices.ContainsFunc(den.spawn.Creatures, func(kind world.Creature) bool { return game.isOut(den, &kind, moment) }) {
			return
		}
		game.waitForHours(den, den.due)
	}
}

// waitForHours finds out when a den's next creature comes, if in a tick it is the hour of
// none of them. The tries begin with the next hours.
func (game *Game) waitForHours(den *den, tick uint32) {
	calendar, now := game.options.World.Calendar(den.spawn.At.Plane), game.options.Sky.Moment(tick)
	due := int64(never)
	for index := range den.spawn.Creatures {
		if next, comes := den.spawn.Creatures[index].Hours.Next(calendar, now); comes {
			due = min(due, int64(tick)+int64(next-now))
		}
	}
	if den.due = uint32(due); !den.isCertain && due < never {
		den.wait(den.due)
	}
}

// goesHome lets a creature leave whose hours are over. It stays as long as it
// fights or somebody talks to it, and nobody sees it vanish.
func (game *Game) goesHome(den *den) bool {
	one := den.who
	creature := one.creature
	if creature.kind.Hours == nil || game.options.Sky == nil || creature.mood != calm || game.tick <= creature.listens || game.isWatched(creature) || game.isOut(den, creature.kind, game.options.Sky.Now()) {
		return false
	}
	one.hasLeft, creature.target, den.who = true, nil, nil
	den.wait(game.tick + max(uint32(den.spawn.Every/TickTime), 1))
	return true
}
