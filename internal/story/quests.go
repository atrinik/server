package story

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
)

// The states of quests and parts, as they are saved. They must never change.
const (
	Begun     = "begun"
	Completed = "completed"
	Failed    = "failed"
)

// The fields that are saved with a quest or a part.
const (
	// fieldAgain is when a quest can begin again, in seconds since 1970.
	fieldAgain = "again_at"
	// fieldKills is how many creatures were beaten for a part.
	fieldKills = "kills"
)

func stateOf(quests *character.Quests, id string) string {
	if quest := questOf(quests, id); quest != nil {
		return quest.State
	}
	return ""
}

func partState(quests *character.Quests, quest, part string) string {
	if found := partOf(questOf(quests, quest), part); found != nil {
		return found.State
	}
	return ""
}

func questOf(quests *character.Quests, id string) *character.Quest {
	if quests == nil {
		return nil
	}
	index := slices.IndexFunc(quests.List, func(one character.Quest) bool { return one.Name == id })
	if index < 0 {
		return nil
	}
	return &quests.List[index]
}

func partOf(quest *character.Quest, id string) *character.QuestPart {
	if quest == nil {
		return nil
	}
	index := slices.IndexFunc(quest.Parts, func(one character.QuestPart) bool { return one.Name == id })
	if index < 0 {
		return nil
	}
	return &quest.Parts[index]
}

func numberOf(fields character.Fields, name string) int64 {
	number, _ := fields[name].(json.Number)
	value, _ := number.Int64()
	return value
}

func withNumber(fields character.Fields, name string, value int64) character.Fields {
	after := maps.Clone(fields)
	if after == nil {
		after = character.Fields{}
	}
	after[name] = json.Number(strconv.FormatInt(value, 10))
	return after
}

// change returns quests in which one is different. It begins one that is not
// there. The caller may change the quest and the list of its parts, but not the
// Fields, which others share.
func change(quests *character.Quests, id string, edit func(*character.Quest)) *character.Quests {
	after := character.Quests{}
	if quests != nil {
		after = *quests
		after.List = slices.Clone(quests.List)
	}
	quest := questOf(&after, id)
	if quest == nil {
		after.List = append(after.List, character.Quest{Name: id, State: Begun})
		quest = &after.List[len(after.List)-1]
	}
	quest.Parts = slices.Clone(quest.Parts)
	edit(quest)
	return &after
}

// Part returns a part of a quest, or nil.
func (book *Book) Part(quest, part string) *Part {
	found := book.Quests[quest]
	if found == nil {
		return nil
	}
	index := slices.IndexFunc(found.Parts, func(one Part) bool { return one.ID == part })
	if index < 0 {
		return nil
	}
	return &found.Parts[index]
}

// has is how much of what it needs the player has, at most all.
func (part *Part) has(own *Own, quest string) int64 {
	switch {
	case part.Item != nil:
		return min(own.Carried.CountOf(part.Item.Item, part.Item.Named), part.Item.Count)
	case part.Kills > 0:
		if saved := partOf(questOf(own.Quests, quest), part.ID); saved != nil {
			return min(max(numberOf(saved.Fields, fieldKills), 0), part.Kills)
		}
	}
	return 0
}

func (part *Part) needs() int64 {
	if part.Item != nil {
		return part.Item.Count
	}
	return part.Kills
}

func (part *Part) missing(own *Own, quest string) int64 { return part.needs() - part.has(own, quest) }

// start begins a part, if it has not begun before.
func (book *Book) start(own Own, quest, part string) Own {
	if partState(own.Quests, quest, part) != "" {
		return own
	}
	own.Quests = change(own.Quests, quest, func(one *character.Quest) {
		one.State = Begun // It can have been over.
		one.Parts = append(one.Parts, character.QuestPart{Name: part, State: Begun})
	})
	return own
}

// end ends a part that is running, and takes or changes its items. It returns
// what it has taken.
func (book *Book) end(own Own, quest, part, state string, scene *Scene) (Own, []items.Stack) {
	if partState(own.Quests, quest, part) != Begun {
		return own, nil
	}
	var taken []items.Stack
	if need := book.Part(quest, part).Item; need != nil {
		if need.IsKept {
			own.Carried = own.Carried.MakeOrdinary(need.Item, need.Named)
		} else {
			own.Carried, taken = own.Carried.TakeAway(need.Item, need.Named, need.Count)
		}
	}
	own.Quests = change(own.Quests, quest, func(one *character.Quest) {
		partOf(one, part).State = state
		if slices.ContainsFunc(one.Parts, func(part character.QuestPart) bool { return part.State == Begun }) {
			return
		}
		one.State = state
		if book.Quests[quest].CanRepeat {
			one.Fields = withNumber(one.Fields, fieldAgain, scene.Now.Unix()+max(book.Quests[quest].RepeatAfter, 0))
		}
	})
	return own, taken
}

// beginAgain forgets a quest that is over and can be repeated by now.
func (book *Book) beginAgain(own Own, id string, now int64) Own {
	quest, saved := book.Quests[id], questOf(own.Quests, id)
	if quest == nil || saved == nil || !quest.CanRepeat || saved.State == Begun || numberOf(saved.Fields, fieldAgain) > now {
		return own
	}
	after := *own.Quests
	after.List = slices.DeleteFunc(slices.Clone(after.List), func(one character.Quest) bool { return one.Name == id })
	own.Quests = &after
	return own
}

// Find is something that a creature or a chest has only for those who need it.
type Find struct {
	// Part is one of the quest Quest. If it is empty, anybody finds the items who
	// does not have the first of them. Quest is then the name under which it is
	// saved that somebody has found it, for what one finds only once.
	Quest, Part string
	// IsKill: it counts creatures, and there is no item.
	IsKill bool
	// Items come together. All but the first are what was in it.
	Items []Given
}

// Given is a number of equal items.
type Given struct {
	Item  *items.Item
	Count int64
}

// Wants says whether a character finds something, or whether a creature counts
// for it.
func (book *Book) Wants(own *Own, find *Find) bool {
	if find.Part == "" {
		if find.IsKill || len(find.Items) == 0 {
			return false
		}
		item := find.Items[0].Item
		return (!item.IsFoundOnce() || find.Quest == "" || stateOf(own.Quests, find.Quest) == "") && !own.Carried.HasLike(item)
	}
	part := book.Part(find.Quest, find.Part)
	return part != nil && partState(own.Quests, find.Quest, find.Part) == Begun && part.missing(own, find.Quest) > 0 &&
		find.IsKill == (part.Kills > 0) && find.IsKill == (len(find.Items) == 0)
}

// Get gives a character what it finds, whatever that weighs, or counts a
// creature. It must want it. It fails only if that would be too much money.
func (book *Book) Get(own Own, find *Find, keys *items.NewKeys) (Own, bool) {
	if find.IsKill {
		own.Quests = change(own.Quests, find.Quest, func(one *character.Quest) {
			part := partOf(one, find.Part)
			part.Fields = withNumber(part.Fields, fieldKills, max(numberOf(part.Fields, fieldKills), 0)+1)
		})
		return own, true
	}
	after, isGiven := give(own.Carried, keys, find.Items)
	if !isGiven {
		return own, false
	}
	own.Carried = after
	if find.Part == "" && find.Quest != "" && find.Items[0].Item.IsFoundOnce() {
		own.Quests = change(own.Quests, find.Quest, func(one *character.Quest) { one.State = Completed })
	}
	return own, true
}

// NeedsMany says whether one find is not enough for a part.
func (book *Book) NeedsMany(find *Find) bool {
	part := book.Part(find.Quest, find.Part)
	return part != nil && len(find.Items) > 0 && part.needs() > find.Items[0].Count
}

// give adds items. It fails only if the character would have too much money.
func give(carried *items.Carried, keys *items.NewKeys, all []Given) (*items.Carried, bool) {
	for _, one := range all {
		if !one.Item.IsMoney() {
			carried = carried.Give(keys, one.Item, one.Count)
			continue
		}
		if carried.Money > items.MostMoney-one.Count {
			return nil, false
		}
		carried = carried.WithMoney(one.Count)
	}
	return carried, true
}

// JournalQuest is a quest that the character has begun. ID is only for the
// server.
type JournalQuest struct {
	ID, Name, State string
	Parts           []JournalPart
}

// JournalPart is a part that has begun. Inside is the ID of the part around it,
// if that has begun too.
type JournalPart struct {
	ID, Inside, Name, Text, State string
	// Need is there while the part is running, if it needs anything.
	Need *JournalNeed
}

// JournalNeed is what a part needs, and how many the player has.
type JournalNeed struct {
	IsKills     bool
	Name, Image string
	Count, Has  int64
}

// Journal is all that the player may know of its quests. Those that the world
// does not know are only kept.
func (book *Book) Journal(own *Own) []JournalQuest {
	if own.Quests == nil {
		return nil
	}
	var journal []JournalQuest
	for index := range own.Quests.List {
		saved := &own.Quests.List[index]
		quest := book.Quests[saved.Name]
		if quest == nil {
			continue
		}
		told := JournalQuest{ID: saved.Name, Name: quest.Name, State: saved.State}
		for index := range quest.Parts {
			part := &quest.Parts[index]
			begun := partOf(saved, part.ID)
			if begun == nil {
				continue
			}
			one := JournalPart{ID: part.ID, Name: part.Name, Text: part.Text, State: begun.State}
			if partOf(saved, part.Inside) != nil {
				one.Inside = part.Inside
			}
			if begun.State == Begun && part.needs() > 0 {
				one.Need = &JournalNeed{IsKills: part.Item == nil, Count: part.needs(), Has: part.has(own, saved.Name)}
				if part.Item != nil {
					view := book.Catalog.Look(part.Item.Item)
					one.Need.Name, one.Need.Image = cmp.Or(part.Item.Named, view.Name), cmp.Or(part.Item.Image, view.Image)
				}
			}
			told.Parts = append(told.Parts, one)
		}
		journal = append(journal, told)
	}
	return journal
}
