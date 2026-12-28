package world

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/story"
	"github.com/seraphinastudios/tilewright-world/go/twpack"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

// Held is a stack of items as the world has it.
type Held struct {
	Item  *items.Item
	Count int64
	// IsFixed: it can be looked at in its chest, but nobody can take it.
	IsFixed bool
}

// Loose is a stack that lies on the ground.
type Loose struct {
	At Position
	Held
	// Trigger is for picking it up, or nil.
	Trigger *story.Trigger
}

// Chest is something that can be opened and stays where it is: a chest, a
// shelf, a desk.
type Chest struct {
	At     Position
	Facing uint8
	// Look is for World.Look.
	Look     uint16
	IsCorpse bool
	// Key is the name of its lock, or empty. IsShut: no key opens it.
	Key    string
	IsShut bool
	// MostGrams is how much it can hold, or 0 for any amount.
	MostGrams int64
	// Holds is always in it, and Treasures are made anew each time.
	Holds     []Held
	Treasures []Treasure
	// Finds are what only those find in it who need it.
	Finds []story.Find
}

// Treasure is a treasure list with the level to use it for.
type Treasure struct {
	List  string
	Level int64
	// IsFixed: what it gives can only be looked at.
	IsFixed bool
}

// Items are the definitions of items.
func (world *World) Items() *items.Catalog { return world.items }

// Chests are all chests, always in the same order. The caller must not change
// them.
func (world *World) Chests() []Chest { return world.chests }

// Loose are all items that lie on the ground, always in the same order. The
// caller must not change them.
func (world *World) Loose() []Loose { return world.loose }

// ItemLooks says what others see of worn items. It is nil in a world that says
// nothing about it.
func (world *World) ItemLooks() *items.Looks { return world.itemLooks }

// readItemLooks reads what the pictures of items look like when they are worn.
func (surveyor *surveyor) readItemLooks() error {
	for row, err := range surveyor.pack.DefinitionsOfType(surveyor.ctx, "item_looks") {
		if err != nil {
			return err
		}
		var document struct {
			Fields struct {
				Colours []struct {
					Name   string `json:"name"`
					Colour string `json:"colour"`
					Group  string `json:"group"`
				} `json:"colours"`
				Pictures []struct {
					Picture string `json:"picture"`
					items.WornLook
				} `json:"pictures"`
			} `json:"fields"`
		}
		if err := json.Unmarshal([]byte(row.Document), &document); err != nil || surveyor.world.itemLooks != nil {
			return errors.Join(errors.New("what worn items look like cannot be read, or is there twice"), err)
		}
		colours := make(map[string]items.Tint)
		for _, one := range document.Fields.Colours {
			digits, hasSign := strings.CutPrefix(one.Colour, "#")
			value, err := strconv.ParseUint(digits, 16, 24)
			if _, isKnown := colours[one.Name]; err != nil || !hasSign || len(digits) != 6 || isKnown {
				return errors.New("a colour of worn items is none, or is there twice")
			}
			colours[one.Name] = items.NewTint(items.ColourIsSet|items.Colour(value), one.Group)
		}
		pictures := make(map[string]items.WornLook)
		for _, one := range document.Fields.Pictures {
			if _, isKnown := pictures[one.Picture]; isKnown {
				return errors.New("a picture of worn items is there twice")
			}
			pictures[one.Picture] = one.WornLook
		}
		if surveyor.world.itemLooks, err = items.NewLooks(colours, pictures); err != nil {
			return err
		}
	}
	return surveyor.world.itemLooks.CheckPots(surveyor.world.items)
}

// readItems reads the definitions of items, and those of treasure.
func (surveyor *surveyor) readItems() error {
	definitions := make(map[string]items.Definition)
	for row, err := range surveyor.pack.DefinitionsOfType(surveyor.ctx, "proto") {
		if err != nil {
			return err
		}
		found, err := surveyor.definition(row.ID)
		if err != nil {
			return err
		}
		switch kind := found.fields.text("kind"); {
		case found.fields.text("group") != "", kind == "money", kind == "wealth", kind == "trap", kind == "spell", kind == "spell_bullet":
			definitions[row.ID] = items.Definition{All: items.Fields(found.fields), Own: items.Fields(found.own)}
		}
	}
	if err := surveyor.addMentioned(definitions); err != nil {
		return err
	}
	lists := make(map[string]*items.List)
	for row, err := range surveyor.pack.DefinitionsOfType(surveyor.ctx, "treasure_list") {
		if err != nil {
			return err
		}
		var document struct {
			Fields *items.List `json:"fields"`
		}
		if err := json.Unmarshal([]byte(row.Document), &document); err != nil || document.Fields == nil {
			return errors.Join(errors.New("a treasure list cannot be read"), err)
		}
		lists[row.ID] = document.Fields
	}
	materials := make(map[string]int64)
	for row, err := range surveyor.pack.DefinitionsOfType(surveyor.ctx, "material") {
		if err != nil {
			return err
		}
		var document struct {
			Fields struct {
				Quality int64 `json:"quality_percent"`
			} `json:"fields"`
		}
		if err := json.Unmarshal([]byte(row.Document), &document); err != nil {
			return err
		}
		materials[row.ID] = document.Fields.Quality
	}
	var err error
	surveyor.world.items, err = items.NewCatalog(definitions, lists, materials)
	surveyor.world.stories.Catalog = surveyor.world.items
	return err
}

// looksOnly are fields of an object that say how it lies there, and nothing
// about the item.
var looksOnly = map[string]bool{
	"offset_x": true, "offset_y": true, "scale": true, "scale_x": true, "scale_y": true, "rotation_degrees": true, "direction": true, "opacity": true,
	"count": true, "kind": true, "layer": true, "is_animated": true, "animation_step_seconds": true, "cannot_be_picked_up": true,
	"shows_only_from_its_side": true, "blocks_teleport": true, "blocks_movement": true, "blocks_view": true, "actions_until_gone": true,
}

// held returns the item that an object is, or nothing if nobody can have it.
func (surveyor *surveyor) held(object *twpack.Object, own fields) (*Held, error) {
	if own.flag("is_unpaid") || own.flag("is_hidden_from_players") || own.flag("is_invisible") || own.flag("is_quest_item") {
		return nil, nil // Those of a quest are given by it.
	}
	count := int64(own.whole("count", 1))
	if own.text("kind") == "money" {
		return &Held{surveyor.world.items.Money(), count * int64(own.whole("price", 1)), own.flag("cannot_be_picked_up")}, nil
	}
	if own.text("group") == "" {
		return nil, nil
	}
	item, err := surveyor.item(object)
	if err != nil {
		return nil, err
	}
	return &Held{item, count, own.flag("cannot_be_picked_up")}, nil
}

// item returns what an object is with all that differs from its definition.
func (surveyor *surveyor) item(object *twpack.Object) (*items.Item, error) {
	id, err := surveyor.text(object.Proto)
	if err != nil {
		return nil, err
	}
	changes, err := surveyor.changes(object)
	if err != nil {
		return nil, err
	}
	differs := character.Fields{}
	for name, value := range changes {
		switch value := value.(type) {
		case bool, string:
			differs[name] = value
		case float64:
			differs[name] = json.Number(strconv.FormatFloat(value, 'f', -1, 64))
		}
		if looksOnly[name] {
			delete(differs, name)
		}
	}
	return surveyor.world.items.Item(id, differs), nil
}

// addItem reads a chest or a loose item.
func (surveyor *surveyor) addItem(at twpiece.Position, object *twpack.Object, own fields, zone levelZone) error {
	place := Position{Plane: at.Plane, Level: at.Layer,
		X: middle(at.CX*ChunkTiles + int64(object.Tile)%ChunkTiles), Y: middle(at.CY*ChunkTiles + int64(object.Tile)/ChunkTiles)}
	if own.text("kind") != "container" || !own.flag("cannot_be_picked_up") {
		found, err := surveyor.held(object, own)
		if found != nil && !found.IsFixed {
			surveyor.world.loose = append(surveyor.world.loose, Loose{At: place, Held: *found})
		}
		return err
	}
	if own.flag("is_unpaid") || own.flag("is_hidden_from_players") || own.flag("is_invisible") || own.number("bag.weight_percent") > 0 {
		return nil // Goods of a shop, and bags that are only shown.
	}
	chest := Chest{At: place, Facing: facings[own.text("direction")], IsCorpse: own.text("container.kind") == "corpse", Key: own.text("key"),
		MostGrams: int64(max(own.number("container.max_weight_kg"), 0) * 1000)}
	look := Look{Name: own.text("name"), Image: own.text("image"), Animation: own.text("animation")}
	if !own.flag("is_animated") && !own.flag("has_directions") {
		look.Animation = ""
	}
	var err error
	if chest.Look, err = surveyor.look(look); err != nil {
		return err
	}
	for index := range object.Inventory {
		inside := &object.Inventory[index]
		judged, err := surveyor.judgeObject(inside)
		if err != nil {
			return err
		}
		switch own := judged.fields; own.text("kind") {
		case "quest":
			finds, err := surveyor.finds(inside)
			if err != nil {
				return err
			}
			chest.Finds = append(chest.Finds, finds...)
		case "event":
			// What a script does there is not built yet, so nobody gets in.
			chest.IsShut = chest.IsShut || judged.fields.text("event.does") == ""
		case "treasure":
			level := own.whole("treasure.chest_level", 0)
			if level == 0 {
				level = own.whole("container.treasure_level", 0)
			}
			if level == 0 {
				if level, err = surveyor.difficulty(zone); err != nil {
					return err
				}
			}
			chest.Treasures = append(chest.Treasures, Treasure{own.text("treasure.list"), int64(level), own.flag("cannot_be_picked_up")})
		default:
			found, err := surveyor.held(inside, own)
			if err != nil {
				return err
			}
			if found != nil {
				chest.Holds = append(chest.Holds, *found)
			}
		}
	}
	surveyor.world.chests = append(surveyor.world.chests, chest)
	return nil
}

// facings says where something faces, with 256 steps for a full turn.
var facings = map[string]uint8{"north": 0, "northeast": 32, "east": 64, "southeast": 96, "south": 128, "southwest": 160, "west": 192, "northwest": 224}
