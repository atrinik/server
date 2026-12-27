// Package looks has the rules for what players choose for the look of their
// characters. It knows only numbers: what they mean is in the content, and new
// options need nothing here. decisions/0011-look-choices.md says why.
package looks

import (
	"encoding/json"
	"errors"
	"maps"
	"math/bits"
	"slices"
	"strconv"
	"strings"

	"github.com/atrinik/server/internal/character"
)

const (
	// field and the number of an option is the name of a field in
	// character.Self that has its value.
	field = "choice."
	// colourIsSet tells a colour, with red, green and blue, from a number of the
	// list. mostValue is the largest colour.
	colourIsSet = 1 << 24
	mostValue   = 2*colourIsSet - 1
	// mostTold and mostToldBytes are how much of it browsers can be told.
	mostTold      = 64
	mostToldBytes = 256
)

var (
	// ErrNotOffered means that the people of this character cannot choose this.
	ErrNotOffered = errors.New("this is not offered")
	// ErrSame means that nothing would be different.
	ErrSame = errors.New("the look is like this already")
)

// Choice is an option of the content, and what was chosen for it. Value 0 is none
// that was chosen, such as a bald head.
type Choice struct{ Option, Value uint32 }

// Choices rise by their options, and none comes twice. Nobody changes them.
type Choices []Choice

// Offer is what can be chosen for an option.
type Offer struct {
	Option uint32
	Values []uint32
	// AnyColour allows every colour besides.
	AnyColour bool
}

// People is such as human or dwarf, with what its characters can choose.
type People struct {
	Number uint32
	Offers []Offer
}

// CanChoose says whether there is anything to choose. Without a people there is not.
func (people *People) CanChoose() bool { return people != nil && len(people.Offers) > 0 }

func (people *People) offers(choice Choice) bool {
	return people != nil && slices.ContainsFunc(people.Offers, func(offer Offer) bool {
		return offer.Option == choice.Option && (slices.Contains(offer.Values, choice.Value) || offer.AnyColour && choice.Value >= colourIsSet && choice.Value <= mostValue)
	})
}

// Change puts what a player wants over what was chosen before, and returns all of
// it. Only what differs has to be offered: the rest stays, whatever it is.
func (people *People) Change(before, wanted Choices) (Choices, error) {
	after, isSame := slices.Clone(before), true
	for _, choice := range wanted {
		index, isThere := after.find(choice.Option)
		switch {
		case isThere && after[index] == choice:
			continue
		case !people.offers(choice):
			return before, ErrNotOffered
		case isThere:
			after[index] = choice
		default:
			after = slices.Insert(after, index, choice)
		}
		isSame = false
	}
	if isSame {
		return before, ErrSame
	}
	return after, nil
}

func (choices Choices) find(option uint32) (int, bool) {
	return slices.BinarySearchFunc(choices, option, func(choice Choice, option uint32) int { return int(int64(choice.Option) - int64(option)) })
}

// Pairs makes choices of option, value, option, value. The options rise.
func Pairs(numbers []uint32) Choices {
	choices := make(Choices, 0, len(numbers)/2)
	for index := 0; index+1 < len(numbers); index += 2 {
		choices = append(choices, Choice{numbers[index], numbers[index+1]})
	}
	return choices
}

// Told is what browsers are told, as option, value, option, value. If that would
// be too much, they are told of the lowest options.
func (choices Choices) Told() []uint32 {
	var told []uint32
	bytes := 0
	for index, choice := range choices {
		if bytes += length(choice.Option) + length(choice.Value); index == mostTold || bytes > mostToldBytes {
			break
		}
		told = append(told, choice.Option, choice.Value)
	}
	return told
}

// length is how many bytes a number takes in a message.
func length(number uint32) int { return max(bits.Len32(number)+6, 7) / 7 }

// Chosen reads what a character has chosen from its saved fields. What is no
// choice that can be told is left out, but stays where it is.
func Chosen(fields character.Fields) Choices {
	var choices Choices
	for name, value := range fields {
		digits, isChoice := strings.CutPrefix(name, field)
		number, isNumber := value.(json.Number)
		if !isChoice || !isNumber {
			continue
		}
		option, wrongOption := strconv.ParseUint(digits, 10, 32)
		chosen, wrongValue := strconv.ParseUint(string(number), 10, 32)
		// Only one name of each option counts, so 01 is none.
		if wrongOption != nil || wrongValue != nil || option == 0 || option > mostValue || chosen > mostValue || strconv.FormatUint(option, 10) != digits {
			continue
		}
		choices = append(choices, Choice{uint32(option), uint32(chosen)})
	}
	slices.SortFunc(choices, func(a, b Choice) int { return int(int64(a.Option) - int64(b.Option)) })
	return choices
}

// Save returns the fields of a character with these choices. The fields from
// before stay as they are.
func (choices Choices) Save(before character.Fields) character.Fields {
	after := maps.Clone(before)
	if after == nil {
		after = make(character.Fields, len(choices))
	}
	for _, choice := range choices {
		after[field+strconv.FormatUint(uint64(choice.Option), 10)] = json.Number(strconv.FormatUint(uint64(choice.Value), 10))
	}
	return after
}
