package world

import (
	"strings"
	"testing"

	"github.com/seraphinastudios/tilewright-world/go/twpack"
)

// The three are made alike in the world, with all that a fight needs and a faction
// that hates players. Only the grown one is an enemy.
func TestYoungerPeople(t *testing.T) {
	t.Parallel()
	world, err := Load(t.Context(), "testdata/younger.twpack")
	if err != nil {
		t.Fatal(err)
	}
	found := make(map[string]Creature)
	for _, spawn := range world.Spawns() {
		for _, one := range spawn.Creatures {
			found[world.Look(one.Look).Name] = one
		}
	}
	child, teen, grown := found["child"], found["teen"], found["adult"]
	if grown.Fighter == nil || grown.Notices != 3 || grown.Speed != 0.848 {
		t.Fatalf("%+v", grown)
	}
	for name, one := range map[string]Creature{"child": child, "teen": teen} {
		if one.Weight == 0 || one.Fighter != nil || one.Notices != 0 {
			t.Errorf("%s: %+v", name, one)
		}
	}
	if child.Speed != 0.848*0.66 || teen.Speed != 0.848*0.88 {
		t.Error("they walk at", child.Speed, teen.Speed)
	}
}

func TestAgeGroups(t *testing.T) {
	t.Parallel()
	try := func(group any) (Creature, error) {
		hates := true
		surveyor := &surveyor{world: &World{looks: make([]Look, 1)}, lookIndex: make(map[Look]uint16), factions: map[string]*bool{"beasts": &hates}}
		return surveyor.creature(&twpack.Object{}, fields{ageGroup: group, "faction.name": "beasts", "monster.sight_range": 5.0, "monster.base_actions_per_second": 1.0}, levelZone{})
	}
	for _, group := range []any{"", "Child", "kid", "toddler", nil, true, 8.0, []any{"child"}} {
		if _, err := try(group); err == nil || !strings.Contains(err.Error(), "age group") {
			t.Errorf("the age group %v is accepted: %v", group, err)
		}
	}
	if grown, err := try("adult"); err != nil || grown.Fighter == nil || grown.Speed != 2 {
		t.Errorf("%+v %v", grown, err)
	}
	for _, group := range []string{"child", "teen"} {
		if one, err := try(group); err != nil || one.Fighter != nil || one.Notices != 0 || one.StandsStill {
			t.Errorf("%s: %+v %v", group, one, err)
		}
	}
}

func TestNobodyPlaysTheYounger(t *testing.T) {
	t.Parallel()
	for group, isAllowed := range map[any]bool{"child": false, "teen": false, "baby": false, 1.0: false, "adult": true} {
		surveyor := &surveyor{world: &World{looks: make([]Look, 1)}, lookIndex: make(map[Look]uint16)}
		if err := surveyor.addPlayer("somebody", fields{ageGroup: group}); (err == nil) != isAllowed || (len(surveyor.world.players) == 1) != isAllowed {
			t.Errorf("%v: %v", group, err)
		}
	}
}
