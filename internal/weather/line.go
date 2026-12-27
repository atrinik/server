package weather

// Kind is what a line is about. The numbers are those of the protocol, less one.
type Kind uint8

// The kinds of lines.
const (
	Rain Kind = iota
	Snow
	Fog
	Wind
	kinds
)

// Point says how strong something is at a moment. The direction is that of wind.
type Point struct {
	At        Moment
	Strength  uint8
	Direction uint8
	// told is when players may know of it.
	told Moment
}

// StrengthAt is how strong a line is at a moment. It goes straight from point to point. Before the first and after the last
// it stays as it is.
func StrengthAt(points []Point, moment Moment) int64 {
	for index := len(points) - 1; index >= 0; index-- {
		before := points[index]
		if before.At > moment {
			continue
		}
		if index == len(points)-1 {
			return int64(before.Strength)
		}
		after := points[index+1]
		return int64(before.Strength) + down((int64(after.Strength)-int64(before.Strength))*int64(moment-before.At), int64(after.At-before.At))
	}
	if len(points) == 0 {
		return 0
	}
	return int64(points[0].Strength)
}

// line has the points from the last one that is not after the ground of its area.
type line struct {
	points []Point
	// told is how many of them players may know.
	told int
}

// forget drops points that no longer count at a moment.
func (line *line) forget(moment Moment) {
	for len(line.points) > 1 && line.points[1].At <= moment {
		line.points = append(line.points[:0], line.points[1:]...)
		line.told = max(line.told-1, 0)
	}
}

// tell returns the points that players may know from this moment on, and did not
// before.
func (line *line) tell(moment Moment) []Point {
	first := line.told
	for line.told < len(line.points) && line.points[line.told].told <= moment {
		line.told++
	}
	return line.points[first:line.told]
}

func (line *line) add(points ...Point) { line.points = append(line.points, points...) }
