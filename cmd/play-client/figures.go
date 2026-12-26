package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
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
		for _, part := range thing.GetFigure().GetParts() {
			fmt.Fprintf(client.output, "    %s\n", describePart(part))
		}
	}
	return nil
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
