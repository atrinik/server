package world

import (
	"strings"
	"testing"

	"github.com/seraphinastudios/tilewright-world/go/twpack"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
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
		own := fields{"faction.name": "beasts", "monster.sight_range": 5.0, "monster.base_actions_per_second": 1.0}
		own.set(ageGroup, group)
		return surveyor.creature(&twpack.Object{}, own, levelZone{})
	}
	for _, group := range []any{"", "Child", "kid", "toddler", nil, true, 8.0, []any{"child"}, map[string]any{}, map[string]any{"name": "child"}} {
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

// What builds on a child, stays a child or a teen.
func TestNobodyIsMadeAGrownPerson(t *testing.T) {
	t.Parallel()
	surveyor := &surveyor{
		world: &World{}, rules: &twpiece.Rules{}, strings: map[uint32]string{1: "child", 2: ageGroup, 3: "adult", 4: "teen", 5: "kid", 6: "name", 7: "rat"},
		definitions: map[string]*definition{"child": {fields: fields{ageGroup: "child"}}, "rat": {fields: fields{}}, "kid": {fields: fields{ageGroup: "kid"}}},
	}
	for _, one := range []struct {
		proto, name, value uint32
		isAllowed          bool
	}{{1, 2, 3, false}, {1, 2, 5, false}, {1, 2, 4, true}, {1, 2, 1, true}, {1, 6, 3, true}, {5, 2, 3, false}, {7, 2, 3, true}, {7, 2, 1, true}} {
		object := &twpack.Object{Proto: one.proto, Fields: []twpack.Field{{Name: one.name, Kind: twpack.FieldString, String: one.value}}}
		if _, err := surveyor.judgeObject(object); (err == nil) != one.isAllowed {
			t.Errorf("%+v: %v", one, err)
		}
	}
}

func TestNoDefinitionMakesAChildAGrownPerson(t *testing.T) {
	t.Parallel()
	limits := twpack.Limits{MaxPackBytes: 1 << 30, MaxDecodedBytes: 1 << 30}
	pack, err := twpack.Open(t.Context(), "testdata/younger.twpack", limits)
	if err != nil {
		t.Fatal(err)
	}
	defer pack.Close()
	for group, isAllowed := range map[string]bool{"adult": true, "child": false, "teen": false, "kid": false} {
		surveyor := &surveyor{ctx: t.Context(), pack: pack, world: &World{}, rules: &twpiece.Rules{Inherits: "base"},
			definitions: map[string]*definition{"rat": {fields: fields{ageGroup: group}}}}
		if _, err := surveyor.definition("cousin"); (err == nil) != isAllowed {
			t.Errorf("%s: %v", group, err)
		}
	}
}

func TestSittingPeople(t *testing.T) {
	t.Parallel()
	try := func(own fields) (Creature, error) {
		surveyor := &surveyor{world: &World{looks: make([]Look, 1)}, lookIndex: make(map[Look]uint16)}
		return surveyor.creature(&twpack.Object{}, own, levelZone{})
	}
	for way, faces := range map[string]uint8{"": 128, "none": 128, "south": 128, "north": 0, "west": 192, "northeast": 32} {
		if one, err := try(fields{"monster.sits": true, "direction": way}); err != nil || !one.Sits || one.Faces != faces {
			t.Errorf("%q: %+v %v", way, one, err)
		}
	}
	for _, way := range []any{"up", 3.0, true} {
		if _, err := try(fields{"monster.sits": true, "direction": way}); err == nil {
			t.Error("somebody faces", way)
		}
	}
	if one, err := try(fields{"direction": "west"}); err != nil || one.Sits || one.Faces != 0 {
		t.Errorf("%+v %v", one, err)
	}
}
