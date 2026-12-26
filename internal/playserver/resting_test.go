package playserver

import (
	"slices"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
)

const featureResting = playv1alpha1.Feature_FEATURE_RESTING

func sit(request uint32, down bool, last uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Sit{Sit: &playv1alpha1.Sit{Request: request, Down: down, LastStep: last}}}
}

func TestResting(t *testing.T) { bothWays(t, testResting) }

func testResting(t *testing.T, way string) {
	harness := startItems(t, way)
	comes := func(name string, features []playv1alpha1.Feature) (*browser, *playv1alpha1.Thing) {
		t.Helper()
		player := harness.connect()
		player.send(hello(features...))
		if told := player.next().GetHello().GetFeatures(); !slices.Equal(told, features) {
			t.Fatal(told)
		}
		player.login(name)
		player.characters(0)
		player.send(makeCharacter(1, "Hero "+name, 1))
		player.send(enter(2, player.characters(1).GetCharacters()[0].GetNumber()))
		var one *playv1alpha1.Thing
		player.until("Hero one", func(message *playv1alpha1.ServerMessage) bool {
			for _, thing := range message.GetSight().GetThings() {
				if thing.GetName() == "Hero one" {
					one = thing
				}
			}
			return one != nil
		})
		return player, one
	}
	sits := func(player *browser, id uint32) (told *playv1alpha1.Sitting) {
		t.Helper()
		player.until("who sits", func(message *playv1alpha1.ServerMessage) bool {
			for _, one := range message.GetSight().GetSitting() {
				if one.GetId() == id {
					told = one.GetSitting()
					if told != nil && told.GetFrom() != message.GetSight().GetTick() {
						t.Error(message)
					}
					return true
				}
			}
			return false
		})
		return told
	}
	features := append(slices.Clone(fightFeatures), featureResting)
	me, own := comes("one", features)
	if own.GetSitting() != nil {
		t.Fatal(own)
	}
	other, seen := comes("two", features)
	me.send(sit(3, true, 0))
	told := sits(me, own.GetId())
	if told.GetSeated()-told.GetFrom() != 30 {
		t.Fatal(told)
	}
	if again := sits(other, seen.GetId()); again.GetFrom() != told.GetFrom() || again.GetSeated() != told.GetSeated() {
		t.Error(again)
	}
	// Whoever comes later is told the same at once.
	if _, late := comes("three", features); late.GetSitting().GetFrom() != told.GetFrom() || late.GetSitting().GetSeated() != told.GetSeated() {
		t.Error(late)
	}
	me.send(sit(4, false, 0))
	if sits(me, own.GetId()) != nil || sits(other, seen.GetId()) != nil {
		t.Error("still sits")
	}
}

func TestRestingNeedsFights(t *testing.T) {
	t.Parallel()
	harness := startItems(t, "")
	player := harness.connect()
	player.send(hello(append(slices.Clone(itemFeatures), featureResting)...))
	if told := player.next().GetHello().GetFeatures(); !slices.Equal(told, itemFeatures) {
		t.Fatal(told)
	}
	// Without the feature the request is a bad message.
	old, _ := startFights(t, "", time.Second).fighting()
	old.send(sit(9, true, 0))
	old.until("a goodbye", func(message *playv1alpha1.ServerMessage) bool {
		return message.GetGoodbye().GetReason() == playv1alpha1.Goodbye_REASON_BAD_MESSAGE
	})
}
