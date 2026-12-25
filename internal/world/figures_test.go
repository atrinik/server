package world

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/seraphinastudios/tilewright-world/go/twpack"
)

const looksPack = "testdata/looks.twpack"

func seen(world *World, list ...character.Item) *items.Figure {
	return world.ItemLooks().Figure(items.Bring(world.Items(), &character.Items{List: list}, 0, 100))
}

func wears(definition, slot string, fields character.Fields) character.Item {
	return character.Item{Definition: definition, Count: 1, Slot: slot, Fields: fields}
}

func write(figure *items.Figure) string {
	var parts []string
	for _, part := range figure.Parts {
		text := fmt.Sprintf("%d:%s", part.Slot, part.Name)
		for _, colour := range part.Colours[:part.Count] {
			text += fmt.Sprintf(" %x", colour)
		}
		parts = append(parts, text+[...]string{"", "!", " flames", " frost", " sparks"}[part.Glow])
	}
	return strings.Join(parts, ", ")
}

func TestFigures(t *testing.T) {
	t.Parallel()
	world, err := Load(t.Context(), looksPack)
	if err != nil {
		t.Fatal(err)
	}
	const steel, brass, red, black = "18a94a0", "1b08d3c", "17a1f1c", "1000000"
	unknown, known := character.Fields{"is_identified": false}, character.Fields{"is_identified": true}
	dyed := func(more ...string) character.Fields {
		fields := character.Fields{}
		for index, name := range more {
			if name != "" {
				fields[fmt.Sprint("dye.", index+1)] = name
			}
		}
		return fields
	}
	for name, one := range map[string]struct {
		list []character.Item
		want string
	}{
		"nothing":       {nil, ""},
		"only carried":  {[]character.Item{wears("plate_mail", "", nil)}, ""},
		"without parts": {[]character.Item{wears("whip", "weapon", nil), wears("charm", "talisman", nil)}, ""},
		// A cloak is before armour, and armour for the legs before boots, however they were put on.
		"in order": {[]character.Item{wears("boots", "feet", nil), wears("greaves", "legs", nil), wears("plate_mail", "body", nil), wears("cape", "cloak", nil), wears("bow", "ranged", nil), wears("sword", "weapon", nil)},
			"1:sword " + steel + ", 3:bow, 7:cape " + red + ", 6:plate " + steel + " " + brass + ", 6:pauldrons " + brass + " 0 " + steel + ", 11:greaves " + steel + ", 12:boots " + red},
		"both rings":   {[]character.Item{wears("ring", "right_ring", nil), wears("ring", "left_ring", nil)}, "14:!, 15:!"},
		"cold wins":    {[]character.Item{wears("ice_blade", "weapon", nil)}, "1:sword " + steel + " frost"},
		"burning":      {[]character.Item{wears("secret_blade", "weapon", unknown)}, "1:sword " + steel + " flames"},
		"only guards":  {[]character.Item{wears("plate_mail", "body", character.Fields{"enchantment": -2.0})}, "6:plate " + steel + " " + brass + "!, 6:pauldrons " + brass + " 0 " + steel + "!"},
		"not known":    {[]character.Item{wears("secret_plate", "body", unknown)}, "6:plate " + steel + " " + brass + "!, 6:pauldrons " + brass + " 0 " + steel + "!"},
		"known":        {[]character.Item{wears("secret_plate", "body", known)}, "6:dark_plate " + black + "!"},
		"dyed":         {[]character.Item{wears("plate_mail", "body", dyed("dark_red", "", "black"))}, "6:plate " + red + " " + brass + ", 6:pauldrons " + brass + " " + black + " " + red},
		"bad dyes":     {[]character.Item{wears("cape", "cloak", dyed("no_such_dye", "black", "Bad name"))}, "7:cape " + red},
		"unknown item": {[]character.Item{wears("no_such_item", "body", nil)}, ""},
	} {
		figure := seen(world, one.list...)
		if got := write(figure); got != one.want {
			t.Errorf("%s: %q, not %q", name, got, one.want)
		}
		if figure.Print != seen(world, one.list...).Print || (figure.Print == seen(world).Print) != (one.want == "") {
			t.Errorf("%s: the print is wrong", name)
		}
	}
}

// Nobody learns from a figure what is special about an item. This also takes the
// pack that ATRINIK_TEST_PACK names.
func TestFiguresSayNothingElse(t *testing.T) {
	t.Parallel()
	packs := []string{looksPack}
	if pack := os.Getenv("ATRINIK_TEST_PACK"); pack != "" {
		packs = append(packs, pack)
	}
	for _, path := range packs {
		world, err := Load(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		if world.ItemLooks() == nil {
			t.Log(path, "says nothing about looks")
			continue
		}
		counted, shown, glowing := 0, 0, 0
		bases := basesIn(t, path)
		for _, id := range world.Items().Wearable() {
			slot := items.SlotsFor(world.Items().Look(id).Fits)[0]
			counted++
			look := func(fields character.Fields) *items.Figure { return seen(world, wears(id, slot, fields)) }
			for _, isIdentified := range []bool{false, true} {
				with := func(more character.Fields) character.Fields {
					fields := character.Fields{"is_identified": isIdentified}
					for name, value := range more {
						fields[name] = value
					}
					return fields
				}
				plain, better := look(with(nil)), look(with(character.Fields{"enchantment": 1.0}))
				if len(plain.Parts) > 0 {
					shown++
					if plain.Parts[0].Glow != items.NoGlow {
						glowing++
					}
				}
				if len(plain.Parts) > 2 {
					t.Error(id, "has too many parts")
				}
				for _, more := range []character.Fields{{"quality_percent": 3.0}, {"condition_percent": 1.0}, {"is_cursed": true}, {"is_damned": true}, {"is_curse_known": true, "is_cursed": true},
					{"level": 99.0}, {"name": "secret"}, {"title": "of secrets"}, {"given_name": "secret"}, {"price": 1e6}, {"material": "steel"},
					{"requires.level": 90.0}, {"weapon.damage": 99.0}, {"protection.fire": 99.0}, {"bonus.strength": 9.0}} {
					if got := look(with(more)); got.Print != plain.Print {
						t.Errorf("%s with %v: %s, not %s", id, more, write(got), write(plain))
					}
				}
				for _, strength := range []float64{-5, 2, 20} {
					if got := look(with(character.Fields{"enchantment": strength})); got.Print != better.Print {
						t.Errorf("%s with an enchantment of %v: %s, not %s", id, strength, write(got), write(better))
					}
				}
				if isIdentified {
					continue
				}
				// Whatever its plain kind looks like, with the magic of this one.
				want := seen(world, wears(bases[id], slot, character.Fields{"is_identified": false, "enchantment": 1.0}))
				bare := func(figure *items.Figure) []items.Part {
					var parts []items.Part
					for _, part := range figure.Parts {
						// One that only glows says nothing of what it is, and nobody can wear some plain kinds.
						if part.Glow = items.NoGlow; part.Name != "" {
							parts = append(parts, part)
						}
					}
					return parts
				}
				if !slices.Equal(bare(better), bare(want)) {
					t.Errorf("%s, not identified: %s, not %s", id, write(better), write(want))
				}
			}
		}
		if counted == 0 || shown == 0 || glowing == 0 {
			t.Fatal(counted, shown, glowing)
		}
		t.Logf("%s: %d items can be worn; %d of both ways to see them show something, %d of these have magic", path, counted, shown, glowing)
	}
}

// basesIn has for every definition which one it seems to be before somebody
// identifies it.
func basesIn(t *testing.T, path string) map[string]string {
	t.Helper()
	limits := twpack.Limits{MaxPackBytes: maximumPackBytes, MaxDecodedBytes: maximumDecodedBytes}
	pack, err := twpack.Open(t.Context(), path, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer pack.Close()
	above := make(map[string]string)
	bases := make(map[string]string)
	for row, err := range pack.DefinitionsOfType(t.Context(), "proto") {
		if err != nil {
			t.Fatal(err)
		}
		var document struct {
			Fields struct {
				Base     string `json:"base"`
				Artifact struct {
					Weight float64 `json:"weight"`
				} `json:"artifact"`
			} `json:"fields"`
		}
		if err := json.Unmarshal([]byte(row.Document), &document); err != nil {
			t.Fatal(err)
		}
		bases[row.ID] = row.ID
		if document.Fields.Artifact.Weight != 0 && document.Fields.Base != "" {
			above[row.ID] = document.Fields.Base
		}
	}
	for id := range bases {
		for above[bases[id]] != "" {
			bases[id] = above[bases[id]]
		}
	}
	return bases
}

func TestWorldsWithoutLooks(t *testing.T) {
	t.Parallel()
	world, err := Load(t.Context(), "testdata/shots.twpack")
	if err != nil {
		t.Fatal(err)
	}
	if world.ItemLooks() != nil {
		t.Fatal("has looks")
	}
}
