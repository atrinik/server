package world

import (
	"errors"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/weather"
)

func TestStories(t *testing.T) {
	t.Parallel()
	world, err := Load(t.Context(), "testdata/talks.twpack")
	if err != nil {
		t.Fatal(err)
	}
	talks := make(map[string]string)
	for _, spawn := range world.Spawns() {
		for _, one := range spawn.Creatures {
			name := world.Look(one.Look).Name
			talks[name] = one.Talk
			if name != "big rat" || spawn.At.Level != 0 {
				continue
			}
			finds := one.Fighter.Finds
			if len(finds) != 2 || finds[0].Quest != "stolen_staff" || finds[0].Part != "secret_fetch" || finds[0].IsKill || finds[0].Items[0].Item.Definition() != "staff" ||
				!finds[1].IsKill || finds[1].Part != "secret_rats" || len(finds[1].Items) != 0 {
				t.Errorf("%+v", finds)
			}
			if has := one.Fighter.Carries; len(has) != 1 || has[0].Item.Definition() != "sword" {
				t.Errorf("%+v", has)
			}
		}
	}
	if !maps.Equal(talks, map[string]string{"old woman": "secret_woman", "ferryman": "secret_ferryman", "pedlar": "secret_pedlar", "merchant": "secret_merchant", "priest": "secret_priest", "big rat": ""}) {
		t.Error(talks)
	}
	for place, isRight := range map[[3]int64]bool{{0, 37, 1649}: true, {0, 37 + 1<<32, 1649}: false, {5, 37, 1649}: false, {0, -5, 7}: false} {
		if err := world.checkMove("overworld", int32(place[0]), place[1], place[2]); (err == nil) != isRight {
			t.Error(place, err)
		}
	}
	index := slices.IndexFunc(world.Chests(), func(one Chest) bool { return len(one.Finds) > 0 })
	if index < 0 {
		t.Fatal("no chest with a find")
	}
	chest := world.Chests()[index]
	if chest.IsShut || len(chest.Finds) != 2 || chest.Finds[0].Items[0].Item.Definition() != "herb" || !chest.Finds[0].Items[0].Item.Vanishes() ||
		chest.Finds[1].Quest != "secret_keepsake" || chest.Finds[1].Part != "" || chest.Finds[1].Items[0].Item.Vanishes() {
		t.Errorf("%+v", chest)
	}
}

// TestRealStories opens every talk of the pack that ATRINIK_TEST_PACK names, and
// gives answers at random until nearly all of it was said.
func TestRealStories(t *testing.T) {
	t.Parallel()
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		t.Skip("no pack")
	}
	world, err := Load(t.Context(), pack)
	if err != nil {
		t.Fatal(err)
	}
	book, random, keys := world.Stories(), rand.New(rand.NewPCG(1, 2)), &items.NewKeys{}
	now := time.Unix(1_800_000_000, 0)
	begin := func() story.Own {
		return story.Own{Quests: &character.Quests{}, Carried: items.Bring(book.Catalog, &character.Items{}, 0, 100)}
	}
	unbuilt, options, hasTrade := make(map[string]int), make(map[string][]string), make(map[string]bool)
	for _, spawn := range world.Spawns() {
		for _, one := range spawn.Creatures {
			hasTrade[one.Talk] = hasTrade[one.Talk] || one.Trade != ""
		}
	}
	say := func(own story.Own, talk, topic, option string) (*story.Reply, error) {
		scene := &story.Scene{HasTrade: hasTrade[talk], HasOffers: hasTrade[talk], Own: own, Player: "Somebody", Speaker: "Another", Option: option, IsMale: random.IntN(2) == 0, IsFemale: random.IntN(2) == 0, Now: now, Keys: keys, Random: random,
			Outlook: func() []string { return weather.Outlooks[random.IntN(len(weather.Outlooks)):] }}
		reply, err := book.Say(scene, talk, topic)
		if errors.Is(err, story.ErrNotPossible) {
			unbuilt[err.Error()]++
		} else if err != nil && !errors.Is(err, story.ErrNothing) {
			t.Fatalf("%q, %q: %v", talk, topic, err)
		}
		return reply, err
	}
	// First everybody in the world, as somebody new. Whoever has nothing to say
	// must have a reason.
	speakers, speaking, refusals := 0, 0, make(map[string]string)
	for _, spawn := range world.Spawns() {
		for _, one := range spawn.Creatures {
			if one.Talk == "" {
				continue
			}
			speakers++
			if !slices.Contains(options[one.Talk], one.Option) {
				options[one.Talk] = append(options[one.Talk], one.Option)
			}
			if _, err := say(begin(), one.Talk, story.Hello, one.Option); err == nil {
				speaking++
			} else {
				refusals[strings.TrimSpace(one.Talk+" "+one.Option)] = err.Error()
				if !errors.Is(err, story.ErrNotPossible) {
					t.Errorf("%s of %s says nothing: %v", one.Talk, world.Look(one.Look).Name, err)
				}
			}
		}
	}
	t.Log(speakers, "can talk,", speaking, "say something to somebody new")
	for _, talk := range slices.Sorted(maps.Keys(refusals)) {
		t.Log("refused:", talk, "-", refusals[talk])
	}
	talks := slices.Sorted(maps.Keys(options))
	// Then through all quests, with whatever they need.
	var finds []story.Find
	for _, spawn := range world.Spawns() {
		for _, one := range spawn.Creatures {
			if one.Fighter != nil {
				for _, find := range one.Fighter.Finds {
					finds = append(finds, find.Find)
				}
			}
		}
	}
	for _, chest := range world.Chests() {
		finds = append(finds, chest.Finds...)
	}
	heard, ended := make(map[string]bool), make(map[string]bool)
	for range 12 {
		own := begin()
		for range 3000 {
			talk, topic := talks[random.IntN(len(talks))], story.Hello
			option := options[talk][random.IntN(len(options[talk]))]
			for range 40 {
				reply, err := say(own, talk, topic, option)
				if err != nil {
					break
				}
				heard[talk+" "+topic] = true
				if own = reply.Own; reply.Speech == nil || len(reply.Speech.Choices) == 0 {
					break
				}
				choice := reply.Speech.Choices[random.IntN(len(reply.Speech.Choices))]
				if topic = choice.Topic; choice.With != "" {
					talk = choice.With
				}
				if topic == "" {
					break
				}
			}
			if find := &finds[random.IntN(len(finds))]; book.Wants(&own, find) {
				own, _ = book.Get(own, find, keys)
			}
			for _, quest := range book.Journal(&own) {
				if quest.State == story.Completed {
					ended[quest.ID] = true
				}
			}
		}
	}
	t.Log("heard", len(heard), "topics and ended", len(ended), "of", len(book.Quests), "quests; refused:", unbuilt)
}
