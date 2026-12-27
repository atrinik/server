package game

import (
	"context"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"unsafe"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/weather"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

var loadWinter = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/winter.twpack")
})

// The places of winter.twpack: a meadow in the mountains with a fire, and a hut with one.
var (
	mountain = place{"overworld", 0, 200.5, 1636.5}
	hut      = place{"overworld", 0, 213.5, 1656.5}
	isle     = place{"overworld", 0, 235.5, 1636.5}
)

// winterDay is one on which it freezes in the mountains, and does not in the village.
var winterDay = weather.Date{Year: 3, Month: 4, Day: 14, Hour: 12}

// newWinter is a game with this weather everywhere. It can be changed later.
func newWinter(t testing.TB, here *weather.Here, spawns ...world.Spawn) *Game {
	t.Helper()
	places, err := loadWinter()
	if err != nil {
		t.Fatal(err)
	}
	sky, err := weather.New(places.WeatherAreas(), weather.Secret{1}, places.Calendar("overworld").When(winterDay), nil)
	if err != nil {
		t.Fatal(err)
	}
	game := New(Options{World: places, Sky: sky, Seed: [2]uint64{1, 2}})
	game.here = func(int) weather.Here { return *here }
	clear(game.dens)
	for index := range spawns {
		spawns[index].Every = 60 * 60 * ticksPerSecond * TickTime
	}
	game.populate(spawns)
	for _, dens := range game.dens {
		for _, den := range dens {
			den.due = 1
		}
	}
	return game
}

// winterCreature is a creature of this world, by its name.
func winterCreature(t testing.TB, name string) world.Creature {
	t.Helper()
	places, err := loadWinter()
	if err != nil {
		t.Fatal(err)
	}
	for _, spawn := range places.Spawns() {
		for _, one := range spawn.Creatures {
			if places.Look(one.Look).Name == name {
				one.Weight, one.Hours = 1, nil
				return one
			}
		}
	}
	t.Fatal("no", name)
	return world.Creature{}
}

// hiker is a player whose page knows about the weather.
type hiker struct {
	*speaker
	cold  Cold
	told  int // how often
	steps uint32
}

func hike(t *testing.T, game *Game, id session.Character, place place, list ...saved.Item) *hiker {
	t.Helper()
	hiker := &hiker{speaker: &speaker{warrior: &warrior{carrier: &carrier{T: t, game: game, id: id}}}}
	hiker.enter(at(archer(list...), place))
	return hiker
}

func (hiker *hiker) enter(state *saved.State) {
	hiker.Helper()
	hiker.cold = Cold{}
	hiker.speaker.enter(state, Entry{SeesWeather: true})
	hiker.feel()
}

func (hiker *hiker) feel() {
	for _, update := range hiker.updates {
		if update.Own != nil && update.Own.Cold != nil {
			hiker.cold = *update.Own.Cold
			hiker.told++
		}
	}
}

func (hiker *hiker) wait(seconds int) {
	hiker.Helper()
	for range seconds * ticksPerSecond {
		hiker.tick()
		hiker.feel()
	}
	if now := hiker.me().outside.told(); hiker.cold != now {
		hiker.Fatalf("the page knows of %+v, not of %+v", hiker.cold, now)
	}
}

func (hiker *hiker) move(place place) {
	hiker.me().putAt(place)
	hiker.wait(1)
}

// speed is how far the character gets in a tick, in tiles.
func (hiker *hiker) speed() float64 {
	hiker.Helper()
	before := hiker.me().at
	const count = 6
	for range count {
		hiker.steps++
		hiker.visit.Steps(hiker.steps, []Direction{{0, 127}})
		hiker.tick()
		hiker.feel()
	}
	return math.Hypot(float64(hiker.me().at.X-before.X), float64(hiker.me().at.Y-before.Y)) / count / unit
}

func (hiker *hiker) expectSpeed(what string, want float64) {
	hiker.Helper()
	hiker.speed() // A new speed begins a few steps later.
	if got := hiker.speed() / StepTiles; math.Abs(got-want) > 0.01 {
		hiker.Errorf("%s one walks at %.2f of the usual speed, not %.2f", what, got, want)
	}
}

func TestDeepSnowSlows(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		depth                         int64
		path, road, old, meadow, load float64
	}{
		{10_000, 1, 1, 0.9, 1, 0.85}, {40_000, 1, 1, 0.9, 0.9, 0.75}, {70_000, 1, 0.9, 0.85, 0.85, 0.7}, {99_000, 1, 0.9, 0.75, 0.75, 0.6},
	} {
		game := newWinter(t, &weather.Here{Depth: test.depth})
		player := hike(t, game, 1, mountain)
		on := func(what string, x float64, want float64) {
			player.move(place{"overworld", 0, x, 1634.5})
			player.expectSpeed(what, want)
		}
		on("on a path", 192.5, test.path)
		on("on a road", 193.5, test.road)
		on("on old snow", 194.5, test.old)
		on("in the meadow", 197.5, test.meadow)
		on("on the isle", 230.5, 1)
		player.move(hut)
		if player.me().outside.snow != 0 {
			t.Error("snow slows in the hut")
		}
		// 23 kg of 20 are three steps, and all is added.
		loaded := hike(t, game, 2, mountain, saved.Item{Definition: "stone_block", Count: 2}, saved.Item{Definition: "sword", Count: 1})
		steps := loaded.me().load.Slowness()
		loaded.wait(1)
		if want := min(steps+loaded.me().outside.snow, items.SlowSteps); loaded.me().slowness() != want {
			t.Errorf("a load of %d steps in snow of %d: %d", steps, loaded.me().outside.snow, loaded.me().slowness())
		}
	}
}

func TestSnowSlowsCreatures(t *testing.T) {
	t.Parallel()
	rat, bat := winterCreature(t, "big rat"), winterCreature(t, "bat")
	rat.Speed, bat.Speed = 1, 1
	game := newWinter(t, &weather.Here{Depth: 99_000}, spawnAt(mountain, rat), spawnAt(place{mountain.plane, 0, mountain.x + 5, mountain.y}, bat))
	player := hike(t, game, 1, place{mountain.plane, 0, mountain.x, mountain.y + 4})
	player.wait(2)
	seen := 0
	for _, den := range game.awake {
		if den.who == nil {
			t.Fatal("nobody is there")
		}
		creature, slow := den.who.creature, 1.0
		if den.who.creature.kind.IsOverSnow {
			seen++
		} else {
			slow = 0.75
			den.who.putAt(place{"overworld", 0, 192.5, 1650.5})
		}
		usual := game.gaitOf(1)
		if math.Abs(creature.calm.step-usual.step*slow) > 1e-9 || math.Abs(creature.fast.step-chaseTimes*usual.step*slow) > 1e-9 || creature.near.step != creature.calm.step || creature.calm.finder != usual.finder {
			t.Errorf("%+v", creature)
		}
	}
	player.wait(1)
	for _, den := range game.awake { // On the path it is as fast as ever.
		if den.who.creature.snow != 0 || den.who.creature.calm != game.gaitOf(1) {
			t.Error("still slow")
		}
	}
	if seen != 1 {
		t.Error(seen, "fly")
	}
}

// A character without clothes gets as cold as it can be, and nothing worse happens.
func TestColdTiresAndNeverKills(t *testing.T) {
	t.Parallel()
	game := newWinter(t, &weather.Here{Snow: 50, Degrees: -20})
	player := hike(t, game, 1, mountain)
	player.wait(10)
	if player.cold != (Cold{2, 100}) {
		t.Fatalf("after 10 s: %+v", player.cold)
	}
	told := player.told
	if player.wait(100); player.told-told != 20 || player.cold.Now != 22 {
		t.Errorf("told %d times in 100 s, and it is %+v", player.told-told, player.cold)
	}
	me := player.me()
	me.fighter.health, me.hero.mana = fight.Whole, 0
	if player.wait(5); me.fighter.health == fight.Whole || me.hero.mana == 0 {
		t.Error("nothing comes back, though it is not that cold yet")
	}
	player.expectSpeed("while a little cold", 1)
	me.outside.cold = 50 * coldPoint
	me.fighter.health, me.hero.mana = fight.Whole, 0
	player.must(Request{Act: Rest, Down: true, LastStep: player.steps})
	player.feel()
	if player.wait(20); me.fighter.health != fight.Whole || me.hero.mana != 0 || !me.isSitting() {
		t.Error("it comes back in the cold, health", me.fighter.health, "mana", me.hero.mana)
	}
	player.must(Request{Act: Rest})
	if me.numbed(40) != 40 {
		t.Error("slow hands too early")
	}
	if player.wait(8 * 60); player.cold != (Cold{100, 100}) || me.fighter.health != fight.Whole {
		t.Fatalf("%+v, health %d", player.cold, me.fighter.health)
	}
	player.expectSpeed("while very cold", 0.85)
	if me.numbed(40) != 46 {
		t.Error("a strike takes", me.numbed(40))
	}
	if player.wait(20 * 60); len(player.died) > 0 || me.fighter.health != fight.Whole {
		t.Error("the cold does harm")
	}

	// In the hut it gets warm by 2 in a second, and by its fire by 4.
	player.move(hut)
	if player.cold != (Cold{98, 0}) || me.fighter.health == fight.Whole {
		t.Errorf("in the hut: %+v, health %d", player.cold, me.fighter.health)
	}
	if me.slowness() != 0 {
		t.Error("slow in the hut")
	}
	player.move(place{"overworld", 0, 215.5, 1656.5})
	before := player.cold.Now
	if player.wait(5); before-player.cold.Now != 20 {
		t.Errorf("by the fire: from %d to %+v", before, player.cold)
	}
	// Behind the wall it does not warm, and by the one in the meadow it does.
	player.move(place{"overworld", 0, 219.2, 1655.5})
	if player.cold.Goal != 100 {
		t.Errorf("behind the wall of the hut: %+v", player.cold)
	}
	player.move(place{"overworld", 0, 203.5, 1640.5})
	before = player.cold.Now
	if player.wait(3); player.cold.Goal != 0 || before-player.cold.Now != 12 {
		t.Errorf("by the campfire: %+v after %d", player.cold, before)
	}
	player.move(place{"overworld", 0, 201.5, 1640.5})
	if player.cold.Goal != 100 {
		t.Errorf("4 tiles from the campfire: %+v", player.cold)
	}
	// On the gentle isle it is warm enough.
	me.outside.cold = 90 * coldPoint
	player.move(isle)
	me.fighter.health = fight.Whole
	if player.wait(5); player.cold != (Cold{84, 0}) || me.fighter.health == fight.Whole || me.outside.isNumb() {
		t.Errorf("on the isle: %+v, health %d", player.cold, me.fighter.health)
	}
}

func TestClothesKeepWarm(t *testing.T) {
	t.Parallel()
	coat, boots, hat := worn("fur_coat", "cloak", 1), worn("fur_boots", "feet", 1), worn("fur_hat", "head", 1)
	const degrees = -29
	game := newWinter(t, &weather.Here{Degrees: degrees})
	for id, test := range []struct {
		list   []saved.Item
		warmth int
	}{
		{nil, 0}, {[]saved.Item{{Definition: "fur_coat", Count: 1}}, 0}, {[]saved.Item{coat}, 20}, {[]saved.Item{coat, boots}, 26}, {[]saved.Item{coat, boots, hat}, 30},
	} {
		player := hike(t, game, session.Character(id+1), mountain, test.list...)
		player.wait(1)
		if want := min(max(-10*(degrees+test.warmth), 0), 100); int(player.cold.Goal) != want || player.me().outside.warmth != int64(test.warmth) {
			t.Errorf("with %d degrees of clothes at %d: %+v, not %d", test.warmth, degrees, player.cold, want)
		}
	}
	// What is taken off does not warm.
	player := hike(t, game, 9, mountain, coat)
	player.must(Request{Act: TakeOff, Item: one(player.warrior.carried, "fur_coat").ID})
	player.feel()
	if player.wait(1); player.me().outside.warmth != 0 {
		t.Error("a coat in the bag warms")
	}
}

func TestLeavingWarmsNobody(t *testing.T) {
	t.Parallel()
	for minutes, want := range map[int]uint8{0: 70, 9: 70, 11: 0} {
		game := newWinter(t, &weather.Here{Snow: 50, Degrees: -20})
		player := hike(t, game, 1, mountain)
		player.me().outside.cold = 70 * coldPoint
		game.Remove(1)
		game.Tick()
		for range minutes * 60 * ticksPerSecond {
			game.Tick()
		}
		if player.enter(at(archer(), mountain)); player.cold.Now != want {
			t.Errorf("after %d minutes: %+v", minutes, player.cold)
		}
		if len(game.chills) > 0 {
			t.Error("it is still remembered")
		}
	}
	// Nor does a lost connection.
	game := newWinter(t, &weather.Here{Snow: 50, Degrees: -20})
	player := hike(t, game, 1, mountain)
	player.me().outside.cold = 70 * coldPoint
	game.Leave(player.visit)
	for range 10 * ticksPerSecond {
		game.Tick()
	}
	if player.enter(nil); player.cold.Now != 72 {
		t.Errorf("after 10 s without a connection: %+v", player.cold)
	}
	// Whoever never comes back is forgotten.
	game.Remove(1)
	for range 2*chillTicks + 2 {
		game.Tick()
	}
	if len(game.chills) > 0 {
		t.Error("it is remembered for ever")
	}
}

// Nothing in the fog is told: neither people, creatures, loot and chests nor doors.
func TestFogHides(t *testing.T) {
	t.Parallel()
	rat := winterCreature(t, "big rat")
	rat.Wanders, rat.Notices = false, 18
	east := func(tiles float64) place { return place{"overworld", 0, mountain.x + tiles, mountain.y + 25} }
	// The door at 212,1662 is 11 tiles away.
	from := east(1.5)
	for strength, sees := range map[int64]bool{0: true, 40: true, 60: true, 80: true, 100: false} {
		game := newWinter(t, &weather.Here{Fog: strength}, spawnAt(place{"overworld", 0, from.x - 9.4, from.y}, rat))
		player := hike(t, game, 1, from)
		other := hike(t, game, 2, place{"overworld", 0, from.x, from.y - 9.4})
		game.lay(game.heapAt(world.Position{Plane: "overworld", X: int32((from.x + 9) * unit), Y: int32((from.y - 5) * unit)}), game.options.World.Items().Item("apple", nil), 1)
		player.wait(1)
		other.updates = nil
		sight := 18
		if strength > 40 {
			sight = 18 - int(strength-40)*3/20
		}
		if game.sightOf(player.me()) != int64(sight) {
			t.Fatal("one sees", game.sightOf(player.me()), "tiles at", strength)
		}
		if (len(player.others) == 2) != sees || !sees && len(player.others) > 0 {
			t.Errorf("fog of %d: the player sees %d others", strength, len(player.others))
		}
		if (len(player.things) == 1) != sees {
			t.Errorf("fog of %d: the player sees %d things", strength, len(player.things))
		}
		if hasDoor := len(player.me().view.tiles) > 0; hasDoor != sees {
			t.Errorf("fog of %d: the door is told of: %t", strength, hasDoor)
		}
		hunting := game.effort.Hunting > 0
		if hunting != sees {
			t.Errorf("fog of %d: the rat is after somebody: %t", strength, hunting)
		}
	}
}

// When the fog comes, those who stand still lose sight as well, and get it back.
func TestFogComesAndGoes(t *testing.T) {
	t.Parallel()
	here := &weather.Here{}
	game := newWinter(t, here)
	from := place{"overworld", 0, 202.5, 1661.5}
	player, other := hike(t, game, 1, from), hike(t, game, 2, place{"overworld", 0, 202.5, 1649.5})
	apple := game.options.World.Items().Item("apple", nil)
	game.lay(game.heapAt(world.Position{Plane: "overworld", X: int32(213.5 * unit), Y: int32(1660.5 * unit)}), apple, 1)
	player.wait(1)
	other.wait(1)
	if len(player.others) != 1 || len(player.things) != 1 || len(other.others) != 1 || len(player.me().view.tiles) != 1 {
		t.Fatal("not everything is in sight")
	}
	player.must(Request{Act: Aim, Thing: slices.Collect(func(yield func(uint32) bool) {
		for id := range player.others {
			yield(id)
		}
	})[0]})
	here.Fog = 100
	player.wait(1)
	if len(player.others) > 0 || len(player.things) > 0 || player.target.ID != 0 {
		t.Errorf("in the fog the player still sees %d others and %d things, and the target %d", len(player.others), len(player.things), player.target.ID)
	}
	// What becomes of the door meanwhile is not told.
	door := game.options.World.Level("overworld", 0).Spot(212, 1662)
	if door == nil {
		t.Fatal("no door")
	}
	game.open(door)
	for range 5 {
		player.tick()
		for _, update := range player.updates {
			if update.Sight != nil && len(update.Sight.Tiles) > 0 {
				t.Fatal("the door opens in the fog")
			}
		}
	}
	here.Fog = 0
	player.wait(1)
	if len(player.others) != 1 || len(player.things) != 1 {
		t.Error("the fog is gone, and the player does not see everything")
	}
}

func mountains(game *Game) int {
	return slices.IndexFunc(game.options.World.WeatherAreas(), func(area weather.Area) bool { return area.ID == "mountains" })
}

// Between two the shorter distance counts, whoever is in the fog.
func TestSightIntoFog(t *testing.T) {
	t.Parallel()
	game := newWinter(t, &weather.Here{Fog: 100})
	inside, outside := hike(t, game, 1, hut), hike(t, game, 2, place{"overworld", 0, 213.5, 1645.5})
	if in, out := game.sightOf(inside.me()), game.sightOf(outside.me()); in != 18 || out != 9 {
		t.Error(in, out)
	}
	at := walk.Position{X: 213 * unit, Y: 1645 * unit}
	if game.isInSight(inside.me(), 0, at) {
		t.Error("from the hut one sees far into the fog")
	}
	// The isle has no effects: from its edge one sees far there, and not into the mountains.
	outside.me().putAt(place{"overworld", 0, 225.5, 1636.5})
	if !game.isInSight(outside.me(), 0, walk.Position{X: 240 * unit, Y: 1636 * unit}) || game.isInSight(outside.me(), 0, walk.Position{X: 214 * unit, Y: 1636 * unit}) {
		t.Error("the edge of the fog is wrong")
	}
}

func TestShotsInFog(t *testing.T) {
	t.Parallel()
	rat := winterCreature(t, "big rat")
	rat.Wanders, rat.Notices = false, 0
	for strength, hits := range map[int64]bool{0: true, 100: false} {
		game := newWinter(t, &weather.Here{Fog: strength}, spawnAt(place{"overworld", 0, mountain.x + 9.5, mountain.y}, rat))
		player := hike(t, game, 1, mountain)
		target, _ := game.wayOf(player.me(), 1, 0, 12*unit)
		if (target != nil) != hits {
			t.Errorf("fog of %d: a shot hits somebody: %t", strength, target != nil)
		}
		// Of a shot that leads into the fog one sees the part that is near.
		shot, isSeen := game.shotFor(player.me(), &flight{by: player.me(), from: player.me().at, to: walk.Position{X: player.me().at.X + 14*unit, Y: player.me().at.Y}, plane: "overworld", ticks: 20})
		if length := float64(shot.To.X-shot.From.X) / unit; !isSeen || hits != (length == 14) || !hits && (length > 9 || length < 8.8) {
			t.Errorf("fog of %d: of 14 tiles one sees %.2f", strength, length)
		}
	}
}

// Fire does less in the rain and frost more in the snow, to players and creatures alike.
func TestWeatherChangesHarm(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		here                   weather.Here
		fire, frost, lightning int64
	}{
		"rain": {weather.Here{Rain: 100}, 80, 100, 110}, "snow": {weather.Here{Snow: 100}, 90, 110, 100}, "a shower": {weather.Here{Rain: 20}, 100, 100, 100},
	} {
		game := newWinter(t, &test.here, spawnAt(place{"overworld", 0, mountain.x + 3, mountain.y}, winterCreature(t, "big rat")))
		player := hike(t, game, 1, mountain)
		player.wait(1)
		harm := func(who *character, kind fight.Kind) int64 {
			body := *game.bodyOf(who)
			body.Protection, body.Absorb = fight.Percents{}, 0
			var attack fight.Percents
			attack[kind] = 100
			wet := fight.Hurt(100_000, &attack, &body, rand.New(rand.NewPCG(1, 2)))
			body.Exposed = fight.Percents{}
			dry := fight.Hurt(100_000, &attack, &body, rand.New(rand.NewPCG(1, 2)))
			return (wet.Harm*100 + dry.Harm/2) / dry.Harm
		}
		check := func(what string, who *character, fire, frost, lightning int64) {
			if got := [4]int64{harm(who, fight.Fire), harm(who, fight.Cold), harm(who, fight.Electricity), harm(who, fight.Slash)}; got != [4]int64{fire, frost, lightning, 100} {
				t.Errorf("%s, %s: %v percent", name, what, got)
			}
		}
		check("a player", player.me(), test.fire, test.frost, test.lightning)
		check("a creature", game.awake[0].who, test.fire, test.frost, test.lightning)
		player.move(hut)
		check("in the hut", player.me(), 100, 100, 100)
		player.move(isle)
		check("on the isle", player.me(), 100, 100, 100)
	}
}

func TestRainPutsOutTorches(t *testing.T) {
	t.Parallel()
	torch, lamp := saved.Item{Definition: "torch", Count: 2}, saved.Item{Definition: "lamp", Count: 1}
	lit := func(player *hiker) string {
		for _, one := range player.warrior.carried {
			if one.Worn == items.Light {
				return one.Name
			}
		}
		return ""
	}
	shortest, longest := math.MaxInt, 0
	for id := range 12 {
		game := newWinter(t, &weather.Here{Rain: 50})
		game.piles.random = rand.New(rand.NewPCG(uint64(id), 1))
		player := hike(t, game, 1, hut, torch, lamp)
		player.must(Request{Act: UseItem, Item: one(player.warrior.carried, "torch").ID})
		if lit(player) != "torch" {
			t.Fatal("a torch does not burn in the hut")
		}
		if player.wait(200); lit(player) != "torch" {
			t.Fatal("it goes out in the hut")
		}
		player.move(mountain)
		seconds := 1
		for ; lit(player) == "torch"; seconds++ {
			if player.wait(1); seconds > 200 {
				t.Fatal("it burns on in the rain")
			}
		}
		shortest, longest = min(shortest, seconds), max(longest, seconds)
		if count := player.me().carried.Find(player.me().carried.Stacks[0].Key).Count; count != 2 {
			t.Error("a torch is lost:", count)
		}
		if id > 0 {
			continue
		}
		wet := one(player.warrior.carried, "torch").ID
		if refusal := player.ask(Request{Act: UseItem, Item: wet}); refusal != items.TooWet {
			t.Error("lighting it in the rain:", refusal)
		}
		if refusal := player.ask(Request{Act: Wear, Item: wet, Slot: items.Light}); refusal != items.TooWet {
			t.Error("holding it in the rain:", refusal)
		}
		player.must(Request{Act: UseItem, Item: one(player.warrior.carried, "lamp").ID})
		player.feel()
		if player.wait(80); lit(player) != "lamp" { // It has oil for 100 s.
			t.Error("the rain puts out a lamp")
		}
		player.move(isle)
		player.must(Request{Act: UseItem, Item: one(player.warrior.carried, "torch").ID})
		player.feel()
		if player.wait(200); lit(player) != "torch" {
			t.Error("it goes out on the gentle isle")
		}
	}
	if shortest < 58 || longest > 183 || longest-shortest < 30 {
		t.Errorf("it goes out after %d to %d seconds", shortest, longest)
	}
}

// Each switch works by itself, and without any the weather does nothing.
func TestSwitches(t *testing.T) {
	t.Parallel()
	for index, effects := range []weather.Effects{{}, {SnowSlows: true}, {LimitsSight: true}, {Chills: true}, {ChangesHarm: true}} {
		game := newWinter(t, &weather.Here{Snow: 60, Fog: 100, Depth: 99_000, Degrees: -20})
		game.airs[mountains(game)].Effects = effects
		player := hike(t, game, 1, mountain)
		player.wait(5)
		me := player.me()
		got := [4]bool{me.outside.snow > 0, game.sightOf(me) < 18, me.outside.cold > 0, game.bodyOf(me).Exposed != fight.Percents{}}
		var want [4]bool
		if index > 0 {
			want[index-1] = true
		}
		if got != want {
			t.Errorf("%+v: %v", effects, got)
		}
	}
}

// Where the weather does nothing anywhere, the game does not even look at it.
func TestNoSwitches(t *testing.T) {
	t.Parallel()
	places, err := loadWinter()
	if err != nil {
		t.Fatal(err)
	}
	for _, does := range []bool{true, false} {
		areas := slices.Clone(places.WeatherAreas())
		for index := range areas {
			if !does {
				areas[index].Effects = weather.Effects{}
			}
		}
		if got := newAirs(areas) != nil; got != does {
			t.Errorf("with effects: %t, and the game looks at the weather: %t", does, got)
		}
	}
}

// Many players in fog that comes and goes, for the race detector: their sights are looked
// at side by side.
func TestManyInFog(t *testing.T) {
	t.Parallel()
	here := &weather.Here{}
	game := newWinter(t, here)
	game.lookers = 4
	var all []*Visit
	for id := range 40 {
		state := at(archer(), place{"overworld", 0, 198.5 + float64(id%8), 1630.5 + 3*float64(id/8)})
		all = append(all, game.Enter(Entry{ID: session.Character(id + 1), Seat: 1, Name: "Hero", State: state, Strength: 100, SeesItems: true, SeesWeather: true}))
	}
	for tick := range uint32(5 * ticksPerSecond) {
		if here.Fog = 0; tick/ticksPerSecond%2 == 1 {
			here.Fog = 100
		}
		game.Tick()
		for index, visit := range all {
			visit.Steps(tick+1, []Direction{{int8(index%3*60 - 60), 90}})
			if _, err := visit.Take(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Whoever has an older page gets cold and slow as well, and is not told of a number that
// the page does not know.
func TestOlderPagesInTheCold(t *testing.T) {
	t.Parallel()
	game := newWinter(t, &weather.Here{Snow: 60, Fog: 100, Depth: 99_000, Degrees: -20})
	player := &speaker{warrior: &warrior{carrier: &carrier{T: t, game: game, id: 1}}}
	player.enter(at(archer(), mountain), Entry{})
	for range 20 * ticksPerSecond {
		player.tick()
		for _, update := range player.updates {
			if update.Own != nil && update.Own.Cold != nil {
				t.Fatal("an older page is told of the cold")
			}
		}
	}
	if me := player.me(); me.outside.cold == 0 || me.slowness() != 5 {
		t.Error("nothing happens to somebody with an older page")
	}
}

// Go rounds the size of what it allocates up, here to 3456 or 4096 bytes, of which it needs 8
// itself. With 4096 all characters need the same few lines of the processor's cache, and 500
// on one spot take 15 % more time. What is not needed in every tick belongs behind a pointer.
func TestSizeOfACharacter(t *testing.T) {
	if size := unsafe.Sizeof(character{}); size > 3456-8 {
		t.Errorf("a character has %d bytes", size)
	} else {
		t.Log(size, "bytes")
	}
}
