package trade

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/story"
)

func testBook(t *testing.T) *story.Book {
	t.Helper()
	definitions := make(map[string]items.Definition)
	add := func(id string, all items.Fields) { definitions[id] = items.Definition{All: all, Own: all} }
	add("sword", items.Fields{"kind": "weapon", "group": "weapons", "name": "sword", "price": 100.0, "is_identified": true})
	add("apple", items.Fields{"kind": "food", "group": "food", "name": "apple", "price": 3.0, "is_identified": true, "weight_kg": 0.1})
	add("bad", items.Fields{"kind": "food", "group": "food", "name": "bad", "price": 3.0, "is_cursed": true})
	add("wand", items.Fields{"kind": "misc", "group": "magic", "name": "wand", "price": 3.0, "is_magical": true, "is_identified": true})
	add("ring", items.Fields{"kind": "misc", "group": "jewellery", "name": "ring", "price": 3.0, "is_identified": true, "cannot_be_dropped": true})
	add("free", items.Fields{"kind": "food", "group": "food", "name": "free"})
	add("token", items.Fields{"kind": "misc", "group": "materials", "name": "token", "is_quest_item": true})
	add("coin", items.Fields{"kind": "money", "name": "coin", "price": 1.0})
	add("bolt", items.Fields{"kind": "spell", "name": "bolt"})
	catalog, err := items.NewCatalog(definitions, map[string]*items.List{
		"all": {Entries: []items.Entry{{Item: "apple"}, {Item: "bad"}, {Item: "free"}, {Item: "coin"}, {Item: "sword"}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &story.Book{Catalog: catalog}
}

func TestWrongTrades(t *testing.T) {
	t.Parallel()
	for name, fields := range map[string]string{
		"no fields":        ``,
		"no thing":         `"offers": [{"id": "a", "price": 1}]`,
		"two things":       `"offers": [{"id": "a", "item": "sword", "spell": "bolt"}]`,
		"no name":          `"offers": [{"item": "sword"}]`,
		"twice":            `"offers": [{"id": "a", "item": "sword"}, {"id": "a", "item": "sword"}]`,
		"no item":          `"offers": [{"id": "a", "item": "axe"}]`,
		"no spell":         `"offers": [{"id": "a", "spell": "sword"}]`,
		"money":            `"offers": [{"id": "a", "item": "coin"}]`,
		"quest item":       `"offers": [{"id": "a", "item": "token"}]`,
		"negative price":   `"offers": [{"id": "a", "item": "sword", "price": -1}]`,
		"high price":       `"offers": [{"id": "a", "item": "sword", "price": 1000000000000}]`,
		"negative stock":   `"offers": [{"id": "a", "item": "sword", "stock": -1}]`,
		"half a range":     `"random_offers": [{"list": "all", "stock_least": 2}]`,
		"wrong range":      `"random_offers": [{"list": "all", "stock_least": 2, "stock_most": 1}]`,
		"no list":          `"random_offers": [{"list": "none"}]`,
		"no quest":         `"offers": [{"id": "a", "item": "sword", "if": [{"check": "quest_completed", "quest": "none"}]}]`,
		"no cost":          `"offers": [{"id": "a", "item": "sword", "costs": [{"item": "apple"}]}]`,
		"money as cost":    `"offers": [{"id": "a", "item": "sword", "costs": [{"item": "coin", "count": 1}]}]`,
		"magical cost":     `"offers": [{"id": "a", "item": "sword", "costs": [{"item": "wand", "count": 1}]}]`,
		"cursed cost":      `"offers": [{"id": "a", "item": "sword", "costs": [{"item": "bad", "count": 1}]}]`,
		"cost that stays":  `"offers": [{"id": "a", "item": "sword", "costs": [{"item": "ring", "count": 1}]}]`,
		"feeds too much":   `"offers": [{"id": "a", "service": {"kind": "feed", "name": "food", "feeds_up_to": 9000000000000000}}]`,
		"feeds nothing":    `"offers": [{"id": "a", "service": {"kind": "feed", "name": "food", "feeds_up_to": -1}}]`,
		"too many offers":  `"offers": [` + strings.Repeat(`{}, `, 1000) + `{}]`,
		"negative percent": `"buys": {"percent": -1}`,
		"high percent":     `"buys": {"percent": 101}`,
		"no group":         `"buys": {"percent": 1, "groups": ["things"]}`,
		"buys no item":     `"buys_items": [{"item": "axe", "price": 1}]`,
		"free below 0":     `"offers": [{"id": "a", "item": "sword", "free_up_to_player_level": -1}]`,
		"gives nothing":    `"offers": [{"id": "a", "item": "sword", "gives": 0}]`,
		"gives less":       `"offers": [{"id": "a", "item": "sword", "gives": -1}]`,
		"gives too many":   `"offers": [{"id": "a", "item": "sword", "gives": 1000000001}]`,
		"gives spells":     `"offers": [{"id": "a", "spell": "bolt", "gives": 2}]`,
		"pierces nothing":  `"offers": [{"id": "a", "service": {"kind": "pierce", "name": "ouch"}}]`,
		"pierces a hand":   `"offers": [{"id": "a", "service": {"kind": "pierce", "name": "ouch", "place": "hands"}}]`,
		"pierces no place": `"offers": [{"id": "a", "service": {"kind": "pierce", "name": "ouch", "place": "tail"}}]`,
		"feeds a nose":     `"offers": [{"id": "a", "service": {"kind": "feed", "name": "ouch", "place": "nose"}}]`,
		"washes nothing":   `"offers": [{"id": "a", "service": {"kind": "wash", "name": "wash"}}]`,
		"washing for item": `"offers": [{"id": "a", "service": {"kind": "wash", "name": "wash", "items": "one"}, "costs": [{"item": "apple", "count": 1}]}]`,
		"negative refill":  `"refills_every_seconds": -1`,
	} {
		text := `{"fields": {` + fields + `}}`
		if fields == "" {
			text = `{}`
		}
		trade, err := Read([]byte(text))
		if err == nil {
			err = trade.Prepare(testBook(t))
		}
		if err == nil {
			t.Error(name, "is accepted")
		} else if name == "too many offers" && !strings.Contains(err.Error(), "out of range") {
			t.Error(err)
		}
	}
}

func TestStock(t *testing.T) {
	t.Parallel()
	trade, err := Read([]byte(`{"fields": {"offers": [{"id": "a", "item": "sword", "price": 100, "stock": 2}, {"id": "b", "service": {"kind": "new", "name": "b"}, "price": 5, "price_per_player_level": 2, "free_up_to_player_level": 4}],
		"random_offers": [{"id": "r", "list": "all", "level": 1, "times": 3, "is_what_was_made": true}, {"id": "s", "list": "all", "level": 1, "times": 1, "stock_least": 4, "stock_most": 6}, {"id": "u", "list": "all", "times": 1}],
		"refills_every_seconds": 10, "buys": {"groups": ["food"], "percent": 20}, "buys_items": [{"item": "sword", "price": 3}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	book, random := testBook(t), rand.New(rand.NewPCG(1, 2))
	if err := trade.Prepare(book); err != nil {
		t.Fatal(err)
	}
	stock := trade.NewStock(book.Catalog, random)
	names := func() string {
		var all []string
		for _, good := range stock.Goods {
			if good.Item != nil {
				all = append(all, good.Item.Definition())
			}
		}
		return strings.Join(all, " ")
	}
	// The cursed one, the one without a price and the money are thrown away, and
	// what is equal is put together.
	if got := names(); got != "sword apple sword apple sword" {
		t.Fatal(got)
	}
	sword, apple := stock.Goods[0], stock.Goods[2]
	if apple.Left < 7 || apple.Left > 9 || !apple.IsLimited || stock.Goods[4].IsLimited || apple.Price(1) != 3000 {
		t.Fatalf("%+v", apple)
	}
	if price := stock.Goods[1].Price(4); price != 0 {
		t.Error("not free:", price)
	}
	if price := stock.Goods[1].Price(5); price != 15000 {
		t.Error(price)
	}
	version := stock.Version
	stock.Take(sword, 2)
	if sword.IsThere() || stock.Version == version {
		t.Fatalf("%+v", sword)
	}
	stock.Refill(book.Catalog, random)
	if stock.Goods[0] != sword || sword.Left != 2 || stock.Goods[2] == apple || trade.fixed[0].Left != 0 {
		t.Fatal("what is always there stays the same, and the rest is new")
	}
	bid := func(definition string, more map[string]any) int64 {
		return trade.Bid(&items.Stack{Item: book.Catalog.Item(definition, more), Count: 1})
	}
	for name, got := range map[string][2]int64{"apple": {bid("apple", nil), 600}, "sword": {bid("sword", nil), 3000}, "cursed": {bid("sword", map[string]any{"is_cursed": true}), 0},
		"token": {bid("token", nil), 0}, "bad": {bid("bad", map[string]any{"is_identified": true}), 0}} {
		if got[0] != got[1] {
			t.Error(name, got)
		}
	}
	worn := &items.Stack{Item: book.Catalog.Item("sword", nil), Count: 1, Slot: items.Weapon}
	if trade.Bid(worn) != 0 {
		t.Error("what is worn")
	}
}

func TestAFullBag(t *testing.T) {
	t.Parallel()
	book, keys := testBook(t), &items.NewKeys{}
	carried := items.Bring(book.Catalog, nil, 0, 100).WithMoney(1000)
	for number := range items.MostStacks {
		carried = carried.Give(keys, book.Catalog.Item("apple", map[string]any{"name": fmt.Sprint("apple ", number)}), 1)
	}
	good := &Good{Item: book.Catalog.Item("sword", nil), Gives: 1}
	if after, refusal := good.Buy(carried, keys, 1000, 1); refusal != items.TooManyItems || after != carried {
		t.Fatal(refusal)
	}
	// One that joins a stack still fits.
	good.Item = carried.Stacks[0].Item
	if after, refusal := good.Buy(carried, keys, 1000, 2); refusal != items.None || after.Stacks[0].Count != 3 || after.Money != 998 {
		t.Fatal(refusal)
	}
}

// What is too much to count is neither paid nor received in part.
func TestTooMuch(t *testing.T) {
	t.Parallel()
	book, keys := testBook(t), &items.NewKeys{}
	carried := items.Bring(book.Catalog, nil, 0, 100)
	carried = carried.WithMoney(items.MostMoney-1).Give(keys, book.Catalog.Item("apple", nil), 5)
	good := &Good{Item: book.Catalog.Item("apple", nil), Gives: 1}
	if after, refusal := good.Buy(carried, keys, items.MostPrice, 65535); refusal != items.TooLittleMoney || after != carried {
		t.Fatal(refusal)
	}
	if after, refusal := Sell(carried, carried.Stacks[0].Key, 1000, 5); refusal != items.TooManyItems || after != carried {
		t.Fatal(refusal)
	}
	if after, refusal := Sell(carried, carried.Stacks[0].Key, 1000, 1); refusal != items.None || after.Money != items.MostMoney || after.Stacks[0].Count != 4 {
		t.Fatal(refusal)
	}
}
