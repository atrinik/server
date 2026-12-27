package playserver

import (
	"net"
	"slices"
	"testing"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"
)

const featureChoices = playv1alpha1.Feature_FEATURE_CHOICES

var choiceFeatures = append(slices.Clone(tradeFeatures), featureFigures, featureChoices)

func startChoices(t *testing.T, way, pack string) *harness {
	t.Helper()
	places, err := world.Load(t.Context(), "../world/testdata/"+pack+".twpack")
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

func (harness *harness) knowing(name string, features []playv1alpha1.Feature) (*browser, *playv1alpha1.Characters) {
	harness.Helper()
	player := harness.connect()
	player.send(hello(features...))
	if told := player.next().GetHello().GetFeatures(); !slices.Equal(told, features) {
		harness.Fatal(told)
	}
	player.login(name)
	return player, player.characters(0)
}

func makeWith(request uint32, name string, look uint32, choices ...uint32) *playv1alpha1.ClientMessage {
	message := makeCharacter(request, name, look)
	message.GetMakeCharacter().Choices = choices
	return message
}

func TestChoices(t *testing.T) { bothWays(t, testChoices) }

func testChoices(t *testing.T, way string) {
	harness := startChoices(t, way, "choices")
	player, list := harness.knowing("one", choiceFeatures)
	// The first look is a dwarf, the second one human.
	if offers := list.GetOffers(); len(offers) != 1 || offers[0].GetPeople() != 1 || len(offers[0].GetOptions()) != 4 || list.GetLooks()[0].GetPeople() != 3 || list.GetLooks()[1].GetPeople() != 1 {
		t.Fatal(list)
	}
	const refused = playv1alpha1.Refused_REASON_LOOK_NOT_OFFERED
	for index, wish := range []*playv1alpha1.ClientMessage{makeWith(1, "Mira", 2, 3, 3), makeWith(2, "Mira", 1, 3, 7), makeWith(3, "Mira", 2, 3, 7, 91, 1), makeWith(4, "Mira", 2, 3, 1<<24)} {
		player.send(wish)
		player.refusedRequest(uint32(index+1), refused)
	}
	player.send(makeWith(5, "Mira", 2, 1, 2, 3, 7, 90, 1<<24|0xff))
	want := []uint32{1, 2, 3, 7, 90, 1<<24 | 0xff}
	made := player.characters(5).GetCharacters()[0]
	if look := made.GetLook(); !slices.Equal(look.GetChoices(), want) || look.GetPeople() != 1 || look.GetGender() != playv1alpha1.Look_GENDER_MALE || made.GetPlace() != "Test Town" {
		t.Fatal(made)
	}
	if count := harness.metric(`atrinik_looks_total{what="chosen"}`); count != 1 {
		t.Error("counted", count)
	}
	if count := harness.metric(`atrinik_requests_refused_total{reason="look-not-offered"}`); count != 4 {
		t.Error("counted", count, "refused ones")
	}
	// One without choices looks as ever.
	player.send(makeWith(6, "Theo", 1))
	if look := player.characters(6).GetCharacters()[1].GetLook(); look.GetPeople() != 3 || look.GetChoices() != nil {
		t.Fatal(look)
	}
	harness.fake.mu.Lock()
	self := *harness.fake.states[session.Character(1)].Self
	self.Money = 100
	self.At = character.Place{Plane: "overworld", X: 38<<10 + 512, Y: 1649<<10 + 512}
	harness.fake.states[session.Character(1)] = character.State{Self: &self, Items: &character.Items{}}
	harness.fake.mu.Unlock()
	player.send(enter(7, 1))
	own, barber := uint32(0), uint32(0)
	player.until("the barber", func(message *playv1alpha1.ServerMessage) bool {
		for _, thing := range message.GetSight().GetThings() {
			switch {
			case thing.GetKind() == playv1alpha1.Thing_KIND_PLAYER:
				if own = thing.GetId(); !slices.Equal(thing.GetFigure().GetChoices(), want) || thing.GetFigure().GetPeople() != 1 {
					t.Fatal(thing)
				}
			case thing.GetName() == "barber":
				barber = thing.GetId()
			}
		}
		return own != 0 && barber != 0
	})
	player.send(talk(8, barber))
	window := player.until("the window", func(message *playv1alpha1.ServerMessage) bool { return message.GetTrade() != nil }).GetTrade()
	player.done(8)
	offer := window.GetOffers()[0]
	if service := offer.GetService(); service.GetKind() != playv1alpha1.Service_KIND_LOOK || service.GetForItem() || service.GetOffers().GetPeople() != 1 || len(service.GetOffers().GetOptions()) != 4 || offer.GetPrice() != 50_000 || len(window.GetOffers()) != 2 {
		t.Fatal(window)
	}
	accept := func(request uint32, offer *playv1alpha1.Offer, choices ...uint32) {
		player.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Accept{Accept: &playv1alpha1.Accept{Request: request, Offer: offer.GetId(), Count: 1, Price: offer.GetPrice(), Choices: choices}}})
	}
	accept(9, offer)
	player.turnedDown(9, playv1alpha1.Refused_REASON_SAME_LOOK)
	accept(10, offer, 3, 3)
	player.turnedDown(10, refused)
	accept(11, window.GetOffers()[1], 3, 1)
	player.turnedDown(11, playv1alpha1.Refused_REASON_GONE)
	// The own figure comes before the answer.
	accept(12, offer, 3, 1)
	isNew := false
	player.until("the answer", func(message *playv1alpha1.ServerMessage) bool {
		for _, one := range message.GetSight().GetFigures() {
			isNew = isNew || one.GetId() == own && slices.Equal(one.GetFigure().GetChoices(), []uint32{1, 2, 3, 1, 90, 1<<24 | 0xff})
		}
		return message.GetDone().GetRequest() == 12
	})
	if !isNew {
		t.Error("the answer came before the look")
	}
	// Others see it, and older pages do not.
	for name, features := range map[string][]playv1alpha1.Feature{"two": choiceFeatures, "three": append(slices.Clone(tradeFeatures), featureFigures)} {
		other, list := harness.knowing(name, features)
		knows := slices.Contains(features, featureChoices)
		if (len(list.GetOffers()) == 1) != knows || (list.GetLooks()[1].GetPeople() == 1) != knows {
			t.Error(name, list)
		}
		// What an older page sends is ignored.
		other.send(makeWith(1, "Hero "+name, 2, 2, 1))
		look := other.characters(1).GetCharacters()[0].GetLook()
		if (look.GetChoices() != nil) != knows || (look.GetPeople() != 0) != knows {
			t.Error(name, look)
		}
		if !knows {
			harness.fake.mu.Lock()
			harness.fake.states[session.Character(len(harness.fake.all))] = character.State{Self: &self, Items: &character.Items{}}
			harness.fake.mu.Unlock()
		}
		other.send(enter(2, 1))
		mira, barber, isNow := uint32(0), uint32(0), false
		other.until("Mira as she is now", func(message *playv1alpha1.ServerMessage) bool {
			var figures []*playv1alpha1.Figure
			for _, thing := range message.GetSight().GetThings() {
				if thing.GetName() == "barber" {
					barber = thing.GetId()
				}
				if thing.GetName() == "Mira" {
					mira, figures = thing.GetId(), append(figures, thing.GetFigure())
				}
			}
			for _, one := range message.GetSight().GetFigures() {
				if one.GetId() == mira {
					figures = append(figures, one.GetFigure())
				}
			}
			for _, figure := range figures {
				if (figure.GetPeople() == 1) != knows || (figure.GetChoices() != nil) != knows {
					t.Error(name, figure)
				}
				// The look from before can still show for a second.
				isNow = !knows || slices.Equal(figure.GetChoices(), []uint32{1, 2, 3, 1, 90, 1<<24 | 0xff})
			}
			return isNow && barber != 0
		})
		if knows {
			continue
		}
		// Its window has no service, and choices for anything else do not matter.
		other.send(talk(3, barber))
		window := other.until("the window", func(message *playv1alpha1.ServerMessage) bool { return message.GetTrade() != nil }).GetTrade()
		other.done(3)
		if len(window.GetOffers()) != 1 || window.GetOffers()[0].GetService() != nil {
			t.Error(window)
		}
		apple := window.GetOffers()[0]
		other.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Accept{Accept: &playv1alpha1.Accept{Request: 4, Offer: apple.GetId(), Count: 1, Price: apple.GetPrice(), Choices: []uint32{3, 7}}}})
		other.done(4)
	}
	// The list is as new as the world.
	player.send(leave(13))
	if look := player.characters(13).GetCharacters()[0].GetLook(); !slices.Equal(look.GetChoices(), []uint32{1, 2, 3, 1, 90, 1<<24 | 0xff}) {
		t.Error(look)
	}
}

// A list that no page may send ends the connection.
func TestBadChoices(t *testing.T) {
	t.Parallel()
	harness := startChoices(t, "", "choices")
	for name, choices := range map[string][]uint32{"half a pair": {3}, "falling": {3, 1, 2, 1}, "twice": {3, 1, 3, 1}, "option 0": {0, 1}, "too high": {3, 1 << 25}, "too many": func() (many []uint32) {
		for option := range uint32(65) {
			many = append(many, option+1, 1)
		}
		return many
	}()} {
		t.Run(name, func(t *testing.T) {
			player, _ := harness.knowing("one", choiceFeatures)
			data, err := proto.Marshal(makeWith(1, "Mira", 2, choices...))
			if err != nil {
				t.Fatal(err)
			}
			if err := player.sendBytes(websocket.MessageBinary, data); err != nil {
				t.Fatal(err)
			}
			player.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
		})
	}
}

func TestChoicesNeedAList(t *testing.T) {
	t.Parallel()
	for pack, features := range map[string][]playv1alpha1.Feature{
		"dyes":    choiceFeatures,
		"choices": append(slices.Clone(tradeFeatures), featureChoices), // without figures
	} {
		player := startChoices(t, "", pack).connect()
		player.send(hello(features...))
		if told := player.next().GetHello().GetFeatures(); slices.Contains(told, featureChoices) {
			t.Error(pack, told)
		}
	}
}

// Every reason for which something can be refused has its counter.
func TestEveryRefusalIsCounted(t *testing.T) {
	t.Parallel()
	metrics := start(t, nil).server.options.Metrics
	for number := range playv1alpha1.Refused_Reason_name {
		label := refusalLabel(playv1alpha1.Refused_Reason(number))
		if err := metrics.AddCounter("atrinik_requests_refused_total", 1, map[string]string{"reason": label}); err != nil {
			t.Error(label, err)
		}
	}
}
