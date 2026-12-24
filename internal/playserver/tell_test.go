package playserver

import (
	"math"
	"strings"
	"testing"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/world"
	"google.golang.org/protobuf/proto"
)

// The largest update that the game makes fits into messages.
func TestLargestUpdate(t *testing.T) {
	t.Parallel()
	far := world.Position{Plane: "overworld", Level: math.MinInt32, X: math.MinInt32, Y: math.MinInt32}
	many := make([]game.Other, 200)
	gone := make([]uint32, len(many))
	for index := range many {
		many[index] = game.Other{ID: math.MaxUint32, Position: game.Point{Level: far.Level, X: far.X, Y: far.Y}, Facing: 255}
		gone[index] = math.MaxUint32
	}
	self := game.Self{LastStep: math.MaxUint32, Position: far}
	update := game.Update{
		Tick: math.MaxUint32, Arrival: math.MaxUint32, Sights: math.MaxUint32, Self: &self, Moved: many,
		Sight: &game.Sight{Own: &game.Own{ID: 1, New: true, Position: far, Facing: 255}, Others: many, Moved: many, Gone: gone, Tiles: make([]game.TileState, 512)},
	}
	// Creatures have names besides.
	for _, message := range messages(&update, nil) {
		for _, thing := range message.GetSight().GetThings() {
			thing.Kind, thing.Name = playv1alpha1.Thing_KIND_CREATURE, strings.Repeat("n", play.MaximumTextBytes)
			thing.Image = strings.Repeat("i", world.MostLookBytes-len(thing.Name)-1)
			thing.Animation = "a"
		}
		if _, err := play.EncodeServer(message); err != nil {
			t.Fatal(err)
		}
	}
	moved, selves := 0, 0
	for _, message := range messages(&update, nil) {
		if _, err := play.EncodeServer(message); err != nil {
			t.Fatal(err)
		}
		moved += len(message.GetPositions().GetMoved())
		if message.GetPositions().GetSelf() != nil {
			selves++
		}
	}
	if moved != len(many) || selves != 1 {
		t.Fatal(moved, selves)
	}
}

// Names for logging in are not told to others.
func TestOthersHaveNoName(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	first := harness.seeing()
	first.login("one")
	first.arrives()
	second := harness.seeing()
	second.login("two")
	for {
		things := first.next().GetSight().GetThings()
		if len(things) == 0 {
			continue
		}
		if thing := things[0]; len(things) != 1 || thing.GetId() != 2 || thing.GetName() != "" || thing.GetBody() != 0 || thing.GetKind() != playv1alpha1.Thing_KIND_PLAYER {
			t.Fatal(things)
		}
		return
	}
}

// A creature has the name and picture that the world gives it, and nothing
// that says how it is.
func TestCreaturesHaveNames(t *testing.T) {
	t.Parallel()
	places, err := world.Load(t.Context(), "../world/testdata/creatures.twpack")
	if err != nil {
		t.Fatal(err)
	}
	for index := range places.Spawns() {
		for _, creature := range places.Spawns()[index].Creatures {
			look := places.Look(creature.Look)
			update := game.Update{Sight: &game.Sight{Others: []game.Other{{ID: 3, Facing: 64, Look: creature.Look, Position: game.Point{X: 5, Y: 6}}, {ID: 4}}}}
			things := messages(&update, places)[0].GetSight().GetThings()
			want := &playv1alpha1.Thing{Id: 3, Kind: playv1alpha1.Thing_KIND_CREATURE, Name: look.Name, Image: look.Image, Animation: look.Animation,
				Facing: 64, Position: things[0].GetPosition()}
			if look.Name == "" || !proto.Equal(things[0], want) || things[0].GetPosition().GetX() != 5 || things[1].GetKind() != playv1alpha1.Thing_KIND_PLAYER || things[1].GetName() != "" {
				t.Fatal(things)
			}
		}
	}
	if len(places.Spawns()) == 0 {
		t.Fatal("no creatures")
	}
}
