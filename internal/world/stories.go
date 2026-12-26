package world

import (
	"fmt"

	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/trade"
	"github.com/seraphinastudios/tilewright-world/go/twpack"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

// Trades are what characters offer, by the names in Creature.Trade. The caller
// must not change them.
func (world *World) Trades() map[string]*trade.Trade { return world.trades }

// Stories are all quests and talks. The caller must not change them.
func (world *World) Stories() *story.Book { return world.stories }

// readStories reads what people say, and the quests.
func (surveyor *surveyor) readStories() error {
	book := &story.Book{Quests: make(map[string]*story.Quest), Talks: make(map[string]*story.Talk), Triggers: make(map[string]*story.Trigger)}
	surveyor.world.stories = book
	for row, err := range surveyor.pack.DefinitionsOfType(surveyor.ctx, "quest") {
		if err != nil {
			return err
		}
		if book.Quests[row.ID], err = story.ReadQuest([]byte(row.Document)); err != nil {
			return fmt.Errorf("the quest %q cannot be read: %w", row.ID, err)
		}
	}
	for row, err := range surveyor.pack.DefinitionsOfType(surveyor.ctx, "dialogue") {
		if err != nil {
			return err
		}
		if book.Talks[row.ID], err = story.ReadTalk([]byte(row.Document)); err != nil {
			return fmt.Errorf("the talk %q cannot be read: %w", row.ID, err)
		}
	}
	for row, err := range surveyor.pack.DefinitionsOfType(surveyor.ctx, "trigger") {
		if err != nil {
			return err
		}
		if book.Triggers[row.ID], err = story.ReadTrigger([]byte(row.Document)); err != nil {
			return fmt.Errorf("the trigger %q cannot be read: %w", row.ID, err)
		}
	}
	surveyor.world.trades = make(map[string]*trade.Trade)
	for row, err := range surveyor.pack.DefinitionsOfType(surveyor.ctx, "trade") {
		if err != nil {
			return err
		}
		if surveyor.world.trades[row.ID], err = trade.Read([]byte(row.Document)); err != nil {
			return fmt.Errorf("the trade %q cannot be read: %w", row.ID, err)
		}
	}
	surveyor.world.marks = make(map[mark]map[twpiece.Tile][]int)
	book.Marks(func(layer, named string) { surveyor.world.marks[mark{layer, named}] = make(map[twpiece.Tile][]int) })
	return book.Check()
}

// prepareTrades gets the trades ready. The items have to be there.
func (surveyor *surveyor) prepareTrades() error {
	if err := surveyor.world.stories.CheckSpells(); err != nil {
		return err
	}
	for name, trade := range surveyor.world.trades {
		if err := trade.Prepare(surveyor.world.stories); err != nil {
			return fmt.Errorf("the trade %q: %w", name, err)
		}
	}
	return nil
}

// addMentioned adds what is an item only because a story or a trade says so.
func (surveyor *surveyor) addMentioned(definitions map[string]items.Definition) error {
	var failed error
	visit := func(id string, isInside bool) {
		if _, isKnown := definitions[id]; isKnown || failed != nil {
			return
		}
		found, err := surveyor.definition(id)
		if err != nil {
			failed = fmt.Errorf("an item of a story: %w", err)
			return
		}
		if found.fields.text("kind") == "event" {
			if !isInside {
				failed = fmt.Errorf("%q, which a story needs, is no item", id)
			}
			return
		}
		all := found.fields.clone()
		if all.text("group") == "" {
			all["group"] = "materials"
		}
		definitions[id] = items.Definition{All: items.Fields(all), Own: items.Fields(found.own)}
	}
	surveyor.world.stories.Items(visit)
	for _, trade := range surveyor.world.trades {
		trade.Items(func(id string) { visit(id, false) })
	}
	return failed
}

// findTalk finds out what a creature says.
func (surveyor *surveyor) findTalk(creature *Creature, object *twpack.Object) error {
	for index := range object.Inventory {
		inside, err := surveyor.judgeObject(&object.Inventory[index])
		if err != nil {
			return err
		}
		own := inside.fields
		if talk := own.text("event.dialogue"); own.text("kind") == "event" && own.text("event.trigger") == "say" && talk != "" {
			if surveyor.world.stories.Talks[talk] == nil {
				return fmt.Errorf("the talk %q is missing", talk)
			}
			if surveyor.world.stories.Speaks(talk) {
				creature.Talk, creature.Option = talk, own.text("event.option")
			}
			if creature.Trade = own.text("event.trade"); creature.Trade != "" && surveyor.world.trades[creature.Trade] == nil {
				return fmt.Errorf("the trade %q is missing", creature.Trade)
			}
			return nil
		}
	}
	return nil
}

// finds reads what somebody finds only if they need it. The objects for that are
// a quest with its parts in it, or one that holds the items itself.
func (surveyor *surveyor) finds(object *twpack.Object) ([]story.Find, error) {
	outer, err := surveyor.judgeObject(object)
	if err != nil {
		return nil, err
	}
	quest := outer.fields.text("name")
	if outer.fields.text("quest.kind") == "item_drop" {
		if surveyor.world.stories.Quests[quest] != nil {
			return nil, fmt.Errorf("what one finds once has the name of the quest %q", quest)
		}
		return surveyor.findsIn(object, story.Find{Quest: quest})
	}
	var finds []story.Find
	book := surveyor.world.stories
	for index := range object.Inventory {
		inside, err := surveyor.judgeObject(&object.Inventory[index])
		if err != nil {
			return nil, err
		}
		part := book.Part(quest, inside.fields.text("name"))
		if part == nil {
			return nil, fmt.Errorf("the quest %q or its part %q is missing", quest, inside.fields.text("name"))
		}
		find := story.Find{Quest: quest, Part: part.ID}
		if inside.fields.text("quest.kind") == "kill" {
			find.IsKill = true
			finds = append(finds, find)
			continue
		}
		found, err := surveyor.findsIn(&object.Inventory[index], find)
		if err != nil {
			return nil, err
		}
		for _, one := range found {
			if part.Item == nil || !one.Items[0].Item.IsCalled(part.Item.Item, part.Item.Named) {
				return nil, fmt.Errorf("the part %q of the quest %q does not need what one finds for it", part.ID, quest)
			}
			if stack := (items.Stack{Item: one.Items[0].Item, Count: 1}); part.Item.Image == "" {
				part.Item.Image = stack.View().Image
			}
		}
		finds = append(finds, found...)
	}
	return finds, nil
}

// findsIn makes a find of each object in another.
func (surveyor *surveyor) findsIn(object *twpack.Object, find story.Find) ([]story.Find, error) {
	var finds []story.Find
	for index := range object.Inventory {
		one := find
		var err error
		if one.Items, err = surveyor.given(&object.Inventory[index]); err != nil {
			return nil, err
		}
		if len(one.Items) == 0 {
			continue
		}
		if find.Part != "" {
			one.Items[0].Item = one.Items[0].Item.OfQuest()
		}
		finds = append(finds, one)
	}
	return finds, nil
}

// given returns the item that an object is, and what is in it.
func (surveyor *surveyor) given(object *twpack.Object) ([]story.Given, error) {
	judged, err := surveyor.judgeObject(object)
	if err != nil {
		return nil, err
	}
	own := judged.fields
	count := int64(own.whole("count", 1))
	if own.text("kind") == "event" {
		return nil, nil // It says what happens with the item around it.
	}
	if own.text("kind") == "money" {
		return []story.Given{{Item: surveyor.world.items.Money(), Count: count * int64(own.whole("price", 1))}}, nil
	}
	item, err := surveyor.item(object)
	if err != nil {
		return nil, err
	}
	all := []story.Given{{Item: item.Identified(), Count: count}}
	for index := range object.Inventory {
		inside, err := surveyor.given(&object.Inventory[index])
		if err != nil {
			return nil, err
		}
		all = append(all, inside...)
	}
	return all, nil
}

// checkMove says whether somebody can stand where a story sends them, apart from
// doors and barriers, which can change.
func (world *World) checkMove(plane string, level int32, x, y int64) error {
	if x != int64(int32(x)) || y != int64(int32(y)) || !world.Level(plane, level).Cell(x, y).Ground || world.Level(plane, level).Cell(x, y).Solid {
		return fmt.Errorf("a story sends somebody to %d,%d on level %d of %q, where nobody can stand", x, y, level, plane)
	}
	return nil
}
