package playserver

import (
	"net"
	"slices"
	"testing"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/weather"
	"github.com/atrinik/server/internal/world"
)

const featureWeather = playv1alpha1.Feature_FEATURE_WEATHER

func TestWeather(t *testing.T) { bothWays(t, testWeather) }

func testWeather(t *testing.T, way string) {
	places, err := world.Load(t.Context(), "../world/testdata/weather.twpack")
	if err != nil {
		t.Fatal(err)
	}
	// Rain and lightning in the village, from the beginning.
	sky, err := weather.New(places.WeatherAreas(), weather.Secret{}, places.Calendar("overworld").When(weather.Date{Year: 2, Month: 12, Day: 24, Hour: 18, Minute: 30}),
		[]weather.Forced{{Area: "village", Strengths: [weather.Wind]uint8{100, 0, 30}}})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	harness := startWith(t, listener, func(options *Options) {
		running := game.New(game.Options{World: places, Sky: sky, Save: options.Saver.(*saving.Saver).Take})
		go running.Run(t.Context())
		options.World, options.Game = places, running
	}).over(way)
	// comes returns what is told up to the first sight, and a little of what follows.
	comes := func(name string, features ...playv1alpha1.Feature) (heard []*playv1alpha1.ServerMessage) {
		t.Helper()
		player := harness.connect()
		player.send(hello(features...))
		if told := player.next().GetHello().GetFeatures(); !slices.Equal(told, features) {
			t.Fatal(told)
		}
		player.login(name)
		player.characters(0)
		player.send(makeCharacter(1, "Hero "+name, 1))
		player.send(enter(2, player.characters(1).GetCharacters()[0].GetNumber()))
		player.until("a sight", func(message *playv1alpha1.ServerMessage) bool {
			heard = append(heard, message)
			return message.GetSight() != nil
		})
		return heard
	}
	walks := []playv1alpha1.Feature{featureWorld, playv1alpha1.Feature_FEATURE_WALKING, playv1alpha1.Feature_FEATURE_CHARACTERS}
	for _, message := range comes("one", walks...) {
		if message.GetCalendar() != nil || message.GetWeather() != nil || message.GetLightning() != nil {
			t.Fatal("an older page is told of the weather")
		}
	}
	var order []string
	for _, message := range comes("two", append(slices.Clone(walks), featureWeather)...) {
		switch {
		case message.GetArrived() != nil:
			order = append(order, "arrived")
		case message.GetPieces() != nil:
			order = append(order, "pieces")
		case message.GetCalendar() != nil:
			order = append(order, "calendar")
			if told := message.GetCalendar(); told.GetDay() != 24 || told.GetMonth() != 12 || told.GetYear() != 2 || len(told.GetMonths()) != 12 || told.GetMidnight() >= 0 || told.FixedHour != nil {
				t.Error(told)
			}
		case message.GetWeather() != nil:
			order = append(order, "weather")
			areas := message.GetWeather().GetAreas()
			if len(areas) != 2 || areas[0].GetArea() != "village" || areas[1].GetArea() != "wood" || areas[0].GetStart().GetGround() == nil {
				t.Fatal(message)
			}
			var kinds []playv1alpha1.WeatherLine_Kind
			for _, line := range areas[0].GetLines() {
				kinds = append(kinds, line.GetKind())
			}
			if !slices.Contains(kinds, playv1alpha1.WeatherLine_KIND_RAIN) || !slices.Contains(kinds, playv1alpha1.WeatherLine_KIND_FOG) {
				t.Error(kinds)
			}
		}
	}
	if !slices.Equal(order, []string{"arrived", "calendar", "pieces", "weather"}) {
		t.Error(order)
	}
}

// However much weather there is, no message has more areas than the protocol allows.
func TestManyAreas(t *testing.T) {
	update := &game.Update{Tick: 7, Weather: &game.WeatherTold{}, Flashes: []game.Flash{{Area: "a"}, {Area: "b", Tile: &game.Tile{Level: 1, X: -2, Y: 3}}},
		Called: []game.CallTold{{Area: "a", By: "Mira", Call: weather.CallSnow}}}
	for range 40 {
		update.Weather.Areas = append(update.Weather.Areas, game.AreaTold{Name: "area", Start: &game.AreaStart{}})
		update.Weather.Gone = append(update.Weather.Gone, "gone")
	}
	areas, gone, flashes, called := 0, 0, 0, 0
	for _, message := range weatherMessages(update) {
		areas += len(message.GetWeather().GetAreas())
		gone += len(message.GetWeather().GetAreasGone())
		if len(message.GetWeather().GetAreas()) > mostAreas || gone < 40 && areas > 0 {
			t.Error("too much at once, or in the wrong order")
		}
		if told := message.GetWeatherCalled(); told != nil {
			if called++; told.GetArea() != "a" || told.GetBy() != "Mira" || told.GetCall() != playv1alpha1.WeatherCalled_CALL_SNOW || areas != 40 {
				t.Error(message)
			}
		}
		if message.GetLightning() != nil {
			flashes++
			if tile := message.GetLightning().GetTile(); (tile != nil) != (message.GetLightning().GetArea() == "b") || message.GetLightning().GetTick() != 7 {
				t.Error(message)
			}
		}
	}
	if areas != 40 || gone != 40 || flashes != 2 || called != 1 {
		t.Error(areas, gone, flashes, called)
	}
}
