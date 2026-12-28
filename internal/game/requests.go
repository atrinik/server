package game

import (
	"slices"

	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/looks"
	"github.com/atrinik/server/internal/weather"
)

const (
	// MostRequests is how many requests may wait for an answer.
	MostRequests = 16
	// burnTicks is how often a lamp that is lit burns down a little.
	burnTicks = 10 * ticksPerSecond
	// startLevel is the level of a new character.
	startLevel = 1
)

// Act is what a player wants to do with an item, or in a fight.
type Act uint8

// The acts.
const (
	Take         Act = iota // a Thing from the ground, or an Item out of what is open
	TakeAll                 // out of Thing, which is open
	Drop                    // Item
	DropCash                // Count copper
	Put                     // Item into Thing, which is open
	Wear                    // Item in Slot
	TakeOff                 // Item
	UseBag                  // Item for Group
	UseItem                 // Item, by itself or on OnItem
	Examine                 // Item
	Open                    // Thing
	Close                   // Thing
	Aim                     // at Thing or nobody, to Attack or not
	Shoot                   // at Thing, in Direction or at the target
	Cast                    // Spell, the same
	SetQuickSlot            // Item or Spell or nothing in Quick
	Talk                    // to Thing
	AnswerTalk              // Choice of Speech, or in own words
	EndTalk
	Accept   // Count of Offer for Price each, for Item if it is a service for one
	Sell     // Count of Item to Thing for Price each
	EndTrade // whatever is open
	Rest     // sit Down after LastStep, or stand up
	Dye      // the colour with the number Colour of one of Item, with Pot
)

// Request is something that a player wants to do. All numbers are those of the
// visit.
type Request struct {
	Number      uint32
	Act         Act
	Thing, Item uint32
	// Count 0, or more than there are, means all.
	Count  int64
	Slot   items.Slot
	Group  items.Group
	OnItem uint32
	// OnItem, OnThing or OnTile is what to use the item on, if anything. Arrival
	// is the one whose tiles are meant.
	OnThing uint32
	OnTile  bool
	Arrival uint32
	Tile    Tile
	Attack  bool
	// Spell is the number of one that the character knows. Direction counts like a
	// facing, if HasDirection.
	Spell        uint32
	Direction    uint8
	HasDirection bool
	Quick        uint8
	// Speech is the number of what is answered, and Choice that of the answer.
	Speech, Choice uint32
	IsTyped        bool
	// Offer is the number of an offer. Price is for one, in thousandths of a
	// copper coin, as the player has seen it.
	Offer uint32
	Price int64
	// Choices are what is to change of a look.
	Choices looks.Choices
	Down    bool
	// Pot is the number of a pot of dye. Count is then the size of the stack of
	// Item, as the player has seen it.
	Pot    uint32
	Colour int64
	// LastStep is the last one that was made before the request.
	LastStep uint32
}

// Answer is what came of a request.
type Answer struct {
	Request uint32
	Refusal items.Refusal
	// Details are for Examine, about Item.
	Item    uint32
	Details *items.Details
	// Look is what others would see of it, if the page can show that.
	Look *items.Shown
	// Dyed is the number of the item that Dye has coloured, by key.
	Dyed uint32
	key  uint64
	// Title and Text are what the player reads.
	Title, Text string
	// RetrySeconds is after how long the weather can be called, if it is too early.
	RetrySeconds uint32
}

// ItemState is what a player is told of a stack.
type ItemState struct {
	ID uint32
	items.View
}

// Inventory is what has changed about what the player carries. What is nil has
// not changed.
type Inventory struct {
	IsStart bool
	Items   []ItemState
	Gone    []uint32
	Groups  []GroupState
	Money   *MoneyState
	Load    *LoadState
}

// GroupState is what the items of a group weigh.
type GroupState struct {
	Group    items.Group
	BagSlots int
	items.GroupLoad
}

// MoneyState is the money that the player has.
type MoneyState struct{ Copper, Grams int64 }

// LoadState is what everything weighs.
type LoadState struct{ Grams, Limit int64 }

// Contents is what has changed in what is open.
type Contents struct {
	Thing   uint32
	IsStart bool
	Items   []ItemState
	Gone    []uint32
}

// told is a stack as a player was told of it.
type told struct {
	id    uint32
	stack items.Stack
}

// opened is what a player has open.
type opened struct {
	thing uint32
	pile  *pile
	// isTold: the player has the list, as of version.
	isTold  bool
	version uint64
	stacks  []told
}

// holding is what a connection was told of what the player carries.
type holding struct {
	last uint32 // the highest number of an item
	// seesDyes: the page can show what an item is dyed with.
	seesDyes bool
	// looks is for pages that can dye items, or else nil.
	looks   *items.Looks
	carried *items.Carried
	stacks  []told
	load    items.Load
	// speeches is how many there were, and journal what is known of quests.
	speeches uint32
	// offers is how many offers in trade windows there were.
	offers  uint32
	journal journal
}

// Ask hands over a request. The game answers the next one only after Answered.
// The caller sees to it that no more than MostRequests wait.
func (visit *Visit) Ask(request Request) {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	visit.requests = append(visit.requests, request)
}

// Answered says that the answer to a request is on its way to the player.
func (visit *Visit) Answered() {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	visit.isAnswering = false
}

func (visit *Visit) takeRequest() *Request {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	if len(visit.requests) == 0 || visit.isAnswering {
		return nil
	}
	next := visit.requests[0]
	visit.requests = append(visit.requests[:0], visit.requests[1:]...)
	visit.isAnswering = true
	return &next
}

// handle does what players want with items. Each tick another one is first, so
// that nobody always gets what two want.
func (game *Game) handle() {
	game.tidy()
	game.restock()
	count := len(game.characters)
	for index := range count {
		game.contain(game.characters[(index+int(game.tick%uint32(count)))%count], game.serve)
	}
}

func (game *Game) serve(character *character) {
	character.answer = nil
	if view := &character.view; view.arrives {
		view.open = nil
	} else if view.open != nil && (view.open.pile.isGone() || !game.canReach(character, view.open.pile)) {
		view.closed, view.open = view.open.thing, nil
	}
	game.keepTalk(character)
	game.keepShop(character)
	if character.burning++; character.burning >= burnTicks {
		character.burning = 0
		character.carried = character.carried.BurnFor(&game.piles.keys, burnTicks/ticksPerSecond)
	}
	if character.visit != nil {
		if request := character.visit.takeRequest(); request != nil && (request.Act == Shoot || request.Act == Cast) {
			if isWaiting, refusal := game.wish(character, request); isWaiting {
				character.visit.Answered() // It holds up no other request.
			} else {
				character.answer = &Answer{Request: request.Number, Refusal: refusal}
			}
		} else if request != nil {
			answer := Answer{Request: request.Number}
			answer.Refusal = game.do(character, request, &answer)
			character.answer = &answer
		}
	}
	if character.weighed != character.carried {
		character.load = character.carried.Load()
		character.weighed = character.carried
	}
	// Load, snow and cold are told as one change, or the page would hear of only the last.
	game.setSpeed(character, character.slowness())
	if character.hero.geared != character.carried {
		game.embody(character)
	}
	game.keepSlots(character)
}

// itemOf returns the key of a stack that the player carries, or that is in what
// is open.
func itemOf(stacks []told, id uint32) uint64 {
	index := slices.IndexFunc(stacks, func(one told) bool { return one.id == id })
	if id == 0 || index < 0 {
		return 0 // No stack has this key.
	}
	return stacks[index].stack.Key
}

func (view *view) thing(id uint32) *shownPile {
	if view.arrives {
		return nil // The player is somewhere else by now.
	}
	index := slices.IndexFunc(view.piles, func(one shownPile) bool { return one.id == id })
	if index < 0 {
		return nil
	}
	return &view.piles[index]
}

// sees says whether a number is that of anything in sight, or of the player.
func (view *view) sees(id uint32) bool {
	return !view.arrives && (id == view.own || view.thing(id) != nil || slices.ContainsFunc(view.others, func(one other) bool { return one.newest.ID == id }))
}

// do does what a request asks for. Whatever moves is worked out first and then
// moved at once, so that a mistake can neither lose nor double it.
func (game *Game) do(character *character, request *Request, answer *Answer) items.Refusal {
	keys, carried, open := &game.piles.keys, character.carried, character.view.open
	key := itemOf(character.holding.stacks, request.Item)
	switch request.Act {
	case Aim:
		return game.aim(character, request)
	case Rest:
		return game.sit(character, request)
	case SetQuickSlot:
		return game.setQuickSlot(character, request, key)
	case Talk:
		return game.startTalk(character, request.Thing)
	case AnswerTalk:
		return game.answerTalk(character, request)
	case EndTalk:
		character.talk = nil
		return items.None
	case Accept:
		return game.accept(character, request)
	case Sell:
		return game.sell(character, request)
	case EndTrade:
		character.shop, character.shopEnded = nil, false
		return items.None
	case Open:
		return game.openPile(character, request.Thing)
	case Close:
		if open != nil && open.thing == request.Thing {
			character.view.open = nil
		}
		return items.None
	case Take:
		if request.Thing == 0 {
			if open == nil {
				return items.Gone
			}
			refusal := game.take(character, open.pile, itemOf(open.stacks, request.Item), request.Count)
			game.clearLooted(open.pile)
			return refusal
		}
		thing := character.view.thing(request.Thing)
		if thing == nil || thing.pile.chest != nil || thing.pile.find(thing.key) < 0 {
			return items.Gone
		}
		if !game.canReach(character, thing.pile) {
			return items.OutOfReach
		}
		return game.take(character, thing.pile, thing.key, request.Count)
	case TakeAll:
		if open == nil || open.thing != request.Thing {
			return items.Gone
		}
		refusal := game.takeAll(character, open.pile)
		game.clearLooted(open.pile)
		return refusal
	case Drop, Put:
		return game.putDown(character, request, key)
	case DropCash:
		if request.Count > carried.Money {
			return items.Gone
		}
		if !game.canDropHere(character) {
			return items.CannotDrop
		}
		after, at := carried.WithMoney(-request.Count), character.position()
		game.lay(game.heapAt(at), carried.Catalog.Money(), request.Count)
		character.carried = after
		return items.None
	case Examine:
		stack := carried.Find(key)
		if stack == nil && open != nil {
			seen, wanted := game.seesIn(character, open.pile), itemOf(open.stacks, request.Item)
			if index := slices.IndexFunc(seen, func(one items.Stack) bool { return one.Key == wanted }); index >= 0 {
				stack = &seen[index]
			}
		}
		if stack == nil {
			stack = character.shop.find(request.Item)
		}
		if stack == nil {
			return items.Gone
		}
		details := stack.Details()
		if stack.IsMoney() {
			details.Copper = stack.Count
		}
		answer.Item, answer.Details = request.Item, &details
		answer.Look = character.holding.looks.Show(stack)
		return items.None
	}

	var refusal items.Refusal
	after := carried
	switch request.Act {
	case Dye:
		after, answer.key, refusal = carried.Dye(keys, character.holding.looks, itemOf(character.holding.stacks, request.Pot), key, request.Colour, request.Count)
		if refusal == items.None {
			game.countDyes(false, 1)
		}
	case Wear:
		if game.isTooWet(character, key) {
			return items.TooWet
		}
		after, refusal = carried.Wear(keys, key, request.Slot, character.fighter.level)
		// This comes last, so that nobody pays for a hole that does not help.
		if stack := carried.Find(key); refusal == items.None && stack.Pierced() != "" && !character.isPierced(stack.Pierced()) {
			return items.NotPierced
		}
	case TakeOff:
		after, refusal = carried.TakeOff(key)
	case UseBag:
		after, refusal = carried.UseBag(keys, key, request.Group)
	case UseItem:
		// If something has come of the trigger, an item without a usual way is not
		// refused, nor is one that is gone by it.
		hasHappened, hasUse := false, false
		if stack := carried.Find(key); stack != nil {
			if trigger := game.options.World.Stories().ForUse(stack.Definition()); trigger != nil {
				said, came := game.useFor(character, request, trigger)
				if came == isOver {
					return said
				}
				hasHappened, hasUse = came == goesOn, request.OnThing == 0 && !request.OnTile && stack.HasUse(request.OnItem != 0)
				carried = character.carried
				after = carried
			}
		}
		switch {
		case request.OnItem != 0:
			after, refusal = carried.Refill(keys, key, itemOf(character.holding.stacks, request.OnItem))
		case request.OnThing == 0 && !request.OnTile:
			if stack := carried.Find(key); stack != nil {
				if call := weather.Calls[stack.Calls()]; call != 0 {
					var left uint32
					refusal, left = game.callWeather(character, key, call)
					answer.RetrySeconds = left
					return refusal
				}
				if held := stack.HeldSpell(); held.Spell != nil {
					return game.release(character, key, held)
				}
			}
			if game.isTooWet(character, key) {
				refusal = items.TooWet
				break
			}
			var used items.Used
			after, used, refusal = carried.Use(keys, key, character.fighter.level)
			answer.Title, answer.Text = used.Title, used.Text
			game.eat(character, used.Meal)
		case carried.Find(key) == nil || request.OnThing != 0 && !character.view.sees(request.OnThing) ||
			request.OnTile && (character.view.arrives || request.Arrival != character.view.arrival):
			refusal = items.Gone
		default:
			refusal = items.CannotUse
		}
		if hasHappened && (refusal == items.Gone || refusal == items.CannotUse && !hasUse) {
			refusal = items.None
		}
	}
	character.carried = after
	return refusal
}

func (game *Game) take(character *character, pile *pile, key uint64, count int64) items.Refusal {
	index := pile.find(key)
	if index < 0 {
		for _, find := range game.findsFor(character, pile) {
			if find.key == key && count > 0 && count < find.Items[0].Count {
				return items.NotPossible // It stays together.
			}
			if find.key == key {
				return game.takeFind(character, pile, find)
			}
		}
		return items.Gone
	}
	stack := &pile.stacks[index]
	if stack.isFixed {
		return items.NotPossible
	}
	left := character.leftOf(stack)
	if left <= 0 {
		return items.Gone
	}
	if count <= 0 || count > left || stack.IsMoney() {
		count = left
	}
	if stack.trigger != nil {
		return game.pickUp(character, pile, index, count)
	}
	after, refusal := character.carried.Take(&game.piles.keys, stack.Item, count)
	if refusal != items.None {
		return refusal
	}
	game.takeOut(pile, index, count)
	character.carried = after
	return items.None
}

func (game *Game) takeAll(character *character, pile *pile) items.Refusal {
	hasFound := false
	for _, find := range game.findsFor(character, pile) {
		hasFound = game.takeFind(character, pile, find) == items.None || hasFound
	}
	var started []uint64
	for index := range pile.stacks {
		if one := &pile.stacks[index]; one.trigger != nil && character.leftOf(one) > 0 {
			started = append(started, one.Key)
		}
	}
	// Refused is why the first of them stayed. If a trigger prevented it, there is
	// a text instead.
	refused, at := items.None, character.position()
	for _, key := range started {
		before := character.carried
		refusal := game.take(character, pile, key, 0)
		if character.position() != at {
			return items.None // That has sent the player elsewhere.
		}
		hasFound = hasFound || character.carried != before
		if refused == items.None {
			refused = refusal
		}
	}
	if len(started) > 0 && !slices.ContainsFunc(pile.stacks, func(one lying) bool { return one.trigger == nil && !one.isFixed }) {
		if hasFound {
			return items.None
		}
		return refused
	}
	if refusal := game.takeRest(character, pile); !hasFound {
		return refusal
	}
	return items.None
}

func (game *Game) takeRest(character *character, pile *pile) items.Refusal {
	all := make([]items.Stack, 0, len(pile.stacks))
	for index := range pile.stacks {
		if one := &pile.stacks[index]; !one.isFixed && one.trigger == nil {
			all = append(all, pile.stacks[index].Stack)
		}
	}
	if len(all) == 0 && len(pile.stacks) > 0 {
		return items.NotPossible
	}
	after, left, refusal := character.carried.TakeAll(&game.piles.keys, all)
	if refusal != items.None {
		return refusal
	}
	remains := make(map[uint64]int64, len(left))
	for _, stack := range left {
		remains[stack.Key] = stack.Count
	}
	character.carried = after
	for _, stack := range all {
		if taken := stack.Count - remains[stack.Key]; taken > 0 {
			game.takeOut(pile, pile.find(stack.Key), taken)
		}
	}
	return items.None
}

// canDropHere says whether something can lie where the character stands. In a
// secret passage it would give the passage away.
func (game *Game) canDropHere(character *character) bool {
	at := character.position()
	return !game.options.World.Level(at.Plane, at.Level).Cell(at.Tile()).Opaque && !game.isFull(at)
}

func (game *Game) putDown(character *character, request *Request, key uint64) items.Refusal {
	open, isPut := character.view.open, request.Act == Put
	stack := character.carried.Find(key)
	if stack == nil || isPut && (open == nil || open.thing != request.Thing) {
		return items.Gone
	}
	switch {
	case isPut && stack.StaysWithOwner():
		return items.CannotPut
	case !isPut && (stack.CannotDrop() || !stack.Vanishes() && !game.canDropHere(character)):
		return items.CannotDrop
	}
	after, taken, refusal := character.carried.Remove(key, request.Count)
	if refusal != items.None {
		character.carried = after // The player may have learnt something.
		return refusal
	}
	switch {
	case isPut:
		pile, most := open.pile, mostInHeap
		if pile.vanishesAt != 0 {
			return items.CannotPut // It would be lost with the corpse.
		}
		if pile.chest != nil {
			most = mostInChest
			if pile.chest.MostGrams > 0 && pile.grams()+taken.Count*taken.Grams() > pile.chest.MostGrams {
				return items.CannotPut
			}
		}
		if len(pile.stacks) >= most {
			return items.CannotPut
		}
		game.lay(pile, taken.Item, taken.Count)
	case !taken.Vanishes():
		game.lay(game.heapAt(character.position()), taken.Item, taken.Count)
	}
	character.carried = after
	return items.None
}

// openPile opens a chest, or all that lies on a tile.
func (game *Game) openPile(character *character, id uint32) items.Refusal {
	thing := character.view.thing(id)
	if thing == nil || thing.pile.isGone() {
		return items.Gone
	}
	pile := thing.pile
	if !game.canReach(character, pile) {
		return items.OutOfReach
	}
	if chest := pile.chest; chest != nil {
		if chest.IsShut || chest.Key != "" && !character.carried.HasKey(chest.Key) {
			return items.Locked
		}
		if !pile.mayOpen(character) {
			return items.NotYours
		}
		game.fill(pile)
		if pile.trap != "" {
			game.springTrap(character, pile) // It goes off once.
			return items.Trapped
		}
	}
	character.view.open = &opened{thing: id, pile: pile}
	return items.None
}

// sees leaves out what the page cannot show of an item.
func (holding *holding) sees(view items.View) items.View {
	if !holding.seesDyes {
		view.Dyes = items.View{}.Dyes
	}
	if holding.looks == nil {
		view.Pot = items.Pot{}
		return view
	}
	return holding.looks.Paint(view)
}

// compare says what is new, different or gone since a player was told.
func (holding *holding) compare(before []told, now []items.Stack) (after []told, changed []ItemState, gone []uint32) {
	index := make(map[uint64]int, len(before))
	for number := range before {
		index[before[number].stack.Key] = number
	}
	after = make([]told, 0, len(now))
	for number := range now {
		one := told{stack: now[number]}
		if place, isKnown := index[one.stack.Key]; isKnown {
			one.id = before[place].id
			delete(index, one.stack.Key)
			if before[place].stack == one.stack || holding.sees(before[place].stack.View()) == holding.sees(one.stack.View()) {
				after = append(after, one)
				continue
			}
		} else {
			holding.last++
			one.id = holding.last
		}
		after = append(after, one)
		changed = append(changed, ItemState{one.id, holding.sees(one.stack.View())})
	}
	for number := range before {
		if _, isLeft := index[before[number].stack.Key]; isLeft {
			gone = append(gone, before[number].id)
		}
	}
	return after, changed, gone
}

// tellItems tells what has changed about what the player carries and has open,
// and answers a request.
func (game *Game) tellItems(character *character, update *Update) {
	view, holding, carried := &character.view, &character.holding, character.carried
	update.Later, character.later = character.later, nil
	if update.Answer = character.answer; character.answer != nil {
		character.answer = nil
	}
	if !character.seesItems {
		return
	}
	if holding.carried != carried {
		inventory := &Inventory{IsStart: holding.carried == nil}
		holding.stacks, inventory.Items, inventory.Gone = holding.compare(holding.stacks, carried.Stacks)
		load := &character.load
		if inventory.IsStart || holding.carried.Money != carried.Money {
			inventory.Money = &MoneyState{carried.Money, load.Money}
		}
		if inventory.IsStart || holding.load.Grams != load.Grams || holding.load.Limit != load.Limit {
			inventory.Load = &LoadState{load.Grams, load.Limit}
		}
		for group := range load.Groups {
			slots := items.BagSlots(items.Group(group))
			if inventory.IsStart && slots > 0 || holding.load.Groups[group] != load.Groups[group] && group > 0 {
				inventory.Groups = append(inventory.Groups, GroupState{items.Group(group), slots, load.Groups[group]})
			}
		}
		holding.carried, holding.load = carried, *load
		// The fuel of a lamp, for example, changes without a word.
		if inventory.IsStart || len(inventory.Items)+len(inventory.Gone)+len(inventory.Groups) > 0 || inventory.Money != nil || inventory.Load != nil {
			update.Inventory = inventory
		}
	}
	if answer := update.Answer; answer != nil && answer.key != 0 {
		// It has no number any more if the character has lost it in the same tick.
		if index := slices.IndexFunc(holding.stacks, func(one told) bool { return one.stack.Key == answer.key }); index >= 0 {
			answer.Dyed = holding.stacks[index].id
		}
	}
	update.Closed, view.closed = view.closed, 0
	if open := view.open; open != nil && (!open.isTold || open.version != open.pile.version || len(open.pile.finds) > 0 || open.pile.stays) {
		now := game.seesIn(character, open.pile)
		contents := &Contents{Thing: open.thing, IsStart: !open.isTold}
		open.stacks, contents.Items, contents.Gone = holding.compare(open.stacks, now)
		open.isTold, open.version = true, open.pile.version
		if contents.IsStart || len(contents.Items)+len(contents.Gone) > 0 {
			update.Contents = contents
		}
	}
}

// SpeedChange is a new speed of the player's character, in tiles a step, from a
// step on.
type SpeedChange struct {
	From  uint32
	Speed float64
}

type slowness struct {
	from uint32
	of   int
}

// speedAhead is how many steps ahead a new speed begins, so that the page knows
// of it before it makes that step.
const (
	speedAhead     = 4
	mostSpeedAhead = 20
)

// setSpeed makes a character as slow as wanted, a few steps later. It is called once in a
// tick, because one change is told.
func (game *Game) setSpeed(character *character, slow int) {
	last := character.slow
	if count := len(character.slower); count > 0 {
		last = character.slower[count-1].of
	}
	if slow == last {
		return
	}
	if character.visit == nil {
		character.slow, character.slower = slow, nil
		return
	}
	from := min(max(character.lastStep, character.visit.newest())+speedAhead, character.lastStep+mostSpeedAhead)
	if count := len(character.slower); count > 0 {
		from = max(from, character.slower[count-1].from)
		if from == character.slower[count-1].from {
			character.slower = character.slower[:count-1] // The later one counts.
		}
	}
	character.slower = append(character.slower, slowness{from, slow})
	if character.knowsSpeed {
		character.newSpeed = &SpeedChange{from, game.speeds[slow]}
	}
}

// settleSpeed ends all changes that are still ahead.
func (character *character) settleSpeed() {
	if count := len(character.slower); count > 0 {
		character.slow = character.slower[count-1].of
	}
	character.slower, character.newSpeed = nil, nil
}

// slownessAt says how slow the character is in a step.
func (character *character) slownessAt(number uint32) int {
	for len(character.slower) > 0 && character.slower[0].from <= number {
		character.slow = character.slower[0].of
		character.slower = character.slower[1:]
	}
	return character.slow
}

// carry gets ready what the character has. One that never had anything gets what
// new ones have.
func (game *Game) carry(character *character, entry *Entry) {
	carried := entry.carried
	carried.Number(&game.piles.keys)
	if entry.State.Items == nil && entry.StartingItems != "" {
		carried = items.Starting(carried, &game.piles.keys, game.options.World.Items().Roll(entry.StartingItems, startLevel, game.piles.random))
	}
	character.carried = carried
	character.load, character.weighed = carried.Load(), carried
	character.slow = character.slowness()
	if entry.State.Items != nil {
		character.savedItems = carried
	}
}
