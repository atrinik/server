package items

import "github.com/atrinik/server/internal/character"

const (
	fieldQuestItem = "is_quest_item"
	fieldVanishes  = "vanishes_when_dropped"
	fieldFoundOnce = "drops_once_per_player"
)

// IsCalled says whether an item is of a definition and has a name, as far as
// its player can see. An empty name is any.
func (item *Item) IsCalled(definition, named string) bool {
	return !item.isUnusable && item.definition == definition && (named == "" || item.shown().name == named)
}

// CountOf is how many items of a definition and with a name the character has.
func (carried *Carried) CountOf(definition, named string) int64 {
	var count int64
	for index := range carried.Stacks {
		if stack := &carried.Stacks[index]; stack.IsCalled(definition, named) {
			count += stack.Count
		}
	}
	return count
}

// TakeAway takes so many of them, or all if there are fewer, also what is worn.
// What is not worn goes first. No curse holds anything. It returns what was
// taken.
func (carried *Carried) TakeAway(definition, named string, count int64) (after *Carried, taken []Stack) {
	after = &Carried{Money: carried.Money, Strength: carried.Strength, Catalog: carried.Catalog, Stacks: make([]Stack, 0, len(carried.Stacks))}
	less := make(map[uint64]int64)
	for _, isApart := range [...]bool{false, true} {
		for index := range carried.Stacks {
			stack := &carried.Stacks[index]
			if count <= 0 || stack.isApart() != isApart || !stack.IsCalled(definition, named) {
				continue
			}
			away := min(stack.Count, count)
			less[stack.Key], count = away, count-away
			taken = append(taken, Stack{Key: stack.Key, Item: stack.Item, Count: away})
		}
	}
	for _, stack := range carried.Stacks {
		if stack.Count -= less[stack.Key]; stack.Count > 0 {
			after.Stacks = append(after.Stacks, stack)
		}
	}
	return after, taken
}

// MakeOrdinary makes ordinary items of those of a quest that is over.
func (carried *Carried) MakeOrdinary(definition, named string) *Carried {
	after := carried
	for index := range carried.Stacks {
		stack := &carried.Stacks[index]
		if !stack.IsCalled(definition, named) || !stack.Vanishes() {
			continue
		}
		into := stack.Item
		if into.isQuestItem {
			into = into.with(fieldQuestItem, false)
		}
		if into.vanishes {
			into = into.with(fieldVanishes, false)
		}
		if after == carried {
			after = carried.clone()
		}
		after.Stacks[index].Item = into
	}
	return after
}

// HasLike says whether the character has such an item, or such a key.
func (carried *Carried) HasLike(item *Item) bool {
	for index := range carried.Stacks {
		if stack := &carried.Stacks[index]; stack.definition == item.definition && stack.name == item.name && stack.key == item.key && !stack.isUnusable {
			return true
		}
	}
	return false
}

// OfQuest returns the item as one that belongs to a quest: only who needs it has
// it, and everybody sees what it is.
func (item *Item) OfQuest() *Item {
	if !item.isQuestItem && !item.isUnusable {
		item = item.with(fieldQuestItem, true)
	}
	return item.Identified()
}

// IsFoundOnce says that a player finds the item only once.
func (item *Item) IsFoundOnce() bool { return item.Kind.fields.flag(fieldFoundOnce) }

// Of returns an item, and how much one of it counts: for a coin that is money,
// and what it is worth.
func (catalog *Catalog) Of(definition string, differs character.Fields) (item *Item, count int64) {
	if known := catalog.definitions[definition]; known != nil && known.item.kind == "money" {
		return catalog.money, max(known.item.price, 1)
	}
	return catalog.Item(definition, differs).Identified(), 1
}

// Look is what a player may know of a definition.
func (catalog *Catalog) Look(definition string) View {
	item, count := catalog.Of(definition, nil)
	stack := Stack{Item: item, Count: count}
	return stack.View()
}
