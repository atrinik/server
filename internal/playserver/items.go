package playserver

import (
	"math"
	"slices"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/world"
	"google.golang.org/protobuf/proto"
)

// itemRequest translates a request about items. It returns nil if the message is
// something else.
func itemRequest(message *playv1alpha1.ClientMessage) *game.Request {
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ClientMessage_Take:
		take := kind.Take
		return &game.Request{Number: take.GetRequest(), Act: game.Take, Thing: take.GetThing(), Item: take.GetItem(), Count: int64(take.GetCount())}
	case *playv1alpha1.ClientMessage_TakeAll:
		return &game.Request{Number: kind.TakeAll.GetRequest(), Act: game.TakeAll, Thing: kind.TakeAll.GetThing()}
	case *playv1alpha1.ClientMessage_Drop:
		return &game.Request{Number: kind.Drop.GetRequest(), Act: game.Drop, Item: kind.Drop.GetItem(), Count: int64(kind.Drop.GetCount())}
	case *playv1alpha1.ClientMessage_DropMoney:
		return &game.Request{Number: kind.DropMoney.GetRequest(), Act: game.DropCash, Count: int64(min(kind.DropMoney.GetCopper(), math.MaxInt64))}
	case *playv1alpha1.ClientMessage_Put:
		put := kind.Put
		return &game.Request{Number: put.GetRequest(), Act: game.Put, Thing: put.GetThing(), Item: put.GetItem(), Count: int64(put.GetCount())}
	case *playv1alpha1.ClientMessage_Wear:
		return &game.Request{Number: kind.Wear.GetRequest(), Act: game.Wear, Item: kind.Wear.GetItem(), Slot: items.Slot(byteOf(kind.Wear.GetSlot()))}
	case *playv1alpha1.ClientMessage_TakeOff:
		return &game.Request{Number: kind.TakeOff.GetRequest(), Act: game.TakeOff, Item: kind.TakeOff.GetItem()}
	case *playv1alpha1.ClientMessage_UseBag:
		return &game.Request{Number: kind.UseBag.GetRequest(), Act: game.UseBag, Item: kind.UseBag.GetItem(), Group: items.Group(byteOf(kind.UseBag.GetGroup()))}
	case *playv1alpha1.ClientMessage_UseItem:
		use := kind.UseItem
		tile := use.GetOnTile()
		return &game.Request{Number: use.GetRequest(), Act: game.UseItem, Item: use.GetItem(), OnItem: use.GetOnItem(), OnThing: use.GetOnThing(),
			OnTile: tile != nil, Arrival: tile.GetArrival(), Tile: game.Tile{Level: tile.GetLevel(), X: tile.GetX(), Y: tile.GetY()}}
	case *playv1alpha1.ClientMessage_Examine:
		return &game.Request{Number: kind.Examine.GetRequest(), Act: game.Examine, Item: kind.Examine.GetItem()}
	case *playv1alpha1.ClientMessage_Open:
		return &game.Request{Number: kind.Open.GetRequest(), Act: game.Open, Thing: kind.Open.GetThing()}
	case *playv1alpha1.ClientMessage_Close:
		return &game.Request{Number: kind.Close.GetRequest(), Act: game.Close, Thing: kind.Close.GetThing()}
	}
	return nil
}

// byteOf is a value of an enum. One that is too large for any slot or group
// stays an unknown one.
func byteOf[Enum ~int32](value Enum) uint8 {
	if value < 0 || value > math.MaxUint8 {
		return math.MaxUint8
	}
	return uint8(value)
}

// ask hands a request to the game.
func (connection *connection) ask(request *game.Request) *ending {
	switch {
	case !connection.hasItems:
		return connection.unexpected()
	case !connection.isThere:
		return connection.late()
	case connection.waitingRequests >= play.MaximumItemRequests:
		connection.server.limited("item-requests")
		return endTooMany
	}
	connection.waitingRequests++
	connection.visit.Ask(*request)
	return nil
}

// answered lets the game go on after an answer was sent. If the player wants to
// leave and nothing from before that waits any more, it is time now.
func (connection *connection) answered() *ending {
	if end := connection.countAnswer(); end != nil || connection.visit == nil {
		return end
	}
	connection.visit.Answered()
	return nil
}

func (connection *connection) countAnswer() *ending {
	connection.waitingRequests--
	if connection.leaving != nil && connection.departure == nil {
		if connection.beforeLeaving--; connection.beforeLeaving <= 0 {
			return connection.leaveOrWait()
		}
	}
	return nil
}

// askToLeave leaves once all requests from before are answered.
func (connection *connection) askToLeave(wish *playv1alpha1.Leave) *ending {
	if connection.leaving != nil {
		return connection.unexpected()
	}
	connection.leaving, connection.beforeLeaving = wish, connection.waitingRequests
	if connection.waitingRequests == 0 {
		return connection.leaveOrWait()
	}
	return nil
}

// stay ends the waiting, if something waits under this number. Otherwise the
// answer may have been on its way.
func (connection *connection) stay(wish *playv1alpha1.Stay) *ending {
	if connection.leaving.GetRequest() != wish.GetRequest() && connection.entering.GetRequest() != wish.GetRequest() {
		return nil
	}
	connection.stopWaitingToLeave()
	return connection.refuseRequest(wish.GetRequest(), playv1alpha1.Refused_REASON_STAYED, 0)
}

// mostListBytes is how large one part of a list of items is at most, with room
// for the rest of the message.
const mostListBytes = play.MaximumServerMessageBytes - 4<<10

// parts splits a list of items, and of those that are gone, into messages. There
// is always at least one.
func parts(states []game.ItemState, gone []uint32, add func(items []*playv1alpha1.Item, gone []uint32, hasMore bool)) {
	for {
		var part []*playv1alpha1.Item
		bytes := 0
		for len(states) > 0 && len(part) < play.MaximumItems {
			next := item(&states[0])
			if bytes += proto.Size(next) + 8; bytes > mostListBytes {
				break
			}
			part, states = append(part, next), states[1:]
		}
		count := min(len(gone), play.MaximumGone)
		if bytes > mostListBytes/2 {
			count = 0 // They follow.
		}
		hasMore := len(states) > 0 || len(gone) > count
		add(part, gone[:count], hasMore)
		if gone = gone[count:]; !hasMore {
			return
		}
	}
}

// size32 is a number as large as its field can hold.
func size32(value int64) uint32 { return uint32(min(max(value, 0), math.MaxUint32)) }

func item(state *game.ItemState) *playv1alpha1.Item {
	message := &playv1alpha1.Item{
		Id: state.ID, Count: max(size32(state.Count), 1), Name: state.Name, Plural: state.Plural, GivenName: state.GivenName,
		Group: playv1alpha1.ItemGroup(state.Group), Image: state.Image, Animation: state.Animation, Grams: size32(state.Grams),
		Worn: playv1alpha1.Slot(state.Worn), Fits: playv1alpha1.Slot(state.Fits), Use: playv1alpha1.ItemUse(state.Use),
		Identified: state.IsIdentified, QualityPercent: uint32(state.Quality), ConditionPercent: uint32(state.Condition), IsMagical: state.IsMagical,
		IsLit: state.IsLit, CannotBeDropped: state.CannotBeDropped, IsUnusable: state.IsUnusable, Copper: uint64(state.Copper),
	}
	switch {
	case state.IsDamned:
		message.Curse = playv1alpha1.Item_CURSE_DAMNED
	case state.IsCursed:
		message.Curse = playv1alpha1.Item_CURSE_CURSED
	}
	message.Dyes = dyes(&state.View)
	message.DyeColours, message.Dye = dyeColours(&state.View, len(message.GetDyes())), dyePot(state.Pot)
	if state.BagPercent > 0 {
		message.Bag = &playv1alpha1.Bag{WeightPercent: uint32(state.BagPercent), OnlyFor: playv1alpha1.ItemGroup(state.BagOnlyFor), UsedFor: playv1alpha1.ItemGroup(state.BagUsedFor)}
	}
	return message
}

// dyes are the names of the dyes up to the last one. An empty one before it
// means that this colour is not dyed.
func dyes(view *items.View) []string {
	last := len(view.Dyes)
	for last > 0 && view.Dyes[last-1] == "" {
		last--
	}
	return slices.Clone(view.Dyes[:last])
}

// itemMessages says what an update has about items and the own state.
func itemMessages(update *game.Update, places *world.World) []*playv1alpha1.ServerMessage {
	var messages []*playv1alpha1.ServerMessage
	if inventory := update.Inventory; inventory != nil {
		isFirst := true
		parts(inventory.Items, inventory.Gone, func(items []*playv1alpha1.Item, gone []uint32, hasMore bool) {
			message := &playv1alpha1.Inventory{IsStart: isFirst && inventory.IsStart, HasMore: hasMore, Items: items, Gone: gone}
			if isFirst {
				for _, group := range inventory.Groups {
					message.Groups = append(message.Groups, &playv1alpha1.GroupWeight{Group: playv1alpha1.ItemGroup(group.Group), BagSlots: uint32(group.BagSlots),
						Grams: size32(group.Grams), GramsWithBags: size32(group.WithBags)})
				}
				if money := inventory.Money; money != nil {
					message.Money = &playv1alpha1.Money{Copper: uint64(money.Copper), Grams: size32(money.Grams)}
				}
				if load := inventory.Load; load != nil {
					message.Load = &playv1alpha1.Load{Grams: size32(load.Grams), LimitGrams: size32(load.Limit)}
				}
			}
			isFirst = false
			messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Inventory{Inventory: message}})
		})
	}
	messages = append(messages, ownMessages(update, places)...)
	if update.Closed != 0 {
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Closed{Closed: &playv1alpha1.Closed{Thing: update.Closed}}})
	}
	if contents := update.Contents; contents != nil {
		isStart := contents.IsStart
		parts(contents.Items, contents.Gone, func(items []*playv1alpha1.Item, gone []uint32, hasMore bool) {
			messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Contents{Contents: &playv1alpha1.Contents{
				Thing: contents.Thing, IsStart: isStart, HasMore: hasMore, Items: items, Gone: gone}}})
			isStart = false
		})
	}
	return append(messages, talkMessages(update)...)
}

// answerMessages says what came of a request that has worked.
func answerMessages(answer *game.Answer) []*playv1alpha1.ServerMessage {
	if details := answer.Details; details != nil {
		message := &playv1alpha1.ItemDetails{Request: answer.Request, Item: answer.Item, Description: details.Description, Copper: uint64(details.Copper), Facts: facts(details.Facts),
			Look: itemLook(answer.Look)}
		return []*playv1alpha1.ServerMessage{{Message: &playv1alpha1.ServerMessage_ItemDetails{ItemDetails: message}}}
	}
	if answer.Dyed != 0 {
		return []*playv1alpha1.ServerMessage{{Message: &playv1alpha1.ServerMessage_Dyed{Dyed: &playv1alpha1.Dyed{Request: answer.Request, Item: answer.Dyed}}}}
	}
	var messages []*playv1alpha1.ServerMessage
	if answer.Text != "" {
		for _, part := range items.Parts(answer.Text) {
			messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Reading{
				Reading: &playv1alpha1.Reading{Request: answer.Request, Title: answer.Title, Text: part}}})
		}
	}
	return append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Done{Done: &playv1alpha1.Done{Request: answer.Request}}})
}

// refusals has the words of the protocol, and the labels in the metrics.
var refusals = [items.RefusalCount]struct {
	reason playv1alpha1.Refused_Reason
	label  string
}{
	items.Gone:           {playv1alpha1.Refused_REASON_GONE, "gone"},
	items.OutOfReach:     {playv1alpha1.Refused_REASON_OUT_OF_REACH, "out-of-reach"},
	items.TooHeavy:       {playv1alpha1.Refused_REASON_TOO_HEAVY, "too-heavy"},
	items.TooManyItems:   {playv1alpha1.Refused_REASON_TOO_MANY_ITEMS, "too-many-items"},
	items.CannotDrop:     {playv1alpha1.Refused_REASON_CANNOT_DROP, "cannot-drop"},
	items.CannotWear:     {playv1alpha1.Refused_REASON_CANNOT_WEAR, "cannot-wear"},
	items.LevelTooLow:    {playv1alpha1.Refused_REASON_LEVEL_TOO_LOW, "level-too-low"},
	items.Cursed:         {playv1alpha1.Refused_REASON_CURSED, "cursed"},
	items.NoBagSlot:      {playv1alpha1.Refused_REASON_NO_BAG_SLOT, "no-bag-slot"},
	items.NotForGroup:    {playv1alpha1.Refused_REASON_NOT_FOR_GROUP, "not-for-group"},
	items.CannotUse:      {playv1alpha1.Refused_REASON_CANNOT_USE, "cannot-use"},
	items.Locked:         {playv1alpha1.Refused_REASON_LOCKED, "locked"},
	items.Trapped:        {playv1alpha1.Refused_REASON_TRAPPED, "trapped"},
	items.NotPossible:    {playv1alpha1.Refused_REASON_NOT_POSSIBLE, "not-possible"},
	items.CannotPut:      {playv1alpha1.Refused_REASON_CANNOT_PUT, "cannot-put"},
	items.NotYours:       {playv1alpha1.Refused_REASON_NOT_YOURS, "not-yours"},
	items.NoTarget:       {playv1alpha1.Refused_REASON_NO_TARGET, "no-target"},
	items.WrongTarget:    {playv1alpha1.Refused_REASON_WRONG_TARGET, "wrong-target"},
	items.NothingToShoot: {playv1alpha1.Refused_REASON_NOTHING_TO_SHOOT, "nothing-to-shoot"},
	items.NothingToSay:   {playv1alpha1.Refused_REASON_NOTHING_TO_SAY, "nothing-to-say"},
	items.NotUnderstood:  {playv1alpha1.Refused_REASON_NOT_UNDERSTOOD, "not-understood"},
	items.TooLittleMoney: {playv1alpha1.Refused_REASON_TOO_LITTLE_MONEY, "too-little-money"},
	items.MissingItems:   {playv1alpha1.Refused_REASON_MISSING_ITEMS, "missing-items"},
	items.SoldOut:        {playv1alpha1.Refused_REASON_SOLD_OUT, "sold-out"},
	items.PriceChanged:   {playv1alpha1.Refused_REASON_PRICE_CHANGED, "price-changed"},
	items.NotTaken:       {playv1alpha1.Refused_REASON_NOT_TAKEN, "not-taken"},
	items.AlreadyKnown:   {playv1alpha1.Refused_REASON_ALREADY_KNOWN, "already-known"},
	items.Interrupted:    {playv1alpha1.Refused_REASON_INTERRUPTED, "interrupted"},
	items.TooLittleMana:  {playv1alpha1.Refused_REASON_TOO_LITTLE_MANA, "too-little-mana"},
	items.NoAmmunition:   {playv1alpha1.Refused_REASON_NO_AMMUNITION, "no-ammunition"},
	items.CannotDye:      {playv1alpha1.Refused_REASON_CANNOT_DYE, "cannot-dye"},
	items.TooWet:         {playv1alpha1.Refused_REASON_TOO_WET, "too-wet"},
	items.WeatherCalled:  {playv1alpha1.Refused_REASON_WEATHER_CALLED, "weather-called"},
	items.NoWeatherHere:  {playv1alpha1.Refused_REASON_NO_WEATHER_HERE, "no-weather-here"},
	items.SameDye:        {playv1alpha1.Refused_REASON_SAME_DYE, "same-dye"},
	items.LookNotOffered: {playv1alpha1.Refused_REASON_LOOK_NOT_OFFERED, "look-not-offered"},
	items.SameLook:       {playv1alpha1.Refused_REASON_SAME_LOOK, "same-look"},
	items.NotPierced:     {playv1alpha1.Refused_REASON_NOT_PIERCED, "not-pierced"},
}

// sendAnswer answers a request about items.
func (connection *connection) sendAnswer(answer *game.Answer) *ending {
	if end := connection.writeAnswer(answer); end != nil {
		return end
	}
	return connection.answered()
}

func (connection *connection) writeAnswer(answer *game.Answer) *ending {
	if answer.Refusal != items.None {
		return connection.refuseRequest(answer.Request, refusals[answer.Refusal].reason, time.Duration(answer.RetrySeconds)*time.Second)
	}
	for _, message := range answerMessages(answer) {
		if end := connection.send(message); end != nil {
			return end
		}
	}
	return nil
}

// sendLater answers shots and spells that have waited. The game has gone on
// with other requests meanwhile.
func (connection *connection) sendLater(answers []game.Answer) *ending {
	for index := range answers {
		if end := connection.writeAnswer(&answers[index]); end != nil {
			return end
		}
		if end := connection.countAnswer(); end != nil || connection.visit == nil {
			return end
		}
	}
	return nil
}

var pileKinds = [...]playv1alpha1.Thing_Kind{game.LooseItem: playv1alpha1.Thing_KIND_ITEM, game.Chest: playv1alpha1.Thing_KIND_CHEST, game.Corpse: playv1alpha1.Thing_KIND_CORPSE}
