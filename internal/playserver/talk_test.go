package playserver

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/world"
)

var loadTalkWorld = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/talks.twpack")
})

var talkFeatures = append(slices.Clone(itemFeatures), playv1alpha1.Feature_FEATURE_TALKING)

func startTalks(t *testing.T, way string) *harness {
	t.Helper()
	places, err := loadTalkWorld()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return startWith(t, listener, func(options *Options) {
		running := game.New(game.Options{World: places, Save: options.Saver.(*saving.Saver).Take})
		go running.Run(t.Context())
		options.World, options.Game = places, running
	}).over(way)
}

// talking is a browser whose character stands beside the old woman, and what she
// is to it.
func (harness *harness) talking(features []playv1alpha1.Feature) (*browser, *playv1alpha1.Thing, []*playv1alpha1.ServerMessage) {
	harness.Helper()
	player := harness.connect()
	player.send(hello(features...))
	if told := player.next().GetHello().GetFeatures(); !slices.Equal(told, features) {
		harness.Fatal(told)
	}
	player.login("one")
	if list := player.characters(0); len(list.GetCharacters()) == 0 {
		player.send(makeCharacter(1, "Mira", 1))
		player.characters(1)
		harness.fake.mu.Lock()
		state := harness.fake.states[session.Character(1)]
		state.Self = &character.Self{At: character.Place{Plane: "overworld", X: 37<<10 + 512, Y: 1647<<10 + 512}}
		harness.fake.states[1] = state
		harness.fake.mu.Unlock()
	}
	player.send(enter(3, 1))
	var woman *playv1alpha1.Thing
	var told []*playv1alpha1.ServerMessage
	hasItems, hasJournal := false, !slices.Contains(features, playv1alpha1.Feature_FEATURE_TALKING)
	player.until("the old woman", func(message *playv1alpha1.ServerMessage) bool {
		told = append(told, message)
		for _, thing := range message.GetSight().GetThings() {
			if thing.GetName() == "old woman" {
				woman = thing
			}
		}
		hasItems = hasItems || message.GetInventory() != nil
		hasJournal = hasJournal || message.GetJournal().GetIsStart()
		return woman != nil && hasItems && hasJournal
	})
	return player, woman, told
}

func talk(request, thing uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Talk{Talk: &playv1alpha1.Talk{Request: request, Thing: thing}}}
}

func answer(request, speech, choice uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Answer{Answer: &playv1alpha1.Answer{Request: request, Speech: speech, What: &playv1alpha1.Answer_Answer{Answer: choice}}}}
}

func (browser *browser) speech() *playv1alpha1.Speech {
	browser.Helper()
	return browser.until("a speech", func(message *playv1alpha1.ServerMessage) bool { return message.GetSpeech() != nil }).GetSpeech()
}

func (browser *browser) turnedDown(request uint32, reason playv1alpha1.Refused_Reason) {
	browser.Helper()
	got := browser.until("the answer", func(message *playv1alpha1.ServerMessage) bool {
		return message.GetRefused().GetRequest() == request || message.GetDone().GetRequest() == request
	})
	if got.GetRefused().GetReason() != reason {
		browser.Fatal(got)
	}
}

func TestTalk(t *testing.T) { bothWays(t, testTalk) }

func testTalk(t *testing.T, way string) {
	harness := startTalks(t, way)
	player, woman, _ := harness.talking(talkFeatures)
	if !woman.GetCanTalk() || woman.GetCanBeAttacked() {
		t.Fatal(woman)
	}
	player.send(talk(4, woman.GetId()))
	first := player.speech()
	player.done(4)
	if first.GetThing() != woman.GetId() || first.GetNumber() == 0 || len(first.GetAnswers()) == 0 || first.GetAnswers()[0].GetNumber() != 1 || first.GetParts()[0].GetText() == "" {
		t.Fatal(first)
	}
	// A typed answer is refused in the same way whether she waits for one or not.
	player.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Answer{Answer: &playv1alpha1.Answer{Request: 5, Speech: first.GetNumber(), What: &playv1alpha1.Answer_Typed{Typed: "staff"}}}})
	player.turnedDown(5, playv1alpha1.Refused_REASON_NOT_UNDERSTOOD)
	player.send(answer(6, first.GetNumber(), 16))
	player.turnedDown(6, playv1alpha1.Refused_REASON_GONE)
	// The quest is in the journal before its speech and before the answer.
	speech, journal := first, (*playv1alpha1.Journal)(nil)
	for request := uint32(7); journal == nil; request++ {
		if request > 12 || len(speech.GetAnswers()) == 0 {
			t.Fatal("no quest", speech)
		}
		player.send(answer(request, speech.GetNumber(), 1))
		old := speech.GetNumber()
		speech = nil
		player.until("the answer", func(message *playv1alpha1.ServerMessage) bool {
			if message.GetJournal() != nil && speech != nil {
				t.Error("the journal comes after what was said")
			}
			journal = cmpOr(message.GetJournal(), journal)
			speech = cmpOr(message.GetSpeech(), speech)
			return message.GetDone().GetRequest() == request
		})
		if speech.GetNumber() <= old {
			t.Fatal(speech)
		}
	}
	quest, part := journal.GetQuests()[0], journal.GetParts()[0]
	if journal.GetIsStart() || quest.GetState() != playv1alpha1.QuestState_QUEST_STATE_RUNNING || quest.GetName() == "" || part.GetQuest() != quest.GetId() ||
		part.GetNeed().GetKind() != playv1alpha1.Need_KIND_ITEM || part.GetNeed().GetCount() != 1 || part.GetNeed().GetHave() != 0 {
		t.Fatal(journal)
	}
	player.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_EndTalk{EndTalk: &playv1alpha1.EndTalk{Request: 20}}})
	player.done(20)
	player.send(answer(21, speech.GetNumber(), 1))
	player.turnedDown(21, playv1alpha1.Refused_REASON_GONE)
	// A page that comes back is told the whole journal at once. A lost
	// connection took nothing away.
	player.send(leave(22))
	player.characters(22)
	_, _, told := harness.talking(talkFeatures)
	index := slices.IndexFunc(told, func(message *playv1alpha1.ServerMessage) bool { return message.GetJournal() != nil })
	if index < 0 || !told[index].GetJournal().GetIsStart() || len(told[index].GetJournal().GetQuests()) != 1 || told[index].GetJournal().GetParts()[0].GetText() != part.GetText() {
		t.Fatal(told)
	}
}

func cmpOr[T any](first, second *T) *T {
	if first != nil {
		return first
	}
	return second
}

func TestTalksNeedTheirFeature(t *testing.T) { bothWays(t, testTalksNeedTheirFeature) }

func testTalksNeedTheirFeature(t *testing.T, way string) {
	harness := startTalks(t, way)
	alone := harness.connect()
	alone.send(hello(featureWorld, playv1alpha1.Feature_FEATURE_WALKING, playv1alpha1.Feature_FEATURE_CHARACTERS, playv1alpha1.Feature_FEATURE_TALKING))
	if told := alone.next().GetHello().GetFeatures(); slices.Contains(told, playv1alpha1.Feature_FEATURE_TALKING) || len(told) != 3 {
		t.Fatal(told)
	}
	player, woman, told := harness.talking(itemFeatures)
	if woman.GetCanTalk() {
		t.Error(woman)
	}
	for _, message := range told {
		if message.GetJournal() != nil || message.GetSpeech() != nil || message.GetLine() != nil {
			t.Error(message)
		}
	}
	player.send(talk(4, woman.GetId()))
	player.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
}

// The longest journal and the longest speech still fit into messages.
func TestLongestTalk(t *testing.T) {
	t.Parallel()
	places, err := loadTalkWorld()
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("ä", 5000)
	change, view := &game.JournalChange{IsStart: true}, places.Items().Look("apple")
	for number := range uint32(300) {
		change.Quests = append(change.Quests, game.QuestState{Number: number + 1, Name: long, State: "begun"})
		change.Parts = append(change.Parts, game.QuestPartState{Number: number + 1, Quest: number + 1, JournalPart: story.JournalPart{
			Name: long, Text: long, State: "something new", Need: &story.JournalNeed{Name: long, Image: "apple.111", Count: 1 << 40, Has: 5}}})
		change.Gone = append(change.Gone, 1000+number)
	}
	// This is the most that the story package lets through.
	speech := &game.Speech{Number: 1, Thing: 2, Speech: story.Speech{Title: items.Short(long)}}
	for range 64 {
		speech.Parts = append(speech.Parts, story.SpeechPart{Kind: story.Shown, Text: strings.Repeat("ä", 32), Item: &view})
		speech.Items = append(speech.Items, 1<<31)
	}
	for range 16 {
		speech.Choices = append(speech.Choices, story.Choice{Text: strings.Repeat("ä", 128)})
	}
	update := &game.Update{Journal: change, Speech: speech, TalkEnded: true, Lines: []game.Line{{Line: story.Line{Kind: story.Hint, Text: strings.Repeat("ä", 1024)}, Thing: 1, Name: "Somebody"}}}
	quests, parts, gone, kinds := 0, 0, 0, []string{}
	for _, message := range messages(update, places) {
		if _, err := play.EncodeServer(message); err != nil {
			t.Fatal(err)
		}
		if kind := sentKind(message); len(kinds) == 0 || kinds[len(kinds)-1] != kind {
			kinds = append(kinds, kind)
		}
		journal := message.GetJournal()
		quests, parts, gone = quests+len(journal.GetQuests()), parts+len(journal.GetParts()), gone+len(journal.GetQuestsGone())
		if len(journal.GetParts()) > 0 && quests != 300 {
			t.Error("a part before its quest")
		}
	}
	if quests != 300 || parts != 300 || gone != 300 || !slices.Equal(kinds, []string{"journal", "line", "speech", "talk-ended"}) {
		t.Error(quests, parts, gone, fmt.Sprint(kinds))
	}
}
