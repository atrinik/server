package game

import (
	"slices"

	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/world"
)

const (
	// figureTicks is how long others see one figure of somebody at least.
	figureTicks = ticksPerSecond
	// mostFigures is how many new figures of others a player gets in one update.
	mostFigures = 8
	// SittingBytes is how long a NewSitting is in a message at most.
	SittingBytes = 24
	// mostSightBytes is how much one update has of who and what is new in sight,
	// of new figures and of who sits. A message has room for twice as much.
	mostSightBytes = 32 << 10
)

// Conditions are what everybody can see to be the matter with somebody. The
// numbers of the bits are those of the protocol.
type Conditions uint16

// The conditions that there are so far.
const (
	IsWeak     Conditions = 1 << 1
	IsPoisoned Conditions = 1 << 2
)

// dress finds out what somebody looks like after all that has happened in this
// tick. For players that is what they wear and have chosen, too.
func (game *Game) dress(one *character) {
	one.conditions, one.health = 0, one.percent()
	if one.hero != nil && one.hero.weak > 0 {
		one.conditions |= IsWeak
	}
	if one.fighter != nil && one.fighter.poison.left > 0 {
		one.conditions |= IsPoisoned
	}
	looks := game.options.World.ItemLooks()
	if one.creature != nil || looks == nil {
		return
	}
	if one.dressed != one.carried || one.ownFigure == nil || one.body.isNew {
		one.dressed, one.body.isNew = one.carried, false
		figure := looks.Figure(one.carried)
		if one.body.people != nil && len(one.body.told) > 0 {
			figure = figure.On(one.body.people.Number, one.body.told)
		}
		if one.ownFigure == nil || figure.Print != one.ownFigure.Print {
			one.ownFigure = figure
		}
	}
	// What changes meanwhile is told together, or not at all if it is as before.
	if one.figure == nil || one.print != one.ownFigure.Print && game.tick-one.figured >= figureTicks {
		one.figure, one.print, one.body.plainPrint, one.figured = one.ownFigure, one.ownFigure.Print, one.ownFigure.Plain().Print, game.tick
	}
}

// sees returns a figure as the page of this player knows it.
func (one *character) sees(figure *items.Figure) *items.Figure {
	if figure == nil || one.seesChoices {
		return figure
	}
	return figure.Plain()
}

// printOf is the print of the figure that the page of this player should have.
func (one *character) printOf(other *character) uint64 {
	if one.seesChoices || other.body == nil {
		return other.print
	}
	return other.body.plainPrint
}

// tellOwnLook begins the look around, and tells what is new about how the
// player's character looks. That comes at once.
func (game *Game) tellOwnLook(player *character, update *Update) {
	view := &player.view
	view.room, view.isBehind = mostSightBytes, player.seesFigures && player.visit.isBehind()
	if player.rest.seesResting && view.sits != player.sits {
		view.sits = player.sits
		update.sight().Sitting = append(update.sight().Sitting, NewSitting{view.own, view.sits})
	}
	if !player.seesFigures {
		return
	}
	if figure := player.sees(player.ownFigure); view.figure != figure.Print {
		view.figure = figure.Print
		update.sight().Figures = append(update.sight().Figures, NewFigure{view.own, figure})
	}
	if view.conditions != player.conditions {
		view.conditions = player.conditions
		update.sight().Conditions = append(update.sight().Conditions, NewConditions{view.own, view.conditions})
	}
}

// takes says whether there is room for so many bytes, and takes it.
func (view *view) takes(bytes int) bool {
	if bytes > view.room {
		return false
	}
	view.room -= bytes
	return true
}

// hasRoom says whether somebody can be described in this update. Pages that do
// not know about figures only have a limit for how many these are.
func (game *Game) hasRoom(player *character, update *Update, one *character) bool {
	if update.Sight != nil && len(update.Sight.Others) >= game.mostOthers {
		return false
	}
	if !player.seesFigures {
		return true
	}
	look := game.options.World.Look(one.look)
	bytes := ThingBytes(&look) + len(one.name)
	if one.figure != nil {
		bytes += one.figure.Bytes
	}
	return player.view.takes(bytes)
}

// ThingBytes is how long a Thing with this look is in a message at most, without
// its figure.
func ThingBytes(look *world.Look) int {
	return 112 + len(look.Name) + len(look.Image) + len(look.Animation)
}

// FigureBytes is how long a NewFigure is in a message at most.
func FigureBytes(figure *items.Figure) int { return 16 + figure.Bytes }

// wait puts somebody among those whose figures are told next, if they have
// waited longer than another one there. There are never more than fit into an
// update, because in a crowd this happens for every pair.
func (view *view) wait(waiting []int, index int) []int {
	since := view.others[index].waits
	place := len(waiting)
	for place > 0 && since < view.others[waiting[place-1]].waits {
		place--
	}
	if place >= mostFigures {
		return waiting
	}
	return slices.Insert(waiting[:min(len(waiting), mostFigures-1)], place, index)
}
