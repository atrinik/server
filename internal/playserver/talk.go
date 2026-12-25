package playserver

import (
	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/story"
)

// talkRequest translates a request about talks. It returns nil if the message
// is something else.
func talkRequest(message *playv1alpha1.ClientMessage) *game.Request {
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ClientMessage_Talk:
		return &game.Request{Number: kind.Talk.GetRequest(), Act: game.Talk, Thing: kind.Talk.GetThing()}
	case *playv1alpha1.ClientMessage_Answer:
		_, isTyped := kind.Answer.GetWhat().(*playv1alpha1.Answer_Typed)
		return &game.Request{Number: kind.Answer.GetRequest(), Act: game.AnswerTalk, Speech: kind.Answer.GetSpeech(), Choice: kind.Answer.GetAnswer(), IsTyped: isTyped}
	case *playv1alpha1.ClientMessage_EndTalk:
		return &game.Request{Number: kind.EndTalk.GetRequest(), Act: game.EndTalk}
	}
	return nil
}

var speechKinds = [...]playv1alpha1.SpeechPart_Kind{
	story.Text: playv1alpha1.SpeechPart_KIND_UNSPECIFIED, story.Shown: playv1alpha1.SpeechPart_KIND_SHOWN,
	story.Received: playv1alpha1.SpeechPart_KIND_RECEIVED, story.HandedOver: playv1alpha1.SpeechPart_KIND_HANDED_OVER,
}

var lineKinds = [...]playv1alpha1.Line_Kind{story.Told: playv1alpha1.Line_KIND_TOLD, story.Aloud: playv1alpha1.Line_KIND_ALOUD, story.Hint: playv1alpha1.Line_KIND_HINT}

var questStates = map[string]playv1alpha1.QuestState{story.Completed: playv1alpha1.QuestState_QUEST_STATE_COMPLETED, story.Failed: playv1alpha1.QuestState_QUEST_STATE_FAILED}

// questState is that of a quest or part. One that this server does not know
// counts as running, as browsers have it.
func questState(state string) playv1alpha1.QuestState {
	if known, found := questStates[state]; found {
		return known
	}
	return playv1alpha1.QuestState_QUEST_STATE_RUNNING
}

// talkMessages says what an update has about quests and talks.
func talkMessages(update *game.Update) []*playv1alpha1.ServerMessage {
	var messages []*playv1alpha1.ServerMessage
	if update.Journal != nil {
		messages = journalMessages(update.Journal)
	}
	messages = append(messages, tradeMessages(update)...)
	for index := range update.Lines {
		line := &update.Lines[index]
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Line{Line: &playv1alpha1.Line{
			Kind: lineKinds[line.Kind], Thing: line.Thing, Name: line.Name, Text: line.Text, Color: line.Color, Help: line.Help, Seconds: uint32(line.Seconds)}}})
	}
	if speech := update.Speech; speech != nil {
		message := &playv1alpha1.Speech{Number: speech.Number, Thing: speech.Thing, Title: speech.Title, ShowsPlayer: speech.ShowsPlayer}
		for index := range speech.Parts {
			part := &speech.Parts[index]
			told := &playv1alpha1.SpeechPart{Kind: speechKinds[part.Kind], Text: part.Text, Color: part.Color}
			if part.Item != nil {
				told.Item = item(&game.ItemState{ID: speech.Items[index], View: *part.Item})
			}
			message.Parts = append(message.Parts, told)
		}
		for index := range speech.Choices {
			message.Answers = append(message.Answers, &playv1alpha1.Choice{Number: uint32(index + 1), Text: speech.Choices[index].Text})
		}
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Speech{Speech: message}})
	}
	if update.TalkEnded {
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_TalkEnded{TalkEnded: &playv1alpha1.TalkEnded{}}})
	}
	return messages
}

// journalMessages splits a journal into messages: quests first, and few parts in
// each, because their texts can be long.
func journalMessages(journal *game.JournalChange) []*playv1alpha1.ServerMessage {
	const mostParts = 8
	var messages []*playv1alpha1.ServerMessage
	quests, parts, gone := journal.Quests, journal.Parts, journal.Gone
	for isFirst := true; isFirst || len(quests)+len(parts)+len(gone) > 0; isFirst = false {
		message := &playv1alpha1.Journal{IsStart: isFirst && journal.IsStart}
		count := min(len(gone), play.MaximumGone)
		message.QuestsGone, gone = gone[:count], gone[count:]
		for ; len(quests) > 0 && len(message.Quests) < play.MaximumQuests; quests = quests[1:] {
			message.Quests = append(message.Quests, &playv1alpha1.Quest{Id: quests[0].Number, Name: items.Short(quests[0].Name), State: questState(quests[0].State)})
		}
		for ; len(quests) == 0 && len(parts) > 0 && len(message.Parts) < mostParts; parts = parts[1:] {
			message.Parts = append(message.Parts, questPart(&parts[0]))
		}
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Journal{Journal: message}})
	}
	return messages
}

func questPart(part *game.QuestPartState) *playv1alpha1.QuestPart {
	message := &playv1alpha1.QuestPart{Id: part.Number, Quest: part.Quest, Inside: part.Inside, Name: items.Short(part.Name), Text: items.Cut(part.Text, items.MostTextBytes),
		State: questState(part.State)}
	if need := part.Need; need != nil {
		message.Need = &playv1alpha1.Need{Kind: playv1alpha1.Need_KIND_ITEM, Name: items.Short(need.Name), Image: need.Image, Count: size32(need.Count), Have: size32(need.Has)}
		if need.IsKills {
			message.Need.Kind = playv1alpha1.Need_KIND_KILLS
		}
	}
	return message
}
