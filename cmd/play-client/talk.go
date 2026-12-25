package main

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
)

const talkHelp = `With people: people, talk THING, answer NUMBER, say WORDS, bye. For quests: journal.`

// tales is what the client knows about talks and quests. The mutex of the
// picture protects it.
type tales struct {
	speech *playv1alpha1.Speech
	quests map[uint32]*playv1alpha1.Quest
	parts  map[uint32]*playv1alpha1.QuestPart
	// hasJournal: it was told, even if nothing is in it.
	hasJournal bool
	// people are those in sight who can be talked to.
	people map[uint32]bool
	// serverHasTalks: the server has them, and the client asked for them.
	serverHasTalks bool
}

func (client *client) forgetTales() {
	client.speech, client.people, client.hasJournal = nil, make(map[uint32]bool), false
	client.quests, client.parts = make(map[uint32]*playv1alpha1.Quest), make(map[uint32]*playv1alpha1.QuestPart)
}

// hearTales takes in a message about talks. The caller has the mutex.
func (client *client) hearTales(message *playv1alpha1.ServerMessage) {
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ServerMessage_Characters:
		client.forgetTales()
	case *playv1alpha1.ServerMessage_Arrived:
		client.speech = nil
		clear(client.people)
	case *playv1alpha1.ServerMessage_Sight:
		for _, thing := range kind.Sight.GetThings() {
			if thing.GetCanTalk() {
				client.people[thing.GetId()] = true
			}
		}
		for _, id := range kind.Sight.GetGone() {
			delete(client.people, id)
		}
	case *playv1alpha1.ServerMessage_Speech:
		client.speech = kind.Speech
		client.showSpeech()
	case *playv1alpha1.ServerMessage_TalkEnded:
		client.speech = nil
		fmt.Fprintln(client.output, "The talk is over.")
	case *playv1alpha1.ServerMessage_Line:
		line := kind.Line
		if line.GetName() != "" {
			fmt.Fprintf(client.output, "%s says: %s\n", line.GetName(), line.GetText())
		} else {
			fmt.Fprintln(client.output, line.GetText())
		}
	case *playv1alpha1.ServerMessage_Journal:
		client.hearJournal(kind.Journal)
	}
}

func (client *client) hearJournal(journal *playv1alpha1.Journal) {
	client.hasJournal = true
	if journal.GetIsStart() {
		clear(client.quests)
		clear(client.parts)
	}
	for _, id := range journal.GetQuestsGone() {
		delete(client.quests, id)
		maps.DeleteFunc(client.parts, func(_ uint32, part *playv1alpha1.QuestPart) bool { return part.GetQuest() == id })
	}
	for _, quest := range journal.GetQuests() {
		client.quests[quest.GetId()] = quest
	}
	for _, part := range journal.GetParts() {
		client.parts[part.GetId()] = part
	}
	if !journal.GetIsStart() {
		fmt.Fprintln(client.output, "There is something new in the journal.")
	}
}

func (client *client) showSpeech() {
	speech := client.speech
	fmt.Fprintf(client.output, "%s:\n", speech.GetTitle())
	for _, part := range speech.GetParts() {
		text := part.GetText()
		if part.GetItem() != nil {
			text = fmt.Sprintf("[%s: %s] %s", shortName(part.GetKind(), "KIND_"), describeItem(part.GetItem()), text)
		}
		fmt.Fprintln(client.output, "  "+text)
	}
	for _, answer := range speech.GetAnswers() {
		fmt.Fprintf(client.output, "  %d) %s\n", answer.GetNumber(), answer.GetText())
	}
}

func (client *client) showJournal() {
	fmt.Fprintf(client.output, "The journal has %d quests.\n", len(client.quests))
	for _, id := range slices.Sorted(maps.Keys(client.quests)) {
		quest := client.quests[id]
		fmt.Fprintf(client.output, "  %s: %s\n", quest.GetName(), shortName(quest.GetState(), "QUEST_STATE_"))
		for _, number := range slices.Sorted(maps.Keys(client.parts)) {
			part := client.parts[number]
			if part.GetQuest() != id {
				continue
			}
			has := ""
			if need := part.GetNeed(); need != nil {
				has = fmt.Sprintf(" (%d of %d %s)", need.GetHave(), need.GetCount(), need.GetName())
			}
			fmt.Fprintf(client.output, "    %s: %s%s. %s\n", cmp.Or(part.GetName(), "part"), shortName(part.GetState(), "QUEST_STATE_"), has, part.GetText())
		}
	}
}

// handleTalk does the commands about talks and quests. It says whether it was
// one.
func (client *client) handleTalk(words []string) (bool, error) {
	switch words[0] {
	case "people", "talk", "answer", "say", "bye", "journal":
	default:
		return false, nil
	}
	client.mu.Lock()
	isThere, knows, number := client.arrived != nil, client.serverHasTalks, client.speech.GetNumber()
	client.mu.Unlock()
	if !knows {
		return true, errors.New("this server has no talks")
	}
	if !isThere {
		return true, errNotThere
	}
	first := uint32(0)
	if words[0] == "talk" || words[0] == "answer" {
		if len(words) < 2 {
			return true, errItemUsage
		}
		value, err := strconv.ParseUint(words[1], 10, 32)
		if err != nil {
			return true, errItemUsage
		}
		first = uint32(value)
	}
	if (words[0] == "answer" || words[0] == "say") && number == 0 {
		return true, errors.New("nobody talks with you")
	}
	var message func(request uint32) *playv1alpha1.ClientMessage
	switch words[0] {
	case "people":
		client.mu.Lock()
		defer client.mu.Unlock()
		for _, id := range slices.Sorted(maps.Keys(client.people)) {
			fmt.Fprintf(client.output, "  %d: %s%s\n", id, client.names[id], client.distance(client.others[id]))
		}
		return true, nil
	case "journal":
		if err := client.waitFor(patience, func() bool { return client.hasJournal }); err != nil {
			return true, err
		}
		client.mu.Lock()
		defer client.mu.Unlock()
		client.showJournal()
		return true, nil
	case "talk":
		message = func(request uint32) *playv1alpha1.ClientMessage {
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Talk{Talk: &playv1alpha1.Talk{Request: request, Thing: first}}}
		}
	case "answer":
		message = func(request uint32) *playv1alpha1.ClientMessage {
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Answer{Answer: &playv1alpha1.Answer{
				Request: request, Speech: number, What: &playv1alpha1.Answer_Answer{Answer: first}}}}
		}
	case "say":
		if len(words) < 2 {
			return true, errItemUsage
		}
		message = func(request uint32) *playv1alpha1.ClientMessage {
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Answer{Answer: &playv1alpha1.Answer{
				Request: request, Speech: number, What: &playv1alpha1.Answer_Typed{Typed: words[1]}}}}
		}
	case "bye":
		client.mu.Lock()
		client.speech = nil
		client.mu.Unlock()
		message = func(request uint32) *playv1alpha1.ClientMessage {
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_EndTalk{EndTalk: &playv1alpha1.EndTalk{Request: request}}}
		}
	}
	return true, client.ask(func() bool { return client.done == client.request }, message)
}
