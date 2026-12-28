package playserver

import (
	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/looks"
	"github.com/atrinik/server/internal/trade"
	"github.com/atrinik/server/internal/world"
	"google.golang.org/protobuf/proto"
)

// tradeRequest translates a request about the trade window. It returns nil if
// the message is something else.
func tradeRequest(message *playv1alpha1.ClientMessage) *game.Request {
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ClientMessage_Accept:
		accept := kind.Accept
		return &game.Request{Number: accept.GetRequest(), Act: game.Accept, Offer: accept.GetOffer(), Count: int64(accept.GetCount()), Price: int64(accept.GetPrice()), Item: accept.GetItem(),
			Choices: looks.Pairs(accept.GetChoices())}
	case *playv1alpha1.ClientMessage_Sell:
		sell := kind.Sell
		return &game.Request{Number: sell.GetRequest(), Act: game.Sell, Thing: sell.GetThing(), Item: sell.GetItem(), Count: int64(sell.GetCount()), Price: int64(sell.GetPrice())}
	case *playv1alpha1.ClientMessage_EndTrade:
		return &game.Request{Number: kind.EndTrade.GetRequest(), Act: game.EndTrade}
	}
	return nil
}

var serviceKinds = map[string]playv1alpha1.Service_Kind{trade.EndWeakness: playv1alpha1.Service_KIND_END_WEAKNESS, trade.Identify: playv1alpha1.Service_KIND_IDENTIFY,
	trade.Wash: playv1alpha1.Service_KIND_WASH, trade.ChangeLook: playv1alpha1.Service_KIND_LOOK, trade.Pierce: playv1alpha1.Service_KIND_PIERCE}

var spellAims = map[string]playv1alpha1.Spell_Aim{items.AimLine: playv1alpha1.Spell_AIM_LINE, items.AimPlayer: playv1alpha1.Spell_AIM_PLAYER}

// tradeMessages says what an update has about the trade window.
func tradeMessages(update *game.Update) []*playv1alpha1.ServerMessage {
	var messages []*playv1alpha1.ServerMessage
	if update.TradeEnded {
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_TradeEnded{TradeEnded: &playv1alpha1.TradeEnded{}}})
	}
	change := update.Trade
	if change == nil {
		return messages
	}
	offers, gone, prices, noPrices := change.Offers, change.Gone, change.Prices, change.NoPrices
	for isFirst := true; ; isFirst = false {
		message := &playv1alpha1.Trade{Thing: change.Thing, IsStart: isFirst && change.IsStart}
		if message.GetIsStart() {
			message.Title = change.Title
		}
		message.OffersGone, gone = split(gone, play.MaximumGone)
		message.PricesGone, noPrices = split(noPrices, play.MaximumGone)
		bytes := proto.Size(message)
		for len(offers) > 0 && len(message.Offers) < play.MaximumOffers {
			next := offer(&offers[0])
			if bytes += proto.Size(next) + 8; bytes > mostListBytes && len(message.Offers) > 0 {
				break
			}
			message.Offers, offers = append(message.Offers, next), offers[1:]
		}
		if len(offers) == 0 && bytes < mostListBytes/2 {
			for len(prices) > 0 {
				// All prices of an item are in the same message.
				count := 1
				for count < len(prices) && prices[count].Item == prices[0].Item {
					count++
				}
				if len(message.Prices)+count > play.MaximumPrices && len(message.Prices) > 0 {
					break
				}
				for _, price := range prices[:count] {
					message.Prices = append(message.Prices, &playv1alpha1.Price{Item: price.Item, Offer: price.Offer, Price: uint64(price.Price)})
				}
				prices = prices[count:]
			}
		}
		message.HasMore = len(offers)+len(gone)+len(prices)+len(noPrices) > 0
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Trade{Trade: message}})
		if !message.GetHasMore() {
			return messages
		}
	}
}

func split(all []uint32, most int) (first, rest []uint32) {
	count := min(len(all), most)
	return all[:count], all[count:]
}

func offer(state *game.OfferState) *playv1alpha1.Offer {
	message := &playv1alpha1.Offer{Id: state.Number, Price: uint64(state.Price), IsLimited: state.IsLimited}
	if state.IsLimited {
		message.Stock = size32(state.Left)
	}
	for index := range state.Costs {
		message.Costs = append(message.Costs, item(&state.Costs[index]))
	}
	switch {
	case state.Item != nil:
		message.Gets = &playv1alpha1.Offer_Item{Item: item(state.Item)}
	case state.Spell != nil:
		message.Gets = &playv1alpha1.Offer_Spell{Spell: spell(state.Spell)}
	default:
		service := state.Service
		message.Gets = &playv1alpha1.Offer_Service{Service: &playv1alpha1.Service{Kind: serviceKinds[service.Kind], Name: service.Name, Description: service.Text,
			ForItem: service.IsForItem(), Offers: world.OffersOf(state.People)}}
	}
	return message
}
