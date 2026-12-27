// Package story has the rules for quests and for what people say. The conditions
// and effects of the world are here once, for talks and whatever else uses them.
// It knows nothing of places.
package story

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
)

// Book has all quests, talks and triggers of the world, by the names that the
// world gives them. Nobody changes it. No player may learn these names, nor
// anything that is not in a Reply or a Journal.
type Book struct {
	Quests   map[string]*Quest
	Talks    map[string]*Talk
	Triggers map[string]*Trigger
	Catalog  *items.Catalog
	// uses has the triggers for using an item, by its definition.
	uses map[string]*Trigger
}

// Quest is what the world says about a quest.
type Quest struct {
	Name        string `json:"name"`
	CanRepeat   bool   `json:"can_be_repeated"`
	RepeatAfter int64  `json:"repeat_after_seconds"`
	Parts       []Part `json:"parts"`
}

// Part is a part of a quest. Without needs it has all from the start.
type Part struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Text  string `json:"text"`
	Item  *Need  `json:"needs_item"`
	Kills int64  `json:"needs_kills"`
	// Inside is the part around this one, or empty.
	Inside string `json:"inside"`
}

// Need is an item that a part needs.
type Need struct {
	Item  string `json:"item"`
	Named string `json:"named"`
	Count int64  `json:"count"`
	// IsKept: the player keeps it at the end, and it is an ordinary one then.
	IsKept bool `json:"is_kept"`
	// Image is what the item looks like where one finds it.
	Image string `json:"-"`
}

// Talk is what somebody says to players.
type Talk struct {
	Quest    string    `json:"quest"`
	Openings []Opening `json:"openings"`
	Topics   []Topic   `json:"topics"`
}

// Opening says which topics count. An empty Talk means that nothing is said.
type Opening struct {
	If      []Condition `json:"if"`
	Talk    string      `json:"talk"`
	Service string      `json:"service"`
}

// Topic is one thing that is said.
type Topic struct {
	Talk         string `json:"talk"`
	ID           string `json:"id"`
	Title        string `json:"title"`
	ShowsPlayer  bool   `json:"shows_player"`
	SaidWhen     string `json:"said_when"`
	Offer        string `json:"offer"`
	IsPart       bool   `json:"is_part"`
	IsIncomplete bool   `json:"is_incomplete"`
	Steps        []Step `json:"steps"`
}

// Condition is one of those in docs/WORLD_DIALOGUE.md of atrinik/content.
type Condition struct {
	Check  string `json:"check"`
	Not    bool   `json:"not"`
	Quest  string `json:"quest"`
	Part   string `json:"part"`
	Count  int64  `json:"count"`
	Item   string `json:"item"`
	Named  string `json:"named"`
	Gender string `json:"gender"`
	Race   string `json:"race"`
	Option string `json:"option"`
	Spell  string `json:"spell"`
	// Direction is for a step, and the rest is what an item is used on: a thing
	// with the name Named in this Layer, at most so many Tiles away.
	Direction string `json:"direction"`
	Layer     string `json:"layer"`
	Tiles     int64  `json:"tiles"`
}

// Step is one step of a topic. Exactly one of the first ones is there.
type Step struct {
	Say      string   `json:"say"`
	SayOneOf []string `json:"say_one_of"`
	Tell     string   `json:"tell"`
	Answer   string   `json:"answer"`
	Show     string   `json:"show"`
	Choose   []Case   `json:"choose"`
	GoOnWith string   `json:"go_on_with"`
	Service  string   `json:"service"`
	Do       string   `json:"do"`

	Color   string `json:"color"`
	LeadsTo string `json:"leads_to"`
	With    string `json:"with"`
	Text    string `json:"text"`
	// What effects need.
	Quest         string         `json:"quest"`
	Part          string         `json:"part"`
	Item          string         `json:"item"`
	Named         string         `json:"named"`
	Count         int64          `json:"count"`
	Fields        map[string]any `json:"fields"`
	Holds         []Holds        `json:"holds"`
	Spell         string         `json:"spell"`
	Texts         []string       `json:"texts"`
	Help          string         `json:"help"`
	Seconds       int64          `json:"seconds"`
	Plane         string         `json:"plane"`
	Level         int32          `json:"layer"`
	X             int64          `json:"x"`
	Y             int64          `json:"y"`
	SetsSafePlace bool           `json:"sets_safe_place"`
	// Forecast has what is said of each of weather.Outlooks.
	Forecast map[string]string `json:"forecast"`
}

// Case is one way to go on.
type Case struct {
	If    []Condition `json:"if"`
	Steps []Step      `json:"steps"`
	// Prevents is only for a Trigger: what usually happens does not.
	Prevents bool `json:"prevents"`
}

// Holds is something inside an item that is given.
type Holds struct {
	Proto  string         `json:"proto"`
	Fields map[string]any `json:"fields"`
	Holds  []Holds        `json:"inventory"`
}

// ReadQuest reads the fields of a definition.
func ReadQuest(data []byte) (*Quest, error) {
	quest, err := read[Quest](data)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	for index := range quest.Parts {
		part := &quest.Parts[index]
		if part.ID == "" || seen[part.ID] || part.Inside != "" && !seen[part.Inside] || part.Item != nil && part.Item.Count < 1 || part.Kills < 0 {
			return nil, errors.New("the parts of a quest are not in order")
		}
		seen[part.ID] = true
	}
	return quest, nil
}

// ReadTalk reads the fields of a definition.
func ReadTalk(data []byte) (*Talk, error) { return read[Talk](data) }

func read[Value any](data []byte) (*Value, error) {
	var document struct {
		Fields *Value `json:"fields"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	if document.Fields == nil {
		return nil, errors.New("a definition has no fields")
	}
	return document.Fields, nil
}

// steps calls visit for each step of all talks and triggers.
func (book *Book) steps(visit func(step *Step)) {
	var look func(steps []Step)
	look = func(steps []Step) {
		for index := range steps {
			visit(&steps[index])
			for _, one := range steps[index].Choose {
				look(one.Steps)
			}
		}
	}
	for _, talk := range book.Talks {
		for index := range talk.Topics {
			look(talk.Topics[index].Steps)
		}
	}
	for _, trigger := range book.Triggers {
		for index := range trigger.Cases {
			look(trigger.Cases[index].Steps)
		}
	}
}

// Items calls visit for each item that a talk or a trigger gives, takes, shows or
// asks for, or that a quest needs. What is only inside of another one can be something
// that is no item.
func (book *Book) Items(visit func(definition string, isInside bool)) {
	for _, quest := range book.Quests {
		for index := range quest.Parts {
			if need := quest.Parts[index].Item; need != nil {
				visit(need.Item, false)
			}
		}
	}
	for _, trigger := range book.Triggers {
		if trigger.Item != "" {
			visit(trigger.Item, false)
		}
		for _, one := range trigger.Cases {
			for _, condition := range one.If {
				if condition.Item != "" {
					visit(condition.Item, false)
				}
			}
		}
	}
	var look func(holds []Holds)
	look = func(holds []Holds) {
		for index := range holds {
			visit(holds[index].Proto, true)
			look(holds[index].Holds)
		}
	}
	book.steps(func(step *Step) {
		if step.Show != "" {
			visit(step.Show, false)
		}
		if step.Item != "" {
			visit(step.Item, false)
		}
		look(step.Holds)
	})
}

// Moves calls visit for each place to which a talk or a trigger sends somebody,
// until one fails.
func (book *Book) Moves(visit func(plane string, level int32, x, y int64) error) error {
	var failed error
	book.steps(func(step *Step) {
		if step.Do == "send_to" && failed == nil {
			failed = visit(step.Plane, step.Level, step.X, step.Y)
		}
	})
	return failed
}

// CheckGifts finds mistakes in what talks and triggers give. The catalog has to be there.
func (book *Book) CheckGifts() error {
	var failed error
	book.steps(func(step *Step) {
		if step.Do != "give" {
			return
		}
		for _, one := range book.Given(step.Item, step.Fields, step.Count, step.Holds) {
			if stack := (items.Stack{Item: one.Item, Count: one.Count}); stack.View().IsUnusable {
				failed = fmt.Errorf("a talk gives %q, or something in it, which is no item", step.Item)
			}
		}
	})
	return failed
}

// Speaks says whether somebody with this talk ever says anything.
func (book *Book) Speaks(talk string) bool {
	found := book.Talks[talk]
	return found != nil && slices.ContainsFunc(found.Openings, func(one Opening) bool { return one.Talk != "" || one.Service != "" })
}

// Own is what a player's character has that a story is about. Whatever changes
// it returns a new one, so that all of it counts or nothing.
type Own struct {
	Quests  *character.Quests
	Spells  *character.Spells
	Carried *items.Carried
}

// Scene is what conditions look at, and what effects work with.
type Scene struct {
	Own
	// Player and Speaker are names. Option tells apart characters with the same
	// talk.
	Player, Speaker, Option string
	IsMale, IsFemale        bool
	// Fights: the speaker fights somebody, of the race EnemyRace. FightsPlayer:
	// that is this player.
	Fights, FightsPlayer bool
	EnemyRace            string
	// UsesBow: the speaker can use a bow.
	UsesBow bool
	// HasTrade: the speaker trades. HasOffers: there is something for this player
	// now.
	HasTrade, HasOffers bool
	// CanChooseLook: the player's character is of a people that can choose something
	// for its look. HasChosenLook: it has.
	CanChooseLook, HasChosenLook bool
	// Faces is the direction of a step, in words. IsNear says whether an item is
	// used on a thing in this layer, with this name and so close.
	Faces  string
	IsNear func(layer, named string, tiles int64) bool

	// Outlook is what weather there is and comes, as some of weather.Outlooks.
	Outlook func() []string

	Now    time.Time
	Keys   *items.NewKeys
	Random *rand.Rand
}

// Holds says whether every condition holds for sure.
func (book *Book) Holds(scene *Scene, conditions []Condition) bool {
	holds, err := book.all(scene, conditions)
	return holds && err == nil
}

// all says whether every condition holds. It fails if that depends on one that
// the server does not know yet.
func (book *Book) all(scene *Scene, conditions []Condition) (bool, error) {
	var unknown error
	for index := range conditions {
		holds, err := book.holds(scene, &conditions[index])
		switch {
		case err != nil:
			unknown = err
		case !holds:
			return false, nil
		}
	}
	return unknown == nil, unknown
}

func (book *Book) holds(scene *Scene, condition *Condition) (bool, error) {
	holds := false
	switch condition.Check {
	case "quest_begun":
		holds = stateOf(scene.Quests, condition.Quest) != ""
	case "quest_completed":
		holds = stateOf(scene.Quests, condition.Quest) == Completed
	case "quest_failed":
		holds = stateOf(scene.Quests, condition.Quest) == Failed
	case "part_begun":
		holds = partState(scene.Quests, condition.Quest, condition.Part) != ""
	case "part_completed":
		holds = partState(scene.Quests, condition.Quest, condition.Part) == Completed
	case "part_failed":
		holds = partState(scene.Quests, condition.Quest, condition.Part) == Failed
	case "part_has_all", "part_misses":
		part := book.Part(condition.Quest, condition.Part)
		if part == nil {
			return false, notBuilt("quest " + condition.Quest)
		}
		// For part_has_all, Count is 0.
		holds = part.missing(&scene.Own, condition.Quest) == condition.Count
	case "carries":
		holds = scene.Carried.CountOf(condition.Item, condition.Named) > 0
	case "knows_spell":
		holds = scene.Spells.Knows(condition.Spell)
	case "gender":
		holds = condition.Gender == "male" && scene.IsMale || condition.Gender == "female" && scene.IsFemale
	case "speaker_fights":
		holds = scene.Fights
	case "speaker_fights_player":
		holds = scene.FightsPlayer
	case "speaker_fights_a":
		holds = scene.Fights && scene.EnemyRace == condition.Race
	case "speaker_uses_bow":
		holds = scene.UsesBow
	case "has_offers":
		holds = scene.HasOffers
	case "can_choose_look":
		holds = scene.CanChooseLook
	case "has_chosen_look":
		holds = scene.HasChosenLook
	case "event_option":
		holds = scene.Option == condition.Option
	case "faces":
		if scene.Faces == "" {
			return false, notBuilt("faces without a step")
		}
		holds = scene.Faces == condition.Direction
	case "used_on":
		if scene.IsNear == nil {
			return false, notBuilt("used_on without an item")
		}
		holds = scene.IsNear(condition.Layer, condition.Named, condition.Tiles)
	default:
		return false, notBuilt(condition.Check)
	}
	return holds != condition.Not, nil
}
