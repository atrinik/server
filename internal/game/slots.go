package game

import (
	"encoding/json"
	"fmt"
	"maps"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
)

// quickSlot is what a player has put into one: a spell, or an item that is the
// stack key, or of which there is none at the moment if that is 0.
type quickSlot struct {
	spell string
	item  *items.Item
	key   uint64
}

// SlotState is a quick slot as a player is told of it. It has the number of an
// Item or a Spell, or the Name and Image of an item that is used up. Empty has
// none of them.
type SlotState struct {
	Slot        uint8
	Item, Spell uint32
	Name, Image string
}

// usedUp is the name under which a used up item of a quick slot is saved. What
// is carried has its slot with it.
func usedUp(slot int) string { return fmt.Sprintf("quick_slot.%d", slot) }

type savedKind struct {
	Definition string       `json:"definition"`
	Fields     saved.Fields `json:"fields,omitempty"`
}

// bringSlots makes the quick slots ready as they were saved. If two things are in
// one, the first counts.
func (game *Game) bringSlots(one *character) {
	hero := one.hero
	if one.state.Spells != nil {
		for _, spell := range one.state.Spells.List {
			if slot := spell.QuickSlot; slot > 0 && slot <= saved.QuickSlots && hero.quick[slot].isEmpty() {
				hero.quick[slot].spell = spell.Name
			}
		}
	}
	carried := one.carried
	for index := range one.carried.Stacks {
		stack := &one.carried.Stacks[index]
		slot := stack.QuickSlot
		switch {
		case slot == 0:
		case slot > saved.QuickSlots || !hero.quick[slot].isEmpty():
			carried = carried.PutInSlot(stack.Key, 0)
		default:
			hero.quick[slot] = quickSlot{item: stack.Item, key: stack.Key}
		}
	}
	one.carried = carried
	if one.state.Self == nil {
		return
	}
	for slot := range hero.quick {
		text, _ := one.state.Self.Fields[usedUp(slot)].(string)
		if slot == 0 || text == "" || !hero.quick[slot].isEmpty() {
			continue
		}
		var kind savedKind
		if json.Unmarshal([]byte(text), &kind) == nil && kind.Definition != "" {
			hero.quick[slot].item = game.options.World.Items().Item(kind.Definition, kind.Fields)
		}
	}
}

func (slot *quickSlot) isEmpty() bool { return *slot == quickSlot{} }

// keepSlots follows what has become of the items in quick slots.
func (game *Game) keepSlots(one *character) {
	hero := one.hero
	if hero.slotted == one.carried {
		return
	}
	now := hero.quick
	for slot := range now {
		if now[slot].spell == "" {
			now[slot].key = 0
		}
	}
	for index := range one.carried.Stacks {
		if stack := &one.carried.Stacks[index]; stack.QuickSlot > 0 {
			now[stack.QuickSlot] = quickSlot{item: stack.Item, key: stack.Key}
		}
	}
	for slot := range now {
		item := now[slot].item
		if item == nil || now[slot].key != 0 {
			continue
		}
		if one.carried.HasInSlot(item) {
			now[slot] = quickSlot{} // They have joined others in another slot.
		} else if key := one.carried.AnotherLike(item); key != 0 {
			one.carried = one.carried.PutInSlot(key, uint8(slot))
			now[slot] = quickSlot{item: one.carried.Find(key).Item, key: key}
		} else if !item.IsIdentified() && !item.IsUnusable() {
			now[slot] = quickSlot{} // Another one like it could show that they are the same.
		}
	}
	hero.slotted = one.carried
	hero.changeSlots(one, &now)
}

// changeSlots takes over new quick slots, and notes what is to be saved of them.
func (hero *hero) changeSlots(one *character, now *[saved.QuickSlots + 1]quickSlot) {
	if *now == hero.quick {
		return
	}
	hero.quick = *now
	hero.quickVersion++
	var before saved.Fields
	if one.state.Self != nil {
		before = one.state.Self.Fields
	}
	after := maps.Clone(before)
	if after == nil {
		after = saved.Fields{}
	}
	for slot := 1; slot < len(now); slot++ {
		delete(after, usedUp(slot))
		if one := &now[slot]; one.item != nil && one.key == 0 {
			definition, fields := one.item.Saved()
			if text, err := json.Marshal(savedKind{definition, fields}); err == nil {
				after[usedUp(slot)] = string(text)
			}
		}
	}
	if maps.Equal(before, after) {
		return
	}
	self := saved.Self{At: saved.Place(one.position())}
	if one.state.Self != nil {
		self = *one.state.Self
	}
	if self.Fields = after; len(after) == 0 {
		self.Fields = nil
	}
	one.state.Self = &self
}

// setQuickSlot puts something into a quick slot. It leaves the one that it was
// in before.
func (game *Game) setQuickSlot(one *character, request *Request, key uint64) items.Refusal {
	hero, slot := one.hero, request.Quick
	if slot == 0 || slot > saved.QuickSlots {
		return items.NotPossible
	}
	spell := ""
	if request.Spell != 0 {
		if spells := one.own.spells; int64(request.Spell) <= int64(len(spells)) {
			spell = spells[request.Spell-1]
		}
		if !one.knows(spell) {
			return items.Gone
		}
		key = 0
	} else if request.Item != 0 && one.carried.Find(key) == nil {
		return items.Gone
	} else if request.Item == 0 {
		key = 0
	}
	one.putSpellInSlot(spell, slot)
	now := hero.quick
	for index := range now {
		if spell != "" && now[index].spell == spell || key != 0 && now[index].key == key {
			now[index] = quickSlot{}
		}
	}
	one.carried = one.carried.PutInSlot(key, slot)
	now[slot] = quickSlot{spell: spell}
	if key != 0 {
		now[slot] = quickSlot{item: one.carried.Find(key).Item, key: key}
	}
	hero.changeSlots(one, &now)
	return items.None
}

// putSpellInSlot notes which spell is in a slot. Empty is none.
func (one *character) putSpellInSlot(spell string, slot uint8) {
	if one.state.Spells == nil {
		return
	}
	var after *saved.Spells
	for index, known := range one.state.Spells.List {
		into := known.QuickSlot
		if known.Name == spell {
			into = slot
		} else if into == slot {
			into = 0
		}
		if into == known.QuickSlot {
			continue
		}
		if after == nil {
			after = &saved.Spells{List: append([]saved.Spell(nil), one.state.Spells.List...)}
		}
		after.List[index].QuickSlot = into
	}
	if after != nil {
		one.state.Spells = after
	}
}

// tellSlots tells of quick slots that are different.
func (game *Game) tellSlots(one *character, own *OwnState) {
	hero, told := one.hero, &one.own
	if !own.IsStart && told.slotsVersion == hero.quickVersion {
		return
	}
	told.slotsVersion = hero.quickVersion
	for slot := 1; slot < len(hero.quick); slot++ {
		state := SlotState{Slot: uint8(slot)}
		switch now := &hero.quick[slot]; {
		case now.spell != "":
			if game.options.World.Items().Spell(now.spell) == nil {
				break // It is kept, and the world may know it again.
			}
			state.Spell = told.spell(now.spell)
		case now.key != 0:
			for index := range one.holding.stacks {
				if one.holding.stacks[index].stack.Key == now.key {
					state.Item = one.holding.stacks[index].id
				}
			}
		case now.item != nil && !now.item.IsUnusable():
			view := (&items.Stack{Item: now.item, Count: 1}).View()
			state.Name, state.Image = view.Name, view.Image
		}
		if before := told.slots[slot]; state != before && (before != SlotState{} || state != SlotState{Slot: uint8(slot)}) {
			told.slots[slot] = state
			own.Slots = append(own.Slots, state)
		}
	}
}
