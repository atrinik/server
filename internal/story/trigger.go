package story

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// When says what starts a trigger. Only players do.
type When string

// All that can start one.
const (
	// Reach: a player enters the tile of a thing.
	Reach When = "reach"
	// UseItem: a player uses an item, by itself or on something.
	UseItem When = "use_item"
	// PickUp: a player is about to take a thing where it lies in the world.
	PickUp When = "pick_up"
)

// Trigger is what happens when somebody does something.
type Trigger struct {
	When When `json:"when"`
	// Item is what is used, by its definition.
	Item string `json:"item"`
	// StaysForOthers: each player finds the things for themselves.
	StaysForOthers bool `json:"stays_for_others"`
	// Cases: the first that holds counts.
	Cases []Case `json:"cases"`
}

// ReadTrigger reads the fields of a definition. A field that this server does
// not know could be the most important one, so it is a mistake.
func ReadTrigger(data []byte) (*Trigger, error) {
	fields, err := read[json.RawMessage](data)
	if err != nil {
		return nil, err
	}
	reader := json.NewDecoder(bytes.NewReader(*fields))
	reader.DisallowUnknownFields()
	trigger := &Trigger{}
	return trigger, reader.Decode(trigger)
}

// Event is what comes of a trigger.
type Event struct {
	Reply
	// Prevents: what usually happens does not.
	Prevents bool
	// Happens: something comes of it that the player may notice.
	Happens bool
}

// Happen works out what a trigger does. Without a case that holds that is
// nothing. All conditions see the world as it was before, and if a step is not
// possible, none is done.
func (book *Book) Happen(scene *Scene, trigger *Trigger) (*Event, error) {
	run := &run{book: book, scene: scene, reply: Reply{Own: scene.Own}}
	for index := range trigger.Cases {
		one := &trigger.Cases[index]
		holds, err := book.all(scene, one.If)
		if err != nil {
			return nil, err
		}
		if !holds {
			continue
		}
		for index := range one.Steps {
			if err := run.do(&one.Steps[index]); err != nil {
				return nil, err
			}
		}
		happens := len(run.reply.Lines) > 0 || run.reply.Move != nil || run.reply.Own != scene.Own
		return &Event{Reply: run.reply, Prevents: one.Prevents, Happens: happens}, nil
	}
	return &Event{Reply: run.reply}, nil
}

// ForUse is the trigger for using an item of a definition, or nil.
func (book *Book) ForUse(definition string) *Trigger { return book.uses[definition] }

// need is what a condition or an effect needs besides a player.
type need uint8

const (
	nothing need = iota
	aSpeaker
	aStep
	aUse
	aThing // that is picked up
)

func (need need) isMetBy(when When) bool {
	return need == nothing || need == aStep && when == Reach || need == aUse && when == UseItem || need == aThing && when == PickUp
}

// checks has every condition of holds, and effects every effect of act. A trigger
// with another one is refused when the world loads.
var (
	checks = map[string]need{
		"quest_begun": nothing, "quest_completed": nothing, "quest_failed": nothing,
		"part_begun": nothing, "part_completed": nothing, "part_failed": nothing, "part_has_all": nothing, "part_misses": nothing,
		"carries": nothing, "knows_spell": nothing, "gender": nothing, "can_choose_look": nothing, "has_chosen_look": nothing,
		"speaker_fights": aSpeaker, "speaker_fights_player": aSpeaker, "speaker_fights_a": aSpeaker, "speaker_uses_bow": aSpeaker,
		"has_offers": aSpeaker, "event_option": aSpeaker,
		"faces": aStep, "used_on": aUse,
	}
	effects = map[string]need{
		"start_part": nothing, "complete_part": nothing, "fail_part": nothing, "give": nothing, "take": nothing, "teach": nothing,
		"send_to": nothing, "hint": nothing,
		"cast": aSpeaker, "say_aloud": aSpeaker, "say_aloud_one_of": aSpeaker, "close": aSpeaker, "open_trade": aSpeaker,
		"change_item": aThing,
	}
	directions = []string{"north", "northeast", "east", "southeast", "south", "southwest", "west", "northwest"}
)

// Layers are those whose things never go away, so that an item can be used on
// them.
var Layers = []string{"floor", "mask", "wall"}

// MostTiles is how far away a thing can be that an item is used on.
const MostTiles = 8

// checkTriggers finds mistakes in triggers, and all that this server cannot do.
func (book *Book) checkTriggers() error {
	book.uses = make(map[string]*Trigger)
	for name, trigger := range book.Triggers {
		if err := book.checkTrigger(trigger); err != nil {
			return fmt.Errorf("trigger %q: %w", name, err)
		}
		if trigger.When != UseItem {
			continue
		}
		if book.uses[trigger.Item] != nil {
			return fmt.Errorf("trigger %q: there is another one for %q", name, trigger.Item)
		}
		book.uses[trigger.Item] = trigger
	}
	return nil
}

func (book *Book) checkTrigger(trigger *Trigger) error {
	switch {
	case trigger.When != Reach && trigger.When != UseItem && trigger.When != PickUp:
		return fmt.Errorf("the server does not know when %q is", trigger.When)
	case (trigger.When == UseItem) != (trigger.Item != ""):
		return errors.New("an item belongs to use_item, and to nothing else")
	case trigger.StaysForOthers && trigger.When != PickUp:
		return errors.New("only what is picked up can stay for others")
	case len(trigger.Cases) == 0:
		return errors.New("nothing ever happens")
	}
	for index := range trigger.Cases {
		one := &trigger.Cases[index]
		if one.Prevents && trigger.When == Reach {
			return errors.New("nobody can be prevented from reaching a place")
		}
		change := map[string]any{}
		for index := range one.If {
			if err := book.checkCondition(&one.If[index], trigger.When); err != nil {
				return err
			}
		}
		for index := range one.Steps {
			step := &one.Steps[index]
			if err := book.checkStep(step, trigger.When); err != nil {
				return err
			}
			if step.Do == "change_item" {
				maps.Copy(change, step.Fields)
			}
			if step.Do == "give" && trigger.StaysForOthers {
				return errors.New("what stays for others cannot give anything besides, because it can be picked up again and again")
			}
		}
		// Otherwise somebody could take as many as they like, and pass them on.
		vanishes := change["is_quest_item"] == true || change["vanishes_when_dropped"] == true
		if isLast := index == len(trigger.Cases)-1; trigger.StaysForOthers && (!vanishes && !one.Prevents || isLast && len(one.If) > 0) {
			return errors.New("what stays for others has to vanish when it is dropped, in every case, and the last case has to hold always")
		}
	}
	return nil
}

func (book *Book) checkCondition(condition *Condition, when When) error {
	need, isKnown := checks[condition.Check]
	switch {
	case !isKnown:
		return fmt.Errorf("the server does not know the condition %q", condition.Check)
	case !need.isMetBy(when):
		return fmt.Errorf("the condition %q does not go with %s", condition.Check, when)
	case need == aStep && !slices.Contains(directions, condition.Direction):
		return fmt.Errorf("%q is no direction", condition.Direction)
	case need == aUse && (!slices.Contains(Layers, condition.Layer) || condition.Named == "" || condition.Tiles < 1 || condition.Tiles > MostTiles):
		return fmt.Errorf("an item cannot be used on a thing %d tiles away in the layer %q", condition.Tiles, condition.Layer)
	case condition.Check == "carries" && condition.Item == "" || condition.Check == "knows_spell" && condition.Spell == "" ||
		condition.Check == "gender" && condition.Gender != "male" && condition.Gender != "female":
		return fmt.Errorf("the condition %q does not say of what", condition.Check)
	case strings.HasPrefix(condition.Check, "part_") && condition.Part == "" || strings.HasPrefix(condition.Check, "quest_") && condition.Quest == "":
		return fmt.Errorf("the condition %q names no quest", condition.Check)
	}
	return book.CheckConditions([]Condition{*condition})
}

func (book *Book) checkStep(step *Step, when When) error {
	need, isKnown := effects[step.Do]
	switch {
	case step.Say != "" || step.SayOneOf != nil || step.Answer != "" || step.Show != "" || step.Choose != nil || step.GoOnWith != "" || step.Service != "" || step.Tell != "" && step.Do != "":
		return errors.New("a step has to be one line, or one effect")
	case step.Tell != "" && step.Do == "":
		// Nobody speaks, and nothing is traded.
		if strings.Contains(step.Tell, "{speaker}") || strings.Contains(step.Tell, "{item}") {
			return errors.New("a line needs a name that is not there")
		}
	case !isKnown:
		return fmt.Errorf("the server does not know the effect %q", step.Do)
	case !need.isMetBy(when):
		return fmt.Errorf("the effect %q does not go with %s", step.Do, when)
	case strings.HasSuffix(step.Do, "_part") && step.Part == "":
		return fmt.Errorf("the effect %q names no quest", step.Do)
	case (step.Do == "give" || step.Do == "take") && step.Item == "" || step.Do == "teach" && step.Spell == "" || step.Do == "change_item" && len(step.Fields) == 0:
		return fmt.Errorf("the effect %q does not say of what", step.Do)
	}
	if step.Part != "" && book.Part(step.Quest, step.Part) == nil {
		return fmt.Errorf("the part %q of the quest %q is missing", step.Part, step.Quest)
	}
	return nil
}

// Marks calls visit for each kind of thing that an item can be used on.
func (book *Book) Marks(visit func(layer, named string)) {
	for _, trigger := range book.Triggers {
		for _, one := range trigger.Cases {
			for _, condition := range one.If {
				if condition.Check == "used_on" {
					visit(condition.Layer, condition.Named)
				}
			}
		}
	}
}
