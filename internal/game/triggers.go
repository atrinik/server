package game

import (
	"slices"

	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/story"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

// happen makes true what a trigger has brought. If it is not possible, nothing
// has changed.
func (game *Game) happen(one *character, event *story.Event) items.Refusal {
	if event.Move != nil && !game.send(one, event.Move) {
		return items.NotPossible
	}
	game.become(one, event.Own)
	for _, told := range event.Lines {
		one.lines = append(one.lines, line{told, nil})
	}
	return items.None
}

// directions are those of a facing, each an eighth of a turn.
var directions = [...]string{"north", "northeast", "east", "southeast", "south", "southwest", "west", "northwest"}

// reach starts the triggers of the tile that a player has just entered. It says
// whether one of them has sent the player elsewhere. Those of the tile there do
// not start, so this ends.
func (game *Game) reach(one *character) bool {
	at := one.at.Tile()
	for _, trigger := range game.options.World.Level(one.plane, one.level).Reached(at.X, at.Y) {
		scene := game.ownScene(one)
		scene.Faces = directions[(int(one.facing)+16)/32%len(directions)]
		event, err := game.options.World.Stories().Happen(&scene, trigger)
		if err == nil && game.happen(one, event) == items.None && event.Move != nil {
			return true
		}
	}
	return false
}

// outcome is what came of the trigger for using an item.
type outcome uint8

const (
	// notStarted: only the usual way is left.
	notStarted outcome = iota
	// goesOn: something has happened, and the item is used in its usual way as
	// well.
	goesOn
	isOver
)

// useFor starts the trigger for using an item.
func (game *Game) useFor(one *character, request *Request, trigger *story.Trigger) (items.Refusal, outcome) {
	scene := game.ownScene(one)
	scene.IsNear = func(string, string, int64) bool { return false }
	places, plane, level, from := game.options.World, one.plane, one.level, one.at.Tile()
	// isThere says whether something is on a tile that the player knows.
	isThere := func(layer, named string, x, y int64) bool {
		return places.IsThere(layer, named, plane, level, x, y, one.found)
	}
	switch {
	case request.OnItem != 0:
		if itemOf(one.holding.stacks, request.OnItem) == 0 {
			return items.Gone, isOver
		}
	case request.OnThing != 0:
		if !one.view.sees(request.OnThing) {
			return items.Gone, isOver
		}
		if !game.canReachThing(one, request.OnThing) {
			return items.OutOfReach, isOver
		}
	case request.OnTile:
		if one.view.arrives || request.Arrival != one.view.arrival {
			return items.Gone, isOver
		}
		tile := walk.TileXY{X: int64(request.Tile.X), Y: int64(request.Tile.Y)}
		away := max(tile.X-from.X, from.X-tile.X, tile.Y-from.Y, from.Y-tile.Y)
		// The next tiles are always close enough, wherever on their own the
		// character stands. Whether the tile is in a hidden room must not make a
		// difference here.
		to := middleOf(tile)
		if request.Tile.Level != level || away > 1 && !game.isAtHand(one, level, to) || !game.isFreeFrom(one, to) {
			return items.OutOfReach, isOver
		}
		scene.IsNear = func(layer, named string, tiles int64) bool {
			return away > 0 && away <= tiles && isThere(layer, named, tile.X, tile.Y)
		}
	default:
		scene.IsNear = func(layer, named string, tiles int64) bool {
			for y := from.Y - tiles; y <= from.Y+tiles; y++ {
				for x := from.X - tiles; x <= from.X+tiles; x++ {
					if tile := (walk.TileXY{X: x, Y: y}); tile != from && isThere(layer, named, x, y) && game.isFreeFrom(one, middleOf(tile)) {
						return true
					}
				}
			}
			return false
		}
	}
	event, err := places.Stories().Happen(&scene, trigger)
	if err != nil {
		return items.NotPossible, isOver
	}
	switch refusal := game.happen(one, event); {
	case refusal != items.None || event.Prevents:
		return refusal, isOver
	case event.Happens:
		return items.None, goesOn
	}
	return items.None, notStarted
}

func middleOf(tile walk.TileXY) walk.Position {
	return walk.Position{X: tile.X*walk.UnitsPerTile + walk.UnitsPerTile/2, Y: tile.Y*walk.UnitsPerTile + walk.UnitsPerTile/2}
}

// isFreeFrom says whether nothing stops the sight of a place on the character's
// level.
func (game *Game) isFreeFrom(one *character, to walk.Position) bool {
	return !one.inWall && game.gridOf(one.plane).isFree(one.level, one.at, one.level, to)
}

// canReachThing says whether something in sight is close enough to be touched.
func (game *Game) canReachThing(one *character, id uint32) bool {
	if thing := one.view.thing(id); thing != nil {
		return !thing.pile.isGone() && game.canReach(one, thing.pile)
	}
	index := slices.IndexFunc(one.view.others, func(known other) bool { return known.newest.ID == id })
	if index < 0 {
		return id == one.view.own
	}
	two := one.view.others[index].character
	return !two.hasLeft && two.plane == one.plane && game.isAtHand(one, two.level, two.at) && game.isFreeFrom(one, two.at)
}

// leftOf is how many of a stack are still there for a player.
func (one *character) leftOf(stack *lying) int64 {
	if stack.trigger == nil || !stack.trigger.StaysForOthers {
		return stack.Count
	}
	return stack.Count - one.taken[stack.loose]
}

// isThereFor says whether a player finds anything in a pile. A chest is always
// there.
func (pile *pile) isThereFor(one *character) bool {
	return !pile.stays || slices.ContainsFunc(pile.stacks, func(stack lying) bool { return one.leftOf(&stack) > 0 })
}

// pickUp takes so many of a stack whose trigger has a say in it. Nothing moves
// before all of it is known to be possible.
func (game *Game) pickUp(one *character, pile *pile, index int, count int64) items.Refusal {
	stack := &pile.stacks[index]
	scene := game.ownScene(one)
	event, err := game.options.World.Stories().Happen(&scene, stack.trigger)
	if err != nil {
		return items.NotPossible
	}
	if event.Prevents {
		return game.happen(one, event)
	}
	var refusal items.Refusal
	if event.Own.Carried, refusal = event.Own.Carried.Take(&game.piles.keys, stack.Changed(event.Change), count); refusal != items.None {
		return refusal
	}
	if refusal := game.happen(one, event); refusal != items.None {
		return refusal
	}
	if !stack.trigger.StaysForOthers {
		game.takeOut(pile, index, count)
		return items.None
	}
	if one.taken == nil {
		one.taken = make(map[int]int64)
	}
	one.taken[stack.loose] += count
	one.view.morePiles = true // Only this player sees it.
	return items.None
}
