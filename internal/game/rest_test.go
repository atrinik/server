package game

import (
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
)

// sitDown asks to sit down after the steps so far.
func (warrior *warrior) sitDown() {
	warrior.Helper()
	if refusal := warrior.ask(Request{Act: Rest, Down: true, LastStep: warrior.me().lastStep}); refusal != items.None {
		warrior.Fatal(refusal)
	}
	if !warrior.isDown() {
		warrior.Fatal("does not sit down")
	}
}

// isDown says whether the character sits. The page must know the same.
func (warrior *warrior) isDown() bool {
	warrior.Helper()
	if told, is := warrior.sits[warrior.me_], warrior.me().sits; told != is {
		warrior.Fatalf("told %+v, but is %+v", told, is)
	}
	return warrior.me().isSitting()
}

func (warrior *warrior) steps(last uint32, x int8) {
	warrior.visit.Steps(last, []Direction{{x, 0}})
}

// lone is somebody with nobody around, who has little health and mana.
func lone(t *testing.T) *warrior {
	one := fightWith(t, newArena(t), 1, arena, nil)
	one.me().fighter.health, one.me().hero.mana = 1000, 0
	return one
}

func TestRestingTakesFortySeconds(t *testing.T) {
	t.Parallel()
	count := func(sits bool) int {
		hero := lone(t)
		if sits {
			hero.sitDown()
		}
		ticks, me := 0, hero.me()
		for ; me.fighter.health < me.fighter.MaxHealth || me.hero.mana < me.fighter.MaxMana; ticks++ {
			if hero.tick(); ticks > 200*ticksPerSecond {
				t.Fatal("it never ends")
			}
		}
		return ticks / ticksPerSecond
	}
	if standing, sitting := count(false), count(true); standing < 115 || standing > 125 || sitting < 38 || sitting > 44 {
		t.Errorf("%d s standing, %d s sitting", standing, sitting)
	}
}

// Whatever comes back faster does so only after a whole second on the ground.
func TestSittingDownTakesTime(t *testing.T) {
	t.Parallel()
	hero := lone(t)
	hero.sitDown()
	me := hero.me()
	sits := me.sits
	if sits.From != hero.game.tick || sits.Seated-sits.From != 30 {
		t.Fatalf("%+v in tick %d", sits, hero.game.tick)
	}
	each, isFaster := me.fighter.Healing, false
	for hero.game.tick < sits.Seated+3*ticksPerSecond {
		before := me.fighter.health
		hero.tick()
		if hero.game.tick%ticksPerSecond != 0 {
			continue
		}
		switch gained := me.fighter.health - before; {
		case hero.game.tick < sits.Seated+ticksPerSecond && gained != each, hero.game.tick >= sits.Seated+ticksPerSecond && gained != 3*each:
			t.Errorf("%d of %d in tick %d after %+v", gained, each, hero.game.tick, sits)
		case gained == 3*each:
			isFaster = true
		}
	}
	if !isFaster {
		t.Error("never faster")
	}
	// Asking again does not begin anew.
	hero.ask(Request{Act: Rest, Down: true, LastStep: me.lastStep})
	if !hero.isDown() || me.sits != sits {
		t.Errorf("%+v", me.sits)
	}
	if hero.ask(Request{Act: Rest}); hero.isDown() {
		t.Error("still sits")
	}
}

// Sitting down and standing up all the time gives nothing, at any moment of
// the second.
func TestNoGainFromSittingShortly(t *testing.T) {
	t.Parallel()
	for wait := range ticksPerSecond {
		hero := lone(t)
		for range wait {
			hero.tick()
		}
		me := hero.me()
		each, health := me.fighter.Healing, me.fighter.health
		seconds := int64(0)
		for range 10 {
			hero.sitDown()
			for hero.game.tick < me.sits.Seated+ticksPerSecond-2 {
				hero.tick()
			}
			hero.ask(Request{Act: Rest})
		}
		seconds = int64(hero.game.tick/ticksPerSecond) - int64((1+wait)/ticksPerSecond)
		if gained := me.fighter.health - health; gained > seconds*each {
			t.Errorf("after %d ticks: %d instead of %d", wait, gained, seconds*each)
		}
	}
}

func TestStepsAndSitting(t *testing.T) {
	t.Parallel()
	t.Run("a step ends it and moves", func(t *testing.T) {
		t.Parallel()
		hero := lone(t)
		hero.sitDown()
		before := hero.me().at
		hero.steps(1, 0)
		if hero.tick(); !hero.isDown() {
			t.Fatal("standing still ends it")
		}
		hero.steps(2, 127)
		if hero.tick(); hero.isDown() || hero.me().at == before {
			t.Error("a step does not end it, or does not move")
		}
	})
	t.Run("it waits for the steps before", func(t *testing.T) {
		t.Parallel()
		hero := lone(t)
		hero.ask(Request{Act: Rest, Down: true, LastStep: 2})
		if hero.isDown() {
			t.Fatal("sits before the steps")
		}
		before := hero.me().at
		hero.steps(1, 127)
		if hero.tick(); hero.isDown() || hero.me().at == before {
			t.Fatal("the first step")
		}
		hero.steps(2, 127)
		if hero.tick(); !hero.isDown() {
			t.Fatal("does not sit after the last step")
		}
	})
	t.Run("but not for long, and late ones do nothing", func(t *testing.T) {
		t.Parallel()
		hero := lone(t)
		hero.ask(Request{Act: Rest, Down: true, LastStep: 2})
		hero.until("sitting", ticksPerSecond+1, hero.isDown)
		before := hero.me().at
		hero.steps(1, 127)
		hero.tick()
		hero.steps(2, 127)
		if hero.tick(); !hero.isDown() || hero.me().at != before || hero.me().lastStep != 2 {
			t.Error("late steps did something")
		}
		hero.steps(3, 127)
		if hero.tick(); hero.isDown() || hero.me().at == before {
			t.Error("the next one does not end it")
		}
	})
	t.Run("a later step came first", func(t *testing.T) {
		t.Parallel()
		hero := lone(t)
		hero.steps(1, 0)
		hero.tick()
		hero.steps(2, 127)
		hero.tick()
		hero.steps(3, 0)
		hero.tick()
		if hero.ask(Request{Act: Rest, Down: true, LastStep: 1}); hero.isDown() {
			t.Error("sits, though the player walked on")
		}
	})
	t.Run("a later step comes while it waits", func(t *testing.T) {
		t.Parallel()
		hero := lone(t)
		hero.ask(Request{Act: Rest, Down: true, LastStep: 1})
		hero.visit.Steps(2, []Direction{{}, {127, 0}})
		for range 2 * ticksPerSecond {
			if hero.tick(); hero.isDown() {
				t.Fatal("sits, though the player walked on")
			}
		}
	})
	t.Run("asking again while seated", func(t *testing.T) {
		t.Parallel()
		hero := lone(t)
		hero.sitDown()
		hero.ask(Request{Act: Rest, Down: true, LastStep: 2})
		for range ticksPerSecond {
			hero.tick()
		}
		hero.steps(1, 127)
		if hero.tick(); !hero.isDown() {
			t.Error("a step from before the second request ends it")
		}
	})
	t.Run("walking on and sitting down again", func(t *testing.T) {
		t.Parallel()
		hero := lone(t)
		hero.sitDown()
		first := hero.me().sits
		hero.ask(Request{Act: Rest, Down: true, LastStep: 2})
		hero.steps(1, 127)
		if hero.tick(); hero.isDown() {
			t.Fatal("still sits")
		}
		hero.steps(2, 127)
		if hero.tick(); !hero.isDown() || hero.me().sits == first {
			t.Error("does not sit down again")
		}
	})
}

func TestBlowsOnWhoeverSits(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (*warrior, *character) {
		beast := kindOf(t, "big rat")
		beast.Notices = 0
		game := newArena(t, spawnAt(beside(1, 0), beast))
		hero := fightWith(t, game, 1, arena, nil)
		hero.until("a rat", 5, func() bool { return len(hero.others) == 1 })
		return hero, game.creature(0)
	}
	strike := func(hero *warrior, rat *character, blow fight.Blow) int64 {
		before := hero.me().fighter.health
		hero.game.strike(rat, hero.me(), blow, "")
		return before - hero.me().fighter.health
	}
	for _, isSeated := range []bool{false, true} {
		hero, rat := setup(t)
		hero.sitDown()
		if isSeated {
			hero.until("seated", 2*ticksPerSecond, func() bool { return hero.game.tick >= hero.me().sits.Seated })
		}
		if strike(hero, rat, fight.Blow{}); !hero.me().isSitting() {
			t.Error("a miss ends it")
		}
		if lost := strike(hero, rat, fight.Blow{IsHit: true, Harm: 2000}); lost != 3000 || hero.me().isSitting() {
			t.Errorf("seated %v: lost %d, sits %v", isSeated, lost, hero.me().isSitting())
		}
		if lost := strike(hero, rat, fight.Blow{IsHit: true, Harm: 2000}); lost != 2000 {
			t.Errorf("the second one: %d", lost)
		}
		hero.tick()
		if hits := hero.fights[0].Hits; hero.isDown() || len(hits) != 3 || hits[1].Amount != 3 || hits[2].Amount != 2 {
			t.Errorf("%+v", hits)
		}
	}
	t.Run("while it waits", func(t *testing.T) {
		hero, rat := setup(t)
		hero.ask(Request{Act: Rest, Down: true, LastStep: 5})
		if lost := strike(hero, rat, fight.Blow{IsHit: true, Harm: 2000}); lost != 2000 {
			t.Error(lost)
		}
		for range 2 * ticksPerSecond {
			if hero.tick(); hero.isDown() {
				t.Fatal("sits down after a blow")
			}
		}
	})
	t.Run("a trap", func(t *testing.T) {
		hero, _ := setup(t)
		hero.sitDown()
		before := hero.me().fighter.health
		hero.me().hero.hurts = []hurt{{2000, fight.Percents{fight.Internal: 100}}}
		hero.tick()
		if lost := before - hero.me().fighter.health; hero.isDown() || lost <= 2000 || lost > 3000 {
			t.Error("lost", lost)
		}
	})
	t.Run("poison", func(t *testing.T) {
		hero, _ := setup(t)
		hero.me().fighter.Healing = 0
		hero.me().fighter.poison.add(2000, nil, "")
		before := hero.me().fighter.health
		hero.sitDown()
		hero.until("no poison", 11*ticksPerSecond, func() bool { return hero.me().fighter.poison.left == 0 })
		if !hero.isDown() || before-hero.me().fighter.health != 2000 {
			t.Error("poison is a blow:", before-hero.me().fighter.health)
		}
	})
	t.Run("a deadly one", func(t *testing.T) {
		hero, rat := setup(t)
		hero.sitDown()
		if strike(hero, rat, fight.Blow{IsHit: true, Harm: hero.me().fighter.health*2/3 + 1000}); hero.me().hero.died == nil {
			t.Fatal("it is not half as much again")
		}
		if hero.tick(); hero.isDown() || hero.me().hero.weak == 0 {
			t.Error("the dead sit, or are not weak")
		}
		// Whoever is weak rests just as well.
		hero.me().fighter.health = 1000
		hero.sitDown()
		ticks := 0
		for ; hero.me().fighter.health < hero.me().fighter.MaxHealth; ticks++ {
			hero.tick()
		}
		if ticks < 38*ticksPerSecond || ticks > 44*ticksPerSecond {
			t.Error(ticks, "ticks")
		}
	})
}

// A creature notices whoever sits like anybody else, and strikes.
func TestCreaturesFindWhoeverSits(t *testing.T) {
	t.Parallel()
	hero := fightWith(t, newArena(t, spawnAt(beside(3, 0), kindOf(t, "big rat"))), 1, beside(-8, 0), nil)
	hero.sitDown()
	hero.me().putAt(arena)
	health := hero.me().fighter.health
	hero.until("a blow", 60*ticksPerSecond, func() bool { return hero.me().fighter.health < health && !hero.me().isSitting() })
	hero.isDown()
	if hero.target.ID == 0 || hero.target.Attacks {
		t.Errorf("%+v", hero.target)
	}
}

func TestFightingEndsSitting(t *testing.T) {
	t.Parallel()
	beast := kindOf(t, "big rat")
	beast.Notices = 0
	hero := fightWith(t, newArena(t, spawnAt(beside(4, 0), beast)), 1, arena, nil)
	hero.until("a rat", 5, func() bool { return len(hero.others) == 1 })
	hero.attack()
	hero.sitDown()
	if hero.target.ID != hero.foe() || hero.target.Attacks {
		t.Errorf("sitting down leaves %+v", hero.target)
	}
	if hero.ask(Request{Act: Aim, Thing: hero.foe()}); !hero.isDown() {
		t.Error("a target ends it")
	}
	if refusal := hero.ask(Request{Act: Aim, Thing: hero.me_, Attack: true}); refusal != items.WrongTarget || !hero.isDown() {
		t.Error("what is refused ends it", refusal)
	}
	if hero.attack(); hero.isDown() {
		t.Error("attacks and sits")
	}
	hero.sitDown()
	if hero.ask(Request{Act: Aim, Attack: true}); hero.isDown() {
		t.Error("stands ready and sits")
	}
}

func TestShotsAndSpellsEndSitting(t *testing.T) {
	t.Parallel()
	hero := shooter(t, newRange(t, spawnAt(beside(30, 30), prey(t))), 1, arena, caster("secret_mend"))
	spell := hero.spell("mend")
	hero.sitDown()
	if refusal := hero.ask(Request{Act: Cast, Spell: spell + 100}); refusal != items.Gone || !hero.isDown() {
		t.Error("what is refused ends it", refusal)
	}
	if refusal := hero.ask(Request{Act: Cast, Spell: spell}); refusal != items.None || hero.isDown() {
		t.Error("casts and sits", refusal)
	}
	// One that waits is dropped.
	hero.me().hero.mana = hero.me().fighter.MaxMana
	waits := hero.begin(Request{Act: Cast, Spell: spell})
	if hero.me().hero.waiting == nil {
		t.Fatal("does not wait")
	}
	hero.request++
	hero.visit.Ask(Request{Number: hero.request, Act: Rest, Down: true})
	hero.tick()
	if refusal, isThere := hero.laterAnswer(waits); !isThere || refusal != items.Interrupted || !hero.isDown() {
		t.Error(refusal, isThere, hero.me().sits)
	}
	// And one that waits makes the character stand up as it arrives.
	hero.me().fighter.ready = hero.game.tick + 20
	if hero.begin(Request{Act: Cast, Spell: spell}); hero.isDown() {
		t.Error("waits for its turn and sits")
	}
}

func TestSittingGoesOn(t *testing.T) {
	t.Parallel()
	hero := fightWith(t, newArena(t), 1, arena, &saved.State{Items: &saved.Items{List: []saved.Item{worn("apple", "", 2)}}})
	hero.sitDown()
	sits := hero.me().sits
	if refusal := hero.ask(Request{Act: Drop, Item: one(hero.carried, "apple").ID, Count: 1}); refusal != items.None || !hero.isDown() {
		t.Error("laying something down ends it", refusal)
	}
	// The connection breaks. The steps of the next one count from 1.
	hero.steps(40, 0)
	hero.tick()
	hero.me().rest.after = 40
	hero.game.Leave(hero.visit)
	for range 5 {
		hero.game.Tick()
	}
	if hero.enter(nil); !hero.isDown() || hero.me().sits != sits {
		t.Fatalf("%+v", hero.me().sits)
	}
	hero.steps(1, 127)
	if hero.tick(); hero.isDown() {
		t.Error("the first step does not end it")
	}
	// A wish does not outlive its connection.
	hero.ask(Request{Act: Rest, Down: true, LastStep: 100})
	hero.game.Leave(hero.visit)
	for range 2 * ticksPerSecond {
		hero.game.Tick()
	}
	if hero.enter(nil); hero.isDown() {
		t.Error("sits by a wish from before")
	}
	// Whoever leaves the world and enters again stands.
	hero.sitDown()
	state := hero.game.copyOf(hero.me()).State
	hero.game.Remove(hero.id)
	hero.game.Tick()
	if hero.enter(&state); hero.isDown() {
		t.Error("sits after entering")
	}
}

func TestExitsEndSitting(t *testing.T) {
	t.Parallel()
	hero := lone(t)
	for name, move := range map[string]func(*character){
		"on the same plane": func(me *character) {
			hero.game.moveTo(me, world.Position{Plane: arena.plane, Level: arena.level, X: me.position().X, Y: me.position().Y})
		},
		"by an exit": func(me *character) {
			spot := &world.Spot{}
			hero.game.options.World.Level(arena.plane, arena.level).Spots(0, 1600, 100, 1700, func(one *world.Spot) {
				for _, exit := range one.Exits {
					if !exit.Hidden && spot.Exits == nil {
						spot = one
					}
				}
			})
			if spot.Exits == nil {
				t.Fatal("this world has no exits")
			}
			me.at.X, me.at.Y = int64(spot.X)*unit+unit/2, int64(spot.Y)*unit+unit/2
			hero.visit.UseExit(me.view.arrival, Tile{spot.Level, spot.X, spot.Y})
			hero.tick()
		},
	} {
		hero.sitDown()
		move(hero.me())
		if hero.tick(); hero.isDown() {
			t.Error("still sits:", name)
		}
	}
}

func TestOthersSeeWhoSits(t *testing.T) {
	t.Parallel()
	game := newArena(t)
	hero, other := fightWith(t, game, 1, arena, nil), fightWith(t, game, 2, beside(1, 0), nil)
	number := func(one *warrior) uint32 { return one.me().view.finds(hero.me()) }
	hero.tick()
	other.hear()
	agrees := func(one *warrior) {
		t.Helper()
		if told := one.sits[number(one)]; number(one) == 0 || told != hero.me().sits {
			t.Errorf("%d is told %+v, but it is %+v", one.id, told, hero.me().sits)
		}
	}
	hero.sitDown()
	other.hear()
	agrees(other)
	for range 60 {
		hero.tick()
		other.hear()
		if len(other.updates) > 0 && other.updates[0].Sight != nil {
			t.Fatalf("nothing is new, but told %+v", other.updates[0].Sight)
		}
	}
	// Whoever comes later sees the same.
	later := fightWith(t, game, 3, beside(0, 1), nil)
	agrees(later)
	// A page that does not know about it is told nothing.
	blind := game.Enter(Entry{ID: 4, Seat: 1, Name: "Blind", State: &saved.State{Items: &saved.Items{}, Self: &saved.Self{At: saved.Place{Plane: arena.plane, Level: arena.level, X: int32(arena.x * unit), Y: int32(arena.y * unit)}}},
		Strength: 100, Fighter: game.options.World.PlayerLook("human_male").Fighter, SeesItems: true, SeesFights: true})
	game.Tick()
	hero.hear()
	hero.ask(Request{Act: Rest})
	other.hear()
	later.hear()
	agrees(other)
	agrees(later)
	updates, err := blind.Take()
	if err != nil || len(updates) == 0 {
		t.Fatal(updates, err)
	}
	found := 0
	for _, update := range updates {
		if update.Sight == nil {
			continue
		}
		found += len(update.Sight.Others)
		if len(update.Sight.Sitting) > 0 {
			t.Error("told of sitting")
		}
		for _, one := range update.Sight.Others {
			if one.Sitting != (Sitting{}) {
				t.Error("told of sitting")
			}
		}
	}
	if found != 3 {
		t.Error("sees", found)
	}
}

// Whoever sits stays there, also if somebody stands on the same spot.
func TestNobodyPushesWhoeverSits(t *testing.T) {
	t.Parallel()
	game := newArena(t)
	hero, other := fightWith(t, game, 1, arena, nil), fightWith(t, game, 2, beside(3, 0), nil)
	hero.sitDown()
	before := hero.me().at
	other.me().putAt(arena)
	for range 3 * ticksPerSecond {
		game.Tick()
	}
	if hero.me().at != before || other.me().at == before {
		t.Error("the wrong one makes room")
	}
}

// If more sit down at once than one message may have, the others follow, and
// everybody is told of everybody in the end.
func TestCrowdSitsDown(t *testing.T) {
	t.Parallel()
	game := newArena(t)
	watcher := fightWith(t, game, 1, arena, nil)
	const many = 300
	for id := 2; id <= many; id++ {
		game.Enter(Entry{ID: session.Character(id), Seat: 1, Name: "Somebody", State: at(archer(), arena), Strength: 100, Fighter: game.options.World.PlayerLook("human_male").Fighter,
			SeesItems: true, SeesFights: true, SeesResting: true})
	}
	watcher.until("everybody", 60, func() bool { return len(watcher.others) == many-1 })
	for _, isDown := range []bool{true, false} {
		for _, one := range game.characters {
			if one.id == 1 {
				continue
			}
			if game.sit(one, &Request{Act: Rest, Down: isDown, LastStep: one.lastStep}); one.isSitting() != isDown {
				t.Fatal("does not do it")
			}
		}
		want := 0
		if isDown {
			want = many - 1
		}
		updates := 0
		watcher.until("everybody is told of", 5, func() bool {
			for _, update := range watcher.updates {
				if update.Sight != nil && len(update.Sight.Sitting) > 0 {
					if updates++; len(update.Sight.Sitting) > game.mostOthers {
						t.Fatal("too many at once:", len(update.Sight.Sitting))
					}
				}
			}
			return len(watcher.sits) == want
		})
		if updates < 2 {
			t.Error("all at once, so this shows nothing")
		}
	}
}
