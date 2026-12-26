package items

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/atrinik/server/internal/character"
)

// testDyes are looks for the sword, the axe and arrows of the catalog, and pots
// by their names.
func testDyes(t testing.TB, catalog *Catalog) (*Looks, map[string]*Item) {
	t.Helper()
	tints := map[string]Tint{"steel": NewTint(ColourIsSet|1, "metals"), "red": NewTint(ColourIsSet|2, "dyes"), "blue": NewTint(ColourIsSet|3, "dyes"), "opal": NewTint(ColourIsSet|4, "stones")}
	pictures := map[string]WornLook{
		"sword":  {Parts: []LookPart{{Name: "blade", Colours: []string{"steel", "red"}}, {Name: "grip", Colours: []string{"red", ""}}}, Takes: []string{"metal", "dye", "dye"}},
		"arrows": {Parts: []LookPart{{Name: "arrows", Colours: []string{"red"}}}, Takes: []string{"dye"}},
		"old":    {Parts: []LookPart{{Name: "old", Colours: []string{"red"}}}},
	}
	looks, err := NewLooks(tints, pictures)
	if err != nil {
		t.Fatal(err)
	}
	pots := make(map[string]*Item)
	for _, name := range []string{"steel", "red", "blue", "opal", "none"} {
		pots[name] = catalog.Item("stone", character.Fields{"dyes_with": name, "is_identified": true})
	}
	return looks, pots
}

func as(catalog *Catalog, definition, image string, more character.Fields) *Item {
	fields := character.Fields{"image": image + ".101", "is_identified": true}
	for name, value := range more {
		fields[name] = value
	}
	return catalog.Item(definition, fields)
}

func TestTakesAreChecked(t *testing.T) {
	t.Parallel()
	tints := map[string]Tint{"a": {Colour: 1}, "b": {Colour: 2}}
	parts := []LookPart{{Name: "a", Colours: []string{"a", "b", "a"}}, {Name: "b", Colours: []string{"b"}}}
	for name, takes := range map[string][]string{"too few": {"dye"}, "none": {}, "too many": {"dye", "dye", "dye"}, "a wrong word": {"dye", "paint"}, "an empty word": {"", "dye"}} {
		if _, err := NewLooks(tints, map[string]WornLook{"thing": {Parts: parts, Takes: takes}}); err == nil {
			t.Error(name, "is not refused")
		}
	}
	for name, one := range map[string]WornLook{"an older world": {Parts: parts}, "both": {Parts: parts, Takes: []string{"dye", "metal"}}, "nothing": {Takes: []string{}}, "no colour": {Parts: []LookPart{{Name: "a"}}, Takes: []string{}}} {
		if _, err := NewLooks(tints, map[string]WornLook{"thing": one}); err != nil {
			t.Error(name, err)
		}
	}
}

func TestDyeing(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	looks, pots := testDyes(t, bearer.Catalog)
	give := func(item *Item, count int64) uint64 {
		after := bearer.Give(&bearer.keys, item, count)
		bearer.Carried = after
		return after.Stacks[len(after.Stacks)-1].Key
	}
	red, blue, steel := give(pots["red"], 2), give(pots["blue"], 9), give(pots["steel"], 9)
	sword := give(as(bearer.Catalog, "sword", "sword", nil), 3)
	try := func(pot, item uint64, number, count int64, want Refusal) uint64 {
		t.Helper()
		before := bearer.Carried
		text := bearer.has()
		after, dyed, refusal := before.Dye(&bearer.keys, looks, pot, item, number, count)
		if refusal != want {
			t.Fatalf("%d instead of %d", refusal, want)
		}
		if refusal != None && (after != before || dyed != 0) || bearer.has() != text {
			t.Fatal("a refusal changes something, or what was there before has changed")
		}
		bearer.Carried = after
		return dyed
	}
	unknown, unidentified := give(as(bearer.Catalog, "sword", "nothing", nil), 1), give(bearer.Catalog.Item("sword", character.Fields{"image": "sword.101"}), 1)
	old, lost := give(as(bearer.Catalog, "sword", "old", nil), 1), give(bearer.Catalog.Item("gone", nil), 1)
	notAPot, opal, none := give(bearer.Catalog.Item("stone", nil), 1), give(pots["opal"], 1), give(pots["none"], 1)
	odd := give(bearer.Catalog.Item("sword", character.Fields{"dyes_with": "red", "is_identified": false}), 1)
	apple := give(as(bearer.Catalog, "apple", "sword", nil), 1) // Nobody can wear it.
	for name, one := range map[string]struct {
		pot, item     uint64
		number, count int64
		want          Refusal
	}{
		"no pot": {0, sword, 2, 3, Gone}, "no item": {red, 0, 2, 3, Gone}, "neither": {99, 98, 2, 3, Gone},
		"no dye": {notAPot, sword, 2, 3, CannotUse}, "itself": {red, red, 1, 2, CannotUse}, "a stone": {opal, sword, 2, 3, CannotUse},
		"an unknown dye": {none, sword, 2, 3, CannotUse}, "an unidentified pot": {odd, sword, 2, 3, CannotUse},
		"fewer": {red, sword, 2, 4, Gone}, "more": {red, sword, 2, 2, Gone}, "count 0": {red, sword, 2, 0, Gone},
		"number 0": {red, sword, 0, 3, CannotDye}, "number 4": {red, sword, 4, 3, CannotDye}, "a large number": {red, sword, 1 << 32, 3, CannotDye}, "a negative number": {red, sword, -1, 3, CannotDye},
		"metal": {red, sword, 1, 3, CannotDye}, "cloth": {steel, sword, 2, 3, CannotDye}, "no picture": {red, unknown, 1, 1, CannotDye},
		"unidentified": {red, unidentified, 2, 1, CannotDye}, "an older world": {red, old, 1, 1, CannotDye}, "an unknown item": {red, lost, 1, 1, CannotDye},
		"another pot": {red, blue, 1, 9, CannotDye}, "an apple": {red, apple, 2, 1, CannotDye},
	} {
		t.Log(name)
		try(one.pot, one.item, one.number, one.count, one.want)
	}
	if _, _, refusal := bearer.Dye(&bearer.keys, nil, red, sword, 2, 3); refusal != CannotUse {
		t.Error("dyes in a world without looks")
	}
	count := len(bearer.Stacks)
	// One of three gets red, and the others keep their number.
	one := try(red, sword, 2, 3, None)
	if one == sword || bearer.Find(sword).Count != 2 || bearer.Find(one).Count != 1 || bearer.Find(red).Count != 1 || len(bearer.Stacks) != count+1 {
		t.Fatal(bearer.has())
	}
	try(red, sword, 2, 3, Gone) // The second click.
	try(red, one, 2, 1, SameDye)
	if two := try(red, sword, 2, 2, None); two != one || bearer.Find(one).Count != 2 || bearer.Find(red) != nil {
		t.Fatal(bearer.has())
	}
	// The last one joins the others when it is the same, and its number is gone.
	red = give(pots["red"], 9)
	if last := try(red, sword, 2, 1, None); last != one || bearer.Find(sword) != nil || bearer.Find(one).Count != 3 {
		t.Fatal(bearer.has())
	}
	// Another colour, and over the first one. What is worn stays on.
	worn := try(blue, one, 3, 3, None)
	if refusal := bearer.wear(worn, NoSlot); refusal != None {
		t.Fatal(refusal)
	}
	if again := try(blue, worn, 2, 1, None); again != worn || bearer.Find(worn).Slot != Weapon {
		t.Fatal(bearer.has())
	}
	try(steel, worn, 1, 1, None) // The picture has this colour, but could change.
	view := bearer.Find(worn).View()
	if painted := looks.Paint(view); view.Dyes != [4]string{"steel", "blue", "blue"} || painted.DyeColours != [4]Colour{ColourIsSet | 1, ColourIsSet | 3, ColourIsSet | 3} || painted.Pot != (Pot{}) {
		t.Fatalf("%+v", painted)
	}
	if view.Quality != 0 && bearer.Find(worn).Worth() != bearer.Find(one).Worth() || bearer.Find(worn).Grams() != bearer.Find(one).Grams() {
		t.Error("a dye changes what it is worth or weighs")
	}
	if painted := looks.Paint(bearer.Find(steel).View()); painted.Pot != (Pot{"steel", ColourIsSet | 1, true}) {
		t.Errorf("%+v", painted.Pot)
	}
	for _, key := range []uint64{odd, opal, none, notAPot} {
		if painted := looks.Paint(bearer.Find(key).View()); painted.Pot != (Pot{}) {
			t.Errorf("%+v", painted.Pot)
		}
	}
	// What is saved is the same afterwards.
	if again := Bring(bearer.Catalog, bearer.Saved(), 0, 10); (&bearer.keys).last == 0 || again.Stacks[len(again.Stacks)-1].identity != bearer.Stacks[len(bearer.Stacks)-1].identity {
		t.Error("saving changes it")
	}
}

// Of ammunition that is worn together, one is dyed and is not worn any more.
func TestDyeingOneOfAWornStack(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	looks, pots := testDyes(t, bearer.Catalog)
	bearer.Carried = bearer.Give(&bearer.keys, pots["blue"], 1).Give(&bearer.keys, as(bearer.Catalog, "arrow", "arrows", nil), 20)
	pot, arrows := bearer.Stacks[0].Key, bearer.Stacks[1].Key
	if refusal := bearer.wear(arrows, NoSlot); refusal != None {
		t.Fatal(refusal)
	}
	after, dyed, refusal := bearer.Dye(&bearer.keys, looks, pot, arrows, 1, 20)
	bearer.Carried = after
	if refusal != None || bearer.Find(dyed).Count != 1 || bearer.Find(dyed).Slot != NoSlot || bearer.Find(arrows).Count != 19 || bearer.Find(arrows).Slot != Ammunition {
		t.Fatal(refusal, bearer.has())
	}
}

func TestDyeingWithoutRoom(t *testing.T) {
	t.Parallel()
	for _, count := range []int64{1, 2} {
		bearer := newBearer(t)
		looks, pots := testDyes(t, bearer.Catalog)
		bearer.Carried = bearer.Give(&bearer.keys, pots["blue"], count).Give(&bearer.keys, as(bearer.Catalog, "sword", "sword", nil), 2)
		for len(bearer.Stacks) < MostStacks {
			bearer.Carried = bearer.Give(&bearer.keys, bearer.Catalog.Item("sword", nil), 1)
		}
		_, _, refusal := bearer.Dye(&bearer.keys, looks, bearer.Stacks[0].Key, bearer.Stacks[1].Key, 2, 2)
		// The last pot makes room itself.
		if want := map[int64]Refusal{1: None, 2: TooManyItems}[count]; refusal != want {
			t.Error(count, refusal)
		}
	}
}

func TestWashing(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	plain := as(bearer.Catalog, "sword", "sword", nil)
	dyed := plain.with("dye.1", "steel").with("dye.2", "no such dye")
	bearer.Carried = bearer.Give(&bearer.keys, plain, 1).Give(&bearer.keys, dyed, 5)
	first, second := bearer.Stacks[0].Key, bearer.Stacks[1].Key
	if _, refusal := bearer.Wash(&bearer.keys, first, 1); refusal != NotPossible {
		t.Error("washes what is clean:", refusal)
	}
	if _, refusal := bearer.Wash(&bearer.keys, 99, 1); refusal != Gone {
		t.Error(refusal)
	}
	for _, step := range []struct{ count, clean, left int64 }{{2, 3, 3}, {1, 4, 2}, {9, 6, 0}} {
		after, refusal := bearer.Wash(&bearer.keys, second, step.count)
		if bearer.Carried = after; refusal != None || bearer.Find(first).Count != step.clean || (bearer.Find(second) == nil) != (step.left == 0) || step.left > 0 && bearer.Find(second).Count != step.left {
			t.Fatal(refusal, bearer.has())
		}
	}
	// What is worn stays on. A definition that has a dye loses it, too.
	bearer.Catalog.definitions["dyed"] = &known{Definition: Definition{All: Fields{"kind": "weapon", "group": "weapons", "is_identified": true, "dye.2": "red"}}}
	bearer.Catalog.definitions["dyed"].item = &Item{Kind: bearer.Catalog.newKind(bearer.Catalog.definitions["dyed"].All), definition: "dyed", identity: "dyed", catalog: bearer.Catalog}
	bearer.Carried = bearer.Give(&bearer.keys, bearer.Catalog.Item("dyed", character.Fields{"quality_percent": json.Number("50")}), 1)
	worn := bearer.Stacks[len(bearer.Stacks)-1].Key
	if refusal := bearer.wear(worn, NoSlot); refusal != None || !bearer.Find(worn).IsDyed() {
		t.Fatal(refusal)
	}
	after, refusal := bearer.Wash(&bearer.keys, worn, 1)
	if stack := after.Find(worn); refusal != None || stack.IsDyed() || stack.Slot != Weapon || stack.View().Dyes != [4]string{} {
		t.Fatal(refusal)
	}
}

func TestShown(t *testing.T) {
	t.Parallel()
	catalog := testCatalog(t)
	looks, _ := testDyes(t, catalog)
	show := func(item *Item, slot Slot) *Shown { return looks.Show(&Stack{Item: item, Count: 1, Slot: slot}) }
	shown := show(as(catalog, "sword", "sword", character.Fields{"dye.2": "blue", "is_magical": true}), NoSlot)
	if len(shown.Parts) != 2 || shown.Parts[0].Slot != Weapon || shown.Parts[0].Numbers != [4]uint8{1, 2} || shown.Parts[1].Numbers != [4]uint8{2, 3} || shown.Parts[0].Glow != NoGlow ||
		shown.Parts[0].Colours != [4]Colour{ColourIsSet | 1, ColourIsSet | 3} || shown.Parts[1].Colours != [4]Colour{ColourIsSet | 3} || shown.Takes[0] != TakesMetal || shown.Takes[1] != TakesDye || len(shown.Takes) != 3 {
		t.Fatalf("%+v", shown)
	}
	// Nothing says that another one is hidden behind the plain kind.
	secret := show(catalog.Item("sword", character.Fields{"image": "sword.101", "inventory_picture": "arrows.101", "is_magical": true}), NoSlot)
	if secret != nil && (secret.Parts[0].Glow != NoGlow || strings.Contains(secret.Parts[0].Name, "arrows")) {
		t.Fatalf("%+v", secret)
	}
	if secret != nil {
		for _, takes := range secret.Takes {
			if takes != TakesNothing {
				t.Error("what is not identified takes", takes)
			}
		}
	}
	if show(as(catalog, "sword", "nothing", nil), NoSlot) != nil || show(catalog.Money(), NoSlot) != nil || show(catalog.Item("gone", nil), NoSlot) != nil || (*Looks)(nil).Show(&Stack{Item: catalog.Item("sword", nil), Count: 1}) != nil {
		t.Error("shows what has no picture")
	}
}

// Whatever happens, items and pots neither appear nor vanish.
func TestDyeingLosesNothing(t *testing.T) {
	t.Parallel()
	for seed := range uint64(30) {
		random, bearer := rand.New(rand.NewPCG(seed, 9)), newBearer(t)
		looks, pots := testDyes(t, bearer.Catalog)
		swords, left := int64(12), int64(300)
		for _, name := range []string{"red", "blue", "steel"} {
			bearer.Carried = bearer.Give(&bearer.keys, pots[name], left/3)
		}
		bearer.Carried = bearer.Give(&bearer.keys, as(bearer.Catalog, "sword", "sword", nil), swords)
		for range 300 {
			any := func() uint64 { return bearer.Stacks[random.IntN(len(bearer.Stacks))].Key }
			switch random.IntN(4) {
			case 0:
				bearer.wear(any(), NoSlot)
			case 1:
				bearer.Carried, _ = bearer.Wash(&bearer.keys, any(), random.Int64N(3))
			default:
				pot, item := any(), any()
				after, dyed, refusal := bearer.Dye(&bearer.keys, looks, pot, item, random.Int64N(4), bearer.Find(item).Count)
				if refusal == None {
					left--
					if after.Find(dyed) == nil || !after.Find(dyed).IsDyed() {
						t.Fatal("the dyed one is not there")
					}
				}
				bearer.Carried = after
			}
			var hasSwords, hasPots int64
			for index := range bearer.Stacks {
				if stack := &bearer.Stacks[index]; stack.definition == "sword" {
					hasSwords += stack.Count
				} else {
					hasPots += stack.Count
				}
			}
			if hasSwords != swords || hasPots != left {
				t.Fatal(hasSwords, hasPots, left, bearer.has())
			}
		}
	}
}
