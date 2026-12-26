package main

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

// itemHelp says what can be done with things and items.
const itemHelp = `With what lies about: things, take THING [COUNT], takeall THING, open THING, close.
With items: items, get ITEM [COUNT] and put ITEM [COUNT] for what is open, drop ITEM [COUNT], dropmoney COPPER, wear ITEM [SLOT],
takeoff ITEM, bag ITEM GROUP, useitem ITEM [ON-ITEM], useitem ITEM on THING or on X Y, examine ITEM,
dye ITEM COLOUR POT, with the number of the colour that examine shows. THING and ITEM are numbers. Slots and groups have the names of the protocol.`

// belongings is what the client knows about items. The mutex of the picture
// protects it.
type belongings struct {
	// lying has the items, chests and corpses in sight.
	lying    map[uint32]*playv1alpha1.Thing
	carried  map[uint32]*playv1alpha1.Item
	contents map[uint32]*playv1alpha1.Item
	open     uint32
	money    *playv1alpha1.Money
	load     *playv1alpha1.Load
	done     uint32 // the newest request that has worked
	dyed     uint32 // the item that was dyed last
	// isWhole: all that the server says about what the character carries was
	// told. It comes after what is in sight, in one or more messages.
	isWhole bool
}

// hearItems takes in a message about items. The caller has the mutex.
func (client *client) hearItems(message *playv1alpha1.ServerMessage) {
	take := func(all map[uint32]*playv1alpha1.Item, isStart bool, items []*playv1alpha1.Item, gone []uint32) {
		if isStart {
			clear(all)
		}
		for _, item := range items {
			all[item.GetId()] = item
		}
		for _, id := range gone {
			delete(all, id)
		}
	}
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ServerMessage_Inventory:
		take(client.carried, kind.Inventory.GetIsStart(), kind.Inventory.GetItems(), kind.Inventory.GetGone())
		client.isWhole = !kind.Inventory.GetHasMore()
		client.money, client.load = cmp.Or(kind.Inventory.GetMoney(), client.money), cmp.Or(kind.Inventory.GetLoad(), client.load)
	case *playv1alpha1.ServerMessage_Contents:
		client.open = kind.Contents.GetThing()
		take(client.contents, kind.Contents.GetIsStart(), kind.Contents.GetItems(), kind.Contents.GetGone())
	case *playv1alpha1.ServerMessage_Closed:
		client.open = 0
		clear(client.contents)
		fmt.Fprintln(client.output, "What was open is closed.")
	case *playv1alpha1.ServerMessage_ItemDetails:
		details := kind.ItemDetails
		client.done = details.GetRequest()
		fmt.Fprintf(client.output, "Worth %d copper. %s\n", details.GetCopper(), details.GetDescription())
		for _, fact := range details.GetFacts() {
			if text, isText := fact.GetValue().(*playv1alpha1.Fact_Text); isText {
				fmt.Fprintf(client.output, "  %s: %s\n", fact.GetName(), text.Text)
			} else {
				fmt.Fprintf(client.output, "  %s: %d\n", fact.GetName(), fact.GetNumber())
			}
		}
		for number, takes := range details.GetLook().GetTakes() {
			fmt.Fprintf(client.output, "  colour %d is %s and takes %s\n", number+1, colourOf(details.GetLook(), uint32(number+1)), shortName(takes, "TAKES_"))
		}
	case *playv1alpha1.ServerMessage_Dyed:
		client.done, client.dyed = kind.Dyed.GetRequest(), kind.Dyed.GetItem()
		fmt.Fprintf(client.output, "It is %d now.\n", client.dyed)
	case *playv1alpha1.ServerMessage_Reading:
		fmt.Fprintf(client.output, "%s: %s\n", kind.Reading.GetTitle(), kind.Reading.GetText())
	case *playv1alpha1.ServerMessage_Done:
		client.done = kind.Done.GetRequest()
	}
}

// colourOf writes the colour that has a number in a look, such as #ae3029.
func colourOf(look *playv1alpha1.ItemLook, number uint32) string {
	for _, part := range look.GetParts() {
		if index := slices.Index(part.GetNumbers(), number); index >= 0 && part.GetColours()[index] != 0 {
			return fmt.Sprintf("#%06x", part.GetColours()[index]&0xffffff)
		}
	}
	return "as in the picture"
}

// shortName leaves out what all names of an enum begin with.
func shortName(value fmt.Stringer, prefix string) string {
	return strings.ToLower(strings.TrimPrefix(value.String(), prefix))
}

func describeItem(item *playv1alpha1.Item) string {
	name := item.GetName()
	if item.GetCount() > 1 {
		name = fmt.Sprint(item.GetCount(), " ", cmp.Or(item.GetPlural(), name))
	}
	if item.GetGivenName() != "" {
		name += fmt.Sprintf(" called %q", item.GetGivenName())
	}
	notes := []string{fmt.Sprint(item.GetGrams(), " g")}
	note := func(says bool, text string) {
		if says {
			notes = append(notes, text)
		}
	}
	note(item.GetCopper() > 0, fmt.Sprint(item.GetCopper(), " copper"))
	note(item.GetWorn() != 0, "worn: "+shortName(item.GetWorn(), "SLOT_"))
	note(item.GetWorn() == 0 && item.GetFits() != 0, "fits: "+shortName(item.GetFits(), "SLOT_"))
	note(item.GetUse() != 0, "use: "+shortName(item.GetUse(), "ITEM_USE_"))
	note(!item.GetIdentified() && item.GetCopper() == 0, "not identified")
	note(item.GetIsMagical(), "magical")
	note(item.GetCurse() != 0, shortName(item.GetCurse(), "CURSE_"))
	note(item.GetIsLit(), "lit")
	note(item.GetCannotBeDropped(), "cannot be dropped")
	note(item.GetIsUnusable(), "unusable")
	for index, dye := range item.GetDyes() {
		note(dye != "", fmt.Sprintf("colour %d dyed %s", index+1, dye))
	}
	note(item.GetDye() != nil, fmt.Sprintf("dyes with %s, #%06x", item.GetDye().GetName(), item.GetDye().GetColour()&0xffffff))
	if bag := item.GetBag(); bag != nil {
		note(true, fmt.Sprintf("a bag that leaves %d %% of the weight", bag.GetWeightPercent()))
		note(bag.GetUsedFor() != 0, "used for: "+shortName(bag.GetUsedFor(), "ITEM_GROUP_"))
	}
	return name + " (" + strings.Join(notes, ", ") + ")"
}

func (client *client) showItems(all map[uint32]*playv1alpha1.Item) {
	for _, id := range slices.Sorted(maps.Keys(all)) {
		fmt.Fprintf(client.output, "  %d: %s\n", id, describeItem(all[id]))
	}
}

// showWhole shows what the character carries once all of it was told.
func (client *client) showWhole() error {
	late := time.After(patience)
	for {
		client.mu.Lock()
		isThere, isWhole := client.arrived != nil, client.isWhole || !client.serverHasItems
		if isThere && isWhole {
			client.showInventory()
		}
		client.mu.Unlock()
		if !isThere {
			return errNotThere
		}
		if isWhole {
			return nil
		}
		select {
		case <-client.news:
		case <-client.ended:
			return errBroke
		case <-late:
			return errors.New("the server does not answer")
		}
	}
}

func (client *client) showInventory() {
	fmt.Fprintf(client.output, "You carry %d copper and %d items, %d g of %d g:\n", client.money.GetCopper(), len(client.carried), client.load.GetGrams(), client.load.GetLimitGrams())
	client.showItems(client.carried)
	if client.open != 0 {
		fmt.Fprintf(client.output, "Open is %d, with %d items:\n", client.open, len(client.contents))
		client.showItems(client.contents)
	}
}

func (client *client) showThings() {
	for _, id := range slices.Sorted(maps.Keys(client.lying)) {
		thing := client.lying[id]
		count := ""
		if thing.GetCount() > 1 {
			count = fmt.Sprint(thing.GetCount(), " ")
		}
		if thing.GetOthers() > 0 {
			count += fmt.Sprintf("(and %d others) ", thing.GetOthers())
		}
		at := spotOf(thing.GetPosition())
		fmt.Fprintf(client.output, "  %d: %s %s%s at tile %d,%d on level %d%s\n", id, shortName(thing.GetKind(), "KIND_"), count, thing.GetName(), at.at.Tile().X, at.at.Tile().Y, at.level, client.distance(at))
	}
}

// numbered finds a value of an enum by its name.
func numbered(values map[string]int32, prefix, name string) (int32, error) {
	value, isKnown := values[prefix+strings.ToUpper(name)]
	if !isKnown {
		return 0, fmt.Errorf("%q is not known", name)
	}
	return value, nil
}

var (
	errItemUsage = errors.New("type help for the commands")
	errNotThere  = errors.New("you are not in the world")
)

// handle does the commands about items. It says whether it was one.
func (client *client) handle(words []string) (bool, error) {
	number := func(index int) uint32 {
		if index >= len(words) {
			return 0
		}
		value, _ := strconv.ParseUint(words[index], 10, 32)
		return uint32(value)
	}
	word := func(index int) string {
		if index >= len(words) {
			return ""
		}
		return words[index]
	}
	first, second := number(1), number(2)
	var message playv1alpha1.ClientMessage
	var set func(request uint32)
	needsNumber := true
	switch words[0] {
	case "help":
		fmt.Fprintln(client.output, itemHelp)
		fmt.Fprintln(client.output, fightHelp)
		fmt.Fprintln(client.output, talkHelp)
		fmt.Fprintln(client.output, tradeHelp)
		fmt.Fprintln(client.output, seenHelp)
		return true, nil
	case "seen":
		return true, client.showSeen()
	case "items":
		return true, client.showWhole()
	case "things":
		client.mu.Lock()
		defer client.mu.Unlock()
		if client.arrived == nil {
			return true, errNotThere
		}
		client.showThings()
		return true, nil
	case "take":
		take := &playv1alpha1.Take{What: &playv1alpha1.Take_Thing{Thing: first}, Count: second}
		message.Message, set = &playv1alpha1.ClientMessage_Take{Take: take}, func(request uint32) { take.Request = request }
	case "get":
		take := &playv1alpha1.Take{What: &playv1alpha1.Take_Item{Item: first}, Count: second}
		message.Message, set = &playv1alpha1.ClientMessage_Take{Take: take}, func(request uint32) { take.Request = request }
	case "takeall":
		all := &playv1alpha1.TakeAll{Thing: first}
		message.Message, set = &playv1alpha1.ClientMessage_TakeAll{TakeAll: all}, func(request uint32) { all.Request = request }
	case "drop":
		drop := &playv1alpha1.Drop{Item: first, Count: second}
		message.Message, set = &playv1alpha1.ClientMessage_Drop{Drop: drop}, func(request uint32) { drop.Request = request }
	case "dropmoney":
		drop := &playv1alpha1.DropMoney{Copper: uint64(first)}
		message.Message, set = &playv1alpha1.ClientMessage_DropMoney{DropMoney: drop}, func(request uint32) { drop.Request = request }
	case "put":
		client.mu.Lock()
		put := &playv1alpha1.Put{Item: first, Thing: client.open, Count: second}
		client.mu.Unlock()
		if put.GetThing() == 0 {
			return true, errors.New("nothing is open")
		}
		message.Message, set = &playv1alpha1.ClientMessage_Put{Put: put}, func(request uint32) { put.Request = request }
	case "wear":
		wear := &playv1alpha1.Wear{Item: first}
		if word(2) != "" {
			slot, err := numbered(playv1alpha1.Slot_value, "SLOT_", word(2))
			if err != nil {
				return true, err
			}
			wear.Slot = playv1alpha1.Slot(slot)
		}
		message.Message, set = &playv1alpha1.ClientMessage_Wear{Wear: wear}, func(request uint32) { wear.Request = request }
	case "takeoff":
		off := &playv1alpha1.TakeOff{Item: first}
		message.Message, set = &playv1alpha1.ClientMessage_TakeOff{TakeOff: off}, func(request uint32) { off.Request = request }
	case "bag":
		group, err := numbered(playv1alpha1.ItemGroup_value, "ITEM_GROUP_", word(2))
		if err != nil {
			return true, err
		}
		bag := &playv1alpha1.UseBag{Item: first, Group: playv1alpha1.ItemGroup(group)}
		message.Message, set = &playv1alpha1.ClientMessage_UseBag{UseBag: bag}, func(request uint32) { bag.Request = request }
	case "useitem":
		use := &playv1alpha1.UseItem{Item: first}
		switch {
		case second != 0:
			use.On = &playv1alpha1.UseItem_OnItem{OnItem: second}
		case word(2) == "on" && len(words) == 4:
			use.On = &playv1alpha1.UseItem_OnThing{OnThing: number(3)}
		case word(2) == "on":
			var x, y int32
			if _, err := fmt.Sscan(word(3)+" "+word(4), &x, &y); err != nil {
				return true, errItemUsage
			}
			client.mu.Lock()
			use.On = &playv1alpha1.UseItem_OnTile{OnTile: &playv1alpha1.TilePlace{Arrival: client.arrived.GetArrival(), Level: client.level, X: x, Y: y}}
			client.mu.Unlock()
		}
		message.Message, set = &playv1alpha1.ClientMessage_UseItem{UseItem: use}, func(request uint32) { use.Request = request }
	case "examine":
		examine := &playv1alpha1.Examine{Item: first}
		message.Message, set = &playv1alpha1.ClientMessage_Examine{Examine: examine}, func(request uint32) { examine.Request = request }
	case "dye":
		client.mu.Lock()
		dye := &playv1alpha1.Dye{Item: first, Number: second, Pot: number(3), Count: client.carried[first].GetCount()}
		client.mu.Unlock()
		if min(dye.GetNumber(), dye.GetPot(), dye.GetCount()) == 0 {
			return true, errItemUsage
		}
		message.Message, set = &playv1alpha1.ClientMessage_Dye{Dye: dye}, func(request uint32) { dye.Request = request }
	case "open":
		open := &playv1alpha1.Open{Thing: first}
		message.Message, set = &playv1alpha1.ClientMessage_Open{Open: open}, func(request uint32) { open.Request = request }
	case "close":
		client.mu.Lock()
		closing := &playv1alpha1.Close{Thing: client.open}
		client.mu.Unlock()
		if closing.GetThing() == 0 {
			return true, errors.New("nothing is open")
		}
		needsNumber = false
		message.Message, set = &playv1alpha1.ClientMessage_Close{Close: closing}, func(request uint32) { closing.Request = request }
	default:
		return false, nil
	}
	client.mu.Lock()
	isThere, knows := client.arrived != nil, client.serverHasItems
	client.mu.Unlock()
	switch {
	case !knows:
		return true, errors.New("this server has no items")
	case !isThere:
		return true, errors.New("you are not in the world")
	case needsNumber && first == 0:
		return true, errItemUsage
	}
	if err := client.ask(func() bool { return client.done == client.request }, func(request uint32) *playv1alpha1.ClientMessage {
		set(request)
		return &message
	}); err != nil {
		return true, err
	}
	fmt.Fprintln(client.output, "Done.")
	if words[0] != "examine" {
		client.mu.Lock()
		defer client.mu.Unlock()
		client.showInventory()
	}
	return true, nil
}

// speed is how fast the character walks from a step on.
type speed struct {
	from   uint32
	walker walk.Walker
}

// walkerFor returns the rule for a step. The caller has the mutex.
func (picture *picture) walkerFor(number uint32) walk.Walker {
	walker := picture.walker
	for _, speed := range picture.speeds {
		if speed.from <= number {
			walker = speed.walker
		}
	}
	return walker
}
