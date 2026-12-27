package world

import (
	"cmp"
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/atrinik/server/internal/weather"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

const weatherPack = "testdata/weather.twpack"

func TestWeatherOfTheWorld(t *testing.T) {
	world, err := Load(t.Context(), weatherPack)
	if err != nil {
		t.Fatal(err)
	}
	calendar, night := world.Calendar("overworld"), world.Calendar("hall")
	if calendar.DayTicks != 90_000 || len(calendar.Months) != 12 || calendar.Months[11].SeasonName != "Cold Season" || calendar.Months[5] != (weather.Month{Name: "Month 6", Season: 2, SeasonName: "Hot Season", Temperature: 18}) {
		t.Errorf("the calendar is %+v", calendar)
	}
	if night.DayTicks != 12_000 || night.FixedHour == nil || *night.FixedHour != 0 || night.FixedMonth != nil {
		t.Errorf("the calendar of the hall is %+v", night)
	}
	areas := world.WeatherAreas()
	var names []string
	for _, area := range areas {
		names = append(names, area.ID+" "+area.Source)
		if want := map[bool]*weather.Calendar{true: night, false: calendar}[area.ID == "darkness"]; area.Calendar != want {
			t.Errorf("%s has the calendar %+v", area.ID, area.Calendar)
		}
	}
	if want := []string{"darkness darkness", "mountains mountains", "secret_vault secret_vault", "village wood", "wood wood"}; !slices.Equal(names, want) {
		t.Fatalf("the areas are %q", names)
	}
	if climate := areas[2].Climate; !climate.IsInsideToo || climate.Always[weather.Fog] != 40 || areas[1].Climate.Warmer != -22 || areas[4].Climate.FogPercent != [4]int64{12, 12, 12, 40} {
		t.Error("a climate is wrong")
	}

	told := func(position Position, found ...int) (all []string) {
		for _, chunk := range world.Around(position, found) {
			for _, name := range chunk.Names {
				for _, area := range world.AreasIn(name) {
					all = append(all, areas[area].ID)
				}
			}
		}
		slices.Sort(all)
		return slices.Compact(all)
	}
	start := world.Start()
	if got := told(start); !slices.Equal(got, []string{"village", "wood"}) {
		t.Errorf("at the start one is told of %q", got)
	}
	room, isHidden := world.cut.RoomAt(twpiece.Tile{Plane: "overworld", Layer: -1, X: 62, Y: 1658})
	if !isHidden {
		t.Fatal("the room is not hidden")
	}
	if got := told(start, room); !slices.Equal(got, []string{"secret_vault", "village", "wood"}) {
		t.Errorf("with the room one is told of %q", got)
	}
}

func TestOpenSky(t *testing.T) {
	world, err := Load(t.Context(), weatherPack)
	if err != nil {
		t.Fatal(err)
	}
	open := make(map[string]bool)
	random := rand.New(rand.NewPCG(1, 2))
	for area, kind := range world.WeatherAreas() {
		for range 20_000 {
			plane, level, x, y, found := world.OpenTile(area, random)
			if !found {
				break
			}
			open[fmt.Sprintf("%s %s,%d,%d,%d", kind.ID, plane, level, x, y)] = true
		}
	}
	for tile, want := range map[string]bool{
		"village overworld,0,36,1651":    true,
		"village overworld,0,43,1636":    false, // under the roof
		"village overworld,0,53,1633":    false, // under a floor
		"village overworld,0,55,1633":    true,
		"wood overworld,0,70,1651":       true,
		"village overworld,0,70,1651":    false,
		"darkness hall,0,34,1634":        true,
		"mountains overworld,0,200,1640": true,
	} {
		if open[tile] != want {
			t.Errorf("%s: open is %t", tile, open[tile])
		}
	}
	for tile := range open {
		if strings.HasPrefix(tile, "secret_vault") {
			t.Fatalf("%s is in a hidden room", tile)
		}
	}
}

// Browsers get the area of each zone and the kind of each ground. Worlds without areas
// keep the rules that they had.
func TestWeatherInPieces(t *testing.T) {
	world, err := Load(t.Context(), weatherPack)
	if err != nil {
		t.Fatal(err)
	}
	grounds := make(map[any]bool)
	for _, piece := range world.pieces {
		decoded, err := twpiece.Decode(piece.Plain)
		if err != nil {
			t.Fatal(err)
		}
		for _, look := range decoded.Looks {
			if look.Tag == "ground" {
				grounds[look.Fields[groundField]] = true
			} else if look.Fields[groundField] != nil {
				t.Error("something else than ground says what snow does there")
			}
		}
	}
	if !grounds["soil"] || !grounds["hard"] || !grounds["water"] {
		t.Errorf("the grounds are %v", grounds)
	}
	old, err := Load(t.Context(), testPack)
	if err != nil {
		t.Fatal(err)
	}
	if old.Calendar("overworld") != nil || len(old.WeatherAreas()) > 0 {
		t.Error("an old world has weather")
	}
}

func TestHours(t *testing.T) {
	for text, want := range map[string]weather.Hours{"19:00 - 6:59": {From: 1140, To: 419}, "14:00-16:00": {From: 840, To: 960}, "08:30 - 23:00": {From: 510, To: 1380}} {
		if got, err := readHours(text); err != nil || got != want {
			t.Errorf("%q is %v: %v", text, got, err)
		}
	}
	for _, text := range []string{"24:00-3:00", "7-19", "7:60-8:00", "at night"} {
		if _, err := readHours(text); err == nil {
			t.Errorf("%q is accepted", text)
		}
	}
	world, err := Load(t.Context(), weatherPack)
	if err != nil {
		t.Fatal(err)
	}
	bats := 0
	for _, spawn := range world.Spawns() {
		for _, creature := range spawn.Creatures {
			if (creature.Hours != nil) != (world.Look(creature.Look).Name == "bat") {
				t.Error("the wrong creature has hours")
			}
			if creature.Hours != nil {
				bats++
			}
		}
	}
	if bats != 1 {
		t.Errorf("%d creatures have hours", bats)
	}
}

// TestRealYear prints a year of the weather in each climate of a world. A world without
// a calendar gets that of the small one.
func TestRealYear(t *testing.T) {
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		t.Skip("ATRINIK_TEST_PACK names no world")
	}
	world, err := Load(context.Background(), pack)
	if err != nil {
		t.Fatal(err)
	}
	calendar := world.climate.usual
	if calendar == nil {
		small, err := Load(t.Context(), weatherPack)
		if err != nil {
			t.Fatal(err)
		}
		calendar = small.climate.usual
	}
	areas := slices.Clone(world.climate.areas)
	for index := range areas {
		areas[index].Calendar = cmp.Or(areas[index].Calendar, calendar)
		most := 0
		for _, chunk := range world.climate.open[index] {
			most += chunk.openTiles
		}
		t.Logf("%-28s %7d tiles under the open sky, the weather of %s, %+d degrees", areas[index].ID, most, areas[index].Source, areas[index].Climate.Warmer)
	}
	for _, line := range weather.Year(areas) {
		t.Log(line)
	}
}

func TestBadCalendarsAndClimates(t *testing.T) {
	calendar := func(month, more string) string {
		return `{"day_minutes": 75, "year_1_began": "2026-11-01T00:00:00Z", "seasons": {"winter": "Cold"}, "months": [` + month + `]` + more + `}`
	}
	const good = `{"name": "One", "season": "winter", "temperature": -3}`
	if _, _, _, err := readCalendar([]byte(calendar(good, ""))); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		calendar(`{"name": "One", "season": "sommer", "temperature": 0}`, ""), calendar(`{"name": "One", "season": "winter", "temperature": -9223372036854775808}`, ""),
		calendar(good, `, "fixed_hour": 24`), calendar(good, `, "fixed_month": 2`), calendar("", ""),
	} {
		if _, _, _, err := readCalendar([]byte(text)); err == nil {
			t.Error("accepted:", text)
		}
	}
	if _, err := readClimate([]byte(`{"warmer": -22, "spell_percent": {"winter": 100}, "fog_percent": {"autumn": 0}}`)); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{`{"warmer": -9223372036854775808}`, `{"spell_percent": {"sommer": 50}}`, `{"spell_percent": {"summer": 500}}`, `{"fog_percent": {"summer": -1}}`, `{"always": {"fog": 101}}`} {
		if _, err := readClimate([]byte(text)); err == nil {
			t.Error("accepted:", text)
		}
	}
}

func TestOutside(t *testing.T) {
	world, err := Load(t.Context(), "testdata/winter.twpack")
	if err != nil {
		t.Fatal(err)
	}
	all := weather.Effects{SnowSlows: true, LimitsSight: true, Chills: true, ChangesHarm: true}
	for _, area := range world.WeatherAreas() {
		if want := map[bool]weather.Effects{true: all}[area.ID == "mountains"]; area.Effects != want {
			t.Errorf("the effects in %s are %+v", area.ID, area.Effects) // The isle is gentle.
		}
	}
	at := func(level int32, x, y int64) string {
		outside := world.Level("overworld", level).Outside(x, y)
		if outside.Area == 0 {
			return "none"
		}
		return fmt.Sprintf("%s %d", world.WeatherAreas()[outside.Area-1].ID, outside.Floor)
	}
	for _, test := range []struct {
		level int32
		x, y  int64
		want  string
	}{
		{0, 192, 1640, "mountains 0"}, {0, 193, 1640, "mountains 2"}, {0, 194, 1640, "mountains 3"}, {0, 195, 1640, "mountains 0"}, {0, 196, 1640, "mountains 1"},
		{0, 215, 1654, "none"}, {0, 212, 1662, "mountains 1"}, {0, 230, 1640, "isle 1"}, {0, 36, 1651, "village 1"}, {0, 9999, 1, "none"},
		{0, 43, 1636, "none"}, {0, 53, 1633, "none"}, {1, 53, 1633, "village 1"}, // under a roof, below a bridge, and on it
		{-1, 62, 1658, "secret_vault 2"}, {-1, 52, 1658, "none"}, // in the hidden room, where fog is inside too, and in the cellar
	} {
		if got := at(test.level, test.x, test.y); got != test.want {
			t.Errorf("%d,%d,%d: %s, not %s", test.level, test.x, test.y, got, test.want)
		}
	}
	var fires []string
	for _, edge := range [][4]int64{{202, 1639, 208, 1645}, {206, 1639, 212, 1645}, {214, 1652, 220, 1658}} {
		world.Level("overworld", 0).Fires(edge[0], edge[1], edge[2], edge[3], func(x, y int64) { fires = append(fires, fmt.Sprint(x, ",", y)) })
	}
	if want := []string{"205,1642", "217,1655"}; !slices.Equal(fires, want) {
		t.Errorf("the fires are %q", fires)
	}
	for _, spawn := range world.Spawns() {
		for _, creature := range spawn.Creatures {
			if creature.IsOverSnow != (world.Look(creature.Look).Name == "bat") {
				t.Error("the wrong creature is not slowed by snow")
			}
		}
	}
}
