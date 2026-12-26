package playserver

import (
	"context"
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/observability"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
)

// memory is a way without a network. A real one cannot be used with the clock
// of synctest, which only goes on when everything waits for it.
type memory struct {
	fromPage, toPage chan []byte
}

func (memory) name() string { return overSocket }

func (way memory) lanes() []lane { return []lane{{ordered: true, latest: true, read: way.read}} }

func (way memory) read(ctx context.Context, _ func() int64) ([]byte, error) {
	select {
	case data := <-way.fromPage:
		return data, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (way memory) send(message outgoing, _ time.Duration) error {
	way.toPage <- message.data
	return nil
}

func (memory) finish(context.Context) {}

// clocked is a server whose time passes at once, and always in the same way
// however busy the computer is.
type clocked struct {
	*testing.T
	server *Server
	begun  time.Time
}

func withClock(t *testing.T, change func(*Limits), test func(*clocked)) {
	t.Helper()
	t.Parallel()
	places := testWorld(t) // Other tests share it, so it is loaded outside.
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits()
		change(&limits)
		fake := &fakeAccounts{registered: make(map[string]session.Account), states: make(map[session.Character]character.State)}
		saver := saving.New(saving.Options{Store: fake, Reported: func(saving.Report) {}, Working: func(bool) {}})
		go saver.Run(t.Context())
		running := game.New(game.Options{World: places, Save: saver.Take})
		go running.Run(t.Context())
		server := New(Options{Accounts: fake, Saver: saver, World: places, Game: running, Limits: limits, Metrics: observability.DefaultRegistry()})
		defer server.abandon()
		test(&clocked{T: t, server: server, begun: time.Now()})
	})
}

// clockedPage keeps what its connection said, and when that ended.
type clockedPage struct {
	*clocked
	way     memory
	answers bool          // the checks whether it is alive
	over    chan struct{} // closed when the connection has ended

	mu     sync.Mutex
	checks int
	last   *playv1alpha1.ServerMessage // that is no check
	ended  time.Duration               // since the test began, or 0
}

func (clocked *clocked) connect(answers bool) *clockedPage {
	page := &clockedPage{clocked: clocked, answers: answers, over: make(chan struct{}), way: memory{make(chan []byte), make(chan []byte)}}
	connection := newConnection(clocked.server, netip.MustParsePrefix("192.0.2.1/32"), &arrivals{}, 0, func() {})
	connection.way = page.way
	go func() {
		defer close(page.over)
		defer close(page.way.toPage)
		connection.serve()
	}()
	go func() {
		for data := range page.way.toPage {
			message, err := play.DecodeServer(data)
			if err != nil {
				page.Error(err)
				continue
			}
			page.take(message)
		}
		page.mu.Lock()
		defer page.mu.Unlock()
		page.ended = time.Since(clocked.begun)
	}()
	return page
}

func (page *clockedPage) take(message *playv1alpha1.ServerMessage) {
	page.mu.Lock()
	defer page.mu.Unlock()
	check := message.GetAliveCheck()
	if check == nil {
		page.last = message
		return
	}
	page.checks++
	if page.answers {
		go page.send(alive(check.GetNumber())) // The server may be sending something else.
	}
}

func (page *clockedPage) goodbye() playv1alpha1.Goodbye_Reason {
	page.mu.Lock()
	defer page.mu.Unlock()
	return page.last.GetGoodbye().GetReason()
}

func (page *clockedPage) send(message *playv1alpha1.ClientMessage) {
	data, err := play.EncodeClient(message, play.MinimumClientMessageBytes)
	if err != nil {
		page.Error(err)
		return
	}
	select {
	case page.way.fromPage <- data:
	case <-page.over:
	case <-time.After(longTime):
		page.Error("the server does not read")
	}
}

// says sends a message, and waits until the server has done all that comes of it.
func (page *clockedPage) says(message *playv1alpha1.ClientMessage) {
	page.send(message)
	synctest.Wait()
}

// sleepUntil goes to a time since the beginning.
func (clocked *clocked) sleepUntil(moment time.Duration) {
	time.Sleep(moment - time.Since(clocked.begun))
	synctest.Wait()
}

func (page *clockedPage) wantsEnd(ended time.Duration, checks int) {
	page.Helper()
	page.mu.Lock()
	defer page.mu.Unlock()
	if page.ended != ended || page.checks != checks {
		page.Errorf("ended after %v and %d checks instead of %v and %d", page.ended, page.checks, ended, checks)
	}
}

func TestSilenceEndsAConnection(t *testing.T) {
	withClock(t, func(limits *Limits) { limits.Silence, limits.AliveEvery = time.Second, 300*time.Millisecond }, func(clocked *clocked) {
		quiet, answering := clocked.connect(false), clocked.connect(true)
		quiet.says(hello())
		answering.says(hello())
		clocked.sleepUntil(400 * time.Millisecond)
		quiet.says(login("one", testPassword)) // Its last word.
		answering.says(login("two", testPassword))
		clocked.sleepUntil(1400*time.Millisecond - 1)
		quiet.wantsEnd(0, 4)
		clocked.sleepUntil(time.Minute)
		quiet.wantsEnd(1400*time.Millisecond, 4)
		if reason := quiet.goodbye(); reason != 0 {
			t.Error("a page that says nothing got a goodbye with", reason)
		}
		answering.wantsEnd(0, 200)
		if _, connected, _ := clocked.server.sessions.Count(); connected != 1 || clocked.server.connections.Count() != 1 {
			t.Errorf("%d players and %d connections are counted, not only the answering one", connected, clocked.server.connections.Count())
		}
	})
}

func TestTimeToLogIn(t *testing.T) {
	withClock(t, func(limits *Limits) {
		limits.Login, limits.Silence, limits.AliveEvery = 3*time.Second, time.Second, 700*time.Millisecond
	}, func(clocked *clocked) {
		mute, late, player := clocked.connect(true), clocked.connect(true), clocked.connect(true)
		clocked.sleepUntil(2 * time.Second) // Longer than the silence that is allowed after the hello.
		mute.wantsEnd(0, 0)
		late.says(hello())
		player.says(hello())
		clocked.sleepUntil(5*time.Second - 1) // Longer than 3 s in all, because the time starts again at the hello.
		player.says(login("one", testPassword))
		clocked.sleepUntil(time.Minute)
		mute.wantsEnd(3*time.Second, 0)
		late.wantsEnd(5*time.Second, 5)
		for _, page := range []*clockedPage{mute, late} {
			if reason := page.goodbye(); reason != playv1alpha1.Goodbye_REASON_LOGIN_TIMEOUT {
				t.Error("goodbye with", reason)
			}
		}
		player.wantsEnd(0, 83) // Who is logged in stays.
	})
}
