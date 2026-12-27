package story

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/weather"
)

// Hello is the topic that a talk begins with.
const Hello = "hello"

// Why nothing is said. Nothing has changed then.
var (
	// ErrNothing: there is nothing to say to this player now.
	ErrNothing = errors.New("nothing to say")
	// ErrNotPossible: it cannot be done now.
	ErrNotPossible = errors.New("not possible")
)

// notBuilt says that a talk needs something that the server cannot do yet.
type notBuilt string

func (what notBuilt) Error() string { return "the server cannot do this yet: " + string(what) }

func (notBuilt) Is(target error) bool { return target == ErrNotPossible }

// PartKind is what a part of a speech is.
type PartKind uint8

// The kinds. The last two say what has just happened.
const (
	Text PartKind = iota
	Shown
	Received
	HandedOver
)

// SpeechPart is a text, or an item.
type SpeechPart struct {
	Kind        PartKind
	Text, Color string
	// Item is nil for a text.
	Item *items.View
}

// Choice is an answer that the player can give. All but the Text is only for
// the server.
type Choice struct {
	Text string
	// Topic is what it leads to, or empty if the talk ends. With is the talk of
	// somebody else near who replies.
	Topic, With string
}

// Speech is what the player reads in the window.
type Speech struct {
	// Title is empty for the name of the speaker.
	Title       string
	ShowsPlayer bool
	Parts       []SpeechPart
	Choices     []Choice
}

// LineKind is what a line is.
type LineKind uint8

// The kinds.
const (
	Told LineKind = iota
	Aloud
	Hint
)

// Line is a text outside of the window.
type Line struct {
	Kind              LineKind
	Text, Color, Help string
	Seconds           int64
}

// Move is where the player's character goes, and whether it wakes up there from
// now on.
type Move struct {
	Plane     string
	Level     int32
	X, Y      int64
	IsNewSafe bool
}

// Reply is what comes of an answer. All of it counts at once.
type Reply struct {
	Own Own
	// Speech is nil if there is nothing to read.
	Speech *Speech
	Lines  []Line
	Move   *Move
	// Cast is a spell that the speaker casts on the player, or nil.
	Cast *items.Spell
	// OpensTrade: the window with what the speaker offers opens.
	OpensTrade bool
	// Change is what is different about an item that is picked up.
	Change character.Fields
}

// The most that a browser can be told at once.
const (
	mostParts       = 64
	mostSpeechBytes = 4096
	mostChoices     = 16
	mostChoiceBytes = 256
	mostSeconds     = 3600
)

// Say works out what somebody with a talk says about a topic, and what comes of
// it. All conditions see the world as it was before. If anything of it is not
// possible, nothing is.
func (book *Book) Say(scene *Scene, talk, topic string) (*Reply, error) {
	found := book.Talks[talk]
	if found == nil {
		return nil, ErrNothing
	}
	now := *scene
	if found.Quest != "" {
		now.Own = book.beginAgain(now.Own, found.Quest, scene.Now.Unix())
	}
	opening, err := book.open(&now, found)
	if err != nil {
		return nil, err
	}
	run := &run{book: book, scene: &now, talk: found, name: opening.Talk, reply: Reply{Own: now.Own}, speech: Speech{}}
	first := run.topic(topic)
	if first == nil || first.IsPart || first.SaidWhen != "" {
		return nil, ErrNothing
	}
	steps, err := run.choose(first, 0)
	if err != nil {
		return nil, err
	}
	if len(steps) == 0 {
		return nil, ErrNothing
	}
	run.speech.Title, run.speech.ShowsPlayer = items.Short(first.Title), first.ShowsPlayer
	for _, step := range steps {
		if err := run.do(step); err != nil {
			return nil, err
		}
	}
	if !run.isClosed && len(run.speech.Parts) > 0 {
		run.reply.Speech = &run.speech
	}
	return &run.reply, nil
}

// What happens in a trade, for Remark.
const (
	Bought         = "bought"
	Sold           = "sold"
	TooLittleMoney = "too_little_money"
	TooHeavy       = "too_heavy"
	SoldOut        = "sold_out"
	NotNeeded      = "not_needed"
)

// Remark is what somebody says when something happens in a trade, about an offer
// or an item with a name. Most of the time that is nothing.
func (book *Book) Remark(scene *Scene, talk, when, offer, item string) []Line {
	found := book.Talks[talk]
	if found == nil {
		return nil
	}
	now := *scene
	if found.Quest != "" {
		now.Own = book.beginAgain(now.Own, found.Quest, scene.Now.Unix())
	}
	opening, err := book.open(&now, found)
	if err != nil {
		return nil
	}
	var topic *Topic
	for index := range found.Topics {
		// The one for this offer comes first.
		if one := &found.Topics[index]; one.Talk == opening.Talk && one.SaidWhen == when && (one.Offer == offer || one.Offer == "" && topic == nil) {
			topic = one
			if one.Offer == offer {
				break
			}
		}
	}
	run := &run{book: book, scene: &now, talk: found, name: opening.Talk, item: item}
	if topic == nil || topic.IsIncomplete {
		return nil
	}
	steps, err := run.choose(topic, 0)
	if err != nil {
		return nil
	}
	for _, step := range steps {
		// Nothing but words: what was traded is settled already.
		switch text := step.Say; {
		case len(step.SayOneOf) > 0:
			text = step.SayOneOf[now.Random.IntN(len(step.SayOneOf))]
			fallthrough
		case text != "":
			run.line(Line{Kind: Told, Text: run.fill(text, step), Color: step.Color})
		}
	}
	return run.reply.Lines
}

// open finds the first opening that fits.
func (book *Book) open(scene *Scene, talk *Talk) (*Opening, error) {
	for index := range talk.Openings {
		opening := &talk.Openings[index]
		fits, err := book.all(scene, opening.If)
		if err != nil {
			return nil, err
		}
		if !fits {
			continue
		}
		if opening.Service != "" {
			return nil, notBuilt("service " + opening.Service)
		}
		return opening, nil
	}
	return nil, ErrNothing
}

// run works out one topic.
type run struct {
	book     *Book
	scene    *Scene
	talk     *Talk
	name     string // of the topics that count
	reply    Reply
	speech   Speech
	bytes    int
	isClosed bool
	item     string // what is traded
}

func (run *run) topic(id string) *Topic {
	index := slices.IndexFunc(run.talk.Topics, func(one Topic) bool { return one.Talk == run.name && one.ID == id })
	if run.name == "" || index < 0 {
		return nil
	}
	return &run.talk.Topics[index]
}

// mostTopics is how many topics one answer can lead through.
const mostTopics = 32

// choose lists the steps of a topic that are done, with those of the topics it
// goes on with.
func (run *run) choose(topic *Topic, depth int) ([]*Step, error) {
	if topic == nil || depth > mostTopics {
		return nil, errors.New("a topic goes on with none, or with itself")
	}
	if topic.IsIncomplete {
		return nil, notBuilt("a topic that is not complete")
	}
	var steps []*Step
	add := func(all []Step) error {
		for index := range all {
			step := &all[index]
			if step.GoOnWith == "" {
				steps = append(steps, step)
				continue
			}
			rest, err := run.choose(run.topic(step.GoOnWith), depth+1)
			if err != nil {
				return err
			}
			steps = append(steps, rest...)
		}
		return nil
	}
	for index := range topic.Steps {
		step := &topic.Steps[index]
		if step.Choose == nil {
			if err := add(topic.Steps[index : index+1]); err != nil {
				return nil, err
			}
			continue
		}
		for index := range step.Choose {
			fits, err := run.book.all(run.scene, step.Choose[index].If)
			if err != nil {
				return nil, err
			}
			if fits {
				if err := add(step.Choose[index].Steps); err != nil {
					return nil, err
				}
				break
			}
		}
	}
	return steps, nil
}

func (run *run) do(step *Step) error {
	switch {
	case step.Say != "":
		run.show(SpeechPart{Text: run.fill(step.Say, step), Color: step.Color})
	case len(step.SayOneOf) > 0:
		run.show(SpeechPart{Text: run.fill(step.SayOneOf[run.scene.Random.IntN(len(step.SayOneOf))], step), Color: step.Color})
	case step.Tell != "":
		run.line(Line{Kind: Told, Text: run.fill(step.Tell, step), Color: step.Color})
	case step.Answer != "":
		if len(run.speech.Choices) < mostChoices {
			run.speech.Choices = append(run.speech.Choices, Choice{Text: items.Cut(run.fill(step.Answer, step), mostChoiceBytes), Topic: step.LeadsTo, With: step.With})
		}
	case step.Show != "":
		view := run.book.Catalog.Look(step.Show)
		run.show(SpeechPart{Kind: Shown, Text: run.fill(step.Text, step), Item: &view})
	case step.Service != "":
		return notBuilt("service " + step.Service)
	default:
		return run.act(step)
	}
	return nil
}

// act does what a step is for. Triggers and scripts have the same effects.
func (run *run) act(step *Step) error {
	own, book := &run.reply.Own, run.book
	switch step.Do {
	case "start_part", "complete_part", "fail_part":
		if book.Part(step.Quest, step.Part) == nil {
			return notBuilt("quest " + step.Quest)
		}
		if step.Do == "start_part" {
			*own = book.start(*own, step.Quest, step.Part)
			return nil
		}
		state := Completed
		if step.Do == "fail_part" {
			state = Failed
		}
		var taken []items.Stack
		*own, taken = book.end(*own, step.Quest, step.Part, state, run.scene)
		for index := range taken {
			run.handOver(&taken[index])
		}
	case "give":
		all := book.Given(step.Item, step.Fields, step.Count, step.Holds)
		after, isGiven := give(own.Carried, run.scene.Keys, all)
		if !isGiven {
			return ErrNotPossible
		}
		own.Carried = after
		stack := items.Stack{Item: all[0].Item, Count: all[0].Count}
		view := stack.View()
		run.show(SpeechPart{Kind: Received, Text: run.fill(step.Text, step), Item: &view})
	case "take":
		if own.Carried.CountOf(step.Item, step.Named) < max(step.Count, 1) {
			return ErrNotPossible
		}
		var taken []items.Stack
		own.Carried, taken = own.Carried.TakeAway(step.Item, step.Named, max(step.Count, 1))
		for index := range taken {
			run.handOver(&taken[index])
		}
	case "teach":
		spell := book.Catalog.Spell(step.Spell)
		if spell == nil || !spell.CanBeCast {
			return notBuilt("the spell " + step.Spell)
		}
		if !own.Spells.Knows(step.Spell) {
			own.Spells = own.Spells.With(step.Spell)
		}
		run.show(SpeechPart{Text: run.fill(step.Text, step)})
	case "cast":
		spell := book.Catalog.Spell(step.Spell)
		if spell == nil || !spell.CanBeCast || spell.Aim != items.AimPlayer {
			return notBuilt("the spell " + step.Spell)
		}
		run.reply.Cast = spell
	case "send_to":
		run.reply.Move = &Move{Plane: step.Plane, Level: step.Level, X: step.X, Y: step.Y, IsNewSafe: step.SetsSafePlace}
	case "say_aloud":
		run.line(Line{Kind: Aloud, Text: run.fill(step.Text, step)})
	case "say_aloud_one_of":
		run.line(Line{Kind: Aloud, Text: run.fill(step.Texts[run.scene.Random.IntN(len(step.Texts))], step)})
	case "tell_weather":
		var texts []string
		for _, name := range run.scene.Outlook() {
			texts = append(texts, step.Forecast[name])
		}
		run.show(SpeechPart{Text: run.fill(strings.Join(texts, " "), step), Color: step.Color})
	case "hint":
		run.line(Line{Kind: Hint, Text: run.fill(step.Text, step), Help: step.Help, Seconds: min(max(step.Seconds, 0), mostSeconds)})
	case "change_item":
		if run.reply.Change == nil {
			run.reply.Change = character.Fields{}
		}
		flatten(run.reply.Change, "", step.Fields)
	case "close":
		run.isClosed = true
	case "open_trade":
		if !run.scene.HasTrade {
			return notBuilt("a trade that is not there")
		}
		run.reply.OpensTrade = true
	default:
		return notBuilt(step.Do)
	}
	return nil
}

func (run *run) handOver(stack *items.Stack) {
	view := stack.View()
	run.show(SpeechPart{Kind: HandedOver, Item: &view})
}

func (run *run) show(part SpeechPart) {
	part.Text, part.Color = items.Cut(part.Text, mostSpeechBytes-run.bytes), items.Short(part.Color)
	if run.isClosed || len(run.speech.Parts) >= mostParts || part.Text == "" && part.Item == nil {
		return
	}
	run.bytes += len(part.Text)
	run.speech.Parts = append(run.speech.Parts, part)
}

func (run *run) line(line Line) {
	if line.Text != "" {
		line.Text, line.Color, line.Help = items.Cut(line.Text, items.MostTextBytes), items.Short(line.Color), items.Short(line.Help)
		run.reply.Lines = append(run.reply.Lines, line)
	}
}

// fill puts names and numbers into a text.
func (run *run) fill(text string, step *Step) string {
	if !strings.Contains(text, "{") {
		return text
	}
	address, polite := "miss", "lady"
	if run.scene.IsMale {
		address, polite = "mister", "sir"
	}
	missing := ""
	if part := run.book.Part(step.Quest, step.Part); part != nil {
		missing = inWords(part.missing(&run.scene.Own, step.Quest))
	}
	// Names are put in at once with the rest, so nothing is looked for in them.
	return strings.NewReplacer("{player}", run.scene.Player, "{speaker}", run.scene.Speaker, "{mister_or_miss}", address, "{sir_or_lady}", polite,
		"{missing}", missing, "{item}", run.item).Replace(text)
}

var (
	smallNumbers = [...]string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve", "thirteen",
		"fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen"}
	tens = [...]string{"", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}
)

func inWords(number int64) string {
	switch {
	case number < 0 || number > 99:
		return strconv.FormatInt(number, 10)
	case number < int64(len(smallNumbers)):
		return smallNumbers[number]
	case number%10 == 0:
		return tens[number/10]
	default:
		return tens[number/10] + "-" + smallNumbers[number%10]
	}
}

// Given makes what a talk gives. The first is the item itself, and the others
// are what is in it, because a character has nothing inside of anything.
func (book *Book) Given(definition string, fields map[string]any, count int64, holds []Holds) []Given {
	differs := character.Fields{}
	flatten(differs, "", fields)
	delete(differs, "count")
	item, worth := book.Catalog.Of(definition, differs)
	all := []Given{{Item: item, Count: max(count, 1) * worth}}
	for _, one := range holds {
		if !book.Catalog.Knows(one.Proto) {
			continue // An event. It says what happens with the item around it.
		}
		inside, _ := one.Fields["count"].(float64)
		all = append(all, book.Given(one.Proto, one.Fields, int64(inside), one.Holds)...)
	}
	return all
}

// flatten names every field by its path, as items have them.
func flatten(into character.Fields, before string, fields map[string]any) {
	for name, value := range fields {
		switch value := value.(type) {
		case bool, string:
			into[before+name] = value
		case float64:
			into[before+name] = json.Number(strconv.FormatFloat(value, 'f', -1, 64))
		case map[string]any:
			flatten(into, before+name+".", value)
		}
	}
}

// CheckConditions finds quests that are not there.
func (book *Book) CheckConditions(all []Condition) error {
	for _, one := range all {
		if one.Part != "" && book.Part(one.Quest, one.Part) == nil || one.Quest != "" && book.Quests[one.Quest] == nil {
			return fmt.Errorf("the quest %q or its part %q is missing", one.Quest, one.Part)
		}
	}
	return nil
}

// CheckSpells finds spells that are not there. The Catalog has to be there. Those
// of triggers are among them.
func (book *Book) CheckSpells() error {
	var missing error
	look := func(spell string) {
		if spell != "" && book.Catalog.Spell(spell) == nil && missing == nil {
			missing = fmt.Errorf("the spell %q, which a talk or a trigger needs, is missing", spell)
		}
	}
	conditions := func(all []Condition) {
		for index := range all {
			look(all[index].Spell)
		}
	}
	book.steps(func(step *Step) {
		look(step.Spell)
		for index := range step.Choose {
			conditions(step.Choose[index].If)
		}
	})
	for _, talk := range book.Talks {
		for index := range talk.Openings {
			conditions(talk.Openings[index].If)
		}
	}
	for _, trigger := range book.Triggers {
		for index := range trigger.Cases {
			conditions(trigger.Cases[index].If)
		}
	}
	return missing
}

// Check finds mistakes in the world: whatever a talk names has to be there. Only
// an answer may lead nowhere, which ends the talk, and an opening to no topic.
func (book *Book) Check() error {
	conditions := book.CheckConditions
	for name, talk := range book.Talks {
		run := run{book: book, talk: talk}
		var look func(steps []Step) error
		look = func(steps []Step) error {
			for index := range steps {
				step := &steps[index]
				switch {
				case step.GoOnWith != "" && run.topic(step.GoOnWith) == nil:
					return fmt.Errorf("the topic %q is missing", step.GoOnWith)
				case step.With != "" && book.Talks[step.With] == nil:
					return fmt.Errorf("the talk %q is missing", step.With)
				case step.Part != "" && book.Part(step.Quest, step.Part) == nil:
					return fmt.Errorf("the part %q of the quest %q is missing", step.Part, step.Quest)
				case step.Do == "say_aloud_one_of" && len(step.Texts) == 0:
					return errors.New("there is nothing to say aloud")
				case step.Do == "tell_weather" && slices.ContainsFunc(weather.Outlooks, func(name string) bool { return step.Forecast[name] == "" }):
					return errors.New("some weather has no words")
				}
				for _, one := range step.Choose {
					if err := errors.Join(conditions(one.If), look(one.Steps)); err != nil {
						return err
					}
				}
			}
			return nil
		}
		for index := range talk.Openings {
			if err := conditions(talk.Openings[index].If); err != nil {
				return fmt.Errorf("talk %q: %w", name, err)
			}
		}
		for index := range talk.Topics {
			run.name = talk.Topics[index].Talk
			if err := look(talk.Topics[index].Steps); err != nil {
				return fmt.Errorf("talk %q, topic %q: %w", name, talk.Topics[index].ID, err)
			}
		}
	}
	return book.checkTriggers()
}
