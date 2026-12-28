package playserver

import (
	"context"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
	"google.golang.org/protobuf/proto"
)

var loadFightWorld = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/fights.twpack")
})

var fightFeatures = []playv1alpha1.Feature{featureWorld, playv1alpha1.Feature_FEATURE_WALKING, playv1alpha1.Feature_FEATURE_CORRECTIONS, playv1alpha1.Feature_FEATURE_CHARACTERS,
	playv1alpha1.Feature_FEATURE_ITEMS, playv1alpha1.Feature_FEATURE_SPEED, playv1alpha1.Feature_FEATURE_FIGHTING}

// startFights starts a server whose world has enemies in it. Nobody stays long
// after a fight.
func startFights(t *testing.T, way string, wait time.Duration) *harness {
	t.Helper()
	places, err := loadFightWorld()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return startWith(t, listener, func(options *Options) {
		running := game.New(game.Options{World: places, Save: options.Saver.(*saving.Saver).Take, LeaveAfterFight: wait})
		go running.Run(t.Context())
		options.World, options.Game, options.Limits.Resume = places, running, 20*time.Second
	}).over(way)
}

func target(request, thing uint32, attacks bool) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Target{Target: &playv1alpha1.Target{Request: request, Thing: thing, Attack: attacks}}}
}

// fighting is a browser whose character stands beside the rat. It returns
// everything that came until the own state was there. The character is the first
// of two, and was made here if it was not there.
func (harness *harness) fighting() (*browser, []*playv1alpha1.ServerMessage) {
	harness.Helper()
	player := harness.connect()
	player.send(hello(fightFeatures...))
	if told := player.next().GetHello().GetFeatures(); !slices.Equal(told, fightFeatures) {
		harness.Fatal(told)
	}
	player.login("one")
	if list := player.characters(0); len(list.GetCharacters()) == 0 {
		for number, name := range []string{"Mira", "Other"} {
			player.send(makeCharacter(uint32(number+1), name, 1))
			player.characters(uint32(number + 1))
		}
		health := int64(1_000_000)
		harness.fake.mu.Lock()
		for id := range session.Character(3) {
			state := harness.fake.states[id]
			state.Self = &character.Self{At: character.Place{Plane: "overworld", X: 39<<10 + 512, Y: 1651<<10 + 512}, Health: &health}
			harness.fake.states[id] = state
		}
		harness.fake.mu.Unlock()
	}
	player.send(enter(3, 1))
	var told []*playv1alpha1.ServerMessage
	player.until("the own state", func(message *playv1alpha1.ServerMessage) bool {
		told = append(told, message)
		return message.GetOwn() != nil
	})
	return player, told
}

// struck waits until somebody strikes at the character.
func (browser *browser) struck() {
	browser.Helper()
	browser.until("a blow", func(message *playv1alpha1.ServerMessage) bool {
		return message.GetTargeted().GetThing() != 0
	})
}

func TestFight(t *testing.T) { bothWays(t, testFight) }

func testFight(t *testing.T, way string) {
	harness := startFights(t, way, time.Second)
	player, told := harness.fighting()
	own := told[len(told)-1].GetOwn()
	if told[len(told)-2].GetInventory() == nil || !own.GetIsStart() || own.GetVitals().GetHealth() == 0 || own.GetProgress().GetLevel() != 1 || own.GetProgress().GetNextLevel() == 0 || len(own.GetFacts()) == 0 {
		t.Fatal(told)
	}
	var self uint32
	var rat *playv1alpha1.Thing
	for _, message := range told {
		self = max(self, message.GetArrived().GetOwnId())
		for _, thing := range message.GetSight().GetThings() {
			if thing.GetCanBeAttacked() && thing.GetPosition().GetX()>>10 < 44 {
				rat = thing
			}
		}
	}
	if rat == nil {
		player.until("the rat", func(message *playv1alpha1.ServerMessage) bool {
			for _, thing := range message.GetSight().GetThings() {
				if thing.GetCanBeAttacked() && thing.GetPosition().GetX()>>10 < 44 {
					rat = thing
				}
			}
			return rat != nil
		})
	}
	if rat.GetName() != "big rat" || rat.GetHealthPercent() != 100 || rat.GetDanger() == 0 {
		t.Fatal(rat)
	}
	player.send(target(4, 9999, true))
	player.until("anything else", func(message *playv1alpha1.ServerMessage) bool {
		return message.GetRefused() == nil || message.GetRefused().GetReason() == playv1alpha1.Refused_REASON_GONE
	})
	player.send(target(5, self, true))
	player.send(target(6, rat.GetId(), true))
	refused, isTarget := false, false
	hits, busy := 0, false
	for died := false; !died; {
		message := player.next()
		if refusal := message.GetRefused(); refusal != nil && refusal.GetRequest() == 5 {
			refused = refusal.GetReason() == playv1alpha1.Refused_REASON_WRONG_TARGET
		}
		if targeted := message.GetTargeted(); targeted != nil && targeted.GetThing() == rat.GetId() && targeted.GetAttacks() {
			isTarget = true
		}
		if message.GetDone().GetRequest() == 6 && !isTarget {
			t.Fatal("done, but nobody said so")
		}
		busy = busy || message.GetOwn().GetBusyTicks() == 20
		for _, hit := range message.GetFight().GetHits() {
			if hit.GetOn() != self && hit.GetDamage() != "" || hit.GetOn() == self && hit.GetResult() == playv1alpha1.Hit_RESULT_HIT && hit.GetDamage() == "" {
				t.Fatal(hit)
			}
			hits++
		}
		died = slices.Contains(message.GetSight().GetGone(), rat.GetId())
	}
	if !refused || !isTarget || hits == 0 || !busy {
		t.Error(refused, isTarget, hits, busy)
	}
	player.until("experience", func(message *playv1alpha1.ServerMessage) bool {
		return message.GetOwn().GetProgress().GetExperience() == 102 && message.GetOwn().GetSkills()[0].GetName() == "unarmed"
	})
}

func TestLeavingAFight(t *testing.T) { bothWays(t, testLeavingAFight) }

func testLeavingAFight(t *testing.T, way string) {
	harness := startFights(t, way, 1500*time.Millisecond)
	player, _ := harness.fighting()
	player.struck()
	player.send(leave(10))
	leaving := func(request uint32) {
		t.Helper()
		told := player.until("the time to wait", func(message *playv1alpha1.ServerMessage) bool {
			if message.GetCharacters().GetRequest() == request {
				t.Fatal("left at once")
			}
			return message.GetLeaving() != nil
		}).GetLeaving()
		if told.GetRequest() != request || told.GetSeconds() != 2 {
			t.Fatal(told)
		}
	}
	leaving(10)
	// The player plays on, and stays after all.
	player.send(target(11, 0, true))
	player.done(11)
	player.send(stay(9)) // Nothing waits under this number.
	player.send(stay(10))
	for {
		if refused := player.next().GetRefused(); refused != nil {
			if refused.GetRequest() != 10 || refused.GetReason() != playv1alpha1.Refused_REASON_STAYED {
				t.Fatal(refused)
			}
			break
		}
	}
	began := time.Now()
	player.send(leave(12))
	leaving(12)
	list := player.characters(12)
	if took := time.Since(began); took < time.Second || list.GetCharacters()[0].GetInWorld() {
		t.Error("left after", took, list)
	}
	if harness.server.sessions.Present(1) != 0 {
		t.Error("still there")
	}
	// What was on its way is ignored at the list.
	player.send(target(13, 0, false))
	player.send(enter(14, 2))
	player.comes()
}

func TestEnteringWaitsForTheOtherOne(t *testing.T) { bothWays(t, testEnteringWaitsForTheOtherOne) }

func testEnteringWaitsForTheOtherOne(t *testing.T, way string) {
	harness := startFights(t, way, 1500*time.Millisecond)
	player, _ := harness.fighting()
	player.struck()
	next := harness.connect()
	next.send(hello(fightFeatures...))
	next.next()
	next.login("one")
	if list := next.characters(0); !list.GetCharacters()[0].GetInWorld() {
		t.Fatal(list)
	}
	// Without a name it could not enter afterwards either.
	name := func(name string) {
		harness.fake.mu.Lock()
		harness.fake.all[1].Name = name
		harness.fake.mu.Unlock()
	}
	name("")
	next.send(enter(3, 2))
	if refused := next.next().GetRefused(); refused.GetRequest() != 3 || refused.GetReason() != playv1alpha1.Refused_REASON_NAME_MISSING {
		t.Fatal(refused)
	}
	name("Other")
	next.send(enter(1, 2))
	if told := next.until("the time to wait", func(message *playv1alpha1.ServerMessage) bool { return message.GetLeaving() != nil }).GetLeaving(); told.GetRequest() != 1 {
		t.Fatal(told)
	}
	if harness.server.sessions.Present(1) != 1 {
		t.Fatal("the first one has left at once")
	}
	next.send(stay(1))
	if refused := next.next().GetRefused(); refused.GetReason() != playv1alpha1.Refused_REASON_STAYED {
		t.Fatal(refused)
	}
	next.send(enter(2, 2))
	next.until("the time to wait", func(message *playv1alpha1.ServerMessage) bool { return message.GetLeaving() != nil })
	next.comes()
	if harness.server.sessions.Present(1) != 2 {
		t.Fatal("the second one is not there")
	}
}

func TestMakingWhileWaitingToEnter(t *testing.T) {
	t.Parallel()
	harness := startFights(t, overSocket, 5*time.Second)
	player, _ := harness.fighting()
	player.struck()
	next := harness.connect()
	next.send(hello(fightFeatures...))
	next.next()
	next.login("one")
	next.characters(0)
	next.send(enter(1, 2))
	next.until("the time to wait", func(message *playv1alpha1.ServerMessage) bool { return message.GetLeaving() != nil })
	next.send(makeCharacter(2, "Third", 1))
	next.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
}

func TestFightsNeedTheirFeature(t *testing.T) { bothWays(t, testFightsNeedTheirFeature) }

func testFightsNeedTheirFeature(t *testing.T, way string) {
	harness := startFights(t, way, time.Second)
	browser := harness.connect()
	browser.send(hello(featureWorld, playv1alpha1.Feature_FEATURE_WALKING, playv1alpha1.Feature_FEATURE_CHARACTERS, playv1alpha1.Feature_FEATURE_FIGHTING))
	if told := browser.next().GetHello().GetFeatures(); slices.Contains(told, playv1alpha1.Feature_FEATURE_FIGHTING) || len(told) != 3 {
		t.Fatal(told)
	}
	fighter, _ := harness.fighting() // Its characters start beside the rat.
	fighter.struck()
	// The same account goes on with a page that shows no fights. That is no way
	// out of one either.
	creatures := 0
	// check lets nothing about the fight pass.
	check := func(isLast func(*playv1alpha1.ServerMessage) bool) func(*playv1alpha1.ServerMessage) bool {
		return func(message *playv1alpha1.ServerMessage) bool {
			if message.GetFight() != nil || message.GetOwn() != nil || message.GetTargeted() != nil || message.GetDied() != nil || len(message.GetSight().GetHealth()) > 0 {
				t.Fatal(message)
			}
			for _, thing := range message.GetSight().GetThings() {
				if thing.GetKind() == playv1alpha1.Thing_KIND_CREATURE {
					creatures++
				}
				if thing.GetHealthPercent() != 0 || thing.GetDanger() != 0 || thing.GetCanBeAttacked() {
					t.Fatal(thing)
				}
			}
			return isLast(message)
		}
	}
	player := harness.connect()
	player.send(hello(itemFeatures...))
	player.next()
	player.login("one")
	player.characters(0)
	player.send(enter(1, 1))
	player.until("the inventory", check(func(message *playv1alpha1.ServerMessage) bool { return message.GetInventory() != nil }))
	player.send(leave(2))
	player.until("the time to wait", check(func(message *playv1alpha1.ServerMessage) bool { return message.GetLeaving().GetRequest() == 2 }))
	player.send(stay(2))
	player.until("the answer", check(func(message *playv1alpha1.ServerMessage) bool { return message.GetRefused().GetRequest() == 2 }))
	for number := uint32(1); number < 12; number++ {
		player.send(steps(number))
	}
	player.until("the last step", check(func(message *playv1alpha1.ServerMessage) bool {
		return message.GetPositions().GetSelf().GetLastStep() == 11
	}))
	if creatures == 0 {
		t.Error("no creature was there")
	}
	player.send(target(3, 0, false))
	player.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
}

// Everything of a tick comes in the order of the protocol, and all of it can be
// written.
func TestOrderOfAFight(t *testing.T) {
	t.Parallel()
	places, err := loadFightWorld()
	if err != nil {
		t.Fatal(err)
	}
	update := &game.Update{Tick: 7, Fight: &game.Fight{Hits: []game.Hit{{By: 1, On: 2, Result: 1, Amount: 3, Damage: "slash"}, {By: 2, On: 1, Result: 1}, {On: 2, Result: 2}}, Acts: []game.Acted{{Thing: 1, Kind: 1}, {Thing: 2, Kind: 1}, {Thing: 3, Kind: 4, Ticks: 8}}},
		Died: &game.Died{By: "Somebody"}, Sight: &game.Sight{Health: []game.Health{{ID: 2, Percent: 45}}},
		Inventory: &game.Inventory{}, Own: &game.OwnState{IsStart: true, Vitals: &game.Vitals{Health: 1, MaxHealth: 2}, Progress: &game.Progress{Level: 2, Experience: 2100, From: 2000, Next: 4000},
			Skills: []game.SkillState{{ID: 1, Name: "unarmed", Progress: game.Progress{Level: 1, Next: 2000}}}, Effects: []game.EffectState{{ID: 1, Kind: game.Weakness, Name: "weakness", Seconds: 300}},
			Gone: []uint32{4}, Facts: []items.Fact{{Name: "strength", Number: -13_000}}, Busy: 20},
		Targeted: &game.Target{}, Closed: 5}
	order := func() (names []string, all []*playv1alpha1.ServerMessage) {
		all = messages(update, places)
		for _, message := range all {
			if _, err := play.EncodeServer(message); err != nil {
				t.Error(err, message)
			}
			names = append(names, sentKind(message))
		}
		return names, all
	}
	names, all := order()
	if want := []string{"fight", "died", "sight", "inventory", "own", "targeted", "closed"}; !slices.Equal(names, want) {
		t.Error(names)
	}
	if acts := all[0].GetFight().GetActs(); !proto.Equal(acts[2], &playv1alpha1.Act{Thing: 3, Kind: playv1alpha1.Act_KIND_DRAW, Ticks: 8}) || acts[0].GetTicks() != 0 {
		t.Error(acts)
	}
	if hits := all[0].GetFight().GetHits(); hits[0].GetDamage() == "" || all[1].GetDied().GetBy() != "Somebody" || !proto.Equal(all[2].GetSight().GetHealth()[0], &playv1alpha1.Health{Id: 2, Percent: 45}) ||
		!all[4].GetOwn().GetEffects()[0].GetIsHarmful() || all[4].GetOwn().GetFacts()[0].GetNumber() != -13_000 {
		t.Error(all)
	}
	update.Died.IsLate = true
	if names, _ = order(); !slices.Equal(names, []string{"fight", "sight", "inventory", "own", "died", "targeted", "closed"}) {
		t.Error(names)
	}
}
