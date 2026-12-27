package game

import (
	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/looks"
)

// body is what a player has chosen for the look of a character. It is nil for a
// creature.
type body struct {
	people *looks.People
	chosen looks.Choices
	// told is what browsers are told of it. isNew: the figure does not have it yet.
	told  []uint32
	isNew bool
	// plainPrint is the print of the figure that others see, for pages that do not
	// know what was chosen.
	plainPrint uint64
}

func (body *body) choose(chosen looks.Choices) {
	body.chosen, body.told, body.isNew = chosen, chosen.Told(), true
}

// changeLook gives a character another look, which is saved with its money.
func (game *Game) changeLook(one *character, chosen looks.Choices) {
	self := saved.Self{}
	if one.state.Self != nil {
		self = *one.state.Self
	}
	self.Fields = chosen.Save(self.Fields)
	one.state.Self = &self
	one.body.choose(chosen)
	if game.options.Changed != nil {
		game.options.Changed()
	}
}
