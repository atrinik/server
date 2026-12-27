package weather

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// called is a sky and the same one in which nobody calls.
func called(t *testing.T, climate *Climate, secret byte, begins Moment, forced ...Forced) (sky, usual *Sky) {
	t.Helper()
	return one(t, climate, secret, begins, forced...), one(t, climate, secret, begins, forced...)
}

func (sky *Sky) strength(kind Kind) int64 {
	return StrengthAt(sky.areas[0].lines[kind].points, sky.now)
}

// What is called comes, stays and goes at any time of the ordinary weather, which goes on
// afterwards as if nothing had been. A page that counts on from what it is told agrees.
func TestCall(t *testing.T) {
	t.Parallel()
	meetsSpell := 0
	for secret := range byte(24) {
		for _, call := range []Call{CallRain, CallSnow, CallClear} {
			sky, usual := called(t, climates()["cold"], secret, brynknot().When(Date{Year: 1, Month: 9, Day: 1 + int(secret)}))
			at := uint32(secret)*1_999 + 1
			for tick := uint32(1); tick <= at; tick++ {
				sky.Advance(tick)
				usual.Advance(tick)
			}
			if left := sky.Call(0, call); left != 0 {
				t.Fatal("the first call has to wait", left)
			}
			if sky.strength(Snow) > 0 {
				meetsSpell++
			}
			var page *area
			learn := func() {
				state := sky.State(0)
				page = &area{Area: sky.areas[0].Area, ground: state.Ground, stepped: state.Stepped, isForced: true}
				for kind, points := range state.Lines {
					page.lines[kind].add(points...)
				}
			}
			learn()
			before := [kinds]int64{}
			for kind := range kinds {
				before[kind] = sky.strength(kind)
				if before[kind] != usual.strength(kind) {
					t.Fatal("the weather jumps when somebody calls")
				}
			}
			anew := 0
			for tick := at + 1; tick < at+60*ticksPerMinute; tick++ {
				news, _ := sky.Advance(tick)
				usual.Advance(tick)
				for _, fresh := range news {
					if fresh.IsAnew {
						anew++
						learn()
						continue
					}
					for kind, points := range fresh.Lines {
						page.lines[kind].add(points...)
					}
				}
				(&Sky{}).move(page, sky.now)
				if page.ground != sky.areas[0].ground {
					t.Fatalf("a page has %v, not %v", page.ground, sky.areas[0].ground)
				}
				for kind := range kinds {
					now := sky.strength(kind)
					if StrengthAt(page.lines[kind].points, sky.now) != now {
						t.Fatal("a page has other weather")
					}
					if max(now-before[kind], before[kind]-now) > 1 {
						t.Fatalf("%d goes from %d to %d at once", kind, before[kind], now)
					}
					before[kind] = now
				}
				since := tick - at
				rain, snow, fog := sky.strength(Rain), sky.strength(Snow), sky.strength(Fog)
				switch {
				case rain > 0 && snow > 0 && since < 14*ticksPerMinute:
					t.Fatal("it rains and snows")
				case since >= aheadTicks && since <= aheadTicks+callTicks:
					want := map[Call][2]int64{CallRain: {60, 0}, CallSnow: {0, 60}}[call]
					if rain != want[0] || snow != want[1] || fog != 0 {
						t.Fatalf("after %d ticks there are %d rain, %d snow and %d fog", since, rain, snow, fog)
					}
				case since >= aheadTicks+callTicks+2*growTicks:
					for kind := range kinds {
						// Up to the next point it can be 1 less, as it begins at a rounded one.
						if off := usual.strength(kind) - sky.strength(kind); off < -1 || off > 1 || off != 0 && since > 45*ticksPerMinute {
							t.Fatalf("after %d ticks the ordinary weather is not back", since)
						}
					}
				}
			}
			if anew != 1 {
				t.Errorf("the area is told anew %d times", anew)
			}
		}
	}
	if meetsSpell < 6 || meetsSpell > 66 {
		t.Errorf("only %d of 72 calls meet snow, or all do", meetsSpell)
	}
}

// A spell that begins just when a call has ended comes slowly, like any other.
func TestSpellAtTheEndOfACall(t *testing.T) {
	t.Parallel()
	met := 0
	for secret := range byte(12) {
		sky, _ := called(t, climates()["mild"], secret, 0)
		begins := Moment(0)
		for window := int64(1); begins == 0; window++ {
			if spell, comes := sky.spellIn(sky.areas[0], window); comes {
				begins = spell.begins
			}
		}
		for early := range Moment(10) {
			sky, usual := called(t, climates()["mild"], secret, 0)
			at := begins - (aheadTicks + callTicks + 2*growTicks) - 100 + 15*early
			if at < 1 {
				continue
			}
			met++
			before := int64(0)
			for tick := uint32(1); Moment(tick) < begins+3*growTicks; tick++ {
				sky.Advance(tick)
				usual.Advance(tick)
				if sky.now == at {
					sky.Call(0, CallClear)
				}
				now := sky.strength(Rain) + sky.strength(Snow)
				if sky.now > at+aheadTicks && now-before > 1 {
					t.Fatalf("it goes from %d to %d at once, %d ticks after the beginning", before, now, sky.now-begins)
				}
				before = now
			}
			if before == 0 {
				t.Error("what begins does not come")
			}
		}
	}
	if met < 30 {
		t.Errorf("only %d calls end when a spell begins", met)
	}
}

func TestCallsHaveToWait(t *testing.T) {
	sky, _ := called(t, climates()["mild"], 1, 0)
	sky.Advance(1)
	sky.Call(0, CallSnow)
	sky.Advance(2)
	if left := sky.Call(0, CallClear); left != callAgain-1 || sky.CallableIn(0) != left {
		t.Error("the next call has to wait", left)
	}
	for tick := uint32(3); tick <= 1+callAgain; tick++ {
		sky.Advance(tick)
	}
	if left := sky.Call(0, CallClear); left != 0 {
		t.Error("an hour later somebody still has to wait", left)
	}
}

// Before tick 0 of its calendar an area can be called as well.
func TestCallBeforeYearOne(t *testing.T) {
	sky, _ := called(t, climates()["mild"], 1, -1_000_000)
	if left := sky.Call(0, CallRain); left != 0 {
		t.Error(left)
	}
}

// Weather of the operator comes back after a call.
func TestCallOverForced(t *testing.T) {
	sky, usual := called(t, climates()["mild"], 1, 0, Forced{Area: "here", Strengths: [Wind]uint8{80, 0, 50}})
	for tick := uint32(1); tick < 20*ticksPerMinute; tick++ {
		sky.Advance(tick)
		usual.Advance(tick)
		if tick == ticksPerMinute {
			sky.Call(0, CallClear)
		}
		if tick == 5*ticksPerMinute && sky.strength(Rain)+sky.strength(Fog)+sky.strength(Wind) != 0 {
			t.Error("the sky is not clear")
		}
	}
	for kind := range kinds {
		if sky.strength(kind) != usual.strength(kind) {
			t.Error("the weather of the operator is not back", kind)
		}
	}
}

// People are right: what they say comes within the hours, and after "nothing" nothing does.
// isNow is what an outlook has to begin with.
func isNow(sky *Sky) []string {
	rain, snow, fog := sky.strength(Rain), sky.strength(Snow), sky.strength(Fog)
	switch {
	case max(rain, snow) >= Storm:
		return []string{"now_storm"}
	case snow > 0:
		return []string{"now_snow"}
	case rain > 0:
		return []string{"now_rain"}
	case fog > 0:
		return []string{"now_fog"}
	}
	return []string{}
}

func TestOutlook(t *testing.T) {
	t.Parallel()
	said := make(map[string]int)
	hours := Moment(outlookHours * brynknot().DayTicks / hoursPerDay)
	for secret := range byte(3) {
		for _, climate := range []string{"mild", "cold"} {
			begins := brynknot().When(Date{Year: 1, Month: 8, Day: 5})
			const step = 1_000
			sky := one(t, climates()[climate], secret, begins)
			type begin struct {
				at   Moment
				what string
			}
			type report struct {
				at      Moment
				outlook []string
				now     []string
			}
			var stops []begin
			var reports []report
			var seen []begin
			before := [kinds]int64{}
			for tick := uint32(1); tick < 400_000; tick++ {
				if tick < 380_000 && tick%step == 0 {
					reports = append(reports, report{sky.now, sky.Outlook(0), isNow(sky)})
				}
				sky.Advance(tick)
				for kind, name := range map[Kind]string{Rain: "rain", Snow: "snow", Fog: "fog"} {
					now := sky.strength(kind)
					if now > 0 && before[kind] == 0 {
						seen = append(seen, begin{sky.now, name})
					}
					if now == 0 && before[kind] > 0 {
						stops = append(stops, begin{sky.now, name})
					}
					if now >= Storm && kind != Fog {
						seen[len(seen)-1].what = "storm"
					}
					before[kind] = now
				}
			}
			for _, one := range reports {
				if !slices.Equal(one.outlook[:len(one.outlook)-1], one.now) {
					t.Errorf("at %d there is %q, but they say %q", one.at, one.now, one.outlook)
				}
				for _, name := range one.outlook {
					said[name]++
				}
				next := one.outlook[len(one.outlook)-1]
				// A point is not to be seen until its strength is 1, some ticks later.
				const slack = 60
				ends := false
				for _, stop := range stops {
					ends = ends || stop.at > one.at && stop.at <= one.at+hours+slack && (strings.TrimPrefix(one.outlook[0], "now_") == stop.what || one.outlook[0] == "now_storm" && stop.what != "fog")
				}
				if next == "ends" && !ends || next == "stays" && ends && !slices.ContainsFunc(stops, func(stop begin) bool { return stop.at > one.at+hours-slack && stop.at <= one.at+hours+slack }) {
					t.Errorf("at %d they say %q", one.at, one.outlook)
				}
				if next == "ends" || next == "stays" {
					next = "nothing"
				}
				isTrue := next == "nothing"
				for _, begin := range seen {
					// In its first minute it is still on its way to what it will be.
					isTrue = isTrue || begin.what == next && begin.at > one.at-growTicks && begin.at <= one.at+slack
					if begin.at <= one.at+slack || begin.at > one.at+hours+slack {
						continue
					}
					if next == "nothing" && begin.at <= one.at+hours {
						isTrue = false
					}
					isTrue = isTrue || begin.what == next
				}
				if !isTrue {
					t.Errorf("at %d they say %q", one.at, one.outlook)
				}
			}
		}
	}
	for _, name := range Outlooks {
		if said[name] < 5 {
			t.Error("hardly ever said:", name, said)
		}
	}
}

// What somebody called is seen, but nobody knows it before. What the operator wants stays.
func TestOutlookOnACall(t *testing.T) {
	quiet := climates()["mild"]
	quiet.SpellPercent, quiet.FogPercent = [4]int64{}, [4]int64{}
	sky, _ := called(t, quiet, 1, 0)
	sky.Advance(1)
	sky.Call(0, CallSnow)
	if said := sky.Outlook(0); !reflect.DeepEqual(said, []string{"nothing"}) {
		t.Error(said)
	}
	for tick := uint32(2); tick < 2*aheadTicks; tick++ {
		sky.Advance(tick)
	}
	if said := sky.Outlook(0); !reflect.DeepEqual(said, []string{"now_snow", "ends"}) {
		t.Error(said)
	}
	for strengths, want := range map[[Wind]uint8]string{{Rain: 50}: "now_rain", {Snow: 95}: "now_storm", {Fog: 60}: "now_fog"} {
		sky, _ := called(t, climates()["mild"], 1, 0, Forced{Area: "here", Strengths: strengths})
		for tick := uint32(1); tick < 3*aheadTicks; tick++ {
			sky.Advance(tick)
		}
		if said := sky.Outlook(0); !reflect.DeepEqual(said, []string{want, "stays"}) {
			t.Error(want, said)
		}
	}
}

// A storm is announced until it is one, and rain until the first drop.
func TestOutlookWhileItGrows(t *testing.T) {
	t.Parallel()
	storms := 0
	for secret := range byte(40) {
		sky, _ := called(t, climates()["warm"], secret, 0)
		var next spell
		for window, comes := int64(1), false; !comes; window++ {
			next, comes = sky.spellIn(sky.areas[0], window)
		}
		if next.kind != Rain || next.strength < Storm && storms > 0 && secret > 10 {
			continue
		}
		sky, _ = called(t, climates()["warm"], secret, 0)
		for tick := uint32(1); Moment(tick) < next.begins+growTicks+5; tick++ {
			if sky.Advance(tick); sky.now < next.begins-growTicks {
				continue
			}
			said, isHere := sky.Outlook(0), sky.strength(Rain) > 0
			if next.strength >= Storm {
				if storms++; !slices.Contains(said, "storm") && !slices.Contains(said, "now_storm") {
					t.Fatal("nobody speaks of the storm:", said)
				}
			} else if !isHere && !slices.Contains(said, "rain") || isHere && !slices.Contains(said, "now_rain") {
				t.Fatal("nobody speaks of the rain:", said)
			}
		}
	}
	if storms == 0 {
		t.Error("no storm")
	}
}

// Nobody says that rain is on its way while it rains.
func TestOutlookOnMoreOfTheSame(t *testing.T) {
	t.Parallel()
	met := 0
	for secret := range byte(12) {
		sky, _ := called(t, climates()["cold"], secret, 0)
		var next spell
		for window, comes := int64(1), false; !comes; window++ {
			next, comes = sky.spellIn(sky.areas[0], window)
		}
		if sky, _ = called(t, climates()["cold"], secret, 0); next.kind != Snow || next.strength >= Storm {
			continue
		}
		met++
		for tick := uint32(1); Moment(tick) < next.begins-aheadTicks; tick++ {
			if sky.Advance(tick); sky.now == next.begins-3*aheadTicks {
				sky.Call(0, CallSnow)
			}
		}
		if said := sky.Outlook(0); !reflect.DeepEqual(said, []string{"now_snow", "stays"}) {
			t.Error(secret, said)
		}
	}
	if met < 3 {
		t.Error("hardly ever tried", met)
	}
}
