package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/weather"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

// climate is what the client knows of the time of the game and the weather. It counts on
// by itself, as a page does.
type climate struct {
	calendar *weather.Calendar
	// zero is the moment of tick 0.
	zero  weather.Moment
	known map[string]*knownArea
	// newest is the newest tick that was heard of, at heardAt.
	newest  uint32
	heardAt time.Time
}

type knownArea struct {
	warmer  int64
	ground  weather.Ground
	stepped weather.Moment
	lines   map[playv1alpha1.WeatherLine_Kind][]weather.Point
	// does says what the weather does there, beyond looks.
	does string
}

// hearWeather takes in a message about the time and the weather.
func (client *client) hearWeather(message *playv1alpha1.ServerMessage) {
	if tick := max(message.GetArrived().GetTick(), message.GetSight().GetTick(), message.GetPositions().GetTick(), message.GetLightning().GetTick()); tick > client.newest {
		client.newest, client.heardAt = tick, time.Now()
	}
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ServerMessage_Arrived:
		client.calendar, client.known, client.newest, client.heardAt = nil, make(map[string]*knownArea), kind.Arrived.GetTick(), time.Now()
	case *playv1alpha1.ServerMessage_Calendar:
		client.hearCalendar(kind.Calendar)
	case *playv1alpha1.ServerMessage_Weather:
		for _, name := range kind.Weather.GetAreasGone() {
			delete(client.known, name)
		}
		for _, told := range kind.Weather.GetAreas() {
			client.hearArea(told)
		}
	case *playv1alpha1.ServerMessage_Lightning:
		where := ""
		if tile := kind.Lightning.GetTile(); tile != nil {
			where = fmt.Sprintf(" over tile %d,%d", tile.GetX(), tile.GetY())
		}
		fmt.Fprintf(client.output, "Lightning in %s%s.\n", kind.Lightning.GetArea(), where)
	case *playv1alpha1.ServerMessage_WeatherCalled:
		what := map[playv1alpha1.WeatherCalled_Call]string{playv1alpha1.WeatherCalled_CALL_RAIN: "has called the rain", playv1alpha1.WeatherCalled_CALL_SNOW: "has called the snow", playv1alpha1.WeatherCalled_CALL_CLEAR: "has cleared the sky"}
		fmt.Fprintf(client.output, "%s %s in %s.\n", kind.WeatherCalled.GetBy(), what[kind.WeatherCalled.GetCall()], kind.WeatherCalled.GetArea())
	}
}

func (client *client) hearCalendar(told *playv1alpha1.Calendar) {
	calendar := &weather.Calendar{DayTicks: int64(told.GetDayTicks())}
	for _, month := range told.GetMonths() {
		calendar.Months = append(calendar.Months, weather.Month{Name: month.GetName(), SeasonName: month.GetSeason(), Temperature: int64(month.GetTemperature())})
	}
	if told.FixedHour != nil {
		hour := int(told.GetFixedHour())
		calendar.FixedHour = &hour
	}
	if told.FixedMonth != nil {
		month := int(told.GetFixedMonth())
		calendar.FixedMonth = &month
	}
	client.calendar = calendar
	client.zero = calendar.When(weather.Date{Year: int64(told.GetYear()), Month: int(told.GetMonth()), Day: int(told.GetDay())}) - weather.Moment(told.GetMidnight())
}

func (client *client) hearArea(told *playv1alpha1.AreaWeather) {
	area := client.known[told.GetArea()]
	if start := told.GetStart(); start != nil {
		ground := start.GetGround()
		area = &knownArea{warmer: int64(start.GetWarmer()), ground: weather.Ground{Snow: int64(ground.GetSnow()), Wet: int64(ground.GetWet())},
			stepped: client.zero + weather.Moment(ground.GetTick()), lines: make(map[playv1alpha1.WeatherLine_Kind][]weather.Point)}
		if start.GetSnowSlows() {
			area.does += " Deep snow slows."
		}
		if start.GetLimitsSight() {
			area.does += " Fog hides."
		}
		client.known[told.GetArea()] = area
	}
	if area == nil {
		return
	}
	for _, line := range told.GetLines() {
		for _, point := range line.GetPoints() {
			area.lines[line.GetKind()] = append(area.lines[line.GetKind()],
				weather.Point{At: client.zero + weather.Moment(point.GetTick()), Strength: uint8(point.GetStrength()), Direction: uint8(point.GetDirection())})
		}
	}
}

// strength is how strong something is at a moment.
func (area *knownArea) strength(kind playv1alpha1.WeatherLine_Kind, moment weather.Moment) int64 {
	return weather.StrengthAt(area.lines[kind], moment)
}

// goOn lets snow and water follow up to a moment.
func (area *knownArea) goOn(calendar *weather.Calendar, now weather.Moment) {
	for area.stepped+weather.StepTicks <= now {
		area.stepped += weather.StepTicks
		area.ground = area.ground.Step(area.strength(playv1alpha1.WeatherLine_KIND_RAIN, area.stepped), area.strength(playv1alpha1.WeatherLine_KIND_SNOW, area.stepped),
			calendar.Temperature(area.stepped)+area.warmer)
	}
}

// handleWeather tells date and weather.
func (client *client) handleWeather(words []string) (bool, error) {
	if words[0] != "weather" {
		return false, nil
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.calendar == nil {
		return true, errors.New("this world has no calendar, or you are not in it")
	}
	now := client.zero + weather.Moment(client.newest) + weather.Moment(time.Since(client.heardAt)/stepTime)
	date := client.calendar.At(now)
	month := client.calendar.Months[date.Month-1]
	hour, minute := date.Hour, date.Minute
	if client.calendar.FixedHour != nil {
		hour, minute = *client.calendar.FixedHour, 0
	}
	fmt.Fprintf(client.output, "It is %d:%02d on day %d of %s in year %d, %s.\n", hour, minute, date.Day, month.Name, date.Year, month.SeasonName)
	here := client.areaHere()
	for _, name := range slices.Sorted(maps.Keys(client.known)) {
		area := client.known[name]
		area.goOn(client.calendar, now)
		var falls []string
		for _, kind := range []playv1alpha1.WeatherLine_Kind{playv1alpha1.WeatherLine_KIND_RAIN, playv1alpha1.WeatherLine_KIND_SNOW, playv1alpha1.WeatherLine_KIND_FOG, playv1alpha1.WeatherLine_KIND_WIND} {
			if strength := area.strength(kind, now); strength > 0 {
				falls = append(falls, fmt.Sprintf("%s %d", strings.ToLower(strings.TrimPrefix(kind.String(), "KIND_")), strength))
			}
		}
		if len(falls) == 0 {
			falls = []string{"clear"}
		}
		note := ""
		if name == here {
			note = " (here)"
		}
		fmt.Fprintf(client.output, "%s%s: %d degrees, %s. Snow %.1f%%, wet %.1f%%.%s\n", name, note, client.calendar.Temperature(now)+area.warmer, strings.Join(falls, ", "),
			float64(area.ground.Snow)/1000, float64(area.ground.Wet)/1000, area.does)
	}
	return true, nil
}

// areaHere is the area of the zone where the character is, if its piece was fetched.
func (client *client) areaHere() string {
	at := client.at.Tile()
	name := ""
	for _, piece := range client.chunks[tile{client.level, at.X >> 5, at.Y >> 5}] {
		if kept := client.kept[piece]; kept != nil {
			if zone := kept.ZoneGrid[(at.Y&31)*32+at.X&31]; zone > 0 {
				name = textOf(kept.Zones[zone-1]["weather_area"])
			}
		}
	}
	return name
}

func textOf(value twpiece.Value) string {
	text, _ := value.(string)
	return text
}
