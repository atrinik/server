package fight

import (
	"math/rand/v2"
	"testing"
	"time"
)

// TestAgainstClassic compares fights with those of Classic, which were measured
// from outside, on a local server of version 5.151.0. The character has a short
// sword and what a new one wears. All must be within a fifth.
func TestAgainstClassic(t *testing.T) {
	t.Parallel()
	creatures := map[string]*Creature{
		"rat":    {Health: 5500, Damage: 4500, Hit: 1, Range: 20, Armor: 10, Attack: Percents{Cleave: 80}, Race: "rat", Delay: 3571 * time.Millisecond, Experience: 102},
		"slime":  {Health: 5000, Damage: 4100, Hit: 2, Range: 20, Armor: 10, Attack: Percents{Impact: 75}, Race: "slime", Delay: 3125 * time.Millisecond, Experience: 94},
		"treant": {Health: 7100, Damage: 5200, Hit: 5, Range: 20, Armor: 10, Attack: Percents{Impact: 80}, Race: "tree", Delay: 3571 * time.Millisecond, Experience: 100},
	}
	player, _ := human()
	sword := &Weapon{Damage: 3200, Hit: 4, Attack: Percents{Slash: 80}, Delay: 2 * time.Second}
	gear := &Gear{Armor: 2, Block: 1, Absorb: 2, Protection: Percents{12, 14, 14, 12}}
	for _, classic := range []struct {
		creature      string
		level, player int64
		// seconds go from the first strike to the last. lost is health, where
		// half a point is added to what Classic shows of a strike, because it
		// shows no fractions.
		seconds, lost float64
		experience    int64 // for a base of 100 or as above
	}{
		{"rat", 1, 1, 11.3, 5.0, 102},
		{"rat", 1, 3, 6.2, 2.6, 30},
		{"rat", 1, 5, 5.4, 2.2, 0},
		{"rat", 3, 1, 25.7, 54.6, 267},
		{"rat", 3, 3, 17.3, 16.3, 178},
		{"rat", 3, 5, 14.3, 13.1, 53},
		{"slime", 3, 1, 22.5, 39.2, 246},
		{"slime", 3, 3, 15.5, 17.5, 164},
		{"slime", 3, 5, 10.7, 13.3, 49},
		{"slime", 5, 1, 50.2, 221.5, 500},
		{"slime", 5, 3, 35.1, 66.2, 775},
		{"treant", 5, 1, 69.3, 341, 500},
		{"treant", 5, 3, 43.4, 93.4, 825},
		{"treant", 5, 5, 32.4, 58.1, 550},
	} {
		me, _ := player.Body(gear, sword, Skills{classic.player, classic.player, 1}, false)
		it := creatures[classic.creature].Body(classic.level)
		const fights = 4000
		random := rand.New(rand.NewPCG(3, 4))
		var took time.Duration
		var lost int64
		for range fights {
			for now, health, mine, its := time.Duration(0), it.MaxHealth, time.Duration(0), time.Duration(0); ; now = min(mine, its) {
				if now >= mine {
					if health -= Strike(&me, &it, random).Harm; health <= 0 {
						took += now
						break
					}
					mine += me.Delay
				}
				if now >= its {
					lost += Strike(&it, &me, random).Harm
					its += it.Delay
				}
			}
		}
		seconds, health := took.Seconds()/fights, float64(lost)/Whole/fights
		t.Logf("%-6s of level %d, player of level %d: %5.1f s (Classic %5.1f), loses %5.1f (%5.1f)", classic.creature, classic.level, classic.player, seconds, classic.seconds, health, classic.lost)
		if !isNear(seconds, classic.seconds) || !isNear(health, classic.lost) {
			t.Error("not within a fifth")
		}
		if got := table().Reward(creatures[classic.creature].Experience, classic.level, classic.player); got != classic.experience {
			t.Error("experience", got, "instead of", classic.experience)
		}
	}
}

func isNear(one, two float64) bool { return one >= 0.8*two && one <= 1.2*two }
