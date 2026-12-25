package items

import (
	"math"
	"testing"
)

func TestWorth(t *testing.T) {
	t.Parallel()
	definitions := map[string]Definition{}
	for id, own := range map[string]Fields{
		"sword":       {"kind": "weapon", "price": 100, "level": 7},
		"potion":      {"kind": "potion", "price": 79, "level": 15},
		"scroll":      {"kind": "scroll", "price": 27, "level": 20},
		"wand":        {"kind": "wand", "price": 10, "level": 3, "casts.charges": 5},
		"empty wand":  {"kind": "wand", "price": 10, "level": 3},
		"spell book":  {"kind": "spell_book", "price": 20, "level": 9, "casts.spell": "bolt"},
		"strange":     {"kind": "spell_book", "price": 20, "casts.spell": "not there"},
		"priceless":   {"kind": "potion", "price": 1 << 40, "level": 1000},
		"cheap oil":   {"kind": "potion", "name": "bottle", "price": 40, "level": 3, "is_identified": false},
		"dear oil":    {"kind": "potion", "name": "bottle", "price": 2800, "is_identified": false},
		"other image": {"kind": "potion", "name": "bottle", "image": "red", "price": 60, "is_identified": false},
	} {
		all := Fields{"group": "magic", "is_identified": true, "name": id}
		for name, value := range own {
			if number, isNumber := value.(int); isNumber {
				value = float64(number)
			}
			all[name] = value
		}
		definitions[id] = Definition{All: all, Own: all}
	}
	bolt := Fields{"kind": "spell", "name": "bolt", "requires.level": 4.0, "price": 500.0, "spell.mana": 5.0}
	definitions["bolt"] = Definition{All: bolt, Own: bolt}
	catalog, err := NewCatalog(definitions, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int64{"sword": 100, "potion": 1264, "scroll": 567, "wand": 160, "empty wand": 10, "spell book": 600, "strange": 20,
		"priceless": mostWorth, "cheap oil": 40, "dear oil": 40, "other image": 60} {
		item := catalog.Item(id, nil)
		if got := item.Worth(); got != want {
			t.Errorf("%s: %d instead of %d", id, got, want)
		}
		if got := item.Details().Copper; got != want {
			t.Errorf("%s says %d", id, got)
		}
	}
	for id, want := range map[string]int64{"cheap oil": 160, "dear oil": 2800} {
		if got := catalog.Item(id, nil).Identified().Worth(); got != want {
			t.Errorf("%s: %d", id, got)
		}
	}
	// The curse is only known of what is identified.
	for _, name := range []string{fieldCursed, fieldDamned} {
		if got := catalog.Item("sword", map[string]any{name: true}).Worth(); got != 0 {
			t.Error(got)
		}
		if got := catalog.Item("dear oil", map[string]any{name: true}).Worth(); got != 40 {
			t.Error(got)
		}
	}
	if catalog.Spell("bolt").Level != 4 || catalog.Spell("sword") != nil || catalog.Knows("bolt") {
		t.Error("a spell is no item")
	}
}

func TestPrices(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ price, count, pays, gets int64 }{
		{0, 5, 0, 0}, {5, 0, 0, 0}, {1, 1, 1, 0}, {999, 1, 1, 0}, {1000, 1, 1, 1}, {1001, 1, 2, 1}, {600, 2, 2, 1}, {200, 5, 1, 1}, {333, 3, 1, 0},
		{MostPrice, 1, 281474976711, 281474976710},
		{MostPrice, math.MaxUint16, MostMoney + 1, MostMoney + 1},
		{MostPrice, 1000, 281474976710655, 281474976710655},
		{MostPrice, MostCount, MostMoney + 1, MostMoney + 1},
		{math.MaxInt64, math.MaxInt64, MostMoney + 1, MostMoney + 1},
	} {
		if pays, gets := ToPay(test.price, test.count), ToGet(test.price, test.count); pays != test.pays || gets != test.gets {
			t.Errorf("%d times %d: pays %d and gets %d", test.price, test.count, pays, gets)
		}
	}
	// Nobody gains by splitting, whatever the parts.
	for price := int64(0); price < 2500; price += 7 {
		for count := int64(1); count < 12; count++ {
			paid, got := int64(0), int64(0)
			for range count {
				paid, got = paid+ToPay(price, 1), got+ToGet(price, 1)
			}
			if paid < ToPay(price, count) || got > ToGet(price, count) || ToGet(price, count) > ToPay(price, count) {
				t.Fatal(price, count)
			}
		}
	}
}
