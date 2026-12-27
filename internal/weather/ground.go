package weather

const (
	// StepTicks is the time between two steps of the rule for snow and water.
	StepTicks = 100
	// MostGround is the deepest snow and the wettest ground.
	MostGround = 100_000

	// Snow deeper than this settles.
	settled = 12_000
	// warm is from when water dries twice as fast.
	warm = 15
)

// Ground is how deep the snow is and how wet the ground is.
type Ground struct{ Snow, Wet int64 }

// Step is what happens in StepTicks with these strengths of rain and of snow that
// falls, at this temperature.
func (ground Ground) Step(rain, snow, degrees int64) Ground {
	ground.Snow = max(ground.Snow+4*snow-4*rain, 0)
	ground.Wet += 8 * rain
	if rain == 0 && snow == 0 && (degrees <= 0 || ground.Snow == 0) {
		switch {
		case degrees > warm:
			ground.Wet -= 500
		case degrees > 0:
			ground.Wet -= 250
		default:
			ground.Wet -= 50
		}
	}
	if snow == 0 && degrees > 0 {
		melted := min(40*degrees, ground.Snow)
		ground.Snow -= melted
		ground.Wet += melted / 2
	}
	if ground.Snow > settled {
		ground.Snow -= 1 + (ground.Snow-settled)/1000
	}
	return Ground{min(ground.Snow, MostGround), min(max(ground.Wet, 0), MostGround)}
}
