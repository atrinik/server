package world

import (
	"errors"
	"fmt"
	"slices"

	"github.com/atrinik/server/internal/story"
	"github.com/seraphinastudios/tilewright-world/go/twpack"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

// mark is a kind of thing that an item can be used on.
type mark struct{ layer, name string }

// Reached lists the triggers for whoever gets to a tile. No player may ever learn
// where there are any.
func (level *Level) Reached(x, y int64) []*story.Trigger {
	area, index := level.area(x, y)
	if area == nil || area.reaches == nil {
		return nil
	}
	return area.reaches[index]
}

// IsThere says whether a thing with this layer and name is on a tile, and shown to
// a player who has found these hidden rooms. It knows only those that some trigger
// asks for.
func (world *World) IsThere(layer, name, plane string, level int32, x, y int64, found []int) bool {
	shown := world.marks[mark{layer, name}][twpiece.Tile{Plane: plane, Layer: level, X: x, Y: y}]
	return slices.ContainsFunc(shown, func(room int) bool { return room == ordinary || slices.Contains(found, room) }) &&
		world.IsKnown(plane, level, x, y, found)
}

// addShownMarks notes which pieces show the things that items are used on. The
// tile alone does not say it: one that nobody can stand on belongs to no room, even
// in the middle of one.
func (world *World) addShownMarks() error {
	pieces := make(map[Name]*twpiece.Piece)
	for _, tiles := range world.marks {
		for tile := range tiles {
			for _, placed := range world.chunks[twpiece.Position{Plane: tile.Plane, Layer: tile.Layer, CX: tile.X >> chunkBits, CY: tile.Y >> chunkBits}] {
				piece := pieces[placed.name]
				if piece == nil {
					var err error
					if piece, err = twpiece.Decode(world.pieces[placed.name].Plain); err != nil {
						return err
					}
					pieces[placed.name] = piece
				}
				if hasGround(piece, uint16(tile.Y&chunkMask*ChunkTiles+tile.X&chunkMask)) {
					tiles[tile] = append(tiles[tile], placed.room)
				}
			}
		}
	}
	return nil
}

// checkMarks finds names that no thing has, because they are misspelled.
func (world *World) checkMarks() error {
	for mark, tiles := range world.marks {
		if len(tiles) == 0 {
			return fmt.Errorf("an item is used on %q in the layer %q, and there is no such thing", mark.name, mark.layer)
		}
	}
	return nil
}

func (surveyor *surveyor) define(all, own fields) *definition {
	made := &definition{fields: all, own: own, verdict: surveyor.judge(all)}
	// Nobody can use anything on what nobody sees.
	if !all.flag("is_invisible") && !all.flag("is_hidden_from_players") && !all.flag("is_secret") {
		made.marked = surveyor.world.marks[mark{all.text("layer"), all.text("name")}]
	}
	return made
}

func (found *definition) mark(at twpiece.Position, tile int) {
	if found.marked != nil {
		found.marked[twpiece.Tile{Plane: at.Plane, Layer: at.Layer, X: at.CX*ChunkTiles + int64(tile)%ChunkTiles, Y: at.CY*ChunkTiles + int64(tile)/ChunkTiles}] = nil
	}
}

// triggersOf lists the triggers that a thing starts.
func (surveyor *surveyor) triggersOf(object *twpack.Object) ([]*story.Trigger, error) {
	var triggers []*story.Trigger
	for index := range object.Inventory {
		inside, err := surveyor.judgeObject(&object.Inventory[index])
		if err != nil {
			return nil, err
		}
		name := inside.fields.text("event.does")
		if inside.fields.text("kind") != "event" || name == "" {
			continue
		}
		trigger := surveyor.world.stories.Triggers[name]
		if trigger == nil {
			return nil, fmt.Errorf("the trigger %q is missing", name)
		}
		// Using an item goes by its definition, wherever it comes from.
		if trigger.When != story.UseItem {
			triggers = append(triggers, trigger)
		}
	}
	return triggers, nil
}

// addTriggers notes what a thing starts. Loose has the item that it is, if it is
// one that players can take.
func (surveyor *surveyor) addTriggers(area *area, object *twpack.Object, loose []Loose) error {
	triggers, err := surveyor.triggersOf(object)
	if err != nil {
		return err
	}
	for _, trigger := range triggers {
		switch {
		case trigger.When == story.Reach:
			if area.reaches == nil {
				area.reaches = make(map[int][]*story.Trigger)
			}
			area.reaches[int(object.Tile)] = append(area.reaches[int(object.Tile)], trigger)
		case len(loose) != 1 || loose[0].Trigger != nil:
			return errors.New("a trigger for picking something up is on a thing that nobody can take, or is not the only one there")
		case loose[0].Item.IsMoney():
			return errors.New("a trigger for picking something up is on money")
		default:
			loose[0].Trigger = trigger
		}
	}
	return surveyor.checkInside(object)
}

// checkInside finds triggers in what is inside of a thing, where nobody reaches
// it or picks it up from the ground.
func (surveyor *surveyor) checkInside(object *twpack.Object) error {
	for index := range object.Inventory {
		inside := &object.Inventory[index]
		if len(inside.Inventory) == 0 {
			continue
		}
		triggers, err := surveyor.triggersOf(inside)
		if err != nil {
			return err
		}
		if len(triggers) > 0 {
			return fmt.Errorf("a trigger for %s is on a thing inside of another one", triggers[0].When)
		}
		if err := surveyor.checkInside(inside); err != nil {
			return err
		}
	}
	return nil
}
