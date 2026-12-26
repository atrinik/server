package fight

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

func table() Levels {
	levels := Levels{}
	for level := range int64(20) {
		one := Level{Experience: 1000 << level, Colors: [DangerCount]int64{0, level - 1, level, level + 1, level + 2, level + 3, level + 4}}
		if level == 0 {
			one.Experience = 0
		}
		levels = append(levels, one)
	}
	return levels
}

func rat() *Creature {
	return &Creature{Health: 5500, Damage: 4500, Hit: 1, Range: 20, Armor: 10, Attack: Percents{Cleave: 80}, Race: "rat", Delay: 4 * time.Second, Experience: 102}
}

func human() (*Player, *Weapon) {
	return &Player{Attributes: Attributes{13, 13, 13, 13, 13}, Health: 8, Mana: 4, Hit: 2, Range: 20, Race: "human"},
		&Weapon{Damage: 1000, Attack: Percents{Impact: 100}, Delay: time.Second}
}

func chance() *rand.Rand { return rand.New(rand.NewPCG(1, 2)) }

func TestChance(t *testing.T) {
	t.Parallel()
	for _, one := range []struct{ hit, armor, width, want int64 }{
		{0, 0, 20, 950}, {0, 11, 20, 500}, {0, 20, 20, 50}, {0, 1000, 20, 50}, {1000, 0, 20, 950}, {5, 16, 0, 500}, {3, 11, 20, 650},
	} {
		if got := Chance(&Body{Hit: one.hit, Range: one.width}, &Body{Armor: one.armor}); got != one.want {
			t.Error(one, got)
		}
	}
	// It is as often as it says.
	random, hits := chance(), 0
	attacker, target := &Body{Hit: 0, Range: 20, Damage: 1000, Attack: Percents{Slash: 100}}, &Body{Armor: 11}
	for range 100_000 {
		if Strike(attacker, target, random).IsHit {
			hits++
		}
	}
	if hits < 49_000 || hits > 51_000 {
		t.Error(hits)
	}
}

func TestDamage(t *testing.T) {
	t.Parallel()
	random := chance()
	attack := Percents{Slash: 60, Poison: 20, LifeSteal: 20, Paralyze: 100}
	least, most := int64(1<<40), int64(0)
	for range 10_000 {
		blow := Hurt(10_000, &attack, &Body{Protection: Percents{Slash: 50, Poison: 100}, Absorb: 10}, random)
		if blow.Poison != 0 || blow.Stolen == 0 || blow.Kind != Slash || blow.Stolen >= blow.Harm {
			t.Fatalf("%+v", blow)
		}
		least, most = min(least, blow.Harm), max(most, blow.Harm)
	}
	// (30 + 20) % of it, less a tenth, times 0.8 to 1.
	if least < 3590 || least > 3620 || most > 4502 || most < 4480 {
		t.Error(least, most)
	}
	harmless := Hurt(10_000, &attack, &Body{Protection: Percents{Slash: 500, Poison: 100, LifeSteal: 100}, Absorb: 100}, random)
	if harmless.Harm != 0 || harmless.Poison != 0 || harmless.Stolen != 0 {
		t.Errorf("%+v", harmless)
	}
	if hurt := Hurt(1000, &Percents{Fire: 100}, &Body{Protection: Percents{Fire: -100}}, random); hurt.Harm < 1600 || hurt.Harm > 2000 {
		t.Errorf("weakness to fire: %+v", hurt)
	}
	blocked := 0
	for range 10_000 {
		if blow := Strike(&Body{Hit: 1000, Damage: 1000, Attack: Percents{Slash: 100}}, &Body{Block: 1000}, random); blow.IsHit && blow.Harm == 0 {
			blocked++
		}
	}
	if blocked < 4500 || blocked > 5000 {
		t.Error("blocked", blocked)
	}
	slayer := &Body{Hit: 1000, Damage: 1000, Attack: Percents{Slash: 100}, Slays: "rat"}
	found := int64(0)
	for range 100 {
		found = max(found, Strike(slayer, &Body{Race: "rat"}, random).Harm)
		if Strike(slayer, &Body{}, random).Harm > 1000 {
			t.Fatal("slays everybody")
		}
	}
	if found < 1600 || found > 1750 {
		t.Error(found)
	}
}

// A fight is the same again with the same source of chance.
func TestReplay(t *testing.T) {
	t.Parallel()
	play := func(seed uint64) []Blow {
		random := rand.New(rand.NewPCG(seed, 1))
		player, weapon := human()
		me, _ := player.Body(&Gear{}, weapon, Skills{1, 1, 1}, false)
		it := rat().Body(1)
		var blows []Blow
		for range 50 {
			blows = append(blows, Strike(&me, &it, random), Strike(&it, &me, random))
		}
		return blows
	}
	if one := play(1); !slices.Equal(one, play(1)) || slices.Equal(one, play(2)) {
		t.Error("not the same, or always the same")
	}
}

func TestBodies(t *testing.T) {
	t.Parallel()
	first := rat().Body(1)
	if first.MaxHealth != 14_142 || first.Damage != 2524 || first.Hit != 2 || first.Armor != 11 {
		t.Errorf("%+v", first)
	}
	for level, last := int64(2), first; level < 116; level++ {
		now := rat().Body(level)
		if now.MaxHealth <= last.MaxHealth || now.Damage <= last.Damage || now.Hit <= last.Hit || now.Armor <= last.Armor {
			t.Fatal("not stronger at level", level)
		}
		last = now
	}
	player, weapon := human()
	me, has := player.Body(&Gear{}, weapon, Skills{1, 1, 1}, false)
	if me.MaxHealth != 32_000 || me.MaxMana != 16_000 || me.Damage != 1375 || me.Hit != 3 || me.Armor != 1 || has != player.Attributes {
		t.Errorf("%+v", me)
	}
	weak, _ := player.Body(&Gear{}, weapon, Skills{1, 1, 1}, true)
	if weak.MaxHealth != 25_600 || weak.Damage != 1100 || weak.MaxMana != me.MaxMana {
		t.Errorf("%+v", weak)
	}
	gear := &Gear{Attributes: Attributes{Strength: 5, Dexterity: 4, Constitution: 5}, Health: 1000, Hit: 2, Armor: 3, Block: 200, Absorb: 200, Healing: 10,
		Attack: Percents{Fire: 5}, Protection: Percents{Slash: 7}}
	strong, has := player.Body(gear, weapon, Skills{1, 1, 1}, false)
	if strong.MaxHealth != 36_200 || strong.Damage != 1512 || strong.Hit != 7 || strong.Armor != 6 || strong.Block != 50 || strong.Absorb != 90 ||
		strong.Healing != 603 || strong.Attack != (Percents{Impact: 100, Fire: 5}) || strong.Protection[Slash] != 7 || has.Strength != 18 {
		t.Errorf("%+v", strong)
	}
	// The worst that items can do leaves somebody who can still live.
	cursed, _ := player.Body(&Gear{Attributes: Attributes{-1000, -1000, -1000, -1000, -1000}, Health: -1e9, Mana: -1e9, Damage: -1e9, Healing: -1000, Block: -5, Absorb: -5},
		weapon, Skills{1, 1, 1}, true)
	if cursed.MaxHealth != Whole || cursed.MaxMana != 0 || cursed.Damage != 0 || cursed.Healing != 0 || cursed.Block != 0 || cursed.Absorb != 0 {
		t.Errorf("%+v", cursed)
	}
}

func TestLevels(t *testing.T) {
	t.Parallel()
	levels := table()
	for experience, want := range map[int64]int64{0: 1, 1999: 1, 2000: 2, 3999: 2, 4000: 3, 1 << 50: 20, -5: 1} {
		if got := levels.Of(experience); got != want {
			t.Error(experience, got)
		}
	}
	if from, next := levels.Bounds(2); from != 2000 || next != 4000 {
		t.Error(from, next)
	}
	if from, next := levels.Bounds(20); from != 1000<<19 || next != 0 {
		t.Error(from, next)
	}
	for creature, want := range map[int64]Danger{1: Grey, 8: Grey, 9: Green, 10: Blue, 11: Yellow, 12: Orange, 13: Red, 14: Purple, 100: Purple} {
		if got := levels.Danger(11, creature); got != want {
			t.Error(creature, got)
		}
	}
	for _, one := range []struct {
		color                        Danger
		difficulty, least, low, high int64
	}{{Green, 11, 1, 9, 9}, {Purple, 11, 1, 14, 15}, {Green, 1, 1, 1, 1}, {Yellow, 1, 5, 5, 5}, {Purple, 20, 1, 20, 20}, {Grey, 11, 3, 3, 3}, {Purple, 500, 60, 60, 60}} {
		if low, high := levels.Range(one.color, one.difficulty, one.least); low != one.low || high != one.high {
			t.Error(one, low, high)
		}
	}
}

func TestReward(t *testing.T) {
	t.Parallel()
	levels := table()
	if got := levels.Reward(100, 1, 1); got != 100 {
		t.Error(got)
	}
	if levels.Reward(100, 3, 1) <= levels.Reward(100, 2, 1) || levels.Reward(100, 2, 5) != 0 {
		t.Error("a stronger one does not give more, or a grey one something")
	}
	// Nobody gets several levels for one far above.
	if far := levels.Reward(100, 19, 1); far != levels.Reward(100, 4, 1) || far >= 2000 {
		t.Error(far)
	}
	// What it is worth as in Classic: green, blue, yellow, orange, red, purple.
	for creature, want := range map[int64]int64{9: 1983, 10: 9590, 11: 23157, 12: 33600, 13: 37141, 14: 40726} {
		if got := levels.Reward(100, creature, 11); got != want {
			t.Error("level", creature, "gives", got)
		}
	}
	for level := int64(1); level < 19; level++ {
		if levels.Reward(100, level, level) <= 0 || levels.Reward(100, level+1, level+1) <= levels.Reward(100, level, level) {
			t.Error("level", level)
		}
	}
	var none Levels
	if none.Of(1<<40) != 1 || none.Reward(100, 1, 1) != 0 || none.Danger(1, 50) != Yellow {
		t.Error("a world without levels")
	}
	if from, next := none.Bounds(1); from != 0 || next != 0 {
		t.Error(from, next)
	}
	if low, high := none.Range(Red, 9, 4); low != 4 || high != 4 {
		t.Error(low, high)
	}
}
