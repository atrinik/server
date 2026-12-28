package world

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/seraphinastudios/tilewright-world/go/twpack"
)

func TestSpawns(t *testing.T) {
	t.Parallel()
	if spawns := loadTown(t).Spawns(); len(spawns) != 0 {
		t.Fatal(spawns)
	}
	world, err := Load(t.Context(), "testdata/creatures.twpack")
	if err != nil {
		t.Fatal(err)
	}
	rat, wasp, guard := Look{"big rat", "rat.111", "rat"}, Look{"giant wasp", "wasp.111", "wasp"}, Look{"guard", "guard.111", ""}
	type creature struct {
		look Look
		Creature
	}
	const twenty = 20 * time.Second
	want := []struct {
		at        Position
		every     time.Duration
		oneIn     int
		isCertain bool
		creatures []creature
	}{
		{at("overworld", -1, 57, 1657), twenty, 1, false, []creature{{rat, Creature{Weight: 1, Level: 1, Speed: 0.848, Notices: 3}}}},
		// Without a table of levels, a colour says nothing.
		{at("overworld", -1, 62, 1658), twenty, 8, true, []creature{{rat, Creature{Weight: 1, Level: 5, Speed: 0.848, Notices: 3}}}},
		{at("overworld", 0, 40, 1651), twenty, 8, true, []creature{{rat, Creature{Weight: 1, Level: 1, Speed: 0.848, Notices: 3}}}},
		// The faction of the second one takes over whom its parent hates.
		{at("overworld", 0, 50, 1651), twenty, 8, true, []creature{
			{wasp, Creature{Weight: 1, Level: 1, Speed: 1.6, Wanders: true, WanderX: 4, WanderY: 2}},
			{rat, Creature{Weight: 3, Level: 1, Speed: 0.848, Notices: 3}}}},
		{at("overworld", 0, 44, 1636), twenty, 8, true, []creature{{guard, Creature{Weight: 1, Level: 60, Speed: 0.96, StandsStill: true, OpensDoors: true}}}},
		{at("overworld", 0, 35, 1633), 0, 8, true, []creature{{rat, Creature{Weight: 1, Level: 1, Speed: 0.848}}}},
	}
	spawns := world.Spawns()
	if len(spawns) != len(want) {
		t.Fatalf("%+v", spawns)
	}
	for index, want := range want {
		got := spawns[index]
		if got.At != want.at || got.Every != want.every || got.OneIn != want.oneIn || got.FirstIsCertain != want.isCertain || len(got.Creatures) != len(want.creatures) {
			t.Errorf("%+v, want %+v", got, want)
			continue
		}
		for index, want := range want.creatures {
			got := got.Creatures[index]
			if look := world.Look(got.Look); look != want.look {
				t.Error(look, want.look)
			}
			if isEnemy := want.look != guard; (got.Fighter != nil) != isEnemy {
				t.Error(want.look.Name, "can be attacked:", !isEnemy)
			}
			want.MostLevel, got.Fighter = want.Level, nil
			if got.Look = 0; got != want.Creature {
				t.Errorf("%+v, want %+v", got, want.Creature)
			}
		}
	}
	if len(world.looks) != 4+len(world.players) || world.Look(0) != (Look{}) {
		t.Error(world.looks) // Nothing of those that are left out.
	}
	// Creatures change no piece, and none says where they appear.
	town := loadTown(t)
	if len(town.pieces) != len(world.pieces) {
		t.Error(len(world.pieces), "pieces, not", len(town.pieces))
	}
	for name, piece := range world.pieces {
		if _, same := town.pieces[name]; !same {
			t.Error("a piece differs")
		}
		for _, word := range []string{"rat", "wasp", "guard", "ghost", "leaf", "dragon", "spawn", "beasts"} {
			if bytes.Contains(piece.Plain, []byte(word)) {
				t.Error("a piece says", word)
			}
		}
	}
}

// TestRealSpawns takes the pack that ATRINIK_TEST_PACK names and says what is
// in it.
func TestRealSpawns(t *testing.T) {
	t.Parallel()
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		t.Skip("no pack")
	}
	world, err := Load(context.Background(), pack)
	if err != nil {
		t.Fatal(err)
	}
	notice, solid, passage, hidden, never, near := 0, 0, 0, 0, 0, 0
	for _, spawn := range world.Spawns() {
		x, y := spawn.At.Tile()
		cell := world.Level(spawn.At.Plane, spawn.At.Level).Cell(x, y)
		isNear := spawn.At.Plane == "overworld" && max(x-36, 36-x, y-1651, 1651-y) <= 70
		if cell.Solid || !cell.Ground {
			if solid++; isNear {
				near++
				t.Log("nobody can stand at", spawn.At.Level, x, y, world.Look(spawn.Creatures[0].Look).Name)
			}
		} else if cell.Opaque {
			passage++
		}
		if cell.Hidden {
			hidden++
		}
		if spawn.Every == 0 {
			never++
		}
		if spawn.Creatures[0].Notices > 0 {
			notice++
		}
	}
	t.Log(len(world.Spawns()), "places,", notice, "notice players;", solid, "where nobody can stand,", near, "of them near Brynknot;",
		passage, "in passages,", hidden, "in hidden rooms,", never, "without tries;", len(world.looks)-1, "looks")
}

// Odd values in the world do not become odd work for the server.
func TestOddCreatures(t *testing.T) {
	t.Parallel()
	surveyor := &surveyor{world: &World{looks: make([]Look, 1)}, lookIndex: make(map[Look]uint16), factions: map[string]*bool{"open": nil}}
	made, err := surveyor.creature(&twpack.Object{}, fields{"spawn.weight": 1e30, "level": -5.0, "monster.sight_range": -1.0, "monster.wanders": true, "monster.movement_pattern": "none"}, levelZone{})
	if err != nil || made != (Creature{Weight: 1e6, Look: 1, Level: 1, MostLevel: 1, Wanders: true, StandsStill: true}) {
		t.Errorf("%+v %v", made, err)
	}
	for _, field := range []string{"is_flying", "is_at_home_in_snow"} {
		if made, err := surveyor.creature(&twpack.Object{}, fields{field: true}, levelZone{}); err != nil || !made.IsOverSnow {
			t.Error(field, "does not keep a creature from being slowed by snow", err)
		}
	}
	if _, err := surveyor.creature(&twpack.Object{}, fields{"faction.name": "open"}, levelZone{}); err == nil {
		t.Error("a faction above itself is accepted")
	}
	long, err := surveyor.look(Look{Name: strings.Repeat("n", 100), Image: "i"})
	if err != nil {
		t.Fatal(err)
	}
	drawn, err := surveyor.look(Look{Name: "bones", Animation: "bones"})
	if err != nil {
		t.Fatal(err)
	}
	for _, corpse := range []uint16{0, long, drawn} {
		if after, err := surveyor.corpseOf(corpse, strings.Repeat("a", 60)); after != corpse || err != nil {
			t.Error(corpse, after, err)
		}
	}
	if _, err := surveyor.look(Look{Name: strings.Repeat("n", 100), Image: strings.Repeat("i", MostLookBytes-99)}); err == nil {
		t.Error("long names are accepted")
	}
}
