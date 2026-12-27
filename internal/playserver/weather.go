package playserver

import (
	"slices"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/weather"
	"google.golang.org/protobuf/proto"
)

// mostAreas is how many areas one message speaks of. A place where more meet needs
// several messages.
const mostAreas = 16

// calendarMessage tells the time of the game on a plane.
func calendarMessage(told *game.CalendarTold) *playv1alpha1.ServerMessage {
	calendar := &playv1alpha1.Calendar{
		DayTicks: uint32(told.DayTicks), Midnight: told.Midnight, Day: uint32(told.Date.Day), Month: uint32(told.Date.Month), Year: uint32(told.Date.Year)}
	for _, month := range told.Months {
		calendar.Months = append(calendar.Months, &playv1alpha1.Month{Name: month.Name, Season: month.SeasonName, Temperature: int32(month.Temperature)})
	}
	if told.FixedHour != nil {
		calendar.FixedHour = proto.Uint32(uint32(*told.FixedHour))
	}
	if told.FixedMonth != nil {
		calendar.FixedMonth = proto.Uint32(uint32(*told.FixedMonth))
	}
	return &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Calendar{Calendar: calendar}}
}

// weatherMessages tell of areas, of flashes and of who has called the weather.
func weatherMessages(update *game.Update) []*playv1alpha1.ServerMessage {
	var messages []*playv1alpha1.ServerMessage
	if told := update.Weather; told != nil {
		message := func(weather *playv1alpha1.Weather) {
			messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Weather{Weather: weather}})
		}
		for gone := range slices.Chunk(told.Gone, mostAreas) {
			message(&playv1alpha1.Weather{AreasGone: gone})
		}
		for some := range slices.Chunk(told.Areas, mostAreas) {
			areas := make([]*playv1alpha1.AreaWeather, len(some))
			for index := range some {
				areas[index] = areaWeather(&some[index])
			}
			message(&playv1alpha1.Weather{Areas: areas})
		}
	}
	for _, flash := range update.Flashes {
		lightning := &playv1alpha1.Lightning{Tick: update.Tick, Area: flash.Area}
		if tile := flash.Tile; tile != nil {
			lightning.Tile = &playv1alpha1.TilePlace{Arrival: update.Arrival, Level: tile.Level, X: tile.X, Y: tile.Y}
		}
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Lightning{Lightning: lightning}})
	}
	for _, told := range update.Called {
		called := &playv1alpha1.WeatherCalled{Area: told.Area, By: told.By, Call: playv1alpha1.WeatherCalled_Call(told.Call)}
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_WeatherCalled{WeatherCalled: called}})
	}
	return messages
}

// weatherKinds are the kinds of the protocol by those of the weather.
var weatherKinds = [...]playv1alpha1.WeatherLine_Kind{
	weather.Rain: playv1alpha1.WeatherLine_KIND_RAIN, weather.Snow: playv1alpha1.WeatherLine_KIND_SNOW,
	weather.Fog: playv1alpha1.WeatherLine_KIND_FOG, weather.Wind: playv1alpha1.WeatherLine_KIND_WIND,
}

func areaWeather(told *game.AreaTold) *playv1alpha1.AreaWeather {
	area := &playv1alpha1.AreaWeather{Area: told.Name}
	if start := told.Start; start != nil {
		area.Start = &playv1alpha1.AreaStart{Warmer: int32(start.Warmer), IsInsideToo: start.IsInsideToo,
			SnowSlows: start.Effects.SnowSlows, LimitsSight: start.Effects.LimitsSight,
			Ground: &playv1alpha1.Ground{Tick: start.Tick, Snow: uint32(start.Ground.Snow), Wet: uint32(start.Ground.Wet)}}
	}
	for kind, points := range told.Lines {
		if len(points) == 0 {
			continue
		}
		line := &playv1alpha1.WeatherLine{Kind: weatherKinds[kind]}
		for _, point := range points {
			line.Points = append(line.Points, &playv1alpha1.WeatherPoint{Tick: point.Tick, Strength: uint32(point.Strength), Direction: uint32(point.Direction)})
		}
		area.Lines = append(area.Lines, line)
	}
	return area
}
