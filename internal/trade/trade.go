// Package trade has the rules for buying, selling and services: what somebody
// offers, what is left of it, and what it costs. It knows nothing of places, and
// moves nothing by itself: whatever does something returns a new items.Carried,
// so that all of it counts or nothing.
package trade

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"

	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/story"
)

// Trade is what the world says about what somebody sells, buys and does.
// docs/WORLD_TRADE.md in atrinik/content explains the fields. No player may learn
// what is not in a Good that they can see.
type Trade struct {
	Offers []Offer  `json:"offers"`
	Random []Random `json:"random_offers"`
	// Refills is after how many seconds the whole stock is made anew.
	Refills   int64    `json:"refills_every_seconds"`
	Buys      Buys     `json:"buys"`
	BuysItems []Wanted `json:"buys_items"`

	groups []items.Group
	fixed  []*Good
}

// Offer is something that is always offered.
type Offer struct {
	ID       string         `json:"id"`
	Item     string         `json:"item"`
	Fields   map[string]any `json:"fields"`
	Spell    string         `json:"spell"`
	Service  *Service       `json:"service"`
	Price    int64          `json:"price"`
	PerLevel int64          `json:"price_per_player_level"`
	// FreeUpTo is the last level that pays nothing.
	FreeUpTo int64  `json:"free_up_to_player_level"`
	Costs    []Cost `json:"costs"`
	// Gives is how many of the item one gets each time, 1 if it is not there.
	Gives *int64            `json:"gives"`
	If    []story.Condition `json:"if"`
	amount
}

// amount is how many there are when the stock is new. Without any there is no
// end to it.
type amount struct {
	Stock *int64 `json:"stock"`
	Least *int64 `json:"stock_least"`
	Most  *int64 `json:"stock_most"`
}

// Random is a treasure list from which goods are made.
type Random struct {
	List          string `json:"list"`
	Level         int64  `json:"level"`
	Times         int64  `json:"times"`
	IsPlain       bool   `json:"has_no_artifacts"`
	IsWhatWasMade bool   `json:"is_what_was_made"`
	amount
}

// Service is something that is done for the player.
type Service struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Text string `json:"text"`
	// Items is "one" if the player picks an item for it.
	Items string `json:"items"`
	// FeedsUpTo is in points of food.
	FeedsUpTo int64 `json:"feeds_up_to"`
	// Place is what is pierced, by the name of its slot.
	Place string `json:"place"`
}

// The kinds of services.
const (
	EndWeakness     = "end_weakness"
	Identify        = "identify"
	RemoveCurse     = "remove_curse"
	RemoveDamnation = "remove_damnation"
	CureDisease     = "cure_disease"
	CurePoison      = "cure_poison"
	Feed            = "feed"
	Wash            = "wash"
	ChangeLook      = "change_look"
	Pierce          = "pierce"
)

// IsForItem says that the player has to pick an item for it.
func (service *Service) IsForItem() bool {
	return (service.Kind == Identify || service.Kind == Wash) && service.Items == "one"
}

// Suits says that a service for an item does something for this one, as far as
// its player can see.
func (service *Service) Suits(stack *items.Stack) bool {
	return !stack.IsUnusable() && (service.Kind == Wash && stack.IsDyed() || service.Kind == Identify && !stack.IsIdentified())
}

// Cost is an item that has to be paid.
type Cost struct {
	Item  string `json:"item"`
	Named string `json:"named"`
	Count int64  `json:"count"`
}

// Buys is what is bought from players, and for how much of its worth.
type Buys struct {
	Groups  []string `json:"groups"`
	Percent int64    `json:"percent"`
}

// Wanted is an item that is bought for a price of its own.
type Wanted struct {
	Item  string `json:"item"`
	Price int64  `json:"price"`
}

const (
	inCoin = 1000
	// mostTimes and mostSeconds keep numbers within reason, and mostGoods what
	// one character can offer.
	mostTimes   = 1000
	mostSeconds = 30 * 24 * 60 * 60
	mostGoods   = 1000
	mostPerOne  = 1 << 38
	mostCosts   = 16
	mostFood    = 1000000
)

// Read reads the fields of a definition.
func Read(data []byte) (*Trade, error) {
	var document struct {
		Fields *Trade `json:"fields"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	if document.Fields == nil {
		return nil, errors.New("a definition has no fields")
	}
	return document.Fields, nil
}

// Items calls visit for each item that is offered, asked for or wanted.
func (trade *Trade) Items(visit func(definition string)) {
	for index := range trade.Offers {
		if offer := &trade.Offers[index]; offer.Item != "" {
			visit(offer.Item)
		}
		for _, cost := range trade.Offers[index].Costs {
			visit(cost.Item)
		}
	}
	for _, wanted := range trade.BuysItems {
		visit(wanted.Item)
	}
}

// Prepare gets ready what is always offered, and finds mistakes in the world.
func (trade *Trade) Prepare(book *story.Book) error {
	catalog, seen := book.Catalog, make(map[string]bool)
	if trade.Refills < 0 || trade.Refills > mostSeconds || trade.Buys.Percent < 0 || trade.Buys.Percent > 100 || len(trade.Offers) > mostGoods {
		return errors.New("a number is out of range")
	}
	for index := range trade.Offers {
		offer := &trade.Offers[index]
		if offer.ID == "" || seen[offer.ID] {
			return fmt.Errorf("the offer %q is there twice, or has no name", offer.ID)
		}
		seen[offer.ID] = true
		good := &Good{ID: offer.ID, If: offer.If, Gives: 1, price: offer.Price, perLevel: offer.PerLevel, freeUpTo: offer.FreeUpTo}
		if min(offer.Price, offer.PerLevel, offer.FreeUpTo) < 0 || max(offer.Price, offer.PerLevel, offer.FreeUpTo) > mostPerOne || !offer.isRight() || len(offer.Costs) > mostCosts {
			return fmt.Errorf("the offer %q has a number out of range", offer.ID)
		}
		if err := book.CheckConditions(offer.If); err != nil {
			return fmt.Errorf("the offer %q: %w", offer.ID, err)
		}
		if offer.Gives != nil {
			if good.Gives = *offer.Gives; good.Gives < 1 || good.Gives > items.MostCount || offer.Item == "" {
				return fmt.Errorf("the offer %q gives a number that nobody can get", offer.ID)
			}
		}
		gets := 0
		if offer.Item != "" {
			gets++
			given := book.Given(offer.Item, offer.Fields, 1, nil)[0]
			if good.Item = given.Item; good.Item.IsMoney() || !good.Item.CanBeOwned() {
				return fmt.Errorf("the offer %q is for something that nobody can buy", offer.ID)
			}
		}
		if offer.Spell != "" {
			gets++
			if good.Spell = catalog.Spell(offer.Spell); good.Spell == nil {
				return fmt.Errorf("the spell %q is missing", offer.Spell)
			}
		}
		if offer.Service != nil {
			gets++
			service := *offer.Service
			if service.FeedsUpTo < 0 || service.FeedsUpTo > mostFood {
				return fmt.Errorf("the offer %q feeds more than anybody can eat", offer.ID)
			}
			service.Name, service.Text = items.Short(service.Name), items.Cut(service.Text, items.MostTextBytes)
			good.Service = &service
			if _, isPierced := items.PiercedSlot(service.Place); isPierced != (service.Kind == Pierce) || service.Place != "" && !isPierced {
				return fmt.Errorf("the offer %q pierces no place that needs it", offer.ID)
			}
			if service.Kind == Wash && !service.IsForItem() {
				return fmt.Errorf("the offer %q washes no item", offer.ID)
			}
			if service.IsForItem() && len(offer.Costs) > 0 {
				return fmt.Errorf("the offer %q is for an item and costs items too", offer.ID)
			}
		}
		if gets != 1 {
			return fmt.Errorf("the offer %q does not give one thing", offer.ID)
		}
		for _, cost := range offer.Costs {
			item := book.Given(cost.Item, named(cost.Named), 1, nil)[0].Item
			if cost.Count < 1 || cost.Count > items.MostCount || !item.CanPay() {
				return fmt.Errorf("the offer %q costs something that nobody can pay with", offer.ID)
			}
			good.Costs = append(good.Costs, items.Stack{Item: item, Count: cost.Count})
		}
		trade.fixed = append(trade.fixed, good)
	}
	for index := range trade.Random {
		one := &trade.Random[index]
		if !catalog.HasList(one.List) || one.Times < 0 || one.Times > mostTimes || !one.isRight() {
			return fmt.Errorf("the treasure list %q is missing, or a number for it is out of range", one.List)
		}
	}
	for _, name := range trade.Buys.Groups {
		group := items.GroupNamed(name)
		if group == items.NoGroup {
			return fmt.Errorf("the group %q is missing", name)
		}
		trade.groups = append(trade.groups, group)
	}
	for _, wanted := range trade.BuysItems {
		if !catalog.Knows(wanted.Item) || wanted.Price < 0 || wanted.Price > mostPerOne {
			return fmt.Errorf("%q, which somebody buys, is missing, or its price is out of range", wanted.Item)
		}
	}
	return nil
}

func named(name string) map[string]any {
	if name == "" {
		return nil
	}
	return map[string]any{"name": name}
}

func (amount *amount) isRight() bool {
	for _, one := range [...]*int64{amount.Stock, amount.Least, amount.Most} {
		if one != nil && (*one < 0 || *one > items.MostCount) {
			return false
		}
	}
	return amount.Least == nil && amount.Most == nil || amount.Least != nil && amount.Most != nil && *amount.Least <= *amount.Most
}

func (amount *amount) isLimited() bool { return amount.Stock != nil || amount.Least != nil }

func (amount *amount) pick(random *rand.Rand) int64 {
	if amount.Stock != nil {
		return *amount.Stock
	}
	if amount.Least != nil {
		return *amount.Least + random.Int64N(*amount.Most-*amount.Least+1)
	}
	return 0
}

// EndsWeakness says that this is a priest.
func (trade *Trade) EndsWeakness() bool {
	return slices.ContainsFunc(trade.fixed, func(good *Good) bool { return good.Service != nil && good.Service.Kind == EndWeakness })
}

// Good is something that is offered now: an item, a spell or a service. Only
// Stock.Take changes one.
type Good struct {
	// ID is the name that the world gives it, or empty for what was made at
	// random.
	ID      string
	Item    *items.Item
	Spell   *items.Spell
	Service *Service
	// Gives is how many of Item one gets for each that is paid.
	Gives int64
	// If says who is offered it.
	If []story.Condition
	// Costs is what it costs beside its price.
	Costs           []items.Stack
	IsLimited       bool
	Left            int64
	price, perLevel int64 // in copper
	freeUpTo        int64
}

// Price is what one costs somebody of a level, in thousandths of a copper coin.
// A service for an item costs so much for each of a stack.
func (good *Good) Price(level int64) int64 {
	if level <= good.freeUpTo {
		return 0
	}
	return min((good.price+good.perLevel*max(min(level, inCoin), 0))*inCoin, items.MostPrice)
}

// IsThere says that there is one left, or no end to them.
func (good *Good) IsThere() bool { return !good.IsLimited || good.Left > 0 }

// Stock is what somebody has. The goods are pointers: whatever is new is another
// one, and what is always offered stays the same one.
type Stock struct {
	*Trade
	Goods []*Good
	// Version is another one after each change.
	Version       uint64
	hasConditions bool
}

// NewStock makes the first stock.
func (trade *Trade) NewStock(catalog *items.Catalog, random *rand.Rand) *Stock {
	stock := &Stock{Trade: trade}
	for index, good := range trade.fixed {
		mine := *good
		mine.IsLimited = trade.Offers[index].isLimited()
		stock.hasConditions = stock.hasConditions || len(mine.If) > 0
		stock.Goods = append(stock.Goods, &mine)
	}
	stock.Refill(catalog, random)
	return stock
}

// HasConditions says that an offer can come or go while nothing is traded.
func (stock *Stock) HasConditions() bool { return stock.hasConditions }

// Refill makes the whole stock anew. What is left of the old one is gone.
func (stock *Stock) Refill(catalog *items.Catalog, random *rand.Rand) {
	stock.Version++
	stock.Goods = slices.Clone(stock.Goods[:len(stock.fixed)])
	for index, good := range stock.Goods {
		good.Left = stock.Offers[index].pick(random)
	}
	for index := range stock.Random {
		one := &stock.Random[index]
		roll := catalog.Roll
		if one.IsPlain {
			roll = catalog.RollPlain
		}
		for range one.Times {
			for _, found := range roll(one.List, one.Level, random) {
				if found.Item == nil || found.Item.IsMoney() {
					continue
				}
				item := found.Item.Identified()
				worth := item.Worth()
				if worth == 0 || !item.CanBeOwned() || len(stock.Goods) >= mostGoods {
					continue // Cursed, for example.
				}
				made := &Good{Item: item, Gives: 1, price: worth, IsLimited: one.IsWhatWasMade || one.isLimited(), Left: found.Count}
				if !one.IsWhatWasMade {
					made.Left = one.pick(random)
				}
				stock.add(made)
			}
		}
	}
}

// add puts equal goods together that were made at random.
func (stock *Stock) add(made *Good) {
	for _, good := range stock.Goods[len(stock.fixed):] {
		if good.IsLimited == made.IsLimited && good.Item.IsSame(made.Item) {
			good.Left = min(good.Left+made.Left, items.MostCount)
			return
		}
	}
	stock.Goods = append(stock.Goods, made)
}

// Take takes so many away that somebody has bought.
func (stock *Stock) Take(good *Good, count int64) {
	if good.IsLimited {
		good.Left -= count
		stock.Version++
	}
}

// Bid is what a player gets for one of a stack, in thousandths of a copper coin,
// or 0 if nobody here takes it. It says no more than the player can see.
func (trade *Trade) Bid(stack *items.Stack) int64 {
	if !stack.CanBeTraded() || stack.IsKnownToBeCursed() {
		return 0
	}
	for _, wanted := range trade.BuysItems {
		if stack.LooksLike(wanted.Item) {
			return wanted.Price * inCoin
		}
	}
	if slices.Contains(trade.groups, stack.Group()) {
		return min(stack.Worth()*trade.Buys.Percent*(inCoin/100), items.MostPrice)
	}
	return 0
}

// Pay takes away what so many of a good cost at a price for one that the player
// has seen.
func (good *Good) Pay(carried *items.Carried, price, count int64) (*items.Carried, items.Refusal) {
	if good.IsLimited && good.Left < count {
		return carried, items.SoldOut
	}
	copper := items.ToPay(price, count)
	if copper > carried.Money {
		return carried, items.TooLittleMoney
	}
	after := carried.WithMoney(-copper)
	for index := range good.Costs {
		// Both numbers are small enough for this.
		paid, hasAll := after.PayWith(good.Costs[index].Item, good.Costs[index].Count*count)
		if !hasAll {
			return carried, items.MissingItems
		}
		after = paid
	}
	return after, items.None
}

// Buy takes the offer so many times, pays for it and takes the items, or does
// nothing.
func (good *Good) Buy(carried *items.Carried, keys *items.NewKeys, price, count int64) (*items.Carried, items.Refusal) {
	if count > items.MostCount/good.Gives {
		return carried, items.TooManyItems
	}
	after, refusal := good.Pay(carried, price, count)
	if refusal == items.None {
		after, refusal = after.Take(keys, good.Item, count*good.Gives)
	}
	if refusal != items.None {
		return carried, refusal
	}
	return after, items.None
}

// Sell gives away so many of a stack for a price for one, or does nothing. Count
// 0, or more than there are, means all.
func Sell(carried *items.Carried, key uint64, price, count int64) (*items.Carried, items.Refusal) {
	after, sold, refusal := carried.Remove(key, count)
	if refusal != items.None {
		return carried, refusal
	}
	copper := items.ToGet(price, sold.Count)
	switch {
	case copper < 1:
		return carried, items.NotTaken
	case after.Money > items.MostMoney-copper:
		return carried, items.TooManyItems
	}
	return after.WithMoney(copper), items.None
}
