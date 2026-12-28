package world

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/trade"
	"github.com/atrinik/server/internal/weather"
)

// deal is what a trader gives for money and other things.
type deal struct {
	item  string
	price float64 // for all it gives, in thousandths of a copper coin
	gives int64
	costs map[string]int64
}

// comesTo is what one of the item comes to if what is handed over comes to this.
// It says false if that is not known of all of it.
func (deal deal) comesTo(all map[string]float64) (float64, bool) {
	sum := deal.price
	for item, count := range deal.costs {
		one, isKnown := all[item]
		if !isKnown {
			return 0, false
		}
		sum += one * float64(count)
	}
	return sum / float64(deal.gives), true
}

// worthHandedOver returns what one of each item comes to that is handed over in
// a deal. The content counts in the same way:
//   - It is free if it can be found, or if nobody offers it.
//   - Otherwise it comes to as much as its cheapest offer, by the same rule.
//   - If every offer of it needs one already, the first may come from a chest and
//     comes to what somebody pays for it.
//
// What can be made more and more of comes to less and less, down to what the
// last one costs.
func worthHandedOver(deals []deal, isFound func(string) bool, bid func(string) float64) map[string]float64 {
	all, isOffered := make(map[string]float64), make(map[string]bool)
	for _, deal := range deals {
		isOffered[deal.item] = true
	}
	for _, deal := range deals {
		for item := range deal.costs {
			if isFound(item) || !isOffered[item] {
				all[item] = 0
			}
		}
	}
	for {
		for changed := true; changed; {
			changed = false
			for _, deal := range deals {
				one, isKnown := deal.comesTo(all)
				if before, has := all[deal.item]; isKnown && (!has || one < before-1e-6*max(before, 1)) {
					all[deal.item], changed = one, true
				}
			}
		}
		circle := circleOf(deals, all)
		if len(circle) == 0 {
			return all
		}
		for _, item := range circle {
			all[item] = bid(item)
		}
	}
}

// circleOf returns items that are only offered for each other, or for
// themselves, or nothing if it is known of all what they come to.
func circleOf(deals []deal, known map[string]float64) []string {
	needs := make(map[string][]string)
	for _, deal := range deals {
		if _, isKnown := known[deal.item]; isKnown {
			continue
		}
		for item := range deal.costs {
			if _, isKnown := known[item]; !isKnown {
				needs[deal.item] = append(needs[deal.item], item)
			}
		}
	}
	reached := func(from string) []string {
		var all []string
		for next := slices.Clone(needs[from]); len(next) > 0; next = next[1:] {
			if !slices.Contains(all, next[0]) {
				all, next = append(all, next[0]), append(next, needs[next[0]]...)
			}
		}
		return all
	}
	for item := range needs {
		// Whatever leads out of a circle leads to another one, which comes first.
		circle := reached(item)
		if !slices.ContainsFunc(circle, func(other string) bool { return !slices.Contains(reached(other), item) }) {
			return circle
		}
	}
	return nil
}

func TestWorthHandedOver(t *testing.T) {
	t.Parallel()
	// The deals of a dyer, in copper. A woad flower can be found.
	dyer := []deal{
		{"woad", 20, 1, nil}, {"woad", 5, 1, map[string]int64{"woad flower": 3}}, {"weld", 20, 1, nil},
		{"forest", 0, 2, map[string]int64{"woad": 1, "weld": 1}}, {"teal", 0, 2, map[string]int64{"woad": 1, "forest": 1}},
	}
	for name, check := range map[string]struct {
		more []deal
		want map[string]float64
	}{
		"a dyer":                             {nil, map[string]float64{"woad flower": 0, "woad": 5, "weld": 20, "forest": 12.5, "teal": 8.75}},
		"somebody sells the flower for less": {[]deal{{"woad flower", 1, 1, nil}}, map[string]float64{"woad flower": 0, "woad": 5}},
		"there and back":                     {[]deal{{"woad", 0, 1, map[string]int64{"forest": 1}}}, map[string]float64{"woad": 5, "forest": 12.5}},
		"three for two":                      {[]deal{{"woad", 0, 3, map[string]int64{"woad": 2}}}, map[string]float64{"woad": 0, "weld": 20, "forest": 10}},
		"more in two steps":                  {[]deal{{"woad", 0, 3, map[string]int64{"forest": 1}}, {"weld", 0, 3, map[string]int64{"forest": 1}}}, map[string]float64{"woad": 0, "weld": 0, "forest": 0}},
		"a lamp is filled":                   {[]deal{{"lamp", 2, 1, map[string]int64{"lamp": 1}}}, map[string]float64{"lamp": 7}},
		"a lamp is lit":                      {[]deal{{"lit lamp", 5, 1, map[string]int64{"lamp": 1}}, {"lamp", 2, 1, map[string]int64{"lamp": 1}}}, map[string]float64{"lamp": 7, "lit lamp": 12}},
		"and filled when it is lit": {[]deal{{"lit lamp", 1, 1, map[string]int64{"lit lamp": 1}}, {"lit lamp", 5, 1, map[string]int64{"lamp": 1}}, {"lamp", 2, 1, map[string]int64{"lamp": 1}}},
			map[string]float64{"lamp": 7, "lit lamp": 12}},
		"two lamps for each other":       {[]deal{{"lamp", 1, 1, map[string]int64{"candle": 1}}, {"candle", 1, 1, map[string]int64{"lamp": 1}}}, map[string]float64{"lamp": 7, "candle": 7}},
		"a lamp becomes two":             {[]deal{{"lamp", 2, 2, map[string]int64{"lamp": 1}}}, map[string]float64{"lamp": 2}},
		"a lamp becomes two, but dearly": {[]deal{{"lamp", 9, 2, map[string]int64{"lamp": 1}}}, map[string]float64{"lamp": 7}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			all := worthHandedOver(append(slices.Clone(dyer), check.more...), func(item string) bool { return item == "woad flower" }, func(string) float64 { return 7 })
			for item, want := range check.want {
				if one, isKnown := all[item]; !isKnown || math.Abs(one-want) > 1e-3 {
					t.Errorf("%s comes to %v instead of %v", item, one, want)
				}
			}
		})
	}
}

// dealsOf returns the offers of all traders that are always there, with what is handed
// over for them.
func dealsOf(stocks map[string]*trade.Stock) []deal {
	var all []deal
	for _, name := range slices.Sorted(maps.Keys(stocks)) {
		for _, good := range stocks[name].Goods {
			if good.Item != nil && good.ID != "" {
				all = append(all, dealOf(good))
			}
		}
	}
	return all
}

func dealOf(good *trade.Good) deal {
	one := deal{good.Item.Definition(), float64(good.Price(1)), good.Gives, make(map[string]int64)}
	for _, cost := range good.Costs {
		one.costs[cost.Item.Definition()] += cost.Count
	}
	return one
}

// profits are how somebody can earn money with an offer by taking it so many times
// and selling what it gives.
func profits(good *trade.Good, handedOver map[string]float64, stocks map[string]*trade.Stock) (all []string, best float64) {
	one := dealOf(good)
	one.price = 0
	others, _ := one.comesTo(handedOver)
	others *= float64(good.Gives)
	price := good.Price(1)
	// Also if the player has it identified, or its curse taken away, for nothing.
	for _, item := range []*items.Item{good.Item, good.Item.Identified()} {
		stack := &items.Stack{Item: item, Count: 1}
		for _, buyer := range slices.Sorted(maps.Keys(stocks)) {
			bid := stocks[buyer].Bid(stack)
			for _, times := range []int64{1, 2, 3, 7, 49, 999, 1001, 65535} {
				if times > items.MostCount/good.Gives {
					continue
				}
				// What was handed over could have been had for this, but not for less.
				pays := float64(items.ToPay(price, times)) + others*float64(times)/1000
				if gets := items.ToGet(bid, times*good.Gives); float64(gets) > pays+1e-3 {
					all = append(all, fmt.Sprintf("%d times %d of %s come to %.1f and bring %d from %s", times, good.Gives, item.Definition(), pays, gets, buyer))
				}
			}
			best = max(best, float64(bid)*float64(good.Gives)/max(float64(price)+others, 1))
		}
	}
	return all, best
}

// The dyer of the test world makes a red pot from three flowers and 5 copper, and
// two black pots from a red one and a brass one, which nobody sells.
func TestProfits(t *testing.T) {
	t.Parallel()
	world, err := Load(t.Context(), "testdata/dyes.twpack")
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		item    string
		pays    int64 // what somebody gives for one
		doubles bool  // the dyer also gives two red pots for one
		richBy  []string
	}{
		{"black_pot", 2, false, nil}, {"black_pot", 3, false, []string{"secret_mix"}},
		{"red_pot", 5, false, nil}, {"red_pot", 6, false, []string{"secret_make"}}, {"red_pot", 21, false, []string{"secret_make", "secret_red"}},
		{"red_pot", 1, true, []string{"double"}}, {"black_pot", 1, true, []string{"secret_mix"}}, {"brass_pot", 1, true, nil},
	} {
		stocks := map[string]*trade.Stock{"buyer": {Trade: &trade.Trade{BuysItems: []trade.Wanted{{Item: check.item, Price: check.pays}}}}}
		for name, one := range world.Trades() {
			stocks[name] = one.NewStock(world.Stories().Catalog, rand.New(rand.NewPCG(1, 2)))
		}
		dyer := stocks["secret_dyer"]
		if red := slices.IndexFunc(dyer.Goods, func(good *trade.Good) bool { return good.ID == "secret_red" }); check.doubles {
			pot := dyer.Goods[red].Item
			dyer.Goods = append(slices.Clone(dyer.Goods), &trade.Good{ID: "double", Item: pot, Gives: 2, Costs: []items.Stack{{Item: pot, Count: 1}}})
		}
		handedOver := worthInWorld(world, stocks)
		var richBy []string
		for _, good := range dyer.Goods {
			if good.Item == nil {
				continue
			}
			if all, _ := profits(good, handedOver, stocks); len(all) > 0 {
				richBy = append(richBy, good.ID)
			}
		}
		if slices.Sort(richBy); !slices.Equal(richBy, check.richBy) {
			t.Errorf("if somebody pays %d for a %s, one earns with %v instead of %v", check.pays, check.item, richBy, check.richBy)
		}
	}
}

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
	handedOver := worthInWorld(world, stocks)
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
				all, part := profits(good, handedOver, stocks)
				for _, one := range all {
					t.Error(name, "makes one rich:", one)
				}
				if part > best {
					best, bestOf = part, good.Item.Definition()
				}
			}
			stock.Refill(book.Catalog, random)
		}
	}
	t.Logf("%d goods, %d always there, %d spells, services %v; the best to sell again is %s for %.0f %%", goods, fixed, refused, services, bestOf, best*100)
}

// worthInWorld is worthHandedOver for a whole world.
func worthInWorld(world *World, stocks map[string]*trade.Stock) map[string]float64 {
	isFound, handed := make(map[string]bool), make(map[string]*items.Item)
	for _, one := range world.Loose() {
		isFound[one.Item.Definition()] = true
	}
	for _, chest := range world.Chests() {
		for _, held := range chest.Holds {
			if !held.IsFixed && !chest.IsShut {
				isFound[held.Item.Definition()] = true
			}
		}
	}
	for _, stock := range stocks {
		for _, good := range stock.Goods {
			for _, cost := range good.Costs {
				handed[cost.Item.Definition()] = cost.Item.Identified()
			}
		}
	}
	return worthHandedOver(dealsOf(stocks), func(item string) bool { return isFound[item] }, func(item string) (most float64) {
		for _, stock := range stocks {
			most = max(most, float64(stock.Bid(&items.Stack{Item: handed[item], Count: 1})))
		}
		return most
	})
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
		scene := &story.Scene{CanChooseLook: true, Own: own, Player: "Somebody", Speaker: "Another", Option: one.Option, IsMale: true, HasTrade: true, HasOffers: true,
			Now: time.Unix(1_800_000_000, 0), Keys: keys, Random: random, Outlook: func() []string { return weather.Outlooks[:1] }}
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
