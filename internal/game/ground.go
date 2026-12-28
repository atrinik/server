package game

import (
	"cmp"
	"math/rand/v2"
	"slices"

	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

const (
	// lieTicks is how long a dropped item lies on the ground.
	lieTicks = 10 * 60 * ticksPerSecond
	// renewTicks is how long after the last change a chest is as new again, and
	// after how long an item that lay in the world is back.
	renewTicks = 60 * 60 * ticksPerSecond

	// mostInHeap is how many stacks can lie on one tile, and mostInChest how
	// many a chest holds.
	mostInHeap  = 500
	mostInChest = 100
)

// pile is what lies on a tile, or is in a chest.
type pile struct {
	number uint64 // later ones have a higher one
	plane  string
	level  int32
	tile   walk.TileXY
	at     walk.Position // the middle of the tile
	// inWall: it is in a secret passage, which it would give away.
	inWall bool

	// stacks has the newest last.
	stacks []lying
	// version goes up with every change.
	version uint64
	// noted is the tick in which it was put into Game.changed.
	noted uint32

	// chest is nil for what lies on the ground.
	chest  *world.Chest
	random *rand.Rand
	// isFilled: it has got its treasure. It is as new again in the tick renews,
	// or never if that is 0.
	isFilled bool
	renews   uint32
	// trap is one that has not gone off, by its definition.
	trap      string
	trapLevel int64

	// A corpse of a creature is there until vanishesAt, and only for its owners
	// until opensAt. It is 0 for anything else. Nil owners are everybody.
	owners              []session.Character
	opensAt, vanishesAt uint32
	isRemoved           bool
	// isTouched: somebody has taken something out of it.
	isTouched bool

	// finds are for those who need them, in a corpse only for finders. Whoever
	// needs more than one is in findings, and waits for the next.
	finds    []find
	finders  []session.Character
	findings []finding

	// stays: something in it is there for each player anew.
	stays bool
}

// isGone says whether there is nothing any more.
func (pile *pile) isGone() bool { return pile.isRemoved || pile.chest == nil && len(pile.stacks) == 0 }

// lying is a stack in a pile.
type lying struct {
	items.Stack
	// due is the tick in which it vanishes, or 0.
	due uint32
	// loose is the number of the item of the world that it is, from 1.
	loose int
	// isFixed: the world only shows it there, such as a book in a library.
	isFixed bool
	// trigger is what picking it up starts, or nil.
	trigger *story.Trigger
}

// heapPlace is where a heap is.
type heapPlace struct {
	plane string
	level int32
	tile  walk.TileXY
}

// expiry is when a stack in a heap vanishes, unless its time began anew.
type expiry struct {
	due  uint32
	heap *pile
	key  uint64
}

// comeback is when an item of the world is back.
type comeback struct {
	due   uint32
	loose int
}

// piles are all items that lie somewhere, and all chests. Only the loop uses
// them.
type piles struct {
	keys   items.NewKeys
	last   uint64 // number of a pile
	near   map[area][]*pile
	heaps  map[heapPlace]*pile
	random *rand.Rand
	// changed are the heaps that have changed in this tick.
	changed   []*pile
	expiries  []expiry
	comebacks []comeback
	// dropped is how many stacks lie there until their time is over. There are
	// never more than mostDropped: then the oldest vanish early.
	dropped, mostDropped int
	early                int // in this tick
	// corpses are those of creatures, the oldest first. So many of them are
	// open for everybody.
	corpses []*pile
	opened  int
}

func (game *Game) furnish() {
	game.piles = piles{near: make(map[area][]*pile), heaps: make(map[heapPlace]*pile), mostDropped: 20_000,
		random: rand.New(rand.NewPCG(game.options.Seed[0]^2, game.options.Seed[1]))}
	chests := game.options.World.Chests()
	for index := range chests {
		chest := &chests[index]
		one := game.newPile(chest.At)
		one.chest = chest
		one.random = rand.New(rand.NewPCG(game.options.Seed[0]^3, game.options.Seed[1]^uint64(index)))
		for index := range chest.Finds {
			game.addFind(one, &chest.Finds[index])
		}
	}
	for index := range game.options.World.Loose() {
		game.layLoose(index + 1)
	}
	game.piles.changed = nil
}

func (game *Game) newPile(at world.Position) *pile {
	x, y := at.Tile()
	game.piles.last++
	one := &pile{number: game.piles.last, plane: at.Plane, level: at.Level, tile: walk.TileXY{X: x, Y: y},
		at: walk.Position{X: x*walk.UnitsPerTile + walk.UnitsPerTile/2, Y: y*walk.UnitsPerTile + walk.UnitsPerTile/2}}
	cell := game.options.World.Level(at.Plane, at.Level).Cell(x, y)
	one.inWall = cell.Opaque && !cell.Solid
	near := one.area()
	game.piles.near[near] = append(game.piles.near[near], one)
	return one
}

func (pile *pile) area() area { return area{pile.plane, pile.tile.X >> 5, pile.tile.Y >> 5} }

func (game *Game) layLoose(number int) {
	loose := &game.options.World.Loose()[number-1]
	heap := game.heapAt(loose.At)
	heap.stacks = append(heap.stacks, lying{Stack: game.piles.keys.Stack(loose.Item, loose.Count), loose: number, trigger: loose.Trigger})
	heap.stays = heap.stays || loose.Trigger != nil && loose.Trigger.StaysForOthers
	game.note(heap)
}

// heapAt returns the heap on the tile of a position. If it is a new one, the
// caller has to put something there.
func (game *Game) heapAt(at world.Position) *pile {
	x, y := at.Tile()
	place := heapPlace{at.Plane, at.Level, walk.TileXY{X: x, Y: y}}
	heap := game.piles.heaps[place]
	if heap == nil {
		heap = game.newPile(at)
		game.piles.heaps[place] = heap
	}
	return heap
}

// isFull says whether nothing more can be dropped on the tile of a position.
func (game *Game) isFull(at world.Position) bool {
	x, y := at.Tile()
	heap := game.piles.heaps[heapPlace{at.Plane, at.Level, walk.TileXY{X: x, Y: y}}]
	return heap != nil && len(heap.stacks) >= mostInHeap
}

// note takes care of all that a change of a pile brings with it.
func (game *Game) note(pile *pile) {
	pile.version++
	if pile.chest != nil {
		pile.renews = game.tick + renewTicks
		return
	}
	if len(pile.stacks) == 0 {
		delete(game.piles.heaps, heapPlace{pile.plane, pile.level, pile.tile})
		game.forget(pile)
	}
	game.show(pile)
}

// forget takes a pile out of the world.
func (game *Game) forget(pile *pile) {
	near := pile.area()
	if left := slices.DeleteFunc(game.piles.near[near], pileIs(pile)); len(left) > 0 {
		game.piles.near[near] = left
	} else {
		delete(game.piles.near, near)
	}
}

// show lets those who see a pile look at it again.
func (game *Game) show(pile *pile) {
	if pile.noted != game.tick || len(game.piles.changed) == 0 {
		pile.noted = game.tick
		game.piles.changed = append(game.piles.changed, pile)
	}
}

func pileIs(one *pile) func(*pile) bool { return func(two *pile) bool { return one == two } }

// lay puts something into a pile, where it comes last. In a heap its time begins.
func (game *Game) lay(pile *pile, item *items.Item, count int64) {
	game.layAs(pile, item, count, false)
}

func (game *Game) layAs(pile *pile, item *items.Item, count int64, isFixed bool) {
	made := lying{Stack: game.piles.keys.Stack(item, count), isFixed: isFixed}
	joins := func(one lying) bool { return one.loose == 0 && one.isFixed == isFixed && one.Takes(item, count) }
	index := slices.IndexFunc(pile.stacks, joins)
	if index >= 0 {
		made.Stack = pile.stacks[index].Stack
		made.Count += count
		pile.stacks = slices.Delete(pile.stacks, index, index+1)
	}
	if pile.chest == nil {
		made.due = game.tick + lieTicks
		if len(game.piles.expiries) > 2*game.piles.dropped+1000 {
			// Most are of things that somebody has taken since.
			game.piles.expiries = slices.DeleteFunc(game.piles.expiries, func(one expiry) bool {
				index := one.heap.find(one.key)
				return index < 0 || one.heap.stacks[index].due != one.due
			})
		}
		game.piles.expiries = append(game.piles.expiries, expiry{made.due, pile, made.Key})
		if index < 0 {
			game.piles.dropped++
		}
	}
	pile.stacks = append(pile.stacks, made)
	game.note(pile)
	for game.piles.dropped > game.piles.mostDropped {
		game.vanish(game.piles.expiries[0])
		game.piles.expiries = game.piles.expiries[1:]
		game.piles.early++
	}
}

func (pile *pile) find(key uint64) int {
	return slices.IndexFunc(pile.stacks, func(one lying) bool { return one.Key == key })
}

// takeOut takes so many out of a stack in a pile.
func (game *Game) takeOut(pile *pile, index int, count int64) {
	pile.isTouched = true
	one := &pile.stacks[index]
	if one.Count -= count; one.Count <= 0 {
		if one.loose > 0 {
			game.piles.comebacks = append(game.piles.comebacks, comeback{game.tick + renewTicks, one.loose})
		} else if one.due != 0 {
			game.piles.dropped--
		}
		pile.stacks = slices.Delete(pile.stacks, index, index+1)
	}
	game.note(pile)
}

func (game *Game) vanish(one expiry) {
	if index := one.heap.find(one.key); index >= 0 && one.heap.stacks[index].due == one.due {
		game.takeOut(one.heap, index, one.heap.stacks[index].Count)
	}
}

// tidy lets things vanish whose time is over, and those of the world come back.
func (game *Game) tidy() {
	all := &game.piles
	for len(all.expiries) > 0 && all.expiries[0].due <= game.tick {
		game.vanish(all.expiries[0])
		all.expiries = all.expiries[1:]
	}
	for len(all.comebacks) > 0 && all.comebacks[0].due <= game.tick {
		game.layLoose(all.comebacks[0].loose)
		all.comebacks = all.comebacks[1:]
	}
}

// fill makes what is in a chest, if it has nothing yet or it is time for
// something new. While somebody looks into it, it stays as it is.
func (game *Game) fill(chest *pile) {
	if chest.isFilled && (chest.vanishesAt != 0 || chest.renews == 0 || game.tick < chest.renews || slices.ContainsFunc(game.characters, func(one *character) bool {
		return one.view.open != nil && one.view.open.pile == chest
	})) {
		return
	}
	chest.isFilled, chest.trap, chest.stacks = true, "", nil
	for _, one := range chest.chest.Holds {
		game.layAs(chest, one.Item, one.Count, one.IsFixed)
	}
	for _, treasure := range chest.chest.Treasures {
		for _, found := range game.options.World.Items().Roll(treasure.List, treasure.Level, chest.random) {
			if found.Trap != "" {
				chest.trap, chest.trapLevel = found.Trap, treasure.Level
			} else {
				game.layAs(chest, found.Item, found.Count, treasure.IsFixed)
			}
		}
	}
	chest.renews = 0
}

// grams is what is in a pile.
func (pile *pile) grams() int64 {
	var grams int64
	for index := range pile.stacks {
		grams += pile.stacks[index].Count * pile.stacks[index].Grams()
	}
	return grams
}

// canReach says whether a pile is close enough to a character, with nothing
// between them.
func (game *Game) canReach(character *character, pile *pile) bool {
	return pile.plane == character.plane && game.isAtHand(character, pile.level, pile.at) && game.isInView(game.gridOf(character.plane), character, pile)
}

// isAtHand says whether a place on the character's plane is close enough, with
// nothing solid on the way. It says nothing about sight.
func (game *Game) isAtHand(character *character, level int32, to walk.Position) bool {
	x, y := to.X-character.at.X, to.Y-character.at.Y
	const reach = reachTiles * walk.UnitsPerTile
	if level != character.level || float64(x)*float64(x)+float64(y)*float64(y) > reach*reach {
		return false
	}
	ground := ground{game: game, level: game.options.World.Level(character.plane, level)}
	from, target := character.at.Tile(), to.Tile()
	const parts = 16
	for part := int64(1); part < parts; part++ {
		at := walk.Position{X: character.at.X + x*part/parts, Y: character.at.Y + y*part/parts}.Tile()
		if at != from && at != target && ground.WalkTile(at.X, at.Y).Solid {
			return false
		}
	}
	return true
}

// isInView says whether a character sees a pile. It only reads.
func (game *Game) isInView(grid *sightGrid, character *character, pile *pile) bool {
	return !character.inWall && !pile.inWall && pile.isThereFor(character) && abs(pile.level-character.level) <= sightLevels &&
		game.isInSight(character, pile.level, pile.at) &&
		game.options.World.IsKnown(pile.plane, pile.level, pile.tile.X, pile.tile.Y, character.found) &&
		grid.isFree(character.level, character.at, pile.level, pile.at)
}

// glancePiles finds the piles that a player sees. Unless something is different
// about where the player is, only those are of interest that have changed. It
// only reads the game, because several run at once.
func (game *Game) glancePiles(grid **sightGrid, one *character) {
	one.piles, one.allPiles = one.piles[:0], false
	if one.visit == nil || !one.seesItems {
		return
	}
	sight := game.gridIn(grid, one.plane)
	near := areaOf(one)
	tile := Tile{one.level, int32(one.at.Tile().X), int32(one.at.Tile().Y)}
	if one.allPiles = one.view.arrives || game.doorsChanged || game.sightChanged || one.view.morePiles || tile != one.view.pilesFrom ||
		len(one.found) != one.view.pilesRooms; !one.allPiles {
		for _, pile := range game.piles.changed {
			at := pile.area()
			if !pile.isGone() && at.plane == near.plane && max(at.x-near.x, near.x-at.x, at.y-near.y, near.y-at.y) <= 1 && game.isInView(sight, one, pile) {
				one.piles = append(one.piles, pile)
			}
		}
	} else {
		one.pilesFrom, one.pilesRooms = tile, len(one.found)
		for y := near.y - 1; y <= near.y+1; y++ {
			for x := near.x - 1; x <= near.x+1; x++ {
				for _, pile := range game.piles.near[area{near.plane, x, y}] {
					if game.isInView(sight, one, pile) {
						one.piles = append(one.piles, pile)
					}
				}
			}
		}
	}
	slices.SortFunc(one.piles, func(a, b *pile) int { return cmp.Compare(a.number, b.number) })
}

// PileKind is what a player sees of a pile.
type PileKind uint8

// The kinds.
const (
	LooseItem PileKind = iota
	Chest
	Corpse
)

// Thing is a chest in sight, or the newest item that lies on a tile.
type Thing struct {
	ID       uint32
	Kind     PileKind
	Position Point
	Facing   uint8
	// Look is that of a chest, for World.Look. An item has its own Name, Image
	// and Animation.
	Look                   uint16
	Name, Image, Animation string
	// Count is how many there are, and Others how many stacks lie below them.
	Count, Others uint32
	// Opens: the player may try to open it.
	Opens bool
}

// shownPile is what a player was told of a pile.
type shownPile struct {
	pile   *pile
	id     uint32
	key    uint64 // of the stack on top
	count  int64
	others int
	opens  bool
}

// tellPiles tells of chests and items that come into sight, change and go.
func (game *Game) tellPiles(character *character, update *Update) {
	view := &character.view
	if !character.seesItems {
		return
	}
	// Whatever does not fit follows in the next tick.
	hasRoom := func() bool {
		return update.Sight == nil || len(update.Sight.Others)+len(update.Sight.Things) < game.mostOthers && len(update.Sight.Gone) < 4*game.mostOthers
	}
	leaves := func(one *shownPile) { update.sight().Gone = append(update.sight().Gone, one.id) }
	// tells says what there is to see now, if there is room for it.
	tells := func(one *shownPile) bool {
		if hasRoom() && !view.isBehind {
			thing := one.thing()
			look := world.Look{Name: thing.Name, Image: thing.Image, Animation: thing.Animation}
			if thing.Kind != LooseItem {
				look = game.options.World.Look(thing.Look)
			}
			if !character.seesFigures || view.takes(ThingBytes(&look)) {
				update.sight().Things = append(update.sight().Things, thing)
				return true
			}
		}
		view.morePiles = true
		return false
	}
	enters := func(pile *pile) (shownPile, bool) {
		one := shownPile{pile: pile, id: view.lastID + 1}
		one.look(character)
		if !tells(&one) {
			return one, false
		}
		view.lastID++
		return one, true
	}
	// check says whether what was told is still so, and tells what is not.
	check := func(one *shownPile) {
		now := *one
		if now.look(character); now == *one {
			return
		}
		if now.key != one.key {
			next, isTold := enters(one.pile)
			if !isTold {
				return
			}
			leaves(one)
			*one = next
		} else if tells(&now) {
			*one = now
		}
	}
	if !character.allPiles {
		for _, pile := range game.piles.changed {
			index, isKnown := view.findPile(pile)
			switch isSeen := slices.Contains(character.piles, pile); {
			case isKnown && (pile.isGone() || !pile.isThereFor(character)):
				if !hasRoom() {
					view.morePiles = true
					continue
				}
				leaves(&view.piles[index])
				view.piles = slices.Delete(view.piles, index, index+1)
			case isKnown && isSeen:
				check(&view.piles[index])
			case isSeen:
				if one, isTold := enters(pile); isTold {
					view.piles = slices.Insert(view.piles, index, one)
				}
			}
		}
		return
	}
	view.pilesFrom, view.pilesRooms, view.morePiles = character.pilesFrom, character.pilesRooms, false
	known, now := view.piles, make([]shownPile, 0, len(character.piles))
	for _, pile := range append(character.piles, nil) {
		for len(known) > 0 && (pile == nil || known[0].pile.number < pile.number) {
			if hasRoom() {
				leaves(&known[0])
			} else {
				now, view.morePiles = append(now, known[0]), true
			}
			known = known[1:]
		}
		switch {
		case pile == nil:
		case len(known) > 0 && known[0].pile == pile:
			now = append(now, known[0])
			check(&now[len(now)-1])
			known = known[1:]
		default:
			if one, isTold := enters(pile); isTold {
				now = append(now, one)
			}
		}
	}
	view.piles = now
}

func (view *view) findPile(pile *pile) (int, bool) {
	return slices.BinarySearchFunc(view.piles, pile.number, func(one shownPile, number uint64) int { return cmp.Compare(one.pile.number, number) })
}

// look notes what there is to see now.
func (one *shownPile) look(character *character) {
	one.opens = one.pile.mayOpen(character)
	if one.pile.chest != nil || len(one.pile.stacks) == 0 {
		return
	}
	if one.pile.stays {
		one.others = -1
		for index := range one.pile.stacks {
			stack := &one.pile.stacks[index]
			if left := character.leftOf(stack); left > 0 {
				one.key, one.count, one.others = stack.Key, left, one.others+1
			}
		}
		return
	}
	top := &one.pile.stacks[len(one.pile.stacks)-1]
	one.key, one.count, one.others = top.Key, top.Count, len(one.pile.stacks)-1
}

func (one *shownPile) thing() Thing {
	pile := one.pile
	thing := Thing{ID: one.id, Opens: one.opens, Position: Point{pile.level, int32(pile.at.X), int32(pile.at.Y)}}
	if chest := pile.chest; chest != nil {
		thing.Kind, thing.Look, thing.Facing = Chest, chest.Look, chest.Facing
		if chest.IsCorpse {
			thing.Kind = Corpse
		}
		return thing
	}
	top := pile.stacks[len(pile.stacks)-1].Stack
	if pile.stays {
		top = pile.stacks[pile.find(one.key)].Stack
		top.Count = one.count
	}
	view := top.View()
	thing.Name, thing.Image, thing.Animation = view.Name, view.Image, view.Animation
	thing.Count, thing.Others = uint32(view.Count), uint32(one.others)
	return thing
}
