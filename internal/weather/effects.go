package weather

// Effects says what the weather of an area does to those who are outside in it.
type Effects struct {
	SnowSlows, LimitsSight, Chills, ChangesHarm bool
}

// Any says whether there is one at all.
func (effects Effects) Any() bool { return effects != Effects{} }

// Floor is what snow does on a ground. The zero value is one that takes none.
type Floor uint8

// The floors that matter here. Paths and water hold no snow.
const (
	Bare Floor = iota
	Soil
	Hard
	Snowy
)

// Here is the weather of an area at a moment.
type Here struct {
	Rain, Snow, Fog int64
	Depth           int64 // of the snow, up to MostGround
	Degrees         int64
}

// Here is the weather of an area now.
func (sky *Sky) Here(index int) Here {
	area := sky.areas[index]
	strength := func(kind Kind) int64 { return StrengthAt(area.lines[kind].points, sky.now) }
	return Here{Rain: strength(Rain), Snow: strength(Snow), Fog: strength(Fog), Depth: area.ground.Snow,
		Degrees: area.Calendar.Temperature(sky.now) + area.Climate.Warmer}
}

// SightTiles is how far one sees on a clear day.
const SightTiles = 18

// Sight is how far one sees, in tiles.
func (here *Here) Sight() int64 {
	const clear = 40 // Up to this strength fog hides nothing.
	fog := here.Fog
	if falls := max(here.Rain, here.Snow); falls >= Storm {
		fog = max(fog, falls-20)
	}
	return SightTiles - max(fog-clear, 0)*3/20
}

// SnowSteps is how much slower one walks on a floor, in steps of 5 percent.
func (here *Here) SnowSteps(floor Floor) int {
	depth := here.Depth
	switch floor {
	case Bare:
		return 0
	case Hard:
		depth /= 2 // It is trodden.
	case Snowy:
		depth = max(depth, 30_000)
	}
	switch {
	case depth >= 85_000:
		return 5
	case depth >= 60_000:
		return 3
	case depth >= 30_000:
		return 2
	}
	return 0
}

// MostCold is as cold as somebody can be.
const MostCold = 100

// Chill is how cold somebody gets with clothes of a warmth, and in how many seconds by
// one. It is 0 where nobody gets cold.
func (here *Here) Chill(warmth int64) (goal int, seconds float64) {
	felt := here.Degrees + warmth
	if max(here.Rain, here.Snow) >= 20 {
		felt -= 5
	}
	seconds = 5
	if here.Snow >= Storm {
		felt -= 10
		seconds = 2.5
	}
	return int(min(max(-10*felt, 0), MostCold)), seconds
}

// felling is from which strength rain and snow matter to fire and frost.
const felling = 30

// PutsOutFlames says whether a torch goes out in this rain.
func (here *Here) PutsOutFlames() bool { return here.Rain >= felling }

// Harm is how many percent more or less harm fire, frost and lightning do.
func (here *Here) Harm() (fire, frost, lightning int64) {
	if here.Rain >= felling {
		fire -= here.Rain / 5
		lightning += here.Rain / 10
	}
	if here.Snow >= felling {
		fire -= here.Snow / 10
		frost += here.Snow / 10
	}
	return fire, frost, lightning
}
