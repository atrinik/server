package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
)

const seenHelp = `Others: seen lists the people in sight, yourself included, with what they wear, what is the matter with anybody, and who sits.`

// looks is what the client knows of how everybody in sight looks. The mutex of
// the picture protects it.
type looks struct {
	seen map[uint32]*playv1alpha1.Thing
}

// hearLooks takes in a message about what others look like. The caller has the
// mutex.
func (client *client) hearLooks(message *playv1alpha1.ServerMessage) {
	if message.GetArrived() != nil || message.GetCharacters() != nil || client.seen == nil {
		client.seen = make(map[uint32]*playv1alpha1.Thing)
	}
	sight := message.GetSight()
	for _, thing := range sight.GetThings() {
		if kind := thing.GetKind(); kind == playv1alpha1.Thing_KIND_PLAYER || kind == playv1alpha1.Thing_KIND_CREATURE {
			client.seen[thing.GetId()] = thing
		}
	}
	for _, one := range sight.GetFigures() {
		if thing := client.seen[one.GetId()]; thing != nil {
			thing.Figure = one.GetFigure()
		}
	}
	for _, one := range sight.GetConditions() {
		if thing := client.seen[one.GetId()]; thing != nil {
			thing.Conditions = one.GetConditions()
		}
	}
	for _, one := range sight.GetSitting() {
		if thing := client.seen[one.GetId()]; thing != nil {
			thing.Sitting = one.GetSitting()
		}
	}
	for _, id := range sight.GetGone() {
		delete(client.seen, id)
	}
}

// showSeen lists the people in sight, and creatures that something is the
// matter with.
func (client *client) showSeen() error {
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.arrived == nil {
		return errNotThere
	}
	for _, id := range slices.Sorted(maps.Keys(client.seen)) {
		thing := client.seen[id]
		var matters []string
		for _, one := range thing.GetConditions() {
			matters = append(matters, shortName(one, "CONDITION_"))
		}
		if thing.GetSitting() != nil {
			matters = append(matters, "sitting")
		}
		if thing.GetFigure() == nil && len(matters) == 0 {
			continue
		}
		fmt.Fprintf(client.output, "  %d: %s", id, thing.GetName())
		if len(matters) > 0 {
			fmt.Fprint(client.output, ", ", strings.Join(matters, ", "))
		}
		fmt.Fprintln(client.output)
		if choices := thing.GetFigure().GetChoices(); len(choices) > 0 {
			fmt.Fprintf(client.output, "    chosen%s\n", describeChoices(choices))
		}
		for _, part := range thing.GetFigure().GetParts() {
			fmt.Fprintf(client.output, "    %s\n", describePart(part))
		}
	}
	return nil
}

// describeChoices and describeOffers only have numbers, because their names are in
// the content.
func describeChoices(choices []uint32) string {
	text := ""
	for index := 0; index+1 < len(choices); index += 2 {
		text += fmt.Sprintf(" %d=%s", choices[index], describeChoice(choices[index+1]))
	}
	return text
}

func describeChoice(value uint32) string {
	if value&play.ColourIsSet != 0 {
		return fmt.Sprintf("#%06x", value&0xffffff)
	}
	return strconv.FormatUint(uint64(value), 10)
}

func describeOffers(offers *playv1alpha1.PeopleChoices) string {
	var all []string
	for _, option := range offers.GetOptions() {
		var values []string
		for _, value := range option.GetValues() {
			values = append(values, describeChoice(value))
		}
		if option.GetAnyColour() {
			values = append(values, "#RRGGBB")
		}
		all = append(all, fmt.Sprintf("%d=%s", option.GetOption(), strings.Join(values, "|")))
	}
	return strings.Join(all, " ")
}

// cutChoices takes the words out that are like 3=7 or 3=#ff0000, and returns what
// they say with rising options.
func cutChoices(words []string) (rest []string, choices []uint32, err error) {
	chosen := make(map[uint32]uint32)
	for _, word := range words {
		option, value, isChoice := strings.Cut(word, "=")
		if !isChoice {
			rest = append(rest, word)
			continue
		}
		number, wrongOption := strconv.ParseUint(option, 10, 25)
		digits, isColour := strings.CutPrefix(value, "#")
		base, bits, set := 10, 24, uint64(0)
		if isColour {
			base, set = 16, play.ColourIsSet
		}
		wanted, wrongValue := strconv.ParseUint(digits, base, bits)
		if wrongOption != nil || wrongValue != nil || number == 0 {
			return nil, nil, fmt.Errorf("%q is no choice such as 3=7 or 3=#ff0000", word)
		}
		chosen[uint32(number)] = uint32(wanted | set)
	}
	for _, option := range slices.Sorted(maps.Keys(chosen)) {
		choices = append(choices, option, chosen[option])
	}
	return rest, choices, nil
}

func describePart(part *playv1alpha1.FigurePart) string {
	text := shortName(part.GetSlot(), "SLOT_") + ":"
	if part.GetName() != "" {
		text += " " + part.GetName()
	}
	for _, colour := range part.GetColours() {
		if colour == 0 {
			text += " plain"
		} else {
			text += fmt.Sprintf(" #%06x", colour&0xffffff)
		}
	}
	if part.GetMagic() != 0 {
		text += " with " + shortName(part.GetMagic(), "MAGIC_")
	}
	return text
}
