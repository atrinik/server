package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/looks"
)

// lookChoices is the definition that says what players can choose for the look of
// a character. docs/WORLD_LOOKS.md in atrinik/content explains it. The rest of it
// is for browsers, which have it from their own release.
type lookChoices struct {
	Options []struct {
		Number      uint32 `json:"number"`
		FreeColours bool   `json:"free_colours"`
		Values      []struct {
			Number uint32 `json:"number"`
		} `json:"values"`
	} `json:"options"`
	Peoples []struct {
		Number uint32 `json:"number"`
		Bodies []struct {
			AgeGroup any `json:"age_group"`
		} `json:"bodies"`
		Offers []struct {
			Option uint32   `json:"option"`
			Values []uint32 `json:"values"`
		} `json:"offers"`
	} `json:"peoples"`
	Looks []struct {
		Look   string `json:"look"`
		People uint32 `json:"people"`
	} `json:"looks"`
}

// HasChoices says whether the world says what players can choose for a look.
func (world *World) HasChoices() bool { return world.peoples != nil }

// Offers are what the peoples can choose who can choose something, always in the
// same order. Nobody may change them.
func (world *World) Offers() []*playv1alpha1.PeopleChoices { return world.offers }

// OffersOf tells browsers what one people can choose. Without a people it is nil.
func OffersOf(people *looks.People) *playv1alpha1.PeopleChoices {
	if people == nil {
		return nil
	}
	told := &playv1alpha1.PeopleChoices{People: people.Number}
	for _, offer := range people.Offers {
		told.Options = append(told.Options, &playv1alpha1.ChoiceOption{Option: offer.Option, Values: offer.Values, AnyColour: offer.AnyColour})
	}
	return told
}

// readChoices reads the list. The looks of players have to be there.
func (surveyor *surveyor) readChoices() error {
	for row, err := range surveyor.pack.DefinitionsOfType(surveyor.ctx, "look_choices") {
		if err != nil {
			return err
		}
		var document struct {
			Fields *lookChoices `json:"fields"`
		}
		if err := json.Unmarshal([]byte(row.Document), &document); err != nil || document.Fields == nil || surveyor.world.HasChoices() {
			return errors.Join(errors.New("what players can choose for a look cannot be read, or is there twice"), err)
		}
		if err := surveyor.world.useChoices(document.Fields); err != nil {
			return fmt.Errorf("what players can choose for a look: %w", err)
		}
	}
	return nil
}

func (world *World) useChoices(list *lookChoices) error {
	type option struct {
		values map[uint32]bool
		isFree bool
	}
	options := make(map[uint32]option)
	for _, one := range list.Options {
		if _, isKnown := options[one.Number]; isKnown || !isEntry(one.Number) {
			return fmt.Errorf("the option %d is there twice, or cannot have this number", one.Number)
		}
		values := map[uint32]bool{0: true} // None is always there.
		for _, value := range one.Values {
			if values[value.Number] || !isEntry(value.Number) {
				return fmt.Errorf("the value %d of the option %d is there twice, or cannot have this number", value.Number, one.Number)
			}
			values[value.Number] = true
		}
		options[one.Number] = option{values, one.FreeColours}
	}
	world.peoples = make(map[uint32]*looks.People)
	for _, one := range list.Peoples {
		if world.peoples[one.Number] != nil || !isEntry(one.Number) {
			return fmt.Errorf("the people %d is there twice, or cannot have this number", one.Number)
		}
		for _, body := range one.Bodies {
			if body.AgeGroup == nil {
				continue
			}
			if _, isYounger, err := paceOf(body.AgeGroup); err != nil || isYounger {
				return errors.Join(fmt.Errorf("the people %d has a body that is no grown person's", one.Number), err)
			}
		}
		people := &looks.People{Number: one.Number}
		for _, offer := range one.Offers {
			known, isKnown := options[offer.Option]
			if !isKnown || slices.ContainsFunc(offer.Values, func(value uint32) bool { return !known.values[value] }) {
				return fmt.Errorf("the people %d is offered the option %d, or a value of it, which is missing", one.Number, offer.Option)
			}
			people.Offers = append(people.Offers, looks.Offer{Option: offer.Option, Values: offer.Values, AnyColour: known.isFree})
		}
		if world.peoples[one.Number] = people; people.CanChoose() {
			world.offers = append(world.offers, OffersOf(people))
		}
	}
	// The rest of the limits are those of the messages.
	if _, err := play.EncodeServer(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Characters{Characters: &playv1alpha1.Characters{Offers: world.offers}}}); err != nil {
		return fmt.Errorf("browsers cannot be told of what is offered: %w", err)
	}
	for _, one := range list.Looks {
		people := world.peoples[one.People]
		index := slices.IndexFunc(world.players, func(player PlayerLook) bool { return player.ID == one.Look })
		if people == nil || index < 0 || world.players[index].People != nil {
			return fmt.Errorf("the look %q is there twice or is none, or its people is missing", one.Look)
		}
		world.players[index].People = people
	}
	for _, player := range world.players {
		if player.People == nil {
			return fmt.Errorf("the look %q has no people", player.ID)
		}
	}
	return nil
}

func isEntry(number uint32) bool { return number > 0 && number <= play.MaximumOfferedChoice }
