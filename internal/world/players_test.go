package world

import (
	"slices"
	"testing"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/fight"
)

func TestPlayerLooks(t *testing.T) {
	t.Parallel()
	world := loadTown(t)
	looks := world.PlayerLooks()
	want := []PlayerLook{{ID: "dwarf_female", Race: "dwarf", IsFemale: true, Look: looks[0].Look, Strength: 1, Fighter: fight.Player{Health: 1, Race: "dwarf"}}, {ID: "human_male", Race: "human", IsMale: true, Look: looks[1].Look, Strength: 1, Fighter: fight.Player{Health: 1, Race: "human"}}}
	if !slices.Equal(looks, want) {
		t.Fatalf("%+v", looks)
	}
	if look := world.Look(looks[0].Look); look != (Look{Image: "dwarf.111"}) {
		t.Error(look)
	}
	if look := world.Look(looks[1].Look); look != (Look{Image: "human.111", Animation: "human_male"}) {
		t.Error(look)
	}
	for id, want := range map[string]string{"dwarf_female": "dwarf_female", "": "human_male", "gone": "human_male"} {
		if look := world.PlayerLook(id); look.ID != want {
			t.Errorf("%q is %q", id, look.ID)
		}
	}
}

func TestRoomsHaveATile(t *testing.T) {
	t.Parallel()
	world := loadTown(t)
	if len(world.cut.Rooms) == 0 {
		t.Fatal("the test world has no hidden room")
	}
	for room := range world.cut.Rooms {
		if found, isHidden := world.Room(world.RoomTile(room)); !isHidden || found != room {
			t.Error(room, found, isHidden)
		}
	}
	if _, isHidden := world.Room(character.Tile{Plane: "gone", X: 1, Y: 1}); isHidden {
		t.Error("a room on a plane that is not there")
	}
}
