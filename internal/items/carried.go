package items

import (
	"slices"
	"sort"
	"strings"

	"github.com/atrinik/server/internal/character"
)

const (
	// MostStacks is how many stacks a character can pick up.
	MostStacks = 1000
	// gramsForStrength is what one point of strength carries before it slows
	// down. An ordinary human has 13.
	gramsForStrength = 5000
)

// BagSlots is how many bags a group has room for.
func BagSlots(group Group) int {
	if group == Keys || group == NoGroup || group >= groupCount {
		return 0 // Keys weigh nothing.
	}
	return 1
}

// Carried is all that a character carries and wears. Nobody changes one:
// whatever does something returns a new one.
type Carried struct {
	Stacks []Stack
	// Money is worth so many copper coins.
	Money int64
	// Strength is that of the character without items.
	Strength int64
	// Catalog is where the items are from.
	Catalog *Catalog
}

// Bring makes ready what was saved. The keys come with Number.
func Bring(catalog *Catalog, saved *character.Items, money, strength int64) *Carried {
	carried := &Carried{Money: money, Strength: strength, Catalog: catalog}
	if saved == nil {
		return carried
	}
	carried.Stacks = make([]Stack, 0, len(saved.List))
	for _, one := range saved.List {
		stack := Stack{Item: catalog.Item(one.Definition, one.Fields), Count: one.Count, QuickSlot: one.QuickSlot}
		if name, isBag := strings.CutPrefix(one.Slot, bagSlot); isBag {
			group := Group(max(slices.Index(groupNames[:], name), 0))
			if stack.bagPercent > 0 && stack.Count == 1 && carried.bags(group) < BagSlots(group) && (stack.bagOnlyFor == NoGroup || stack.bagOnlyFor == group) {
				stack.BagFor = group
			}
		} else if slot := slotNamed(one.Slot); stack.fits(slot) && (stack.Count == 1 || stack.wholeStack) && len(carried.inTheWay(stack.Item, slot)) == 0 {
			// The world may have changed since, so that something else is there.
			stack.Slot = slot
		}
		carried.Stacks = append(carried.Stacks, stack)
	}
	return carried
}

// Number gives every stack its key.
func (carried *Carried) Number(keys *NewKeys) {
	for index := range carried.Stacks {
		carried.Stacks[index].Key = keys.next()
	}
}

// Saved is what to save of it.
func (carried *Carried) Saved() *character.Items {
	saved := &character.Items{List: make([]character.Item, len(carried.Stacks))}
	for index := range carried.Stacks {
		stack := &carried.Stacks[index]
		slot := places[stack.Slot].name
		if stack.BagFor != NoGroup {
			slot = bagSlot + groupNames[stack.BagFor]
		}
		saved.List[index] = character.Item{Definition: stack.definition, Count: stack.Count, Slot: slot, QuickSlot: stack.QuickSlot, Fields: stack.fields}
	}
	return saved
}

// Unusable is how many stacks the world does not know.
func (carried *Carried) Unusable() int {
	count := 0
	for index := range carried.Stacks {
		if carried.Stacks[index].isUnusable {
			count++
		}
	}
	return count
}

// clone is one that may be changed.
func (carried *Carried) clone() *Carried {
	copied := *carried
	copied.Stacks = make([]Stack, len(carried.Stacks), len(carried.Stacks)+2)
	copy(copied.Stacks, carried.Stacks)
	return &copied
}

// Find returns a stack by its key.
func (carried *Carried) Find(key uint64) *Stack {
	if index := carried.index(key); index >= 0 {
		return &carried.Stacks[index]
	}
	return nil
}

func (carried *Carried) index(key uint64) int {
	return slices.IndexFunc(carried.Stacks, func(stack Stack) bool { return stack.Key == key })
}

func (carried *Carried) bags(group Group) int {
	count := 0
	for index := range carried.Stacks {
		if carried.Stacks[index].BagFor == group {
			count++
		}
	}
	return count
}

// GroupLoad is what the carried items of a group weigh, before and after its
// bags.
type GroupLoad struct{ Grams, WithBags int64 }

// Load is what everything weighs.
type Load struct {
	Groups [groupCount]GroupLoad
	// Money is part of Grams, which is all that counts.
	Money, Grams int64
	// Limit is above what the character gets slower.
	Limit int64
}

// scales add up what everything weighs.
type scales struct {
	grams    [groupCount]int64
	percents [groupCount][]int64
	// money and rest are what no bag makes lighter.
	money, rest, limit int64
}

func (carried *Carried) weigh() *scales {
	scales := &scales{money: carried.Catalog.moneyGrams(carried.Money)}
	strength := carried.Strength
	for index := range carried.Stacks {
		stack := &carried.Stacks[index]
		grams := min(stack.Count*stack.Grams(), mostSum)
		switch {
		case stack.Slot != NoSlot:
			strength += stack.strength
			scales.rest = min(scales.rest+grams, mostSum)
		case stack.BagFor != NoGroup:
			scales.percents[stack.BagFor] = append(scales.percents[stack.BagFor], stack.bagPercent)
			scales.rest = min(scales.rest+grams, mostSum)
		default:
			scales.grams[stack.group] = min(scales.grams[stack.group]+grams, mostSum)
		}
	}
	for group := range scales.percents {
		slices.Sort(scales.percents[group])
	}
	scales.limit = max(strength, 1) * gramsForStrength
	return scales
}

func (scales *scales) load() Load {
	load := Load{Money: scales.money, Grams: scales.money + scales.rest, Limit: scales.limit}
	for group, grams := range scales.grams {
		load.Groups[group].Grams = grams
		for _, percent := range scales.percents[group] {
			grams = (grams*percent + 99) / 100
		}
		load.Groups[group].WithBags = grams
		load.Grams += grams
	}
	return load
}

// holds says whether so many more of an item can be picked up.
func (scales scales) holds(item *Item, count int64) bool {
	grams := item.Grams()
	if grams == 0 {
		return true
	}
	scales.grams[item.group] = min(scales.grams[item.group]+min(grams*count, mostSum), mostSum)
	load := scales.load()
	return load.Grams <= 2*load.Limit
}

// Load adds up what everything weighs.
func (carried *Carried) Load() Load { return carried.weigh().load() }

// SlowSteps is how many steps there are from full speed to half of it.
const SlowSteps = 10

// Slowness is how many of the SlowSteps the character is slower: none up to the
// limit, and all of them from twice the limit on.
func (load *Load) Slowness() int {
	if load.Grams <= load.Limit {
		return 0
	}
	return int(min((load.Grams-load.Limit)*SlowSteps/load.Limit+1, SlowSteps))
}

// Take picks something up. It refuses what would be too much. The limit is not
// for what weighs nothing, nor for money.
func (carried *Carried) Take(keys *NewKeys, item *Item, count int64) (*Carried, Refusal) {
	if item.IsMoney() {
		if carried.Money > MostMoney-count {
			return carried, TooManyItems
		}
		return carried.WithMoney(count), None
	}
	after := carried.Give(keys, item, count)
	if len(after.Stacks) > max(MostStacks, len(carried.Stacks)) {
		return carried, TooManyItems
	}
	if !carried.weigh().holds(item, count) {
		return carried, TooHeavy
	}
	return after, None
}

// TakeAll picks up as much of a pile as it can, and returns what is left. If
// that is everything, it says why.
func (carried *Carried) TakeAll(keys *NewKeys, pile []Stack) (after *Carried, left []Stack, refusal Refusal) {
	after = carried.clone()
	scales := carried.weigh()
	hasTaken, why := false, None
	for _, stack := range pile {
		if stack.IsMoney() {
			if after.Money > MostMoney-stack.Count {
				why, left = TooManyItems, append(left, stack)
				continue
			}
			after.Money += stack.Count
			hasTaken = true
			continue
		}
		// The first count that is too much is one more than what fits.
		count := int64(sort.Search(int(stack.Count), func(less int) bool { return !scales.holds(stack.Item, int64(less)+1) }))
		if count == 0 {
			why, left = TooHeavy, append(left, stack)
			continue
		}
		stacks := len(after.Stacks)
		after.join(keys.Stack(stack.Item, count))
		if len(after.Stacks) > max(MostStacks, stacks) {
			after.Stacks = after.Stacks[:stacks]
			why, left = TooManyItems, append(left, stack)
			continue
		}
		hasTaken = true
		scales.grams[stack.group] = min(scales.grams[stack.group]+min(count*stack.Grams(), mostSum), mostSum)
		if stack.Count -= count; stack.Count > 0 {
			left = append(left, stack)
		}
	}
	if !hasTaken && len(pile) > 0 {
		return carried, pile, why
	}
	return after, left, None
}

// Give adds something whatever it weighs, such as a reward.
func (carried *Carried) Give(keys *NewKeys, item *Item, count int64) *Carried {
	after := carried.clone()
	after.join(keys.Stack(item, count))
	return after
}

// join adds a stack that is not worn to an equal one, or at the end. The one
// that was there before keeps its key, which join returns.
func (carried *Carried) join(stack Stack) uint64 {
	for index := range carried.Stacks {
		if one := &carried.Stacks[index]; one.Key != stack.Key && one.Takes(stack.Item, stack.Count) {
			one.Count += stack.Count
			return one.Key
		}
	}
	carried.Stacks = append(carried.Stacks, stack)
	return stack.Key
}

// Remove takes something out, and returns how much of what that is. Count 0, or
// more than there are, means all. A curse can hold what is worn; that is then
// known, so Carried can be a new one all the same.
func (carried *Carried) Remove(key uint64, count int64) (*Carried, Stack, Refusal) {
	index := carried.index(key)
	if index < 0 {
		return carried, Stack{}, Gone
	}
	stack := carried.Stacks[index]
	if stack.isHeld() {
		return carried.notice(index), Stack{}, Cursed
	}
	if count <= 0 || count > stack.Count {
		count = stack.Count
	}
	after := carried.clone()
	if after.Stacks[index].Count -= count; after.Stacks[index].Count == 0 {
		after.Stacks = slices.Delete(after.Stacks, index, index+1)
	}
	stack.Count = count
	return after, stack, None
}

// isHeld says that a curse keeps the stack where it is worn.
func (stack *Stack) isHeld() bool { return stack.Slot != NoSlot && (stack.isCursed || stack.isDamned) }

// notice lets the player know of a curse.
func (carried *Carried) notice(index int) *Carried {
	if carried.Stacks[index].isCurseKnown {
		return carried
	}
	after := carried.clone()
	after.Stacks[index].Item = after.Stacks[index].with(fieldKnownCurse, true)
	return after
}

// fits says whether an item can be worn in a slot.
func (item *Item) fits(slot Slot) bool {
	return slot != NoSlot && !item.isUnusable && (slot == item.slot || slot == LeftRing && item.slot == RightRing)
}

// inTheWay lists what has to come off for an item in a slot, by index.
func (carried *Carried) inTheWay(item *Item, slot Slot) []int {
	var found []int
	for index := range carried.Stacks {
		one := &carried.Stacks[index]
		if one.Slot != NoSlot && (one.Slot == slot && slot != Talisman || one.Slot == Shield && slot == Weapon && item.twoHanded ||
			one.Slot == Weapon && one.twoHanded && slot == Shield) {
			found = append(found, index)
		}
	}
	return found
}

// Wear puts something on, and takes off what is in its way. For NoSlot it finds
// the place itself. As with Remove, a refusal can come with a new Carried.
func (carried *Carried) Wear(keys *NewKeys, key uint64, slot Slot, level int64) (*Carried, Refusal) {
	index := carried.index(key)
	if index < 0 {
		return carried, Gone
	}
	stack := carried.Stacks[index]
	if stack.Slot != NoSlot && (slot == NoSlot || slot == stack.Slot) {
		return carried, None
	}
	if slot == NoSlot {
		slot = stack.slot
		if slot == RightRing && len(carried.inTheWay(stack.Item, RightRing)) > 0 && len(carried.inTheWay(stack.Item, LeftRing)) == 0 {
			slot = LeftRing
		}
	}
	switch {
	case !stack.fits(slot) || slot == Light && stack.isBurntOut():
		return carried, CannotWear
	case stack.level > level:
		return carried, LevelTooLow
	case stack.isHeld():
		return carried.notice(index), Cursed
	}
	inTheWay := carried.inTheWay(stack.Item, slot)
	for _, index := range inTheWay {
		if carried.Stacks[index].isHeld() {
			return carried.notice(index), Cursed
		}
	}
	after := carried.clone()
	worn := &after.Stacks[index]
	if stack.Count > 1 && !stack.wholeStack {
		worn.Count--
		one := keys.Stack(stack.Item, 1)
		one.Slot = slot
		after.Stacks = append(after.Stacks, one)
	} else {
		worn.Slot, worn.BagFor = slot, NoGroup
	}
	// From the last to the first, so that the earlier indexes stay right.
	for _, index := range slices.Backward(inTheWay) {
		after.comeOff(index)
	}
	return after, None
}

// comeOff takes a stack out of its slot. It joins an equal one, if there is one,
// and returns the key that it has then.
func (carried *Carried) comeOff(index int) uint64 {
	stack := carried.Stacks[index]
	stack.Slot, stack.BagFor = NoSlot, NoGroup
	for other := range carried.Stacks {
		if one := &carried.Stacks[other]; other != index && one.Takes(stack.Item, stack.Count) {
			one.Count += stack.Count
			if one.QuickSlot == 0 {
				one.QuickSlot = stack.QuickSlot
			}
			key := one.Key
			carried.Stacks = slices.Delete(carried.Stacks, index, index+1)
			return key
		}
	}
	carried.Stacks[index] = stack
	return stack.Key
}

// TakeOff takes an item off, or a bag out of its slot.
func (carried *Carried) TakeOff(key uint64) (*Carried, Refusal) {
	index := carried.index(key)
	if index < 0 {
		return carried, Gone
	}
	switch stack := &carried.Stacks[index]; {
	case !stack.isApart():
		return carried, None
	case stack.isHeld():
		return carried.notice(index), Cursed
	}
	after := carried.clone()
	after.comeOff(index)
	return after, None
}

// UseBag puts one bag into a slot of a group.
func (carried *Carried) UseBag(keys *NewKeys, key uint64, group Group) (*Carried, Refusal) {
	index := carried.index(key)
	if index < 0 {
		return carried, Gone
	}
	stack := carried.Stacks[index]
	switch {
	case stack.bagPercent == 0 || group >= groupCount || stack.bagOnlyFor != NoGroup && stack.bagOnlyFor != group:
		return carried, NotForGroup
	case stack.BagFor == group:
		return carried, None
	case carried.bags(group) >= BagSlots(group):
		return carried, NoBagSlot
	}
	after := carried.clone()
	if stack.Count > 1 {
		after.Stacks[index].Count--
		one := keys.Stack(stack.Item, 1)
		one.BagFor = group
		after.Stacks = append(after.Stacks, one)
	} else {
		after.Stacks[index].BagFor = group
	}
	return after, None
}

// Used is what came of using something: what is read, with its title, or what
// eating it does.
type Used struct {
	Title, Text string
	Meal        Meal
}

// Use eats, drinks, reads, lights or puts out one of a stack.
func (carried *Carried) Use(keys *NewKeys, key uint64, level int64) (after *Carried, used Used, refusal Refusal) {
	index := carried.index(key)
	if index < 0 {
		return carried, Used{}, Gone
	}
	switch stack := &carried.Stacks[index]; stack.use {
	case Eat, Drink:
		if stack.kind == "potion" {
			return carried, Used{}, CannotUse // See HeldSpell.
		}
		meal := stack.meal()
		if after, _, refusal = carried.Remove(key, 1); refusal == None {
			used.Meal = meal
		}
		return after, used, refusal
	case Read:
		if stack.kind == "scroll" {
			return carried, Used{}, CannotUse
		}
		return carried, Used{Title: stack.shown().fullName(), Text: stack.text}, None
	case Burn:
		if stack.Slot == Light {
			after, refusal = carried.TakeOff(key)
		} else if after, refusal = carried.Wear(keys, key, Light, level); refusal == CannotWear {
			refusal = CannotUse // It has burnt out.
		}
		return after, Used{}, refusal
	}
	return carried, Used{}, CannotUse
}

// HasUse says whether an item can be of use by itself, or on another item.
func (item *Item) HasUse(onItem bool) bool {
	if onItem {
		return item.refills != ""
	}
	return item.use != NoUse && (item.spell != nil || item.calls != "" || item.kind != "potion" && item.kind != "scroll")
}

// Refill uses fuel on a lamp.
func (carried *Carried) Refill(keys *NewKeys, key, lampKey uint64) (*Carried, Refusal) {
	index, lampIndex := carried.index(key), carried.index(lampKey)
	if index < 0 || lampIndex < 0 {
		return carried, Gone
	}
	fuel, lamp := carried.Stacks[index], carried.Stacks[lampIndex]
	if fuel.refills == "" || fuel.refills != lamp.refillType || lamp.fuelCapacity <= lamp.fuel {
		return carried, CannotUse
	}
	filled := lamp.with(fieldFuel, whole(min(lamp.fuel+fuel.refillAmount, lamp.fuelCapacity)))
	after, _, _ := carried.Remove(key, 1) // Fuel is not worn.
	after.change(keys, lampKey, filled)
	return after, None
}

// change makes something else of one of a stack.
func (carried *Carried) change(keys *NewKeys, key uint64, into *Item) {
	index := carried.index(key)
	stack := carried.Stacks[index]
	if stack.Count > 1 && !stack.isApart() {
		carried.Stacks[index].Count--
		carried.join(keys.Stack(into, 1))
		return
	}
	stack.Item = into
	if !stack.isApart() || stack.Slot == Light && into.isBurntOut() {
		carried.Stacks[index] = stack
		carried.comeOff(index)
		return
	}
	carried.Stacks[index] = stack
}

// isBurntOut says that a lamp cannot burn.
func (item *Item) isBurntOut() bool { return item.use != Burn || item.burnsOut && item.fuel <= 0 }

// BurnFor lets the lamp that is lit burn for some seconds. If nothing burns
// down, it returns the same Carried.
func (carried *Carried) BurnFor(keys *NewKeys, seconds float64) *Carried {
	for index := range carried.Stacks {
		stack := &carried.Stacks[index]
		if stack.Slot != Light || !stack.burnsOut || stack.fuelPerSecond == 0 {
			continue
		}
		left := max(stack.fuel-int64(stack.fuelPerSecond*seconds+0.5), 0)
		into := stack.with(fieldFuel, whole(left))
		if left == 0 && stack.burntOut != "" {
			into = carried.Catalog.Item(stack.burntOut, nil)
			if stack.isIdentified {
				into = into.Identified()
			}
		}
		after := carried.clone()
		after.change(keys, stack.Key, into)
		return after
	}
	return carried
}

// HasKey says whether the character has the key to a lock.
func (carried *Carried) HasKey(lock string) bool {
	return slices.ContainsFunc(carried.Stacks, func(stack Stack) bool { return stack.Opens(lock) })
}

// Starting is what a new character has: what its list gives, and all that can
// be worn of it is worn. Nobody is pierced yet.
func Starting(carried *Carried, keys *NewKeys, found []Found) *Carried {
	for _, one := range found {
		if one.Item.IsMoney() {
			carried = carried.WithMoney(one.Count)
			continue
		}
		item := one.Item.Identified()
		carried = carried.Give(keys, item, one.Count)
		if after, refusal := carried.Wear(keys, carried.Stacks[len(carried.Stacks)-1].Key, NoSlot, 1); refusal == None && item.slot != Light && item.Pierced() == "" {
			carried = after
		}
	}
	return carried
}

// MostMoney is as much as one can have.
const MostMoney = 1 << 48

// WithMoney adds or takes away money. There has to be enough, and room.
func (carried *Carried) WithMoney(copper int64) *Carried {
	after := *carried
	after.Money += copper
	return &after
}
