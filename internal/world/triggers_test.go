package world

import (
	"os"
	"slices"
	"testing"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/story"
	"github.com/seraphinastudios/tilewright-world/go/twpack"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

func TestTriggers(t *testing.T) {
	t.Parallel()
	world, err := Load(t.Context(), "testdata/triggers.twpack")
	if err != nil {
		t.Fatal(err)
	}
	level := world.Level("overworld", 0)
	for _, one := range []struct {
		x, y int64
		name string
	}{{33, 1652, "secret_well"}, {33, 1653, "secret_well"}, {38, 1652, "secret_draught"}, {40, 1652, "secret_pit"}, {52, 1651, "secret_echo"}, {34, 1652, ""}, {35, 1653, ""}, {1 << 40, 1, ""}} {
		triggers := level.Reached(one.x, one.y)
		if one.name == "" && len(triggers) != 0 || one.name != "" && (len(triggers) != 1 || triggers[0] != world.Stories().Triggers[one.name]) {
			t.Errorf("%+v: %v", one, triggers)
		}
	}
	if len(world.Level("overworld", -1).Reached(33, 1652)) != 0 || len(world.Level("nowhere", 0).Reached(33, 1652)) != 0 {
		t.Error("triggers in the wrong place")
	}
	if !world.IsThere("wall", "old well", "overworld", 0, 33, 1650, nil) || world.IsThere("wall", "old well", "overworld", 0, 34, 1650, nil) ||
		world.IsThere("floor", "old well", "overworld", 0, 33, 1650, nil) || world.IsThere("wall", "old well", "overworld", 1, 33, 1650, nil) {
		t.Error("the well is elsewhere")
	}
	var found []string
	for _, loose := range world.Loose() {
		if loose.Trigger != nil {
			found = append(found, loose.Item.Definition())
		}
	}
	if slices.Sort(found); !slices.Equal(found, []string{"cress", "cress", "idol"}) {
		t.Error(found)
	}
}

// Mistakes are found when the world loads.
func TestMistakesInPlaces(t *testing.T) {
	t.Parallel()
	misspelled := &World{marks: map[mark]map[twpiece.Tile][]int{{"wall", "old wel"}: {}}}
	if misspelled.checkMarks() == nil {
		t.Error("an item is used on nothing")
	}
	book := &story.Book{Triggers: map[string]*story.Trigger{"r": {When: story.Reach}, "p": {When: story.PickUp}, "u": {When: story.UseItem}}}
	places, err := Load(t.Context(), "testdata/triggers.twpack")
	if err != nil {
		t.Fatal(err)
	}
	catalog := places.Items()
	surveyor := &surveyor{world: &World{stories: book}, strings: map[uint32]string{0: "plain"}, definitions: map[string]*definition{"plain": {fields: fields{}}}}
	event := func(name string) twpack.Object {
		id := uint32(name[0])
		surveyor.strings[id] = name
		surveyor.definitions[name] = &definition{fields: fields{"kind": "event", "event.does": name}}
		return twpack.Object{Proto: id}
	}
	for _, test := range []struct {
		what    string
		inside  []twpack.Object
		loose   int
		isRight bool
	}{
		{"nothing", nil, 0, true}, {"a place", []twpack.Object{event("r")}, 0, true}, {"two on one tile", []twpack.Object{event("r"), event("r")}, 0, true},
		{"an item", []twpack.Object{event("p")}, 1, true}, {"both", []twpack.Object{event("p"), event("r")}, 1, true}, {"a use", []twpack.Object{event("u")}, 0, true},
		{"one that is missing", []twpack.Object{event("x")}, 0, false}, {"no item", []twpack.Object{event("p")}, 0, false},
		{"money", []twpack.Object{event("p")}, 1, false},
		{"twice", []twpack.Object{event("p"), event("p")}, 1, false},
		{"inside of something", []twpack.Object{{Inventory: []twpack.Object{event("r")}}}, 0, false},
		{"a use inside of something", []twpack.Object{{Inventory: []twpack.Object{event("u")}}}, 0, true},
	} {
		loose := make([]Loose, test.loose)
		for index := range loose {
			loose[index].Item = catalog.Item("apple", nil)
			if test.what == "money" {
				loose[index].Item = catalog.Money()
			}
		}
		if err := surveyor.addTriggers(&area{}, &twpack.Object{Inventory: test.inside}, loose); (err == nil) != test.isRight {
			t.Errorf("%s: %v", test.what, err)
		}
	}
}

// A well in a hidden room is there only for whoever has found the room, although
// its tile belongs to none.
func TestMarksInHiddenRooms(t *testing.T) {
	t.Parallel()
	world, err := Load(t.Context(), "testdata/triggers.twpack")
	if err != nil {
		t.Fatal(err)
	}
	room, isHidden := world.Room(character.Tile{Plane: "overworld", Level: -1, X: 64, Y: 1657})
	if !isHidden || !world.IsKnown("overworld", -1, 63, 1657, nil) {
		t.Fatal("the room of the test is not as it should be")
	}
	if world.IsThere("wall", "old well", "overworld", -1, 63, 1657, nil) || !world.IsThere("wall", "old well", "overworld", -1, 63, 1657, []int{room}) {
		t.Error("the well is shown to the wrong players")
	}
}

func TestBeginningElsewhere(t *testing.T) {
	t.Parallel()
	const pack = "testdata/town.twpack"
	usual, err := Load(t.Context(), pack)
	if err != nil {
		t.Fatal(err)
	}
	if usual.Beginning() != usual.Start() || !usual.Level("overworld", -1).Cell(63, 1658).Hidden {
		t.Error("a world without the island does not begin at the start")
	}
	if at := Brynknot(); usual.Start() != At(at.Plane, at.Layer, at.X, at.Y) {
		t.Error("the start is not in Brynknot but at", usual.Start())
	}
	// Where somebody begins is no hidden room.
	world, err := LoadFrom(t.Context(), pack, &twpiece.Tile{Plane: "overworld", Layer: -1, X: 63, Y: 1658})
	if err != nil {
		t.Fatal(err)
	}
	if world.Beginning() != At("overworld", -1, 63, 1658) || world.Start() != usual.Start() || world.Level("overworld", -1).Cell(63, 1658).Hidden {
		t.Error(world.Beginning(), world.Start())
	}
	for _, tile := range []twpiece.Tile{
		{Plane: "overworld", X: 33, Y: 1654}, {Plane: "nowhere", X: 36, Y: 1651}, {Plane: "overworld", X: 1 << 30, Y: 1651}, {Plane: "overworld", Layer: 9, X: 36, Y: 1651},
	} {
		if _, err := LoadFrom(t.Context(), pack, &tile); err == nil {
			t.Error("somebody begins at", tile)
		}
	}
}

func TestUsualBeginning(t *testing.T) {
	t.Parallel()
	inRoom := twpiece.Tile{Plane: "overworld", Layer: -1, X: 63, Y: 1658}
	nowhere := twpiece.Tile{Plane: "nowhere", X: 1, Y: 2}
	for _, check := range []struct {
		beginning *twpiece.Tile
		usual     twpiece.Tile
		starts    int
		rooms     int // Whoever begins in the only hidden room knows it.
	}{{nil, inRoom, 2, 0}, {nil, nowhere, 1, 1}, {Brynknot(), inRoom, 2, 1}, {&inRoom, nowhere, 2, 0}} {
		err := cut(t.Context(), "testdata/town.twpack", check.beginning, check.usual, func(_ *twpack.Pack, rules *twpiece.Rules, cut *twpiece.World) error {
			if len(rules.Starts) != check.starts || len(cut.Rooms) != check.rooms {
				t.Errorf("%v with %v: %v, %d hidden rooms", check.beginning, check.usual, rules.Starts, len(cut.Rooms))
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	}
}

// TestRealTriggers looks at the pack that ATRINIK_TEST_PACK names, as whoever
// begins on the ship sees it.
func TestRealTriggers(t *testing.T) {
	t.Parallel()
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		t.Skip("no pack")
	}
	world, err := Load(t.Context(), pack)
	if err != nil {
		t.Fatal(err)
	}
	if world.Beginning() != At(island.Plane, island.Layer, island.X, island.Y) {
		t.Error("new characters begin at", world.Beginning())
	}
	reaches, loose := 0, 0
	for y := int64(1800); y < 1870; y++ {
		for x := int64(-200); x < -60; x++ {
			reaches += len(world.Level("overworld", 0).Reached(x, y))
		}
	}
	for index := range world.Loose() {
		if world.Loose()[index].Trigger != nil {
			loose++
		}
	}
	if len(world.Stories().Triggers) < 5 || reaches < 49 || loose < 12 {
		t.Error(len(world.Stories().Triggers), reaches, loose)
	}
}
