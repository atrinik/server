package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
)

const tradeHelp = `With traders, after a talk has opened the window: offers, buy OFFER [COUNT] [ITEM] with ITEM for a service that needs one,
buy OFFER OPTION=VALUE ... for a look, sell ITEM [COUNT], leaveshop. Prices are in copper for one.`

// shop is what the client knows of the trade window. The mutex of the picture
// protects it.
type shop struct {
	// trader is whose window is open, or 0.
	trader uint32
	offers map[uint32]*playv1alpha1.Offer
	prices map[uint32][]*playv1alpha1.Price // by item
	// hasAllOffers: all parts of the list were told.
	hasAllOffers bool
}

// hearTrade takes in a message about the trade window. The caller has the mutex.
func (client *client) hearTrade(message *playv1alpha1.ServerMessage) {
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ServerMessage_Characters, *playv1alpha1.ServerMessage_Arrived:
		client.trader = 0
	case *playv1alpha1.ServerMessage_TradeEnded:
		client.trader = 0
		fmt.Fprintln(client.output, "The trade window is closed.")
	case *playv1alpha1.ServerMessage_Inventory:
		for _, item := range kind.Inventory.GetGone() {
			delete(client.prices, item)
		}
	case *playv1alpha1.ServerMessage_Trade:
		trade := kind.Trade
		if trade.GetIsStart() {
			client.trader, client.offers, client.prices = trade.GetThing(), make(map[uint32]*playv1alpha1.Offer), make(map[uint32][]*playv1alpha1.Price)
			fmt.Fprintf(client.output, "%s trades with you.\n", trade.GetTitle())
		}
		for _, offer := range trade.GetOffers() {
			client.offers[offer.GetId()] = offer
		}
		for _, id := range trade.GetOffersGone() {
			delete(client.offers, id)
		}
		for _, id := range trade.GetPricesGone() {
			delete(client.prices, id)
		}
		for _, price := range trade.GetPrices() {
			delete(client.prices, price.GetItem())
		}
		for _, price := range trade.GetPrices() {
			client.prices[price.GetItem()] = append(client.prices[price.GetItem()], price)
		}
		client.hasAllOffers = !trade.GetHasMore()
	}
}

// inCopper writes a price, which is in thousandths of a coin.
func inCopper(price uint64) string {
	return strconv.FormatFloat(float64(price)/1000, 'f', -1, 64)
}

func (client *client) showOffers() {
	fmt.Fprintf(client.output, "%s offers:\n", client.names[client.trader])
	for _, id := range slices.Sorted(maps.Keys(client.offers)) {
		offer := client.offers[id]
		what, price := "", inCopper(offer.GetPrice())+" copper"
		switch gets := offer.GetGets().(type) {
		case *playv1alpha1.Offer_Item:
			what = describeItem(gets.Item)
		case *playv1alpha1.Offer_Spell:
			what = "the spell " + gets.Spell.GetName()
		case *playv1alpha1.Offer_Service:
			what = "service: " + gets.Service.GetName()
			if gets.Service.GetForItem() {
				price = "a price for each item"
			}
		}
		if offers := offer.GetService().GetOffers(); offers != nil {
			what += " (" + describeOffers(offers) + ")"
		}
		for _, cost := range offer.GetCosts() {
			price += " and " + describeItem(cost)
		}
		if offer.GetIsLimited() {
			price += fmt.Sprintf(", %d left", offer.GetStock())
		}
		fmt.Fprintf(client.output, "  %d: %s for %s\n", id, what, price)
	}
	for _, id := range slices.Sorted(maps.Keys(client.prices)) {
		for _, price := range client.prices[id] {
			if price.GetOffer() == 0 {
				fmt.Fprintf(client.output, "  buys %d: %s for %s copper\n", id, client.carried[id].GetName(), inCopper(price.GetPrice()))
			} else {
				fmt.Fprintf(client.output, "  %d for %d: %s for %s copper\n", price.GetOffer(), id, client.carried[id].GetName(), inCopper(price.GetPrice()))
			}
		}
	}
}

// priceOf is what the window shows for one of an item, for a service or, with 0,
// to sell it. Without a price it is 0, and the server says no.
func (client *client) priceOf(item, offer uint32) uint64 {
	for _, price := range client.prices[item] {
		if price.GetOffer() == offer {
			return price.GetPrice()
		}
	}
	return 0
}

// handleTrade does the commands about trade. It says whether it was one.
func (client *client) handleTrade(words []string) (bool, error) {
	switch words[0] {
	case "offers", "buy", "sell", "leaveshop":
	default:
		return false, nil
	}
	words, choices, err := cutChoices(words)
	if err == nil && len(choices) > 0 && words[0] != "buy" {
		err = errItemUsage
	}
	if err != nil {
		return true, err
	}
	var numbers [3]uint32
	for index, word := range words[1:min(len(words), 4)] {
		value, err := strconv.ParseUint(word, 10, 32)
		if err != nil {
			return true, errItemUsage
		}
		numbers[index] = uint32(value)
	}
	client.mu.Lock()
	trader := client.trader
	client.mu.Unlock()
	if trader == 0 {
		return true, errors.New("no trade window is open")
	}
	if err := client.waitFor(patience, func() bool { return client.hasAllOffers || client.trader == 0 }); err != nil {
		return true, err
	}
	var message func(request uint32) *playv1alpha1.ClientMessage
	client.mu.Lock()
	switch words[0] {
	case "offers":
		client.showOffers()
		client.mu.Unlock()
		return true, nil
	case "buy":
		accept := &playv1alpha1.Accept{Offer: numbers[0], Count: max(numbers[1], 1), Item: numbers[2], Price: client.offers[numbers[0]].GetPrice(), Choices: choices}
		if accept.GetItem() != 0 {
			accept.Price = client.priceOf(accept.GetItem(), accept.GetOffer())
		}
		message = func(request uint32) *playv1alpha1.ClientMessage {
			accept.Request = request
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Accept{Accept: accept}}
		}
	case "sell":
		sell := &playv1alpha1.Sell{Thing: trader, Item: numbers[0], Count: numbers[1], Price: client.priceOf(numbers[0], 0)}
		message = func(request uint32) *playv1alpha1.ClientMessage {
			sell.Request = request
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Sell{Sell: sell}}
		}
	case "leaveshop":
		client.trader = 0
		message = func(request uint32) *playv1alpha1.ClientMessage {
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_EndTrade{EndTrade: &playv1alpha1.EndTrade{Request: request}}}
		}
	}
	client.mu.Unlock()
	if (words[0] == "buy" || words[0] == "sell") && numbers[0] == 0 {
		return true, errItemUsage
	}
	if err := client.ask(func() bool { return client.done == client.request }, message); err != nil {
		return true, err
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	fmt.Fprintf(client.output, "Done. You have %d copper.\n", client.money.GetCopper())
	return true, nil
}
