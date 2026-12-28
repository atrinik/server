package game

import (
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
)

func newJeweller(t *testing.T, self saved.Self) (*Game, *kept, *speaker) {
	t.Helper()
	places, err := world.Load(t.Context(), "../world/testdata/jewels.twpack")
	if err != nil {
		t.Fatal(err)
	}
	kept := &kept{states: make(map[session.Character]saved.State)}
	game := New(Options{World: places, Seed: [2]uint64{1, 2}, Save: kept.take})
	one := &speaker{warrior: &warrior{carrier: &carrier{T: t, game: game, id: 1}}}
	self.At = saved.Place{Plane: "overworld", X: 38<<10 + 512, Y: 1649<<10 + 512}
	one.enter(&saved.State{Items: &saved.Items{}, Self: &self}, Entry{})
	one.visitShop("jeweller")
	return game, kept, one
}

func (speaker *speaker) wear(name string, slot items.Slot) items.Refusal {
	speaker.Helper()
	return speaker.ask(Request{Act: Wear, Item: speaker.owns(name), Slot: slot})
}

// owns finds something that the player carries by its name.
func (speaker *speaker) owns(name string) uint32 {
	speaker.Helper()
	for id, item := range speaker.carried {
		if item.Name == name {
			return id
		}
	}
	speaker.Fatal("does not have", name)
	return 0
}

func TestPiercings(t *testing.T) {
	t.Parallel()
	game, kept, one := newJeweller(t, saved.Self{Money: 60})
	// Everything can be bought first, and what needs no hole can be worn.
	for _, name := range []string{"hair flower", "feather", "ear drops", "nose ring"} {
		if refusal := one.buy(name, 1); refusal != items.None {
			t.Fatal(name, refusal)
		}
	}
	for name, want := range map[string]items.Refusal{"hair flower": items.None, "feather": items.None, "ear drops": items.NotPierced, "nose ring": items.NotPierced} {
		if refusal := one.wear(name, items.NoSlot); refusal != want {
			t.Error(name, refusal)
		}
		// A hole would not help there.
		if refusal := one.wear(name, items.Neck); refusal != items.CannotWear {
			t.Error(name, "at the neck:", refusal)
		}
	}
	// One place for its price, once.
	if refusal := one.buy("pierce nose", 2); refusal != items.NotPossible {
		t.Error("two holes:", refusal)
	}
	if refusal := one.buy("pierce nose", 1); refusal != items.None || one.me().carried.Money != 60-4*4-20 {
		t.Fatal(refusal, one.me().carried.Money)
	}
	if refusal := one.buy("pierce nose", 1); refusal != items.NotPossible || one.me().carried.Money != 60-4*4-20 {
		t.Error("again:", refusal, one.me().carried.Money)
	}
	for range 2 {
		if refusal := one.wear("nose ring", items.NoSlot); refusal != items.None {
			t.Fatal(refusal)
		}
		if refusal := one.ask(Request{Act: TakeOff, Item: one.owns("nose ring")}); refusal != items.None {
			t.Fatal(refusal)
		}
	}
	one.wear("nose ring", items.NoSlot)
	if refusal := one.wear("ear drops", items.NoSlot); refusal != items.NotPierced {
		t.Error("the nose is not an ear:", refusal)
	}
	if refusal := one.buy("pierce ears", 1); refusal != items.None || one.wear("ear drops", items.NoSlot) != items.None {
		t.Fatal(refusal)
	}
	// Others see what is large enough, and never the nose.
	for range 2 * figureTicks {
		one.tick()
	}
	seen := ""
	for _, part := range one.me().figure.Parts {
		seen += part.Name + " "
	}
	if seen != "flower feather ear_drops " {
		t.Errorf("others see %q", seen)
	}
	// It stays so, also with what is worn there.
	game.save()
	state := kept.states[1]
	if err := state.Check(); err != nil {
		t.Fatal(err)
	}
	if fields := state.Self.Fields; fields["is_pierced.nose"] != true || fields["is_pierced.ears"] != true || len(fields) != 2 {
		t.Fatal(fields)
	}
	_, _, again := newJeweller(t, *state.Self)
	if refusal := again.buy("nose ring", 1); refusal != items.None || again.wear("nose ring", items.NoSlot) != items.None {
		t.Fatal("not pierced any more", refusal)
	}
}

func TestPiercingWithoutMoney(t *testing.T) {
	t.Parallel()
	_, _, one := newJeweller(t, saved.Self{Money: 19})
	if refusal := one.buy("pierce nose", 1); refusal != items.TooLittleMoney || one.me().isPierced("nose") || one.me().carried.Money != 19 {
		t.Fatal(refusal)
	}
}

// After a mistake in the program a character keeps the hole that it has paid for.
func TestRescuedPiercing(t *testing.T) {
	t.Parallel()
	game, kept, one := newJeweller(t, saved.Self{Money: 50, Fields: saved.Fields{"kept": "as it is"}})
	game.save()
	before := kept.states[1]
	game.options.Save = nil // Nothing is saved until the mistake.
	if refusal := one.buy("pierce nose", 1); refusal != items.None {
		t.Fatal(refusal)
	}
	me := one.me()
	me.saved = before
	game.options.Save = kept.take
	game.rescue(me)
	me.broken = true
	game.save()
	self := kept.states[1].Self
	if self.Money != 30 || self.Fields["is_pierced.nose"] != true || self.Fields["kept"] != "as it is" || before.Self.Fields["is_pierced.nose"] != nil {
		t.Fatalf("%+v, before %+v", self, before.Self)
	}
}
