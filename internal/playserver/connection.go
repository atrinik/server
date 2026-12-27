package playserver

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/accounts"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/limit"
	"github.com/atrinik/server/internal/session"
)

// knownFeatures are what this server can do beyond what every browser knows.
var knownFeatures = []playv1alpha1.Feature{playv1alpha1.Feature_FEATURE_WORLD, playv1alpha1.Feature_FEATURE_WALKING, playv1alpha1.Feature_FEATURE_CORRECTIONS, playv1alpha1.Feature_FEATURE_CHARACTERS,
	playv1alpha1.Feature_FEATURE_ITEMS, playv1alpha1.Feature_FEATURE_SPEED, playv1alpha1.Feature_FEATURE_FIGHTING, playv1alpha1.Feature_FEATURE_TALKING,
	playv1alpha1.Feature_FEATURE_TRADE, playv1alpha1.Feature_FEATURE_FIGURES, playv1alpha1.Feature_FEATURE_RESTING, playv1alpha1.Feature_FEATURE_DYES,
	playv1alpha1.Feature_FEATURE_WEATHER, playv1alpha1.Feature_FEATURE_CHOICES}

// requiredFeatures are those without which a page cannot play here.
var requiredFeatures = []playv1alpha1.Feature{playv1alpha1.Feature_FEATURE_WORLD, playv1alpha1.Feature_FEATURE_CHARACTERS}

// ending is why a connection ends. With a goodbye the browser is told.
type ending struct {
	reason  string // the label in the metrics
	goodbye playv1alpha1.Goodbye_Reason
}

var (
	endBroken       = &ending{reason: "broken"}
	endUnsure       = &ending{reason: "broken"} // Unless the browser has closed the connection.
	endClosed       = &ending{reason: "closed"}
	endSilence      = &ending{reason: "silence"}
	endSlow         = &ending{reason: "slow"}
	endTakenOver    = &ending{"taken-over", playv1alpha1.Goodbye_REASON_TAKEN_OVER}
	endShuttingDown = &ending{"shutting-down", playv1alpha1.Goodbye_REASON_SHUTTING_DOWN}
	endServerFull   = &ending{"server-full", playv1alpha1.Goodbye_REASON_SERVER_FULL}
	endLoginTimeout = &ending{"login-timeout", playv1alpha1.Goodbye_REASON_LOGIN_TIMEOUT}
	endBadMessage   = &ending{"bad-message", playv1alpha1.Goodbye_REASON_BAD_MESSAGE}
	endOldPage      = &ending{"feature-missing", playv1alpha1.Goodbye_REASON_FEATURE_MISSING}
	endInternal     = &ending{reason: "internal-error"}
	endTooMany      = &ending{"too-many-messages", playv1alpha1.Goodbye_REASON_TOO_MANY_MESSAGES}
)

// incoming is one message that was read, or why reading has ended.
type incoming struct {
	message *playv1alpha1.ClientMessage
	end     *ending
}

// Steps are a flood if so many come at once as this many times the limit in
// this many seconds. That amount fills up again at the same pace.
const (
	floodTimes   = 5
	floodSeconds = 10
)

// busyTime is when to try again while too many passwords are being checked.
const busyTime = 5 * time.Second

var errFlood = errors.New("too much arrived")

// connection is one browser. Its own goroutine decides everything; others only
// read, each one message ahead, so that nothing piles up.
type connection struct {
	server *Server
	source netip.Prefix
	way    way

	// ctx cuts the line at once. The libraries' own ways to close can wait for
	// the browser, and one of them without an end.
	ctx    context.Context
	cancel context.CancelFunc
	// keepLine leaves the line to the HTTP server when ctx ends.
	keepLine func() bool
	// open ends when nothing more can be read.
	open     context.Context
	readEnds context.CancelFunc
	// closed ends when it is known that the browser has closed the connection.
	closed context.Context
	isGone context.CancelFunc

	messages chan incoming
	done     chan struct{} // closed when nobody takes messages any more
	limit    atomic.Int64  // bytes in a message
	heard    atomic.Int64  // when, since started
	started  time.Time
	flooded  atomic.Bool
	closing  atomic.Bool

	// Several goroutines read: one for each lane, and while a WebSocket closes
	// also the one that closes it.
	rateMu sync.Mutex
	rate   limit.Bucket
	// Steps beyond stepRate are left out. Those beyond stepFlood end the
	// connection.
	stepRate, stepFlood limit.Bucket

	heardEnd      bool // the reader has said why it ended, which it does once
	greeted       bool
	seat          *session.Seat
	tokenReceived bool
	visit         *game.Visit            // what the player sees
	isThere       bool                   // the browser was told that this visit has begun
	corrects      bool                   // the browser reports corrections
	hasItems      bool                   // the browser knows about items
	missing       []playv1alpha1.Feature // what the page would have to know to play here
	knowsSpeed    bool                   // the browser knows that the speed can change
	seesFights    bool                   // the browser can show a fight
	seesTalks     bool                   // the browser can show talks and the journal
	seesTrade     bool                   // the browser can show the trade window
	seesFigures   bool                   // the browser can show what others wear
	seesDyes      bool                   // the browser can dye items
	seesChoices   bool                   // the browser can show what players choose for their looks
	seesResting   bool                   // the browser can show who sits
	seesWeather   bool                   // the browser can show the time of the game and the weather
	// waitingRequests counts the requests about items without an answer. The
	// player wants to leave after beforeLeaving more answers, if leaving is set.
	waitingRequests int
	leaving         *playv1alpha1.Leave
	beforeLeaving   int
	// entering is another character that the player wants to enter with. departure
	// ends the time for which it, or leaving, has to wait after a fight.
	entering    *playv1alpha1.Enter
	departure   *time.Timer
	toldFailing bool // the browser believes that saving fails
	known       knowledge
	list        []session.Character // by number, from 1
	reported    time.Time           // the last report that counted, or the arrival
	waiting     bool                // counted as not yet logged in
}

// newConnection counts what arrives on a line and cuts it at the end. Spare is
// how many bytes the line itself may need in a second, beside the messages. If
// there are any, what arrives is counted for a second at a time.
func newConnection(server *Server, source netip.Prefix, line *arrivals, spare int, cut func()) *connection {
	limits := server.options.Limits
	connection := &connection{
		server: server, source: source, started: time.Now(),
		messages: make(chan incoming), done: make(chan struct{}),
		rate:      limit.Bucket{Burst: float64(limits.MessageBurst), PerSecond: float64(limits.MessagesPerSecond)},
		stepRate:  limit.Bucket{Burst: float64(limits.StepBurst), PerSecond: float64(limits.StepsPerSecond)},
		stepFlood: limit.Bucket{Burst: float64(floodSeconds * floodTimes * limits.StepsPerSecond), PerSecond: float64(floodTimes * limits.StepsPerSecond)},
	}
	connection.ctx, connection.cancel = context.WithCancel(server.base)
	connection.open, connection.readEnds = context.WithCancel(connection.ctx)
	connection.closed, connection.isGone = context.WithCancel(context.Background())
	connection.keepLine = context.AfterFunc(connection.ctx, cut)

	// A message in many or empty parts counts once, so bytes are limited too:
	// to what the allowed messages need at their largest. Reads never overlap.
	largest := float64(limits.MessageBytes + frameBytes + recordBytes)
	bytes := limit.Bucket{Burst: float64(limits.MessageBurst) * largest, PerSecond: float64(limits.MessagesPerSecond) * largest}
	if spare > 0 {
		bytes.PerSecond += float64(spare)
		bytes.Burst += bytes.PerSecond
	}
	late := 0
	received := func(count int) error {
		if connection.closing.Load() {
			// What was on its way is let in, so that the goodbye arrives.
			if late += count; late > lateBytes {
				return errFlood
			}
			return nil
		}
		if _, ok := bytes.TakeMany(float64(count), time.Now()); ok {
			return nil
		}
		if !connection.flooded.Swap(true) {
			server.limited("bytes")
		}
		return errFlood
	}
	line.received.Store(&received)
	connection.limit.Store(play.MinimumClientMessageBytes)
	return connection
}

func (connection *connection) serve() {
	defer connection.cancel()
	server := connection.server
	finish := sync.OnceFunc(func() {
		close(connection.done)
		if connection.visit != nil {
			server.options.Game.Leave(connection.visit)
		}
		if connection.seat != nil {
			connection.seat.Leave()
		}
	})
	defer finish()

	end := connection.admit()
	if end == nil {
		defer server.connections.Leave(connection.source)
		defer connection.stopWaiting()
		server.count("atrinik_connections_total", 1, "result", "accepted")
		for _, lane := range connection.way.lanes() {
			go connection.read(lane)
		}
		end = connection.run()
		if end == endUnsure && !connection.heardEnd {
			end = connection.readEnd()
		}
		if (end == endBroken || end == endUnsure) && connection.flooded.Load() {
			end = endTooMany // The flood ended the line while something was being sent.
		}
	} else {
		server.count("atrinik_connections_total", 1, "result", "rejected")
	}
	finish() // Before what can take a while: a player who comes back must not wait, nor lose the character again.
	if end == endUnsure && connection.isClosed() {
		end = endClosed
	}
	server.count("atrinik_connections_ended_total", 1, "way", connection.way.name(), "reason", end.reason)
	if end.goodbye != 0 && connection.send(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Goodbye{
		Goodbye: &playv1alpha1.Goodbye{Reason: end.goodbye, MissingFeatures: connection.missing}}}) == nil {
		// Closing in order lets the goodbye arrive before the end.
		connection.closing.Store(true)
		giveUp := time.AfterFunc(goodbyeTime, connection.cancel)
		defer giveUp.Stop()
		connection.way.finish(connection.ctx)
	}
}

// readEnd returns why the reading ended, if it has: what was going on then only
// knows that it did.
func (connection *connection) readEnd() *ending {
	giveUp := time.After(time.Second)
	for connection.open.Err() != nil {
		select {
		case message := <-connection.messages:
			if message.end != nil {
				return message.end
			}
		case <-giveUp:
			return endUnsure
		}
	}
	return endUnsure
}

// isClosed says whether the browser has closed the connection. Nobody may know
// yet, because that can arrive after something else that comes of it.
func (connection *connection) isClosed() bool {
	select {
	case <-connection.closed.Done():
	case <-connection.server.stopping:
	case <-time.After(time.Second):
	}
	return connection.closed.Err() != nil
}

func (connection *connection) admit() *ending {
	server := connection.server
	inAll, forSource := server.connections.Enter(connection.source)
	if !inAll {
		server.limited("connections")
		return endServerFull
	}
	if !forSource {
		server.limited("connections-per-address")
		return endServerFull
	}
	if _, forSource := server.waiting.Enter(connection.source); !forSource {
		server.connections.Leave(connection.source)
		server.limited("waiting-per-address")
		return endServerFull
	}
	connection.waiting = true
	return nil
}

func (connection *connection) stopWaiting() {
	if connection.waiting {
		connection.waiting = false
		connection.server.waiting.Leave(connection.source)
	}
}

// read passes on complete, checked messages until one is not.
func (connection *connection) read(lane lane) {
	end := endBroken // If there is a mistake in here.
	defer func() {
		if end == nil {
			return
		}
		connection.readEnds()
		select {
		case connection.messages <- incoming{end: end}:
		case <-connection.done:
		}
	}()
	defer connection.server.contain(connection.way.name())
	for {
		message, err := connection.readOne(lane)
		if errors.Is(err, errOver) {
			end = nil
			return
		}
		if err != nil {
			end = connection.readFailed(err)
			return
		}
		if message == nil {
			continue // Steps beyond the limit.
		}
		select {
		case connection.messages <- incoming{message: message}:
		case <-connection.done:
			end = nil
			return
		}
	}
}

// errTooMany and errBad are why the server ends a connection that it can still
// read from.
var (
	errTooMany = errors.New("too many messages")
	errBad     = errors.New("a bad message")
)

// readOne returns neither a message nor an error for what is ignored.
func (connection *connection) readOne(lane lane) (*playv1alpha1.ClientMessage, error) {
	server := connection.server
	data, err := lane.read(connection.ctx, connection.limit.Load)
	if err != nil && !errors.Is(err, play.ErrMalformed) && !errors.Is(err, play.ErrTooLarge) {
		return nil, err
	}
	server.received.bytes.Add(uint64(len(data)))
	var message *playv1alpha1.ClientMessage
	if err == nil {
		message, err = play.DecodeClient(data, int(connection.limit.Load()))
	}
	isUsed, isAllowed := true, false
	isLatest := message != nil && play.IsLatestFromClient(message)
	if isLatest {
		isUsed, isAllowed = connection.allowedSteps()
	} else {
		isAllowed = connection.allowed()
	}
	if !isAllowed {
		return nil, errTooMany
	}
	if err == nil && message.GetMessage() != nil && (isLatest && !lane.latest || !isLatest && !lane.ordered) {
		err = play.ErrInvalid
	}
	if err != nil {
		server.count("atrinik_packets_total", 1, "direction", "in", "result", "rejected")
		if errors.Is(err, play.ErrTooLarge) {
			server.count("atrinik_protocol_rejects_total", 1, "reason", "over-limit")
			server.limited("message-size")
		} else {
			server.count("atrinik_protocol_rejects_total", 1, "reason", "malformed")
		}
		return nil, errBad
	}
	server.received.packets.Add(1)
	server.received.add(receivedKind(message), len(data))
	connection.heard.Store(int64(time.Since(connection.started)))
	if !isUsed {
		return nil, nil
	}
	return message, nil
}

func (connection *connection) readFailed(err error) *ending {
	switch {
	case connection.flooded.Load() || errors.Is(err, errTooMany):
		return endTooMany
	case errors.Is(err, errBad):
		return endBadMessage
	case errors.Is(err, errClosed):
		connection.isGone()
		return endClosed
	case errors.Is(err, errUnsure):
		return endUnsure
	default:
		return endBroken
	}
}

// allowed counts one message.
func (connection *connection) allowed() bool {
	connection.rateMu.Lock()
	defer connection.rateMu.Unlock()
	if _, ok := connection.rate.Take(time.Now()); ok {
		return true
	}
	connection.server.limited("messages")
	return false
}

// allowedSteps counts one message with steps. After a short break many arrive
// together, so those beyond the limit do not end the connection at once.
func (connection *connection) allowedSteps() (isUsed, isAllowed bool) {
	connection.rateMu.Lock()
	defer connection.rateMu.Unlock()
	now := time.Now()
	if _, ok := connection.stepFlood.Take(now); !ok {
		connection.server.limited("messages")
		return false, false
	}
	if _, ok := connection.stepRate.Take(now); !ok {
		connection.server.limited("steps")
		return false, true
	}
	return true, true
}

// control counts a WebSocket ping or pong like a message, because each costs
// work too. Browsers send none by themselves. The library calls it while it
// reads, and only ending the socket stops it from reading on.
func (connection *connection) control() bool {
	if connection.flooded.Load() {
		return false
	}
	if !connection.allowed() {
		connection.flooded.Store(true)
		connection.cancel()
		return false
	}
	return true
}

func (connection *connection) run() *ending {
	server, limits := connection.server, connection.server.options.Limits
	login := time.NewTimer(limits.Login)
	defer login.Stop()
	silence := time.NewTimer(limits.Silence)
	silence.Stop() // Before its hello the browser does not know this limit.
	defer silence.Stop()
	alive := time.NewTicker(limits.AliveEvery)
	defer alive.Stop()
	var number uint32
	for {
		var taken <-chan struct{}
		if connection.seat != nil {
			taken = connection.seat.Taken()
		}
		var departs <-chan time.Time
		if connection.departure != nil {
			departs = connection.departure.C
		}
		var told, changed <-chan struct{}
		if connection.visit != nil {
			told = connection.visit.Wake()
		} else if connection.atList() {
			changed = connection.seat.Changed()
		}
		var end *ending
		select {
		case <-server.stopping:
			return endShuttingDown
		case <-taken:
			return endTakenOver
		case <-told:
			end = connection.tell()
		case <-changed:
			if end = connection.sendList(0); end == nil && connection.entering != nil {
				end = connection.depart() // The other one has left.
			}
		case <-departs:
			end = connection.depart()
		case <-login.C:
			if connection.seat == nil {
				return endLoginTimeout
			}
		case <-silence.C:
			quiet := time.Since(connection.started) - time.Duration(connection.heard.Load())
			if quiet >= limits.Silence {
				return endSilence
			}
			silence.Reset(limits.Silence - quiet)
		case <-alive.C:
			if connection.greeted {
				number++
				end = connection.send(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_AliveCheck{
					AliveCheck: &playv1alpha1.AliveCheck{Number: number}}})
			}
			if end == nil {
				end = connection.tellSaving()
			}
		case next := <-connection.messages:
			if next.end != nil {
				connection.heardEnd = true
				return next.end
			}
			greeted := connection.greeted
			end = connection.handle(next.message)
			if !greeted && connection.greeted {
				login.Reset(limits.Login)
				silence.Reset(limits.Silence)
			}
		}
		if end != nil {
			return end
		}
	}
}

func (connection *connection) handle(message *playv1alpha1.ClientMessage) *ending {
	if hello := message.GetHello(); !connection.greeted {
		if hello == nil {
			return connection.unexpected()
		}
		return connection.greet(hello)
	}
	switch kind := message.GetMessage().(type) {
	case nil: // a kind that this server does not know
	case *playv1alpha1.ClientMessage_Alive: // It was heard; that is all.
	case *playv1alpha1.ClientMessage_Login:
		if connection.seat != nil {
			return connection.unexpected()
		}
		return connection.login(kind.Login)
	case *playv1alpha1.ClientMessage_Resume:
		if connection.seat != nil {
			return connection.unexpected()
		}
		return connection.resume(kind.Resume)
	case *playv1alpha1.ClientMessage_Register:
		if connection.seat != nil {
			return connection.unexpected()
		}
		return connection.register(kind.Register)
	case *playv1alpha1.ClientMessage_TokenReceived:
		if connection.seat == nil || connection.tokenReceived {
			return connection.unexpected()
		}
		connection.tokenReceived = true
		connection.seat.TokenReceived()
	case *playv1alpha1.ClientMessage_MakeCharacter:
		if !connection.atList() || connection.entering != nil {
			return connection.unexpected()
		}
		return connection.makeCharacter(kind.MakeCharacter)
	case *playv1alpha1.ClientMessage_NameCharacter:
		if !connection.atList() || connection.entering != nil {
			return connection.unexpected()
		}
		return connection.nameCharacter(kind.NameCharacter)
	case *playv1alpha1.ClientMessage_Enter:
		if !connection.atList() || connection.entering != nil {
			return connection.unexpected()
		}
		return connection.enterFromList(kind.Enter)
	case *playv1alpha1.ClientMessage_Leave:
		if !connection.isThere {
			return connection.unexpected()
		}
		return connection.askToLeave(kind.Leave)
	case *playv1alpha1.ClientMessage_Stay:
		if connection.seat == nil {
			return connection.unexpected()
		}
		return connection.stay(kind.Stay)
	case *playv1alpha1.ClientMessage_Steps:
		connection.known.lastStep = max(connection.known.lastStep, kind.Steps.GetLast())
		if !connection.isThere {
			return connection.late()
		}
		connection.visit.Steps(kind.Steps.GetLast(), directions(kind.Steps))
	case *playv1alpha1.ClientMessage_UseExit:
		if !connection.isThere {
			return connection.late()
		}
		exit := kind.UseExit
		connection.visit.UseExit(exit.GetArrival(), game.Tile{Level: exit.GetLevel(), X: exit.GetX(), Y: exit.GetY()})
	case *playv1alpha1.ClientMessage_Corrections:
		if !connection.corrects {
			return connection.unexpected()
		}
		if !connection.isThere {
			return connection.late()
		}
		connection.countCorrections(kind.Corrections, time.Now())
	default:
		if request := itemRequest(message); request != nil {
			return connection.ask(request)
		}
		if request := fightRequest(message); request != nil && connection.seesFights {
			return connection.ask(request)
		}
		if request := talkRequest(message); request != nil && connection.seesTalks {
			return connection.ask(request)
		}
		if request := tradeRequest(message); request != nil && connection.seesTrade {
			if !connection.seesChoices {
				request.Choices = nil // The browser did not say that it knows them.
			}
			return connection.ask(request)
		}
		if request := dyeRequest(message); request != nil && connection.seesDyes {
			return connection.ask(request)
		}
		if request := restRequest(message); request != nil && connection.seesResting {
			return connection.ask(request)
		}
		return connection.unexpected()
	}
	return nil
}

// countCorrections believes a browser no more than one report in a while. What
// it says is for people to look at, and decides nothing.
func (connection *connection) countCorrections(report *playv1alpha1.Corrections, now time.Time) {
	server := connection.server
	if now.Sub(connection.reported) < server.reportsEvery {
		server.limited("corrections")
		return
	}
	connection.reported = now
	for index, count := range []uint32{report.GetTiny(), report.GetSmall(), report.GetLarge(), report.GetHuge()} {
		server.corrections[index].Add(uint64(count))
	}
}

// late is for what belongs in the world while the player is not there. It may
// have been on its way when the player left, or be a little too early.
func (connection *connection) late() *ending {
	if connection.known.arrival > 0 || connection.visit != nil {
		return nil
	}
	return connection.unexpected()
}

// unexpected ends a connection that sent a good message at the wrong time.
func (connection *connection) unexpected() *ending {
	connection.server.count("atrinik_protocol_rejects_total", 1, "reason", "unsupported")
	return endBadMessage
}

func (connection *connection) greet(hello *playv1alpha1.ClientHello) *ending {
	limits := connection.server.options.Limits
	connection.greeted = true
	connection.limit.Store(int64(limits.MessageBytes))
	features := play.SharedFeatures(knownFeatures, hello.GetFeatures())
	if missing := slices.DeleteFunc(slices.Clone(requiredFeatures), func(feature playv1alpha1.Feature) bool { return slices.Contains(features, feature) }); len(missing) > 0 {
		connection.missing = missing
		return endOldPage
	}
	if connection.server.options.World.ItemLooks() == nil {
		// Without looks everybody would seem to wear nothing.
		features = slices.DeleteFunc(features, func(feature playv1alpha1.Feature) bool { return feature == playv1alpha1.Feature_FEATURE_FIGURES })
	}
	if !connection.server.options.World.HasChoices() {
		features = slices.DeleteFunc(features, func(feature playv1alpha1.Feature) bool { return feature == playv1alpha1.Feature_FEATURE_CHOICES })
	}
	// Some features need another one, which comes earlier here.
	for _, needs := range [...][2]playv1alpha1.Feature{
		{playv1alpha1.Feature_FEATURE_CORRECTIONS, playv1alpha1.Feature_FEATURE_WALKING},
		{playv1alpha1.Feature_FEATURE_SPEED, playv1alpha1.Feature_FEATURE_WALKING},
		{playv1alpha1.Feature_FEATURE_FIGHTING, playv1alpha1.Feature_FEATURE_ITEMS},
		{playv1alpha1.Feature_FEATURE_TALKING, playv1alpha1.Feature_FEATURE_ITEMS},
		{playv1alpha1.Feature_FEATURE_TRADE, playv1alpha1.Feature_FEATURE_TALKING},
		{playv1alpha1.Feature_FEATURE_FIGURES, playv1alpha1.Feature_FEATURE_ITEMS},
		{playv1alpha1.Feature_FEATURE_RESTING, playv1alpha1.Feature_FEATURE_FIGHTING},
		{playv1alpha1.Feature_FEATURE_DYES, playv1alpha1.Feature_FEATURE_FIGURES},
		{playv1alpha1.Feature_FEATURE_CHOICES, playv1alpha1.Feature_FEATURE_FIGURES},
	} {
		if !slices.Contains(features, needs[1]) {
			features = slices.DeleteFunc(features, func(feature playv1alpha1.Feature) bool { return feature == needs[0] })
		}
	}
	connection.hasItems = slices.Contains(features, playv1alpha1.Feature_FEATURE_ITEMS)
	connection.seesFights = slices.Contains(features, playv1alpha1.Feature_FEATURE_FIGHTING)
	connection.seesTalks = slices.Contains(features, playv1alpha1.Feature_FEATURE_TALKING)
	connection.seesTrade = slices.Contains(features, playv1alpha1.Feature_FEATURE_TRADE)
	connection.seesFigures = slices.Contains(features, playv1alpha1.Feature_FEATURE_FIGURES)
	connection.seesDyes = slices.Contains(features, playv1alpha1.Feature_FEATURE_DYES)
	connection.seesChoices = slices.Contains(features, playv1alpha1.Feature_FEATURE_CHOICES)
	connection.seesResting = slices.Contains(features, playv1alpha1.Feature_FEATURE_RESTING)
	connection.seesWeather = slices.Contains(features, playv1alpha1.Feature_FEATURE_WEATHER)
	connection.knowsSpeed = slices.Contains(features, playv1alpha1.Feature_FEATURE_SPEED)
	connection.corrects = slices.Contains(features, playv1alpha1.Feature_FEATURE_CORRECTIONS)
	return connection.send(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Hello{Hello: &playv1alpha1.ServerHello{
		Features: features,
		Limits: &playv1alpha1.Limits{
			MaxMessageBytes: uint32(limits.MessageBytes),
			LoginSeconds:    uint32(limits.Login / time.Second),
			SilenceSeconds:  uint32(limits.Silence / time.Second),
			ResumeSeconds:   uint32(limits.Resume / time.Second),
		},
	}}})
}

func (connection *connection) login(login *playv1alpha1.Login) *ending {
	server, now := connection.server, time.Now()
	result := func(result string) { server.count("atrinik_logins_total", 1, "kind", "password", "result", result) }

	name := loginName{connection.source, accounts.NameKey(login.GetName())}
	if wait, ok := connection.takeAttempt(name, now); !ok {
		result("over-limit")
		return connection.refuse(playv1alpha1.LoginRefused_REASON_TOO_MANY_ATTEMPTS, wait)
	}
	account, err := server.options.Accounts.Authenticate(connection.open, login.GetName(), login.GetPassword())
	server.observe("password-check", time.Since(now))
	if errors.Is(err, accounts.ErrDenied) {
		result("denied")
		return connection.refuse(playv1alpha1.LoginRefused_REASON_WRONG_NAME_OR_PASSWORD, 0)
	}
	server.failedSources.Return(connection.source)
	server.failedNames.Return(name)
	switch {
	case connection.open.Err() != nil:
		// Nobody is there any more. Taking the account now could take it
		// from the player, who has come back in the meantime.
		return nil // The reason comes from the reader.
	case err == nil:
	case errors.Is(err, accounts.ErrBusy):
		server.limited("password-checks")
		result("over-limit")
		return connection.refuse(playv1alpha1.LoginRefused_REASON_TOO_MANY_ATTEMPTS, busyTime)
	default:
		result("error")
		server.options.Logger.Event(connection.ctx, slog.LevelError, "network", "login.error", "a login could not be checked")
		return connection.refuse(playv1alpha1.LoginRefused_REASON_UNSPECIFIED, 0)
	}
	result("accepted")
	seat, token := server.sessions.Login(account)
	return connection.sit(seat, token)
}

// takeAttempt counts an attempt before the password is checked, so that many at
// the same time cannot pass. The caller gives it back if it did not fail.
func (connection *connection) takeAttempt(name loginName, now time.Time) (time.Duration, bool) {
	server := connection.server
	if wait, ok := server.failedSources.Take(connection.source, now); !ok {
		server.limited("failed-logins-per-address")
		return wait, false
	}
	if wait, ok := server.failedNames.Take(name, now); !ok {
		server.failedSources.Return(connection.source)
		server.limited("failed-logins-per-name")
		return wait, false
	}
	return 0, true
}

func (connection *connection) resume(resume *playv1alpha1.Resume) *ending {
	server := connection.server
	seat, token, err := server.sessions.Resume(session.Token(resume.GetToken()))
	if err != nil {
		server.count("atrinik_logins_total", 1, "kind", "token", "result", "denied")
		return connection.refuse(playv1alpha1.LoginRefused_REASON_TOKEN_ENDED, 0)
	}
	server.count("atrinik_logins_total", 1, "kind", "token", "result", "accepted")
	return connection.sit(seat, token)
}

func (connection *connection) sit(seat *session.Seat, token session.Token) *ending {
	connection.seat = seat
	connection.stopWaiting()
	if end := connection.send(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_LoggedIn{
		LoggedIn: &playv1alpha1.LoggedIn{Token: token[:]}}}); end != nil {
		return end
	}
	if end := connection.tellSaving(); end != nil {
		return end
	}
	return connection.goOn()
}

func (connection *connection) refuse(reason playv1alpha1.LoginRefused_Reason, wait time.Duration) *ending {
	return connection.send(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_LoginRefused{
		LoginRefused: &playv1alpha1.LoginRefused{Reason: reason, RetrySeconds: retrySeconds(wait)}}})
}

// send writes one message. Nothing waits behind it: until it is written, the
// connection handles nothing else.
func (connection *connection) send(message *playv1alpha1.ServerMessage) *ending {
	server := connection.server
	data, err := play.EncodeServer(message)
	if err != nil {
		server.count("atrinik_packets_total", 1, "direction", "out", "result", "rejected")
		server.options.Logger.Event(connection.ctx, slog.LevelError, "network", "message.invalid", "the server made a message it may not send")
		return endInternal
	}
	out := outgoing{data: data, isLatest: play.IsLatestFromServer(message), tick: message.GetPositions().GetTick()}
	if err := connection.way.send(out, server.options.Limits.Write); err != nil {
		if errors.Is(err, errSlow) {
			server.limited("slow-browser")
			return endSlow
		}
		return endUnsure
	}
	server.sent.packets.Add(1)
	server.sent.bytes.Add(uint64(len(data)))
	server.sent.add(sentKind(message), len(data))
	return nil
}

func (server *Server) observe(operation string, duration time.Duration) {
	_ = server.options.Metrics.Observe("atrinik_operation_seconds", duration.Seconds(), map[string]string{"operation": operation})
}
