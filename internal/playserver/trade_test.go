package playserver

import (
	"slices"
	"strings"
	"testing"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/trade"
)

var tradeFeatures = append(slices.Clone(talkFeatures), playv1alpha1.Feature_FEATURE_TRADE)

func TestTrade(t *testing.T) { bothWays(t, testTrade) }

func testTrade(t *testing.T, way string) {
	harness := startTalks(t, way)
	player, _, told := harness.talking(tradeFeatures)
	merchant := uint32(0)
	find := func(message *playv1alpha1.ServerMessage) bool {
		for _, thing := range message.GetSight().GetThings() {
			if thing.GetName() == "merchant" {
				merchant = thing.GetId()
			}
		}
		return merchant != 0
	}
	if !slices.ContainsFunc(told, find) {
		player.until("the merchant", find)
	}
	open := func(request uint32) *playv1alpha1.Trade {
		t.Helper()
		player.send(talk(request, merchant))
		window := player.until("the window", func(message *playv1alpha1.ServerMessage) bool { return message.GetTrade() != nil }).GetTrade()
		player.done(request)
		return window
	}
	window := open(4)
	if !window.GetIsStart() || window.GetHasMore() || window.GetThing() != merchant || window.GetTitle() != "merchant" || len(window.GetOffers()) < 6 {
		t.Fatal(window)
	}
	sword := window.GetOffers()[0]
	if sword.GetPrice() != 120_000 || sword.GetItem().GetName() != "sword" || sword.GetItem().GetCount() != 1 || sword.GetIsLimited() || !sword.GetItem().GetIdentified() {
		t.Fatal(sword)
	}
	accept := func(request, offer, count uint32, price uint64) {
		player.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Accept{Accept: &playv1alpha1.Accept{Request: request, Offer: offer, Count: count, Price: price}}})
	}
	accept(5, sword.GetId(), 1, sword.GetPrice())
	line := player.until("the words", func(message *playv1alpha1.ServerMessage) bool { return message.GetLine() != nil }).GetLine()
	if line.GetThing() != merchant || line.GetKind() != playv1alpha1.Line_KIND_TOLD || line.GetText() != "Come back with money." {
		t.Fatal(line)
	}
	player.turnedDown(5, playv1alpha1.Refused_REASON_TOO_LITTLE_MONEY)
	accept(6, sword.GetId(), 1, sword.GetPrice()-1)
	player.turnedDown(6, playv1alpha1.Refused_REASON_PRICE_CHANGED)
	player.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Sell{Sell: &playv1alpha1.Sell{Request: 7, Thing: merchant, Item: 1000}}})
	player.turnedDown(7, playv1alpha1.Refused_REASON_GONE)
	player.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_EndTrade{EndTrade: &playv1alpha1.EndTrade{Request: 8}}})
	player.done(8)
	accept(9, sword.GetId(), 1, sword.GetPrice())
	player.turnedDown(9, playv1alpha1.Refused_REASON_GONE)
	// The numbers go on, also when the character comes back on this connection.
	last := window.GetOffers()[len(window.GetOffers())-1].GetId()
	player.send(leave(10))
	player.characters(10)
	player.send(enter(11, 1))
	merchant = 0
	player.until("the merchant", find)
	if again := open(12); again.GetOffers()[0].GetId() <= last {
		t.Fatal(again.GetOffers()[0], last)
	}
}

func TestTradeNeedsItsFeature(t *testing.T) {
	t.Parallel()
	harness := startTalks(t, "")
	alone := harness.connect()
	alone.send(hello(append(slices.Clone(itemFeatures), playv1alpha1.Feature_FEATURE_TRADE)...))
	if told := alone.next().GetHello().GetFeatures(); slices.Contains(told, playv1alpha1.Feature_FEATURE_TRADE) {
		t.Fatal(told)
	}
	player, woman, _ := harness.talking(talkFeatures)
	player.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Sell{Sell: &playv1alpha1.Sell{Request: 4, Thing: woman.GetId(), Item: 1}}})
	player.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
}

// The largest window comes in parts that all fit, and nothing is left out.
func TestLargestWindow(t *testing.T) {
	t.Parallel()
	long, words := strings.Repeat("n", items.MostNameBytes), strings.Repeat("t", items.MostTextBytes)
	change := &game.TradeChange{Thing: 1, IsStart: true, Title: long}
	for number := range uint32(1500) {
		offer := game.OfferState{Number: number + 1, Price: play.MaximumPrice, IsLimited: true, Left: items.MostCount}
		switch number % 3 {
		case 0:
			offer.Item = &game.ItemState{ID: number + 1, View: items.View{Name: long, Plural: long, Image: long, Count: 1}}
			offer.Costs = make([]game.ItemState, play.MaximumCosts)
			for index := range offer.Costs {
				offer.Costs[index] = *offer.Item
			}
		case 1:
			offer.Spell = &game.SpellState{Number: number + 1, Spell: &items.Spell{Name: long, Text: words, Image: long}}
		default:
			offer.Service = &trade.Service{Kind: "something new", Name: long, Text: words}
		}
		change.Offers = append(change.Offers, offer)
	}
	for number := range uint32(1000) {
		change.Prices = append(change.Prices, game.PriceState{Item: number + 1, Price: 1}, game.PriceState{Item: number + 1, Offer: 3, Price: 2}, game.PriceState{Item: number + 1, Offer: 6, Price: 3})
	}
	for number := range uint32(3000) {
		change.Gone, change.NoPrices = append(change.Gone, number+1), append(change.NoPrices, number+1)
	}
	messages := tradeMessages(&game.Update{Trade: change, TradeEnded: true})
	if messages[0].GetTradeEnded() == nil {
		t.Fatal(messages[0])
	}
	offers, prices, gone, noPrices, lastItem := 0, 0, 0, 0, uint32(0)
	for index, message := range messages[1:] {
		if _, err := play.EncodeServer(message); err != nil {
			t.Fatal(err) // It also looks at the size.
		}
		trade := message.GetTrade()
		if trade.GetIsStart() != (index == 0) || trade.GetHasMore() != (index < len(messages)-2) {
			t.Fatal(index, trade.GetIsStart(), trade.GetHasMore())
		}
		if len(trade.GetPrices()) > 0 {
			if first := trade.GetPrices()[0]; first.GetItem() == lastItem {
				t.Error("the prices of an item are in two messages")
			}
			lastItem = trade.GetPrices()[len(trade.GetPrices())-1].GetItem()
		}
		offers, prices, gone, noPrices = offers+len(trade.GetOffers()), prices+len(trade.GetPrices()), gone+len(trade.GetOffersGone()), noPrices+len(trade.GetPricesGone())
	}
	if offers != 1500 || prices != 3000 || gone != 3000 || noPrices != 3000 {
		t.Fatal(offers, prices, gone, noPrices)
	}
}

// Nothing that is too large for a message keeps the server busy for ever.
func TestTooLargeForAWindow(t *testing.T) {
	t.Parallel()
	change := &game.TradeChange{Thing: 1, Offers: []game.OfferState{{Number: 1, Spell: &game.SpellState{Number: 1, Spell: &items.Spell{Name: "bolt", Image: strings.Repeat("n", 1<<17)}}}}}
	for number := range uint32(play.MaximumPrices + 1) {
		change.Prices = append(change.Prices, game.PriceState{Item: 1, Offer: number, Price: 1})
	}
	if messages := tradeMessages(&game.Update{Trade: change}); len(messages) > 3 {
		t.Error(len(messages))
	}
}
