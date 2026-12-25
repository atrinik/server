package items

import (
	"cmp"
	"math/bits"
	"slices"
)

const (
	// inCoin is how prices count: in thousandths of a copper coin.
	inCoin = 1000
	// MostPrice is the highest price for one, in thousandths of a copper coin.
	MostPrice = 1<<48 - 1
	mostWorth = MostPrice / inCoin
)

// Worth is what one item is worth in copper, as far as its player can tell. Of
// one that is not identified that is the price of its plain kind, or of the
// cheapest that looks like it, because another price would tell them apart.
func (item *Item) Worth() int64 {
	kind := item.Kind
	switch {
	case item.IsMoney():
		return 1
	case kind.isUnusable:
		return 0
	case !kind.isIdentified:
		return min(kind.plain.guess, mostWorth)
	case kind.isCursed || kind.isDamned:
		return 0
	}
	level, charges, extra := kind.fields.whole("level", 0, 1000), int64(1), int64(0)
	switch kind.kind {
	case "potion", "scroll", "rod":
	case "wand":
		charges = kind.fields.whole("casts.charges", 0, 1000)
	case "spell_book":
		level = 0
		if spell := item.catalog.spells[kind.fields.text("casts.spell")]; spell != nil {
			level, extra = spell.Level, spell.Price
		}
	default:
		level = 0
	}
	return min(kind.price+min(kind.price, mostWorth)*level*charges+extra, mostWorth)
}

// guessWorth finds the price for what is not identified.
func (catalog *Catalog) guessWorth(ids []string) {
	least := make(map[View]int64)
	look := func(item *Item) View { return (&Stack{Item: item, Count: 1}).View() }
	for _, id := range ids {
		item := catalog.definitions[id].item
		item.guess = item.price
		if item.isIdentified || item.plain != item.Kind || item.group == NoGroup {
			continue
		}
		view := look(item)
		if price, isKnown := least[view]; !isKnown || item.price < price {
			least[view] = item.price
		}
	}
	for _, id := range ids {
		item := catalog.definitions[id].item
		if price, isKnown := least[look(item)]; isKnown && item.plain == item.Kind && !item.isIdentified {
			item.guess = price
		}
	}
}

// ToPay is the price for so many in copper, rounded up. It is more than anybody
// has if it is too much to count.
func ToPay(price, count int64) int64 {
	high, low := bits.Mul64(uint64(price), uint64(count))
	low, carry := bits.Add64(low, inCoin-1, 0)
	return inCopper(high+carry, low)
}

// ToGet is the price for so many in copper, rounded down. It is more than
// anybody can have if it is too much to count.
func ToGet(price, count int64) int64 {
	return inCopper(bits.Mul64(uint64(price), uint64(count)))
}

func inCopper(high, low uint64) int64 {
	if high >= inCoin {
		return MostMoney + 1
	}
	copper, _ := bits.Div64(high, low, inCoin)
	return int64(min(copper, MostMoney+1))
}

// CanBeTraded says that a trader takes the stack from the player: it is not
// worn, no bag that is used, and does not have to stay with its owner.
func (stack *Stack) CanBeTraded() bool { return !stack.isApart() && !stack.StaysWithOwner() }

// CanBeOwned says that the item is a real one, and nothing that only a quest
// gives.
func (item *Item) CanBeOwned() bool {
	return !item.isUnusable && !item.Vanishes() && item.group != NoGroup
}

// IsSame says that two items that are identified could be in one stack.
func (item *Item) IsSame(other *Item) bool { return item.joins(other) }

// HasList says whether there is such a treasure list.
func (catalog *Catalog) HasList(name string) bool { return catalog.lists[name] != nil }

// Group is where the item belongs.
func (item *Item) Group() Group { return item.group }

// IsIdentified says that the player knows all about the item.
func (item *Item) IsIdentified() bool { return item.isIdentified }

// IsKnownToBeCursed says that the player knows of a curse.
func (item *Item) IsKnownToBeCursed() bool {
	return (item.isIdentified || item.isCurseKnown) && (item.isCursed || item.isDamned)
}

// LooksLike says that the item is of a definition, as far as its player can see.
func (item *Item) LooksLike(definition string) bool {
	if known := item.catalog.definitions[definition]; known == nil || item.isUnusable {
		return false
	} else if !item.isIdentified {
		return item.plain == known.item.plain
	}
	return item.definition == definition
}

// GroupNamed returns the group that the world calls so, or NoGroup.
func GroupNamed(name string) Group { return Group(max(slices.Index(groupNames[:], name), 0)) }

// CanPay says that PayWith can ever take an item like this one.
func (item *Item) CanPay() bool {
	return item.CanBeOwned() && !item.StaysWithOwner() && !item.IsMoney() && !item.isMagical && !item.isCursed && !item.isDamned
}

// PayWith takes so many items away that are of the same kind as another one, the
// worst first. It leaves out all of which the player could be mistaken: what is
// not identified, magical or cursed. If there are not enough, it takes none.
func (carried *Carried) PayWith(like *Item, count int64) (*Carried, bool) {
	var able []Stack
	var has int64
	for _, stack := range carried.Stacks {
		if stack.definition == like.definition && stack.name == like.name && stack.title == like.title && stack.CanBeTraded() &&
			stack.isIdentified && !stack.isMagical && !stack.isCursed && !stack.isDamned {
			able = append(able, stack)
			has += stack.Count
		}
	}
	if has < count {
		return carried, false
	}
	slices.SortStableFunc(able, func(a, b Stack) int {
		return cmp.Or(cmp.Compare(a.condition, b.condition), cmp.Compare(a.quality, b.quality))
	})
	after := carried.clone()
	for _, stack := range able {
		if count == 0 {
			break
		}
		part := min(stack.Count, count)
		index := after.index(stack.Key)
		if after.Stacks[index].Count -= part; after.Stacks[index].Count == 0 {
			after.Stacks = slices.Delete(after.Stacks, index, index+1)
		}
		count -= part
	}
	return after, true
}

// become makes another item of a whole stack, which then joins an equal one.
func (carried *Carried) become(index int, into *Item) {
	carried.Stacks[index].Item = into
	if !carried.Stacks[index].isApart() {
		carried.comeOff(index)
	}
}

// Identify lets the player know all about some of a stack. Count 0, or more than
// there are, means all.
func (carried *Carried) Identify(keys *NewKeys, key uint64, count int64) (*Carried, Refusal) {
	index := carried.index(key)
	if index < 0 {
		return carried, Gone
	}
	stack := carried.Stacks[index]
	if stack.isIdentified || stack.isUnusable {
		return carried, NotPossible
	}
	after := carried.clone()
	if count <= 0 || count >= stack.Count {
		after.become(index, stack.Identified())
		return after, None
	}
	after.Stacks[index].Count -= count
	after.join(keys.Stack(stack.Identified(), count))
	if len(after.Stacks) > max(MostStacks, len(carried.Stacks)) {
		return carried, TooManyItems
	}
	return after, None
}

// IdentifyAll lets the player know all about everything. It is the same Carried
// if there was nothing to learn.
func (carried *Carried) IdentifyAll() *Carried {
	return carried.each(func(stack *Stack) *Item { return stack.Identified() })
}

// each makes another item of every stack. It returns the same Carried if none
// changes.
func (carried *Carried) each(into func(*Stack) *Item) *Carried {
	after := carried
	for index := len(carried.Stacks) - 1; index >= 0; index-- {
		stack := &carried.Stacks[index]
		if item := into(stack); item != stack.Item {
			if after == carried {
				after = carried.clone()
			}
			after.become(after.index(stack.Key), item)
		}
	}
	return after
}

// MayBeCursed says whether something could be cursed, or damned, as far as the
// player knows.
func (carried *Carried) MayBeCursed(isDamned bool) bool {
	return slices.ContainsFunc(carried.Stacks, func(stack Stack) bool {
		if stack.isUnusable {
			return false
		}
		if !stack.isIdentified && !stack.isCurseKnown {
			return true
		}
		return (stack.isCursed || stack.isDamned) && (isDamned || !stack.isDamned) && (!stack.isForGood || stack.isHeld())
	})
}

// Uncurse ends all curses, and what is damned too if that is asked for. What is
// cursed for good comes off, and its curse comes back.
func (carried *Carried) Uncurse(isDamned bool) *Carried {
	after := carried.each(func(stack *Stack) *Item {
		if stack.isUnusable || stack.isForGood || stack.isDamned && !isDamned || !stack.isDamned && !stack.isCursed {
			return stack.Item
		}
		item := stack.Item
		for _, name := range [...]string{fieldCursed, fieldDamned, fieldKnownCurse} {
			if _, isOwn := item.fields[name]; isOwn {
				item = item.with(name, nil)
			}
			if item.Kind.fields.flag(name) {
				item = item.with(name, false)
			}
		}
		return item
	})
	for index := len(after.Stacks) - 1; index >= 0; index-- {
		stack := &after.Stacks[index]
		if stack.isHeld() && (isDamned || !stack.isDamned) {
			if after == carried {
				after = carried.clone()
			}
			after.comeOff(index)
		}
	}
	return after
}

// Spell is what the world says about a spell, as far as somebody who sells it
// needs it.
type Spell struct {
	ID, Name, Text, Image string
	// Level is what it needs, and Price what it is worth in copper.
	Level, Price int64
	Mana, Tiles  int64
	// Aim is what the world calls it, such as "line" or "player".
	Aim string
}

// Spell returns a spell, or nil.
func (catalog *Catalog) Spell(id string) *Spell { return catalog.spells[id] }

func newSpell(id string, all Fields) *Spell {
	return &Spell{ID: id, Name: Short(cmp.Or(all.text(fieldName), "spell")), Text: Cut(all.text("text"), MostTextBytes), Image: all.text("image"),
		Level: all.whole("requires.level", 0, 1000), Price: all.whole("price", 0, 1<<40),
		// This is for the first level of who casts it.
		Mana: all.whole("spell.mana", 0, 1e6), Tiles: all.whole("spell.tiles", 0, 1000), Aim: all.text("spell.aim")}
}
