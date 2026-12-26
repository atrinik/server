package items

import (
	"errors"
	"slices"
	"strconv"
)

// Takes is what an area of an item can be coloured with. The numbers are those of
// the protocol.
type Takes uint8

// What there is to colour with.
const (
	TakesNothing Takes = iota
	TakesDye           // for cloth, leather and wood
	TakesMetal         // for metal only
)

// takesWords are what the world calls them, and tintGroups the groups of
// colours that are for each. All other colours are only in pictures.
var (
	takesWords = map[string]Takes{"dye": TakesDye, "metal": TakesMetal}
	tintGroups = map[string]Takes{"dyes": TakesDye, "metals": TakesMetal}
)

// Tint is a colour by its name, and what a pot of it is for.
type Tint struct {
	Colour Colour
	For    Takes
}

// NewTint is a colour of a group of the world.
func NewTint(colour Colour, group string) Tint { return Tint{colour, tintGroups[group]} }

// Pot is a pot of dye. One without a name is none.
type Pot struct {
	Name       string
	Colour     Colour
	IsForMetal bool
}

// Shown is what others would see of an item if it was worn, but for its magic,
// and what each number of its colours takes.
type Shown struct {
	Parts []ShownPart
	Takes []Takes
}

// ShownPart is a part with the number of each of its Colours, from 1 on.
type ShownPart struct {
	Part
	Numbers [mostDyes]uint8
}

// pot returns what a pot of dye does. Only one that is identified can be used,
// or told of.
func (looks *Looks) pot(item *Item) (Tint, bool) {
	if looks == nil || !item.isIdentified {
		return Tint{}, false
	}
	tint := looks.tints[item.dyesWith]
	return tint, tint.For != TakesNothing
}

// CheckPots finds pots whose dye does not exist.
func (looks *Looks) CheckPots(catalog *Catalog) error {
	for _, known := range catalog.definitions {
		if name := known.item.dyesWith; name != "" && (looks == nil || looks.tints[name].For == TakesNothing) {
			return errors.New("a pot is of a dye that the world does not know")
		}
	}
	return nil
}

// Paint adds the colours of its dyes to what a player is told of an item.
func (looks *Looks) Paint(view View) View {
	for index, name := range view.Dyes {
		view.DyeColours[index] = looks.tints[name].Colour
	}
	tint := looks.tints[view.Pot.Name]
	if view.Pot.Colour, view.Pot.IsForMetal = tint.Colour, tint.For == TakesMetal; tint.For == TakesNothing {
		view.Pot = Pot{}
	}
	return view
}

// Show returns nil for an item that nobody sees when it is worn, or that nobody
// can wear. Of one that is not identified it shows the plain kind, which takes
// nothing: the item may turn out to have other areas.
func (looks *Looks) Show(stack *Stack) *Shown {
	slot := stack.Slot
	if slot == NoSlot {
		slot = stack.slot
	}
	if looks == nil || slot == NoSlot || stack.isUnusable {
		return nil
	}
	view := stack.View()
	known := looks.look(&view)
	if known == nil {
		return nil
	}
	shown := &Shown{Takes: make([]Takes, len(known.takes))}
	if stack.isIdentified {
		copy(shown.Takes, known.takes)
	}
	for index := range known.parts {
		part := &known.parts[index]
		one := ShownPart{Part: looks.colour(part, &view)}
		one.Slot = slot
		for area, number := range part.numbers[:len(part.colours)] {
			one.Numbers[area] = number + 1
		}
		shown.Parts = append(shown.Parts, one)
	}
	return shown
}

// Dye uses up a pot on a colour of one of a stack, and says which stack that one
// is in then. Count is how many the player has seen in the stack: after a second
// click there is one less, and nothing more is dyed.
func (carried *Carried) Dye(keys *NewKeys, looks *Looks, potKey, key uint64, number, count int64) (after *Carried, dyed uint64, refusal Refusal) {
	pot, stack := carried.Find(potKey), carried.Find(key)
	if pot == nil || stack == nil {
		return carried, 0, Gone
	}
	tint, isPot := looks.pot(pot.Item)
	switch {
	case !isPot || pot == stack:
		return carried, 0, CannotUse
	case stack.Count != count:
		return carried, 0, Gone
	}
	shown := looks.Show(stack)
	if shown == nil || number < 1 || number > int64(len(shown.Takes)) || shown.Takes[number-1] != tint.For {
		return carried, 0, CannotDye
	}
	field := fieldDye + strconv.FormatInt(number, 10)
	if stack.Kind.fields.text(field) == pot.dyesWith {
		return carried, 0, SameDye
	}
	into := stack.with(field, pot.dyesWith)
	after, _, refusal = carried.Remove(potKey, 1)
	if refusal != None {
		return carried, 0, refusal
	}
	dyed = after.turn(keys, key, 1, into)
	if len(after.Stacks) > max(MostStacks, len(carried.Stacks)) {
		return carried, 0, TooManyItems
	}
	return after, dyed, None
}

// IsDyed says that something has a dye, whether or not the world knows it.
func (item *Item) IsDyed() bool { return item.isDyed }

// Wash takes all dyes off some of a stack. Count 0, or more than there are, means
// all.
func (carried *Carried) Wash(keys *NewKeys, key uint64, count int64) (*Carried, Refusal) {
	stack := carried.Find(key)
	if stack == nil {
		return carried, Gone
	}
	if !stack.isDyed || stack.isUnusable {
		return carried, NotPossible
	}
	return carried.turnSome(keys, key, count, stack.washed())
}

func (item *Item) washed() *Item {
	for index := range mostDyes {
		name := fieldDye + strconv.Itoa(index+1)
		if _, isOwn := item.fields[name]; isOwn {
			item = item.with(name, nil)
		}
		if item.Kind.fields.text(name) != "" {
			item = item.with(name, "") // The definition has it.
		}
	}
	return item
}

// look is a WornLook that was checked. The numbers count from 0.
type look struct {
	parts []lookPart
	takes []Takes // for each number
}

type lookPart struct {
	name    string
	colours []string
	numbers [mostDyes]uint8
}

// newLook gives equal colours the same number, in the order in which they first
// come.
func newLook(from WornLook, tints map[string]Tint) (*look, error) {
	if len(from.Parts) > mostPartsOfItem {
		return nil, errors.New("an item that is worn has too many parts")
	}
	made := &look{}
	var different []string
	for _, part := range from.Parts {
		if !isFigureName(part.Name) || len(part.Colours) > mostDyes {
			return nil, errors.New("a part of worn items has a name or colours that browsers cannot be told")
		}
		one := lookPart{name: part.Name, colours: part.Colours}
		for index, name := range part.Colours {
			if _, isKnown := tints[name]; !isKnown && name != "" {
				return nil, errors.New("a part of worn items has a colour that the world does not know")
			}
			number := slices.Index(different, name)
			if number < 0 {
				number, different = len(different), append(different, name)
			}
			one.numbers[index] = uint8(number)
		}
		made.parts = append(made.parts, one)
	}
	if len(different) > mostDyes {
		return nil, errors.New("an item that is worn has too many colours")
	}
	made.takes = make([]Takes, len(different))
	if from.Takes == nil {
		return made, nil // An older world does not say it.
	}
	if len(from.Takes) != len(different) {
		return nil, errors.New("an item that is worn does not say for each colour what it takes")
	}
	for index, word := range from.Takes {
		if made.takes[index] = takesWords[word]; made.takes[index] == TakesNothing {
			return nil, errors.New("an item that is worn takes something that is no dye")
		}
	}
	return made, nil
}
