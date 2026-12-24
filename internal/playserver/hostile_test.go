package playserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/coder/websocket"
)

// These browsers write their own WebSocket frames, and not good ones.

const (
	frameContinues = 0x0
	frameBinary    = 0x2
	framePong      = 0xa
	frameLast      = 0x80
)

// socketFrame says that it has size bytes, whatever it brings.
func socketFrame(kind byte, size uint64, data []byte) []byte {
	built := binary.BigEndian.AppendUint64([]byte{kind, 0x80 | 127}, size)
	if size < 126 {
		built = []byte{kind, 0x80 | byte(size)}
	}
	return append(append(built, 0, 0, 0, 0), data...) // The mask is zero.
}

func message(t *testing.T, message *playv1alpha1.ClientMessage) []byte {
	t.Helper()
	data, err := play.EncodeClient(message, play.MinimumClientMessageBytes)
	if err != nil {
		t.Fatal(err)
	}
	return socketFrame(frameBinary|frameLast, uint64(len(data)), data)
}

func upgrade(t *testing.T, line net.Conn) *bufio.Reader {
	t.Helper()
	t.Cleanup(func() { _ = line.Close() })
	if _, err := fmt.Fprintf(line, "GET %s HTTP/1.1\r\nHost: x\r\nOrigin: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: AAAAAAAAAAAAAAAAAAAAAA==\r\n\r\n", Path, testOrigin); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(line)
	response, err := http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatal(response.Status)
	}
	return reader
}

// hostile connects, sends these frames, and reads without answering.
func (harness *harness) hostile(frames ...[]byte) net.Conn {
	harness.Helper()
	line, err := net.Dial("tcp", harness.address)
	if err != nil {
		harness.Fatal(err)
	}
	reader := upgrade(harness.T, line)
	go func() { _, _ = io.Copy(io.Discard, reader) }()
	if _, err := line.Write(bytes.Join(frames, nil)); err != nil {
		harness.Fatal(err)
	}
	return line
}

func endless() []byte { return socketFrame(frameBinary|frameLast, 1<<40, make([]byte, 5_000)) }

func TestNobodyKeepsAPlaceByNotAnswering(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.WaitingPerAddress = 2 })
	for range 2 + 4 { // Two are let in, the others are told that the server is full.
		harness.hostile(endless())
	}
	begun := time.Now()
	harness.waitFor("they are gone", func() bool { return harness.server.sockets.Count() == 0 })
	if took := time.Since(begun); took > goodbyeTime+2*time.Second {
		t.Fatal(took)
	}
	harness.greeted()
}

func TestShutdownDoesNotWaitForSilentBrowsers(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	harness.hostile(endless())
	harness.hostile(message(t, hello()))
	harness.waitFor("both are there", func() bool {
		return harness.metric(`atrinik_connections_ended_total{reason="bad-message",way="websocket"}`) == 1 && harness.server.connections.Count() == 2
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := harness.server.StopAdmission(ctx); err != nil {
		t.Fatal(err)
	}
	if err := harness.server.Drain(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestCharacterIsFreeBeforeTheGoodbyeIsAnswered(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	line := harness.hostile(message(t, hello()), message(t, login("one", testPassword)))
	harness.waitFor("the player is there", func() bool { _, connected, _ := harness.server.sessions.Count(); return connected == 1 })
	begun := time.Now()
	if _, err := line.Write(endless()); err != nil {
		t.Fatal(err)
	}
	harness.waitFor("the player has left", func() bool {
		present, connected, _ := harness.server.sessions.Count()
		return present == 1 && connected == 0
	})
	if took := time.Since(begun); took >= goodbyeTime {
		t.Fatal(took)
	}
}

func TestFloodsOfFrames(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		frame []byte
		limit string
	}{
		"empty parts": {socketFrame(frameContinues, 0, nil), "bytes"},
		"pongs":       {socketFrame(framePong|frameLast, 0, nil), "messages"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			harness := start(t, nil)
			line := harness.hostile(message(t, hello()), socketFrame(frameBinary, 1, []byte{0}))
			if test.limit == "messages" {
				line = harness.hostile(message(t, hello()))
			}
			go func() {
				many := bytes.Repeat(test.frame, 1_000)
				for {
					if _, err := line.Write(many); err != nil {
						return
					}
				}
			}()
			harness.waitFor("the flood ends", func() bool {
				return harness.metric(`atrinik_connections_ended_total{reason="too-many-messages",way="websocket"}`) == 1
			})
			if harness.metric(`atrinik_limits_reached_total{limit="`+test.limit+`"}`) == 0 {
				t.Fatal("not counted")
			}
		})
	}
}

func TestFloodAfterTheGoodbye(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	line := harness.hostile(socketFrame(frameBinary|frameLast, 0, nil), socketFrame(frameBinary, 1, []byte{0}))
	harness.waitFor("the end", func() bool {
		return harness.metric(`atrinik_connections_ended_total{reason="bad-message",way="websocket"}`) == 1
	})
	begun := time.Now()
	large := socketFrame(frameContinues, 60_000, make([]byte, 60_000)) // Few frames, for slow computers.
	for {
		if _, err := line.Write(large); err != nil {
			break
		}
	}
	if took := time.Since(begun); took >= goodbyeTime-time.Second {
		t.Fatal(took)
	}
}

func TestRefusedUpgradeIsAnswered(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	for range 500 {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+harness.address+Path, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", testOrigin)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusUpgradeRequired {
			t.Fatal(response.Status)
		}
	}
}

// The largest messages at the highest speed are allowed.
func TestAllowedMessagesAreNoFlood(t *testing.T) { bothWays(t, testAllowedMessagesAreNoFlood) }

func testAllowedMessagesAreNoFlood(t *testing.T, way string) {
	harness := start(t, func(limits *Limits) { limits.MessageBytes = 16 << 10 }).over(way)
	browser := harness.greeted()
	// A field that nobody knows.
	large := append([]byte{0xc2, 0x3e, 0xfa, 0x7f}, make([]byte, 16<<10-6)...)
	if _, err := play.DecodeClient(large, 16<<10); err != nil {
		t.Fatal(err)
	}
	for range harness.server.options.Limits.MessageBurst - 2 {
		if err := browser.sendBytes(websocket.MessageBinary, large); err != nil {
			t.Fatal(err)
		}
	}
	browser.login("one")
}

func TestLoginOfABrowserThatHasGone(t *testing.T) { bothWays(t, testLoginOfABrowserThatHasGone) }

func testLoginOfABrowserThatHasGone(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	living, gone := harness.greeted(), harness.greeted()
	token := living.login("one")
	gone.send(login("one after the end", testPassword))
	harness.waitFor("the check runs", func() bool { return harness.fake.checks.Load() == 2 })
	gone.cut()
	harness.waitFor("it has ended", func() bool { return harness.server.connections.Count() == 1 })
	living.send(received())
	other := harness.greeted()
	other.send(resume(token)) // It still works, so nobody took over.
	other.loggedIn()
	living.goodbye(playv1alpha1.Goodbye_REASON_TAKEN_OVER)
}

func TestRefusedNamesCostTheAddressNothing(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.FailedLoginsPerName, limits.FailedLoginsPerSource = 1, 2 })
	browser := harness.greeted()
	browser.send(login("one", "wrong"))
	browser.refused(playv1alpha1.LoginRefused_REASON_WRONG_NAME_OR_PASSWORD)
	for range 5 {
		browser.send(login("one", "wrong"))
		browser.refused(playv1alpha1.LoginRefused_REASON_TOO_MANY_ATTEMPTS)
	}
	browser.send(login("two", "wrong"))
	browser.refused(playv1alpha1.LoginRefused_REASON_WRONG_NAME_OR_PASSWORD)
}

func TestTimesStartAtTheHello(t *testing.T) { bothWays(t, testTimesStartAtTheHello) }

func testTimesStartAtTheHello(t *testing.T, way string) {
	harness := start(t, func(limits *Limits) {
		limits.Login, limits.Silence, limits.AliveEvery = 3*time.Second, time.Second, time.Second/4
	}).over(way)
	browser := harness.connect()
	time.Sleep(2 * time.Second) // Longer than the silence that is allowed later.
	browser.send(hello())
	if browser.next().GetHello() == nil {
		t.Fatal("no hello")
	}
	for until := time.Now().Add(2 * time.Second); time.Now().Before(until); { // More than 3 s in all.
		check, err := browser.read()
		if err != nil {
			t.Fatal(err)
		}
		browser.send(alive(check.GetAliveCheck().GetNumber()))
	}
	browser.login("one")
}

// pipes is a listener without any buffers: a write waits for its reader.
type pipes struct {
	lines  chan net.Conn
	closed chan struct{}
}

type pipe struct{ net.Conn }

func (pipe) RemoteAddr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1} }

func (pipes pipes) Addr() net.Addr { return pipe{}.RemoteAddr() }

func (pipes pipes) Close() error {
	close(pipes.closed)
	return nil
}

func (pipes pipes) Accept() (net.Conn, error) {
	select {
	case line := <-pipes.lines:
		return line, nil
	case <-pipes.closed:
		return nil, net.ErrClosed
	}
}

func TestBrowserThatDoesNotRead(t *testing.T) {
	t.Parallel()
	listener := pipes{make(chan net.Conn), make(chan struct{})}
	harness := startOn(t, listener, func(limits *Limits) { limits.Write = time.Second })
	ours, theirs := net.Pipe()
	listener.lines <- pipe{theirs}
	upgrade(t, ours)
	begun := time.Now()
	if _, err := ours.Write(message(t, hello())); err != nil && !strings.Contains(err.Error(), "closed") {
		t.Fatal(err)
	}
	harness.waitFor("it ends", func() bool {
		return harness.metric(`atrinik_connections_ended_total{reason="slow",way="websocket"}`) == 1 && harness.server.sockets.Count() == 0
	})
	if took := time.Since(begun); took < 900*time.Millisecond || took > 5*time.Second {
		t.Fatal(took)
	}
}
