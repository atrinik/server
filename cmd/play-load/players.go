package main

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/game"
	"github.com/coder/websocket"
	"golang.org/x/sync/errgroup"
)

var positionsNumber = uint64((&playv1alpha1.ServerMessage{}).ProtoReflect().Descriptor().Fields().ByName("positions").Number())

// playAll plays until the server ends the first connection.
func playAll(ctx context.Context, settings settings) error {
	group, ctx := errgroup.WithContext(ctx)
	for number := range settings.players {
		group.Go(func() error {
			// Not all at once, and not all in step.
			if !sleep(ctx, time.Duration(number)*2*time.Millisecond) {
				return nil
			}
			return playOne(ctx, settings, number+1)
		})
	}
	return group.Wait()
}

func sleep(ctx context.Context, duration time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(duration):
		return true
	}
}

// playOne logs in and walks, as a browser does.
func playOne(ctx context.Context, settings settings, number int) error {
	socket, _, err := websocket.Dial(ctx, "ws://"+settings.connect+"/v1/play", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {origin}}})
	if err != nil {
		return err
	}
	defer func() { _ = socket.CloseNow() }()
	socket.SetReadLimit(play.MaximumServerMessageBytes)
	group, ctx := errgroup.WithContext(ctx)
	features := []playv1alpha1.Feature{playv1alpha1.Feature_FEATURE_WORLD, playv1alpha1.Feature_FEATURE_WALKING, playv1alpha1.Feature_FEATURE_CHARACTERS}
	if settings.items || settings.fights || settings.talks || settings.gear || settings.rests {
		features = append(features, playv1alpha1.Feature_FEATURE_ITEMS, playv1alpha1.Feature_FEATURE_SPEED)
	}
	if settings.fights || settings.rests {
		features = append(features, playv1alpha1.Feature_FEATURE_FIGHTING)
	}
	if settings.rests {
		features = append(features, playv1alpha1.Feature_FEATURE_RESTING)
	}
	if settings.talks {
		features = append(features, playv1alpha1.Feature_FEATURE_TALKING)
	}
	if settings.trades {
		features = append(features, playv1alpha1.Feature_FEATURE_TRADE)
	}
	if settings.dyes {
		features = append(features, playv1alpha1.Feature_FEATURE_DYES)
	}
	if settings.weather {
		features = append(features, playv1alpha1.Feature_FEATURE_WEATHER)
	}
	if settings.gear {
		features = append(features, playv1alpha1.Feature_FEATURE_FIGURES)
	}
	if settings.looks {
		features = append(features, playv1alpha1.Feature_FEATURE_CHOICES)
	}
	hands := &hands{offers: make(map[uint32]*playv1alpha1.Offer), prices: make(map[uint32]uint64), isFighting: settings.fights, isDressing: settings.dress, isDyeing: settings.dyes, pots: make(map[uint32]*playv1alpha1.Item), isResting: settings.rests, worn: make(map[uint32]*playv1alpha1.Item), isShooting: settings.shots, casts: number%2 == 0, isTalking: settings.talksTo(number), people: make(map[uint32]bool), foes: make(map[uint32]*playv1alpha1.Position), random: rand.New(rand.NewPCG(4, uint64(number))), carried: make(map[uint32]bool), lying: make(map[uint32]bool), inside: make(map[uint32]bool)}
	group.Go(func() error {
		if err := send(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Hello{Hello: &playv1alpha1.ClientHello{
			Features: features}}}); err != nil {
			return err
		}
		hasArrived := false
		for {
			_, data, err := socket.Read(ctx)
			if err != nil {
				return err
			}
			if isPositions(data) {
				continue
			}
			message, err := play.DecodeServer(data)
			if err != nil {
				return err
			}
			hands.hear(message)
			switch kind := message.GetMessage().(type) {
			case *playv1alpha1.ServerMessage_Characters:
				err = send(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Enter{Enter: &playv1alpha1.Enter{Request: 1, Character: 1}}})
			case *playv1alpha1.ServerMessage_Hello:
				err = send(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Login{
					Login: &playv1alpha1.Login{Name: fmt.Sprint(number), Password: "any"}}})
			case *playv1alpha1.ServerMessage_LoggedIn:
				err = send(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_TokenReceived{TokenReceived: &playv1alpha1.TokenReceived{}}})
			case *playv1alpha1.ServerMessage_AliveCheck:
				err = send(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Alive{Alive: &playv1alpha1.Alive{Number: kind.AliveCheck.GetNumber()}}})
			case *playv1alpha1.ServerMessage_Arrived:
				if !hasArrived {
					hasArrived = true
					group.Go(func() error { return walk(ctx, socket, settings, number) })
					if settings.items || settings.fights || hands.isTalking || settings.dress || settings.dyes || settings.rests {
						group.Go(func() error { return takeAndDrop(ctx, socket, hands) })
					}
				}
			case *playv1alpha1.ServerMessage_Goodbye:
				err = fmt.Errorf("the server said goodbye: %s", kind.Goodbye.GetReason())
			case *playv1alpha1.ServerMessage_LoginRefused:
				err = fmt.Errorf("refused: %s", kind.LoginRefused.GetReason())
			}
			if err != nil {
				return err
			}
		}
	})
	return group.Wait()
}

// walk makes a step 20 times a second, and sends the last five each time.
func walk(ctx context.Context, socket *websocket.Conn, settings settings, number int) error {
	random := rand.New(rand.NewPCG(3, uint64(number)))
	walker := walker{crowd: settings.crowd || settings.fights || settings.talksTo(number), still: settings.rests}
	ticker := time.NewTicker(game.TickTime)
	defer ticker.Stop()
	var steps []*playv1alpha1.Step
	for last := uint32(1); ; last++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		way := walker.next(random)
		if steps = append(steps, &playv1alpha1.Step{X: int32(way.X), Y: int32(way.Y)}); len(steps) > 5 {
			steps = steps[1:]
		}
		if err := send(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Steps{Steps: &playv1alpha1.Steps{Last: last, Steps: steps}}}); err != nil {
			return err
		}
	}
}

func send(ctx context.Context, socket *websocket.Conn, message *playv1alpha1.ClientMessage) error {
	data, err := play.EncodeClient(message, play.MinimumClientMessageBytes)
	if err != nil {
		return err
	}
	return socket.Write(ctx, websocket.MessageBinary, data)
}

// hands takes and drops things, also out of open heaps and chests, or attacks,
// or talks. It knows what is carried, what lies about and what is inside.
type hands struct {
	mu             sync.Mutex
	random         *rand.Rand
	carried, lying map[uint32]bool
	inside         map[uint32]bool
	self           *playv1alpha1.Position // on arrival
	isWaiting      bool
	isFighting     bool
	isDressing     bool
	isDyeing       bool
	pots           map[uint32]*playv1alpha1.Item
	isResting      bool
	worn           map[uint32]*playv1alpha1.Item // what can be, by its number
	isShooting     bool
	casts          bool // spells instead of arrows
	spell          uint32
	foes           map[uint32]*playv1alpha1.Position // creatures in sight that can be attacked
	attacks        bool
	isTalking      bool
	people         map[uint32]bool // who can talk and was near on arrival
	speech         *playv1alpha1.Speech
	trader         uint32 // whose window is open
	offers         map[uint32]*playv1alpha1.Offer
	prices         map[uint32]uint64 // to sell, by item
	request        uint32
}

func (hands *hands) hear(message *playv1alpha1.ServerMessage) {
	hands.mu.Lock()
	defer hands.mu.Unlock()
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ServerMessage_Arrived:
		hands.self = kind.Arrived.GetSelf().GetPosition()
		clear(hands.lying)
		clear(hands.foes)
		hands.attacks = false
		clear(hands.inside)
		clear(hands.people)
		hands.speech, hands.trader = nil, 0
	case *playv1alpha1.ServerMessage_TradeEnded:
		hands.trader = 0
	case *playv1alpha1.ServerMessage_Trade:
		hands.browse(kind.Trade)
	case *playv1alpha1.ServerMessage_Speech:
		hands.speech = kind.Speech
	case *playv1alpha1.ServerMessage_TalkEnded:
		hands.speech = nil
	case *playv1alpha1.ServerMessage_Inventory:
		for _, item := range kind.Inventory.GetItems() {
			hands.carried[item.GetId()] = true
			if item.GetFits() != 0 {
				hands.worn[item.GetId()] = item
			}
			if item.GetDye() != nil {
				hands.pots[item.GetId()] = item
			}
		}
		for _, id := range kind.Inventory.GetGone() {
			delete(hands.carried, id)
			delete(hands.prices, id)
			delete(hands.worn, id)
		}
	case *playv1alpha1.ServerMessage_Contents:
		if kind.Contents.GetIsStart() {
			clear(hands.inside)
		}
		for _, item := range kind.Contents.GetItems() {
			hands.inside[item.GetId()] = true
		}
		for _, id := range kind.Contents.GetGone() {
			delete(hands.inside, id)
		}
	case *playv1alpha1.ServerMessage_Closed:
		clear(hands.inside)
	case *playv1alpha1.ServerMessage_Sight:
		for _, thing := range kind.Sight.GetThings() {
			if thing.GetCanBeAttacked() {
				hands.foes[thing.GetId()] = thing.GetPosition()
			}
			// The others are out of reach, at least for a crowd.
			const near = 3 * 1024
			x, y := thing.GetPosition().GetX()-hands.self.GetX(), thing.GetPosition().GetY()-hands.self.GetY()
			if thing.GetKind() == playv1alpha1.Thing_KIND_ITEM && max(x, -x, y, -y) < near {
				hands.lying[thing.GetId()] = true
			}
			if thing.GetCanTalk() && max(x, -x, y, -y) < near {
				hands.people[thing.GetId()] = true
			}
		}
		for _, id := range kind.Sight.GetGone() {
			delete(hands.lying, id)
			delete(hands.foes, id)
			delete(hands.people, id)
		}
	case *playv1alpha1.ServerMessage_Own:
		for _, spell := range kind.Own.GetSpells() {
			hands.spell = spell.GetId()
		}
	case *playv1alpha1.ServerMessage_Targeted:
		hands.attacks = kind.Targeted.GetAttacks() && kind.Targeted.GetThing() != 0
	case *playv1alpha1.ServerMessage_Done, *playv1alpha1.ServerMessage_Dyed:
		hands.isWaiting = false
	case *playv1alpha1.ServerMessage_Refused:
		hands.isWaiting = false
	}
}

func (hands *hands) browse(trade *playv1alpha1.Trade) {
	if trade.GetIsStart() {
		clear(hands.offers)
		clear(hands.prices)
	}
	hands.trader = trade.GetThing()
	for _, offer := range trade.GetOffers() {
		if offer.GetItem() != nil {
			hands.offers[offer.GetId()] = offer
		}
	}
	for _, id := range trade.GetOffersGone() {
		delete(hands.offers, id)
	}
	for _, id := range trade.GetPricesGone() {
		delete(hands.prices, id)
	}
	for _, price := range trade.GetPrices() {
		if price.GetOffer() == 0 {
			hands.prices[price.GetItem()] = price.GetPrice()
		}
	}
}

// trade buys or sells something, or returns nil. Now and then it does nothing,
// and another talk begins.
func (hands *hands) trade(request uint32) *playv1alpha1.ClientMessage {
	if hands.trader == 0 || hands.random.IntN(8) == 0 {
		return nil
	}
	if sold := slices.Sorted(maps.Keys(hands.prices)); len(sold) > 0 && hands.random.IntN(2) == 0 {
		item := sold[hands.random.IntN(len(sold))]
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Sell{Sell: &playv1alpha1.Sell{Request: request, Thing: hands.trader, Item: item, Price: hands.prices[item]}}}
	}
	if len(hands.offers) == 0 {
		return nil
	}
	offers := slices.Sorted(maps.Keys(hands.offers))
	offer := hands.offers[offers[hands.random.IntN(len(offers))]]
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Accept{Accept: &playv1alpha1.Accept{Request: request, Offer: offer.GetId(), Count: 1 + hands.random.Uint32N(3), Price: offer.GetPrice()}}}
}

// dye dyes something that is worn. Some of it takes only one of the two kinds of
// pots, or has fewer colours, and then the server refuses it.
func (hands *hands) dye(request uint32) *playv1alpha1.ClientMessage {
	worn, pots := slices.Sorted(maps.Keys(hands.worn)), slices.Sorted(maps.Keys(hands.pots))
	if len(worn) == 0 || len(pots) == 0 {
		hands.isWaiting = false
		return nil
	}
	item := worn[hands.random.IntN(len(worn))]
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Dye{Dye: &playv1alpha1.Dye{Request: request, Pot: pots[hands.random.IntN(len(pots))],
		Item: item, Number: 1 + hands.random.Uint32N(2), Count: hands.worn[item].GetCount()}}}
}

// next returns what to do now, or nil.
func (hands *hands) next() *playv1alpha1.ClientMessage {
	hands.mu.Lock()
	defer hands.mu.Unlock()
	pick := func(all map[uint32]bool) uint32 {
		if len(all) == 0 {
			return 0
		}
		return slices.Sorted(maps.Keys(all))[hands.random.IntN(len(all))]
	}
	if hands.isWaiting {
		return nil
	}
	if hands.isFighting && (hands.attacks && !hands.isShooting || len(hands.foes) == 0) || hands.isTalking && len(hands.people) == 0 {
		return nil
	}
	hands.isWaiting = true
	hands.request++
	request := hands.request + 1 // 1 was for entering.
	if hands.isResting {
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Sit{Sit: &playv1alpha1.Sit{Request: request, Down: request%2 == 0}}}
	}
	if hands.isDyeing {
		return hands.dye(request)
	}
	if hands.isDressing {
		all := slices.Sorted(maps.Keys(hands.worn))
		if len(all) == 0 {
			hands.isWaiting = false
			return nil
		}
		// Any of them, but what is off mostly goes on again, so that few are.
		item := hands.worn[all[hands.random.IntN(len(all))]]
		off := slices.DeleteFunc(slices.Clone(all), func(id uint32) bool { return hands.worn[id].GetWorn() != 0 })
		if len(off) > 0 && hands.random.IntN(3) != 0 {
			item = hands.worn[off[hands.random.IntN(len(off))]]
		}
		if item.GetWorn() != 0 {
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_TakeOff{TakeOff: &playv1alpha1.TakeOff{Request: request, Item: item.GetId()}}}
		}
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Wear{Wear: &playv1alpha1.Wear{Request: request, Item: item.GetId()}}} // The server finds the slot.
	}
	if hands.isShooting && hands.casts {
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Cast{Cast: &playv1alpha1.Cast{Request: request, Spell: hands.spell, At: &playv1alpha1.Cast_Thing{Thing: hands.nearest()}}}}
	}
	if hands.isShooting {
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Shoot{Shoot: &playv1alpha1.Shoot{Request: request, At: &playv1alpha1.Shoot_Thing{Thing: hands.nearest()}}}}
	}
	if hands.isFighting {
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Target{Target: &playv1alpha1.Target{Request: request, Thing: hands.nearest(), Attack: true}}}
	}
	if hands.isTalking {
		if message := hands.trade(request); message != nil {
			return message
		}
		// Now and then another talk begins in the middle of one.
		if speech := hands.speech; speech != nil && len(speech.GetAnswers()) > 0 && hands.random.IntN(8) != 0 {
			answer := speech.GetAnswers()[hands.random.IntN(len(speech.GetAnswers()))].GetNumber()
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Answer{Answer: &playv1alpha1.Answer{Request: request, Speech: speech.GetNumber(), What: &playv1alpha1.Answer_Answer{Answer: answer}}}}
		}
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Talk{Talk: &playv1alpha1.Talk{Request: request, Thing: pick(hands.people)}}}
	}
	if item := pick(hands.carried); item != 0 && hands.random.IntN(2) == 0 {
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Drop{Drop: &playv1alpha1.Drop{Request: request, Item: item}}}
	}
	// Equal things lie in one stack, which is too heavy for one.
	count := 1 + hands.random.Uint32N(3)
	if item := pick(hands.inside); item != 0 {
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Take{Take: &playv1alpha1.Take{Request: request, What: &playv1alpha1.Take_Item{Item: item}, Count: count}}}
	}
	// One that is not there is refused.
	thing := cmp.Or(pick(hands.lying), 1)
	if hands.random.IntN(2) == 0 {
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Take{Take: &playv1alpha1.Take{Request: request, What: &playv1alpha1.Take_Thing{Thing: thing}, Count: count}}}
	}
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Open{Open: &playv1alpha1.Open{Request: request, Thing: thing}}}
}

// nearest returns the foe that is nearest to where the player has arrived. It is
// a guess, as the simulated players do not read positions.
func (hands *hands) nearest() uint32 {
	found, shortest := uint32(0), int64(0)
	for id, at := range hands.foes {
		x, y := int64(at.GetX()-hands.self.GetX()), int64(at.GetY()-hands.self.GetY())
		if away := x*x + y*y; found == 0 || away < shortest || away == shortest && id < found {
			found, shortest = id, away
		}
	}
	return found
}

func takeAndDrop(ctx context.Context, socket *websocket.Conn, hands *hands) error {
	for sleep(ctx, 500*time.Millisecond) {
		if message := hands.next(); message != nil {
			if err := send(ctx, socket, message); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}
