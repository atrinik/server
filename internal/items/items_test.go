package items

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/fight"
)

func percent(value int64) *int64 { return &value }

// testCatalog has one of everything that behaves in its own way.
func testCatalog(t testing.TB) *Catalog {
	t.Helper()
	definitions := make(map[string]Definition)
	add := func(id, base string, own Fields) {
		all := Fields{}
		if base != "" {
			for name, value := range definitions[base].All {
				all[name] = value
			}
			own["base"] = base
		}
		for name, value := range own {
			all[name] = value
		}
		definitions[id] = Definition{All: all, Own: own}
	}
	plain := func(kind, group string, kilograms float64, more Fields) Fields {
		fields := Fields{"kind": kind, "group": group, "name": kind, "plural_name": kind + "s", "weight_kg": kilograms, "is_identified": true}
		for name, value := range more {
			fields[name] = value
		}
		return fields
	}
	for name, worth := range map[string]float64{"coppercoin": 1, "silvercoin": 100, "goldcoin": 10000} {
		add(name, "", Fields{"kind": "money", "name": name, "plural_name": name + "s", "image": name, "price": worth, "weight_kg": 0.01})
	}
	add("stone", "", plain("misc", "materials", 1, nil))
	add("apple", "", plain("food", "food", 0.1, Fields{"price": 3.0, "food.nutrition": 100.0}))
	add("sword", "", plain("weapon", "weapons", 2, Fields{"is_identified": false, "price": 100.0, "material": "steel", "weapon.damage": 7.0, "text": "Old."}))
	add("axe", "", plain("weapon", "weapons", 3, Fields{"weapon.is_two_handed": true}))
	add("arrow", "", plain("ammunition", "weapons", 0.05, nil))
	add("knife", "", plain("weapon", "weapons", 0.5, Fields{"weapon.is_thrown": true}))
	add("shield", "", plain("shield", "clothing", 2, nil))
	add("helmet", "", plain("helmet", "clothing", 1, nil))
	add("shirt", "", plain("underclothes", "clothing", 0.2, nil))
	add("stockings", "", plain("socks", "clothing", 0.1, Fields{"warmth": 2.0}))
	add("boots", "", plain("boots", "clothing", 1, nil))
	for kind, name := range jewels {
		add(name, "", plain(kind, "jewellery", 0.01, nil))
	}
	add("crown", "", plain("helmet", "clothing", 1, Fields{"requires.minimum_level": 5.0}))
	add("ring", "", plain("ring", "jewellery", 0.01, nil))
	add("strong ring", "", plain("ring", "jewellery", 0.01, Fields{"bonus.strength": 2.0}))
	add("dull ring", "", plain("ring", "jewellery", 0.01, Fields{"is_identified": false, "price": 5.0}))
	add("of walls", "shirt", Fields{"title": "of walls", "bonus.armor_class_increase": 9.0, "is_magical": true, "artifact.weight": 10.0})
	add("ruling ring", "dull ring", Fields{"name": "secret", "image": "secret", "price": 9000.0, "is_magical": true, "bonus.strength": 3.0,
		"artifact.weight": 1.0, "artifact.replaces_item": true})
	add("of flames", "sword", Fields{"title": "of flames", "is_magical": true, "price_increase": 50.0, "attack.fire": 20.0, "weapon.damage_increase": 3.0, "artifact.weight": 10.0})
	add("of kings", "sword", Fields{"title": "of kings", "artifact.weight": 10.0, "artifact.minimum_level": 50.0})
	add("lamp", "", plain("lamp", "tools", 1, Fields{"refill_type": "oil", "light.strength_when_lit": 3.0, "light.burns_out": true, "light.fuel": 50.0,
		"light.fuel_capacity": 100.0, "light.fuel_per_second": 1.0, "light.becomes_when_burnt_out": "stone"}))
	add("oil", "", plain("lamp_fuel", "tools", 0.5, Fields{"refill_type": "oil", "refill_amount": 80.0}))
	add("book", "", plain("book", "books", 1, Fields{"text": "Once."}))
	add("empty book", "", plain("book", "books", 1, nil))
	add("sack", "", plain("container", "materials", 1, Fields{"bag.weight_percent": 50.0}))
	add("quiver", "", plain("container", "materials", 0.5, Fields{"bag.weight_percent": 80.0, "bag.only_for": "weapons"}))
	add("key", "", plain("key", "keys", 1, Fields{"key": "gate"}))
	add("token", "", plain("misc", "materials", 1, Fields{"is_quest_item": true}))
	add("bond", "", plain("misc", "materials", 1, Fields{"cannot_be_dropped": true}))
	add("potion", "", plain("potion", "potions", 0.2, nil))
	add("wealth", "", Fields{"kind": "wealth", "price": 100.0})
	add("needle", "", Fields{"kind": "trap"})
	one := int64(1)
	catalog, err := NewCatalog(definitions, map[string]*List{
		"all": {Entries: []Entry{{Item: "stone"}, {Item: "apple", CountUpTo: 5}, {Item: "sword", ArtifactChance: percent(95)},
			{Item: "helmet", BonusUpTo: 5, Quality: percent(50), QualitySpread: 10}, {Item: "wealth"}, {Item: "needle"}, {Item: "potion"}, {Item: "goldcoin"},
			{Item: "stone", Chance: percent(0), Then: []Entry{{Item: "axe"}}, Otherwise: []Entry{{Item: "book", Name: "diary"}}}, {Item: "a disease"}}},
		"one":   {PicksOne: true, Entries: []Entry{{Item: "stone", Weight: &one}, {Item: "apple", Weight: &one, MinimumLevel: 10}, {IsNothing: true, Weight: &one}}},
		"wash":  {Entries: []Entry{{Item: "shirt", BonusUpTo: 5, ArtifactChance: percent(95)}, {Item: "stockings", Bonus: 3, ArtifactChance: percent(95), Quality: percent(50)}}},
		"loop":  {Entries: []Entry{{List: "loop"}, {Item: "stone"}}},
		"start": {Entries: []Entry{{Item: "helmet"}, {Item: "crown"}, {Item: "sword", ArtifactChance: percent(0)}, {Item: "goldcoin"}, {Item: "lamp"}, {Item: "nose ring"}}},
	}, map[string]int64{"steel": 90})
	if err != nil {
		t.Fatal(err)
	}
	return catalog
}

// bearer is a character without anything, who can carry 50 kg.
type bearer struct {
	testing.TB
	*Carried
	keys NewKeys
}

func newBearer(t testing.TB) *bearer {
	return &bearer{TB: t, Carried: Bring(testCatalog(t), nil, 0, 10)}
}

// add picks something up and returns its key.
func (bearer *bearer) add(definition string, count int64) uint64 {
	bearer.Helper()
	item := bearer.Catalog.Item(definition, nil)
	after, refusal := bearer.Take(&bearer.keys, item, count)
	if refusal != None {
		bearer.Fatal(definition, refusal)
	}
	bearer.Carried = after
	for index := range after.Stacks {
		if stack := &after.Stacks[index]; stack.Item.identity == item.identity && !stack.isApart() {
			return stack.Key
		}
	}
	return after.Stacks[len(after.Stacks)-1].Key
}

func (bearer *bearer) wear(key uint64, slot Slot) Refusal {
	after, refusal := bearer.Wear(&bearer.keys, key, slot, 1)
	bearer.Carried = after
	return refusal
}

func (bearer *bearer) off(key uint64) Refusal {
	after, refusal := bearer.TakeOff(key)
	bearer.Carried = after
	return refusal
}

// worn lists what is where, as "slot:item*count".
func (bearer *bearer) has() string {
	var all []string
	for _, stack := range bearer.Stacks {
		text := fmt.Sprintf("%s*%d", stack.Definition(), stack.Count)
		if stack.Slot != NoSlot {
			text = places[stack.Slot].name + ":" + text
		}
		if stack.BagFor != NoGroup {
			text = groupNames[stack.BagFor] + ":" + text
		}
		all = append(all, text)
	}
	return strings.Join(all, " ")
}

func (bearer *bearer) expect(want string) {
	bearer.Helper()
	if got := bearer.has(); got != want {
		bearer.Fatalf("%s\nnot %s", got, want)
	}
}

func TestStacks(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	apples := bearer.add("apple", 2)
	bearer.add("sword", 1)
	bearer.add("sword", 1)
	if again := bearer.add("apple", 3); again != apples {
		t.Fatal("another key")
	}
	bearer.expect("apple*5 sword*1 sword*1") // Swords are not identified, and that they did not join says nothing.
	after, taken, refusal := bearer.Remove(apples, 2)
	if refusal != None || taken.Count != 2 || after.Find(apples).Count != 3 || bearer.Find(apples).Count != 5 {
		t.Fatal(refusal, taken, "or the one before has changed")
	}
	for _, count := range []int64{0, 5, 100} {
		if after, taken, _ := bearer.Remove(apples, count); taken.Count != 5 || after.Find(apples) != nil {
			t.Fatal(count, taken)
		}
	}
	if _, _, refusal := bearer.Remove(999, 1); refusal != Gone {
		t.Fatal(refusal)
	}
}

func TestWearing(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	rings := bearer.add("ring", 3)
	for range 3 {
		if refusal := bearer.wear(rings, NoSlot); refusal != None {
			t.Fatal(refusal)
		}
	}
	// The third took the place of the first.
	bearer.expect("right_ring:ring*1 ring*1 left_ring:ring*1")
	if refusal := bearer.wear(rings, LeftRing); refusal != None {
		t.Fatal(refusal)
	}
	bearer.expect("left_ring:ring*1 ring*2") // From one hand to the other.

	bearer = newBearer(t)
	axe, shield, sword := bearer.add("axe", 1), bearer.add("shield", 1), bearer.add("sword", 1)
	bearer.wear(shield, NoSlot)
	bearer.wear(axe, NoSlot)
	bearer.expect("weapon:axe*1 shield*1 sword*1")
	bearer.wear(shield, NoSlot)
	bearer.wear(sword, NoSlot)
	bearer.expect("axe*1 shield:shield*1 weapon:sword*1")
	bearer.wear(bearer.add("arrow", 40), NoSlot)
	bearer.wear(bearer.add("knife", 3), NoSlot)
	bearer.expect("axe*1 shield:shield*1 weapon:sword*1 ammunition:arrow*40 ranged:knife*3")
	for _, wrong := range []struct {
		key     uint64
		slot    Slot
		refusal Refusal
	}{{axe, Head, CannotWear}, {bearer.add("apple", 1), NoSlot, CannotWear}, {bearer.add("crown", 1), NoSlot, LevelTooLow}, {12345, NoSlot, Gone},
		{axe, 200, CannotWear}} {
		if refusal := bearer.wear(wrong.key, wrong.slot); refusal != wrong.refusal {
			t.Fatal(wrong, refusal)
		}
	}
	bearer = newBearer(t)
	pair, boots, shirt := bearer.add("stockings", 2), bearer.add("boots", 1), bearer.add("shirt", 1)
	for _, one := range []uint64{pair, boots, shirt} {
		if refusal := bearer.wear(one, NoSlot); refusal != None {
			t.Fatal(refusal)
		}
	}
	bearer.expect("stockings*1 feet:boots*1 underclothes:shirt*1 socks:stockings*1")
	if bearer.wear(pair, Feet) != CannotWear || bearer.wear(boots, Socks) != CannotWear || bearer.wear(shirt, Body) != CannotWear {
		t.Fatal("worn where it does not belong")
	}
	if gear := bearer.Gear(); gear != (fight.Gear{}) || bearer.Warmth() != 2 {
		t.Fatalf("%+v, %d degrees", gear, bearer.Warmth())
	}
	for _, fields := range []character.Fields{{fieldBonus: 3.0}, {fieldArtifact: "of walls"}, {"bonus.strength": 5.0}, {"protection.fire": 20.0}, {"bonus.max_health": 5.0}} {
		odd := Bring(bearer.Catalog, &character.Items{List: []character.Item{{Definition: "shirt", Count: 1, Slot: "underclothes", Fields: fields}}}, 0, 10)
		if len(odd.Stacks) != 1 || odd.Stacks[0].Slot != Underclothes || odd.Gear() != (fight.Gear{}) || odd.Load().Limit != bearer.Load().Limit {
			t.Errorf("%v: %+v, carries %d", fields, odd.Gear(), odd.Load().Limit)
		}
	}
	before := bearer.has()
	bearer.Carried = Bring(bearer.Catalog, bearer.Saved(), 0, 10)
	bearer.expect(before)
}

// jewels are a piece of each kind of jewellery that only looks good.
var jewels = map[string]string{"hair_ornament": "comb", "hat_ornament": "feather", "earrings": "drops", "brow_piercing": "brow ring", "nose_piercing": "nose ring",
	"lip_piercing": "lip ring", "belly_piercing": "belly drop", "wrist_jewellery": "bangle", "ankle_jewellery": "chain"}

func TestJewelleryOnlyLooksGood(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	before := bearer.Load().Limit
	for index, kind := range []string{"hair_ornament", "hat_ornament", "earrings", "brow_piercing", "nose_piercing", "lip_piercing", "belly_piercing", "wrist_jewellery", "ankle_jewellery"} {
		slot := Hair + Slot(index)
		key := bearer.add(jewels[kind], 2)
		if refusal := bearer.wear(key, Neck); refusal != CannotWear {
			t.Error(kind, "at the neck:", refusal)
		}
		if refusal := bearer.wear(key, NoSlot); refusal != None {
			t.Fatal(kind, refusal)
		}
		if !slices.ContainsFunc(bearer.Stacks, func(stack Stack) bool { return stack.Slot == slot && stack.Count == 1 }) {
			t.Error(kind, "is not at place", slot)
		}
		fields := character.Fields{fieldBonus: 3.0, "protection.fire": 20.0, "bonus.strength": 5.0, "warmth": 9.0}
		odd := Bring(bearer.Catalog, &character.Items{List: []character.Item{{Definition: jewels[kind], Count: 1, Slot: places[slot].name, Fields: fields}}}, 0, 10)
		if odd.Stacks[0].Slot != slot || odd.Gear() != (fight.Gear{}) || odd.Warmth() != 0 || odd.Load().Limit != before {
			t.Errorf("%s: %+v, %d degrees", kind, odd.Gear(), odd.Warmth())
		}
	}
	has := bearer.has()
	bearer.Carried = Bring(bearer.Catalog, bearer.Saved(), 0, 10)
	bearer.expect(has)
}

func TestTakingOffTwice(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	sword := bearer.add("sword", 1)
	bearer.wear(sword, NoSlot)
	first, again := bearer.off(sword), bearer.off(sword) // Twice does nothing more.
	if first != None || again != None || bearer.off(777) != Gone {
		t.Fatal("cannot take it off")
	}
}

func TestCursesHoldAndAreThenKnown(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	cursed := bearer.Catalog.Item("dull ring", character.Fields{"is_cursed": true})
	bearer.Carried = bearer.Give(&bearer.keys, cursed, 1)
	key := bearer.Stacks[0].Key
	bearer.wear(key, NoSlot)
	if bearer.Stacks[0].View().IsCursed {
		t.Fatal("known too early")
	}
	if refusal := bearer.off(key); refusal != Cursed || !bearer.Stacks[0].View().IsCursed || bearer.Stacks[0].Key != key {
		t.Fatal(refusal, bearer.Stacks[0].View())
	}
	if _, _, refusal := bearer.Remove(key, 0); refusal != Cursed {
		t.Fatal("dropped", refusal)
	}
	if refusal := bearer.wear(key, LeftRing); refusal != Cursed {
		t.Fatal("moved", refusal)
	}
	other := bearer.add("ring", 1)
	if refusal := bearer.wear(other, RightRing); refusal != Cursed {
		t.Fatal("replaced", refusal)
	}
	if refusal := bearer.wear(other, NoSlot); refusal != None || bearer.Find(other).Slot != LeftRing {
		t.Fatal("the other hand is free", refusal)
	}
}

func TestWeight(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t) // 50 kg
	stones := bearer.add("stone", 50)
	if load := bearer.Load(); load.Grams != 50_000 || load.Limit != 50_000 || load.Slowness() != 0 {
		t.Fatalf("%+v", load)
	}
	bearer.add("stone", 1)
	if load := bearer.Load(); load.Slowness() != 1 {
		t.Fatalf("%+v", load)
	}
	bearer.add("stone", 49)
	if load := bearer.Load(); load.Slowness() != SlowSteps {
		t.Fatalf("%+v", load)
	}
	take := func(definition string) Refusal {
		_, refusal := bearer.Take(&bearer.keys, bearer.Catalog.Item(definition, nil), 1)
		return refusal
	}
	if take("apple") != TooHeavy || take("key") != None || take("token") != None {
		t.Fatal("the limit does not hold, or holds for what weighs nothing")
	}
	if after, refusal := bearer.Take(&bearer.keys, bearer.Catalog.Money(), 1_000_000); refusal != None || after.Money != 1_000_000 {
		t.Fatal("no room for money", refusal)
	}
	// A reward goes in, and slower than half is nobody.
	bearer.Carried = bearer.Give(&bearer.keys, bearer.Catalog.Item("stone", nil), 500)
	if load := bearer.Load(); load.Slowness() != SlowSteps {
		t.Fatalf("%+v", load)
	}
	// A bag helps even now, and strength does.
	bearer.Carried = bearer.Give(&bearer.keys, bearer.Catalog.Item("sack", nil), 2)
	sacks := bearer.Stacks[len(bearer.Stacks)-1].Key
	bag := func(key uint64, group Group) Refusal {
		after, refusal := bearer.UseBag(&bearer.keys, key, group)
		bearer.Carried = after
		return refusal
	}
	if refusal := bag(sacks, Materials); refusal != None {
		t.Fatal(refusal)
	}
	bearer.expect("stone*600 sack*1 materials:sack*1")
	load := bearer.Load()
	if group := load.Groups[Materials]; group.Grams != 601_000 || group.WithBags != 300_500 || load.Grams != 301_500 {
		t.Fatalf("%+v", load)
	}
	if bag(sacks, Materials) != NoBagSlot || bag(sacks, Keys) != NoBagSlot || bag(stones, Materials) != NotForGroup || bag(sacks, 77) != NotForGroup || bag(5555, Food) != Gone {
		t.Fatal("a wrong bag slot")
	}
	bearer.Carried = bearer.Give(&bearer.keys, bearer.Catalog.Item("quiver", nil), 1)
	quiver := bearer.Stacks[len(bearer.Stacks)-1].Key
	if bag(quiver, Food) != NotForGroup || bag(quiver, Weapons) != None {
		t.Fatal("the quiver")
	}
	// Taking the bag off is always allowed.
	if refusal := bearer.off(bearer.Stacks[2].Key); refusal != None {
		t.Fatal(refusal)
	}
	bearer.expect("stone*600 sack*2 weapons:quiver*1")
	bearer.Carried = bearer.Give(&bearer.keys, bearer.Catalog.Item("strong ring", nil), 1)
	bearer.wear(bearer.Stacks[len(bearer.Stacks)-1].Key, NoSlot)
	if load := bearer.Load(); load.Limit != 60_000 {
		t.Fatalf("%+v", load)
	}
}

func TestMostStacks(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	light := bearer.Catalog.Item("dull ring", nil)
	for range MostStacks {
		bearer.Carried = bearer.Give(&bearer.keys, light, 1)
	}
	if _, refusal := bearer.Take(&bearer.keys, light, 1); refusal != TooManyItems {
		t.Fatal(refusal)
	}
	after, left, refusal := bearer.TakeAll(&bearer.keys, []Stack{{Key: 1, Item: light, Count: 1}, {Key: 2, Item: bearer.Catalog.Money(), Count: 9}})
	if refusal != None || after.Money != 9 || len(left) != 1 || len(after.Stacks) != MostStacks {
		t.Fatal(refusal, left)
	}
	// Whoever has more, for example from Classic, can still wear and drop.
	bearer.Carried = bearer.Give(&bearer.keys, light, 1)
	if refusal := bearer.wear(bearer.Stacks[7].Key, NoSlot); refusal != None {
		t.Fatal(refusal)
	}
}

func TestTakingAll(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	item := func(name string) *Item { return bearer.Catalog.Item(name, nil) }
	pile := []Stack{{Key: 1, Item: item("stone"), Count: 150}, {Key: 2, Item: item("sword"), Count: 1}, {Key: 3, Item: item("key"), Count: 1}, {Key: 4, Item: bearer.Catalog.Money(), Count: 12345}}
	after, left, refusal := bearer.TakeAll(&bearer.keys, pile)
	bearer.Carried = after
	bearer.expect("stone*100 key*1")
	if refusal != None || after.Money != 12345 || len(left) != 2 || left[0].Key != 1 || left[0].Count != 50 || left[1].Key != 2 {
		t.Fatal(refusal, left)
	}
	if _, left, refusal := bearer.TakeAll(&bearer.keys, left); refusal != TooHeavy || len(left) != 2 {
		t.Fatal(refusal, left)
	}
	if _, _, refusal := bearer.TakeAll(&bearer.keys, nil); refusal != None {
		t.Fatal("nothing is all of an empty chest:", refusal)
	}
}

func TestUsing(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	use := func(key uint64) (string, Refusal) {
		after, used, refusal := bearer.Use(&bearer.keys, key, 1)
		bearer.Carried = after
		return used.Text, refusal
	}
	apples := bearer.add("apple", 2)
	bearer.add("lamp", 2)
	use(apples)
	bearer.expect("apple*1 lamp*2")
	if text, refusal := use(bearer.add("book", 1)); text != "Once." || refusal != None {
		t.Fatal(text, refusal)
	}
	if potion, book := bearer.Find(bearer.add("potion", 1)), bearer.Find(bearer.add("book", 1)); potion.HasUse(false) || !book.HasUse(false) || book.HasUse(true) {
		t.Fatal("a potion without a spell has no use, and a book has one")
	}
	for _, name := range []string{"empty book", "potion", "stone"} {
		if _, refusal := use(bearer.add(name, 1)); refusal != CannotUse {
			t.Fatal(name, refusal)
		}
	}
	bearer = newBearer(t)
	lamps := bearer.add("lamp", 2)
	use(lamps)
	bearer.expect("lamp*1 light:lamp*1")
	lit := bearer.Stacks[1].Key
	if !bearer.Stacks[1].View().IsLit {
		t.Fatal("not lit")
	}
	bearer.Carried = bearer.BurnFor(&bearer.keys, 10)
	use(lit)
	bearer.expect("lamp*1 lamp*1") // The other has more fuel.
	if fuel := bearer.Find(lit).fuel; fuel != 40 {
		t.Fatal(fuel)
	}
	oil := bearer.add("oil", 2)
	refill := func(oil, lamp uint64) Refusal {
		after, refusal := bearer.Refill(&bearer.keys, oil, lamp)
		bearer.Carried = after
		return refusal
	}
	if refill(oil, lit) != None || bearer.Find(lit).fuel != 100 || refill(oil, lit) != CannotUse || refill(lit, oil) != CannotUse || refill(oil, 99) != Gone {
		t.Fatal("refilling is wrong", bearer.has())
	}
	use(lit)
	for range 10 {
		bearer.Carried = bearer.BurnFor(&bearer.keys, 10)
	}
	bearer.expect("lamp*1 stone*1 oil*1")
	if same := bearer.BurnFor(&bearer.keys, 10); same != bearer.Carried {
		t.Fatal("something changed though nothing burns")
	}
}

func TestUnidentifiedItemsGiveNothingAway(t *testing.T) {
	t.Parallel()
	catalog := testCatalog(t)
	view := func(item *Item) (View, Details) {
		stack := Stack{Item: item, Count: 1}
		return stack.View(), item.Details()
	}
	for plain, secrets := range map[string][]*Item{
		"dull ring": {catalog.Item("ruling ring", nil), catalog.Item("dull ring", character.Fields{"is_cursed": true, "enchantment": json.Number("3"), "name": "secret"})},
		"sword": {catalog.Item("sword", character.Fields{"artifact": "of flames"}), catalog.Item("sword", character.Fields{"quality_percent": json.Number("20")}),
			catalog.Item("sword", character.Fields{"is_damned": true, "weight_kg": json.Number("9")})},
	} {
		wantView, wantDetails := view(catalog.Item(plain, nil))
		for index, secret := range secrets {
			if gotView, gotDetails := view(secret); gotView != wantView || !reflect.DeepEqual(gotDetails, wantDetails) {
				t.Errorf("%s %d: %+v %+v", plain, index, gotView, gotDetails)
			}
			if secret.Grams() != catalog.Item(plain, nil).Grams() {
				t.Error("its weight says something")
			}
		}
		if wantView.IsIdentified || wantView.Quality != 0 || len(wantDetails.Facts) != 0 || wantDetails.Description != "" {
			t.Errorf("%+v %+v", wantView, wantDetails)
		}
	}
	now, details := view(catalog.Item("sword", character.Fields{"artifact": "of flames"}).Identified())
	if now.Name != "weapon of flames" || now.Plural != "weapons of flames" || now.Quality != 90 || !now.IsMagical || details.Copper != 150 || details.Description != "Old." ||
		!reflect.DeepEqual(details.Facts, []Fact{{Name: "weapon.damage", Number: 10_000}, {Name: "attack.fire", Number: 20_000}}) {
		t.Fatalf("%+v %+v", now, details)
	}
}

func TestSavingKeepsEverything(t *testing.T) {
	t.Parallel()
	saved := &character.Items{List: []character.Item{
		{Definition: "sword", Count: 1, Slot: "weapon", QuickSlot: 3, Fields: character.Fields{"artifact": "of flames", "quality_percent": json.Number("71"), "is_identified": true}},
		{Definition: "not in the world", Count: 4, Slot: "head", QuickSlot: 9, Fields: character.Fields{"whatever": json.Number("1.5"), "text": "x"}},
		{Definition: "sword", Count: 1, Fields: character.Fields{"artifact": "gone from the world"}},
		{Definition: "quiver", Count: 1, Slot: "bag:weapons"},
		{Definition: "arrow", Count: 30, Slot: "ammunition"},
	}}
	catalog := testCatalog(t)
	bearer := &bearer{TB: t, Carried: Bring(catalog, saved, 5, 10)}
	bearer.Number(&bearer.keys)
	if bearer.Unusable() != 2 {
		t.Fatal(bearer.Unusable())
	}
	for _, index := range []int{1, 2} {
		stack := &bearer.Stacks[index]
		if view := stack.View(); view.Name != "unknown item" || !view.IsUnusable || !view.CannotBeDropped || view.Grams != 0 || view.Count != stack.Count || view.Group != Materials {
			t.Fatalf("%+v", view)
		}
		if _, _, refusal := bearer.Use(&bearer.keys, stack.Key, 1); refusal != CannotUse || bearer.wear(stack.Key, NoSlot) != CannotWear || !stack.CannotDrop() || !stack.StaysWithOwner() {
			t.Fatal("it can be used")
		}
	}
	now := bearer.Saved()
	saved.List[1].Slot = "" // Nobody can wear it.
	if !reflect.DeepEqual(now, saved) {
		t.Fatalf("%+v\nnot %+v", now, saved)
	}
	// Two in one slot, or in one where it does not fit, come off.
	wrong := Bring(catalog, &character.Items{List: []character.Item{{Definition: "helmet", Count: 1, Slot: "head"}, {Definition: "helmet", Count: 1, Slot: "head"},
		{Definition: "helmet", Count: 1, Slot: "body"}, {Definition: "axe", Count: 1, Slot: "weapon"}, {Definition: "shield", Count: 1, Slot: "shield"},
		{Definition: "sack", Count: 2, Slot: "bag:food"}, {Definition: "stone", Count: 1, Slot: "bag:food"}, {Definition: "ring", Count: 1, Slot: "somewhere"}}}, 0, 10)
	worn := 0
	for index := range wrong.Stacks {
		if wrong.Stacks[index].isApart() {
			worn++
		}
	}
	if worn != 2 || len(wrong.Stacks) != 8 {
		t.Fatal(worn, wrong.Stacks)
	}
}

func TestStarting(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	bearer.Carried = Starting(bearer.Carried, &bearer.keys, bearer.Catalog.Roll("start", 1, rand.New(rand.NewPCG(1, 1))))
	if bearer.Money != 10_000 {
		t.Fatal(bearer.Money)
	}
	bearer.expect("head:helmet*1 crown*1 weapon:sword*1 lamp*1 nose ring*1")
	if !bearer.Stacks[2].View().IsIdentified {
		t.Fatal("nobody knows what they brought from home")
	}
}

func TestTreasure(t *testing.T) {
	t.Parallel()
	catalog, random := testCatalog(t), rand.New(rand.NewPCG(3, 4))
	seen := make(map[string]int)
	for range 2000 {
		for _, found := range catalog.Roll("all", 20, random) {
			switch {
			case found.Trap != "":
				seen["trap "+found.Trap]++
				continue
			case found.Count < 1:
				t.Fatal(found)
			case found.Item.IsMoney():
				if found.Count != 10_000 && (found.Count < 891 || found.Count > 1320) {
					t.Fatal("wealth is", found.Count)
				}
			}
			seen[found.Item.definition]++
			if id, isArtifact := found.Item.fields[fieldArtifact].(string); isArtifact {
				seen[id]++
			}
			if found.Item.definition == "apple" && found.Count > 5 {
				t.Fatal(found.Count)
			}
			if helmet := found.Item; helmet.definition == "helmet" {
				if quality := helmet.quality; quality < 50 || quality > 60 {
					t.Fatal("quality", quality)
				}
				if bonus := helmet.Kind.fields.number(fieldBonus); bonus < 0 != helmet.isCursed || bonus > 5 {
					t.Fatal(bonus, helmet.isCursed)
				} else if bonus < 0 {
					seen["worse"]++
				} else if bonus > 0 {
					seen["better"]++
				}
			}
		}
	}
	if seen["of flames"] != 2000 || seen["of kings"] != 0 || seen["potion"] != 0 || seen["trap needle"] != 2000 || seen["axe"] != 0 || seen["book"] != 2000 || seen["stone"] != 2000 ||
		seen["worse"] < 50 || seen["better"] < 300 || seen["a disease"] != 0 {
		t.Fatal(seen)
	}
	for range 200 {
		for _, found := range catalog.Roll("wash", 90, random) {
			kind := found.Item.Kind
			if gives := (fight.Gear{}); kind.isCursed || kind.isMagical || kind.fields[fieldBonus] != nil || found.Item.fields[fieldArtifact] != nil {
				t.Fatalf("%s: %+v", found.Item.definition, found.Item.fields)
			} else if kind.addTo(&gives, false); gives != (fight.Gear{}) {
				t.Fatalf("%+v", gives)
			}
			if kind.slot == Socks && kind.quality != 50 {
				t.Fatal("quality", kind.quality)
			}
		}
	}
	counts := make(map[int]int)
	for range 1000 {
		counts[len(catalog.Roll("one", 1, random))]++
		if found := catalog.Roll("one", 1, random); len(found) > 0 && found[0].Item.definition != "stone" {
			t.Fatal("too early for it")
		}
	}
	if counts[0] < 300 || counts[1] < 300 || len(counts) != 2 {
		t.Fatal(counts)
	}
	if found := catalog.Roll("loop", 1, random); len(found) != mostDeep+1 {
		t.Fatal(len(found))
	}
	if catalog.Roll("not there", 1, random) != nil {
		t.Fatal("something came of nothing")
	}
	one, two := catalog.Roll("all", 9, rand.New(rand.NewPCG(8, 8))), catalog.Roll("all", 9, rand.New(rand.NewPCG(8, 8)))
	if !reflect.DeepEqual(one, two) {
		t.Fatal("the same chance gives something else")
	}
}

func TestWrongDefinitions(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		definitions map[string]Definition
		lists       map[string]*List
	}{
		"long name":               {definitions: map[string]Definition{"a": {All: Fields{"group": "food", "name": strings.Repeat("a", MostNameBytes+1)}}}},
		"long picture of a spell": {definitions: map[string]Definition{"a": {All: Fields{"kind": "spell", "image": strings.Repeat("a", MostNameBytes+1)}}}},
		"a warm nose ring":        {definitions: map[string]Definition{"a": {All: Fields{"group": "jewellery", "kind": "nose_piercing", "warmth": 1.0}}}},
		"earrings against fire":   {definitions: map[string]Definition{"a": {All: Fields{"group": "jewellery", "kind": "earrings", "protection.fire": 5.0}}}},
		"a strong bangle":         {definitions: map[string]Definition{"a": {All: Fields{"group": "jewellery", "kind": "wrist_jewellery", "bonus.strength": 1.0}}}},
		"socks as armour":         {definitions: map[string]Definition{"a": {All: Fields{"group": "clothing", "kind": "socks", "bonus.armor_class": 1.0}}}},
		"socks with a bonus":      {definitions: map[string]Definition{"a": {All: Fields{"group": "clothing", "kind": "socks", fieldBonus: 1.0}}}},
		"a shirt against fire":    {definitions: map[string]Definition{"a": {All: Fields{"group": "clothing", "kind": "underclothes", "protection.fire": 5.0}}}},
		"a strong shirt":          {definitions: map[string]Definition{"a": {All: Fields{"group": "clothing", "kind": "underclothes", "bonus.strength": 1.0}}}},
		"no list":                 {lists: map[string]*List{"a": {Entries: []Entry{{List: "b"}}}}},
		"weight":                  {lists: map[string]*List{"a": {Entries: []Entry{{Then: []Entry{{Weight: percent(-1)}}}}}}},
	} {
		if _, err := NewCatalog(test.definitions, test.lists, nil); err == nil {
			t.Error(name, "is accepted")
		}
	}
}

func TestParts(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("äöü ", 3000)
	parts := Parts(text)
	for _, part := range parts {
		if len(part) > MostTextBytes || !strings.HasPrefix(part+"äöü ", part) || strings.ContainsRune(part, '�') {
			t.Fatal(len(part))
		}
	}
	if strings.Join(parts, "") != text || len(parts) != 6 || len(Parts("")) != 1 {
		t.Fatal(len(parts))
	}
}

// Whatever happens to it, nothing is doubled or lost, and nobody changes one
// that somebody else still has.
func TestNothingIsLost(t *testing.T) {
	t.Parallel()
	names := []string{"stone", "apple", "sword", "axe", "arrow", "knife", "shield", "helmet", "ring", "dull ring", "sack", "quiver", "key"}
	for seed := range uint64(50) {
		random, bearer := rand.New(rand.NewPCG(seed, 5)), newBearer(t)
		want := make(map[string]int64)
		for range 400 {
			before, text := bearer.Carried, bearer.has()
			key, slot := uint64(0), Slot(random.IntN(int(slotCount)))
			if len(before.Stacks) > 0 {
				key = before.Stacks[random.IntN(len(before.Stacks))].Key
			}
			if random.IntN(2) == 0 {
				slot = NoSlot
			}
			switch random.IntN(6) {
			case 0, 1:
				name, count := names[random.IntN(len(names))], 1+random.Int64N(4)
				after, refusal := bearer.Take(&bearer.keys, bearer.Catalog.Item(name, nil), count)
				if bearer.Carried = after; refusal == None {
					want[name] += count
				}
			case 2:
				after, taken, refusal := bearer.Remove(key, random.Int64N(4))
				if bearer.Carried = after; refusal == None {
					want[taken.definition] -= taken.Count
				}
			case 3:
				bearer.wear(key, slot)
			case 4:
				bearer.off(key)
			case 5:
				bearer.Carried, _ = bearer.UseBag(&bearer.keys, key, Group(random.IntN(int(groupCount))))
			}
			after := bearer.Carried
			if bearer.Carried = before; bearer.has() != text {
				t.Fatal("changed what was there before")
			}
			bearer.Carried = after
			have, places, seen := make(map[string]int64), make(map[any]bool), make(map[uint64]bool)
			for _, stack := range after.Stacks {
				have[stack.definition] += stack.Count
				if stack.Count < 1 || seen[stack.Key] {
					t.Fatal("an empty stack, or a key twice:", bearer.has())
				}
				seen[stack.Key] = true
				for _, place := range []any{stack.Slot, stack.BagFor} {
					if place != NoSlot && place != NoGroup && place != Talisman {
						if places[place] {
							t.Fatal("two in one place:", bearer.has())
						}
						places[place] = true
					}
				}
			}
			for _, name := range names {
				if have[name] != want[name] {
					t.Fatal(name, have[name], want[name], bearer.has())
				}
			}
			again := Bring(bearer.Catalog, after.Saved(), 0, 10)
			for index := range again.Stacks {
				again.Stacks[index].Key = after.Stacks[index].Key
			}
			if len(after.Stacks) > 0 && !reflect.DeepEqual(again.Stacks, after.Stacks) {
				t.Fatal("saving changes it:", bearer.has())
			}
		}
	}
}

func TestLongNamesAreCut(t *testing.T) {
	t.Parallel()
	bearer := newBearer(t)
	long := strings.Repeat("ä", 100)
	stack := Stack{Item: bearer.Catalog.Item("apple", character.Fields{"name": long, "given_name": long, "plural_name": long + "s", "image": long, "is_identified": true}), Count: 2}
	view := stack.View()
	for _, name := range []string{view.Name, view.Plural, view.GivenName, view.Image} {
		if len(name) > MostNameBytes || !utf8.ValidString(name) {
			t.Fatal(name)
		}
	}
	if len(view.Name) != MostNameBytes {
		t.Fatal(view.Name)
	}
}

func TestCursedFoodHurts(t *testing.T) {
	bearer := newBearer(t)
	apple, cursed := bearer.Catalog.Item("apple", nil).meal(), bearer.Catalog.Item("apple", character.Fields{"is_cursed": true}).meal()
	if apple.Health <= 0 || cursed.Health != -apple.Health || cursed.Mana != -apple.Mana {
		t.Error(apple, cursed)
	}
}
