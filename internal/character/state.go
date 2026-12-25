// Package character has everything that is saved of a character, whether or not
// something in the game uses it yet. Names that the world does not know are kept.
package character

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"unicode/utf8"
)

// QuickSlots is how many quick slots there are. They count from 1, and 0 is none.
const QuickSlots = 32

// State is all that is saved, in parts. A part that is nil is empty. Nobody may
// change a part after it was put here, because copies share it: whoever changes
// something makes a new part.
type State struct {
	Self    *Self
	Skills  *Skills
	Spells  *Spells
	Items   *Items
	Quests  *Quests
	Effects *Effects
}

// Fields are further values by name: a bool, a string or a json.Number. A name
// is one of those that the world gives its fields, if it has one.
type Fields map[string]any

// Tile is a tile of the world.
type Tile struct {
	Plane string `json:"plane"`
	Level int32  `json:"level"`
	X     int64  `json:"x"`
	Y     int64  `json:"y"`
}

// Place is a position in the world. X and Y count 1/1024 tile.
type Place struct {
	Plane string `json:"plane"`
	Level int32  `json:"level"`
	X     int32  `json:"x"`
	Y     int32  `json:"y"`
}

// Self is what there is once.
type Self struct {
	At Place `json:"at"`
	// Facing has 256 steps for a full turn: 0 is north, 64 east.
	Facing uint8 `json:"facing"`
	// Safe is where the character wakes up after dying, or nil for the start.
	Safe *Place `json:"safe,omitempty"`
	// Health and Mana are in thousandths. Nil is as much as there can be, and
	// for Food as much as a new character has.
	Health *int64 `json:"health,omitempty"`
	Mana   *int64 `json:"mana,omitempty"`
	Food   *int64 `json:"food,omitempty"`
	// Money is worth so many copper coins.
	Money int64 `json:"money,omitempty"`
	// Rooms are the hidden rooms that the player has found, each by one of its
	// tiles, because the world counts them anew each time it changes.
	Rooms  []Tile `json:"rooms,omitempty"`
	Fields Fields `json:"fields,omitempty"`
}

// Skills are those that the character has learned.
type Skills struct {
	List []Skill `json:"list"`
}

// Skill is one skill.
type Skill struct {
	Name       string `json:"name"`
	Experience int64  `json:"experience,omitempty"`
	QuickSlot  uint8  `json:"quick_slot,omitempty"`
	Fields     Fields `json:"fields,omitempty"`
}

// Spells are those that the character knows.
type Spells struct {
	List []Spell `json:"list"`
}

// Spell is one spell.
type Spell struct {
	Name      string `json:"name"`
	QuickSlot uint8  `json:"quick_slot,omitempty"`
	Fields    Fields `json:"fields,omitempty"`
}

// Items are those that the character has.
type Items struct {
	List []Item `json:"list"`
}

// Item is a stack of equal items.
type Item struct {
	// Definition is its name in the world.
	Definition string `json:"definition"`
	Count      int64  `json:"count"`
	// Slot is where it is worn, or which bag slot it is in. Empty is carried.
	Slot      string `json:"slot,omitempty"`
	QuickSlot uint8  `json:"quick_slot,omitempty"`
	// Fields has what differs from the definition: its quality, the text of a
	// book, a name that a player gave to it, whether it is locked, and so on.
	Fields Fields `json:"fields,omitempty"`
}

// Quests are those that the character has begun, and those that are over.
type Quests struct {
	List   []Quest `json:"list"`
	Fields Fields  `json:"fields,omitempty"`
}

// Quest is one quest. Its Fields have, for example, when it can be done again.
type Quest struct {
	Name   string      `json:"name"`
	State  string      `json:"state"`
	Parts  []QuestPart `json:"parts,omitempty"`
	Fields Fields      `json:"fields,omitempty"`
}

// QuestPart is a part of a quest. Its Fields have, for example, how many
// creatures were beaten.
type QuestPart struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Fields Fields `json:"fields,omitempty"`
}

// Effects are what is the matter with the character for a while, or for good.
type Effects struct {
	List []Effect `json:"list"`
}

// Effect is one effect.
type Effect struct {
	Name     string `json:"name"`
	Strength int64  `json:"strength,omitempty"`
	// Left is how many milliseconds of playing are left, or nil if it does not
	// end by itself.
	Left   *int64 `json:"left_ms,omitempty"`
	Fields Fields `json:"fields,omitempty"`
}

// Part names a part of a State.
type Part string

// The names of the parts, as they are saved.
const (
	PartSelf    Part = "self"
	PartSkills  Part = "skills"
	PartSpells  Part = "spells"
	PartItems   Part = "items"
	PartQuests  Part = "quests"
	PartEffects Part = "effects"
)

// Parts are all parts.
var Parts = [...]Part{PartSelf, PartSkills, PartSpells, PartItems, PartQuests, PartEffects}

// Set is a set of parts, with a bit for each index in Parts.
type Set uint8

// All has every part.
const All = Set(1<<len(Parts) - 1)

// Changed returns the parts that are not the very ones of an earlier state.
func (state *State) Changed(since *State) Set {
	var changed Set
	for index, differs := range [...]bool{
		state.Self != since.Self, state.Skills != since.Skills, state.Spells != since.Spells,
		state.Items != since.Items, state.Quests != since.Quests, state.Effects != since.Effects,
	} {
		if differs {
			changed |= 1 << index
		}
	}
	return changed
}

// Encode calls write for each part in the set. Nil means that the part is empty.
func (state *State) Encode(parts Set, write func(Part, []byte) error) error {
	if err := state.Check(); err != nil {
		return err
	}
	for index, value := range [...]any{state.Self, state.Skills, state.Spells, state.Items, state.Quests, state.Effects} {
		if parts&(1<<index) == 0 {
			continue
		}
		data, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("the part %q cannot be written: %w", Parts[index], err)
		}
		if string(data) == "null" {
			data = nil
		}
		if err := write(Parts[index], data); err != nil {
			return err
		}
	}
	return nil
}

// Decode adds a part that was read. It refuses whatever this server would lose
// by writing the part again.
func (state *State) Decode(part Part, data []byte) error {
	var err error
	switch part {
	case PartSelf:
		state.Self, err = decode[Self](data)
	case PartSkills:
		state.Skills, err = decode[Skills](data)
	case PartSpells:
		state.Spells, err = decode[Spells](data)
	case PartItems:
		state.Items, err = decode[Items](data)
	case PartQuests:
		state.Quests, err = decode[Quests](data)
	case PartEffects:
		state.Effects, err = decode[Effects](data)
	default:
		return errors.New("a part has an unknown name")
	}
	if err == nil {
		err = state.Check()
	}
	if err != nil {
		// What is in there is nobody's business.
		return fmt.Errorf("the part %q cannot be read", part)
	}
	return nil
}

func decode[Value any](data []byte) (*Value, error) {
	reader := json.NewDecoder(bytes.NewReader(data))
	reader.DisallowUnknownFields()
	reader.UseNumber()
	var value *Value
	if err := reader.Decode(&value); err != nil {
		return nil, err
	}
	if _, err := reader.Token(); value == nil || !errors.Is(err, io.EOF) {
		return nil, errors.New("there is nothing, or something more")
	}
	return value, nil
}

var errState = errors.New("a character cannot be like this")

// Check finds what no character can have. Names that nobody knows are fine.
func (state *State) Check() error {
	good := true
	check := func(name string, quickSlot uint8, fields Fields) {
		good = good && name != "" && utf8.ValidString(name) && quickSlot <= QuickSlots && fields.isGood()
	}
	if self := state.Self; self != nil {
		check(self.At.Plane, 0, self.Fields)
		if self.Safe != nil {
			check(self.Safe.Plane, 0, nil)
		}
		for _, room := range self.Rooms {
			check(room.Plane, 0, nil)
		}
	}
	if state.Skills != nil {
		for _, one := range state.Skills.List {
			check(one.Name, one.QuickSlot, one.Fields)
		}
	}
	if state.Spells != nil {
		for _, one := range state.Spells.List {
			check(one.Name, one.QuickSlot, one.Fields)
		}
	}
	if state.Items != nil {
		for _, one := range state.Items.List {
			check(one.Definition, one.QuickSlot, one.Fields)
			good = good && one.Count > 0 && utf8.ValidString(one.Slot)
		}
	}
	if state.Quests != nil {
		good = good && state.Quests.Fields.isGood()
		for _, one := range state.Quests.List {
			check(one.Name, 0, one.Fields)
			check(one.State, 0, nil)
			for _, part := range one.Parts {
				check(part.Name, 0, part.Fields)
				check(part.State, 0, nil)
			}
		}
	}
	if state.Effects != nil {
		for _, one := range state.Effects.List {
			check(one.Name, 0, one.Fields)
			good = good && (one.Left == nil || *one.Left >= 0)
		}
	}
	if !good {
		return errState
	}
	return nil
}

func (fields Fields) isGood() bool {
	for name, value := range fields {
		if name == "" || !utf8.ValidString(name) {
			return false
		}
		switch value := value.(type) {
		case bool:
		case string:
			if !utf8.ValidString(value) {
				return false
			}
		case json.Number:
			if !json.Valid([]byte(value)) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Knows says whether a spell is among them. Without any they are nil.
func (spells *Spells) Knows(name string) bool {
	return spells != nil && slices.ContainsFunc(spells.List, func(known Spell) bool { return known.Name == name })
}

// With returns the spells and one more. Those from before stay as they are.
func (spells *Spells) With(name string) *Spells {
	after := &Spells{}
	if spells != nil {
		after.List = slices.Clone(spells.List)
	}
	after.List = append(after.List, Spell{Name: name})
	return after
}
