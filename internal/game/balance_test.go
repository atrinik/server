package game

import (
	"math/rand/v2"
	"os"
	"testing"

	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/weather"
	"github.com/atrinik/server/internal/world"
)

// TestRealFights says how fights go in the pack that ATRINIK_TEST_PACK names,
// between a new character and the creatures that are nearest to Brynknot, also in the
// strongest rain and snow, and with cold hands.
func TestRealFights(t *testing.T) {
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		t.Skip("no pack")
	}
	places, err := world.Load(t.Context(), pack)
	if err != nil {
		t.Fatal(err)
	}
	look := places.PlayerLook("human_male")
	random := rand.New(rand.NewPCG(1, 2))
	var keys items.NewKeys
	var naked fight.Gear
	new := items.Starting(items.Bring(places.Items(), nil, 0, look.Strength), &keys, places.Items().Roll(look.StartingItems, 1, random)).Gear()
	t.Logf("a new character wears %+v", new)
	seen := map[string]bool{}
	for _, spawn := range places.Spawns() {
		x, y := spawn.At.Tile()
		if spawn.At.Plane != "overworld" || spawn.At.Level > 0 || spawn.At.Level < -1 || max(x-36, 36-x, y-1651, 1651-y) > 70 {
			continue
		}
		for _, creature := range spawn.Creatures {
			name := places.Look(creature.Look).Name
			if creature.Fighter == nil || seen[name] {
				continue
			}
			seen[name] = true
			for _, level := range []int64{1, 3, 5} {
				for _, set := range []struct {
					name string
					gear *fight.Gear
					here weather.Here
					fire bool
					cold int
				}{
					{name: "nothing", gear: &naked}, {name: "new equipment", gear: &new},
					{name: "rain", gear: &new, here: weather.Here{Rain: 100}}, {name: "snow", gear: &new, here: weather.Here{Snow: 100}}, {name: "cold hands", gear: &new, cold: 100},
					{name: "fire", gear: &new, fire: true}, {name: "fire and rain", gear: &new, fire: true, here: weather.Here{Rain: 100}},
				} {
					gear := set.gear
					weapon := gear.Weapon
					if weapon == nil {
						weapon = places.Unarmed()
					}
					me, _ := look.Fighter.Body(gear, weapon, fight.Skills{Level: level, Weapon: level, Wizardry: 1}, false)
					it := creature.Fighter.Body(int64(creature.Level))
					if set.fire {
						me.Attack = fight.Percents{fight.Fire: 100}
					}
					for _, body := range []*fight.Body{&me, &it} {
						body.Exposed[fight.Fire], body.Exposed[fight.Cold], body.Exposed[fight.Electricity] = set.here.Harm()
					}
					hands := character{outside: &outside{cold: set.cold * coldPoint, inCold: true}}
					delay := float64(hands.numbed(uint32(me.Delay/TickTime))) * TickTime.Seconds()
					won, lost, seconds := 0, int64(0), 0.0
					for range 500 {
						mine, its := me.MaxHealth, it.MaxHealth
						for now, nextMe, nextIt := 0.0, 0.0, 0.0; ; now += 0.05 {
							if now >= nextMe {
								blow := fight.Strike(&me, &it, random)
								its -= blow.Harm + blow.Poison
								nextMe = now + delay
							}
							if its <= 0 || now > 300 {
								won++
								lost += me.MaxHealth - mine
								seconds += now
								break
							}
							if now >= nextIt && it.Damage > 0 {
								blow := fight.Strike(&it, &me, random)
								mine -= blow.Harm + blow.Poison
								nextIt = now + it.Delay.Seconds()
							}
							if mine <= 0 {
								break
							}
						}
					}
					t.Logf("%-20s level %2d (health %3d), player level %d with %-14s: wins %3d %%, in %5.1f s, losing %3d %% of %d; %d creatures for the next level", name, creature.Level, it.MaxHealth/1000, level,
						set.name, won/5, seconds/float64(max(won, 1)), 100*lost/int64(max(won, 1))/me.MaxHealth, me.MaxHealth/1000, needed(places.Levels(), &creature, level))
				}
			}
		}
	}
}

func needed(levels fight.Levels, creature *world.Creature, level int64) int64 {
	from, next := levels.Bounds(level)
	return (next - from) / max(levels.Reward(creature.Fighter.Experience, int64(creature.Level), level), 1)
}
