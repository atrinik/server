package playserver

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/frame"
	"github.com/atrinik/server/internal/game"
	"github.com/coder/websocket"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
	"github.com/quic-go/webtransport-go"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func ended(way, reason string) string {
	return `atrinik_connections_ended_total{reason="` + reason + `",way="` + way + `"}`
}

func encoded(t *testing.T, message *playv1alpha1.ClientMessage) []byte {
	t.Helper()
	data, err := play.EncodeClient(message, play.MinimumClientMessageBytes)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// walkSouth is the way through the door, each message with the last steps.
func walkSouth(last uint32) *playv1alpha1.ClientMessage {
	message := &playv1alpha1.Steps{Last: last}
	for range min(last, 5) {
		message.Steps = append(message.Steps, &playv1alpha1.Step{Y: 127})
	}
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Steps{Steps: message}}
}

// walked waits for the answer to a step, and returns where the player is.
func (browser *browser) walked(step uint32) *playv1alpha1.Position {
	browser.Helper()
	newest := uint32(0)
	for {
		positions := browser.next().GetPositions()
		if positions.GetSelf() == nil || positions.GetTick() < newest {
			continue // Overtaken.
		}
		newest = positions.GetTick()
		if positions.GetSelf().GetLastStep() == step {
			return positions.GetSelf().GetPosition()
		}
		if positions.GetSelf().GetLastStep() > step {
			browser.Fatal("a step that was not made is confirmed:", positions)
		}
	}
}

func TestStepsLostDoubledLateAndOvertaken(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	const steps = 40
	walk := func(name string, disturb bool) *playv1alpha1.Position {
		browser := harness.seeing()
		browser.login(name)
		browser.arrives()
		random := rand.New(rand.NewPCG(1, 2))
		go func() {
			var held [][]byte
			for last := uint32(1); last <= steps; last++ {
				data := encoded(t, walkSouth(last))
				switch chance := random.IntN(10); {
				case !disturb || last > steps-4 || chance < 4:
					_ = browser.sendBytes(websocket.MessageBinary, data)
				case chance < 6: // Lost.
				case chance < 8: // Twice.
					_ = browser.sendBytes(websocket.MessageBinary, data)
					_ = browser.sendBytes(websocket.MessageBinary, data)
				default:
					held = append(held, data)
				}
				if len(held) > 0 && random.IntN(3) == 0 { // Long overtaken.
					_ = browser.sendBytes(websocket.MessageBinary, held[0])
					held = held[1:]
				}
				time.Sleep(game.TickTime)
			}
		}()
		return browser.walked(steps)
	}
	want := walk("one", false)
	harness.over(overTransport)
	if got := walk("two", true); !proto.Equal(got, want) || got.GetY() < 1654*1024 {
		t.Fatal(got, want)
	}
}

func TestPlayOverABadLine(t *testing.T) {
	t.Parallel()
	harness := start(t, nil).over(overTransport)
	harness.relay = newRelay(t, harness.udpAddress, badly)
	browser := harness.seeing()
	token := browser.login("one")
	browser.arrives() // All ordered messages, in their order.
	go func() {
		for last := uint32(1); last <= 60; last++ {
			_ = browser.sendBytes(websocket.MessageBinary, encoded(t, walkSouth(last)))
			time.Sleep(game.TickTime)
		}
	}()
	seen, opened := false, false
	for !seen {
		message := browser.next()
		for _, tile := range message.GetSight().GetTiles() {
			opened = opened || tile.GetDoor() == playv1alpha1.Tile_DOOR_OPEN
		}
		seen = message.GetPositions().GetSelf().GetPosition().GetY() >= 1655*1024
	}
	for !opened { // Sight may be behind the positions.
		for _, tile := range browser.next().GetSight().GetTiles() {
			opened = opened || tile.GetDoor() == playv1alpha1.Tile_DOOR_OPEN
		}
	}

	// Then nothing passes any more, and nobody says so.
	harness.relay.set(lost)
	back := *harness
	back.relay = nil
	back.over(overSocket)
	again := back.greeted()
	again.send(resume(token))
	again.loggedIn()
	harness.waitFor("the lost connection has ended", func() bool { return harness.metric(ended(overTransport, "taken-over")) == 1 })
}

func TestChangeTheWay(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	var before *browser
	var token []byte
	for index, way := range []string{overSocket, overTransport, overSocket, overTransport, overTransport} {
		browser := harness.over(way).seeing()
		if index == 0 {
			token = browser.login("one")
		} else {
			browser.send(resume(token))
			token = browser.loggedIn()
		}
		browser.arrives()
		if before != nil {
			before.goodbye(playv1alpha1.Goodbye_REASON_TAKEN_OVER)
		}
		browser.send(received())
		before = browser
	}
	if present, connected, _ := harness.server.sessions.Count(); present != 1 || connected != 1 {
		t.Fatal(present, connected)
	}
}

func TestLimitsCountBothWays(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.ConnectionsPerAddress, limits.FailedLoginsPerName = 2, 2 })
	socket, transport := harness.greeted(), harness.over(overTransport).greeted()
	for _, browser := range []*browser{socket, transport} {
		browser.send(login("one", "wrong"))
		browser.refused(playv1alpha1.LoginRefused_REASON_WRONG_NAME_OR_PASSWORD)
	}
	for _, browser := range []*browser{socket, transport} {
		browser.send(login("one", testPassword))
		browser.refused(playv1alpha1.LoginRefused_REASON_TOO_MANY_ATTEMPTS)
	}
	for _, way := range []string{overSocket, overTransport} {
		harness.over(way).connect().goodbye(playv1alpha1.Goodbye_REASON_SERVER_FULL)
	}
}

func TestMessagesOnTheWrongLane(t *testing.T) {
	t.Parallel()
	unknown := func(length int) []byte {
		data := protowire.AppendTag(nil, 1000, protowire.BytesType)
		return protowire.AppendBytes(data, make([]byte, length))
	}
	for name, test := range map[string]struct {
		datagram []byte
		stream   []byte
		isGood   bool
	}{
		"steps on the stream":      {stream: frame.Append(nil, encoded(t, steps(1)))},
		"alive as a datagram":      {datagram: encoded(t, alive(1))},
		"too long datagram":        {datagram: append(encoded(t, steps(1)), unknown(1097)...)},
		"empty datagram":           {datagram: []byte{}},
		"damaged datagram":         {datagram: []byte{0xff, 0xff}},
		"unknown datagram":         {datagram: unknown(20), isGood: true},
		"unknown on the stream":    {stream: frame.Append(nil, unknown(20)), isGood: true},
		"length not the shortest":  {stream: []byte{0x81, 0x00, 1}},
		"length of six bytes":      {stream: []byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x01}},
		"length beyond 32 bits":    {stream: []byte{0xff, 0xff, 0xff, 0xff, 0x7f}},
		"length beyond the limit":  {stream: []byte{0x81, 0x20}},
		"largest possible message": {stream: frame.Append(nil, unknown(4096-4)), isGood: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			harness := start(t, nil).over(overTransport)
			browser := harness.seeing()
			browser.login("one")
			browser.arrives()
			if test.datagram != nil {
				if err := browser.transport.session.SendDatagram(test.datagram); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := browser.transport.stream.Write(test.stream); err != nil {
				t.Fatal(err)
			}
			if !test.isGood {
				browser.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
				return
			}
			browser.arrived(3)
			browser.send(login("two", testPassword)) // Read, and at the wrong time.
			browser.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
			if count := harness.metric(`atrinik_protocol_rejects_total{reason="unsupported"}`); count != 1 {
				t.Fatal(count)
			}
		})
	}
}

func TestHowAConnectionEnds(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		end    func(*transportClient)
		reason string
	}{
		"session closed":    {func(client *transportClient) { _ = client.session.CloseWithError(0, "") }, "closed"},
		"stream ended":      {func(client *transportClient) { _ = client.stream.Close() }, "closed"},
		"page closed":       {func(client *transportClient) { _ = client.line.CloseWithError(0, "") }, "closed"},
		"stream reset":      {func(client *transportClient) { client.stream.CancelWrite(1) }, "broken"},
		"ends in a message": {func(client *transportClient) { _, _ = client.stream.Write([]byte{9, 1}); _ = client.stream.Close() }, "broken"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			harness := start(t, nil).over(overTransport)
			browser := harness.greeted()
			browser.login("one")
			test.end(browser.transport)
			harness.waitFor("it ends", func() bool { return harness.metric(ended(overTransport, test.reason)) == 1 })
			harness.waitFor("the place is free", func() bool { return harness.server.sockets.Count() == 0 })
		})
	}
}

// A browser that closes the connection in order has done so, also if the server
// is sending something just then.
func TestClosedWhileSending(t *testing.T) {
	t.Parallel()
	for _, way := range []string{overSocket, overTransport} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			for try := range 40 {
				harness := start(t, func(limits *Limits) { limits.AliveEvery = 200 * time.Microsecond }).over(way)
				browser := harness.greeted()
				browser.send(login("one", testPassword))
				time.Sleep(time.Duration(try%20) * 100 * time.Microsecond)
				if way == overSocket {
					_ = browser.socket.Close(websocket.StatusNormalClosure, "")
				} else {
					_ = browser.transport.session.CloseWithError(0, "")
				}
				harness.waitFor("the place is free", func() bool { return harness.server.connections.Count() == 0 })
				if harness.metric(ended(way, "closed")) != 1 {
					t.Fatal("it did not end as closed")
				}
			}
		})
	}
}

// Closing the whole connection can overtake the message that the session is
// closed.
func TestClosedAllAtOnce(t *testing.T) {
	t.Parallel()
	harness := start(t, nil).over(overTransport)
	const tries = 200
	for try := range tries {
		client := harness.greeted().transport
		go func() { _ = client.session.CloseWithError(0, "") }()
		time.Sleep(time.Duration(try%10) * 10 * time.Microsecond)
		_ = client.line.CloseWithError(quic.ApplicationErrorCode(http3.ErrCodeNoError), "")
		harness.waitFor("it ends", func() bool { return harness.server.connections.Count() == 0 })
	}
	if count := harness.metric(ended(overTransport, "closed")); count != tries {
		t.Fatal(count)
	}
}

func TestFloodsOverWebTransport(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		send    func(*transportClient) error
		counted string
	}{
		"steps": {func(client *transportClient) error { return client.sendBytes([]byte{0x2a, 6, 8, 1, 0x12, 2, 8, 2}) }, "messages"},
		"messages": {func(client *transportClient) error {
			_, err := client.stream.Write([]byte{4, 0xc2, 0x3e, 1, 0})
			return err
		}, "messages"},
		"streams for nobody": {func(client *transportClient) error {
			if stream, err := client.session.OpenUniStream(); err == nil {
				go func() { _, _ = stream.Write(make([]byte, 1<<20)) }()
			}
			time.Sleep(time.Millisecond)
			return context.Cause(client.line.Context())
		}, "bytes"},
		// The library drops these itself, so nobody else sees them.
		"datagrams for nobody": {func(client *transportClient) error {
			return client.line.SendDatagram(append([]byte{42}, make([]byte, 1000)...))
		}, "bytes"},
		"small packets": {func(client *transportClient) error { return client.line.SendDatagram([]byte{42}) }, "bytes"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			harness := start(t, func(limits *Limits) { limits.MessagesPerSecond, limits.MessageBurst = 5, 10 }).over(overTransport)
			browser := harness.seeing()
			browser.login("one")
			begun := time.Now()
			for test.send(browser.transport) == nil && time.Since(begun) < longTime {
			}
			harness.waitFor("it ends", func() bool { return harness.metric(ended(overTransport, "too-many-messages")) == 1 })
			if harness.metric(`atrinik_limits_reached_total{limit="`+test.counted+`"}`) == 0 {
				t.Fatal("not counted")
			}
			harness.waitFor("the place is free", func() bool { return harness.server.sockets.Count() == 0 })
		})
	}
}

// Streams that nobody wants stay few and small, and do no harm.
func TestFloodOfStreams(t *testing.T) {
	t.Parallel()
	harness := start(t, nil).over(overTransport)
	browser := harness.greeted()
	opened := 0
	for range 500 {
		if stream, err := browser.transport.session.OpenStream(); err == nil {
			opened++
			_, _ = stream.Write([]byte{1, 2})
			stream.CancelWrite(1) // Which does not make room for another one.
		}
		if stream, err := browser.transport.session.OpenUniStream(); err == nil {
			opened++
			_, _ = stream.Write([]byte{1, 2})
		}
		time.Sleep(time.Millisecond)
	}
	if opened > mostStreams+mostSideStreams {
		t.Fatal("opened:", opened)
	}
	browser.login("one") // Not a single one took the place of the game's stream.
}

func (harness *harness) dialQUIC(address string) (*quic.Conn, error) {
	return harness.dialQUICWith(address, clientQUIC())
}

func (harness *harness) dialQUICWith(address string, settings *quic.Config) (*quic.Conn, error) {
	ctx, cancel := context.WithTimeout(harness.Context(), time.Second)
	defer cancel()
	return quic.DialAddr(ctx, address, &tls.Config{InsecureSkipVerify: true, NextProtos: []string{http3.NextProtoH3}}, settings)
}

// Whoever never hears the server's answer may have forged its address. The
// server keeps nothing of that.
func TestForgedAddressesTakeNoPlace(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	// Somebody who has been here before gets no exception.
	settings := clientQUIC()
	settings.TokenStore = quic.NewLRUTokenStore(1, 200)
	for range 3 {
		line, err := harness.dialQUICWith(harness.udpAddress, settings)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond) // The token comes after the handshake.
		_ = line.CloseWithError(0, "")
	}
	harness.waitFor("they are gone", func() bool { return harness.server.sockets.Count() == 0 })
	relay := newRelay(t, harness.udpAddress, func(toServer bool) []time.Duration {
		if toServer {
			return asIs(toServer)
		}
		return nil
	})
	done := make(chan struct{})
	for range 100 {
		go func() {
			_, _ = harness.dialQUICWith(relay.address(), settings)
			done <- struct{}{}
		}()
	}
	for left := 100; left > 0; {
		select {
		case <-done:
			left--
		default:
			if count := harness.server.sockets.Count(); count != 0 {
				t.Fatal("places taken:", count)
			}
			time.Sleep(time.Millisecond)
		}
	}
	if relay.toward.Load() < 100 {
		t.Fatal("the server was asked only", relay.toward.Load(), "times")
	}
	harness.over(overTransport).greeted()
}

func TestHalfOpenLines(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.ConnectionsPerAddress = 1 })
	const most = 1 + spareAddressConnections
	var lines []*quic.Conn
	for range most {
		line, err := harness.dialQUIC(harness.udpAddress)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, line)
	}
	if _, err := harness.dialQUIC(harness.udpAddress); err == nil {
		t.Fatal("one too many was let in")
	}
	if _, _, err := harness.dial(testOrigin); err == nil {
		t.Fatal("the other way does not count them")
	}
	begun := time.Now()
	harness.waitFor("they are gone", func() bool { return harness.server.sockets.Count() == 0 })
	if took := time.Since(begun); took > openTime+3*time.Second {
		t.Fatal(took)
	}
	<-lines[0].Context().Done()

	// Also those that stop in the middle of the handshake.
	packets := 0
	relay := newRelay(t, harness.udpAddress, asIs)
	relay.set(func(toServer bool) []time.Duration {
		if !toServer {
			return asIs(toServer)
		}
		if packets++; packets > 4 { // The first two, and again with the proof.
			return nil
		}
		return asIs(toServer)
	})
	_, _ = harness.dialQUIC(relay.address())
	if harness.server.sockets.Count() != 1 {
		t.Fatal("not counted:", harness.server.sockets.Count())
	}
	harness.waitFor("it is gone too", func() bool { return harness.server.sockets.Count() == 0 })
}

func TestSessionsThatSayNothing(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	transport := &webtransport.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, NextProtos: []string{http3.NextProtoH3}}, QUICConfig: clientQUIC()}
	line, err := harness.dialQUIC(harness.udpAddress)
	if err != nil {
		t.Fatal(err)
	}
	client, err := transport.NewClientConn(line)
	if err != nil {
		t.Fatal(err)
	}
	page := "https://" + harness.udpAddress + Path
	for _, wrong := range []struct {
		address, origin string
		status          int
	}{
		{"https://" + harness.udpAddress + InfoPath, testOrigin, http.StatusNotFound},
		{"https://" + harness.udpAddress + "/", testOrigin, http.StatusNotFound},
	} {
		if response, _, err := client.Dial(t.Context(), wrong.address, http.Header{"Origin": {wrong.origin}}); err == nil || response.StatusCode != wrong.status {
			t.Fatal(wrong, response, err)
		}
	}
	_, session, err := client.Dial(t.Context(), page, http.Header{"Origin": {testOrigin}})
	if err != nil {
		t.Fatal(err)
	}
	if response, _, err := client.Dial(t.Context(), page, http.Header{"Origin": {testOrigin}}); err == nil {
		t.Fatal("a second game on one line", response)
	}
	select {
	case <-session.Context().Done():
	case <-time.After(openTime + 3*time.Second):
		t.Fatal("it stays")
	}
	if count := harness.server.connections.Count(); count != 0 {
		t.Fatal(count)
	}
}

func TestPageThatDoesNotReadItsStream(t *testing.T) {
	t.Parallel()
	harness := start(t, nil).over(overTransport)
	packets, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listening, err := harness.server.listenQUIC(packets)
	if err != nil {
		t.Fatal(err)
	}
	defer listening.close()
	const patience = 500 * time.Millisecond
	type result struct {
		err  error
		took time.Duration
	}
	sent := make(chan result, 1)
	listening.library.H3.Handler = http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		session, err := listening.library.Upgrade(response, request)
		if err != nil {
			sent <- result{err: err}
			return
		}
		stream, err := session.AcceptStream(t.Context())
		if err != nil {
			sent <- result{err: err}
			return
		}
		begun := time.Now()
		err = (&streamWay{stream: stream}).send(outgoing{data: make([]byte, 8<<10)}, patience)
		sent <- result{err, time.Since(begun)}
	})
	go listening.serve()
	harness.udpAddress, harness.window, harness.deaf = packets.LocalAddr().String(), 8, true
	if _, _, err := harness.dialTransport(testOrigin, nil); err != nil {
		t.Fatal(err)
	}
	if got := <-sent; !errors.Is(got.err, errSlow) || got.took < patience || got.took > patience+2*time.Second {
		t.Fatal(got.err, got.took)
	}
}

// What the line itself needs is not taken from what the messages may.
func TestSmallestLimitsAllowPlaying(t *testing.T) {
	bothWays(t, func(t *testing.T, way string) {
		harness := start(t, func(limits *Limits) {
			limits.MessagesPerSecond, limits.MessageBurst = 5, 1
			limits.AliveEvery = longTime // Its answers would count too.
		}).over(way)
		browser := harness.connect()
		time.Sleep(1200 * time.Millisecond) // The first count comes after a second.
		browser.send(hello(playv1alpha1.Feature_FEATURE_WALKING))
		browser.next()
		for number, message := range []*playv1alpha1.ClientMessage{login("one", testPassword), makeCharacter(1, "Mira", 2), enter(2, 1)} {
			time.Sleep(300 * time.Millisecond)
			browser.send(message)
			if number == 0 {
				browser.loggedIn()
			}
			if number < 2 {
				browser.characters(uint32(number))
			}
		}
		time.Sleep(300 * time.Millisecond)
		browser.arrives()
		go func() {
			for last := uint32(1); last <= 60; last++ {
				_ = browser.sendBytes(websocket.MessageBinary, encoded(t, walkSouth(last)))
				time.Sleep(game.TickTime)
			}
		}()
		browser.walked(60)
	})
}

func TestRequestThatIsNotWebTransport(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	line, err := harness.dialQUIC(harness.udpAddress)
	if err != nil {
		t.Fatal(err)
	}
	client := (&http3.Transport{EnableDatagrams: true}).NewClientConn(line)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodConnect, "https://"+harness.udpAddress+Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Proto = "other"
	request.Header.Set("Origin", testOrigin)
	response, err := client.RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatal(response.Status)
	}
}

func TestShutdownWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	harness := start(t, nil).over(overTransport)
	harness.relay = newRelay(t, harness.udpAddress, asIs)
	harness.greeted().login("one")
	harness.greeted()
	harness.relay.set(lost)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := errors.Join(harness.server.StopAdmission(ctx), harness.server.Drain(ctx)); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyTheNewestPositionsWait(t *testing.T) {
	t.Parallel()
	dropped := 0
	way := &streamWay{hasNews: make(chan struct{}, 1), dropped: func(count int) { dropped += count }}
	for _, message := range []struct {
		text string
		tick uint32
	}{{"a", 1}, {"b", 1}, {"c", 2}, {"d", 3}, {"e", 3}} {
		if err := way.send(outgoing{data: []byte(message.text), isLatest: true, tick: message.tick}, 0); err != nil {
			t.Fatal(err)
		}
	}
	var left []string
	for data := way.take(); data != nil; data = way.take() {
		left = append(left, string(data))
	}
	if !slices.Equal(left, []string{"d", "e"}) || dropped != 3 {
		t.Fatal(left, dropped)
	}
}

// What a page hears of someone who goes away is the same over both ways, and
// nothing after that.
func TestWhoeverHasLeftSightStaysUnknown(t *testing.T) {
	bothWays(t, func(t *testing.T, way string) {
		harness := start(t, nil).over(way)
		watcher := harness.seeing()
		watcher.login("one")
		watcher.arrives()
		walker := harness.over(overTransport).seeing()
		walker.login("two")
		walker.next() // It has arrived.
		go func() {
			for last := uint32(1); last < 200; last++ {
				if walker.sendBytes(websocket.MessageBinary, encoded(t, steps(last))) != nil {
					return
				}
				time.Sleep(game.TickTime)
			}
		}()
		id, isGone, sights, moves := uint32(0), false, uint32(1), 0
		quiet := time.Time{}
		for quiet.IsZero() || time.Now().Before(quiet) {
			message, err := watcher.read()
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case message.GetAliveCheck() != nil:
			case message.GetSight() != nil:
				sights++
				if isGone {
					t.Fatal("still told of something:", message)
				}
				for _, thing := range message.GetSight().GetThings() {
					id = thing.GetId()
				}
				if slices.Contains(message.GetSight().GetGone(), id) && id != 0 {
					isGone, quiet = true, time.Now().Add(3*time.Second)
				}
			case message.GetPositions() != nil:
				for _, moved := range message.GetPositions().GetMoved() {
					// Late ones may arrive after the news, but were sent before.
					if moved.GetId() != id && id != 0 || isGone && message.GetPositions().GetSights() >= sights {
						t.Fatal("told of a stranger:", message)
					}
					moves++
				}
			default:
				t.Fatal(message)
			}
		}
		if moves == 0 {
			t.Fatal("saw nobody walk")
		}
	})
}

func TestFramesOnTheWire(t *testing.T) {
	t.Parallel()
	// What the server sends is written as the protocol says.
	harness := start(t, nil).over(overTransport)
	browser := harness.greeted()
	browser.send(login(strings.Repeat("x", 40), strings.Repeat("y", 200))) // A length of two bytes.
	browser.refused(playv1alpha1.LoginRefused_REASON_WRONG_NAME_OR_PASSWORD)
	if got := frame.Append(nil, bytes.Repeat([]byte{1}, 300)); got[0] != 0xac || got[1] != 0x02 || len(got) != 302 {
		t.Fatal(got[:2])
	}
}
