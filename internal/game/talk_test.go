package game

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

var loadTalks = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/talks.twpack")
})

// speaker is a player who talks, and keeps the journal like a browser.
type speaker struct {
	*warrior
	speech     *Speech
	hasEnded   bool
	lines      []Line
	quests     map[uint32]QuestState
	parts      map[uint32]QuestPartState
	lastQuest  uint32
	lastSpeech uint32
	hasJournal bool
	isOld      bool // a page that knows nothing about dyes
	shopping
}

// clock is a time that a test can set.
type clock struct{ now time.Time }

func newTown(t testing.TB) (*Game, *clock) {
	t.Helper()
	places, err := loadTalks()
	if err != nil {
		t.Fatal(err)
	}
	clock := &clock{time.Unix(1_800_000_000, 0)}
	return New(Options{World: places, Seed: [2]uint64{1, 2}, Now: func() time.Time { return clock.now }}), clock
}

func talkWith(t *testing.T, game *Game, id session.Character, at place, state *saved.State) *speaker {
	t.Helper()
	if state == nil {
		state = &saved.State{Items: &saved.Items{}}
	}
	if state.Self == nil {
		state.Self = &saved.Self{At: saved.Place{Plane: at.plane, Level: at.level, X: int32(at.x * unit), Y: int32(at.y * unit)}}
	}
	speaker := &speaker{warrior: &warrior{carrier: &carrier{T: t, game: game, id: id}}}
	speaker.enter(state, Entry{})
	return speaker
}

func (speaker *speaker) enter(state *saved.State, more Entry) {
	speaker.Helper()
	warrior := speaker.warrior
	warrior.seat++
	warrior.things, warrior.carried, warrior.contents = map[uint32]Thing{}, map[uint32]ItemState{}, map[uint32]ItemState{}
	warrior.skills, warrior.effects, warrior.facts, warrior.others = map[string]SkillState{}, map[EffectKind]EffectState{}, map[string]int32{}, map[uint32]Newcomer{}
	warrior.own, warrior.target, warrior.open = OwnState{}, Target{}, 0
	speaker.speech, speaker.quests, speaker.parts, speaker.hasJournal = nil, map[uint32]QuestState{}, map[uint32]QuestPartState{}, false
	speaker.lastQuest, speaker.lastSpeech = more.Quests, more.Speeches
	more.ID, more.Seat, more.Name, more.State, more.Strength = warrior.id, warrior.seat, fmt.Sprint("Hero ", warrior.id), state, 100
	more.Fighter, more.IsMale = warrior.game.options.World.PlayerLook("human_male").Fighter, true
	more.SeesItems, more.KnowsSpeed, more.SeesFights, more.SeesTalks, more.SeesTrade, more.SeesResting = true, true, true, true, true, true
	more.SeesFigures, more.SeesDyes = !speaker.isOld, !speaker.isOld
	speaker.shopping = shopping{lastOffer: more.Offers}
	warrior.visit = warrior.game.Enter(more)
	speaker.tick()
	if !speaker.hasJournal {
		speaker.Fatal("no journal")
	}
}

func (speaker *speaker) tick() {
	speaker.Helper()
	speaker.game.Tick()
	speaker.hear()
}

func (speaker *speaker) hear() {
	speaker.Helper()
	speaker.warrior.hear()
	speaker.lines, speaker.hasEnded = nil, false
	for index := range speaker.updates {
		update := &speaker.updates[index]
		if update.Arrived != nil {
			speaker.speech = nil
		}
		speaker.browse(update)
		if journal := update.Journal; journal != nil {
			speaker.keep(journal)
		}
		speaker.lines = append(speaker.lines, update.Lines...)
		if speech := update.Speech; speech != nil {
			if speech.Number != speaker.lastSpeech+1 || speech.Title == "" || len(speech.Items) != len(speech.Parts) {
				speaker.Fatalf("%+v after %d", speech, speaker.lastSpeech)
			}
			if _, isKnown := speaker.others[speech.Thing]; !isKnown && speech.Thing != speaker.me_ {
				speaker.Fatal("somebody unknown speaks:", speech.Thing)
			}
			for index, part := range speech.Parts {
				if (part.Item != nil) != (speech.Items[index] != 0) {
					speaker.Fatalf("%+v", part)
				}
			}
			speaker.lastSpeech, speaker.speech = speech.Number, speech
		}
		if update.TalkEnded {
			if speaker.speech == nil || update.Speech != nil {
				speaker.Fatal("no talk could end")
			}
			speaker.speech, speaker.hasEnded = nil, true
		}
	}
}

func (speaker *speaker) keep(journal *JournalChange) {
	speaker.Helper()
	if journal.IsStart == speaker.hasJournal {
		speaker.Fatal("the journal starts twice, or not at all")
	}
	speaker.hasJournal = true
	for _, number := range journal.Gone {
		if _, isKnown := speaker.quests[number]; !isKnown {
			speaker.Fatal("an unknown quest is gone:", number)
		}
		delete(speaker.quests, number)
		for id, part := range speaker.parts {
			if part.Quest == number {
				delete(speaker.parts, id)
			}
		}
	}
	for _, one := range journal.Quests {
		if one.Number > speaker.lastQuest {
			if speaker.lastQuest++; one.Number != speaker.lastQuest {
				speaker.Fatal("a gap before quest", one.Number)
			}
		}
		if before, isKnown := speaker.quests[one.Number]; isKnown && before == one {
			speaker.Fatalf("told twice: %+v", one)
		}
		speaker.quests[one.Number] = one
	}
	for _, one := range journal.Parts {
		if _, isKnown := speaker.quests[one.Quest]; !isKnown {
			speaker.Fatalf("no quest for %+v", one)
		}
		if _, isKnown := speaker.parts[one.Inside]; !isKnown && one.Inside != 0 {
			speaker.Fatalf("not inside of anything: %+v", one)
		}
		speaker.parts[one.Number] = one
	}
}

func (speaker *speaker) ask(request Request) items.Refusal {
	speaker.Helper()
	speaker.request++
	request.Number = speaker.request
	speaker.visit.Ask(request)
	speaker.tick()
	if speaker.answer == nil || speaker.answer.Request != request.Number {
		speaker.Fatalf("no answer to %+v", request)
	}
	speaker.visit.Answered()
	return speaker.answer.Refusal
}

func (speaker *speaker) must(request Request) {
	speaker.Helper()
	if refusal := speaker.ask(request); refusal != items.None {
		speaker.Fatalf("%+v is refused with %d", request, refusal)
	}
}

func (speaker *speaker) until(what string, ticks int, done func() bool) {
	speaker.Helper()
	for range ticks {
		if done() {
			return
		}
		speaker.tick()
	}
	speaker.Fatal("not in", ticks, "ticks:", what)
}

// who finds somebody in sight by the name.
func (speaker *speaker) who(name string) uint32 {
	speaker.Helper()
	found := uint32(0)
	speaker.until(name+" is there", 100, func() bool {
		for id, one := range speaker.others {
			if !one.IsPlayer && speaker.game.options.World.Look(one.Look).Name == name {
				found = id
			}
		}
		return found != 0
	})
	return found
}

// says begins a talk, and wants to hear this.
func (speaker *speaker) says(name, want string) {
	speaker.Helper()
	speaker.must(Request{Act: Talk, Thing: speaker.who(name)})
	speaker.heard(want)
}

func (speaker *speaker) heard(want string) {
	speaker.Helper()
	got := ""
	if speaker.speech != nil {
		var texts []string
		for _, part := range speaker.speech.Parts {
			text := part.Text
			if part.Item != nil {
				text = strings.TrimSpace(fmt.Sprintf("<%d %d %s %d> %s", part.Kind, part.Item.Count, part.Item.Name, part.Item.Copper, text))
			}
			texts = append(texts, text)
		}
		got = strings.Join(texts, " ")
	}
	if got != want {
		speaker.Fatalf("heard %q, not %q", got, want)
	}
}

func (speaker *speaker) choose(text string) items.Refusal {
	speaker.Helper()
	if speaker.speech == nil {
		speaker.Fatal("nobody asks")
	}
	index := slices.IndexFunc(speaker.speech.Choices, func(one story.Choice) bool { return one.Text == text })
	if index < 0 {
		speaker.Fatalf("no answer %q in %+v", text, speaker.speech.Choices)
	}
	return speaker.ask(Request{Act: AnswerTalk, Speech: speaker.speech.Number, Choice: uint32(index + 1)})
}

func (speaker *speaker) answers(text, want string) {
	speaker.Helper()
	if refusal := speaker.choose(text); refusal != items.None {
		speaker.Fatalf("%q is refused with %d", text, refusal)
	}
	speaker.heard(want)
}

// book is the journal as one line for each quest and part.
func (speaker *speaker) book() string {
	var lines []string
	for id, quest := range speaker.quests {
		line := quest.Name + " " + quest.State
		for _, part := range speaker.parts {
			if part.Quest != id {
				continue
			}
			text := part.Name + " " + part.State
			if part.Need != nil {
				text += fmt.Sprintf(" %d/%d %s", part.Need.Has, part.Need.Count, part.Need.Name)
			}
			if part.Inside != 0 {
				text += " in " + speaker.parts[part.Inside].Name
			}
			lines = append(lines, line+": "+text)
		}
		if !slices.ContainsFunc(lines, func(one string) bool { return strings.HasPrefix(one, quest.Name) }) {
			lines = append(lines, line)
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "; ")
}

func (speaker *speaker) reads(want string) {
	speaker.Helper()
	if got := speaker.book(); got != want {
		speaker.Fatalf("the journal says %q, not %q", got, want)
	}
}

func (speaker *speaker) goTo(x, y float64) {
	speaker.Helper()
	speaker.me().at = walk.Position{X: int64(x * unit), Y: int64(y * unit)}
	speaker.tick()
}

func (speaker *speaker) saved() *saved.State {
	state := speaker.game.copyOf(speaker.me()).State
	return &state
}

var (
	square  = place{"overworld", 0, 37.5, 1648.5}
	rats    = place{"overworld", 0, 45, 1651.5}
	hasRat  = func(speaker *speaker) func() bool { return func() bool { return len(speaker.foes()) > 0 } }
	staffed = "The Stolen Staff begun: Staff begun 1/1 Her Staff"
)

func (speaker *speaker) foes() []uint32 {
	var found []uint32
	for id, one := range speaker.others {
		if one.CanBeAttacked {
			found = append(found, id)
		}
	}
	return found
}

// moveBy puts a character elsewhere without a line of steps in between.
func (speaker *speaker) moveBy(at place) {
	speaker.Helper()
	speaker.goTo(at.x, at.y)
}

// TestAQuest is the quest of the old woman from its beginning to its end, for
// two side by side, with a restart after each step.
func TestAQuest(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	one, two := talkWith(t, game, 1, square, nil), talkWith(t, game, 2, square, nil)
	both := []*speaker{one, two}
	restart := func() {
		next, _ := newTown(t)
		for _, hero := range both {
			state := hero.saved()
			hero.game = next
			hero.enter(state, Entry{})
		}
	}
	for _, hero := range both {
		hero.reads("")
		hero.says("old woman", "A rat has my staff, mister.")
		if hero.speech.Title != "old woman" || hero.speech.Thing != hero.who("old woman") {
			t.Fatalf("%+v", hero.speech)
		}
		hero.answers("Which rat?", "The one over there.")
		hero.answers("I will get it.", "Thank you.")
		hero.reads("The Stolen Staff begun: Staff begun 0/1 Her Staff")
		hero.says("old woman", "Still one to find.")
		if hero.answers("Yes.", ""); !hero.hasEnded {
			t.Fatal("it goes on")
		}
	}
	restart()
	for _, hero := range both {
		hero.reads("The Stolen Staff begun: Staff begun 0/1 Her Staff")
		hero.moveBy(rats)
	}
	one.until("the rat is there", 100, hasRat(one))
	two.hear()
	for _, hero := range both {
		hero.must(Request{Act: Aim, Thing: hero.foes()[0], Attack: true})
	}
	one.until("the rat is dead", 2000, func() bool { two.hear(); return one.hasCorpse() })
	two.hear()
	pile := one.game.piles.corpses[0]
	pile.finders = append(slices.Clone(pile.finders), 99) // somebody who has left
	for index, hero := range both {
		corpse := hero.corpse()
		hero.moveBy(place{"overworld", 0, float64(corpse.Position.X) / unit, float64(corpse.Position.Y) / unit})
		hero.must(Request{Act: Open, Thing: hero.corpse().ID})
		if carriedOne(hero.contents, "Her Staff").ID == 0 {
			t.Fatal("no staff in", list(hero.contents))
		}
		hero.must(Request{Act: Take, Item: carriedOne(hero.contents, "Her Staff").ID})
		hero.reads(staffed)
		if carriedOne(hero.contents, "Her Staff").ID != 0 || carriedOne(hero.carried, "Her Staff").Count != 1 {
			t.Fatal(list(hero.contents), "and", list(hero.carried))
		}
		// Whatever else is in it is for the first. It waits for the second, and
		// for whoever is away.
		hero.ask(Request{Act: TakeAll, Thing: hero.open})
		if len(pile.stacks) != 0 || pile.isRemoved {
			t.Fatal("does not wait for", 2-index, "of them")
		}
	}
	pile.finders = pile.finders[:2]
	if two.ask(Request{Act: TakeAll, Thing: two.open}); !pile.isRemoved {
		t.Fatal("waits for nobody")
	}
	restart()
	for _, hero := range both {
		hero.reads(staffed)
		hero.moveBy(square)
		hero.says("old woman", "You have it!")
		if hero.speech.Title != "Good news" {
			t.Fatal(hero.speech.Title)
		}
		money, number := hero.money, hero.speech.Number
		game := hero.game
		game.mustSave = false
		hero.answers("Here it is.", "<3 1 Her Staff 0> <2 1 copper coins 10> Well done.")
		if hero.money != money+10 || carriedOne(hero.carried, "Her Staff").ID != 0 || !hero.me().mustSave && !game.mustSave {
			t.Fatal(hero.money, list(hero.carried))
		}
		// The same once more gives nothing.
		if refusal := hero.ask(Request{Act: AnswerTalk, Speech: number, Choice: 1}); refusal != items.Gone || hero.money != money+10 {
			t.Fatal(refusal, hero.money)
		}
		hero.reads("The Stolen Staff completed: Staff completed")
	}
	restart()
	for _, hero := range both {
		hero.reads("The Stolen Staff completed: Staff completed")
		hero.says("old woman", "Thank you, "+hero.me().name+"!")
	}
}

// placeOf is where somebody in sight is now.
func (speaker *speaker) placeOf(name string) place {
	speaker.Helper()
	id := speaker.who(name)
	for _, one := range speaker.me().view.others {
		if one.newest.ID == id {
			return place{one.character.plane, one.character.level, float64(one.character.at.X) / unit, float64(one.character.at.Y) / unit}
		}
	}
	speaker.Fatal(name, "is gone")
	return place{}
}

func (speaker *speaker) hasCorpse() bool {
	for _, thing := range speaker.things {
		if thing.Kind == Corpse {
			return true
		}
	}
	return false
}

func carriedOne(all map[uint32]ItemState, name string) ItemState { return one(all, name) }

// Whoever does not need it never hears of it.
func TestOnlyWhoNeedsItFindsIt(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	needs, other := talkWith(t, game, 1, square, nil), talkWith(t, game, 2, square, nil)
	needs.says("ferryman", "ferryman at your service.")
	needs.answers("Herbs?", "Look around.")
	needs.reads("Herbs begun: Cook begun; Herbs begun: Gather begun 0/2 herb in Cook")
	chest := func(hero *speaker) uint32 {
		for id, one := range hero.things {
			if one.Kind == Chest {
				return id
			}
		}
		t.Fatal("no chest")
		return 0
	}
	other.hear()
	needs.must(Request{Act: Open, Thing: chest(needs)})
	other.must(Request{Act: Open, Thing: chest(other)})
	needs.hear()
	needs.expect(needs.contents, "1 apple, 1 herb, 1 keepsake")
	other.expect(other.contents, "1 apple, 1 keepsake")
	hidden := carriedOne(needs.contents, "herb").ID
	if _, isOther := other.contents[hidden]; !isOther {
		if refusal := other.ask(Request{Act: Take, Item: hidden}); refusal != items.Gone {
			t.Error(refusal)
		}
	}
	needs.must(Request{Act: Examine, Item: hidden})
	needs.me().mustSave, game.mustSave = false, false
	needs.must(Request{Act: TakeAll, Thing: needs.open})
	if !needs.me().mustSave && !game.mustSave {
		t.Error("what was found is not saved soon")
	}
	needs.expect(needs.contents, "")
	needs.expect(needs.carried, "1 apple, 1 herb, 1 keepsake")
	other.hear()
	needs.reads("Herbs begun: Cook begun; Herbs begun: Gather begun 1/2 herb in Cook")
	// A quest item stays with whom it belongs to.
	if refusal := needs.ask(Request{Act: Put, Thing: needs.open, Item: carriedOne(needs.carried, "herb").ID}); refusal != items.CannotPut {
		t.Error(refusal)
	}
	// The second one comes after a while.
	needs.until("another herb", renewTicks+1, func() bool { other.visit.Take(); return carriedOne(needs.contents, "herb").ID != 0 || needs.open == 0 }) //nolint:errcheck // It is only emptied.
	needs.must(Request{Act: Take, Item: carriedOne(needs.contents, "herb").ID})
	needs.reads("Herbs begun: Cook begun; Herbs begun: Gather begun 2/2 herb in Cook")
	needs.says("ferryman", "ferryman at your service.")
	needs.answers("Soup is ready.", "Keep them.")
	needs.reads("Herbs completed: Cook completed; Herbs completed: Gather completed in Cook")
	if herbs := carriedOne(needs.carried, "herb"); herbs.Count != 2 || needs.me().carried.Find(itemOf(needs.me().holding.stacks, herbs.ID)).Vanishes() {
		t.Errorf("%+v", herbs)
	}
	// Dropped, the keepsake is found by nobody who had it.
	needs.must(Request{Act: Drop, Item: carriedOne(needs.carried, "keepsake").ID})
	needs.must(Request{Act: Open, Thing: chest(needs)})
	if carriedOne(needs.contents, "keepsake").ID != 0 {
		t.Error("found twice")
	}
	if quests := needs.saved().Quests; len(quests.List) != 2 || strings.Contains(needs.book(), "keepsake") {
		t.Errorf("%+v", quests)
	}
}

func TestAHuntThatBeginsAgain(t *testing.T) {
	t.Parallel()
	game, clock := newTown(t)
	hero := talkWith(t, game, 1, square, nil)
	hero.says("ferryman", "ferryman at your service.")
	hero.answers("Hunting?", "Off you go.")
	hero.reads("Hunt begun: Rats begun 0/2 ")
	hunt := func() {
		for number := range 2 {
			hero.moveBy(rats)
			hero.until("a rat", 200, hasRat(hero))
			hero.must(Request{Act: Aim, Thing: hero.foes()[0], Attack: true})
			hero.until("it is dead", 4000, func() bool { return strings.Contains(hero.book(), fmt.Sprintf(" %d/2", number+1)) })
		}
		hero.moveBy(square)
	}
	hunt()
	hero.reads("Hunt begun: Rats begun 2/2 ")
	hero.says("ferryman", "ferryman at your service.")
	hero.answers("Is it done?", "Well hunted.")
	hero.reads("Hunt completed: Rats completed")
	// The pedlar's talk is about the hunt, and lets it begin again in time.
	at := func(name string) {
		hero.moveBy(hero.placeOf(name))
	}
	at("pedlar")
	hero.says("pedlar", "Nice day.")
	hero.reads("Hunt completed: Rats completed")
	clock.now = clock.now.Add(299 * time.Second)
	hero.must(Request{Act: Talk, Thing: hero.who("pedlar")})
	hero.reads("Hunt completed: Rats completed")
	clock.now = clock.now.Add(time.Second)
	hero.must(Request{Act: Talk, Thing: hero.who("pedlar")})
	hero.reads("")
	hero.moveBy(square)
	hero.says("ferryman", "ferryman at your service.")
	hero.answers("Hunting?", "Off you go.")
	hero.reads("Hunt begun: Rats begun 0/2 ")
	if len(hero.quests) != 1 || hero.quests[2].Number != 2 {
		t.Errorf("%+v", hero.quests)
	}
}

func TestWhatATalkCannotDo(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero := talkWith(t, game, 1, square, &saved.State{Items: &saved.Items{List: []saved.Item{{Definition: "apple"}}}})
	hero.says("ferryman", "ferryman at your service.")
	before := hero.saved()
	for _, text := range []string{"Teach me.", "Trade?", "Swap."} {
		number := hero.speech.Number
		if refusal := hero.choose(text); refusal != items.NotPossible || hero.speech == nil || hero.speech.Number != number {
			t.Errorf("%q: %d", text, refusal)
		}
		if after := hero.saved(); after.Quests != before.Quests || !reflect.DeepEqual(after.Items, before.Items) {
			t.Errorf("%q has changed something: %+v", text, after)
		}
	}
	// No typed word says whether anybody waits for one.
	for _, request := range []Request{{IsTyped: true}, {IsTyped: true, Choice: 1}} {
		request.Act, request.Speech = AnswerTalk, hero.speech.Number
		if refusal := hero.ask(request); refusal != items.NotUnderstood {
			t.Error(refusal)
		}
	}
	for _, request := range []Request{{Choice: 0}, {Choice: 14}, {Choice: 1<<32 - 1}} {
		request.Act, request.Speech = AnswerTalk, hero.speech.Number
		if refusal := hero.ask(request); refusal != items.Gone {
			t.Error(refusal)
		}
	}
	if refusal := hero.ask(Request{Act: AnswerTalk, Speech: hero.speech.Number + 1, Choice: 1}); refusal != items.Gone {
		t.Error(refusal)
	}
	if hero.answers("Hush.", ""); !hero.hasEnded {
		t.Error("the talk goes on")
	}
	hero.says("ferryman", "ferryman at your service.")
	if hero.answers("Nothing.", ""); !hero.hasEnded {
		t.Error("the talk goes on")
	}
	hero.says("ferryman", "ferryman at your service.")
	hero.must(Request{Act: EndTalk})
	hero.must(Request{Act: EndTalk})
	if hero.hasEnded {
		t.Error("the page knew that")
	}
	if refusal := hero.ask(Request{Act: AnswerTalk, Speech: hero.lastSpeech, Choice: 1}); refusal != items.Gone {
		t.Error(refusal)
	}
}

func TestASwap(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero := talkWith(t, game, 1, square, &saved.State{Items: &saved.Items{List: []saved.Item{{Definition: "apple", Count: 3}}}})
	hero.says("ferryman", "ferryman at your service.")
	hero.answers("Swap.", "<2 1 gold coins 10000> <3 2 apple 0> Fair.")
	hero.expect(hero.carried, "1 apple")
	if hero.money != 10_000 {
		t.Error(hero.money)
	}
}

func TestTalkingFromAway(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero := talkWith(t, game, 1, square, nil)
	woman := hero.who("old woman")
	if refusal := hero.ask(Request{Act: Talk, Thing: 999}); refusal != items.Gone {
		t.Error(refusal)
	}
	if refusal := hero.ask(Request{Act: Talk, Thing: hero.me_}); refusal != items.NothingToSay {
		t.Error(refusal)
	}
	hero.goTo(36.5, 1650.6)
	if refusal := hero.ask(Request{Act: Talk, Thing: woman}); refusal != items.OutOfReach {
		t.Error(refusal)
	}
	hero.goTo(36.5, 1650.4)
	hero.says("old woman", "A rat has my staff, mister.")
	hero.goTo(36.5, 1650.6)
	if hero.speech != nil || !hero.hasEnded {
		t.Error("the talk goes on")
	}
	hero.moveBy(rats)
	hero.until("a rat", 100, hasRat(hero))
	if refusal := hero.ask(Request{Act: Talk, Thing: hero.foes()[0]}); refusal != items.NothingToSay {
		t.Error(refusal)
	}
	// Only those with something to say are marked.
	for id, one := range hero.others {
		if one.CanTalk == one.CanBeAttacked {
			t.Errorf("%d: %+v", id, one)
		}
	}
}

func TestSomebodyElseReplies(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero := talkWith(t, game, 1, square, nil)
	hero.who("old woman")
	hero.says("ferryman", "ferryman at your service.")
	hero.answers("And she?", "A rat has my staff, mister.")
	if hero.speech.Title != "old woman" || hero.speech.Thing != hero.who("old woman") {
		t.Errorf("%+v", hero.speech)
	}
	hero.answers("Which rat?", "The one over there.")
}

func TestSomebodyTakesOneAlong(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero := talkWith(t, game, 1, square, nil)
	hero.says("ferryman", "ferryman at your service.")
	hero.answers("Row me.", "Here we are.")
	if hero.speech.Thing != hero.me_ || hero.speech.Title != "ferryman" || hero.me().plane != "hall" {
		t.Errorf("%+v", hero.speech)
	}
	if safe := hero.saved().Self.Safe; safe == nil || safe.Plane != "hall" {
		t.Errorf("%+v", safe)
	}
	// Nobody is near, and the talk goes on.
	for range 5 {
		hero.tick()
	}
	hero.answers("Back!", "Home.")
	if hero.me().plane != "overworld" || hero.saved().Self.Safe.Plane != "hall" {
		t.Errorf("%+v", hero.saved().Self)
	}
}

func TestShouting(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero, near, away := talkWith(t, game, 1, square, nil), talkWith(t, game, 2, square, nil), talkWith(t, game, 3, place{"overworld", -1, 57.5, 1657.5}, nil)
	near.who("ferryman")
	hero.hear()
	hero.says("ferryman", "ferryman at your service.")
	near.hear()
	if refusal := hero.choose("Shout."); refusal != items.None || !hero.hasEnded {
		t.Error(refusal)
	}
	near.hear()
	away.hear()
	if len(hero.lines) != 4 || hero.lines[0].Text != "Ahoy, Hero 1!" || hero.lines[0].Name != "ferryman" || hero.lines[0].Thing != hero.who("ferryman") ||
		hero.lines[1].Text != "Ahoy, all!" || hero.lines[2].Text != "It echoes." || hero.lines[2].Name != "" || hero.lines[3].Help != "talking" || hero.lines[3].Seconds != 5 {
		t.Errorf("%+v", hero.lines)
	}
	if len(near.lines) != 2 || near.lines[0].Text != "Ahoy, Hero 1!" || near.lines[1].Text != "Ahoy, all!" || len(away.lines) != 0 {
		t.Errorf("%+v %+v", near.lines, away.lines)
	}
}

func TestALetterWithMoney(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero := talkWith(t, game, 1, square, nil)
	hero.says("ferryman", "ferryman at your service.")
	hero.answers("Your letter.", "<2 1 sealed letter 0> Keep it safe.")
	if hero.money != 20_000 || carriedOne(hero.carried, "sealed letter").ID == 0 {
		t.Error(hero.money, list(hero.carried))
	}
	// An event in it says only what happens with it. What nothing else names is
	// an item all the same.
	hero.expect(hero.carried, "1 seal, 1 sealed letter")
	for _, item := range hero.carried {
		if item.IsUnusable {
			t.Errorf("%+v", item)
		}
	}
}

// Somebody else had replied and is gone.
func TestTheOneWhoRepliedLeaves(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero := talkWith(t, game, 1, square, nil)
	hero.who("old woman")
	hero.says("ferryman", "ferryman at your service.")
	hero.answers("And she?", "A rat has my staff, mister.")
	hero.me().talk.speaker.hasLeft = true
	if hero.tick(); hero.speech != nil || !hero.hasEnded {
		t.Error("it goes on")
	}
	hero.says("ferryman", "ferryman at your service.")
	if refusal := hero.choose("And she?"); refusal != items.NotPossible || hero.speech == nil {
		t.Error(refusal)
	}
}

// However many shout, the others hear it once a second.
func TestShoutingWithoutEnd(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero, near := talkWith(t, game, 1, square, nil), talkWith(t, game, 2, square, nil)
	near.who("ferryman")
	own, heard := 0, 0
	for range 5 {
		hero.says("ferryman", "ferryman at your service.")
		near.hear()
		if refusal := hero.choose("Shout."); refusal != items.None {
			t.Fatal(refusal)
		}
		near.hear()
		own, heard = own+len(hero.lines), heard+len(near.lines)
	}
	if own != 20 || heard != 2 {
		t.Error(own, heard)
	}
}

// Somebody who walks about stays while a player talks to them.
func TestTheyStayForATalk(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero := talkWith(t, game, 1, place{"overworld", 0, 42.5, 1645.5}, nil)
	id := hero.who("pedlar")
	pedlar := hero.me().view.others[slices.IndexFunc(hero.me().view.others, func(one other) bool { return one.newest.ID == id })].character
	hero.until("the pedlar walks", 400, func() bool { return !pedlar.hasStopped() })
	hero.moveBy(place{"overworld", 0, float64(pedlar.at.X) / unit, float64(pedlar.at.Y)/unit + 0.5})
	hero.says("pedlar", "Nice day.")
	hero.tick()
	hero.tick()
	at := pedlar.at
	for range 200 {
		if hero.tick(); pedlar.at != at || hero.speech == nil {
			t.Fatal("the pedlar goes away")
		}
	}
	hero.must(Request{Act: EndTalk})
	hero.until("the pedlar walks", 400, func() bool { return pedlar.at != at })
}

func TestPagesWithoutTalks(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero := fightWith(t, game, 1, square, nil)
	for range 100 {
		hero.tick()
		for _, update := range hero.updates {
			if update.Journal != nil || update.Speech != nil || len(update.Lines) > 0 || update.TalkEnded {
				t.Fatalf("%+v", update)
			}
		}
	}
	for _, one := range hero.others {
		if one.CanTalk {
			t.Error("told of talking")
		}
	}
}

// A page that comes back over a new line gets the journal again, and numbers
// that go on.
func TestComingBackToATalk(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero := talkWith(t, game, 1, square, nil)
	hero.says("old woman", "A rat has my staff, mister.")
	hero.answers("Which rat?", "The one over there.")
	hero.answers("I will get it.", "Thank you.")
	state := hero.saved()
	hero.enter(state, Entry{})
	hero.reads("The Stolen Staff begun: Staff begun 0/1 Her Staff")
	if hero.me().talk != nil {
		t.Error("the talk goes on")
	}
	hero.enter(hero.saved(), Entry{Speeches: 7, Quests: 3, QuestParts: 9})
	hero.says("old woman", "Still one to find.")
	if hero.speech.Number != 8 || hero.quests[4].Number != 4 || hero.parts[10].Number != 10 {
		t.Errorf("%+v %+v %+v", hero.speech, hero.quests, hero.parts)
	}
}

// Nothing that a player is told names anything of the world's.
func TestTalksSayNoSecret(t *testing.T) {
	t.Parallel()
	game, _ := newTown(t)
	hero := talkWith(t, game, 1, square, nil)
	look := func() {
		t.Helper()
		for _, update := range hero.updates {
			if update.Speech != nil {
				for index := range update.Speech.Choices {
					update.Speech.Choices[index].Topic, update.Speech.Choices[index].With = "", ""
				}
			}
			if update.Journal != nil {
				for index := range update.Journal.Parts {
					update.Journal.Parts[index].ID, update.Journal.Parts[index].JournalPart.Inside = "", ""
				}
			}
			if text := fmt.Sprintf("%+v %+v %+v", update.Speech, update.Journal, update.Lines); strings.Contains(strings.ToLower(text), "secret") {
				t.Error(text)
			}
		}
	}
	hero.who("ferryman")
	for _, text := range []string{"Teach me.", "Trade?", "Shout.", "Herbs?", "Hunting?", "Is it done?", "Soup is ready.", "And she?"} {
		hero.must(Request{Act: Talk, Thing: hero.who("ferryman")})
		look()
		index := slices.IndexFunc(hero.speech.Choices, func(one story.Choice) bool { return one.Text == text })
		hero.ask(Request{Act: AnswerTalk, Speech: hero.speech.Number, Choice: uint32(index + 1)})
		look()
	}
}
