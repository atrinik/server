package world

import "testing"

func TestItemsInTheWorld(t *testing.T) {
	t.Parallel()
	world, err := Load(t.Context(), "testdata/items.twpack")
	if err != nil {
		t.Fatal(err)
	}
	loose := make(map[[2]int64]Loose)
	for _, one := range world.Loose() {
		x, y := one.At.Tile()
		loose[[2]int64{x, y}] = one
	}
	if len(loose) != 6 || loose[[2]int64{37, 1651}].Count != 3 || loose[[2]int64{37, 1651}].Item.Definition() != "apple" ||
		!loose[[2]int64{39, 1652}].Item.IsMoney() || loose[[2]int64{39, 1652}].Count != 20_000 {
		t.Fatalf("%+v", loose)
	}
	chests := make(map[[2]int64]Chest)
	for _, one := range world.Chests() {
		x, y := one.At.Tile()
		chests[[2]int64{x, y}] = one
	}
	if len(chests) != 6 {
		t.Fatalf("%+v", chests)
	}
	open := chests[[2]int64{35, 1651}]
	if len(open.Holds) != 3 || open.Holds[1].Count != 2 || open.Holds[2].Count != 7 || !open.Holds[2].Item.IsMoney() || open.Key != "" || open.IsShut || world.Look(open.Look).Image != "chest.111" {
		t.Fatalf("%+v", open)
	}
	if locked, shut, corpse := chests[[2]int64{35, 1650}], chests[[2]int64{35, 1652}], chests[[2]int64{36, 1652}]; locked.Key != "iron" || !shut.IsShut || !corpse.IsCorpse || len(locked.Holds) != 2 || locked.Holds[0].IsFixed || !locked.Holds[1].IsFixed || corpse.MostGrams != 2000 {
		t.Fatalf("%+v %+v %+v", locked, shut, corpse)
	}
	if treasure := chests[[2]int64{37, 1650}].Treasures; len(treasure) != 1 || treasure[0].List != "hoard" || treasure[0].Level < 1 {
		t.Fatalf("%+v", treasure)
	}
	for _, look := range world.PlayerLooks() {
		if look.Strength != 4 || look.StartingItems != "start" {
			t.Fatalf("%+v", look)
		}
	}
	if sword := open.Holds[0].Item.Identified(); sword.Details().Copper != 100 {
		t.Fatalf("%+v", sword.Details())
	}
}
