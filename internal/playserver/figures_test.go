package playserver

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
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
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
)

const featureFigures = playv1alpha1.Feature_FEATURE_FIGURES

var loadLookWorld = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/looks.twpack")
})

func TestFigures(t *testing.T) { bothWays(t, testFigures) }

func testFigures(t *testing.T, way string) {
	places, err := loadLookWorld()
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
	// Without items the feature is not there.
	alone := harness.connect()
	alone.send(hello(featureWorld, playv1alpha1.Feature_FEATURE_CHARACTERS, featureFigures))
	if told := alone.next().GetHello().GetFeatures(); slices.Contains(told, featureFigures) {
		t.Fatal(told)
	}
	comes := func(name string, features []playv1alpha1.Feature, list ...character.Item) *browser {
		t.Helper()
		player := harness.connect()
		player.send(hello(features...))
		if told := player.next().GetHello().GetFeatures(); !slices.Equal(told, features) {
			t.Fatal(told)
		}
		player.login(name)
		player.characters(0)
		player.send(makeCharacter(1, "Hero "+name, 1))
		id := player.characters(1).GetCharacters()[0].GetNumber()
		harness.fake.mu.Lock()
		harness.fake.states[session.Character(len(harness.fake.all))] = character.State{
			Self:  &character.Self{At: character.Place{Plane: "overworld", X: 37<<10 + 512, Y: 1645<<10 + 512}},
			Items: &character.Items{List: list},
		}
		harness.fake.mu.Unlock()
		player.send(enter(2, id))
		return player
	}
	features := append(slices.Clone(fightFeatures), featureFigures)
	me := comes("one", features, character.Item{Definition: "plate_mail", Count: 1, Slot: "body", Fields: character.Fields{"dye.2": "black"}},
		character.Item{Definition: "ring", Count: 1, Slot: "right_ring"})
	var own *playv1alpha1.Thing
	me.until("the own figure", func(message *playv1alpha1.ServerMessage) bool {
		for _, thing := range message.GetSight().GetThings() {
			if thing.GetKind() == playv1alpha1.Thing_KIND_PLAYER {
				own = thing
			}
		}
		return own != nil
	})
	check := func(figure *playv1alpha1.Figure) {
		t.Helper()
		parts := figure.GetParts()
		if len(parts) != 3 || parts[0].GetName() != "plate" || !slices.Equal(parts[0].GetColours(), []uint32{0x18a94a0, play.ColourIsSet}) || parts[0].GetSlot() != playv1alpha1.Slot_SLOT_BODY || parts[0].GetMagic() != 0 ||
			!slices.Equal(parts[1].GetColours(), []uint32{play.ColourIsSet, 0, 0x18a94a0}) ||
			parts[2].GetName() != "" || parts[2].GetSlot() != playv1alpha1.Slot_SLOT_RIGHT_RING || parts[2].GetMagic() != playv1alpha1.FigurePart_MAGIC_GLEAM {
			t.Fatal(figure)
		}
	}
	check(own.GetFigure())
	plate := uint32(0)
	me.until("the inventory", func(message *playv1alpha1.ServerMessage) bool {
		for _, item := range message.GetInventory().GetItems() {
			if item.GetName() == "plate mail" {
				if plate = item.GetId(); !slices.Equal(item.GetDyes(), []string{"", "black"}) {
					t.Fatal(item)
				}
			}
		}
		return plate != 0
	})
	other, old := comes("two", features), comes("three", fightFeatures)
	seen := uint32(0)
	other.until("somebody in plate mail", func(message *playv1alpha1.ServerMessage) bool {
		for _, thing := range message.GetSight().GetThings() {
			if thing.GetKind() == playv1alpha1.Thing_KIND_PLAYER && thing.GetFigure() == nil || thing.GetKind() != playv1alpha1.Thing_KIND_PLAYER && thing.GetFigure() != nil {
				t.Fatal(thing)
			}
			if thing.GetName() == "Hero one" {
				seen = thing.GetId()
				check(thing.GetFigure())
			}
		}
		return seen != 0
	})
	old.until("somebody", func(message *playv1alpha1.ServerMessage) bool {
		for _, thing := range message.GetSight().GetThings() {
			if thing.GetFigure() != nil || len(thing.GetConditions()) > 0 {
				t.Fatal(thing)
			}
			if thing.GetName() == "Hero one" {
				return true
			}
		}
		return false
	})
	me.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_TakeOff{TakeOff: &playv1alpha1.TakeOff{Request: 3, Item: plate}}})
	for player, id := range map[*browser]uint32{me: own.GetId(), other: seen} {
		player.until("the new figure", func(message *playv1alpha1.ServerMessage) bool {
			for _, one := range message.GetSight().GetFigures() {
				if one.GetId() == id && len(one.GetFigure().GetParts()) == 1 {
					return true
				}
			}
			return false
		})
	}
}

func TestFiguresNeedLooks(t *testing.T) {
	t.Parallel()
	player := startItems(t, "").connect()
	player.send(hello(append(slices.Clone(itemFeatures), featureFigures)...))
	if told := player.next().GetHello().GetFeatures(); !slices.Equal(told, itemFeatures) {
		t.Fatal(told)
	}
}

func TestConditionsHaveNumbers(t *testing.T) {
	t.Parallel()
	for all, want := range map[game.Conditions][]playv1alpha1.Condition{
		0: nil, game.IsWeak: {playv1alpha1.Condition_CONDITION_WEAKNESS}, game.IsPoisoned: {playv1alpha1.Condition_CONDITION_POISON},
		game.IsWeak | game.IsPoisoned: {playv1alpha1.Condition_CONDITION_WEAKNESS, playv1alpha1.Condition_CONDITION_POISON},
	} {
		if got := conditions(all); !slices.Equal(got, want) {
			t.Error(all, got)
		}
	}
	for glow, magic := range map[items.Glow]playv1alpha1.FigurePart_Magic{items.Gleam: playv1alpha1.FigurePart_MAGIC_GLEAM, items.Flames: playv1alpha1.FigurePart_MAGIC_FLAMES,
		items.Frost: playv1alpha1.FigurePart_MAGIC_FROST, items.Sparks: playv1alpha1.FigurePart_MAGIC_SPARKS} {
		if playv1alpha1.FigurePart_Magic(glow) != magic {
			t.Error(glow, magic)
		}
	}
	if items.ColourIsSet != play.ColourIsSet {
		t.Error("colours are not those of the protocol")
	}
}

// The game counts at least as many bytes as a figure and somebody new have.
func TestSizesInSight(t *testing.T) {
	t.Parallel()
	dressed, err := loadLookWorld()
	if err != nil {
		t.Fatal(err)
	}
	// Everything has two parts of the longest name and four colours.
	colours, pictures, gear := make(map[string]items.Tint), make(map[string]items.WornLook), &character.Items{}
	part := items.LookPart{Name: strings.Repeat("a", 40)}
	for index := range play.MaximumPartColours {
		name := strings.Repeat("b", index+1)
		colours[name], part.Colours = items.Tint{Colour: items.ColourIsSet | 0xffffff}, append(part.Colours, name)
	}
	for _, id := range dressed.Items().Wearable() {
		view := dressed.Items().Look(id)
		pictures[strings.TrimRight(strings.TrimRight(view.Image, "0123456789"), ".")] = items.WornLook{Parts: []items.LookPart{part, part}}
		for _, slot := range items.SlotsFor(view.Fits) {
			gear.List = append(gear.List, character.Item{Definition: id, Count: 1, Slot: slot, Fields: character.Fields{"enchantment": json.Number("1")}})
		}
	}
	looks, err := items.NewLooks(colours, pictures)
	if err != nil {
		t.Fatal(err)
	}
	largest := looks.Figure(items.Bring(dressed.Items(), gear, 0, 100))
	if last := largest.Parts[len(largest.Parts)-1]; len(largest.Parts) != 20 || 20 > play.MaximumFigureParts || last.Name != part.Name || last.Count != play.MaximumPartColours || last.Glow == items.NoGlow {
		t.Fatal(len(largest.Parts), last)
	}
	count := 200
	figures, changed := make([]game.NewFigure, 9), make([]game.NewConditions, count+1)
	sits := game.Sitting{From: math.MaxUint32 - 30, Seated: math.MaxUint32}
	for index := range figures {
		figures[index] = game.NewFigure{ID: math.MaxUint32, Figure: largest}
	}
	for index := range changed {
		changed[index] = game.NewConditions{ID: math.MaxUint32, Conditions: 0xffff &^ 1}
	}
	far := game.Other{ID: math.MaxUint32, Position: game.Point{Level: math.MinInt32, X: math.MinInt32, Y: math.MinInt32}, Facing: 255}
	size := func(sight *playv1alpha1.Sight) int {
		data, err := play.EncodeServer(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Sight{Sight: sight}})
		if err != nil {
			t.Fatal(err)
		}
		return len(data)
	}
	places := testWorld(t)
	empty := size(sight(1, &game.Sight{}, places))
	if got := size(sight(1, &game.Sight{Figures: figures[:1]}, places)) - empty; got > game.FigureBytes(largest) {
		t.Error("a figure has", got)
	}
	rests := []game.NewSitting{{ID: math.MaxUint32, Sitting: sits}, {ID: math.MaxUint32, Sitting: sits}}
	if got := size(sight(1, &game.Sight{Sitting: rests}, places)) - size(sight(1, &game.Sight{Sitting: rests[:1]}, places)); got > game.SittingBytes {
		t.Error("whoever sits has", got)
	}
	look := places.Look(0)
	one := game.Newcomer{Other: far, Name: strings.Repeat("n", 40), Health: 100, Danger: 5, CanBeAttacked: true, CanTalk: true, Conditions: 0xffff &^ 1, Sitting: sits}
	if got := size(sight(1, &game.Sight{Others: []game.Newcomer{one}}, places)) - empty; got > game.ThingBytes(&look)+len(one.Name) {
		t.Error("somebody has", got)
	}
	one.Figure, one.IsPlayer, one.Danger, one.CanTalk = largest, true, 0, false
	if got := size(sight(1, &game.Sight{Others: []game.Newcomer{one}}, places)) - empty; got > game.ThingBytes(&look)+len(one.Name)+largest.Bytes {
		t.Error("somebody who is dressed has", got)
	}
	text := strings.Repeat("t", 128)
	look = world.Look{Name: text, Image: text, Animation: text}
	lies := game.Thing{ID: math.MaxUint32, Position: far.Position, Facing: 255, Name: text, Image: text, Animation: text, Count: math.MaxUint32, Others: math.MaxUint32, Opens: true}
	if got := size(sight(1, &game.Sight{Things: []game.Thing{lies}}, places)) - empty; got > game.ThingBytes(&look) {
		t.Error("something on the ground has", got)
	}
	// With all else that can be new at once, one message is enough.
	full := sight(math.MaxUint32, &game.Sight{Own: &game.Own{ID: 1, New: true, Figure: largest}, Figures: figures[:1], Conditions: changed, Sitting: rests[:1], Health: make([]game.Health, 0),
		Moved: slices.Repeat([]game.Other{far}, count), Gone: slices.Repeat([]uint32{math.MaxUint32}, 4*count), Tiles: make([]game.TileState, 512)}, places)
	for _, tile := range full.Tiles {
		tile.Level, tile.X, tile.Y, tile.Blocked, tile.TakesAlong, tile.Door = math.MinInt32, -1<<21, -1<<21, true, true, playv1alpha1.Tile_DOOR_OPEN
	}
	for range count {
		full.Health = append(full.Health, &playv1alpha1.Health{Id: math.MaxUint32, Percent: 100})
	}
	if got := size(full); got+32<<10 > play.MaximumServerMessageBytes {
		t.Error("without what is new it has", got)
	}
}

// Everybody who sees somebody sends the same message, all at the same time.
func TestFiguresAreShared(t *testing.T) {
	t.Parallel()
	one := &items.Figure{Parts: []items.Part{{Slot: items.Body, Name: "plate", Count: 2, Colours: [4]items.Colour{items.ColourIsSet | 0x112233, items.ColourIsSet | 0x445566}}, {Slot: items.Weapon, Glow: items.Flames}}}
	sent := make([][]byte, 16)
	var group sync.WaitGroup
	for index := range sent {
		group.Go(func() {
			message := sight(7, &game.Sight{Figures: []game.NewFigure{{ID: 3, Figure: one}}}, nil)
			data, err := play.EncodeServer(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Sight{Sight: message}})
			if err != nil {
				t.Error(err)
			}
			sent[index] = data
		})
	}
	group.Wait()
	for _, data := range sent {
		if len(data) == 0 || !bytes.Equal(data, sent[0]) {
			t.Fatal("not all are sent the same")
		}
	}
	if first, second := figure(one), figure(one); first != second || figure(nil) != nil {
		t.Error("a figure is written more than once")
	}
}
