package world

import (
	"maps"
	"testing"

	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

func TestTakesAlong(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		spot Spot
		want bool
	}{
		"visible":                         {Spot{Exits: []Exit{{Automatic: true}}}, true},
		"visible, beside others":          {Spot{Exits: []Exit{{}, {Automatic: true, Hidden: true}, {Automatic: true}}}, true},
		"none":                            {Spot{}, false},
		"to be used":                      {Spot{Exits: []Exit{{}}}, false},
		"hidden":                          {Spot{Exits: []Exit{{Automatic: true, Hidden: true}}}, false},
		"hidden, under one to be used":    {Spot{Exits: []Exit{{}, {Automatic: true, Hidden: true}}}, false},
		"in a wall that lets people pass": {Spot{Secret: true, Exits: []Exit{{Automatic: true}}}, false},
	} {
		if got := test.spot.TakesAlong(); got != test.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// An exit that no piece shows is hidden, whatever the reason.
func TestExitsThatNothingShowsAreHidden(t *testing.T) {
	t.Parallel()
	rules, err := twpiece.ParseRules(rulesDocument)
	if err != nil {
		t.Fatal(err)
	}
	surveyor := &surveyor{rules: rules}
	exit := fields{"kind": "exit", "works_when_walked_on": true, "cannot_be_picked_up": true}
	if found := surveyor.judge(exit); !found.exit || !found.automatic || found.hidden {
		t.Errorf("%+v", found)
	}
	for field, value := range map[string]any{
		"cannot_be_picked_up": false, "is_invisible": true, "is_secret": true, "is_hidden_from_players": true,
	} {
		other := maps.Clone(exit)
		other[field] = value
		if found := surveyor.judge(other); !found.automatic || !found.hidden {
			t.Errorf("with %s %v: %+v", field, value, found)
		}
	}
}
