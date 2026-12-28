package world

import (
	"os"
	"testing"
	"time"

	"github.com/atrinik/server/internal/fight"
)

func TestFighters(t *testing.T) {
	t.Parallel()
	world, err := Load(t.Context(), "testdata/fights.twpack")
	if err != nil {
		t.Fatal(err)
	}
	if levels := world.Levels(); len(levels) != 20 || levels.Of(4000) != 3 || levels.Danger(1, 4) != fight.Purple {
		t.Errorf("%+v", levels)
	}
	skills := world.Skills()
	if len(skills) != 4 || skills[0] != (Skill{"skill_find_traps", "find traps", "icon_find.111", 20}) || skills[1].Percent != 0 || skills[3].Percent != 100 {
		t.Errorf("%+v", skills)
	}
	if unarmed := world.Unarmed(); unarmed.Attack != (fight.Percents{fight.Impact: 100}) || unarmed.Delay != time.Second || unarmed.Skill != "skill_unarmed" {
		t.Errorf("%+v", unarmed)
	}
	if world.PoisonLook() != (Look{Name: "poison", Image: "poisoning.111"}) {
		t.Error(world.PoisonLook())
	}
	human, dwarf := world.PlayerLook("human_male").Fighter, world.PlayerLook("dwarf_female").Fighter
	if human != (fight.Player{Attributes: fight.Attributes{Strength: 13, Dexterity: 13, Constitution: 13, Intelligence: 13, Power: 13}, Health: 8, Mana: 4, Hit: 2, Range: 20, Race: "human"}) ||
		dwarf.Strength != 15 || dwarf.Power != 13 || dwarf.Race != "dwarf" {
		t.Errorf("%+v %+v", human, dwarf)
	}
	found := make(map[string][]Creature)
	for _, spawn := range world.Spawns() {
		for _, one := range spawn.Creatures {
			name := world.Look(one.Look).Name
			found[name] = append(found[name], one)
		}
	}
	rat, wasp := found["big rat"][0], found["giant wasp"][0]
	for _, one := range found["big rat"] {
		if len(one.Fighter.Carries) > 0 {
			rat = one
		}
	}
	want := fight.Creature{Health: 5500, Damage: 4500, Hit: 1, Range: 20, Armor: 10, Attack: fight.Percents{fight.Cleave: 80}, Protection: fight.Percents{fight.Cold: 25},
		Race: "rat", Delay: 4 * time.Second, Experience: 102}
	if rat.Fighter.Creature != want || rat.Fighter.Loot != "rat" || world.Look(rat.Fighter.Corpse).Name != "dead rat" || rat.Level != 1 || rat.MostLevel != 1 {
		t.Errorf("%+v", rat.Fighter)
	}
	// Its corpse has the picture of a corpse and the animation of the creature.
	for corpse, want := range map[uint16]Look{rat.Fighter.Corpse: {"dead rat", "corpse_rat.111", "rat"}, wasp.Fighter.Corpse: {"corpse", "corpse.111", "wasp"}} {
		if look := world.Look(corpse); look != want {
			t.Errorf("%+v", look)
		}
	}
	// What stays with its owner is not among it.
	if has := rat.Fighter.Carries; len(has) != 2 || has[0].Item.Definition() != "sword" || has[0].OneIn != 1 || has[1].Item.Definition() != "ring" || has[1].OneIn != 4 {
		t.Errorf("%+v", has)
	}
	// Red where the difficulty is 2 is level 4. It acts 1.6 times a second.
	if wasp.Level != 4 || wasp.MostLevel != 4 || wasp.Notices != 0 || world.Look(wasp.Fighter.Corpse).Name != "corpse" || wasp.Fighter.Healing != 4000 {
		t.Errorf("%+v %+v", wasp, wasp.Fighter)
	}
	if found["guard"][0].Fighter != nil {
		t.Error("a guard can be attacked")
	}
	for _, one := range found["big rat"] {
		// Green where the difficulty is 7 is level 5.
		if one.Level != 1 && (one.Level != 5 || one.MostLevel != 5) {
			t.Errorf("%+v", one)
		}
	}
}

// TestRealFighters says what is in the pack that ATRINIK_TEST_PACK names.
func TestRealFighters(t *testing.T) {
	t.Parallel()
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		t.Skip("no pack")
	}
	world, err := Load(t.Context(), pack)
	if err != nil {
		t.Fatal(err)
	}
	attackable, noCorpse, harmless, carries := 0, 0, 0, 0
	levels := make(map[int]int)
	for _, spawn := range world.Spawns() {
		for _, one := range spawn.Creatures {
			if one.Fighter == nil {
				continue
			}
			attackable++
			if one.Fighter.Corpse == 0 {
				noCorpse++
			}
			if one.Fighter.Damage == 0 {
				harmless++
			}
			carries += len(one.Fighter.Carries)
			if spawn.At.Plane == "overworld" && spawn.At.Level == -1 && max(spawn.At.X>>10-36, 36-spawn.At.X>>10, spawn.At.Y>>10-1651, 1651-spawn.At.Y>>10) <= 70 {
				levels[one.Level]++
			}
		}
	}
	t.Log(attackable, "can be attacked,", noCorpse, "leave no corpse,", harmless, "do no harm,", carries, "things of their own; levels in the sewers:", levels,
		"skills:", len(world.Skills()), "levels:", len(world.Levels()), "unarmed:", *world.Unarmed())
}
