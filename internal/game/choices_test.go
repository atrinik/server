package game

import (
	"context"
	"reflect"
	"slices"
	"sync"
	"testing"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/looks"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

var loadChoices = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/choices.twpack")
})

func newBarber(t testing.TB) (*Game, *kept, *int) {
	t.Helper()
	places, err := loadChoices()
	if err != nil {
		t.Fatal(err)
	}
	changed, kept := 0, &kept{states: make(map[session.Character]saved.State)}
	return New(Options{World: places, Seed: [2]uint64{1, 2}, Save: kept.take, Changed: func() { changed++ }}), kept, &changed
}

// client is a customer of a people, who knows what can be chosen.
func client(t *testing.T, game *Game, id session.Character, look string, copper int64, chosen looks.Choices) *speaker {
	t.Helper()
	speaker := &speaker{warrior: &warrior{carrier: &carrier{T: t, game: game, id: id}}}
	state := &saved.State{Items: &saved.Items{}, Self: &saved.Self{At: saved.Place{Plane: "overworld", X: 38<<10 + 512, Y: 1649<<10 + 512}, Money: copper, Fields: chosen.Save(nil)}}
	speaker.enter(state, Entry{SeesChoices: true, People: game.options.World.PlayerLook(look).People})
	return speaker
}

func (speaker *speaker) wants(name string, choices ...looks.Choice) items.Refusal {
	speaker.Helper()
	offer := speaker.offered(name)
	return speaker.ask(Request{Act: Accept, Offer: offer.Number, Count: 1, Price: offer.Price, Choices: choices})
}

func (speaker *speaker) chosen() looks.Choices {
	return looks.Pairs(speaker.me().ownFigure.Choices)
}

func TestTheBarber(t *testing.T) {
	t.Parallel()
	game, kept, changed := newBarber(t)
	watcher := game.comes(t, 2, true, dressed())
	one := client(t, game, 1, "human_male", 60, nil)
	one.visitShop("barber")
	free := one.offered("first")
	if free.Price != 0 || free.People == nil || len(one.offers) != 2 {
		t.Fatalf("%+v", one.offers)
	}
	// Nothing happens for what is not offered, or changes nothing.
	for name, try := range map[string]struct {
		choices []looks.Choice
		want    items.Refusal
	}{
		"nothing": {nil, items.SameLook}, "not offered": {[]looks.Choice{{Option: 3, Value: 3}}, items.LookNotOffered}, "unknown": {[]looks.Choice{{Option: 3, Value: 7}, {Option: 4, Value: 1}}, items.LookNotOffered},
		"a colour": {[]looks.Choice{{Option: 2, Value: 1<<24 | 5}}, items.LookNotOffered},
	} {
		if refusal := one.wants("first", try.choices...); refusal != try.want || one.chosen() != nil && len(one.chosen()) > 0 {
			t.Error(name, refusal, one.chosen())
		}
	}
	if refusal := one.ask(Request{Act: Accept, Offer: free.Number, Count: 2, Choices: looks.Choices{{Option: 3, Value: 7}}}); refusal != items.NotPossible {
		t.Error("two of them:", refusal)
	}
	if refusal := one.wants("apple", looks.Choice{Option: 3, Value: 7}); refusal != items.Gone {
		t.Error("choices for an apple:", refusal)
	}
	one.has(60, "")
	if refusal := one.wants("first", looks.Choice{Option: 3, Value: 7}, looks.Choice{Option: 90, Value: 1<<24 | 0xff00}); refusal != items.None {
		t.Fatal(refusal)
	}
	want := looks.Choices{{Option: 3, Value: 7}, {Option: 90, Value: 1<<24 | 0xff00}}
	if !slices.Equal(one.chosen(), want) || one.me().ownFigure.People != 1 || *changed != 1 {
		t.Fatal(one.chosen(), *changed)
	}
	// The second click on the free one comes too late, and the next one costs.
	if refusal := one.ask(Request{Act: Accept, Offer: free.Number, Count: 1, Choices: looks.Choices{{Option: 3, Value: 1}}}); refusal != items.Gone {
		t.Fatal(refusal)
	}
	paid := one.offered("change")
	if paid.Price != 50_000 || len(one.offers) != 2 {
		t.Fatalf("%+v", one.offers)
	}
	if refusal := one.wants("change", looks.Choice{Option: 3, Value: 7}); refusal != items.SameLook {
		t.Fatal(refusal)
	}
	one.told("You look like that already.")
	one.has(60, "")
	if refusal := one.wants("change", looks.Choice{Option: 1, Value: 2}); refusal != items.None {
		t.Fatal(refusal)
	}
	one.has(10, "")
	want = looks.Choices{{Option: 1, Value: 2}, {Option: 3, Value: 7}, {Option: 90, Value: 1<<24 | 0xff00}}
	// Both are saved in the same step.
	self := kept.states[1].Self
	if self.Money != 10 || !slices.Equal(looks.Chosen(self.Fields), want) || !slices.Equal(one.chosen(), want) {
		t.Fatalf("%+v", self)
	}
	if refusal := one.wants("change", looks.Choice{Option: 1, Value: 1}); refusal != items.TooLittleMoney || !slices.Equal(one.chosen(), want) {
		t.Fatal(refusal)
	}
	// Others see it a second after the last change. An older page sees nothing of it.
	for range 2 * figureTicks {
		one.tick()
	}
	watcher.hear()
	if figure, _ := watcher.of(one.me()); figure == nil || figure.People != 0 || figure.Choices != nil {
		t.Fatalf("%+v", figure)
	}
	knows := client(t, game, 3, "human_male", 0, nil)
	knows.tick()
	view := knows.me().view.of(one.me())
	if view == nil || !slices.Equal(knows.others[view.newest.ID].Figure.Choices, []uint32{1, 2, 3, 7, 90, 1<<24 | 0xff00}) {
		t.Fatalf("%+v", view)
	}
}

// What is not offered any more, or never was in this world, stays.
func TestOldChoicesStay(t *testing.T) {
	t.Parallel()
	game, kept, _ := newBarber(t)
	had := looks.Choices{{Option: 3, Value: 3}, {Option: 77, Value: 5}}
	one := client(t, game, 1, "human_male", 100, had)
	if !slices.Equal(one.chosen(), had) {
		t.Fatal(one.chosen())
	}
	one.visitShop("barber")
	if refusal := one.wants("change", looks.Choice{Option: 2, Value: 1}, looks.Choice{Option: 3, Value: 3}, looks.Choice{Option: 77, Value: 5}); refusal != items.None {
		t.Fatal(refusal)
	}
	if got := looks.Chosen(kept.states[1].Self.Fields); !slices.Equal(got, looks.Choices{{Option: 2, Value: 1}, {Option: 3, Value: 3}, {Option: 77, Value: 5}}) {
		t.Fatal(got)
	}
	if refusal := one.wants("change", looks.Choice{Option: 77, Value: 6}); refusal != items.LookNotOffered {
		t.Fatal(refusal)
	}
	// Without its people nothing is told, and all is kept.
	stranger := client(t, game, 2, "human_male", 0, nil)
	stranger.enter(&saved.State{Items: &saved.Items{}, Self: &saved.Self{At: saved.Place(game.options.World.Start()), Fields: had.Save(nil)}}, Entry{ID: 2, SeesChoices: true})
	game.Remove(1)
	stranger.tick()
	if got := looks.Chosen(kept.states[1].Self.Fields); len(got) != 3 {
		t.Error(got)
	}
}

// A character with a look goes on with a page that knows nothing of it.
func TestOlderPageTakesOver(t *testing.T) {
	t.Parallel()
	game, kept, _ := newBarber(t)
	one := client(t, game, 1, "human_male", 100, looks.Choices{{Option: 3, Value: 7}})
	arrives := func() *items.Figure {
		t.Helper()
		for _, update := range one.updates {
			if update.Arrived != nil {
				return update.Sight.Own.Figure
			}
		}
		t.Fatal("the own look is not told")
		return nil
	}
	if !slices.Equal(arrives().Choices, []uint32{3, 7}) {
		t.Fatal(arrives().Choices)
	}
	state := kept.states[1]
	one.enter(&state, Entry{People: one.me().body.people})
	if figure := arrives(); figure.Choices != nil || figure.People != 0 || len(one.chosen()) != 1 {
		t.Fatalf("%+v", figure)
	}
	// Another look is nothing new for this page.
	game.changeLook(one.me(), looks.Choices{{Option: 3, Value: 1}})
	for range 2 * figureTicks {
		one.tick()
		for _, update := range one.updates {
			if told := update.Sight.sees(); len(told) != 0 {
				t.Fatalf("%+v", told[0])
			}
		}
	}
}

func TestWhoCannotChoose(t *testing.T) {
	t.Parallel()
	game, _, _ := newBarber(t)
	dwarf := client(t, game, 1, "dwarf_female", 100, nil)
	dwarf.must(Request{Act: Talk, Thing: dwarf.who("barber")})
	if dwarf.window != 0 || dwarf.speech == nil {
		t.Fatal("a dwarf at the barber")
	}
	// A page that does not know what can be chosen is not offered it.
	older := client(t, game, 2, "human_male", 100, nil)
	older.me().seesChoices = false
	older.visitShop("barber")
	if len(older.offers) != 1 || older.offered("apple").Item == nil {
		t.Fatalf("%+v", older.offers)
	}
}

// After a mistake in the program a character has its money and its look as they
// are, or it would have paid for nothing.
func TestRescuedLook(t *testing.T) {
	t.Parallel()
	game, kept, _ := newBarber(t)
	one := client(t, game, 1, "human_male", 100, looks.Choices{{Option: 3, Value: 1}})
	one.visitShop("barber")
	game.options.Save = nil // Nothing is saved until the mistake.
	if refusal := one.wants("change", looks.Choice{Option: 3, Value: 7}); refusal != items.None {
		t.Fatal(refusal)
	}
	me := one.me()
	me.saved = kept.states[1]
	game.options.Save = kept.take
	game.rescue(me)
	me.broken = true
	game.save()
	self := kept.states[1].Self
	if self.Money != 50 || !slices.Equal(looks.Chosen(self.Fields), looks.Choices{{Option: 3, Value: 7}}) {
		t.Fatalf("%+v", self)
	}
}

// A character that was made with choices is like any other new one: also after it
// has died, and with what it gets at the beginning.
func TestNewCharactersAreAlike(t *testing.T) {
	t.Parallel()
	// They begin elsewhere than at the usual safe place.
	places, err := world.LoadFrom(t.Context(), "../world/testdata/choices.twpack", &twpiece.Tile{Plane: "overworld", X: 38, Y: 1650})
	if err != nil {
		t.Fatal(err)
	}
	kept := &kept{states: make(map[session.Character]saved.State)}
	game := New(Options{World: places, Seed: [2]uint64{1, 2}, Save: kept.take})
	look := places.PlayerLook("human_male")
	chosen := looks.Choices{{Option: 3, Value: 7}}
	made := Newborn(places)
	made.Fields = chosen.Save(nil)
	for id, state := range map[session.Character]*saved.State{1: {}, 2: {Self: made}} {
		game.Enter(Entry{ID: id, Seat: 1, State: state, Look: look.Look, Strength: look.Strength, StartingItems: look.StartingItems, Fighter: look.Fighter, People: look.People})
	}
	same := func(when string) {
		t.Helper()
		game.mustSave = true
		for _, one := range game.characters {
			one.mustSave = true
		}
		game.Tick()
		plain, special := kept.states[1], kept.states[2]
		self := *special.Self
		if self.Fields = nil; !reflect.DeepEqual(self, *plain.Self) || !slices.Equal(looks.Chosen(special.Self.Fields), chosen) {
			t.Fatalf("%s: %+v, %+v", when, self, *plain.Self)
		}
		one, two := count(plain.Items), count(special.Items)
		if one == 0 || one != two {
			t.Fatal(when, one, two)
		}
	}
	same("new")
	for _, one := range game.characters {
		one.fighter.health = 0
		game.die(one, nil)
	}
	same("after dying")
	if at := kept.states[2].Self; at.Safe == nil || *at.Safe == saved.Place(places.Start()) || at.At != *at.Safe {
		t.Errorf("%+v", at)
	}
}

func count(list *saved.Items) int {
	if list == nil {
		return 0
	}
	return len(list.List)
}

// Whoever has more than browsers can be told keeps all of it.
func TestTooManyChoicesOfOne(t *testing.T) {
	t.Parallel()
	game, kept, _ := newBarber(t)
	var many looks.Choices
	for option := range uint32(200) {
		many = append(many, looks.Choice{Option: option + 1, Value: 1<<25 - 1})
	}
	one := client(t, game, 1, "human_male", 100, many)
	if told := one.me().ownFigure.Choices; len(told) == 0 || len(told) >= 200 || told[0] != 1 {
		t.Fatal(told)
	}
	one.visitShop("barber")
	if refusal := one.wants("change", looks.Choice{Option: 3, Value: 7}); refusal != items.None {
		t.Fatal(refusal)
	}
	many = slices.Clone(many)
	many[2].Value = 7
	if got := looks.Chosen(kept.states[1].Self.Fields); !slices.Equal(got, many) {
		t.Fatal(got)
	}
}
