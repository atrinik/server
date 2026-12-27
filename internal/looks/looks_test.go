package looks

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/atrinik/server/internal/character"
)

var human = &People{Number: 1, Offers: []Offer{{Option: 2, Values: []uint32{1, 2}}, {Option: 5, Values: []uint32{0, 3}}, {Option: 9000, Values: []uint32{1}, AnyColour: true}}}

func TestChange(t *testing.T) {
	t.Parallel()
	had := Choices{{2, 1}, {4, 77}, {5, 8}}
	for name, try := range map[string]struct {
		people         *People
		before, wanted Choices
		after          Choices
		err            error
	}{
		"the first":                    {human, nil, Choices{{2, 2}, {5, 0}}, Choices{{2, 2}, {5, 0}}, nil},
		"nothing":                      {human, nil, nil, nil, ErrSame},
		"nothing new":                  {human, had, nil, had, ErrSame},
		"what there is":                {human, had, Choices{{2, 1}}, had, ErrSame},
		"one of them":                  {human, had, Choices{{2, 2}}, Choices{{2, 2}, {4, 77}, {5, 8}}, nil},
		"one between the others":       {human, Choices{{2, 1}, {9000, 1}}, Choices{{5, 3}}, Choices{{2, 1}, {5, 3}, {9000, 1}}, nil},
		"old ones with a new one":      {human, had, Choices{{2, 2}, {4, 77}, {5, 8}}, Choices{{2, 2}, {4, 77}, {5, 8}}, nil},
		"an old one that has gone":     {human, had, Choices{{4, 78}}, had, ErrNotOffered},
		"an unknown option":            {human, nil, Choices{{2, 1}, {6, 1}}, nil, ErrNotOffered},
		"none, which is not offered":   {human, had, Choices{{2, 0}}, had, ErrNotOffered},
		"none is not the same as none": {human, had, Choices{{5, 0}}, Choices{{2, 1}, {4, 77}, {5, 0}}, nil},
		"any colour":                   {human, nil, Choices{{9000, 1<<24 | 0xabcdef}}, Choices{{9000, 1<<24 | 0xabcdef}}, nil},
		"black":                        {human, nil, Choices{{9000, 1 << 24}}, Choices{{9000, 1 << 24}}, nil},
		"a number beside the list":     {human, nil, Choices{{9000, 0xabcdef}}, nil, ErrNotOffered},
		"more than a colour":           {human, nil, Choices{{9000, 1 << 25}}, nil, ErrNotOffered},
		"a colour where none is":       {human, nil, Choices{{2, 1<<24 | 1}}, nil, ErrNotOffered},
		"a people without offers":      {&People{Number: 3}, nil, Choices{{2, 1}}, nil, ErrNotOffered},
		"what it has, without offers":  {&People{Number: 3}, had, Choices{{2, 1}}, had, ErrSame},
		"no people":                    {nil, nil, Choices{{2, 1}}, nil, ErrNotOffered},
	} {
		before := slices.Clone(try.before)
		after, err := try.people.Change(try.before, try.wanted)
		if !errors.Is(err, try.err) || !slices.Equal(after, try.after) {
			t.Errorf("%s: %v, %v", name, after, err)
		}
		if !slices.Equal(before, try.before) {
			t.Errorf("%s: what was before is another one", name)
		}
	}
	if (*People)(nil).CanChoose() || (&People{Number: 3}).CanChoose() || !human.CanChoose() {
		t.Error("who can choose")
	}
}

func TestSavedFields(t *testing.T) {
	t.Parallel()
	before := character.Fields{"other": true, "choice.4": json.Number("77")}
	kept := maps.Clone(before)
	after := Choices{{2, 0}, {10, 1<<24 | 5}}.Save(before)
	want := character.Fields{"other": true, "choice.4": json.Number("77"), "choice.2": json.Number("0"), "choice.10": json.Number("16777221")}
	if !reflect.DeepEqual(after, want) || !reflect.DeepEqual(before, kept) {
		t.Fatal(after, before)
	}
	if got := Chosen(after); !slices.Equal(got, Choices{{2, 0}, {4, 77}, {10, 1<<24 | 5}}) {
		t.Error(got)
	}
	if got := Chosen(nil); got != nil {
		t.Error(got)
	}
	// Whatever is no choice is never told, and does no harm.
	strange := character.Fields{"choice.": json.Number("1"), "choice.0": json.Number("1"), "choice.01": json.Number("1"), "choice.+1": json.Number("1"), "choice.x": json.Number("1"), "choice.1": "2",
		"choice.2": json.Number("-1"), "choice.3": json.Number("1.5"), "choice.4": json.Number("33554432"), "choice.33554432": json.Number("1"), "choice.99999999999": json.Number("1"),
		"choice.5": true, "choice": json.Number("1"), "choice.7": json.Number("33554431")}
	if got := Chosen(strange); !slices.Equal(got, Choices{{7, 1<<25 - 1}}) {
		t.Error(got)
	}
}
