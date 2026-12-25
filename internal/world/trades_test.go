package world

import (
	"cmp"
	"errors"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/trade"
)

// TestRealTrades looks for everybody in the pack that ATRINIK_TEST_PACK names
// whose window does not open, and for ways to earn money by trading alone.
func TestRealTrades(t *testing.T) {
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
	allDone := &character.Quests{}
	for id := range book.Quests {
		allDone.List = append(allDone.List, character.Quest{Name: id, State: story.Completed})
	}
	traders, priests := 0, 0
	var later, closed []string // after a quest, and never
	for _, spawn := range world.Spawns() {
		for index := range spawn.Creatures {
			one := &spawn.Creatures[index]
			if one.Trade == "" {
				continue
			}
			traders++
			if world.Trades()[one.Trade].EndsWeakness() {
				priests++
			}
			own := story.Own{Quests: &character.Quests{}, Carried: items.Bring(book.Catalog, &character.Items{}, 0, 100)}
			if hasOpened, _ := opens(book, one, own, random, keys); hasOpened {
				continue
			}
			own.Quests = allDone
			if hasOpened, err := opens(book, one, own, random, keys); hasOpened {
				later = append(later, one.Trade)
			} else if closed = append(closed, one.Trade); !errors.Is(err, story.ErrNotPossible) {
				t.Error(one.Trade, "never opens, and nothing says why:", err)
			}
		}
	}
	t.Log(traders, "traders,", priests, "of them priests; open after a quest:", later, "never:", closed)
	if traders != len(world.Trades()) {
		t.Error(len(world.Trades()), "trades for", traders)
	}

	stocks, services, refused := make(map[string]*trade.Stock), make(map[string]int), 0
	names := slices.Sorted(maps.Keys(world.Trades()))
	for _, name := range names {
		stocks[name] = world.Trades()[name].NewStock(book.Catalog, random)
	}
	goods, fixed, best, bestOf := 0, 0, 0.0, ""
	for _, name := range names {
		stock := stocks[name]
		for round := range 20 {
			for _, good := range stock.Goods {
				if good.Service != nil && round == 0 {
					services[good.Service.Kind]++
				}
				if good.Spell != nil && round == 0 {
					refused++
				}
				if good.Item == nil {
					continue
				}
				if goods++; good.ID != "" && round == 0 {
					fixed++
				}
				price := good.Price(1)
				// Also if the player has it identified, or its curse taken away,
				// for nothing.
				for _, item := range []*items.Item{good.Item, good.Item.Identified()} {
					stack := &items.Stack{Item: item, Count: 1}
					for _, buyer := range names {
						bid := stocks[buyer].Bid(stack)
						for _, count := range []int64{1, 2, 3, 7, 49, 999, 1001, 65535} {
							if pays, gets := items.ToPay(price, count), items.ToGet(bid, count); gets > pays {
								t.Errorf("%d of %s from %s cost %d and bring %d from %s", count, item.Definition(), name, pays, gets, buyer)
							}
						}
						if part := float64(bid) / float64(max(price, 1)); part > best {
							best, bestOf = part, item.Definition()
						}
					}
				}
			}
			stock.Refill(book.Catalog, random)
		}
	}
	t.Logf("%d goods, %d always there, %d spells, services %v; the best to sell again is %s for %.0f %%", goods, fixed, refused, services, bestOf, best*100)
}

// opens tries all answers for a while.
func opens(book *story.Book, one *Creature, own story.Own, random *rand.Rand, keys *items.NewKeys) (hasOpened bool, refusal error) {
	seen, next := make(map[string]bool), []string{story.Hello}
	for len(next) > 0 {
		topic := next[0]
		if next = next[1:]; seen[topic] {
			continue
		}
		seen[topic] = true
		scene := &story.Scene{Own: own, Player: "Somebody", Speaker: "Another", Option: one.Option, IsMale: true, HasTrade: true, HasOffers: true,
			Now: time.Unix(1_800_000_000, 0), Keys: keys, Random: random}
		reply, err := book.Say(scene, one.Talk, topic)
		if err != nil {
			refusal = cmp.Or(refusal, err)
			continue
		}
		if reply.OpensTrade {
			return true, nil
		}
		if reply.Speech != nil {
			for _, choice := range reply.Speech.Choices {
				if choice.With == "" && choice.Topic != "" {
					next = append(next, choice.Topic)
				}
			}
		}
	}
	return false, refusal
}
