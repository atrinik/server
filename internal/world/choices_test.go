package world

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/looks"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestChoices(t *testing.T) {
	t.Parallel()
	world, err := Load(t.Context(), "testdata/choices.twpack")
	if err != nil {
		t.Fatal(err)
	}
	human, dwarf := world.PlayerLook("human_male").People, world.PlayerLook("dwarf_female").People
	if !world.HasChoices() || human == nil || human.Number != 1 || !human.CanChoose() || dwarf == nil || dwarf.Number != 3 || dwarf.CanChoose() {
		t.Fatal(human, dwarf)
	}
	if usual, gone := world.PlayerLook(""), world.PlayerLook("gone"); usual.People != human || gone.ID != "human_male" || gone.People != nil {
		t.Error(usual, gone)
	}
	offers := world.Offers()
	if len(offers) != 1 || len(OffersOf(dwarf).GetOptions()) != 0 || OffersOf(nil) != nil {
		t.Fatal(offers)
	}
	// The order is that of the content. The option 90 is one that no server knows.
	text, err := protojson.Marshal(offers[0])
	if got := strings.ReplaceAll(string(text), " ", ""); err != nil || got != `{"people":1,"options":[{"option":3,"values":[7,1,2]},{"option":1,"values":[1,2]},{"option":2,"values":[1,2,3]},{"option":90,"values":[0,1],"anyColour":true}]}` {
		t.Error(got, err)
	}
	for _, choice := range []looks.Choice{{Option: 90, Value: 1}, {Option: 90, Value: 1 << 24}, {Option: 3, Value: 7}} {
		if _, err := human.Change(nil, looks.Choices{choice}); err != nil {
			t.Error(choice, err)
		}
	}
	// The list has the value 3, but nobody is offered it.
	if _, err := human.Change(nil, looks.Choices{{Option: 3, Value: 3}}); err == nil {
		t.Error("a value that is not offered")
	}
	without, err := Load(t.Context(), looksPack)
	if err != nil || without.HasChoices() || without.Offers() != nil || without.PlayerLook("").People != nil {
		t.Error("a world without a list", err)
	}
}

func TestWrongChoices(t *testing.T) {
	t.Parallel()
	const good = `{"options":[{"number":1,"values":[{"number":1},{"number":2}]},{"number":2,"free_colours":true,"values":[]}],
		"peoples":[{"number":1,"offers":[{"option":1,"values":[0,1]},{"option":2,"values":[]}]},{"number":2,"bodies":[{"body":1},{"body":2,"age_group":"adult"}],"offers":[]}],"looks":[{"look":"one","people":1},{"look":"two","people":2}]}`
	try := func(text string) error {
		var list lookChoices
		if err := json.Unmarshal([]byte(text), &list); err != nil {
			return err
		}
		return (&World{players: []PlayerLook{{ID: "one"}, {ID: "two"}}}).useChoices(&list)
	}
	if err := try(good); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string][2]string{
		"an option twice":           {`"number":2,"free`, `"number":1,"free`},
		"option 0":                  {`"number":2,"free`, `"number":0,"free`},
		"an option that is too big": {`"number":2,"free`, `"number":16777216,"free`},
		"a negative number":         {`"number":2,"free`, `"number":-2,"free`},
		"a value twice":             {`{"number":1},{"number":2}`, `{"number":1},{"number":1}`},
		"value 0":                   {`{"number":1},{"number":2}`, `{"number":1},{"number":0}`},
		"a value that is a colour":  {`{"number":1},{"number":2}`, `{"number":1},{"number":16777217}`},
		"a people twice":            {`"number":2,"bodies"`, `"number":1,"bodies"`},
		"people 0":                  {`"number":2,"bodies"`, `"number":0,"bodies"`},
		"an offer of no option":     {`{"option":1,"values":[0,1]}`, `{"option":3,"values":[0,1]}`},
		"an offer twice":            {`{"option":2,"values":[]}`, `{"option":1,"values":[1]}`},
		"an offer of no value":      {`"values":[0,1]`, `"values":[0,3]`},
		"a value offered twice":     {`"values":[0,1]`, `"values":[1,1]`},
		"a child's body":            {`"number":1,"offers"`, `"number":1,"bodies":[{"age_group":"adult"},{"age_group":"child"}],"offers"`},
		"a teen's body":             {`"number":1,"offers"`, `"number":1,"bodies":[{"age_group":"teen"}],"offers"`},
		"a body of an unknown age":  {`"number":1,"offers"`, `"number":1,"bodies":[{"age_group":"baby"}],"offers"`},
		"an offer of nothing":       {`"values":[0,1]`, `"values":[]`},
		"a look without a people":   {`,{"look":"two","people":2}`, ``},
		"a look of no people":       {`{"look":"two","people":2}`, `{"look":"two","people":4}`},
		"a look twice":              {`{"look":"two","people":2}`, `{"look":"two","people":2},{"look":"one","people":2}`},
		"a look that is none":       {`{"look":"two","people":2}`, `{"look":"two","people":2},{"look":"rat","people":2}`},
	} {
		text := strings.Replace(good, change[0], change[1], 1)
		if text == good {
			t.Fatal(name, "changes nothing")
		}
		if err := try(text); err == nil {
			t.Error(name, "is allowed")
		}
	}
}

// Browsers refuse what is beyond their limits, so nothing of that is told.
func TestTooManyChoices(t *testing.T) {
	t.Parallel()
	for name, choice := range map[string]func(index uint32) looks.Choice{
		"small":      func(index uint32) looks.Choice { return looks.Choice{Option: index, Value: 1} },
		"middle":     func(index uint32) looks.Choice { return looks.Choice{Option: 100 + index*200, Value: 128 * index} },
		"colours":    func(index uint32) looks.Choice { return looks.Choice{Option: index, Value: 1<<24 | index} },
		"the widest": func(index uint32) looks.Choice { return looks.Choice{Option: 1<<25 - 1000 + index, Value: 1<<25 - 1} },
	} {
		var choices looks.Choices
		for index := range uint32(100) {
			choices = append(choices, choice(index+1))
		}
		told := choices.Told()
		if !play.AreChoices(told) || !slices.Equal(looks.Pairs(told), choices[:len(told)/2]) {
			t.Errorf("%s: %d numbers", name, len(told))
		}
		// One more would be too much.
		if next := choices[len(told)/2]; play.AreChoices(append(slices.Clone(told), next.Option, next.Value)) {
			t.Errorf("%s: only %d numbers", name, len(told))
		}
	}
}
