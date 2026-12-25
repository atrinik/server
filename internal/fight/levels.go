package fight

import "sort"

// Danger is how dangerous a creature is for somebody. The numbers are those of
// the protocol.
type Danger uint8

// The dangers. Grey is none at all, and nothing is learnt from it.
const (
	Grey Danger = iota
	Green
	Blue
	Yellow
	Orange
	Red
	Purple

	DangerCount
)

// DangerNames are what the world calls them.
var DangerNames = [DangerCount]string{"", "green", "blue", "yellow", "orange", "red", "purple"}

// Level is a row of the table of levels.
type Level struct {
	// Experience is what one needs in all.
	Experience int64
	// Colors has the lowest level of a creature for each Danger.
	Colors [DangerCount]int64
}

// Levels is the table, from level 1 on. Without one everybody stays at level 1.
type Levels []Level

// Of is the level that somebody with so much experience has.
func (levels Levels) Of(experience int64) int64 {
	above := sort.Search(len(levels), func(index int) bool { return levels[index].Experience > experience })
	return int64(max(above, 1))
}

func (levels Levels) row(level int64) *Level {
	if len(levels) == 0 {
		return &Level{}
	}
	return &levels[min(max(level, 1), int64(len(levels)))-1]
}

// Bounds are the experience with which a level begins, and with which the next
// one does. That is 0 for the last.
func (levels Levels) Bounds(level int64) (from, next int64) {
	if from = levels.row(level).Experience; level < int64(len(levels)) {
		next = levels.row(level + 1).Experience
	}
	return from, next
}

// Danger is what a creature is for a player.
func (levels Levels) Danger(player, creature int64) Danger {
	row, found := levels.row(player), Grey
	for danger := Green; danger < DangerCount; danger++ {
		if creature >= row.Colors[danger] {
			found = danger
		}
	}
	if len(levels) == 0 {
		return Yellow
	}
	return found
}

// Range is between which levels a creature is that has a color in a place of
// this difficulty, but at least a level of its own.
func (levels Levels) Range(color Danger, difficulty, least int64) (low, high int64) {
	if color == Grey || len(levels) == 0 {
		return max(least, 1), max(least, 1)
	}
	row, most := levels.row(difficulty), int64(len(levels))
	low, high = row.Colors[color], row.Colors[color]+1
	if color < Purple {
		high = row.Colors[color+1] - 1
	}
	low = max(min(low, most), least, 1)
	return low, max(min(high, most), low)
}

// Reward is the experience for beating a creature, which many share. It grows
// as fast as what the levels need, so that it always takes about as many
// creatures of one's own level. One far above counts only as much as the least
// that is purple.
func (levels Levels) Reward(base, creature, player int64) int64 {
	if len(levels) < 2 || levels.Danger(player, creature) == Grey {
		return 0
	}
	counts := min(creature, max(levels.row(player).Colors[Purple], 1), int64(len(levels))-1)
	from, next := levels.Bounds(counts)
	return base * (next - from) / max(levels[1].Experience, 1)
}
