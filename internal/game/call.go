package game

import (
	"slices"

	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/weather"
	"github.com/atrinik/server/internal/world"
)

// callerTicks is how long somebody waits who has called the weather, wherever that was.
const callerTicks = 60 * 60 * ticksPerSecond

// CallTold says who has changed the weather where the player is.
type CallTold struct {
	Area, By string
	Call     weather.Call
}

type called struct {
	area int
	by   string
	call weather.Call
}

func (game *Game) outsideOf(one *character) world.Outside {
	tile := one.at.Tile()
	return game.options.World.Level(one.plane, one.level).Outside(tile.X, tile.Y)
}

// callWeather lets a character read a scroll that changes the weather. Whoever is refused
// keeps it, and is told how many seconds are left if it is too early.
func (game *Game) callWeather(one *character, key uint64, call weather.Call) (refusal items.Refusal, seconds uint32) {
	sky := game.options.Sky
	if sky == nil {
		return items.NoWeatherHere, 0
	}
	area := int(game.outsideOf(one).Area) - 1
	if area < 0 || !game.options.World.WeatherAreas()[area].CanBeCalled {
		return items.NoWeatherHere, 0
	}
	after, _, refusal := one.carried.Remove(key, 1)
	if refusal != items.None {
		return refusal, 0
	}
	var left int64
	if next := game.callers[one.id]; next > game.tick {
		left = max(int64(next-game.tick), sky.CallableIn(area))
	} else {
		left = sky.Call(area, call)
	}
	if left > 0 {
		return items.WeatherCalled, uint32((left + ticksPerSecond - 1) / ticksPerSecond)
	}
	one.carried = after
	game.callers[one.id] = game.tick + callerTicks
	game.called = append(game.called, called{area, one.name, call})
	// A message has each area once, so what went on by itself in this tick is in this.
	game.changes = slices.DeleteFunc(game.changes, func(change areaChange) bool { return change.area == area })
	game.changes = append(game.changes, areaChange{area, game.areaAnew(area)})
	return items.None, 0
}

// outlook is what comes where a character is. Indoors nobody can tell.
func (game *Game) outlook(one *character) []string {
	if area := int(game.outsideOf(one).Area) - 1; area >= 0 && game.options.Sky != nil {
		return game.options.Sky.Outlook(area)
	}
	return weather.Outlooks[:1]
}
