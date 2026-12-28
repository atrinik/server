package items

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/fight"
)

func TestLooksAreChecked(t *testing.T) {
	t.Parallel()
	colours := map[string]Tint{"a": {Colour: 1}, "b": {Colour: 2}, "c": {Colour: 3}, "d": {Colour: 4}, "e": {Colour: 5}}
	for name, parts := range map[string][]LookPart{
		"too many parts":           {{Name: "a"}, {Name: "b"}, {Name: "c"}},
		"no name":                  {{Colours: []string{"a"}}},
		"a bad name":               {{Name: "Plate"}},
		"a long name":              {{Name: strings.Repeat("a", 41)}},
		"too many colours":         {{Name: "a", Colours: []string{"a", "a", "a", "a", "a"}}},
		"an unknown colour":        {{Name: "a", Colours: []string{"f"}}},
		"too many colours in both": {{Name: "a", Colours: []string{"a", "b", "c", "d"}}, {Name: "b", Colours: []string{"e"}}},
	} {
		if _, err := NewLooks(colours, map[string]WornLook{"thing": {Parts: parts}}); err == nil {
			t.Error(name, "is not refused")
		}
	}
	if _, err := NewLooks(map[string]Tint{"Bad": {Colour: 1}}, nil); err == nil {
		t.Error("a colour with a bad name is not refused")
	}
	if _, err := NewLooks(colours, map[string]WornLook{"thing": {Parts: []LookPart{{Name: strings.Repeat("a", 40), Colours: []string{"a", "b", "", "d"}}, {Name: "b", Colours: []string{"", "a"}}}}, "nothing": {}}); err != nil {
		t.Error(err)
	}
}

// However much somebody wears, no figure is longer than browsers can be told.
func TestFiguresHaveAnEnd(t *testing.T) {
	t.Parallel()
	catalog := testCatalog(t)
	for name, picture := range map[string]string{"sword.101": "sword", "sword": "sword", "red.sword.101": "red.sword", "sword.": "sword.", "101": "101"} {
		looks, err := NewLooks(nil, map[string]WornLook{picture: {Parts: []LookPart{{Name: "a"}, {Name: "b"}}}})
		if err != nil {
			t.Fatal(err)
		}
		carried := &Carried{Catalog: catalog}
		for slot := range slotCount {
			for range 2 {
				item := catalog.Item("sword", character.Fields{"image": name, "is_identified": true})
				carried.Stacks = append(carried.Stacks, Stack{Item: item, Count: 1, Slot: slot})
			}
		}
		figure := looks.Figure(carried)
		if len(figure.Parts) != mostParts || figure.Parts[0].Slot != Weapon || figure.Parts[4].Slot != Shield {
			t.Errorf("%s: %+v", name, figure.Parts)
		}
	}
}

func TestWhatIsUnderneathComesLast(t *testing.T) {
	t.Parallel()
	catalog := testCatalog(t)
	looks, err := NewLooks(nil, map[string]WornLook{"boots": {Parts: []LookPart{{Name: "boots"}}}, "shirt": {Parts: []LookPart{{Name: "shirt"}}}, "stockings": {Parts: []LookPart{{Name: "stockings"}}},
		"nose ring": {Parts: []LookPart{{Name: "nose_ring"}}}, "bangle": {Parts: []LookPart{{Name: "bangle"}}}, "comb": {Parts: []LookPart{{Name: "comb"}}}})
	if err != nil {
		t.Fatal(err)
	}
	carried := &Carried{Catalog: catalog}
	for name, slot := range map[string]Slot{"stockings": Socks, "shirt": Underclothes, "boots": Feet, "nose ring": Nose, "bangle": Wrists, "comb": Hair} {
		carried.Stacks = append(carried.Stacks, Stack{Item: as(catalog, name, name, nil), Count: 1, Slot: slot})
	}
	var shown []string
	for _, part := range looks.Figure(carried).Parts {
		shown = append(shown, places[part.Slot].name+":"+part.Name)
	}
	if text := strings.Join(shown, " "); text != "feet:boots hair:comb wrists:bangle socks:stockings underclothes:shirt" {
		t.Error(text)
	}
	for slot := NoSlot + 1; slot < slotCount; slot++ {
		isHidden := slot == Brow || slot == Nose || slot == Lip || slot == Belly
		if slices.Contains(drawn[:], slot) == isHidden || places[slot].name == "" {
			t.Error("wrong about what others see at place", slot)
		}
	}
}

func TestOfSeveralTalismansOneShows(t *testing.T) {
	t.Parallel()
	catalog := testCatalog(t)
	looks, err := NewLooks(nil, map[string]WornLook{"sword": {Parts: []LookPart{{Name: "a"}}}, "axe": {Parts: []LookPart{{Name: "b"}}}})
	if err != nil {
		t.Fatal(err)
	}
	kinds := []character.Fields{{"image": "sword.1"}, {"image": "sword.1", "is_magical": true}, {"image": "sword.1", "attack.electricity": 2.0, "is_magical": true},
		{"image": "axe.1", "attack.cold": 2.0, "enchantment": -1.0}, {"image": "axe.1", "attack.cold": 2.0, "attack.fire": 2.0, "enchantment": -1.0}}
	for _, fields := range kinds {
		fields["is_identified"] = true
	}
	for count, want := range []Glow{NoGlow, Gleam, Sparks, Frost, Flames} {
		for _, isBackwards := range []bool{false, true} {
			carried := &Carried{Catalog: catalog}
			for index := range count + 1 {
				if isBackwards {
					index = count - index
				}
				carried.Stacks = append(carried.Stacks, Stack{Item: catalog.Item("sword", kinds[index]), Count: 1, Slot: Talisman})
			}
			if parts := looks.Figure(carried).Parts; len(parts) != 1 || parts[0].Glow != want {
				t.Errorf("%d: %+v", count, parts)
			}
		}
	}
}

func TestDyes(t *testing.T) {
	t.Parallel()
	catalog := testCatalog(t)
	dyed := character.Fields{"dye.1": "dark_red", "dye.3": "no such dye", "dye.4": "black", "dye.5": "black"}
	stack := Stack{Item: catalog.Item("sword", dyed), Count: 1}
	if view := stack.View(); view.IsIdentified || view.Dyes != [4]string{"dark_red", "", "", "black"} {
		t.Errorf("%+v", view)
	}
	if plain := (&Stack{Item: catalog.Item("sword", nil), Count: 1}); plain.IsSame(stack.Item) || plain.View() == stack.View() {
		t.Error("a dyed sword is like another one")
	}
	// Nobody pays with something that they have dyed, not even with a dye that
	// the world has forgotten.
	for _, fields := range []character.Fields{dyed, {"dye.2": "no such dye"}} {
		plain, apple := catalog.Item("apple", nil), catalog.Item("apple", fields)
		if apple.CanPay() || !plain.CanPay() {
			t.Error(fields, "can pay")
		}
		carried := &Carried{Catalog: catalog, Stacks: []Stack{{Item: apple, Count: 3, Key: 1}, {Item: plain, Count: 2, Key: 2}}}
		if after, hasAll := carried.PayWith(plain, 2); !hasAll || len(after.Stacks) != 1 || after.Stacks[0].Count != 3 {
			t.Errorf("%v: %+v", fields, after.Stacks)
		}
		if _, hasAll := carried.PayWith(plain, 3); hasAll {
			t.Error(fields, "pays")
		}
	}
}

// What is remembered of an item must be the same as what it does and looks like.
func TestWornItemsAreRemembered(t *testing.T) {
	t.Parallel()
	catalog := testCatalog(t)
	colours := map[string]Tint{"steel": {Colour: 1}, "red": {Colour: 2}}
	looksOf := func(name string) *Looks {
		looks, err := NewLooks(colours, map[string]WornLook{"": {Parts: []LookPart{{Name: name, Colours: []string{"steel"}}}}})
		if err != nil {
			t.Fatal(err)
		}
		return looks
	}
	one, two := looksOf("one"), looksOf("two")
	sword := catalog.Item("sword", nil)
	better := catalog.Item("sword", character.Fields{"enchantment": json.Number("3"), "attack.fire": json.Number("5"), "dye.1": "red"})
	strong := catalog.Item("strong ring", nil)
	// Each looks shows both swords before the other one does, and then again.
	for turn := range 4 {
		looks, name := one, "one"
		if turn%2 == 1 {
			looks, name = two, "two"
		}
		for _, item := range []*Item{sword, better, sword, better} {
			carried := &Carried{Catalog: catalog, Stacks: []Stack{{Item: item, Count: 1, Slot: Weapon}, {Item: strong, Count: 1, Slot: LeftRing}, {Item: strong, Count: 1, Slot: RightRing}}}
			var want fight.Gear
			for index := range carried.Stacks {
				carried.Stacks[index].addTo(&want, carried.Stacks[index].Slot == Weapon)
			}
			if gear := carried.Gear(); !reflect.DeepEqual(gear, want) || gear.Strength != 4 || gear.Weapon == nil {
				t.Errorf("%+v, not %+v", gear, want)
			}
			figure := looks.Figure(carried)
			if len(figure.Parts) != 3 || figure.Parts[0].Name != name || figure.Parts[1].Slot != RightRing || figure.Parts[2].Slot != LeftRing {
				t.Errorf("%+v", figure.Parts)
			} else if colour, glow := figure.Parts[0].Colours[0], figure.Parts[0].Glow; item == sword && (colour != 1 || glow != NoGlow) || item == better && (colour != 2 || glow != Flames) {
				t.Errorf("%+v", figure.Parts[0])
			}
		}
	}
}
