package weather

import "slices"

// Call is what somebody asks of the sky. The numbers are those of the protocol.
type Call uint8

// The calls.
const (
	CallRain Call = 1 + iota
	CallSnow
	CallClear
)

// Calls are the names that the world has for them.
var Calls = map[string]Call{"rain": CallRain, "snow": CallSnow, "clear": CallClear}

const (
	// What is called is never a storm.
	callStrength = 60
	callWind     = 30
	// callTicks is how long it stays once it is there, and callAgain after how long the
	// next one can be.
	callTicks = 10 * ticksPerMinute
	callAgain = 60 * ticksPerMinute
)

// Call changes the weather of an area for a while. If somebody has called there not long
// ago nothing changes, and it says how many ticks are left. The area has to be one that
// CanBeCalled.
func (sky *Sky) Call(index int, call Call) (left int64) {
	area, now := sky.areas[index], sky.now
	if left = sky.CallableIn(index); left > 0 {
		return left
	}
	area.callable = now + callAgain
	usual := area.lines
	area.usual, area.lines = &usual, [kinds]line{}
	// First everything goes that does not belong to it, then it comes. So it never rains and
	// snows at once.
	half, comes := now+aheadTicks/2, now+aheadTicks
	fades := comes + callTicks
	area.callEnds = fades + growTicks
	for kind := range kinds {
		strength, direction := uint8(StrengthAt(usual[kind].points, now)), directionAt(usual[kind].points, now)
		line, wanted := &area.lines[kind], uint8(0)
		start := Point{now, strength, direction, now}
		switch {
		case kind == Wind && call != CallClear:
			if wanted = callWind; strength == 0 {
				start.Direction = uint8(sky.random.IntN(256))
			}
			line.add(start, Point{half, wanted, start.Direction, now})
		case kind == Rain && call == CallRain || kind == Snow && call == CallSnow:
			wanted = callStrength
			line.add(start, Point{half, strength, 0, now}, Point{comes, wanted, 0, now})
		case strength > 0:
			line.add(start, Point{half, 0, direction, now})
		}
		if wanted > 0 {
			line.add(Point{fades, wanted, start.Direction, fades - aheadTicks}, Point{area.callEnds, 0, start.Direction, fades - aheadTicks})
		}
		line.tell(now)
	}
	return 0
}

// CallableIn is how many ticks are left until somebody can call the weather of an area.
func (sky *Sky) CallableIn(index int) int64 { return max(int64(sky.areas[index].callable-sky.now), 0) }

// endCall lets the ordinary weather go on. What is under way comes in within growTicks.
func (sky *Sky) endCall(area *area) {
	back := area.callEnds + growTicks
	for kind, usual := range area.usual {
		line := &area.lines[kind]
		line.points, line.told = nil, 0
		later := slices.IndexFunc(usual.points, func(point Point) bool { return point.At > back })
		// A line without a point before its first strong one would have that strength at once.
		if strength := StrengthAt(usual.points, back); strength > 0 || later >= 0 && usual.points[later].Strength > 0 {
			direction := directionAt(usual.points, back)
			line.add(Point{area.callEnds, 0, direction, area.callEnds}, Point{back, uint8(strength), direction, area.callEnds})
		}
		if later >= 0 {
			line.add(usual.points[later:]...)
		}
		line.tell(sky.now)
	}
	area.usual = nil
}

// directionAt is where the wind blows to at a moment.
func directionAt(points []Point, moment Moment) (direction uint8) {
	for index, point := range points {
		if index == 0 || point.At <= moment {
			direction = point.Direction
		}
	}
	return direction
}

// Outlooks are what somebody can say of the weather to come, by the names that the world
// has for them.
var Outlooks = []string{"nothing", "rain", "snow", "storm", "fog"}

// outlookHours is how far ahead people see.
const outlookHours = 3

// Outlook is what begins in an area within the next hours, by its ordinary weather: a storm
// if there is one, or else what comes first. What somebody will call nobody knows.
func (sky *Sky) Outlook(index int) string {
	area := sky.areas[index]
	outlook, first := "nothing", sky.now+Moment(outlookHours*area.Calendar.DayTicks/hoursPerDay)+1
	last := first
	for window := down(int64(sky.now), windowTicks); area.hasSpells() && window*windowTicks < int64(last); window++ {
		spell, comes := sky.spellIn(area, window)
		if !comes || spell.begins <= sky.now || spell.begins >= last {
			continue
		}
		if spell.strength >= Storm {
			return "storm"
		}
		if spell.begins < first {
			if outlook, first = "rain", spell.begins; spell.kind == Snow {
				outlook = "snow"
			}
		}
	}
	for day := down(int64(sky.now), area.Calendar.DayTicks); area.hasFog() && day*area.Calendar.DayTicks < int64(last); day++ {
		if fog, comes := sky.fogIn(area, day); comes && fog.begins > sky.now && fog.begins < first {
			outlook, first = "fog", fog.begins
		}
	}
	return outlook
}
