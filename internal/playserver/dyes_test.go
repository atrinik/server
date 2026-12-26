package playserver

import (
	"net"
	"slices"
	"testing"

	"github.com/atrinik/protocol/play"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
)

const featureDyes = playv1alpha1.Feature_FEATURE_DYES

func startDyes(t *testing.T, way string) *harness {
	t.Helper()
	places, err := world.Load(t.Context(), "../world/testdata/dyes.twpack")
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

// dyeing is a browser whose character has a few things, and what it is told that
// these are, by their names.
func (harness *harness) dyeing(features []playv1alpha1.Feature) (*browser, map[string]*playv1alpha1.Item) {
	harness.Helper()
	player := harness.connect()
	player.send(hello(features...))
	if told := player.next().GetHello().GetFeatures(); !slices.Equal(told, features) {
		harness.Fatal(told)
	}
	player.login("one")
	player.characters(0)
	player.send(makeCharacter(1, "Mira", 1))
	player.characters(1)
	harness.fake.mu.Lock()
	harness.fake.states[session.Character(1)] = character.State{Self: &character.Self{At: character.Place{Plane: "overworld", X: 36<<10 + 512, Y: 1648<<10 + 512}},
		Items: &character.Items{List: []character.Item{{Definition: "plate_mail", Count: 1, Slot: "body"}, {Definition: "boots", Count: 2}, {Definition: "red_pot", Count: 9}, {Definition: "brass_pot", Count: 9},
			{Definition: "cape", Count: 1, Fields: character.Fields{"dye.1": "black"}}, {Definition: "secret_plate", Count: 1}}}}
	harness.fake.mu.Unlock()
	player.send(enter(2, 1))
	carried := make(map[string]*playv1alpha1.Item)
	player.until("the inventory", func(message *playv1alpha1.ServerMessage) bool {
		for _, item := range message.GetInventory().GetItems() {
			name := item.GetName()
			if name == "plate mail" && item.GetWorn() == 0 {
				name = "another plate mail"
			}
			carried[name] = item
		}
		return message.GetInventory() != nil
	})
	return player, carried
}

func dye(request uint32, pot, item *playv1alpha1.Item, number uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Dye{Dye: &playv1alpha1.Dye{Request: request, Pot: pot.GetId(), Item: item.GetId(), Number: number, Count: item.GetCount()}}}
}

func examine(request, item uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Examine{Examine: &playv1alpha1.Examine{Request: request, Item: item}}}
}

func TestDyes(t *testing.T) { bothWays(t, testDyes) }

func testDyes(t *testing.T, way string) {
	features := append(slices.Clone(tradeFeatures), playv1alpha1.Feature_FEATURE_FIGURES, featureDyes)
	player, carried := startDyes(t, way).dyeing(features)
	red, brass, plate, boots := carried["red pot"], carried["brass pot"], carried["plate mail"], carried["boots"]
	if pot := red.GetDye(); pot.GetName() != "dark_red" || pot.GetColour() != play.ColourIsSet|0x7a1f1c || pot.GetForMetal() || !brass.GetDye().GetForMetal() || boots.GetDye() != nil {
		t.Fatal(red, brass)
	}
	if cape := carried["cape"]; !slices.Equal(cape.GetDyes(), []string{"black"}) || !slices.Equal(cape.GetDyeColours(), []uint32{play.ColourIsSet}) {
		t.Fatal(cape)
	}
	details := func(request, item uint32) *playv1alpha1.ItemLook {
		t.Helper()
		player.send(examine(request, item))
		return player.until("the details", func(message *playv1alpha1.ServerMessage) bool {
			return message.GetItemDetails().GetRequest() == request
		}).GetItemDetails().GetLook()
	}
	look := details(3, plate.GetId())
	const metal, cloth = playv1alpha1.ItemLook_TAKES_METAL, playv1alpha1.ItemLook_TAKES_DYE
	if parts := look.GetParts(); len(parts) != 2 || parts[0].GetName() != "plate" || parts[0].GetSlot() != playv1alpha1.Slot_SLOT_BODY || !slices.Equal(parts[0].GetNumbers(), []uint32{1, 2}) ||
		len(parts[1].GetColours()) != len(parts[1].GetNumbers()) || !slices.Equal(look.GetTakes(), []playv1alpha1.ItemLook_Takes{metal, cloth, cloth}[:len(look.GetTakes())]) || len(look.GetTakes()) < 2 {
		t.Fatal(look)
	}
	// Whoever does not know what it is learns only how the plain kind looks.
	for name, item := range carried {
		if name != "another plate mail" {
			continue
		}
		plain := details(4, item.GetId())
		for _, takes := range plain.GetTakes() {
			if takes != playv1alpha1.ItemLook_TAKES_UNSPECIFIED {
				t.Error(plain)
			}
		}
		if plain.GetParts()[0].GetName() == "dark_plate" {
			t.Error(plain)
		}
		player.send(dye(5, red, item, 1))
		player.turnedDown(5, playv1alpha1.Refused_REASON_CANNOT_DYE)
	}
	player.send(dye(6, red, plate, 1))
	player.turnedDown(6, playv1alpha1.Refused_REASON_CANNOT_DYE)
	// The changed items come before the answer that names one of them.
	works := func(request uint32, pot, item *playv1alpha1.Item, number uint32) *playv1alpha1.Item {
		t.Helper()
		changed := make(map[uint32]*playv1alpha1.Item)
		player.send(dye(request, pot, item, number))
		answer := player.until("the answer", func(message *playv1alpha1.ServerMessage) bool {
			for _, one := range message.GetInventory().GetItems() {
				changed[one.GetId()] = one
			}
			return message.GetDyed() != nil
		}).GetDyed()
		if answer.GetRequest() != request || changed[answer.GetItem()] == nil {
			t.Fatal(answer, changed)
		}
		return changed[answer.GetItem()]
	}
	if one := works(7, brass, plate, 1); one.GetId() != plate.GetId() || !slices.Equal(one.GetDyes(), []string{"brass"}) || !slices.Equal(one.GetDyeColours(), []uint32{play.ColourIsSet | 0xb08d3c}) {
		t.Fatal(one)
	}
	if one := works(8, red, plate, 2); !slices.Equal(one.GetDyes(), []string{"brass", "dark_red"}) || len(one.GetDyeColours()) != 2 {
		t.Fatal(one)
	}
	if one := works(9, red, boots, 1); one.GetId() == boots.GetId() || one.GetCount() != 1 {
		t.Fatal(one)
	}
	player.send(dye(10, red, boots, 1))
	player.turnedDown(10, playv1alpha1.Refused_REASON_GONE)
	player.send(dye(11, brass, plate, 1))
	player.turnedDown(11, playv1alpha1.Refused_REASON_SAME_DYE)
}

func TestDyesNeedTheirFeature(t *testing.T) {
	t.Parallel()
	harness := startDyes(t, "")
	alone := harness.connect()
	alone.send(hello(append(slices.Clone(tradeFeatures), featureDyes)...))
	if told := alone.next().GetHello().GetFeatures(); slices.Contains(told, featureDyes) {
		t.Fatal(told)
	}
	player, carried := harness.dyeing(append(slices.Clone(tradeFeatures), playv1alpha1.Feature_FEATURE_FIGURES))
	for name, item := range carried {
		if item.GetDye() != nil || item.GetDyeColours() != nil {
			t.Error(name, item)
		}
	}
	player.send(examine(3, carried["cape"].GetId()))
	if details := player.until("the details", func(message *playv1alpha1.ServerMessage) bool { return message.GetItemDetails() != nil }).GetItemDetails(); details.GetLook() != nil {
		t.Error(details)
	}
	player.send(dye(4, carried["red pot"], carried["cape"], 1))
	player.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
}
