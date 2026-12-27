package game

import (
	"slices"
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/weather"
)

func scrolls(count int64) []saved.Item {
	return []saved.Item{{Definition: "rain_scroll", Count: count}, {Definition: "snow_scroll", Count: count}, {Definition: "clear_scroll", Count: count}}
}

// newUpland is the world of newWinter with the weather that it really has.
func newUpland(t *testing.T) *Game {
	game := newWinter(t, &weather.Here{})
	game.here = game.options.Sky.Here
	return game
}

// read uses a scroll and returns the answer.
func (hiker *hiker) read(name string) *Answer {
	hiker.Helper()
	hiker.ask(Request{Act: UseItem, Item: one(hiker.warrior.carried, name).ID})
	hiker.feel()
	for index := range slices.Backward(hiker.updates) {
		if answer := hiker.updates[index].Answer; answer != nil {
			return answer
		}
	}
	hiker.Fatal("no answer")
	return nil
}

func (hiker *hiker) heard() (all []CallTold) {
	for _, update := range hiker.updates {
		all = append(all, update.Called...)
	}
	return all
}

func (hiker *hiker) count(name string) (count int64) {
	for _, one := range hiker.me().carried.Stacks {
		if one.Definition() == name {
			count += one.Count
		}
	}
	return count
}

func TestCallingTheWeather(t *testing.T) {
	t.Parallel()
	game := newUpland(t)
	caller, other := hike(t, game, 1, mountain, scrolls(3)...), hike(t, game, 2, mountain, scrolls(3)...)
	away := hike(t, game, 3, isle)
	if view := one(caller.warrior.carried, "scroll of snow"); view.Use != items.Read {
		t.Error("a page does not show that one can read it")
	}
	if answer := caller.read("scroll of snow"); answer.Refusal != items.None || caller.count("snow_scroll") != 2 {
		t.Fatal(answer.Refusal, caller.count("snow_scroll"))
	}
	told := []CallTold{{"mountains", caller.me().name, weather.CallSnow}}
	other.hear()
	away.hear()
	if !slices.Equal(caller.heard(), told) || !slices.Equal(other.heard(), told) || len(away.heard()) > 0 {
		t.Error(caller.heard(), other.heard(), away.heard())
	}
	// Neither can call again here.
	for _, one := range []*hiker{caller, other} {
		before := one.count("rain_scroll")
		if answer := one.read("scroll of rain"); answer.Refusal != items.WeatherCalled || answer.RetrySeconds < 3590 || answer.RetrySeconds > 3600 || one.count("rain_scroll") != before {
			t.Error(answer.Refusal, answer.RetrySeconds)
		}
	}
	for range 2*60*ticksPerSecond + 20 {
		game.Tick()
	}
	if here := game.options.Sky.Here(mountains(game)); here.Snow != 60 || here.Rain != 0 {
		t.Errorf("%+v", here)
	}
}

// Whoever logs out and in again has to wait on, and an hour later nobody has.
func TestCallersHaveToWait(t *testing.T) {
	t.Parallel()
	game := newUpland(t)
	caller := hike(t, game, 1, mountain, scrolls(3)...)
	caller.read("scroll of rain")
	game.Remove(1)
	for range 10 * 60 * ticksPerSecond {
		game.Tick()
	}
	back := hike(t, game, 1, mountain, scrolls(3)...)
	if answer := back.read("scroll of rain"); answer.Refusal != items.WeatherCalled || answer.RetrySeconds > 3010 || answer.RetrySeconds < 2990 {
		t.Error(answer.Refusal, answer.RetrySeconds)
	}
	game.Remove(1)
	for range 50 * 60 * ticksPerSecond {
		game.Tick()
	}
	again := hike(t, game, 1, mountain, scrolls(3)...)
	if answer := again.read("scroll of rain"); answer.Refusal != items.None {
		t.Error(answer.Refusal, answer.RetrySeconds)
	}
}

// Whoever has called has to wait where nobody has called yet, too.
func TestCallersHaveToWaitElsewhere(t *testing.T) {
	t.Parallel()
	game := newUpland(t)
	caller, other := hike(t, game, 1, mountain, scrolls(1)...), hike(t, game, 2, mountain, scrolls(1)...)
	game.callers[1] = game.tick + 100*ticksPerSecond
	if answer := caller.read("scroll of snow"); answer.Refusal != items.WeatherCalled || answer.RetrySeconds != 100 || caller.count("snow_scroll") != 1 {
		t.Error(answer.Refusal, answer.RetrySeconds)
	}
	if answer := other.read("scroll of snow"); answer.Refusal != items.None || game.callers[2] < game.tick+callerTicks-10 {
		t.Error(answer.Refusal, game.callers)
	}
}

func TestPlacesWhereNobodyCallsTheWeather(t *testing.T) {
	t.Parallel()
	places := map[string]place{"a hut": hut, "a gentle isle": isle, "a town": {"overworld", 0, 36.5, 1651.5}, "a climate that refuses": {"hall", 0, 36.5, 1636.5}}
	for name, place := range places {
		game := newUpland(t)
		player := hike(t, game, 1, place, scrolls(1)...)
		for _, scroll := range []string{"scroll of rain", "scroll of snow", "scroll of clear"} {
			if answer := player.read(scroll); answer.Refusal != items.NoWeatherHere || answer.RetrySeconds != 0 {
				t.Error(name, scroll, answer.Refusal)
			}
		}
		if len(player.me().carried.Stacks) < 3 || len(player.heard()) > 0 {
			t.Error(name, "takes the scroll")
		}
	}
}

func TestOutlookOfAPlace(t *testing.T) {
	game := newUpland(t)
	player := hike(t, game, 1, mountain)
	said := make(map[string]bool)
	for range 40 {
		for range 5 * 60 * ticksPerSecond {
			game.Tick()
		}
		for _, name := range game.outlook(player.me()) {
			said[name] = true
		}
	}
	if !said["snow"] || !said["now_snow"] || said["rain"] {
		t.Error(said)
	}
	player.move(hut)
	if said := game.outlook(player.me()); !slices.Equal(said, []string{"nothing"}) {
		t.Error("somebody indoors knows the weather")
	}
}
