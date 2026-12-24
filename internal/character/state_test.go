package character

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func pointer[Value any](value Value) *Value { return &value }

// full has something of everything that a character from Classic can bring
// along. All of it is made up.
func full() *State {
	return &State{
		Self: &Self{
			At: Place{"overworld", -2, 36_000, 1_690_000}, Facing: 200, Safe: &Place{"hall", 0, 1, 2},
			Health: pointer[int64](0), Mana: pointer[int64](4_000), Food: pointer[int64](750), Money: 1<<62 + 1,
			Rooms: []Tile{{"overworld", -1, 55, -1656}}, Fields: Fields{"quest_points_spent": json.Number("3")},
		},
		Skills: &Skills{[]Skill{{"skill_unknown", 67_200_000_000, 32, Fields{"note": "kept"}}, {Name: "skill_literacy"}}},
		Spells: &Spells{[]Spell{{"spell_nobody_knows", 1, nil}}},
		Items: &Items{[]Item{
			{"gone_from_the_world", 250, "weapon", 9, Fields{"quality": json.Number("92"), "is_locked": true, "custom_name": "Old \"Friend\" ä",
				"text": strings.Repeat("A long tale.\n", 150), "protection.fire": json.Number("-12.50"), "price": json.Number("123456789012345678901")}},
			{"gone_from_the_world", 1, "", 0, nil},
		}},
		Quests: &Quests{
			[]Quest{{"lost_memories", "begun", []QuestPart{{"part", "failed", Fields{"kills": json.Number("2")}}}, Fields{"can_repeat_at": json.Number("1790000000")}},
				{Name: "ring_given_once", State: "a state of later"}},
			Fields{"points": json.Number("1")},
		},
		Effects: &Effects{[]Effect{{"depletion", 5, nil, Fields{"lost_strength": json.Number("2")}}, {"poison", 1, pointer[int64](0), nil}}},
	}
}

func TestEverythingIsKept(t *testing.T) {
	t.Parallel()
	before, after, parts := full(), &State{}, 0
	if err := before.Encode(All, func(part Part, data []byte) error {
		parts++
		return after.Decode(part, data)
	}); err != nil {
		t.Fatal(err)
	}
	if parts != len(Parts) || !reflect.DeepEqual(before, after) {
		t.Fatalf("%d parts, %+v", parts, after)
	}
}

func TestOnlyChangedPartsAreWritten(t *testing.T) {
	t.Parallel()
	before := full()
	after := *before
	if after.Changed(before) != 0 {
		t.Fatal("a copy differs")
	}
	after.Self, after.Effects = &Self{At: before.Self.At}, nil
	var written []string
	if err := after.Encode(after.Changed(before), func(part Part, data []byte) error {
		written = append(written, string(part)+string(data))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{`self{"at":{"plane":"overworld","level":-2,"x":36000,"y":1690000},"facing":0}`, "effects"}; !reflect.DeepEqual(written, want) {
		t.Fatal(written)
	}
}

func TestRefusesWhatItWouldLose(t *testing.T) {
	t.Parallel()
	for _, one := range []struct {
		part Part
		data string
	}{
		{"unknown", "{}"},
		{PartSelf, ""},
		{PartSelf, "null"},
		{PartSelf, `{"at":{"plane":"p","level":0,"x":0,"y":0},"facing":0} {}`},
		{PartSelf, `{"at":{"plane":"p","level":0,"x":0,"y":0},"facing":0,"new":1}`},
		{PartSelf, `{"at":{"plane":"p","level":0,"x":0.5,"y":0},"facing":0}`},
		{PartSelf, `{"at":{"plane":"","level":0,"x":0,"y":0},"facing":0}`},
		{PartSelf, `{"at":{"plane":"p","level":0,"x":0,"y":0},"facing":256}`},
		{PartSkills, `{"list":[{"name":"a","quick_slot":33}]}`},
		{PartSkills, `{"list":[{"name":""}]}`},
		{PartItems, `{"list":[{"definition":"a","count":0}]}`},
		{PartItems, `{"list":[{"definition":"a","count":1,"fields":{"a":[1]}}]}`},
		{PartQuests, `{"list":[{"name":"a","state":""}]}`},
		{PartEffects, `{"list":[{"name":"a","left_ms":-1}]}`},
	} {
		if err := (&State{}).Decode(one.part, []byte(one.data)); err == nil || strings.Contains(err.Error(), "{") {
			t.Errorf("%s %s: %v", one.part, one.data, err)
		}
	}
	for _, fields := range []Fields{{"a": 1}, {"a": nil}, {"a": json.Number("x")}, {"a": "\xff"}, {"": true}} {
		state := &State{Spells: &Spells{[]Spell{{"a", 0, fields}}}}
		if err := state.Encode(All, func(Part, []byte) error { return nil }); err == nil {
			t.Errorf("wrote %v", fields)
		}
	}
}
