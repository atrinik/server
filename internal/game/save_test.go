package game

import (
	"context"
	"reflect"
	"testing"
	"time"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
)

// kept remembers what a game hands over, like storage would.
type kept struct {
	states map[session.Character]saved.State
	times  int
	last   []saving.Saved
}

func (kept *kept) take(all []saving.Saved) {
	kept.times++
	kept.last = all
	for _, one := range all {
		kept.states[one.ID] = one.State
	}
}

func saves(t *testing.T) (*player, *kept) {
	t.Helper()
	player, kept := enter(t), &kept{states: make(map[session.Character]saved.State)}
	player.game.options.Save = kept.take
	return player, kept
}

func isClosed(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

func TestSavesTogetherAndNotTooOften(t *testing.T) {
	t.Parallel()
	player, kept := saves(t)
	player.game.enter(2, 1)
	if player.tick(); kept.times != 1 || len(kept.last) != 2 {
		t.Fatal("not saved on entering:", kept.times, kept.last)
	}
	for player.game.tick%saveTicks != saveTicks-2 {
		player.walk(1, 127, 0)
	}
	if player.tick(); kept.times != 1 {
		t.Fatal("saved", kept.times, "times")
	}
	if player.tick(); kept.times != 2 || len(kept.last) != 1 || kept.last[0].ID != 1 || world.Position(kept.last[0].State.Self.At) != player.me().position() {
		t.Fatalf("%d times, %+v", kept.times, kept.last)
	}
	// Whoever goes makes that all are saved, at the same moment.
	player.walk(3, -127, 0)
	at := player.me().position()
	player.game.Remove(2)
	done := player.game.Sync()
	if isClosed(done) {
		t.Fatal("too early")
	}
	if player.tick(); !isClosed(done) || kept.times != 3 || len(kept.last) != 1 && len(kept.last) != 2 || world.Position(kept.states[1].Self.At) != at {
		t.Fatalf("%d times, %+v", kept.times, kept.last)
	}
	// What was handed over does not change any more.
	before := *kept.states[1].Self
	player.walk(5, 127, 0)
	if !reflect.DeepEqual(before, *kept.states[1].Self) {
		t.Fatal("a copy has changed")
	}
}

func TestLeavingAndComingBack(t *testing.T) {
	t.Parallel()
	player, kept := saves(t)
	player.walk(12, 127, 0)
	at := player.me().position()
	player.me().found, player.me().unsavedRooms = []int{0}, 1
	state := kept.states[1]
	state.Items = &saved.Items{List: []saved.Item{{Definition: "unknown", Count: 1}}}
	player.me().carried = items.Bring(player.game.options.World.Items(), state.Items, 0, 1)
	player.game.Remove(1)
	player.tick()
	left := kept.states[1]
	if world.Position(left.Self.At) != at || !reflect.DeepEqual(left.Items, state.Items) || len(left.Self.Rooms) != 1 {
		t.Fatalf("%+v", left)
	}
	// A room that is not in the world any more is kept, too.
	gone := saved.Tile{Plane: "gone", X: 5}
	self := *left.Self
	self.Rooms = append([]saved.Tile{gone}, self.Rooms...)
	left.Self = &self
	player.visit = player.game.Enter(Entry{ID: 1, Seat: 5, Name: "Mira", State: &left, Arrivals: 3, Things: 40})
	player.tick()
	me := player.me()
	if me.position() != at || me.name != "Mira" || len(me.found) != 1 || !reflect.DeepEqual(kept.states[1].Self.Rooms, self.Rooms) || kept.states[1].Items != left.Items {
		t.Fatalf("%+v", me)
	}
	if arrived := player.seen[0].Arrived; arrived == nil || arrived.Own <= 40 {
		t.Fatalf("numbers do not go on: %+v", player.seen[0])
	}
	// Whoever is there goes on as they are.
	player.walk(3, 127, 0)
	at = me.position()
	player.game.Enter(Entry{ID: 1, Seat: 6, Name: "Mira", State: &saved.State{}})
	if player.tick(); player.me().position() != at {
		t.Fatal("taken back to an older self")
	}
}

func TestEnteringOneWhoIsNotThere(t *testing.T) {
	t.Parallel()
	player := enter(t)
	visit := player.game.Enter(Entry{ID: 9, Seat: 1})
	player.tick()
	if _, err := visit.Take(); err == nil || player.game.find(9) != nil {
		t.Fatal(err)
	}
}

func TestPlacesWhereNobodyCanStand(t *testing.T) {
	t.Parallel()
	player := enter(t)
	start := player.game.options.World.Start()
	for id, place := range []saved.Place{{Plane: "gone"}, {Plane: start.Plane, Level: 100}, {Plane: start.Plane, X: -1 << 31, Y: 1<<31 - 1}} {
		player.game.Enter(Entry{ID: session.Character(id + 10), State: &saved.State{Self: &saved.Self{At: place}}})
		player.tick()
		if at := player.game.find(session.Character(id + 10)).position(); at != start {
			t.Error(place, "leads to", at)
		}
	}
}

func TestNamesReachThoseWhoSee(t *testing.T) {
	t.Parallel()
	player := enter(t)
	watched := &watched{TB: t}
	watched.hear(player.seen)
	player.game.Enter(Entry{ID: 2, Seat: 1, Look: 5, State: &saved.State{}})
	player.tick()
	watched.hear(player.seen)
	other := watched.last
	if len(watched.known) != 1 || watched.names[other] != "" || watched.looks[other] != 5 {
		t.Fatal(watched.known, watched.names)
	}
	player.game.Enter(Entry{ID: 2, Seat: 2, Name: "Mira"})
	player.tick()
	if watched.hear(player.seen); watched.names[other] != "Mira" || len(watched.known) != 1 {
		t.Fatal("the new name was not told")
	}
	if player.tick(); len(player.seen) != 0 {
		t.Fatalf("told again: %+v", player.seen)
	}
}

func TestLastSaveAtTheEnd(t *testing.T) {
	t.Parallel()
	player, kept := saves(t)
	player.walk(2, 127, 0)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		player.game.Run(ctx)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("does not end")
	}
	if kept.states[1].Self == nil || world.Position(kept.states[1].Self.At) != player.me().position() {
		t.Fatal("not saved at the end")
	}
}
