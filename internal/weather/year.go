package weather

import "fmt"

// Year tells how a year is in each climate that the areas have, by season, in percent
// of the time. It goes through several years, each with a secret of its own.
func Year(areas []Area) []string {
	const years = 5
	lines := []string{fmt.Sprintf("%-22s %-7s %6s %6s %5s | %5s %5s %6s %5s %5s | %7s | %s", "climate of", "season", "falls", "storm", "fog", "bare", "thin", "closed", ">=60", ">=85", "puddles", "degrees")}
	known := make(map[*Climate]bool)
	for _, kind := range areas {
		if known[kind.Climate] {
			continue
		}
		known[kind.Climate] = true
		var sums [len(Seasons)]struct {
			steps, falls, storm, fog, bare, thin, closed, deep, deepest, puddles int
			low, high                                                            int64
		}
		for season := range sums {
			sums[season].low, sums[season].high = 1000, -1000
		}
		for year := range byte(years) {
			sky, err := New([]Area{kind}, Secret{year}, 0, nil)
			if err != nil {
				panic(err) // Nothing is forced.
			}
			area := sky.areas[0]
			end := Moment(kind.Calendar.DayTicks * daysPerMonth * int64(len(kind.Calendar.Months)))
			for now := Moment(0); now < end; now += StepTicks {
				sky.move(area, now)
				sum := &sums[kind.Calendar.month(now).Season]
				count := func(number *int, isSo bool) {
					if isSo {
						*number++
					}
				}
				falls := max(strengthAt(area.lines[Rain].points, now), strengthAt(area.lines[Snow].points, now))
				degrees := kind.Calendar.Temperature(now) + kind.Climate.Warmer
				sum.steps++
				sum.low, sum.high = min(sum.low, degrees), max(sum.high, degrees)
				count(&sum.falls, falls > 0)
				count(&sum.storm, falls >= Storm)
				count(&sum.fog, strengthAt(area.lines[Fog].points, now) > 0)
				snow := area.ground.Snow
				count(&sum.bare, snow < 3_000)
				count(&sum.thin, snow >= 3_000 && snow < 30_000)
				count(&sum.closed, snow >= 30_000)
				count(&sum.deep, snow >= 60_000)
				count(&sum.deepest, snow >= 85_000)
				count(&sum.puddles, area.ground.Wet > 30_000)
			}
		}
		for season, sum := range sums {
			percent := func(number int) string { return fmt.Sprintf("%d%%", (200*number+sum.steps)/max(2*sum.steps, 1)) }
			lines = append(lines, fmt.Sprintf("%-22s %-7s %6s %6s %5s | %5s %5s %6s %5s %5s | %7s | %d to %d", kind.ID, Seasons[season],
				percent(sum.falls), percent(sum.storm), percent(sum.fog), percent(sum.bare), percent(sum.thin), percent(sum.closed), percent(sum.deep), percent(sum.deepest), percent(sum.puddles), sum.low, sum.high))
		}
	}
	return lines
}
