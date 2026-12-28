package world

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/story"
	"github.com/seraphinastudios/tilewright-world/go/twpack"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

const (
	chunkBits = 5
	chunkMask = ChunkTiles - 1

	mostStaysOpen = 24 * time.Hour
)

// Cell is what a tile is like for walking and looking. The zero value is a
// tile where nothing is, which stops everybody.
type Cell struct {
	Height int32
	// Ground: one can stand here, if nothing else is in the way.
	Ground bool
	// Solid fills the tile, and Round stands in its middle. A door does not
	// count.
	Solid, Round bool
	// Opaque stops sight, and OpaqueDoor does while the door is closed.
	Opaque, OpaqueDoor bool
	// Spot: the tile has a Spot.
	Spot bool
	// Hidden: the tile is in a hidden room.
	Hidden bool
}

// Door is what kind of door a tile has.
type Door uint8

const (
	// NoDoor means that there is none.
	NoDoor Door = iota
	// Touched is one that opens when somebody who may pass touches it.
	Touched
	// Moved is one that only a lever or the like moves.
	Moved
)

// Exit leads to another place.
type Exit struct {
	To Position
	// Automatic: it takes along whoever steps on it. Whoever steps on another
	// one has to ask.
	Automatic bool
	// Hidden: nobody sees it, so nobody can ask for it.
	Hidden bool
}

// Spot is a tile with a door, a barrier or an exit.
type Spot struct {
	Plane string
	Level int32
	X, Y  int32 // in tiles

	Door Door
	// StaysOpen is how long a door that was touched is open.
	StaysOpen time.Duration
	// Open: a door that is moved is open at first.
	Open bool
	// Barred: whoever carries nothing cannot pass, because of a lock or a
	// barrier. Nobody can carry anything yet.
	Barred bool
	// Secret: it is in a passage. Players find out only by walking into it.
	Secret bool
	// Exits may never be told as they are: some are hidden, and nobody is told
	// where one leads. See TakesAlong.
	Exits []Exit

	// shownIn has the rooms, or ordinary, whose pieces show this tile.
	shownIn []int
}

// Level is one level of a plane. A nil Level is empty.
type Level struct{ areas map[[2]int32]*area }

type area struct {
	cells [ChunkTiles * ChunkTiles]Cell
	// next has the areas around this one, by row and column, itself in the
	// middle.
	next [3][3]*area
	// dark has a bit for each tile that stops sight, doors included, by row
	// and column.
	dark  [ChunkTiles]uint32
	spots []*Spot
	// places has an index into the world's places for each tile.
	places [ChunkTiles * ChunkTiles]uint16
	// reaches has the triggers of tiles, for whoever gets there. Most areas have
	// none.
	reaches map[int][]*story.Trigger
	// outside is nil where no tile has weather, and fires are the tiles with one.
	outside *[ChunkTiles * ChunkTiles]Outside
	fires   []uint16
}

func (level *Level) area(x, y int64) (*area, int) {
	if level == nil {
		return nil, 0
	}
	return level.areas[[2]int32{int32(x >> chunkBits), int32(y >> chunkBits)}], int(y&chunkMask*ChunkTiles + x&chunkMask)
}

// Cell returns what a tile is like.
func (level *Level) Cell(x, y int64) Cell {
	if area, index := level.area(x, y); area != nil {
		return area.cells[index]
	}
	return Cell{}
}

// Lookup finds cells of one level. It is quick for many that are close
// together, such as those on a line. The zero value is ready.
type Lookup struct {
	level  *Level
	cx, cy int32
	area   *area
}

var nothing Cell

// Cell is Level.Cell. The caller must not change what it points to.
func (lookup *Lookup) Cell(level *Level, x, y int64) *Cell {
	if cx, cy := int32(x>>chunkBits), int32(y>>chunkBits); lookup.level != level || lookup.cx != cx || lookup.cy != cy {
		lookup.move(level, cx, cy)
	}
	if lookup.area == nil {
		return &nothing
	}
	return &lookup.area.cells[y&chunkMask*ChunkTiles+x&chunkMask]
}

func (lookup *Lookup) move(level *Level, cx, cy int32) {
	dx, dy := int64(cx)-int64(lookup.cx)+1, int64(cy)-int64(lookup.cy)+1
	isNext := lookup.level == level && lookup.area != nil && dx >= 0 && dx <= 2 && dy >= 0 && dy <= 2
	lookup.level, lookup.cx, lookup.cy = level, cx, cy
	switch {
	case isNext:
		lookup.area = lookup.area.next[dy][dx]
	case level == nil:
		lookup.area = nil
	default:
		lookup.area = level.areas[[2]int32{cx, cy}]
	}
}

// IsClear says whether nothing from tile (fromX, fromY) up to and with tile
// (toX, toY) stops sight. Doors count as closed.
func (lookup *Lookup) IsClear(level *Level, fromX, fromY, toX, toY int64) bool {
	for cy := fromY >> chunkBits; cy <= toY>>chunkBits; cy++ {
		for cx := fromX >> chunkBits; cx <= toX>>chunkBits; cx++ {
			lookup.Cell(level, cx<<chunkBits, cy<<chunkBits)
			if lookup.area == nil {
				continue // Nothing is there, which stops nobody's sight.
			}
			first, last := max(fromX-cx<<chunkBits, 0), min(toX-cx<<chunkBits, chunkMask)
			columns := ^uint32(0) >> (chunkMask - last) &^ (1<<first - 1)
			for y := max(fromY-cy<<chunkBits, 0); y <= min(toY-cy<<chunkBits, chunkMask); y++ {
				if lookup.area.dark[y]&columns != 0 {
					return false
				}
			}
		}
	}
	return true
}

// link prepares the level for Lookup, once all areas are there.
func (level *Level) link() {
	for at, one := range level.areas {
		for y := range int32(3) {
			for x := range int32(3) {
				one.next[y][x] = level.areas[[2]int32{at[0] + x - 1, at[1] + y - 1}]
			}
		}
		for index := range one.cells {
			if cell := &one.cells[index]; cell.Opaque || cell.OpaqueDoor {
				one.dark[index/ChunkTiles] |= 1 << (index % ChunkTiles)
			}
		}
	}
}

// TakesAlong says whether a player who sees the tile may know that an exit
// there takes along whoever steps on it.
func (spot *Spot) TakesAlong() bool {
	return !spot.Secret && slices.ContainsFunc(spot.Exits, func(exit Exit) bool { return exit.Automatic && !exit.Hidden })
}

// Spot returns the door, barrier or exit of a tile, or nil.
func (level *Level) Spot(x, y int64) *Spot {
	area, index := level.area(x, y)
	if area == nil || !area.cells[index].Spot {
		return nil
	}
	for _, spot := range area.spots {
		if int64(spot.X) == x && int64(spot.Y) == y {
			return spot
		}
	}
	return nil
}

// Spots calls visit for every spot from tile (fromX, fromY) up to and with
// tile (toX, toY).
func (level *Level) Spots(fromX, fromY, toX, toY int64, visit func(*Spot)) {
	if level == nil {
		return
	}
	for y := fromY >> chunkBits; y <= toY>>chunkBits; y++ {
		for x := fromX >> chunkBits; x <= toX>>chunkBits; x++ {
			area := level.areas[[2]int32{int32(x), int32(y)}]
			if area == nil {
				continue
			}
			for _, spot := range area.spots {
				if x, y := int64(spot.X), int64(spot.Y); x >= fromX && x <= toX && y >= fromY && y <= toY {
					visit(spot)
				}
			}
		}
	}
}

// Plane has the levels of a plane by number. A nil Plane is empty.
type Plane map[int32]*Level

// Plane returns a plane, or nil if there is none of this name.
func (world *World) Plane(name string) Plane { return world.planes[name] }

// Level returns a level of a plane, or nil if nothing is there.
func (world *World) Level(plane string, level int32) *Level { return world.planes[plane][level] }

// PlaceAt says where a position is.
func (world *World) PlaceAt(position Position) Place {
	tile := position.tile()
	area, index := world.Level(position.Plane, position.Level).area(tile.X, tile.Y)
	if area == nil {
		return Place{}
	}
	return world.places[area.places[index]]
}

// Shows says whether somebody who knows these rooms has a piece with the spot.
func (world *World) Shows(spot *Spot, rooms []int) bool {
	return slices.ContainsFunc(spot.shownIn, func(room int) bool { return room == ordinary || slices.Contains(rooms, room) })
}

// surveyor reads what the pieces do not say: where passages, barriers and
// exits are, and which doors have a lock.
type surveyor struct {
	ctx     context.Context
	pack    *twpack.Pack
	rules   *twpiece.Rules
	world   *World
	strings map[uint32]string
	// definitions has the fields of each definition, those it inherits
	// included, and what follows from them.
	definitions map[string]*definition
	zones       map[levelZone]uint16
	placeIndex  map[Place]uint16
	lookIndex   map[Look]uint16
	// factions says which of them attack players. Nil is one being looked at.
	factions map[string]*bool
	// corpses has the look of a corpse by race. The usual one has none.
	corpses map[string]uint16
}

type levelZone struct{ plane, zone string }

type definition struct {
	fields fields
	// own are those that it does not inherit.
	own     fields
	verdict verdict
	// marked are the tiles of all things with this layer and name, if an item can
	// be used on them.
	marked map[twpiece.Tile][]int
}

// verdict is what an object means for walking.
type verdict struct {
	ground, square, round bool
	opaque                bool
	passage               bool
	door                  Door
	open, barred          bool
	staysOpen             time.Duration
	exit, automatic       bool
	hidden                bool
}

func (surveyor *surveyor) survey() error {
	for plane, err := range surveyor.pack.Planes(surveyor.ctx) {
		if err != nil {
			return err
		}
		levels := make(Plane)
		surveyor.world.planes[plane.ID] = levels
		var document struct {
			DefaultZone string `json:"default_zone"`
		}
		if err := json.Unmarshal([]byte(plane.Document), &document); err != nil {
			return err
		}
		if plane.ChunkSize != ChunkTiles {
			return fmt.Errorf("plane %q has chunks of %d tiles", plane.ID, plane.ChunkSize)
		}
		for range surveyor.pack.Stairwells(surveyor.ctx, plane.ID) {
			return errors.New("the pack has stairwells, which the server does not know")
		}
		for number, err := range surveyor.pack.Layers(surveyor.ctx, plane.ID) {
			if err != nil {
				return err
			}
			level := &Level{areas: make(map[[2]int32]*area)}
			levels[number] = level
			for key, err := range surveyor.pack.ChunkKeys(surveyor.ctx, plane.ID, number) {
				if err != nil {
					return err
				}
				if isFar(key.CX, key.CY) {
					return errFar
				}
				chunk, _, err := surveyor.pack.Chunk(surveyor.ctx, plane.ID, number, key.CX, key.CY)
				if err != nil {
					return err
				}
				at := twpiece.Position{Plane: plane.ID, Layer: number, CX: key.CX, CY: key.CY}
				area, err := surveyor.surveyChunk(at, chunk, document.DefaultZone)
				if err != nil {
					return fmt.Errorf("chunk %d,%d of level %d of %q: %w", key.CX, key.CY, number, plane.ID, err)
				}
				level.areas[[2]int32{int32(key.CX), int32(key.CY)}] = area
			}
			level.link()
		}
	}
	return nil
}

func (surveyor *surveyor) surveyChunk(at twpiece.Position, chunk *twpack.Chunk, defaultZone string) (*area, error) {
	area := &area{}
	palette := make([]string, len(chunk.Palette))
	for index, id := range chunk.Palette {
		var err error
		if palette[index], err = surveyor.text(id); err != nil {
			return nil, err
		}
	}
	for index := range area.cells {
		area.cells[index].Height = chunk.Heights[index]
		_, area.cells[index].Hidden = surveyor.world.cut.RoomAt(twpiece.Tile{Plane: at.Plane, Layer: at.Layer,
			X: at.CX*ChunkTiles + int64(index)%ChunkTiles, Y: at.CY*ChunkTiles + int64(index)/ChunkTiles})
		zone := defaultZone
		if cell := chunk.Zones[index]; cell != 0 {
			zone = palette[cell-1]
		}
		var err error
		if area.places[index], err = surveyor.placeOf(levelZone{at.Plane, zone}); err != nil {
			return nil, err
		}
		for _, grid := range chunk.Ground {
			if grid[index] == 0 {
				continue
			}
			ground, err := surveyor.definition(palette[grid[index]-1])
			if err != nil {
				return nil, err
			}
			ground.mark(at, index)
			area.cells[index].add(ground.verdict)
			area.cells[index].Ground = true
		}
	}
	spots := make(map[uint16]*Spot)
	for index := range chunk.Objects {
		object := &chunk.Objects[index]
		judged, err := surveyor.judgeObject(object)
		if err != nil {
			return nil, err
		}
		verdict := judged.verdict
		zone := levelZone{at.Plane, defaultZone}
		if cell := chunk.Zones[object.Tile]; cell != 0 {
			zone.zone = palette[cell-1]
		}
		add := surveyor.addItem
		if judged.fields.text("kind") == "spawn_point" {
			add = surveyor.addSpawn
		}
		loose := len(surveyor.world.loose)
		if err := add(at, object, judged.fields, zone); err != nil {
			return nil, err
		}
		judged.mark(at, int(object.Tile))
		if err := surveyor.addTriggers(area, object, surveyor.world.loose[loose:]); err != nil {
			return nil, err
		}
		area.cells[object.Tile].add(verdict)
		if judged.fields.flag("is_fire") && !slices.Contains(area.fires, object.Tile) {
			area.fires = append(area.fires, object.Tile)
		}
		if verdict.door == NoDoor && !verdict.barred && !verdict.exit && !verdict.passage {
			continue
		}
		spot := spots[object.Tile]
		if spot == nil {
			spot = &Spot{Plane: at.Plane, Level: at.Layer,
				X: int32(at.CX)*ChunkTiles + int32(object.Tile)%ChunkTiles, Y: int32(at.CY)*ChunkTiles + int32(object.Tile)/ChunkTiles}
			spots[object.Tile] = spot
		}
		spot.Secret = spot.Secret || verdict.passage
		spot.Barred = spot.Barred || verdict.barred
		if verdict.door != NoDoor {
			spot.Open = verdict.open && (spot.Door == NoDoor || spot.Open)
			spot.Door = max(spot.Door, verdict.door)
			if verdict.staysOpen < 0 || verdict.staysOpen > mostStaysOpen {
				return nil, errors.New("a door stays open for less than no time, or for more than a day")
			}
			spot.StaysOpen = max(spot.StaysOpen, verdict.staysOpen)
		}
		if verdict.exit && (verdict.automatic || !verdict.hidden) && object.Portal != nil {
			to, err := surveyor.target(at.Plane, object.Portal)
			if err != nil {
				return nil, err
			}
			spot.Exits = append(spot.Exits, Exit{To: to, Automatic: verdict.automatic, Hidden: verdict.hidden})
		}
	}
	for tile, spot := range spots {
		if spot.Door != NoDoor || spot.Barred || len(spot.Exits) > 0 {
			area.cells[tile].Spot = true
			area.spots = append(area.spots, spot)
		}
	}
	slices.SortFunc(area.spots, func(a, b *Spot) int { return cmp.Or(cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X)) })
	return area, surveyor.addShown(at, area)
}

// add puts something more on a tile.
func (cell *Cell) add(verdict verdict) {
	cell.Ground = cell.Ground || verdict.ground
	if verdict.door != NoDoor {
		cell.OpaqueDoor = cell.OpaqueDoor || verdict.opaque
		return
	}
	cell.Solid = cell.Solid || verdict.square
	cell.Round = cell.Round || verdict.round
	cell.Opaque = cell.Opaque || verdict.opaque
}

// addShown notes which pieces show the spots of a chunk. A piece can also hold
// only the roof over a tile, and then has no ground there.
func (surveyor *surveyor) addShown(at twpiece.Position, area *area) error {
	if len(area.spots) == 0 {
		return nil
	}
	for _, placed := range surveyor.world.chunks[at] {
		piece, err := twpiece.Decode(surveyor.world.pieces[placed.name].Plain)
		if err != nil {
			return err
		}
		for _, spot := range area.spots {
			if hasGround(piece, uint16(spot.Y&chunkMask*ChunkTiles+spot.X&chunkMask)) {
				spot.shownIn = append(spot.shownIn, placed.room)
			}
		}
	}
	return nil
}

func hasGround(piece *twpiece.Piece, tile uint16) bool {
	return slices.ContainsFunc(piece.Ground, func(grid []uint32) bool { return grid[tile] != 0 }) ||
		slices.ContainsFunc(piece.Things, func(thing twpiece.Thing) bool {
			return thing.Tile == tile && piece.Looks[thing.Look].Tag == "ground"
		})
}

func (surveyor *surveyor) target(plane string, portal *twpack.Portal) (Position, error) {
	if portal.Plane != 0 {
		var err error
		if plane, err = surveyor.text(portal.Plane); err != nil {
			return Position{}, err
		}
	}
	level, x, y := portal.Layer, portal.X, portal.Y
	if portal.Kind == twpack.PortalAnchor {
		id, err := surveyor.text(portal.Anchor)
		if err != nil {
			return Position{}, err
		}
		anchor, found, err := surveyor.pack.Anchor(surveyor.ctx, plane, id)
		if err != nil || !found {
			return Position{}, errors.Join(errors.New("an exit leads to an anchor that is not there"), err)
		}
		level, x, y = anchor.Layer, anchor.X, anchor.Y
	}
	if isFar(x>>chunkBits, y>>chunkBits) {
		return Position{}, errFar
	}
	return Position{Plane: plane, Level: level, X: middle(x), Y: middle(y)}, nil
}

var errFar = errors.New("a chunk is further away than browsers can be told")

func isFar(cx, cy int64) bool {
	const last = play.MaximumTile / ChunkTiles
	return min(cx, cy) < -last-1 || max(cx, cy) > last
}

func (surveyor *surveyor) text(id uint32) (string, error) {
	if text, known := surveyor.strings[id]; known {
		return text, nil
	}
	text, found, err := surveyor.pack.String(surveyor.ctx, id)
	if err != nil || !found {
		return "", errors.Join(errors.New("a text is missing"), err)
	}
	surveyor.strings[id] = text
	return text, nil
}

func (surveyor *surveyor) definition(id string) (*definition, error) {
	if known := surveyor.definitions[id]; known != nil {
		return known, nil
	}
	row, found, err := surveyor.pack.Definition(surveyor.ctx, "proto", id)
	if err != nil || !found {
		return nil, errors.Join(errors.New("a definition is missing"), err)
	}
	var document struct {
		Fields map[string]any `json:"fields"`
	}
	if err := json.Unmarshal([]byte(row.Document), &document); err != nil {
		return nil, err
	}
	all, inherited := fields{}, fields(nil)
	// The pack has been verified, so this ends.
	if base, _ := document.Fields[surveyor.rules.Inherits].(string); base != "" {
		found, err := surveyor.definition(base)
		if err != nil {
			return nil, err
		}
		inherited, all = found.fields, found.fields.clone()
	}
	own := fields{}
	for name, value := range document.Fields {
		all.set(name, value)
		own.set(name, value)
	}
	if err := all.staysYounger(inherited); err != nil {
		return nil, fmt.Errorf("the definition %q: %w", id, err)
	}
	made := surveyor.define(all, own)
	surveyor.definitions[id] = made
	return made, nil
}

// judgeObject returns the definition of an object with what the object changes.
func (surveyor *surveyor) judgeObject(object *twpack.Object) (*definition, error) {
	id, err := surveyor.text(object.Proto)
	if err != nil {
		return nil, err
	}
	base, err := surveyor.definition(id)
	if err != nil || len(object.Fields) == 0 {
		return base, err
	}
	own, err := surveyor.changes(object)
	if err != nil {
		return nil, err
	}
	all := base.fields.clone()
	for name, value := range own {
		all[name] = value
	}
	if err := all.staysYounger(base.fields); err != nil {
		return nil, fmt.Errorf("a thing made from %q: %w", id, err)
	}
	return surveyor.define(all, own), nil
}

// changes returns the fields that an object has itself.
func (surveyor *surveyor) changes(object *twpack.Object) (fields, error) {
	own := make(fields, len(object.Fields))
	for _, field := range object.Fields {
		name, err := surveyor.text(field.Name)
		if err != nil {
			return nil, err
		}
		var value any
		switch field.Kind {
		case twpack.FieldBool:
			value = field.Bool
		case twpack.FieldInteger:
			value = float64(field.Integer)
		case twpack.FieldNumber:
			value = field.Number
		case twpack.FieldString:
			if value, err = surveyor.text(field.String); err != nil {
				return nil, err
			}
		case twpack.FieldJSON:
			if err := json.Unmarshal([]byte(field.JSON), &value); err != nil {
				return nil, err
			}
		}
		own.set(name, value)
	}
	return own, nil
}

// judge follows the rules for pieces where they say something, so that server
// and browser agree. The names of the other fields are explained in
// docs/WORLD_FIELDS.md of atrinik/content.
func (surveyor *surveyor) judge(own fields) verdict {
	rules := surveyor.rules
	matches := func(condition twpiece.Condition) bool { return own.match(condition, rules.Defaults) }

	var found verdict
	found.ground = slices.ContainsFunc(rules.Ground, matches)
	found.opaque = slices.ContainsFunc(rules.Opaque, matches)
	if slices.ContainsFunc(rules.Passages, matches) {
		found.passage = true // It stops nobody, and sight.
		return found
	}
	for _, body := range rules.Bodies {
		if matches(body.When) {
			found.square, found.round = body.Is == "square", body.Is == "round"
			break
		}
	}
	switch own.text("kind") {
	case "door":
		found.door = Touched
		found.barred = own.text("key") != ""
		found.staysOpen = time.Duration(own.number("door.stays_open_seconds") * float64(time.Second))
	case "gate":
		found.door = Moved
		found.open = !own.flag("blocks_movement")
	case "inventory_check":
		found.barred = own.flag("inventory_check.blocks_passage") && own.flag("inventory_check.must_have_item")
	case "exit":
		found.exit = true
		found.automatic = own.flag("works_when_walked_on") || own.number("actions_per_second") > 0
		// Nobody sees what no rule shows, whatever the reason.
		found.hidden = slices.ContainsFunc(rules.HiddenExits, matches) ||
			!slices.ContainsFunc(rules.Show, func(show twpiece.Show) bool { return matches(show.When) })
	}
	return found
}

// fields has the value of every field by its path. A group changes only the
// fields it holds.
type fields map[string]any

func (own fields) flag(name string) bool { return own[name] == true }

func (own fields) number(name string) float64 {
	value, _ := own[name].(float64)
	return value
}

// whole is a number that counts something. No world needs more than a million.
func (own fields) whole(name string, least int) int {
	return int(min(max(own.number(name), float64(least)), 1e6))
}

func (own fields) text(name string) string {
	value, _ := own[name].(string)
	return value
}

func (own fields) clone() fields {
	copied := make(fields, len(own)+4)
	for path, value := range own {
		copied[path] = value
	}
	return copied
}

func (own fields) set(path string, value any) {
	// An age group is a word. Taken apart, a mistake in it would be the same as none.
	if group, ok := value.(map[string]any); ok && path != ageGroup {
		for name, inner := range group {
			own.set(path+"."+name, inner)
		}
		return
	}
	own[path] = value
}

func (own fields) match(condition twpiece.Condition, defaults map[string]twpiece.Value) bool {
	for path, wanted := range condition {
		value := own[path]
		if value == nil {
			value = defaults[path]
		}
		isWanted := func(value any) bool {
			return slices.ContainsFunc(wanted, func(one twpiece.Value) bool { return one == value })
		}
		if list, ok := value.([]any); ok {
			if !slices.ContainsFunc(list, isWanted) {
				return false
			}
		} else if !isWanted(value) {
			return false
		}
	}
	return true
}

// checkRules refuses what match cannot compare.
func checkRules(rules *twpiece.Rules) error {
	conditions := slices.Concat(rules.Ground, rules.Opaque, rules.Passages, rules.HiddenExits)
	for _, body := range rules.Bodies {
		conditions = append(conditions, body.When)
	}
	for _, show := range rules.Show {
		conditions = append(conditions, show.When)
	}
	for _, condition := range conditions {
		for path, values := range condition {
			for _, value := range values {
				switch value.(type) {
				case nil, bool, string:
				default:
					return fmt.Errorf("the piece rules compare %s with a number", path)
				}
			}
		}
	}
	return nil
}

// placeOf finds the name and music of a zone. A zone has the music of the one
// around it, unless it has its own. The name is that of the innermost zone
// with one.
func (surveyor *surveyor) placeOf(zone levelZone) (uint16, error) {
	if index, known := surveyor.zones[zone]; known {
		return index, nil
	}
	var place Place
	for id := zone.zone; id != "" && (place.Name == "" || place.Music == ""); {
		row, found, err := surveyor.pack.Zone(surveyor.ctx, zone.plane, id)
		if err != nil || !found {
			return 0, errors.Join(errors.New("a zone is missing"), err)
		}
		var document struct {
			Name       string `json:"name"`
			Properties struct {
				Music string `json:"music"`
			} `json:"properties"`
		}
		if err := json.Unmarshal([]byte(row.Document), &document); err != nil {
			return 0, err
		}
		place = Place{cmp.Or(place.Name, document.Name), cmp.Or(place.Music, document.Properties.Music)}
		id = row.Parent
	}
	if max(len(place.Name), len(place.Music)) > play.MaximumTextBytes {
		return 0, errors.New("the name or music of a zone is too long")
	}
	index, known := surveyor.placeIndex[place]
	if !known {
		if len(surveyor.world.places) > 1<<16-1 {
			return 0, errors.New("there are too many places")
		}
		index = uint16(len(surveyor.world.places))
		surveyor.world.places = append(surveyor.world.places, place)
		surveyor.placeIndex[place] = index
	}
	surveyor.zones[zone] = index
	return index, nil
}
