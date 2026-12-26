package game

import (
	"context"
	"sync"
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/world"
)

var loadDyes = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/dyes.twpack")
})

// dyed counts what was dyed and washed.
type dyed struct{ dyed, washed int64 }

func newDyer(t testing.TB) (*Game, *dyed) {
	t.Helper()
	places, err := loadDyes()
	if err != nil {
		t.Fatal(err)
	}
	counted := &dyed{}
	return New(Options{World: places, Seed: [2]uint64{1, 2}, Dyed: func(isWashed bool, count int64) {
		if isWashed {
			counted.washed += count
		} else {
			counted.dyed += count
		}
	}}), counted
}

func wornOf(speaker *speaker, name string, isWorn bool) ItemState {
	speaker.Helper()
	for _, item := range speaker.carried {
		if item.Name == name && (item.Worn != items.NoSlot) == isWorn {
			return item
		}
	}
	speaker.Fatal("has no", name)
	return ItemState{}
}

func (speaker *speaker) dye(pot, item ItemState, number int64) items.Refusal {
	speaker.Helper()
	return speaker.ask(Request{Act: Dye, Pot: pot.ID, Item: item.ID, Colour: number, Count: item.Count})
}

const dyedBlack = items.ColourIsSet

func TestDyeingAnItem(t *testing.T) {
	t.Parallel()
	game, counted := newDyer(t)
	player := customer(t, game, 1, 0, saved.Item{Definition: "cape", Count: 1, Slot: "cloak"}, saved.Item{Definition: "boots", Count: 3},
		saved.Item{Definition: "black_pot", Count: 3}, saved.Item{Definition: "brass_pot", Count: 1}, saved.Item{Definition: "odd_pot", Count: 1})
	black, cape := wornOf(player, "black pot", false), wornOf(player, "cape", true)
	if black.Pot != (items.Pot{Name: "black", Colour: dyedBlack}) || !wornOf(player, "brass pot", false).Pot.IsForMetal || wornOf(player, "odd pot", false).Pot != (items.Pot{}) {
		t.Fatalf("%+v", black.Pot)
	}
	// What it would look like is known before.
	player.must(Request{Act: Examine, Item: cape.ID})
	if look := player.answer.Look; look == nil || len(look.Parts) != 1 || look.Parts[0].Name != "cape" || look.Parts[0].Slot != items.Cloak || look.Parts[0].Numbers[0] != 1 || len(look.Takes) != 1 || look.Takes[0] != items.TakesDye {
		t.Fatalf("%+v", player.answer.Look)
	}
	if player.must(Request{Act: Examine, Item: black.ID}); player.answer.Look != nil {
		t.Error("a pot has a look")
	}
	if refusal := player.dye(wornOf(player, "brass pot", false), cape, 1); refusal != items.CannotDye {
		t.Error(refusal)
	}
	if refusal := player.dye(black, cape, 1); refusal != items.None || player.answer.Dyed != cape.ID {
		t.Fatal(refusal, player.answer.Dyed)
	}
	// The answer comes with the item as it is now.
	now := player.carried[cape.ID]
	if now.Worn != items.Cloak || now.Dyes[0] != "black" || now.DyeColours[0] != dyedBlack || player.carried[black.ID].Count != 2 {
		t.Fatalf("%+v", now)
	}
	if refusal := player.dye(player.carried[black.ID], now, 1); refusal != items.SameDye {
		t.Error(refusal)
	}
	// One of three gets a number of its own, and this is the one that is told.
	boots := wornOf(player, "boots", false)
	if refusal := player.dye(player.carried[black.ID], boots, 1); refusal != items.None || player.answer.Dyed == boots.ID || player.carried[player.answer.Dyed].Dyes[0] != "black" ||
		player.carried[player.answer.Dyed].Count != 1 || player.carried[boots.ID].Count != 2 {
		t.Fatal(refusal, list(player.carried))
	}
	// The same request again, as a page would send it for a second click.
	if refusal := player.ask(Request{Act: Dye, Pot: black.ID, Item: boots.ID, Colour: 1, Count: 3}); refusal != items.Gone || player.carried[black.ID].Count != 1 {
		t.Fatal(refusal)
	}
	if refusal := player.dye(player.carried[black.ID], player.carried[boots.ID], 1); refusal != items.None {
		t.Fatal(refusal)
	}
	if _, isLeft := player.carried[black.ID]; isLeft || counted.dyed != 3 || counted.washed != 0 {
		t.Fatal(counted)
	}
	// All of it is there after coming back.
	state := &saved.State{Items: player.me().carried.Saved(), Self: &saved.Self{At: saved.Place{Plane: "overworld", X: 36<<10 + 512, Y: 1648<<10 + 512}}}
	again := talkWith(t, game, 2, place{"overworld", 0, 36.5, 1648.5}, state)
	if cape := wornOf(again, "cape", true); cape.Dyes[0] != "black" {
		t.Errorf("%+v", cape)
	}
}

// What is dyed looks so to the others, and is plain again after it was washed.
func TestOthersSeeDyes(t *testing.T) {
	t.Parallel()
	game, counted := newDyer(t)
	watcher := game.comes(t, 2, true, dressed())
	owner := customer(t, game, 1, 0, saved.Item{Definition: "cape", Count: 1, Slot: "cloak"}, saved.Item{Definition: "black_pot", Count: 1})
	colour := func() items.Colour {
		t.Helper()
		for range 2 * figureTicks {
			owner.tick()
		}
		watcher.hear()
		figure, _ := watcher.of(owner.me())
		if figure == nil || len(figure.Parts) != 1 {
			t.Fatal("the cape is not there")
		}
		return figure.Parts[0].Colours[0]
	}
	plain := colour()
	if refusal := owner.dye(wornOf(owner, "black pot", false), wornOf(owner, "cape", true), 1); refusal != items.None {
		t.Fatal(refusal)
	}
	if got := colour(); got != dyedBlack || got == plain {
		t.Fatalf("%#x", got)
	}
	owner.visitShop("dyer")
	wash := owner.offered("wash")
	owner.must(Request{Act: Accept, Offer: wash.Number, Item: wornOf(owner, "cape", true).ID, Count: 1, Price: wash.Price})
	if got := colour(); got != plain {
		t.Fatalf("%#x", got)
	}
	if *counted != (dyed{1, 1}) {
		t.Error(counted)
	}
}

func TestTheDyer(t *testing.T) {
	t.Parallel()
	game, counted := newDyer(t)
	player := customer(t, game, 1, 100, saved.Item{Definition: "flower", Count: 7}, saved.Item{Definition: "brass_pot", Count: 1},
		saved.Item{Definition: "cape", Count: 2, Fields: saved.Fields{"dye.1": "black"}}, saved.Item{Definition: "boots", Count: 1}, saved.Item{Definition: "helmet", Count: 1, Slot: "head", Fields: saved.Fields{"dye.4": "nobody knows it"}})
	player.visitShop("dyer")
	find := func(name string, price int64, hasCosts bool) OfferState {
		t.Helper()
		for _, offer := range player.offers {
			if offer.Item != nil && offer.Item.Name == name && offer.Price == price && (len(offer.Costs) > 0) == hasCosts {
				return offer
			}
		}
		t.Fatal("not offered:", name)
		return OfferState{}
	}
	accept := func(offer OfferState, item uint32, count int64, want items.Refusal) {
		t.Helper()
		if refusal := player.ask(Request{Act: Accept, Offer: offer.Number, Item: item, Count: count, Price: offer.Price}); refusal != want {
			t.Fatalf("%d instead of %d", refusal, want)
		}
	}
	red, mix := find("red pot", 5000, true), find("black pot", 0, true)
	if red.Item.Pot.Name != "dark_red" || red.Item.Count != 1 || mix.Item.Count != 2 {
		t.Fatalf("%+v", mix.Item)
	}
	accept(red, 0, 3, items.MissingItems)
	accept(red, 0, 2, items.None)
	accept(mix, 0, 2, items.MissingItems)
	accept(mix, 0, 1, items.None)
	if wornOf(player, "black pot", false).Count != 2 || wornOf(player, "red pot", false).Count != 1 || wornOf(player, "flower", false).Count != 1 || player.me().carried.Money != 90 {
		t.Fatal(list(player.carried))
	}
	// More than can be counted is not sold, and nothing is paid.
	box := find("flower", 1000, false)
	if box.Item.Count != 400_000_000 || box.Left != 9 {
		t.Fatalf("%+v", box)
	}
	accept(box, 0, 9, items.TooManyItems)
	if player.me().carried.Money != 90 || player.offers[box.Number].Left != 9 {
		t.Fatal("something was paid")
	}
	// Only what is dyed can be washed. That costs nothing.
	wash := player.offered("wash")
	capes, helmet, boots := wornOf(player, "cape", false), wornOf(player, "helmet", true), wornOf(player, "boots", false)
	for _, item := range []ItemState{capes, helmet, boots} {
		isThere := false
		for _, price := range player.prices[item.ID] {
			if price.Offer == wash.Number {
				isThere = true
				if price.Price != 0 {
					t.Error("washing costs", price.Price)
				}
			}
		}
		if isThere != (item.ID != boots.ID) {
			t.Error("washing is offered:", isThere, item.Name)
		}
	}
	accept(wash, boots.ID, 1, items.NotTaken)
	accept(wash, 0, 1, items.Gone)
	accept(wash, capes.ID, 3, items.Gone)
	accept(wash, capes.ID, 1, items.None)
	accept(wash, helmet.ID, 1, items.None)
	if wornOf(player, "helmet", true).ID != helmet.ID || player.me().carried.Find(itemOf(player.me().holding.stacks, helmet.ID)).IsDyed() {
		t.Error("the helmet is not clean")
	}
	if len(player.prices[helmet.ID]) != 0 && player.prices[helmet.ID][0].Offer == wash.Number {
		t.Error("it can be washed again")
	}
	accept(wash, player.carried[capes.ID].ID, 1, items.None)
	if cape := wornOf(player, "cape", false); cape.Count != 2 || cape.Dyes != [4]string{} || *counted != (dyed{washed: 3}) || player.me().carried.Money != 90 {
		t.Fatalf("%+v %+v", cape, counted)
	}
}

// Pages that know nothing about dyes are told nothing new, and no request helps.
func TestPagesWithoutDyes(t *testing.T) {
	t.Parallel()
	game, counted := newDyer(t)
	player := &speaker{warrior: &warrior{carrier: &carrier{T: t, game: game, id: 1}}, isOld: true}
	player.enter(&saved.State{Self: &saved.Self{At: saved.Place{Plane: "overworld", X: 36<<10 + 512, Y: 1648<<10 + 512}}, Items: &saved.Items{List: []saved.Item{
		{Definition: "cape", Count: 1, Fields: saved.Fields{"dye.1": "black"}}, {Definition: "black_pot", Count: 1}, {Definition: "boots", Count: 1}}}}, Entry{})
	for _, item := range player.carried {
		if item.Pot != (items.Pot{}) || item.DyeColours != [4]items.Colour{} || item.Dyes != [4]string{} {
			t.Errorf("%+v", item)
		}
	}
	if player.must(Request{Act: Examine, Item: wornOf(player, "cape", false).ID}); player.answer.Look != nil {
		t.Error("is told a look")
	}
	if refusal := player.dye(wornOf(player, "black pot", false), wornOf(player, "boots", false), 1); refusal != items.CannotUse || counted.dyed != 0 {
		t.Error(refusal)
	}
	player.visitShop("dyer")
	for _, offer := range player.offers {
		if offer.Service != nil && offer.Service.Name == "wash" {
			t.Error("washing is offered")
		}
	}
	// The pots can be bought all the same.
	if player.offered("red pot").Item.Pot != (items.Pot{}) {
		t.Error("a pot has a colour")
	}
}
