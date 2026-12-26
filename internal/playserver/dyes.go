package playserver

import (
	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/items"
)

// dyeRequest translates a request to dye an item. It returns nil if the message
// is something else.
func dyeRequest(message *playv1alpha1.ClientMessage) *game.Request {
	kind, isDye := message.GetMessage().(*playv1alpha1.ClientMessage_Dye)
	if !isDye {
		return nil
	}
	dye := kind.Dye
	return &game.Request{Number: dye.GetRequest(), Act: game.Dye, Pot: dye.GetPot(), Item: dye.GetItem(), Colour: int64(dye.GetNumber()), Count: int64(dye.GetCount())}
}

// dyePot returns nil for whatever is no pot.
func dyePot(pot items.Pot) *playv1alpha1.DyePot {
	if pot == (items.Pot{}) {
		return nil
	}
	return &playv1alpha1.DyePot{Name: pot.Name, Colour: uint32(pot.Colour), ForMetal: pot.IsForMetal}
}

// dyeColours are those of so many dyes, or nothing if none has one.
func dyeColours(view *items.View, count int) []uint32 {
	if view.DyeColours == (items.View{}).DyeColours {
		return nil
	}
	colours := make([]uint32, count)
	for index := range colours {
		colours[index] = uint32(view.DyeColours[index])
	}
	return colours
}

// itemLook returns nil for what has no picture when it is worn.
func itemLook(shown *items.Shown) *playv1alpha1.ItemLook {
	if shown == nil {
		return nil
	}
	look := &playv1alpha1.ItemLook{}
	for index := range shown.Parts {
		part := &shown.Parts[index]
		one := &playv1alpha1.ItemPart{Slot: playv1alpha1.Slot(part.Slot), Name: part.Name}
		for area := range part.Count {
			one.Colours = append(one.Colours, uint32(part.Colours[area]))
			one.Numbers = append(one.Numbers, uint32(part.Numbers[area]))
		}
		look.Parts = append(look.Parts, one)
	}
	for _, takes := range shown.Takes {
		look.Takes = append(look.Takes, playv1alpha1.ItemLook_Takes(takes))
	}
	return look
}
