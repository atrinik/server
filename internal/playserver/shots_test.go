package playserver

import (
	"context"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/world"
)

var loadShotWorld = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/shots.twpack")
})

func TestShots(t *testing.T) { bothWays(t, testShots) }

func testShots(t *testing.T, way string) {
	places, err := loadShotWorld()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	harness := startWith(t, listener, func(options *Options) {
		running := game.New(game.Options{World: places, Save: options.Saver.(*saving.Saver).Take})
		go running.Run(t.Context())
		options.World, options.Game = places, running
	}).over(way)
	player := harness.connect()
	player.send(hello(fightFeatures...))
	player.next()
	player.login("one")
	player.characters(0)
	player.send(makeCharacter(1, "Mira", 1))
	player.characters(1)
	harness.fake.mu.Lock()
	state := harness.fake.states[1]
	state.Self = &character.Self{At: character.Place{Plane: "overworld", X: 37<<10 + 512, Y: 1645<<10 + 512}}
	state.Items = &character.Items{List: []character.Item{{Definition: "star", Count: 5, Slot: "ranged"}}}
	state.Spells = &character.Spells{List: []character.Spell{{Name: "secret_magic_dart"}}}
	harness.fake.states[1] = state
	harness.fake.mu.Unlock()
	player.send(enter(2, 1))
	star := uint32(0)
	own := player.until("the own state", func(message *playv1alpha1.ServerMessage) bool {
		for _, item := range message.GetInventory().GetItems() {
			star = item.GetId()
		}
		return message.GetOwn().GetIsStart()
	}).GetOwn()
	if len(own.GetSpells()) != 1 || own.GetSpells()[0].GetName() != "magic dart" || own.GetSpells()[0].GetAim() != playv1alpha1.Spell_AIM_LINE || own.GetSpells()[0].GetMana() != 4 || len(own.GetQuickSlots()) != 0 {
		t.Fatal(own)
	}
	spell := own.GetSpells()[0].GetId()
	into := func(request, slot uint32, set *playv1alpha1.SetQuickSlot) *playv1alpha1.QuickSlot {
		t.Helper()
		set.Request, set.Slot = request, slot
		player.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_SetQuickSlot{SetQuickSlot: set}})
		told := player.until("the quick slot", func(message *playv1alpha1.ServerMessage) bool { return len(message.GetOwn().GetQuickSlots()) > 0 }).GetOwn().GetQuickSlots()
		player.done(request)
		if len(told) != 1 || told[0].GetSlot() != slot {
			t.Fatal(told)
		}
		return told[0]
	}
	if slot := into(3, 32, &playv1alpha1.SetQuickSlot{What: &playv1alpha1.SetQuickSlot_Spell{Spell: spell}}); slot.GetSpell() != spell {
		t.Fatal(slot)
	}
	if slot := into(4, 1, &playv1alpha1.SetQuickSlot{What: &playv1alpha1.SetQuickSlot_Item{Item: star}}); slot.GetItem() != star {
		t.Fatal(slot)
	}
	if slot := into(5, 1, &playv1alpha1.SetQuickSlot{}); slot.GetWhat() != nil || slot.GetName() != "" {
		t.Fatal(slot)
	}
	shoot := func(request, direction uint32) {
		player.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Shoot{Shoot: &playv1alpha1.Shoot{Request: request, At: &playv1alpha1.Shoot_Direction{Direction: direction}}}})
	}
	player.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Shoot{Shoot: &playv1alpha1.Shoot{Request: 6}}})
	player.turnedDown(6, playv1alpha1.Refused_REASON_NO_TARGET)
	shoot(7, 64)
	fight := player.until("the shot", func(message *playv1alpha1.ServerMessage) bool { return message.GetFight() != nil }).GetFight()
	if len(fight.GetShots()) != 1 || len(fight.GetActs()) != 1 || fight.GetActs()[0].GetKind() != playv1alpha1.Act_KIND_SHOOT || fight.GetShots()[0].GetImage() != "star.111" ||
		fight.GetShots()[0].GetTo().GetX()-fight.GetShots()[0].GetFrom().GetX() != 7*1024 {
		t.Fatal(fight)
	}
	player.done(7)
	// The next two wait, and a spell replaces the first one. Requests go on.
	shoot(8, 0)
	player.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Cast{Cast: &playv1alpha1.Cast{Request: 9, Spell: spell, At: &playv1alpha1.Cast_Direction{Direction: 0}}}})
	player.send(target(10, 0, false))
	var order []uint32
	var kinds []playv1alpha1.Act_Kind
	for len(order) < 3 {
		message := player.next()
		if refused := message.GetRefused(); refused != nil {
			if refused.GetRequest() != 8 || refused.GetReason() != playv1alpha1.Refused_REASON_INTERRUPTED {
				t.Fatal(refused)
			}
			order = append(order, 8)
		}
		if done := message.GetDone(); done != nil {
			order = append(order, done.GetRequest())
		}
		for _, act := range message.GetFight().GetActs() {
			kinds = append(kinds, act.GetKind())
		}
	}
	if !slices.Equal(order, []uint32{8, 10, 9}) || !slices.Equal(kinds, []playv1alpha1.Act_Kind{playv1alpha1.Act_KIND_CAST}) {
		t.Fatal(order, kinds)
	}
	// Whoever leaves gets the answer to what has waited, and leaves then.
	shoot(11, 0)
	player.send(leave(12))
	player.done(11)
	player.characters(12)
}

// The longest lists fit into messages that all are right.
func TestManySpells(t *testing.T) {
	t.Parallel()
	places, err := loadShotWorld()
	if err != nil {
		t.Fatal(err)
	}
	long, words := strings.Repeat("n", items.MostNameBytes), strings.Repeat("t", items.MostTextBytes)
	own := &game.OwnState{IsStart: true, Vitals: &game.Vitals{Health: 1, MaxHealth: 1}, Progress: &game.Progress{Level: 1}}
	for number := range uint32(150) {
		own.Spells = append(own.Spells, game.SpellState{Number: number + 1, Spell: &items.Spell{Name: long, Text: words, Image: long, Aim: items.AimPlayer}, Mana: 1e6, Tiles: 1000})
	}
	for slot := range uint8(32) {
		own.Slots = append(own.Slots, game.SlotState{Slot: slot + 1, Name: long, Image: long})
	}
	own.Slots[0] = game.SlotState{Slot: 1, Spell: 150}
	known, starts := uint32(0), 0
	for _, message := range ownMessages(&game.Update{Own: own}, places) {
		if _, err := play.EncodeServer(message); err != nil {
			t.Fatal(err)
		}
		if message.GetOwn().GetIsStart() {
			starts++
		}
		for _, spell := range message.GetOwn().GetSpells() {
			known = spell.GetId()
		}
		if len(message.GetOwn().GetQuickSlots()) > 0 && known != 150 {
			t.Fatal("a slot has a spell that comes later")
		}
	}
	if known != 150 || starts != 1 {
		t.Fatal(known, starts)
	}
}
