package weather

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// brynknot is the calendar of the real world, by its numbers.
func brynknot() *Calendar {
	calendar := &Calendar{Began: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), DayTicks: 90_000}
	for index, degrees := range []int64{-3, -1, 4, 9, 14, 18, 19, 17, 13, 8, 3, -1} {
		calendar.Months = append(calendar.Months, Month{Season: (index + 1) / 3 % 4, Temperature: degrees})
	}
	return calendar
}

func climates() map[string]*Climate {
	usual, fog := [4]int64{50, 50, 50, 50}, [4]int64{12, 12, 12, 40}
	return map[string]*Climate{
		"mild": {SpellPercent: usual, FogPercent: fog}, "foothills": {Warmer: -10, SpellPercent: usual, FogPercent: fog},
		"cold": {Warmer: -22, SpellPercent: [4]int64{83, 83, 83, 83}, FogPercent: fog}, "warm": {Warmer: 8, SpellPercent: usual, FogPercent: fog},
		"dry": {Warmer: 12, SpellPercent: [4]int64{4, 4, 4, 4}},
	}
}

func one(t *testing.T, climate *Climate, secret byte, begins Moment, forced ...Forced) *Sky {
	t.Helper()
	sky, err := New([]Area{{ID: "here", Source: "here", Climate: climate, Calendar: brynknot()}}, Secret{secret}, begins, forced)
	if err != nil {
		t.Fatal(err)
	}
	return sky
}

// The examples of the protocol, which every implementation has to match.
func TestExamplesOfTheProtocol(t *testing.T) {
	directory, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/atrinik/protocol").Output()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(directory)), "fixtures", "play-weather-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	type points []struct {
		Tick                int64
		Strength, Direction uint8
	}
	type message struct {
		Now   int64
		Start *struct {
			Warmer int64
			Ground struct{ Tick, Snow, Wet int64 }
		}
		Lines []struct {
			Kind   string
			Points points
		}
	}
	var examples struct {
		Calendars map[string]struct {
			DayTicks, Midnight, Day, Month, Year int64
			FixedHour, FixedMonth                *int
			Months                               []struct{ Temperature int64 }
		}
		Temperatures []struct {
			Calendar string
			At       [][2]int64
		}
		Strengths []struct {
			Name   string
			Points points
			At     [][3]int64
		}
		Grounds []struct {
			Name, Calendar string
			message
			Then []message
			At   [][3]int64
		}
	}
	if err := json.Unmarshal(data, &examples); err != nil {
		t.Fatal(err)
	}
	if len(examples.Temperatures) == 0 || len(examples.Strengths) == 0 || len(examples.Grounds) == 0 {
		t.Fatal("there are no examples")
	}
	calendars, first := map[string]*Calendar{}, map[string]Moment{}
	for name, told := range examples.Calendars {
		calendar := &Calendar{DayTicks: told.DayTicks, FixedHour: told.FixedHour, FixedMonth: told.FixedMonth}
		for _, month := range told.Months {
			calendar.Months = append(calendar.Months, Month{Temperature: month.Temperature})
		}
		calendars[name] = calendar
		first[name] = calendar.When(Date{Year: told.Year, Month: int(told.Month), Day: int(told.Day)}) - Moment(told.Midnight)
	}
	for _, example := range examples.Temperatures {
		for _, at := range example.At {
			if got := calendars[example.Calendar].Temperature(first[example.Calendar] + Moment(at[0])); got != at[1] {
				t.Errorf("%s at %d: %d degrees, not %d", example.Calendar, at[0], got, at[1])
			}
		}
	}
	read := func(told points, zero Moment) (made []Point) {
		for _, point := range told {
			made = append(made, Point{At: zero + Moment(point.Tick), Strength: point.Strength, Direction: point.Direction})
		}
		return made
	}
	for _, example := range examples.Strengths {
		for _, at := range example.At {
			if got := StrengthAt(read(example.Points, 0), Moment(at[0])); got != at[1] {
				t.Errorf("%s at %d: %d, not %d", example.Name, at[0], got, at[1])
			}
		}
	}
	names := map[string]Kind{"KIND_RAIN": Rain, "KIND_SNOW": Snow, "KIND_FOG": Fog, "KIND_WIND": Wind}
	for _, example := range examples.Grounds {
		zero := first[example.Calendar]
		area := &area{Area: Area{Calendar: calendars[example.Calendar], Climate: &Climate{}}, isForced: true}
		hear := func(told message) {
			if start := told.Start; start != nil {
				area.lines = [kinds]line{}
				area.ground, area.stepped, area.Climate.Warmer = Ground{start.Ground.Snow, start.Ground.Wet}, zero+Moment(start.Ground.Tick), start.Warmer
			}
			for _, line := range told.Lines {
				area.lines[names[line.Kind]].add(read(line.Points, zero)...)
			}
		}
		hear(example.message)
		sky := &Sky{}
		for _, at := range example.At {
			for area.stepped < zero+Moment(at[0]) {
				if len(example.Then) > 0 && zero+Moment(example.Then[0].Now) < area.stepped+StepTicks {
					hear(example.Then[0])
					example.Then = example.Then[1:]
					continue
				}
				sky.move(area, area.stepped+StepTicks)
			}
			if got := [3]int64{int64(area.stepped - zero), area.ground.Snow, area.ground.Wet}; got != at {
				t.Errorf("%s: tick, snow and wet are %v, not %v", example.Name, got, at)
			}
		}
	}
}

func TestDates(t *testing.T) {
	calendar := brynknot()
	for _, want := range []Date{{1, 1, 1, 0, 0, 0}, {1, 1, 1, 23, 59, 0}, {3, 12, 28, 19, 30, 0}, {2, 7, 15, 6, 59, 0}} {
		got := calendar.At(calendar.When(want))
		got.Midnight = 0
		if got != want {
			t.Errorf("%v became %v", want, got)
		}
		if before := calendar.At(calendar.When(want) - 1); before.Minute == want.Minute {
			t.Errorf("%v does not begin with its first tick", want)
		}
	}
	night, noon := Hours{19 * 60, 6*60 + 59}, 12
	at := func(hour, minute int) Moment {
		return calendar.When(Date{Year: 2, Month: 3, Day: 4, Hour: hour, Minute: minute})
	}
	for hour, want := range map[int]bool{18: false, 19: true, 23: true, 0: true, 6: true, 7: false, 12: false} {
		if night.Has(calendar, at(hour, 0)) != want {
			t.Errorf("at %d", hour)
		}
	}
	if !night.Has(calendar, at(7, 0)-1) || night.Has(calendar, at(7, 0)) {
		t.Error("the last minute does not count, or more than it")
	}
	if next, comes := night.Next(calendar, at(7, 0)); !comes || next != at(19, 0) {
		t.Error("the night does not come next")
	}
	if next, comes := night.Next(calendar, at(19, 0)); !comes || next != at(19, 0)+90_000 {
		t.Error("the next night is not a day later")
	}
	calendar.FixedHour = &noon
	if _, comes := night.Next(calendar, at(7, 0)); comes || night.Has(calendar, at(23, 0)) {
		t.Error("night comes where it is always noon")
	}
}

// What players are told is all that they need to have the same weather, and it never
// changes what they know.
func TestTellingIsEnough(t *testing.T) {
	const ticks = 2 * 90_000
	sky := one(t, climates()["cold"], 5, brynknot().When(Date{Year: 1, Month: 12, Day: 20, Hour: 2}))
	first := sky.State(0)
	page := func(state State) *area {
		known := &area{Area: sky.areas[0].Area, ground: state.Ground, stepped: state.Stepped, isForced: true}
		for kind, points := range state.Lines {
			known.lines[kind].add(points...)
		}
		return known
	}
	pages, own := []*area{page(first)}, &Sky{}
	changes := 0
	for tick := uint32(1); tick <= ticks; tick++ {
		news, _ := sky.Advance(tick)
		for _, fresh := range news {
			changes++
			for kind, points := range fresh.Lines {
				if len(points) == 0 {
					continue
				}
				if points[0].At < sky.Now()+600 {
					t.Fatalf("a point is told only %d ticks before", points[0].At-sky.Now())
				}
				for _, page := range pages {
					known, last := page.lines[kind].points, Point{}
					if len(known) > 0 {
						last = known[len(known)-1]
					}
					if last.Strength != points[0].Strength || len(known) > 0 && points[0].At <= last.At || last.Strength > 0 && last.Direction != points[0].Direction {
						t.Fatalf("%v does not follow %v", points[0], last)
					}
					page.lines[kind].add(points...)
				}
			}
		}
		if tick%9_973 == 0 {
			pages = append(pages, page(sky.State(0)))
		}
		for _, page := range pages {
			own.move(page, sky.Now())
			if page.ground != sky.areas[0].ground || page.stepped != sky.areas[0].stepped {
				t.Fatalf("at tick %d a page has %v, not %v", tick, page.ground, sky.areas[0].ground)
			}
			for kind := range page.lines {
				if StrengthAt(page.lines[kind].points, sky.Now()) != StrengthAt(sky.areas[0].lines[kind].points, sky.Now()) {
					t.Fatalf("at tick %d a page has other weather", tick)
				}
			}
		}
	}
	if changes < 4 {
		t.Errorf("only %d changes were told", changes)
	}
}

// Players hear of a beginning two minutes before it, and of an end two minutes before
// it as well.
func TestNothingIsToldEarly(t *testing.T) {
	sky := one(t, climates()["mild"], 1, 0)
	begins, ends := 0, 0
	for tick := uint32(1); tick < 20*windowTicks; tick++ {
		news, _ := sky.Advance(tick)
		for _, fresh := range news {
			for _, points := range fresh.Lines {
				for index, point := range points {
					if point.At > sky.Now()+3*aheadTicks {
						t.Fatalf("%v is told %d ticks before", point, point.At-sky.Now())
					}
					if index == 0 && point.At != sky.Now()+aheadTicks {
						t.Fatalf("a change is told %d ticks before", point.At-sky.Now())
					}
				}
				if len(points) == 2 && points[0].Strength == 0 {
					begins++
				} else if len(points) == 2 {
					ends++
				}
			}
		}
	}
	if begins < 4 || ends < 4 {
		t.Errorf("%d begin and %d end", begins, ends)
	}
}

// A server that starts again has the same weather, and the same snow.
func TestRestart(t *testing.T) {
	for name, climate := range climates() {
		for month := 1; month <= 12; month++ {
			begins := brynknot().When(Date{Year: 2, Month: month, Day: 1})
			runs := one(t, climate, byte(month), begins)
			later := begins + pastTicks + 12_345
			runs.move(runs.areas[0], later)
			again := one(t, climate, byte(month), later)
			if a, b := runs.areas[0], again.areas[0]; a.ground != b.ground || a.stepped != b.stepped {
				t.Errorf("%s in month %d: %v before and %v after", name, month, a.ground, b.ground)
			}
			for kind := range kinds {
				if StrengthAt(runs.areas[0].lines[kind].points, later) != StrengthAt(again.areas[0].lines[kind].points, later) {
					t.Errorf("%s in month %d has other weather", name, month)
				}
			}
		}
	}
}

func TestAreasAndSecrets(t *testing.T) {
	climate, calendar := climates()["mild"], brynknot()
	areas := []Area{{ID: "wood", Source: "wood", Climate: climate, Calendar: calendar}, {ID: "town", Source: "wood", Climate: climate, Calendar: calendar}, {ID: "far", Source: "far", Climate: climate, Calendar: calendar}}
	weather := func(secret byte) (text [3]string) {
		sky, err := New(areas, Secret{secret}, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		for index, area := range sky.areas {
			sky.move(area, 10*windowTicks)
			for window := range int64(40) {
				sky.addSpell(area, window)
			}
			encoded, _ := json.Marshal(area.lines[Rain].points)
			text[index] = string(encoded)
		}
		return text
	}
	one, two := weather(1), weather(2)
	if one[0] != one[1] || one[0] == one[2] || one[0] == two[0] || one != weather(1) {
		t.Error("an area does not have its own weather, a town not that around it, or the secret does not count")
	}
}

func TestForced(t *testing.T) {
	begins := brynknot().When(Date{Year: 1, Month: 7, Day: 3, Hour: 12})
	depth := uint8(70)
	sky := one(t, climates()["mild"], 3, begins, Forced{Area: "here", Strengths: [3]uint8{90, 0, 40}, Depth: &depth})
	if got := sky.State(0).Ground.Snow; got != 70_000 {
		t.Error("the snow is", got, "deep")
	}
	flashes := []uint32{}
	for tick := uint32(1); tick < 20_000; tick++ {
		news, flashing := sky.Advance(tick)
		if len(news) > 0 {
			t.Fatal("something else comes")
		}
		if len(flashing) > 0 {
			flashes = append(flashes, tick)
		}
	}
	state := sky.State(0)
	if StrengthAt(state.Lines[Rain], sky.Now()) != 90 || StrengthAt(state.Lines[Fog], sky.Now()) != 40 || state.Lines[Snow] != nil || state.Ground.Wet != MostGround {
		t.Errorf("the weather is %+v", state)
	}
	for index := 1; index < len(flashes); index++ {
		if between := flashes[index] - flashes[index-1]; between < shortestFlash || between > longestFlash {
			t.Errorf("%d ticks between two flashes", between)
		}
	}
	if len(flashes) < 15 {
		t.Errorf("only %d flashes", len(flashes))
	}
	tooDeep := uint8(101)
	for _, wrong := range []Forced{{Area: "nowhere"}, {Area: "here", Strengths: [3]uint8{101, 0, 0}}, {Area: "here", Depth: &tooDeep}} {
		if _, err := New([]Area{sky.areas[0].Area}, Secret{}, 0, []Forced{wrong}); err == nil {
			t.Errorf("%v is possible", wrong)
		}
	}
}

func TestAlwaysFog(t *testing.T) {
	climate := &Climate{SpellPercent: [4]int64{50, 50, 50, 50}, FogPercent: [4]int64{100, 100, 100, 100}, Always: [3]uint8{0, 0, 40}}
	sky := one(t, climate, 1, 5_000_000)
	for tick := uint32(1); tick < 100_000; tick++ {
		news, _ := sky.Advance(tick)
		for _, fresh := range news {
			if len(fresh.Lines[Fog]) > 0 {
				t.Fatal("the fog changes")
			}
		}
	}
	if state := sky.State(0); StrengthAt(state.Lines[Fog], sky.Now()) != 40 {
		t.Error("there is no fog")
	}
}

// A year has about as much of everything as the design says.
func TestYear(t *testing.T) {
	calendar := brynknot()
	year := calendar.DayTicks * daysPerMonth * 12
	for name, want := range map[string]struct{ wetLow, wetHigh, bareWinter, slowWinter int64 }{
		"mild": {17, 24, 25, 40}, "cold": {29, 38, 0, 100}, "dry": {0, 4, 90, 1}, "warm": {17, 24, 100, 0},
	} {
		var falls, bare, slow, steps, winter, storms, wet, snows int64
		for secret := range byte(3) {
			sky := one(t, climates()[name], secret, 0)
			area := sky.areas[0]
			for moment := Moment(0); int64(moment) < year; moment += StepTicks {
				sky.move(area, moment)
				strength := max(StrengthAt(area.lines[Rain].points, moment), StrengthAt(area.lines[Snow].points, moment))
				if min(StrengthAt(area.lines[Rain].points, moment), StrengthAt(area.lines[Snow].points, moment)) > 0 {
					t.Fatal("it rains and snows at once")
				}
				steps++
				if strength > 0 {
					falls++
				}
				if strength >= Storm {
					storms++
				}
				if area.lines[Snow].points != nil && StrengthAt(area.lines[Snow].points, moment) > 0 {
					snows++
				}
				if area.ground.Wet > 30_000 {
					wet++
				}
				if calendar.month(moment).Season == 0 {
					winter++
					if area.ground.Snow < 3_000 {
						bare++
					}
					if area.ground.Snow >= 30_000 {
						slow++
					}
				}
			}
		}
		t.Logf("%s: falls %d%%, storm %d%%, snow falls %d%%, puddles %d%%, in winter bare %d%% and slow %d%%", name,
			100*falls/steps, 100*storms/steps, 100*snows/steps, 100*wet/steps, 100*bare/winter, 100*slow/winter)
		if got := 100 * falls / steps; got < want.wetLow || got > want.wetHigh {
			t.Errorf("%s: rain or snow falls %d%% of the time", name, got)
		}
		if name == "warm" && snows > 0 {
			t.Error("it snows where it is warm")
		}
		if got := 100 * bare / winter; got < want.bareWinter {
			t.Errorf("%s: bare in only %d%% of the winter", name, got)
		}
		if got := 100 * slow / winter; got > want.slowWinter {
			t.Errorf("%s: deep snow in %d%% of the winter", name, got)
		}
	}
}
