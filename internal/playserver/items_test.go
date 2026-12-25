package playserver

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/world"
	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"
)

var loadItemWorld = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/items.twpack")
})

// startItems starts a server whose world has items in it.
func startItems(t *testing.T, way string) *harness {
	t.Helper()
	places, err := loadItemWorld()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return startWith(t, listener, func(options *Options) {
		running := game.New(game.Options{World: places, Save: options.Saver.(*saving.Saver).Take})
		go running.Run(t.Context())
		options.World, options.Game = places, running
	}).over(way)
}

var itemFeatures = []playv1alpha1.Feature{featureWorld, playv1alpha1.Feature_FEATURE_WALKING, playv1alpha1.Feature_FEATURE_CORRECTIONS, playv1alpha1.Feature_FEATURE_CHARACTERS,
	playv1alpha1.Feature_FEATURE_ITEMS, playv1alpha1.Feature_FEATURE_SPEED}

// carrying is a browser that is in the world and knows about items.
func (harness *harness) carrying() (*browser, *playv1alpha1.Inventory) {
	harness.Helper()
	browser := harness.connect()
	browser.send(hello(itemFeatures...))
	if told := browser.next().GetHello().GetFeatures(); !slices.Equal(told, itemFeatures) {
		harness.Fatal(told)
	}
	browser.login("one")
	list := browser.until("the list", func(message *playv1alpha1.ServerMessage) bool { return message.GetCharacters() != nil }).GetCharacters()
	if len(list.GetCharacters()) == 0 {
		browser.send(makeCharacter(1, "Mira", 1))
		browser.characters(1)
	}
	browser.send(enter(2, 1))
	return browser, browser.until("the inventory", func(message *playv1alpha1.ServerMessage) bool { return message.GetInventory() != nil }).GetInventory()
}

func (browser *browser) done(request uint32) {
	browser.Helper()
	browser.until("the answer", func(message *playv1alpha1.ServerMessage) bool { return message.GetDone().GetRequest() == request })
}

func take(request, thing uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Take{Take: &playv1alpha1.Take{Request: request, What: &playv1alpha1.Take_Thing{Thing: thing}}}}
}

func drop(request, item uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Drop{Drop: &playv1alpha1.Drop{Request: request, Item: item}}}
}

func open(request, thing uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Open{Open: &playv1alpha1.Open{Request: request, Thing: thing}}}
}

func TestItems(t *testing.T) { bothWays(t, testItems) }

func testItems(t *testing.T, way string) {
	harness := startItems(t, way)
	player := harness.connect()
	player.send(hello(itemFeatures...))
	player.next()
	player.login("one")
	player.characters(0)
	player.send(makeCharacter(1, "Mira", 1))
	player.characters(1)
	player.send(enter(2, 1))
	var apple, chest *playv1alpha1.Thing
	inventory := player.until("the inventory", func(message *playv1alpha1.ServerMessage) bool {
		for _, thing := range message.GetSight().GetThings() {
			switch at := [2]int32{thing.GetPosition().GetX() >> 10, thing.GetPosition().GetY() >> 10}; at {
			case [2]int32{37, 1651}:
				apple = thing
			case [2]int32{35, 1651}:
				chest = thing
			}
		}
		return message.GetInventory() != nil
	}).GetInventory()
	if len(inventory.GetItems()) != 3 || !inventory.GetIsStart() || inventory.GetHasMore() || inventory.GetMoney() == nil || inventory.GetLoad().GetLimitGrams() != 20_000 {
		t.Fatal(inventory)
	}
	if apple.GetKind() != playv1alpha1.Thing_KIND_ITEM || apple.GetName() != "apple" || apple.GetImage() != "apple.111" || apple.GetCount() != 3 || !apple.GetOpens() ||
		chest.GetKind() != playv1alpha1.Thing_KIND_CHEST || chest.GetImage() != "chest.111" || !chest.GetOpens() || chest.GetCount() != 0 {
		t.Fatal(apple, chest)
	}
	player.send(take(3, apple.GetId()))
	changed := player.until("a change", func(message *playv1alpha1.ServerMessage) bool { return message.GetInventory() != nil }).GetInventory()
	if len(changed.GetItems()) != 1 || changed.GetItems()[0].GetCount() != 4 || changed.GetIsStart() || changed.GetMoney() != nil {
		t.Fatal(changed)
	}
	player.done(3)
	player.send(open(4, chest.GetId()))
	contents := player.until("the contents", func(message *playv1alpha1.ServerMessage) bool { return message.GetContents() != nil }).GetContents()
	if contents.GetThing() != chest.GetId() || !contents.GetIsStart() || len(contents.GetItems()) != 3 {
		t.Fatal(contents)
	}
	for _, item := range contents.GetItems() {
		if item.GetId() <= changed.GetItems()[0].GetId() || strings.Contains(fmt.Sprint(item), "secret") {
			t.Fatal(item)
		}
	}
	player.done(4)
	sword := contents.GetItems()[0].GetId()
	player.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Examine{Examine: &playv1alpha1.Examine{Request: 5, Item: sword}}})
	if details := player.until("details", func(message *playv1alpha1.ServerMessage) bool { return message.GetItemDetails() != nil }).GetItemDetails(); details.GetRequest() != 5 ||
		details.GetItem() != sword || details.GetCopper() != 100 || len(details.GetFacts()) != 0 {
		t.Fatal(details)
	}
	player.send(take(6, 4444))
	player.refusedRequest(6, playv1alpha1.Refused_REASON_GONE)
	if harness.metric(`atrinik_requests_refused_total{reason="gone"}`) != 1 {
		t.Error("the refusal is not counted")
	}
	// The numbers go on when the player comes back from the list.
	player.send(leave(7))
	player.characters(7)
	player.send(take(8, apple.GetId())) // It was on its way, and gets no answer.
	player.send(enter(9, 1))
	again := player.until("the inventory", func(message *playv1alpha1.ServerMessage) bool { return message.GetInventory() != nil }).GetInventory()
	if !again.GetIsStart() || len(again.GetItems()) != 3 {
		t.Fatal(again)
	}
	for _, item := range again.GetItems() {
		if item.GetId() <= sword {
			t.Fatal("a number is used twice", item)
		}
	}
}

// Requests are answered in their order, and leaving is one of them.
func TestLeavingWaitsForRequests(t *testing.T) { bothWays(t, testLeavingWaitsForRequests) }

func testLeavingWaitsForRequests(t *testing.T, way string) {
	harness := startItems(t, way)
	player, inventory := harness.carrying()
	apple := inventory.GetItems()[1].GetId()
	for request := uint32(10); request < 13; request++ {
		player.send(take(request, 5555))
	}
	player.send(leave(13))
	player.send(drop(14, apple))
	for request := uint32(10); request < 13; request++ {
		player.refusedRequest(request, playv1alpha1.Refused_REASON_GONE)
	}
	player.characters(13) // Nothing says anything about 14.
	player.send(enter(15, 1))
	again := player.until("the inventory", func(message *playv1alpha1.ServerMessage) bool { return message.GetInventory() != nil }).GetInventory()
	if len(again.GetItems()) != 3 {
		t.Fatal("dropped after leaving", again)
	}
	player.send(take(16, 5555))
	player.send(leave(17))
	player.send(stay(17))
	// Stay came in time, or the player has left. Staying does not wait for 16.
	answers := make(map[uint32]playv1alpha1.Refused_Reason)
	for len(answers) < 2 {
		message := player.until("an answer", func(message *playv1alpha1.ServerMessage) bool {
			return message.GetRefused() != nil || message.GetCharacters() != nil
		})
		if message.GetCharacters() != nil {
			return
		}
		answers[message.GetRefused().GetRequest()] = message.GetRefused().GetReason()
	}
	if answers[16] != playv1alpha1.Refused_REASON_GONE || answers[17] != playv1alpha1.Refused_REASON_STAYED {
		t.Fatal(answers)
	}
}

func TestTooManyRequestsAtOnce(t *testing.T) {
	t.Parallel()
	harness := startItems(t, overSocket)
	player, _ := harness.carrying()
	for request := range uint32(play.MaximumItemRequests + 8) {
		data, err := play.EncodeClient(take(10+request, 5555), play.MinimumClientMessageBytes)
		if err != nil {
			t.Fatal(err)
		}
		_ = player.sendBytes(websocket.MessageBinary, data)
	}
	player.goodbyeOrCut(playv1alpha1.Goodbye_REASON_TOO_MANY_MESSAGES)
	if harness.metric(`atrinik_limits_reached_total{limit="item-requests"}`) != 1 {
		t.Error("the limit is not counted")
	}
}

func TestItemsNeedTheirFeature(t *testing.T) { bothWays(t, testItemsNeedTheirFeature) }

func testItemsNeedTheirFeature(t *testing.T, way string) {
	harness := startItems(t, way)
	// Items without characters are nothing, nor is speed without walking.
	browser := harness.connect()
	browser.send(hello(featureWorld, playv1alpha1.Feature_FEATURE_ITEMS, playv1alpha1.Feature_FEATURE_SPEED))
	if told := browser.next().GetHello().GetFeatures(); !slices.Equal(told, []playv1alpha1.Feature{featureWorld}) {
		t.Fatal(told)
	}
	player := harness.choosing()
	player.login("one")
	player.characters(0)
	player.send(makeCharacter(1, "Mira", 1))
	player.characters(1)
	player.send(enter(2, 1))
	player.comes()
	for number := uint32(1); number < 12; number++ {
		player.send(steps(number))
	}
	player.until("the last step", func(message *playv1alpha1.ServerMessage) bool {
		if message.GetInventory() != nil || message.GetSight().GetSpeed() != nil {
			t.Fatal(message)
		}
		for _, thing := range message.GetSight().GetThings() {
			if thing.GetKind() != playv1alpha1.Thing_KIND_PLAYER {
				t.Fatal(thing)
			}
		}
		return message.GetPositions().GetSelf().GetLastStep() == 11
	})
	player.send(take(3, 1))
	player.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
}

// A long list comes in parts that all fit, and together they are the list.
func TestListsInParts(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("ä", 64)
	for _, count := range []int{0, 1, 255, 256, 257, 1000} {
		update := &game.Update{Inventory: &game.Inventory{IsStart: true, Money: &game.MoneyState{}, Load: &game.LoadState{}}, Contents: &game.Contents{Thing: 5, IsStart: true}}
		for number := range count {
			state := game.ItemState{ID: uint32(number + 1), View: items.View{Count: 1, Name: long, Plural: long, GivenName: long, Image: long, Animation: long}}
			update.Inventory.Items = append(update.Inventory.Items, state)
			update.Contents.Items = append(update.Contents.Items, state)
			update.Inventory.Gone = append(update.Inventory.Gone, uint32(5000+number))
		}
		var ids, gone, open []uint32
		starts, isOver := 0, false
		for _, message := range itemMessages(update, nil) {
			data, err := play.EncodeServer(message)
			if err != nil {
				t.Fatal(count, err)
			}
			if len(data) > play.MaximumServerMessageBytes || proto.Size(message) != len(data) {
				t.Fatal(len(data))
			}
			if inventory := message.GetInventory(); inventory != nil {
				if isOver {
					t.Fatal("more after the last part")
				}
				isOver = !inventory.GetHasMore()
				if inventory.GetIsStart() {
					starts++
				}
				gone = append(gone, inventory.GetGone()...)
				for _, item := range inventory.GetItems() {
					ids = append(ids, item.GetId())
				}
			}
			for _, item := range message.GetContents().GetItems() {
				open = append(open, item.GetId())
			}
		}
		if len(ids) != count || len(open) != count || len(gone) != count || !slices.IsSorted(ids) || starts != 1 || !isOver {
			t.Fatal(count, len(ids), len(open), len(gone), starts, isOver)
		}
	}
}

// Every refusal of the game has a word of its own.
func TestEveryRefusalHasAReason(t *testing.T) {
	t.Parallel()
	seen := make(map[playv1alpha1.Refused_Reason]bool)
	for refusal := items.None + 1; refusal < items.RefusalCount; refusal++ {
		one := refusals[refusal]
		if one.reason == 0 || one.label == "" || seen[one.reason] || refusalLabel(one.reason) != one.label {
			t.Error(refusal, one)
		}
		seen[one.reason] = true
	}
}

// Whoever loses the connection in the middle comes back with exactly what was
// not dropped yet.
func TestCutWhileDropping(t *testing.T) { bothWays(t, testCutWhileDropping) }

func testCutWhileDropping(t *testing.T, way string) {
	harness := startItems(t, way)
	player, inventory := harness.carrying()
	player.send(drop(3, inventory.GetItems()[1].GetId()))
	player.cut()
	player = harness.connect()
	player.send(hello(itemFeatures...))
	player.next()
	player.login("one")
	if list := player.characters(0); !list.GetCharacters()[0].GetInWorld() {
		t.Fatal(list)
	}
	player.send(enter(2, 1))
	dropped := 0
	carried := player.until("the inventory", func(message *playv1alpha1.ServerMessage) bool {
		for _, thing := range message.GetSight().GetThings() {
			if thing.GetKind() == playv1alpha1.Thing_KIND_ITEM && thing.GetPosition().GetX()>>10 == 36 && thing.GetPosition().GetY()>>10 == 1651 {
				dropped++
			}
		}
		return message.GetInventory() != nil
	}).GetInventory()
	if len(carried.GetItems())+dropped != 3 {
		t.Fatal(dropped, "dropped, and carried are", carried)
	}
}
