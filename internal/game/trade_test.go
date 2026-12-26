package game

import (
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/trade"
)

// shopping is what a player was told of the trade window.
type shopping struct {
	window    uint32
	offers    map[uint32]OfferState
	prices    map[uint32][]PriceState
	lastOffer uint32
	hasClosed bool
}

func (speaker *speaker) browse(update *Update) {
	speaker.Helper()
	if update.Arrived != nil {
		speaker.window = 0
	}
	if update.TradeEnded {
		if speaker.window == 0 {
			speaker.Fatal("no window could close")
		}
		speaker.window, speaker.hasClosed = 0, true
	}
	maps.DeleteFunc(speaker.prices, func(item uint32, _ []PriceState) bool { return speaker.carried[item].ID == 0 })
	change := update.Trade
	if change == nil {
		return
	}
	if change.IsStart {
		speaker.window, speaker.offers, speaker.prices = change.Thing, map[uint32]OfferState{}, map[uint32][]PriceState{}
		if change.Title == "" {
			speaker.Fatal("no title")
		}
	}
	if speaker.window == 0 || change.Thing != speaker.window {
		speaker.Fatalf("no window for %+v", change)
	}
	for _, offer := range change.Offers {
		if before, isKnown := speaker.offers[offer.Number]; isKnown {
			if before.Item != offer.Item || before.good != offer.good {
				speaker.Fatalf("another thing for %+v", before)
			}
		} else if speaker.lastOffer++; offer.Number != speaker.lastOffer {
			speaker.Fatal("a gap before offer", offer.Number)
		}
		speaker.offers[offer.Number] = offer
	}
	for _, number := range change.Gone {
		if _, isKnown := speaker.offers[number]; !isKnown {
			speaker.Fatal("an unknown offer is gone")
		}
		delete(speaker.offers, number)
	}
	for _, price := range change.Prices {
		delete(speaker.prices, price.Item)
	}
	for _, number := range change.NoPrices {
		delete(speaker.prices, number)
	}
	for _, price := range change.Prices {
		if _, isKnown := speaker.carried[price.Item]; !isKnown {
			speaker.Fatal("a price for something unknown")
		}
		if price.Offer != 0 && !speaker.offers[price.Offer].Service.IsForItem() {
			speaker.Fatal("a price for a wrong offer")
		}
		speaker.prices[price.Item] = append(speaker.prices[price.Item], price)
	}
}

// offered finds an offer by its name.
func (speaker *speaker) offered(name string) OfferState {
	speaker.Helper()
	for _, number := range slices.Sorted(maps.Keys(speaker.offers)) {
		offer := speaker.offers[number]
		if offer.Item != nil && offer.Item.Name == name || offer.Spell != nil && offer.Spell.Name == name || offer.Service != nil && offer.Service.Name == name {
			return offer
		}
	}
	speaker.Fatal("not offered:", name)
	return OfferState{}
}

func (speaker *speaker) visitShop(name string) {
	speaker.Helper()
	speaker.must(Request{Act: Talk, Thing: speaker.who(name)})
	if speaker.window == 0 {
		speaker.Fatal("no window opens")
	}
}

func (speaker *speaker) buy(name string, count int64) items.Refusal {
	speaker.Helper()
	offer := speaker.offered(name)
	return speaker.ask(Request{Act: Accept, Offer: offer.Number, Count: count, Price: offer.Price})
}

func (speaker *speaker) bid(name string) (item uint32, price int64) {
	speaker.Helper()
	item = one(speaker.carried, name).ID
	for _, bid := range speaker.prices[item] {
		if bid.Offer == 0 {
			price = bid.Price
		}
	}
	return item, price
}

func (speaker *speaker) sell(name string, count int64) items.Refusal {
	speaker.Helper()
	item, price := speaker.bid(name)
	return speaker.ask(Request{Act: Sell, Thing: speaker.window, Item: item, Count: count, Price: price})
}

func (speaker *speaker) has(money int64, list string) {
	speaker.Helper()
	if now := speaker.me().carried.Money; now != money {
		speaker.Fatalf("%d copper instead of %d", now, money)
	}
	speaker.expect(speaker.carried, list)
}

// told is what the speaker said in the last tick.
func (speaker *speaker) told(want string) {
	speaker.Helper()
	var all []string
	for _, line := range speaker.lines {
		all = append(all, line.Text)
	}
	if got := strings.Join(all, "|"); got != want {
		speaker.Fatalf("%q instead of %q", got, want)
	}
}

var identified = saved.Fields{"is_identified": true}

func customer(t *testing.T, game *Game, id session.Character, copper int64, list ...saved.Item) *speaker {
	t.Helper()
	at := place{"overworld", 0, 36.5, 1648.5}
	return talkWith(t, game, id, at, &saved.State{Items: &saved.Items{List: list},
		Self: &saved.Self{At: saved.Place{Plane: at.plane, X: int32(at.x * unit), Y: int32(at.y * unit)}, Money: copper}})
}

func TestBuyingAndSelling(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	player := customer(t, game, 1, 1000, saved.Item{Definition: "sword", Count: 3}, saved.Item{Definition: "token", Count: 1},
		saved.Item{Definition: "bond", Count: 1}, saved.Item{Definition: "stone_block", Count: 1}, saved.Item{Definition: "letter", Count: 1})
	player.visitShop("merchant")
	if player.speech != nil {
		t.Error("nothing was said")
	}
	for _, offer := range player.offers {
		if offer.Item != nil && offer.Item.Name == "great axe" {
			t.Error("the reward is only for some")
		}
	}
	if spell := player.offered("flame bolt").Spell; spell.Number != 1 || spell.Mana != 5 || spell.Tiles != 6 || spell.Aim != "line" {
		t.Errorf("%+v", spell)
	}
	// What is on sale can be looked at.
	sword := player.offered("sword")
	player.must(Request{Act: Examine, Item: sword.Item.ID})
	if player.answer.Details == nil || !sword.Item.IsIdentified || sword.Price != 120_000 || sword.IsLimited {
		t.Fatalf("%+v", sword)
	}
	if refusal := player.buy("sword", 2); refusal != items.None {
		t.Fatal(refusal)
	}
	player.told("Enjoy your sword, Hero 1.")
	if player.me().carried.Money != 760 {
		t.Fatal(player.me().carried.Money)
	}
	// Those that are not identified bring what their plain kind is worth.
	sells := func(name string, price int64, want items.Refusal) {
		t.Helper()
		if _, bid := player.bid(name); bid != price {
			t.Fatal(name, bid)
		}
		if refusal := player.sell(name, 1); refusal != want {
			t.Fatal(name, refusal)
		}
	}
	sells("sword", 20_000, items.None)
	player.told("Thank you for the sword.")
	sells("letter", 7000, items.None)
	for _, name := range []string{"token", "bond", "block of stone"} {
		sells(name, 0, items.NotTaken)
	}
	if player.me().carried.Money != 787 {
		t.Fatal(player.me().carried.Money)
	}
	// An apple is worth less than a coin here, but two are not.
	if refusal := player.buy("apple", 3); refusal != items.None {
		t.Fatal(refusal)
	}
	player.must(Request{Act: Accept, Offer: player.offered("lamp").Number, Count: 1, Price: 30_000})
	player.told("My last lamp!")
	sells("apple", 600, items.NotTaken)
	if refusal := player.sell("apple", 2); refusal != items.None || player.me().carried.Money != 787-12-30+1 {
		t.Fatal(refusal, player.me().carried.Money)
	}
	// All of them, if there are not so many.
	if refusal := player.sell("sword", 1000); refusal != items.None {
		t.Fatal(refusal)
	}
	player.must(Request{Act: EndTrade})
	player.must(Request{Act: EndTrade})
	if refusal := player.ask(Request{Act: Accept, Offer: sword.Number, Count: 1, Price: sword.Price}); refusal != items.Gone {
		t.Fatal(refusal)
	}
	// All the numbers are new the next time.
	player.window = 0
	player.visitShop("merchant")
	if player.offered("sword").Number <= sword.Number {
		t.Error("an old number")
	}
}

func TestWhatCannotBeBought(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	player := customer(t, game, 1, 2100, saved.Item{Definition: "buckler", Count: 1, Slot: "shield"}, saved.Item{Definition: "apple", Count: 1})
	accept := func(name string, count, price int64, item uint32, want items.Refusal, said string) {
		t.Helper()
		before, had := player.me().carried, player.me().carried.Money
		offer := player.offered(name)
		if price < 0 {
			price = offer.Price
		}
		if refusal := player.ask(Request{Act: Accept, Offer: offer.Number, Count: count, Price: price, Item: item}); refusal != want {
			t.Fatal(name, count, refusal)
		}
		if player.me().carried != before || before.Money != had {
			t.Fatal(name, "was bought in part")
		}
		player.told(said)
	}
	if refusal := player.ask(Request{Act: Accept, Offer: 1, Count: 1}); refusal != items.Gone {
		t.Fatal(refusal)
	}
	player.visitShop("merchant")
	apple := one(player.carried, "apple").ID
	accept("sword", 1, 119_999, 0, items.PriceChanged, "")
	accept("sword", 1, 0, 0, items.PriceChanged, "")
	accept("sword", 0, -1, 0, items.NotPossible, "")
	accept("sword", 1, -1, apple, items.Gone, "")
	accept("sword", 20, -1, 0, items.TooLittleMoney, "Come back with money.")
	accept("sword", math.MaxUint16, -1, 0, items.TooLittleMoney, "Come back with money.")
	accept("lamp", 2, -1, 0, items.SoldOut, "All gone.")
	accept("block of stone", 2000, -1, 0, items.TooHeavy, "You cannot carry that.")
	accept("buckler", 1, -1, 0, items.MissingItems, "")
	accept("flame bolt", 1, -1, 0, items.NotPossible, "")
	for _, number := range []uint32{0, 1000} {
		if refusal := player.ask(Request{Act: Accept, Offer: number, Count: 1}); refusal != items.Gone {
			t.Fatal(refusal)
		}
	}
	// What is worn is not sold.
	if item, bid := player.bid("buckler"); bid != 0 {
		t.Fatal(bid)
	} else if refusal := player.ask(Request{Act: Sell, Thing: player.window, Item: item}); refusal != items.NotTaken {
		t.Fatal(refusal)
	}
	for _, request := range []Request{{Thing: player.window, Item: apple, Price: 601}, {Thing: player.window, Item: apple, Price: 1 << 40}} {
		request.Act = Sell
		if refusal := player.ask(request); refusal != items.PriceChanged {
			t.Fatal(refusal)
		}
	}
	for _, request := range []Request{{Thing: player.window + 1, Item: apple, Price: 600}, {Thing: player.window, Item: 999, Price: 600}} {
		request.Act = Sell
		if refusal := player.ask(request); refusal != items.Gone {
			t.Fatal(refusal)
		}
	}
	player.has(2100, "1 apple, 1 buckler worn")
}

// Items as payment are never such that a player could be mistaken about.
func TestBarter(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	sword := func(count int64, fields saved.Fields) saved.Item {
		return saved.Item{Definition: "sword", Count: count, Fields: fields}
	}
	player := customer(t, game, 1, 100, saved.Item{Definition: "sword", Count: 1, Slot: "weapon", Fields: identified}, sword(5, nil),
		sword(1, saved.Fields{"is_identified": true, "is_cursed": true}), sword(1, saved.Fields{"is_identified": true, "is_magical": true}),
		saved.Item{Definition: "secret_blade", Count: 1, Fields: identified}, sword(1, saved.Fields{"is_identified": true, "quality_percent": 90}))
	player.visitShop("merchant")
	offer := player.offered("buckler")
	if len(offer.Costs) != 1 || offer.Costs[0].Name != "sword" || offer.Costs[0].Count != 2 || !offer.Costs[0].IsIdentified {
		t.Fatalf("%+v", offer.Costs)
	}
	player.must(Request{Act: Examine, Item: offer.Costs[0].ID})
	if refusal := player.buy("buckler", 1); refusal != items.MissingItems {
		t.Fatal(refusal)
	}
	me := player.me()
	good, _ := me.carried.Catalog.Of("sword", identified)
	me.carried = me.carried.Give(&game.piles.keys, good, 2)
	player.tick()
	before := len(me.carried.Stacks)
	if refusal := player.buy("buckler", 1); refusal != items.None {
		t.Fatal(refusal)
	}
	// The bad one went first, and one of the two good ones.
	if len(me.carried.Stacks) != before || me.carried.Money != 95 {
		t.Fatal(len(me.carried.Stacks), before, me.carried.Money)
	}
	if refusal := player.buy("buckler", 1); refusal != items.MissingItems || me.carried.Money != 95 {
		t.Fatal(refusal)
	}
}

func TestTheLastOne(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	var players []*speaker
	for id := range 2 {
		player := customer(t, game, session.Character(id+1), 100)
		player.visitShop("merchant")
		players = append(players, player)
	}
	players[0].tick()
	bought, refused := 0, 0
	for _, player := range players {
		offer := player.offered("lamp")
		if offer.Left != 1 || !offer.IsLimited {
			t.Fatalf("%+v", offer)
		}
		player.request++
		player.visit.Ask(Request{Act: Accept, Number: player.request, Offer: offer.Number, Count: 1, Price: offer.Price})
	}
	game.Tick()
	for _, player := range players {
		player.hear()
		player.visit.Answered()
		switch player.answer.Refusal {
		case items.None:
			bought++
			player.has(70, "1 lamp")
		case items.SoldOut:
			refused++
			player.has(100, "")
		}
		// Both know at once that it is gone, and it stays in the list.
		if left := player.offered("lamp").Left; left != 0 {
			t.Error(left)
		}
	}
	if bought != 1 || refused != 1 {
		t.Fatal(bought, refused)
	}
	// After the refill all see the same new stock, and random goods are others.
	old := players[0].lastOffer
	for range 60*ticksPerSecond + 1 {
		game.Tick()
		for _, player := range players {
			player.hear()
		}
	}
	for _, player := range players {
		if player.window == 0 || player.offered("lamp").Left != 1 || player.lastOffer <= old {
			t.Fatal(player.window, player.lastOffer, old)
		}
	}
}

// Whatever ends the window, nothing can be bought in it any more.
func TestTheWindowCloses(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*speaker){
		"walking away": func(player *speaker) { player.moveBy(place{"overworld", 0, 36.5, 1658.5}) },
		"dying": func(player *speaker) {
			player.game.harm(player.me(), nil, 1<<40, "", hit{on: player.me(), result: Hurt})
			player.tick()
		},
		"dying where one wakes up": func(player *speaker) {
			player.game.setSafe(player.me(), player.me().position())
			player.game.harm(player.me(), nil, 1<<40, "", hit{on: player.me(), result: Hurt})
			player.tick()
		},
		"somebody has died": func(player *speaker) {
			player.me().shop.keeper.hasLeft = true
			player.tick()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			game, _ := newTown(t)
			player := customer(t, game, 1, 1000)
			player.visitShop("merchant")
			sword := player.offered("sword")
			end(player)
			if player.window != 0 || player.me().shop != nil {
				t.Error("the window is open")
			}
			if refusal := player.ask(Request{Act: Accept, Offer: sword.Number, Count: 1, Price: sword.Price}); refusal != items.Gone {
				t.Fatal(refusal)
			}
			player.has(1000, "")
		})
	}
}

// Dying ends a talk and the window, also beside the priest. On another plane the
// page knows it from the arrival.
func TestDyingBesideThePriest(t *testing.T) {
	t.Parallel()
	for _, isElsewhere := range []bool{false, true} {
		game, _ := newTown(t)
		player := customer(t, game, 1, 1000)
		player.goTo(39.5, 1648.5)
		player.visitShop("priest")
		if player.speech == nil || player.me().talk == nil || player.window == 0 {
			t.Fatal("no talk, or no window")
		}
		if isElsewhere {
			player.me().plane = "hall"
		}
		player.game.harm(player.me(), nil, 1<<40, "", hit{on: player.me(), result: Hurt})
		if player.me().view.arrives != isElsewhere {
			t.Fatal("another plane, or not")
		}
		player.tick() // It finds messages about what has ended already.
		if player.me().talk != nil || player.me().shop != nil || player.window != 0 || player.speech != nil || player.hasEnded == isElsewhere {
			t.Error(isElsewhere, player.me().talk, player.me().shop, player.window, player.speech, player.hasEnded)
		}
	}
}

// Whoever leaves the world or gets another connection has no window open, and
// the numbers of offers go on.
func TestComingBackToAShop(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	player := customer(t, game, 1, 1000)
	player.visitShop("merchant")
	sword := player.offered("sword")
	if refusal := player.buy("sword", 1); refusal != items.None {
		t.Fatal(refusal)
	}
	last := player.lastOffer
	player.enter(player.saved(), Entry{Speeches: player.lastSpeech, Offers: last})
	if player.window != 0 || player.me().shop != nil {
		t.Fatal("the window is still open")
	}
	if refusal := player.ask(Request{Act: Accept, Offer: sword.Number, Count: 1, Price: sword.Price}); refusal != items.Gone {
		t.Fatal(refusal)
	}
	player.has(880, "1 sword")
	player.visitShop("merchant")
	if player.offered("sword").Number <= last {
		t.Fatal("an old number")
	}
}

func TestThePriest(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	player := customer(t, game, 1, 1000)
	player.goTo(39.5, 1648.5)
	start := player.me().state.Self.Safe
	player.visitShop("priest")
	if player.speech == nil || len(player.lines) != 1 || !strings.Contains(player.lines[0].Text, "wake up here") {
		t.Fatalf("%+v %+v", player.speech, player.lines)
	}
	safe := player.me().state.Self.Safe
	if safe == nil || start != nil && *safe == *start || safe.X>>10 != 39 {
		t.Fatalf("%+v", safe)
	}
	player.must(Request{Act: Talk, Thing: player.who("priest")})
	if len(player.lines) != 0 {
		t.Error("told twice")
	}
	// Nobody pays for what they can see that they do not need.
	for _, name := range []string{"rest", "cleansing", "medicine", "blessing", "exorcism", "meal", "all looks", "future"} {
		if refusal := player.buy(name, 1); refusal != items.NotPossible {
			t.Fatal(name, refusal)
		}
		player.told("You do not need that.")
	}
	me := player.me()
	if me.hero.weak = 1000; player.offered("rest").Price != 110_000 {
		t.Fatal(player.offered("rest").Price)
	}
	game.embody(me)
	me.fighter.poison.add(100, nil, "")
	strength := me.fighter.MaxHealth
	for _, name := range []string{"rest", "cleansing"} {
		if refusal := player.buy(name, 2); refusal != items.NotPossible {
			t.Fatal(refusal)
		}
		if refusal := player.buy(name, 1); refusal != items.None {
			t.Fatal(refusal)
		}
		if refusal := player.buy(name, 1); refusal != items.NotPossible {
			t.Fatal(refusal)
		}
	}
	if me.hero.weak != 0 || me.fighter.poison.left != 0 || me.carried.Money != 1000-110-20 || me.fighter.MaxHealth < strength {
		t.Fatal(me.hero.weak, me.fighter.poison, me.carried.Money)
	}
	// Who dies now wakes up here.
	game.harm(me, nil, 1<<40, "", hit{on: me, result: Hurt})
	player.tick()
	if me.at.Tile().X != 39 || me.hero.weak == 0 {
		t.Fatal(me.at.Tile(), me.hero.weak)
	}
	me.carried = me.carried.WithMoney(-me.carried.Money)
	player.visitShop("priest")
	if refusal := player.buy("rest", 1); refusal != items.TooLittleMoney || me.hero.weak == 0 {
		t.Fatal(refusal)
	}
}

// Up to some level a service can cost nothing. Whoever gets above it while the
// window is open hears the new price.
func TestFreeForBeginners(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	player := customer(t, game, 1, 1000)
	player.goTo(39.5, 1648.5)
	player.visitShop("priest")
	me := player.me()
	for _, at := range []struct{ level, price int64 }{{2, 0}, {3, 11}} {
		me.fighter.level = at.level
		player.tick()
		if price := player.offered("first aid").Price; price != at.price*1000 {
			t.Fatal("level", at.level, "pays", price)
		}
		if refusal := player.buy("first aid", 1); refusal != items.NotPossible {
			t.Fatal("not poisoned:", refusal)
		}
		me.fighter.poison.add(100, nil, "")
		money := me.carried.Money
		if refusal := player.buy("first aid", 1); refusal != items.None || me.fighter.poison.left != 0 || me.carried.Money != money-at.price {
			t.Fatal("level", at.level, refusal, me.fighter.poison, me.carried.Money)
		}
	}
}

func TestIdentifying(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	player := customer(t, game, 1, 1000, saved.Item{Definition: "sword", Count: 5}, saved.Item{Definition: "secret_blade", Count: 1, Slot: "weapon"}, saved.Item{Definition: "apple", Count: 1})
	player.goTo(39.5, 1648.5)
	player.visitShop("priest")
	look := player.offered("look")
	if look.Price != 0 {
		t.Error("every item has its own price")
	}
	find := func(count int64) uint32 {
		for id, item := range player.carried {
			if item.Name == "sword" && !item.IsIdentified && item.Count == count {
				return id
			}
		}
		t.Fatal("no stack of", count)
		return 0
	}
	ask := func(item uint32, count, price int64) items.Refusal {
		t.Helper()
		return player.ask(Request{Act: Accept, Offer: look.Number, Item: item, Count: count, Price: price})
	}
	apple := one(player.carried, "apple").ID
	if prices := player.prices[find(5)]; len(prices) != 1 || prices[0] != (PriceState{find(5), look.Number, 7000}) || len(player.prices[apple]) != 0 {
		t.Fatal(prices)
	}
	if refusal := ask(0, 1, 7000); refusal != items.Gone {
		t.Fatal(refusal)
	}
	if refusal := ask(apple, 1, 7000); refusal != items.NotTaken {
		t.Fatal(refusal)
	}
	if refusal := ask(find(5), 6, 7000); refusal != items.Gone {
		t.Fatal(refusal)
	}
	if refusal := ask(find(5), 1, 0); refusal != items.PriceChanged {
		t.Fatal(refusal)
	}
	if refusal := ask(find(5), 2, 7000); refusal != items.None || player.me().carried.Money != 986 || find(3) == 0 {
		t.Fatal(refusal, player.me().carried.Money)
	}
	// Also what is worn.
	if refusal := ask(find(1), 1, 7000); refusal != items.None || !strings.Contains(list(player.carried), "of secret flames") {
		t.Fatal(refusal, list(player.carried))
	}
	if refusal := player.buy("all looks", 1); refusal != items.None || player.me().carried.Money != 939 {
		t.Fatal(refusal, player.me().carried.Money)
	}
	for _, item := range player.carried {
		if !item.IsIdentified {
			t.Errorf("%+v", item)
		}
	}
	if len(player.prices) != 0 {
		t.Error(player.prices)
	}
}

func TestEndingCurses(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	cursed := func(count int64, slot string, fields saved.Fields) saved.Item {
		return saved.Item{Definition: "ring", Count: count, Slot: slot, Fields: fields}
	}
	player := customer(t, game, 1, 1000, cursed(1, "right_ring", saved.Fields{"is_cursed": true}), cursed(2, "", saved.Fields{"is_damned": true}),
		cursed(1, "left_ring", saved.Fields{"is_permanently_cursed": true}))
	player.goTo(39.5, 1648.5)
	player.visitShop("priest")
	if refusal := player.buy("blessing", 1); refusal != items.None {
		t.Fatal(refusal)
	}
	if refusal := player.buy("blessing", 1); refusal != items.NotPossible {
		t.Fatal(refusal)
	}
	if refusal := player.buy("exorcism", 1); refusal != items.None {
		t.Fatal(refusal)
	}
	if refusal := player.buy("exorcism", 1); refusal != items.NotPossible || player.me().carried.Money != 1000-30-50 {
		t.Fatal(refusal, player.me().carried.Money)
	}
	for _, stack := range player.me().carried.Stacks {
		view := stack.View()
		if stack.Slot != items.NoSlot && stack.Slot != items.RightRing {
			t.Errorf("held: %+v", view)
		}
	}
	// A curse that the player cannot know of is paid for without a word.
	other := customer(t, game, 2, 1000, saved.Item{Definition: "sword", Count: 1}, saved.Item{Definition: "sword", Count: 1, Fields: saved.Fields{"is_cursed": true}})
	other.goTo(39.5, 1648.5)
	other.visitShop("priest")
	before := list(other.carried)
	if refusal := other.buy("blessing", 1); refusal != items.None || list(other.carried) != before {
		t.Fatal(refusal, list(other.carried))
	}
	for _, stack := range other.me().carried.Stacks {
		if stack.Identified().Worth() == 0 {
			t.Error("it is cursed still")
		}
	}
}

// Buying something and selling it again, in any number, never earns anything.
// The player only ever sees prices that belong to what they see.
func TestNoCircleEarns(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	player := customer(t, game, 1, 20_000_000)
	player.visitShop("merchant")
	random := game.random()
	for range 3000 {
		money := player.me().carried.Money
		offers := make([]uint32, 0, len(player.offers))
		for number, offer := range player.offers {
			if offer.Item != nil && len(offer.Costs) == 0 && (!offer.IsLimited || offer.Left > 0) {
				offers = append(offers, number)
			}
		}
		slices.Sort(offers)
		offer := player.offers[offers[random.IntN(len(offers))]]
		count := 1 + random.Int64N(9)
		if offer.IsLimited {
			count = min(count, offer.Left)
		}
		player.must(Request{Act: Accept, Offer: offer.Number, Count: count, Price: offer.Price})
		if len(player.carried) != 1 {
			t.Fatal(list(player.carried))
		}
		for id := range player.carried {
			for len(player.carried) > 0 {
				price := int64(0)
				if len(player.prices[id]) > 0 {
					price = player.prices[id][0].Price
				}
				refusal := player.ask(Request{Act: Sell, Thing: player.window, Item: id, Count: random.Int64N(count + 2), Price: price})
				if refusal == items.NotTaken {
					me := player.me()
					me.carried, _, _ = me.carried.Remove(me.carried.Stacks[0].Key, 0)
					player.tick()
				} else if refusal != items.None {
					t.Fatal(refusal)
				}
			}
		}
		if now := player.me().carried.Money; now >= money {
			t.Fatalf("%+v earns %d", offer, now-money)
		}
	}
}

func TestPagesWithoutTrade(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	player := customer(t, game, 1, 100)
	player.goTo(39.5, 1648.5)
	player.me().seesTrade = false
	player.must(Request{Act: Talk, Thing: player.who("priest")})
	if player.speech == nil || player.window != 0 {
		t.Fatal("the talk itself still works")
	}
	player.goTo(36.5, 1648.5)
	player.must(Request{Act: Talk, Thing: player.who("merchant")})
	if player.window != 0 {
		t.Fatal("a window")
	}
}

// An offer with a condition that begins and ends while the window is open.
func TestHiddenOffers(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	player := customer(t, game, 1, 100)
	player.visitShop("merchant")
	hidden := func() bool {
		return !slices.ContainsFunc(player.me().shop.offers, func(offer OfferState) bool { return offer.Item != nil && offer.Item.Name == "great axe" })
	}
	if !hidden() {
		t.Fatal("told too early")
	}
	player.me().state.Quests = &saved.Quests{List: []saved.Quest{{Name: "stolen_staff", State: "completed"}}}
	player.tick()
	offer := player.offered("great axe")
	player.me().state.Quests = &saved.Quests{}
	if refusal := player.ask(Request{Act: Accept, Offer: offer.Number, Count: 1, Price: offer.Price}); refusal != items.Gone || !hidden() {
		t.Fatal(refusal)
	}
	if player.offers[offer.Number].Number != 0 {
		t.Error("still told")
	}
}

// An offer that is there only while its keeper fights.
func TestAnOfferInAFight(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	player := customer(t, game, 1, 100)
	player.goTo(39.5, 1648.5)
	player.visitShop("priest")
	keeper := player.me().shop.keeper
	player.ask(Request{Act: EndTrade})
	other, err := trade.Read([]byte(`{"fields": {"offers": [{"id": "a", "item": "sword"}, {"id": "b", "item": "sword", "if": [{"check": "speaker_fights"}]}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Prepare(game.options.World.Stories()); err != nil {
		t.Fatal(err)
	}
	game.stocks[keeper.creature.kind.Trade] = other.NewStock(game.options.World.Items(), game.random())
	player.visitShop("priest")
	before := len(player.me().shop.offers)
	keeper.creature.mood, keeper.creature.target = hunting, player.me()
	player.tick()
	during := len(player.me().shop.offers)
	keeper.creature.mood, keeper.creature.target = calm, nil
	player.tick()
	if after := len(player.me().shop.offers); before != 1 || during != 2 || after != 1 {
		t.Error(before, during, after)
	}
}
