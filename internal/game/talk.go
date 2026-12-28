package game

import (
	"errors"
	"slices"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/trade"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

// talkTiles is how far apart two can talk.
const talkTiles = 3

// talk is one that a player has open.
type talk struct {
	// speaker says it, and beside is whom the player has to stay near. That is
	// nil after a talk has moved the player.
	speaker, beside *character
	number          uint32
	choices         []story.Choice
}

// Speech is what a player reads in a talk. The choices count from 1.
type Speech struct {
	Number uint32
	// Thing says it. It can be the player's own character.
	Thing uint32
	story.Speech
	// Items are the numbers of the items in Parts, or 0.
	Items []uint32
}

// Line is something to read outside of the window.
type Line struct {
	story.Line
	// Thing says it, or 0.
	Thing uint32
	Name  string
}

// line is one that a player is to be told.
type line struct {
	story.Line
	speaker *character
}

func (one *character) nameToAll(game *Game) string {
	if one.creature == nil {
		return one.name
	}
	return game.options.World.Look(one.look).Name
}

// ownStory is what quests are about.
func (one *character) ownStory() story.Own {
	return story.Own{Quests: one.state.Quests, Spells: one.state.Spells, Carried: one.carried}
}

// become makes true what a story has brought: all that has changed counts at once, and is saved together.
func (game *Game) become(one *character, own story.Own) {
	if one.state.Quests != own.Quests {
		one.state.Quests = own.Quests
		one.mustSave, game.mustSave = true, true
	}
	if one.state.Spells != own.Spells {
		one.state.Spells = own.Spells
		one.changeState()
		one.mustSave, game.mustSave = true, true
	}
	one.carried = own.Carried
}

// canTalk says whether two are near enough, with nothing between them.
func (game *Game) canTalk(one, two *character) bool {
	return !two.hasLeft && !two.broken && one.plane == two.plane && one.level == two.level && !one.inWall && !two.inWall && game.mayKnow(one, two) &&
		isWithin(one.at, two.at, talkTiles) && game.gridOf(one.plane).isFree(one.level, one.at, two.level, two.at)
}

// keepTalk ends a talk that a player has walked away from.
func (game *Game) keepTalk(one *character) {
	switch talk := one.talk; {
	case talk == nil:
	case one.view.arrives || one.visit == nil:
		one.talk = nil // The page knows, or is gone.
	case talk.beside == nil:
	case talk.speaker.hasLeft || talk.speaker.broken:
		one.talk, one.talkEnded = nil, true // Somebody else had replied.
	case !game.canTalk(one, talk.beside):
		one.talk, one.talkEnded = nil, true
	default:
		talk.beside.creature.stay(game.tick + 1)
	}
}

// stay keeps a creature that is calm where it is, up to a tick.
func (creature *creature) stay(until uint32) { creature.listens = max(creature.listens, until) }

// startTalk talks to somebody.
func (game *Game) startTalk(one *character, thing uint32) items.Refusal {
	view := &one.view
	if view.arrives {
		return items.Gone
	}
	index := slices.IndexFunc(view.others, func(known other) bool { return known.newest.ID == thing })
	if index < 0 {
		if thing == view.own || view.thing(thing) != nil {
			return items.NothingToSay
		}
		return items.Gone
	}
	speaker := view.others[index].character
	switch {
	case speaker.hasLeft || speaker.broken:
		return items.Gone
	case !speaker.talks():
		return items.NothingToSay
	case !game.canTalk(one, speaker):
		return items.OutOfReach
	}
	return game.say(one, talk{speaker: speaker, beside: speaker}, story.Hello, false)
}

// talks says whether somebody ever says anything.
func (one *character) talks() bool { return one.creature != nil && one.creature.kind.Talk != "" }

// answerTalk gives one of the answers to what was said last.
func (game *Game) answerTalk(one *character, request *Request) items.Refusal {
	if one.talk == nil || request.Speech != one.talk.number {
		return items.Gone
	}
	talk := *one.talk
	if request.IsTyped {
		return items.NotUnderstood
	}
	if request.Choice == 0 || int64(request.Choice) > int64(len(talk.choices)) {
		return items.Gone
	}
	choice := talk.choices[request.Choice-1]
	if choice.With != "" {
		// Somebody else who is near replies.
		var speaker *character
		for index := range one.view.others {
			two := one.view.others[index].character
			if two.talks() && !two.hasLeft && !two.broken && two.creature.kind.Talk == choice.With && (speaker == nil || squared(one.at, two.at) < squared(one.at, speaker.at)) {
				speaker = two
			}
		}
		if speaker == nil {
			return items.NotPossible
		}
		talk.speaker = speaker
	}
	if choice.Topic == "" {
		one.talk, one.talkEnded = nil, true
		return items.None
	}
	return game.say(one, talk, choice.Topic, true)
}

// ownScene is what conditions look at when nobody speaks.
func (game *Game) ownScene(one *character) story.Scene {
	return story.Scene{Own: one.ownStory(), Player: one.name, IsMale: one.isMale, IsFemale: one.isFemale,
		CanChooseLook: one.body.people.CanChoose(), HasChosenLook: len(one.body.chosen) > 0,
		Now: game.options.Now(), Keys: &game.piles.keys, Random: game.random(), Outlook: func() []string { return game.outlook(one) }}
}

// scene is what conditions look at when somebody speaks with a player.
func (game *Game) scene(one, speaker *character) story.Scene {
	kind := speaker.creature.kind
	scene := game.ownScene(one)
	scene.Speaker, scene.Option, scene.UsesBow = speaker.nameToAll(game), kind.Option, kind.UsesBow
	if target := speaker.creature.target; speaker.creature.mood == hunting && target != nil {
		scene.Fights, scene.FightsPlayer, scene.EnemyRace = true, target == one, target.race()
	}
	if stock := game.stocks[kind.Trade]; stock != nil {
		scene.HasTrade = true
		scene.HasOffers = slices.ContainsFunc(game.offers(one, &scene, stock), (*trade.Good).IsThere)
	}
	return scene
}

// say lets somebody say something to a player, and does all that comes of it.
func (game *Game) say(one *character, next talk, topic string, isAnswer bool) items.Refusal {
	speaker := next.speaker
	scene := game.scene(one, speaker)
	reply, err := game.options.World.Stories().Say(&scene, speaker.creature.kind.Talk, topic)
	switch {
	case errors.Is(err, story.ErrNothing) && isAnswer:
		one.talk, one.talkEnded = nil, true
		return items.None
	case errors.Is(err, story.ErrNothing):
		return items.NothingToSay
	case err != nil:
		return items.NotPossible
	}
	if reply.Move != nil {
		if !game.send(one, reply.Move) {
			return items.NotPossible
		}
		next.beside = nil
	}
	game.become(one, reply.Own)
	if reply.Cast != nil {
		level := int64(1)
		if speaker.fighter != nil {
			level = speaker.fighter.level
		}
		game.shows(speaker, casts)
		speaker.creature.stay(game.tick + stillTicks - 1)
		game.help(reply.Cast, level, speaker, one)
	}
	if next.beside != nil && game.canTalk(one, speaker) {
		if reply.OpensTrade {
			game.openShop(one, speaker)
		}
		game.visitPriest(one, speaker)
	}
	// The others hear only so much of somebody, however many ask.
	isQuiet := game.tick < speaker.creature.silentUntil
	for _, said := range reply.Lines {
		if said.Kind != story.Aloud {
			one.lines = append(one.lines, line{said, nil})
			continue
		}
		if !isQuiet {
			speaker.creature.silentUntil = game.tick + ticksPerSecond
		}
		for _, two := range game.characters {
			if isQuiet && two != one || two.plane != speaker.plane {
				continue
			}
			if two.visit != nil && two.seesTalks && two.view.finds(speaker) != 0 {
				two.lines = append(two.lines, line{said, speaker})
			}
		}
	}
	if reply.Speech == nil {
		if isAnswer {
			one.talk, one.talkEnded = nil, true
		}
		return items.None
	}
	if next.beside != nil && speaker.hasStopped() && !speaker.isSitting() {
		speaker.turnTo(one.at)
	}
	one.holding.speeches++
	next.number, next.choices = one.holding.speeches, reply.Speech.Choices
	one.talk = &next
	one.speech, one.talkEnded = reply.Speech, false
	return items.None
}

func (one *character) race() string {
	if one.creature != nil {
		return one.creature.kind.Race
	}
	return one.hero.base.Race
}

// send moves a player's character as a story says. It fails if nobody can stand
// there now.
func (game *Game) send(one *character, move *story.Move) bool {
	to := world.At(move.Plane, move.Level, move.X, move.Y)
	if !game.makeWay(to) {
		return false
	}
	game.moveTo(one, to)
	if move.IsNewSafe {
		game.setSafe(one, to)
	}
	return true
}

// moveTo puts a player's character elsewhere, where it can stand.
func (game *Game) moveTo(one *character, to world.Position) {
	x, y := to.Tile()
	one.standUp()
	if one.plane != to.Plane {
		one.arrive()
	}
	one.plane, one.level = to.Plane, to.Level
	one.at = walk.Position{X: int64(to.X), Y: int64(to.Y), Z: game.options.World.Level(to.Plane, to.Level).Cell(x, y).Height}
	one.jumped, one.moved, one.use, one.apart = true, true, nil, 0
	one.mustSave, game.mustSave = true, true
}

// setSafe says where a character wakes up from now on.
func (game *Game) setSafe(one *character, at world.Position) {
	self := saved.Self{}
	if one.state.Self != nil {
		self = *one.state.Self
	}
	place := saved.Place(at)
	self.Safe = &place
	one.state.Self = &self
}

// find is something in a pile that only those find who need it.
type find struct {
	*story.Find
	key uint64
}

// finding says that somebody has found a find, and may do so again in a tick.
type finding struct {
	who   session.Character
	key   uint64
	again uint32
}

// addFind puts a find into a pile.
func (game *Game) addFind(pile *pile, one *story.Find) {
	stack := game.piles.keys.Stack(one.Items[0].Item, one.Items[0].Count)
	pile.finds = append(pile.finds, find{one, stack.Key})
}

// findsFor lists what a player finds in a pile beside what is there for all.
func (game *Game) findsFor(one *character, pile *pile) []find {
	if len(pile.finds) == 0 || pile.vanishesAt != 0 && !slices.Contains(pile.finders, one.id) {
		return nil
	}
	own := one.ownStory()
	return slices.DeleteFunc(slices.Clone(pile.finds), func(find find) bool {
		return !game.options.World.Stories().Wants(&own, find.Find) || slices.ContainsFunc(pile.findings, func(before finding) bool {
			return before.who == one.id && before.key == find.key && game.tick < before.again
		})
	})
}

// seesIn lists all that a player sees in a pile.
func (game *Game) seesIn(one *character, pile *pile) []items.Stack {
	all := make([]items.Stack, 0, len(pile.stacks)+len(pile.finds))
	for index := range pile.stacks {
		stack := pile.stacks[index].Stack
		if stack.Count = one.leftOf(&pile.stacks[index]); stack.Count > 0 {
			all = append(all, stack)
		}
	}
	for _, find := range game.findsFor(one, pile) {
		all = append(all, items.Stack{Key: find.key, Item: find.Items[0].Item, Count: find.Items[0].Count})
	}
	return all
}

// takeFind gives a player what they find. The others still find theirs.
func (game *Game) takeFind(one *character, pile *pile, find find) items.Refusal {
	book, own := game.options.World.Stories(), one.ownStory()
	after, isTaken := book.Get(own, find.Find, &game.piles.keys)
	if !isTaken {
		return items.TooManyItems
	}
	pile.isTouched = true
	pile.findings = slices.DeleteFunc(pile.findings, func(before finding) bool { return game.tick >= before.again })
	if book.NeedsMany(find.Find) {
		pile.findings = append(pile.findings, finding{one.id, find.key, game.tick + renewTicks})
	}
	game.become(one, after)
	one.mustSave, game.mustSave = true, true // The corpse is gone after a crash.
	return items.None
}

// countKill lets a creature count for those who had to beat it.
func (game *Game) countKill(one *character, finds []*story.Find) {
	book := game.options.World.Stories()
	for _, find := range finds {
		if own := one.ownStory(); find.IsKill && book.Wants(&own, find) {
			after, _ := book.Get(own, find, &game.piles.keys)
			game.become(one, after)
		}
	}
}

// JournalChange is what is new, different or gone in a player's journal.
type JournalChange struct {
	IsStart bool
	Quests  []QuestState
	Parts   []QuestPartState
	Gone    []uint32
}

// QuestState is a quest in the journal.
type QuestState struct {
	Number      uint32
	Name, State string
}

// QuestPartState is a part of one.
type QuestPartState struct {
	Number, Quest, Inside uint32
	story.JournalPart
}

// journal is what a player was told of it.
type journal struct {
	isTold              bool
	quests              *saved.Quests
	carried             *items.Carried
	told                []toldQuest
	lastQuest, lastPart uint32
}

type toldQuest struct {
	id    string
	state QuestState
	parts []QuestPartState
}

// compare says what has changed since.
func (journal *journal) compare(now []story.JournalQuest) *JournalChange {
	change := &JournalChange{IsStart: !journal.isTold}
	before := journal.told
	journal.told = make([]toldQuest, 0, len(now))
	for _, quest := range now {
		index := slices.IndexFunc(before, func(one toldQuest) bool { return one.id == quest.ID })
		// One that was over and runs now has begun again.
		if index >= 0 && before[index].state.State != story.Begun && quest.State == story.Begun {
			index = -1
		}
		told := toldQuest{id: quest.ID}
		if index >= 0 {
			told = before[index]
			before[index].id = "" // It is still there.
		} else {
			journal.lastQuest++
			told.state.Number = journal.lastQuest
		}
		if state := (QuestState{told.state.Number, quest.Name, quest.State}); state != told.state {
			told.state = state
			change.Quests = append(change.Quests, state)
		}
		parts := told.parts
		told.parts = make([]QuestPartState, 0, len(quest.Parts))
		number := func(all []QuestPartState, id string) uint32 {
			index := slices.IndexFunc(all, func(one QuestPartState) bool { return one.ID == id })
			if id == "" || index < 0 {
				return 0
			}
			return all[index].Number
		}
		for _, part := range quest.Parts {
			state := QuestPartState{Number: number(parts, part.ID), Quest: told.state.Number, Inside: number(told.parts, part.Inside), JournalPart: part}
			if state.Number == 0 {
				journal.lastPart++
				state.Number = journal.lastPart
			}
			if !slices.ContainsFunc(parts, state.isSame) {
				change.Parts = append(change.Parts, state)
			}
			told.parts = append(told.parts, state)
		}
		journal.told = append(journal.told, told)
	}
	for _, one := range before {
		if one.id != "" {
			change.Gone = append(change.Gone, one.state.Number)
		}
	}
	journal.isTold = true
	return change
}

func (state *QuestPartState) isSame(other QuestPartState) bool {
	one, two := *state, other
	if one.Need == nil || two.Need == nil {
		return one == two
	}
	sameNeed := *one.Need == *two.Need
	one.Need, two.Need = nil, nil
	return sameNeed && one == two
}

// tellStory tells about quests, and what was said.
func (game *Game) tellStory(one *character, update *Update) {
	if !one.seesTalks {
		one.lines, one.speech, one.talkEnded = nil, nil, false
		return
	}
	journal := &one.holding.journal
	if !journal.isTold || journal.quests != one.state.Quests || journal.carried != one.carried {
		journal.quests, journal.carried = one.state.Quests, one.carried
		own := one.ownStory()
		if change := journal.compare(game.options.World.Stories().Journal(&own)); change.IsStart || len(change.Quests)+len(change.Parts)+len(change.Gone) > 0 {
			update.Journal = change
		}
	}
	for _, said := range one.lines {
		told := Line{Line: said.Line}
		if said.speaker != nil {
			told.Thing, told.Name = one.view.finds(said.speaker), said.speaker.nameToAll(game)
			if told.Thing == 0 {
				continue // Out of sight since.
			}
		}
		update.Lines = append(update.Lines, told)
	}
	var speech *Speech
	if one.speech != nil {
		speech = &Speech{Number: one.talk.number, Thing: one.view.own, Speech: *one.speech, Items: make([]uint32, len(one.speech.Parts))}
		if one.talk.beside != nil {
			speech.Thing = one.view.finds(one.talk.speaker)
		}
		if speech.Thing == 0 { // Whoever spoke is not in sight any more.
			one.talk, one.speech, one.talkEnded, speech = nil, nil, true, nil
		}
	}
	if speech != nil {
		if speech.Title == "" {
			speech.Title = one.talk.speaker.nameToAll(game)
		}
		for index := range speech.Parts {
			if item := speech.Parts[index].Item; item != nil {
				one.holding.last++
				speech.Items[index] = one.holding.last
				view := one.holding.sees(*item)
				speech.Parts[index].Item = &view
			}
		}
		update.Speech = speech
	}
	update.TalkEnded = one.talkEnded
	one.lines, one.speech, one.talkEnded = nil, nil, false
}
