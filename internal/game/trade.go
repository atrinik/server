package game

import (
	"errors"
	"maps"
	"slices"

	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/looks"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/trade"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

// shop is the trade window that a player has open.
type shop struct {
	keeper *character
	thing  uint32
	stock  *trade.Stock
	// isTold: the player knows of the window, and of the offers as of version,
	// for a level, with these quests and with what the player carried.
	isTold  bool
	version uint64
	level   int64
	own     story.Own
	offers  []OfferState
	// prices are those of the player's stacks, in the order of their numbers.
	prices map[uint32][]PriceState
}

// TradeChange is what is new, different or gone in the trade window.
type TradeChange struct {
	Thing   uint32
	IsStart bool
	Title   string
	Offers  []OfferState
	// Gone are the numbers of offers.
	Gone []uint32
	// Prices has all prices of each item that is in it, one after the other.
	// NoPrices are the numbers of items that had some.
	Prices   []PriceState
	NoPrices []uint32
}

// OfferState is an offer as a player is told of it. It gives an Item, a Spell or
// a Service.
type OfferState struct {
	Number uint32
	good   *trade.Good
	// Price is in thousandths of a copper coin.
	Price     int64
	Costs     []ItemState
	IsLimited bool
	Left      int64
	Item      *ItemState
	Spell     *SpellState
	Service   *trade.Service
	// People is there if the service changes a look: what it can choose.
	People *looks.People
}

// SpellState is a spell with its number, and what it costs and how far it
// reaches if this player casts it.
type SpellState struct {
	Number uint32
	*items.Spell
	Mana, Tiles int64
}

// PriceState is what one of a stack brings, or what a service costs for it if
// there is the number of its Offer.
type PriceState struct {
	Item, Offer uint32
	Price       int64
}

// restock makes the stocks of all characters anew when it is time, of all at
// once.
func (game *Game) restock() {
	for _, name := range game.stockNames {
		stock := game.stocks[name]
		if stock.Refills > 0 && int64(game.tick)%(stock.Refills*ticksPerSecond) == 0 {
			stock.Refill(game.options.World.Items(), game.random())
		}
	}
}

// openStocks makes the first stock of everybody. It belongs to the trade and not
// to the creature, which could die and come again.
func (game *Game) openStocks() {
	trades := game.options.World.Trades()
	game.stockNames = slices.Sorted(maps.Keys(trades)) // The same chance gives the same goods.
	game.stocks = make(map[string]*trade.Stock, len(trades))
	for _, name := range game.stockNames {
		game.stocks[name] = trades[name].NewStock(game.options.World.Items(), game.random())
	}
}

// offers lists what a player is offered in a stock now.
func (game *Game) offers(one *character, scene *story.Scene, stock *trade.Stock) []*trade.Good {
	return slices.DeleteFunc(slices.Clone(stock.Goods), func(good *trade.Good) bool {
		return good.Spell != nil && !one.seesFights || good.Service != nil && good.Service.Kind == trade.Wash && one.holding.looks == nil ||
			good.Service != nil && good.Service.Kind == trade.ChangeLook && !(one.seesChoices && one.body.people.CanChoose()) ||
			len(good.If) > 0 && !game.options.World.Stories().Holds(scene, good.If)
	})
}

// keepShop closes the window of a player who has walked away.
func (game *Game) keepShop(one *character) {
	switch shop := one.shop; {
	case shop == nil:
	case one.view.arrives || one.visit == nil:
		one.shop = nil // The page knows, or is gone.
	case !game.canTalk(one, shop.keeper) || one.view.finds(shop.keeper) != shop.thing:
		one.shop, one.shopEnded = nil, true
	default:
		shop.keeper.creature.listens = game.tick + 1
	}
}

// openShop opens the window of somebody with whom the player talks.
func (game *Game) openShop(one, keeper *character) {
	thing := one.view.finds(keeper)
	if stock := game.stocks[keeper.creature.kind.Trade]; stock != nil && one.seesTrade && thing != 0 {
		one.shop, one.shopEnded = &shop{keeper: keeper, thing: thing, stock: stock, prices: make(map[uint32][]PriceState)}, false
	}
}

// remark lets the keeper of the open shop say something about what has happened
// in it. Nobody else hears it.
func (game *Game) remark(one *character, when, offer, item string) {
	keeper := one.shop.keeper
	scene := game.scene(one, keeper)
	for _, said := range game.options.World.Stories().Remark(&scene, keeper.creature.kind.Talk, when, offer, item) {
		one.lines = append(one.lines, line{said, keeper})
	}
}

var remarks = map[items.Refusal]string{items.TooLittleMoney: story.TooLittleMoney, items.TooHeavy: story.TooHeavy, items.SoldOut: story.SoldOut,
	items.AlreadyKnown: story.NotNeeded}

// accept takes an offer. All of it happens, or nothing.
func (game *Game) accept(one *character, request *Request) items.Refusal {
	if one.shop == nil {
		return items.Gone
	}
	stock := one.shop.stock
	index := slices.IndexFunc(one.shop.offers, func(offer OfferState) bool { return offer.Number == request.Offer })
	if index < 0 {
		return items.Gone
	}
	good := one.shop.offers[index].good
	scene := game.scene(one, one.shop.keeper)
	if !slices.Contains(game.offers(one, &scene, stock), good) {
		return items.Gone // Somebody else has caused it in this tick.
	}
	price, isForItem := good.Price(one.fighter.level), good.Service != nil && good.Service.IsForItem()
	if (request.Item != 0) != isForItem || len(request.Choices) > 0 && (good.Service == nil || good.Service.Kind != trade.ChangeLook) {
		return items.Gone
	}
	var stack *items.Stack
	if isForItem {
		if stack = one.carried.Find(itemOf(one.holding.stacks, request.Item)); stack == nil || request.Count > stack.Count {
			return items.Gone
		}
		if !good.Service.Suits(stack) {
			return items.NotTaken
		}
	}
	if request.Price != price {
		return items.PriceChanged
	}
	var refusal items.Refusal
	name, when := "", ""
	after := one.carried
	switch {
	case request.Count < 1:
		return items.NotPossible
	case good.Item != nil:
		name = (&items.Stack{Item: good.Item, Count: request.Count}).View().Name
		after, refusal = good.Buy(one.carried, &game.piles.keys, price, request.Count)
	case good.Spell != nil:
		name = good.Spell.Name
		switch {
		case one.knows(good.Spell.ID):
			refusal = items.AlreadyKnown
		case !good.Spell.CanBeCast || request.Count != 1:
			refusal = items.NotPossible
		case good.Spell.Level > game.levelOf(one.hero, skillWizardry):
			refusal = items.LevelTooLow
		default:
			after, refusal = good.Pay(one.carried, price, 1)
		}
	default:
		name = good.Service.Name
		after, refusal, when = game.serveWith(one, good, stack, price, request)
	}
	if refusal != items.None {
		if when == "" {
			when = remarks[refusal]
		}
		if when != "" {
			game.remark(one, when, good.ID, name)
		}
		return refusal
	}
	one.carried = after
	if good.Spell != nil {
		one.state.Spells = one.state.Spells.With(good.Spell.ID)
		one.changeState()
	}
	stock.Take(good, request.Count)
	one.mustSave, game.mustSave = true, true
	game.remark(one, story.Bought, good.ID, name)
	return items.None
}

// serveWith does a service for a price. If the player can see that it would do
// nothing, nobody pays for it. It returns what the character has then, and what
// is to be said about a refusal if that is not the usual.
func (game *Game) serveWith(one *character, good *trade.Good, stack *items.Stack, price int64, request *Request) (*items.Carried, items.Refusal, string) {
	carried, hero, count := one.carried, one.hero, request.Count
	if stack == nil && count != 1 {
		return carried, items.NotPossible, ""
	}
	// act is what happens beside what the player carries.
	act := func() {}
	service := good.Service
	isDamned := service.Kind == trade.RemoveDamnation
	isNeeded := false
	switch service.Kind {
	case trade.Identify:
		isNeeded = stack != nil || carried.IdentifyAll() != carried
	case trade.Wash:
		isNeeded = stack != nil
	case trade.RemoveCurse, trade.RemoveDamnation:
		// What is not known to be cursed is not told either.
		isNeeded = carried.MayBeCursed(isDamned)
	case trade.EndWeakness:
		isNeeded, act = hero.weak > 0, func() {
			hero.weak = 0
			game.embody(one)
		}
	case trade.CurePoison:
		isNeeded, act = one.fighter.poison.left > 0, func() {
			one.fighter.poison = poison{}
			one.changeState()
		}
	case trade.Feed:
		// Nobody gets hungry, but some may have been when they came here.
		most := service.FeedsUpTo * fight.Whole
		isNeeded, act = one.state.Self != nil && one.state.Self.Food != nil && *one.state.Self.Food < most, func() {
			self := *one.state.Self
			self.Food = &most
			one.state.Self = &self
		}
	case trade.ChangeLook:
		chosen, err := one.body.people.Change(one.body.chosen, request.Choices)
		switch {
		case errors.Is(err, looks.ErrSame):
			return carried, items.SameLook, story.NotNeeded
		case err != nil:
			return carried, items.LookNotOffered, ""
		}
		isNeeded, act = true, func() { game.changeLook(one, chosen) }
	case trade.Pierce:
		isNeeded, act = !one.isPierced(service.Place), func() { one.pierce(service.Place) }
	default:
		// There are no diseases yet, and the world may be newer than the server.
	}
	if !isNeeded {
		return carried, items.NotPossible, story.NotNeeded
	}
	after, refusal := good.Pay(carried, price, count)
	if refusal != items.None {
		return carried, refusal, ""
	}
	switch service.Kind {
	case trade.Identify:
		if stack == nil {
			after = after.IdentifyAll()
		} else if after, refusal = after.Identify(&game.piles.keys, stack.Key, count); refusal != items.None {
			return carried, refusal, ""
		}
	case trade.Wash:
		if after, refusal = after.Wash(&game.piles.keys, stack.Key, count); refusal != items.None {
			return carried, refusal, ""
		}
		game.countDyes(true, count)
	case trade.RemoveCurse, trade.RemoveDamnation:
		after = after.Uncurse(isDamned)
	}
	act()
	return after, items.None, ""
}

func (game *Game) countDyes(isWashed bool, count int64) {
	if game.options.Dyed != nil {
		game.options.Dyed(isWashed, count)
	}
}

// sell gives something to the keeper of the shop.
func (game *Game) sell(one *character, request *Request) items.Refusal {
	if one.shop == nil || one.shop.thing != request.Thing {
		return items.Gone
	}
	stack := one.carried.Find(itemOf(one.holding.stacks, request.Item))
	if stack == nil {
		return items.Gone
	}
	price := one.shop.stock.Bid(stack)
	switch {
	case price == 0:
		return items.NotTaken
	case price != request.Price:
		return items.PriceChanged
	}
	name := stack.View().Name
	after, refusal := trade.Sell(one.carried, stack.Key, price, request.Count)
	if refusal != items.None {
		return refusal
	}
	one.carried = after
	one.mustSave, game.mustSave = true, true
	game.remark(one, story.Sold, "", name)
	return items.None
}

// visitPriest lets a character wake up here from now on, if whom it talks to can
// end the weakness after a death. It is told once for each priest.
func (game *Game) visitPriest(one, priest *character) {
	trade := game.options.World.Trades()[priest.creature.kind.Trade]
	if trade == nil || !trade.EndsWeakness() || one.inWall {
		return
	}
	at := one.position()
	if self := one.state.Self; self != nil && self.Safe != nil {
		before := world.Position(*self.Safe)
		if before.Plane == at.Plane && before.Level == at.Level && isNear(before, at, 2*talkTiles) {
			return
		}
	}
	game.setSafe(one, at)
	one.mustSave, game.mustSave = true, true
	one.lines = append(one.lines, line{story.Line{Kind: story.Told, Text: "From now on you wake up here after dying."}, nil})
}

func isNear(one, two world.Position, tiles int64) bool {
	x, y := int64(one.X)-int64(two.X), int64(one.Y)-int64(two.Y)
	most := tiles * walk.UnitsPerTile
	return x*x+y*y <= most*most
}

// tellTrade tells what has changed in the trade window. What the player carries
// was told before, so that the numbers are known.
func (game *Game) tellTrade(one *character, update *Update) {
	if one.view.arrives || update.Arrived != nil {
		one.shop, one.shopEnded = nil, false
	}
	update.TradeEnded, one.shopEnded = one.shopEnded, false
	shop := one.shop
	if shop == nil {
		return
	}
	own := one.ownStory()
	// A condition can be about anything, such as whom the keeper fights.
	if shop.isTold && !shop.stock.HasConditions() && shop.version == shop.stock.Version && shop.level == one.fighter.level && shop.own == own {
		return
	}
	change := &TradeChange{Thing: shop.thing, IsStart: !shop.isTold}
	if change.IsStart {
		change.Title = items.Short(shop.keeper.nameToAll(game))
	}
	scene := game.scene(one, shop.keeper)
	game.compareOffers(one, game.offers(one, &scene, shop.stock), change)
	comparePrices(one, change)
	shop.isTold, shop.version, shop.level, shop.own = true, shop.stock.Version, one.fighter.level, own
	if change.IsStart || len(change.Offers)+len(change.Gone)+len(change.Prices)+len(change.NoPrices) > 0 {
		update.Trade = change
	}
}

func (game *Game) compareOffers(one *character, goods []*trade.Good, change *TradeChange) {
	holding, before := &one.holding, one.shop.offers
	number := func(item *items.Item, count int64) *ItemState {
		holding.last++
		return &ItemState{holding.last, holding.sees((&items.Stack{Item: item, Count: count}).View())}
	}
	after := make([]OfferState, 0, len(goods))
	for _, good := range goods {
		price := good.Price(one.fighter.level)
		if good.Service != nil && good.Service.IsForItem() {
			price = 0 // Every item has its own.
		}
		index := slices.IndexFunc(before, func(known OfferState) bool { return known.good == good })
		if index >= 0 {
			offer := before[index]
			if offer.Price != price || offer.IsLimited != good.IsLimited || offer.Left != good.Left {
				offer.Price, offer.IsLimited, offer.Left = price, good.IsLimited, good.Left
				change.Offers = append(change.Offers, offer)
			}
			after = append(after, offer)
			continue
		}
		holding.offers++
		offer := OfferState{Number: holding.offers, good: good, Price: price, IsLimited: good.IsLimited, Left: good.Left, Service: good.Service}
		if good.Service != nil && good.Service.Kind == trade.ChangeLook {
			offer.People = one.body.people
		}
		if good.Item != nil {
			offer.Item = number(good.Item, good.Gives)
		}
		if good.Spell != nil {
			spell := game.spellFor(one, good.Spell)
			offer.Spell = &spell
		}
		for _, cost := range good.Costs {
			offer.Costs = append(offer.Costs, *number(cost.Item, cost.Count))
		}
		after = append(after, offer)
		change.Offers = append(change.Offers, offer)
	}
	for _, known := range before {
		if !slices.ContainsFunc(after, func(offer OfferState) bool { return offer.Number == known.Number }) {
			change.Gone = append(change.Gone, known.Number)
		}
	}
	one.shop.offers = after
}

// comparePrices says what the player's items bring or cost.
func comparePrices(one *character, change *TradeChange) {
	shop := one.shop
	after := make(map[uint32][]PriceState, len(shop.prices))
	for index := range one.holding.stacks {
		told := &one.holding.stacks[index]
		var prices []PriceState
		if bid := shop.stock.Bid(&told.stack); bid > 0 {
			prices = append(prices, PriceState{Item: told.id, Price: bid})
		}
		for _, offer := range shop.offers {
			if offer.Service != nil && offer.Service.IsForItem() && offer.Service.Suits(&told.stack) {
				prices = append(prices, PriceState{Item: told.id, Offer: offer.Number, Price: offer.good.Price(one.fighter.level)})
			}
		}
		before := shop.prices[told.id]
		if len(prices) > 0 {
			after[told.id] = prices
		} else if len(before) > 0 {
			change.NoPrices = append(change.NoPrices, told.id)
		}
		if !slices.Equal(before, prices) {
			change.Prices = append(change.Prices, prices...)
		}
	}
	shop.prices = after
}

// find returns the item of an offer, or one that it costs, by its number.
func (shop *shop) find(number uint32) *items.Stack {
	if shop == nil || number == 0 {
		return nil
	}
	for index := range shop.offers {
		offer := &shop.offers[index]
		if offer.Item != nil && offer.Item.ID == number {
			return &items.Stack{Item: offer.good.Item, Count: offer.good.Gives}
		}
		for place := range offer.Costs {
			if offer.Costs[place].ID == number {
				return &offer.good.Costs[place]
			}
		}
	}
	return nil
}
