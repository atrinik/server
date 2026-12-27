package weather

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
)

// Storm is from which strength rain or snow is a storm.
const Storm = 75

const (
	// For each area the time is cut into windows. In each there is at most one spell of rain
	// or snow, which never leaves it.
	windowTicks   = 50 * ticksPerMinute
	shortestSpell = 10 * ticksPerMinute
	longestSpell  = 30 * ticksPerMinute
	// growTicks is how long it takes to get strong, first the wind, then what
	// falls. It fades for once to twice as long.
	growTicks = ticksPerMinute
	// aheadTicks is how long before a change players are told.
	aheadTicks = 2 * ticksPerMinute

	// Fog comes at most once a day, from firstFogHour on. In a shorter day than
	// leastFogDay it would switch on and off.
	firstFogHour = 3
	leastFogDay  = 10 * ticksPerMinute

	// pastTicks is how far back the server begins with the ground. A wrong
	// beginning is forgotten by then.
	pastTicks = 35 * 60 * ticksPerMinute
	// usualSnow is the beginning where it freezes on most days.
	usualSnow = 30_000

	shortestFlash = 10 * TicksPerSecond
	longestFlash  = 60 * TicksPerSecond
)

// Climate is how the weather of an area usually is.
type Climate struct {
	// Warmer is how many degrees warmer than the calendar it is.
	Warmer int64
	// SpellPercent is how likely rain or snow is in a window, and FogPercent how likely
	// a day has fog, by season.
	SpellPercent, FogPercent [len(Seasons)]int64
	// Always are the strengths of rain, snow and fog that never end.
	Always [Wind]uint8
	// IsInsideToo: the weather is also under roofs and in caves.
	IsInsideToo bool
	// CannotBeCalled: nobody can change it.
	CannotBeCalled bool
	Effects        Effects
}

// Area is a part of the world with one weather.
type Area struct {
	ID string
	// Source is the area whose ordinary weather it has: its own ID, or that of the
	// area it follows.
	Source   string
	Climate  *Climate
	Calendar *Calendar
	// Effects are those of the climate, or none in a gentle area.
	Effects Effects
	// CanBeCalled: players can call the weather there.
	CanBeCalled bool
}

// Forced is weather that the operator wants, to try it out.
type Forced struct {
	Area      string
	Strengths [Wind]uint8
	// Depth is how much of the deepest snow lies at the beginning, in percent. Without it
	// that is what the weather before has left.
	Depth *uint8
}

// Secret keeps players from working out the weather to come.
type Secret [32]byte

// Sky is the weather of all areas now. It is not for several goroutines.
type Sky struct {
	secret Secret
	begins Moment // of tick 0
	now    Moment
	areas  []*area
	random *rand.Rand
	news   []News
	flash  []int
}

type area struct {
	Area
	lines [kinds]line
	// ground is after the step at stepped.
	ground  Ground
	stepped Moment
	// window and day are the next ones to decide about. isForced: none is.
	window, day int64
	isForced    bool
	flash       Moment // the next one, or 0
	// usual is the ordinary weather while there is one that somebody has called, until
	// callEnds. From callable on somebody can.
	usual              *[kinds]line
	callEnds, callable Moment
}

// News are points that the lines of an area have from now on, and that players may
// know.
type News struct {
	Area  int
	Lines [kinds][]Point
	// IsAnew: the area is another one now, as State says.
	IsAnew bool
}

// State is an area as a player is told of it who does not know it yet.
type State struct {
	Ground  Ground
	Stepped Moment
	// Lines without any strength are empty.
	Lines [kinds][]Point
}

// New works out the weather for a server whose ticks begin at a moment.
func New(areas []Area, secret Secret, begins Moment, forced []Forced) (*Sky, error) {
	sky := &Sky{secret: secret, begins: begins, now: begins}
	dice := sky.decide("flash", "", int64(begins))
	sky.random = rand.New(rand.NewPCG(uint64(dice.below(1<<32)), uint64(dice.below(1<<32))))
	for _, kind := range areas {
		one := &area{Area: kind, callable: begins}
		one.stepped = Moment(down(int64(begins)-pastTicks, StepTicks) * StepTicks)
		one.window = down(int64(one.stepped), windowTicks)
		one.day = down(int64(one.stepped), kind.Calendar.DayTicks)
		if kind.Calendar.month(one.stepped).Temperature+kind.Climate.Warmer <= -10 {
			one.ground.Snow = usualSnow
		}
		for what, strength := range kind.Climate.Always {
			if strength > 0 {
				one.lines[what].add(Point{At: begins, Strength: strength, told: one.stepped})
			}
		}
		sky.move(one, begins)
		sky.areas = append(sky.areas, one)
	}
	for _, wanted := range forced {
		index := slices.IndexFunc(sky.areas, func(area *area) bool { return area.ID == wanted.Area })
		if index < 0 {
			return nil, fmt.Errorf("the world has no weather area %q", wanted.Area)
		}
		if max(wanted.Strengths[Rain], wanted.Strengths[Snow], wanted.Strengths[Fog]) > 100 || wanted.Depth != nil && *wanted.Depth > 100 {
			return nil, errors.New("weather has a strength and a depth from 0 to 100")
		}
		sky.areas[index].force(wanted.Strengths, begins)
		if wanted.Depth != nil {
			sky.areas[index].ground.Snow = int64(*wanted.Depth) * MostGround / 100
		}
	}
	for _, area := range sky.areas {
		for kind := range area.lines {
			area.lines[kind].tell(begins)
		}
	}
	return sky, nil
}

// force lets something else come than the ordinary weather, and never end.
func (area *area) force(strengths [Wind]uint8, now Moment) {
	area.lines, area.isForced = [kinds]line{}, true
	for kind, strength := range strengths {
		if strength > 0 {
			area.lines[kind].add(Point{At: now, told: now}, Point{At: now + growTicks, Strength: strength, told: now})
		}
	}
	if falls := max(strengths[Rain], strengths[Snow]); falls > 0 {
		wind := uint8(30)
		if falls >= Storm {
			wind = 85
		}
		area.lines[Wind].add(Point{At: now, Direction: 64, told: now}, Point{At: now + growTicks, Strength: wind, Direction: 64, told: now})
	}
}

// Moment is that of a tick.
func (sky *Sky) Moment(tick uint32) Moment { return sky.begins + Moment(tick) }

// Tick is that of a moment. It is below 0 before the server began.
func (sky *Sky) Tick(moment Moment) int32 { return int32(moment - sky.begins) }

// Now is the moment of the last Advance.
func (sky *Sky) Now() Moment { return sky.now }

// Advance goes on to a tick, one after the other. It returns what players may know from
// now on, and the areas with a flash. Both count until the next call.
func (sky *Sky) Advance(tick uint32) (news []News, flashes []int) {
	sky.now = sky.Moment(tick)
	sky.news, sky.flash = sky.news[:0], sky.flash[:0]
	for index, area := range sky.areas {
		sky.move(area, sky.now)
		fresh, isFresh := News{Area: index}, false
		if area.usual != nil && sky.now >= area.callEnds {
			sky.endCall(area)
			fresh.IsAnew, isFresh = true, true
		}
		for kind := range area.lines {
			if points := area.lines[kind].tell(sky.now); len(points) > 0 {
				fresh.Lines[kind], isFresh = slices.Clone(points), true
			}
		}
		if isFresh {
			sky.news = append(sky.news, fresh)
		}
		if sky.flashes(area) {
			sky.flash = append(sky.flash, index)
		}
	}
	return sky.news, sky.flash
}

// flashes says whether lightning strikes in an area now.
func (sky *Sky) flashes(area *area) bool {
	if StrengthAt(area.lines[Rain].points, sky.now) < Storm {
		area.flash = 0
		return false
	}
	strikes := area.flash != 0 && sky.now >= area.flash
	if strikes || area.flash == 0 {
		area.flash = sky.now + Moment(shortestFlash+sky.random.Int64N(longestFlash-shortestFlash+1))
	}
	return strikes
}

// State is an area now, for whoever does not know it yet.
func (sky *Sky) State(index int) State {
	area := sky.areas[index]
	state := State{Ground: area.ground, Stepped: area.stepped}
	for kind, line := range area.lines {
		points := line.points[:line.told]
		if slices.ContainsFunc(points, func(point Point) bool { return point.Strength > 0 }) {
			state.Lines[kind] = slices.Clone(points)
		}
	}
	return state
}

// move decides about the weather up to a moment, and lets snow and water follow.
func (sky *Sky) move(area *area, now Moment) {
	for area.stepped+StepTicks <= now {
		area.stepped += StepTicks
		sky.foresee(area, area.stepped)
		area.ground = area.ground.Step(StrengthAt(area.lines[Rain].points, area.stepped), StrengthAt(area.lines[Snow].points, area.stepped),
			area.Calendar.Temperature(area.stepped)+area.Climate.Warmer)
		for kind := range area.lines {
			area.lines[kind].forget(area.stepped)
			if area.usual != nil {
				area.usual[kind].forget(area.stepped)
			}
		}
	}
	sky.foresee(area, now)
}

// foresee decides about each window and day of which players may have to be told by
// a moment.
func (sky *Sky) foresee(area *area, now Moment) {
	if area.isForced {
		return
	}
	for ; area.window*windowTicks <= int64(now)+aheadTicks+growTicks; area.window++ {
		if area.hasSpells() {
			sky.addSpell(area, area.window)
		}
	}
	for ; area.day*area.Calendar.DayTicks <= int64(now)+aheadTicks; area.day++ {
		if area.hasFog() {
			sky.addFog(area, area.day)
		}
	}
}

// hasSpells and hasFog say whether these come and go in an area.
func (area *area) hasSpells() bool {
	return !area.isForced && area.Climate.Always[Rain] == 0 && area.Climate.Always[Snow] == 0
}

func (area *area) hasFog() bool {
	return !area.isForced && area.Climate.Always[Fog] == 0 && area.Calendar.DayTicks >= leastFogDay
}

// ordinary are the lines without what somebody has called.
func (area *area) ordinary() *[kinds]line {
	if area.usual != nil {
		return area.usual
	}
	return &area.lines
}

// spell is something that comes and goes.
type spell struct {
	kind                Kind
	begins, fades, ends Moment
	strength            uint8
	wind, direction     uint8
}

// spellIn is the rain or snow of a window, if there is any.
func (sky *Sky) spellIn(area *area, window int64) (spell, bool) {
	begins := Moment(window * windowTicks)
	dice := sky.decide("spell", area.Source, window)
	if dice.below(100) >= area.Climate.SpellPercent[area.Calendar.month(begins).Season] {
		return spell{}, false
	}
	length := shortestSpell + dice.below(longestSpell-shortestSpell+1)
	begins += Moment(growTicks + dice.below(windowTicks-growTicks-length))
	var strength, wind int64
	if dice.below(8) == 0 {
		strength, wind = Storm+dice.below(101-Storm), 70+dice.below(31)
	} else {
		strength, wind = 15+dice.below(51), 10+dice.below(41)
	}
	direction := uint8(dice.below(256))
	ends := begins + Moment(length)
	fades := ends - Moment(growTicks+dice.below(growTicks+1))
	kind := Rain
	if area.Calendar.Temperature(begins)+area.Climate.Warmer < 1 {
		kind = Snow
	}
	return spell{kind, begins, fades, ends, uint8(strength), uint8(wind), direction}, true
}

func (sky *Sky) addSpell(area *area, window int64) {
	if spell, comes := sky.spellIn(area, window); comes {
		lines := area.ordinary()
		lines[spell.kind].spell(spell.begins, spell.begins+growTicks, spell.fades, spell.ends, spell.strength, 0)
		lines[Wind].spell(spell.begins-growTicks, spell.begins, spell.fades, spell.ends, spell.wind, spell.direction)
	}
}

// fogIn is the fog of a day, if there is any. It fades as fast as it has come.
func (sky *Sky) fogIn(area *area, day int64) (spell, bool) {
	midnight, hour := Moment(day*area.Calendar.DayTicks), area.Calendar.DayTicks/hoursPerDay
	dice := sky.decide("fog", area.Source, day)
	if dice.below(100) >= area.Climate.FogPercent[area.Calendar.month(midnight).Season] {
		return spell{}, false
	}
	begins := midnight + Moment(firstFogHour*hour+dice.below(3*hour))
	length := 2*hour + dice.below(2*hour+1)
	ends := begins + Moment(length)
	return spell{kind: Fog, begins: begins, fades: ends - Moment(min(growTicks, length/3)), ends: ends, strength: uint8(30 + dice.below(61))}, true
}

func (sky *Sky) addFog(area *area, day int64) {
	if fog, comes := sky.fogIn(area, day); comes {
		area.ordinary()[Fog].spell(fog.begins, fog.begins+fog.ends-fog.fades, fog.fades, fog.ends, fog.strength, 0)
	}
}

// spell adds something that comes and goes. Its end is told only once it is near.
func (line *line) spell(begins, isStrong, fades, ends Moment, strength, direction uint8) {
	line.add(
		Point{begins, 0, direction, begins - aheadTicks}, Point{isStrong, strength, direction, begins - aheadTicks},
		Point{fades, strength, direction, fades - aheadTicks}, Point{ends, 0, direction, fades - aheadTicks},
	)
}

// dice are eight numbers that nobody can foresee without the secret.
type dice struct {
	sum  [sha256.Size]byte
	next int
}

func (sky *Sky) decide(what, area string, number int64) *dice {
	hash := hmac.New(sha256.New, sky.secret[:])
	hash.Write([]byte(what + "\x00" + area + "\x00"))
	_ = binary.Write(hash, binary.BigEndian, number) // It never fails.
	made := &dice{}
	hash.Sum(made.sum[:0])
	return made
}

// below is a number from 0 up to but not with most, which is at most 1<<32.
func (dice *dice) below(most int64) int64 {
	value := binary.BigEndian.Uint32(dice.sum[dice.next:])
	dice.next += 4
	return int64(uint64(value) * uint64(most) >> 32)
}
