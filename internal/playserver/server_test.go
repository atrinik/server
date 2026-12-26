package playserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/accounts"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/observability"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
	"github.com/coder/websocket"
	"google.golang.org/protobuf/encoding/protowire"
)

const (
	testOrigin   = "http://page.example"
	testPassword = "secret-password-x7"
	longTime     = 10 * time.Second
)

// fakeAccounts knows "one", "two" and so on, without the slow work. It also is
// what characters are saved in.
type fakeAccounts struct {
	checks atomic.Int64

	mu         sync.Mutex
	registered map[string]session.Account // by name
	codes      map[string]int             // how many accounts are left
	owners     []session.Account          // of the characters, from 1
	all        []accounts.Character
	states     map[session.Character]character.State
	broken     bool // nothing can be read or written
	full       bool // characters cannot be saved
}

var errDisk = errors.New("the disk with secret-code and " + testPassword + " failed")

func (fake *fakeAccounts) Authenticate(ctx context.Context, name, password string) (session.Account, error) {
	fake.checks.Add(1)
	switch name {
	case "busy":
		return 0, accounts.ErrBusy
	case "error":
		return 0, errors.New("disk of " + name + " with " + password + " failed")
	case "panic":
		panic("mistake with " + password)
	case "one after the end":
		<-ctx.Done()
		return 1, nil
	case "slow":
		<-ctx.Done()
		return 0, ctx.Err()
	}
	account := map[string]session.Account{"one": 1, "two": 2, "three": 3}[accounts.NameKey(name)]
	if account == 0 {
		fake.mu.Lock()
		account = fake.registered[name]
		fake.mu.Unlock()
	}
	if account == 0 || password != testPassword {
		return 0, accounts.ErrDenied
	}
	return account, nil
}

// lock is for one call, which fails if the disk does.
func (fake *fakeAccounts) lock() (unlock func(), err error) {
	fake.mu.Lock()
	if fake.broken {
		err = errDisk
	}
	return fake.mu.Unlock, err
}

func (fake *fakeAccounts) setBroken(broken bool) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.broken = broken
}

func (fake *fakeAccounts) setFull(full bool) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.full = full
}

func (fake *fakeAccounts) CheckInvite(_ context.Context, code string) error {
	unlock, err := fake.lock()
	defer unlock()
	if err == nil && fake.codes[code] == 0 {
		err = accounts.ErrInvite
	}
	return err
}

func (fake *fakeAccounts) Register(_ context.Context, code, name, password string) (session.Account, error) {
	unlock, err := fake.lock()
	defer unlock()
	switch {
	case err != nil:
		return 0, err
	case strings.ContainsAny(name, ";"):
		return 0, accounts.ErrName
	case fake.registered[name] != 0 || name == "one":
		return 0, accounts.ErrNameTaken
	case len(password) < 10:
		return 0, accounts.ErrPassword
	}
	fake.codes[code]--
	fake.registered[name] = session.Account(100 + len(fake.registered))
	return fake.registered[name], nil
}

func (fake *fakeAccounts) Characters(_ context.Context, account session.Account) ([]accounts.Character, error) {
	unlock, err := fake.lock()
	defer unlock()
	var all []accounts.Character
	for index, one := range fake.all {
		if fake.owners[index] == account {
			if state := fake.states[one.ID]; state.Self != nil {
				one.At = &state.Self.At
			}
			all = append(all, one)
		}
	}
	return all, err
}

func (fake *fakeAccounts) MakeCharacter(_ context.Context, account session.Account, name, look string) (session.Character, error) {
	unlock, err := fake.lock()
	defer unlock()
	if err == nil {
		err = fake.checkName(name)
	}
	if err != nil {
		return 0, err
	}
	count := 0
	for _, owner := range fake.owners {
		if owner == account {
			count++
		}
	}
	if count >= accounts.MostCharacters {
		return 0, accounts.ErrTooMany
	}
	id := session.Character(len(fake.all) + 1)
	fake.owners, fake.all = append(fake.owners, account), append(fake.all, accounts.Character{ID: id, Name: name, Look: look})
	return id, nil
}

func (fake *fakeAccounts) checkName(name string) error {
	if !play.IsCharacterName(name) {
		return accounts.ErrName
	}
	for _, one := range fake.all {
		if strings.EqualFold(one.Name, name) {
			return accounts.ErrNameTaken
		}
	}
	return nil
}

func (fake *fakeAccounts) NameCharacter(_ context.Context, account session.Account, id session.Character, name string) error {
	unlock, err := fake.lock()
	defer unlock()
	if err == nil {
		err = fake.checkName(name)
	}
	if err != nil {
		return err
	}
	if fake.owners[id-1] != account || fake.all[id-1].Name != "" {
		return accounts.ErrNotNameless
	}
	fake.all[id-1].Name = name
	return nil
}

func (fake *fakeAccounts) Save(_ context.Context, all []saving.Saved) error {
	unlock, err := fake.lock()
	defer unlock()
	if err != nil || fake.full {
		return errDisk
	}
	for _, one := range all {
		fake.states[one.ID], fake.all[one.ID-1].Saved = one.State, time.Now()
	}
	return nil
}

func (fake *fakeAccounts) Load(_ context.Context, id session.Character) (character.State, error) {
	unlock, err := fake.lock()
	defer unlock()
	return fake.states[id], err
}

type lockedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (buffer *lockedBuffer) Write(data []byte) (int, error) {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return buffer.buffer.Write(data)
}

func (buffer *lockedBuffer) String() string {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return buffer.buffer.String()
}

var loadTestWorld = sync.OnceValues(func() (*world.World, error) {
	return world.Load(context.Background(), "../world/testdata/town.twpack")
})

func testWorld(t *testing.T) *world.World {
	t.Helper()
	loaded, err := loadTestWorld()
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

type harness struct {
	*testing.T
	server     *Server
	address    string
	udpAddress string // of WebTransport
	way        string
	relay      *relay // for WebTransport, if there is one
	window     uint64 // of its streams, if not the usual one
	deaf       bool   // it never reads its stream
	log        *lockedBuffer
	fake       *fakeAccounts
	late       *atomic.Int64 // added to the clock of the saver
}

func testLimits() Limits {
	return Limits{
		Connections: 100, ConnectionsPerAddress: 100, WaitingPerAddress: 100,
		FailedLoginsPerName: 5, FailedLoginsPerSource: 20,
		MessageBytes: play.MinimumClientMessageBytes, MessagesPerSecond: 20, MessageBurst: 40, StepsPerSecond: 40, StepBurst: 80,
		Login: longTime, Silence: longTime, AliveEvery: longTime / 4, Write: longTime, Resume: longTime,
		PieceRequests: 500, PieceRequestsPerSecond: 50,
	}
}

func start(t *testing.T, change func(*Limits)) *harness {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return startOn(t, listener, change)
}

func startOn(t *testing.T, listener net.Listener, change func(*Limits)) *harness {
	t.Helper()
	return startWith(t, listener, func(options *Options) {
		if change != nil {
			change(&options.Limits)
		}
	})
}

func startWith(t *testing.T, listener net.Listener, change func(*Options)) *harness {
	t.Helper()
	harness := &harness{T: t, way: overSocket, log: &lockedBuffer{}, late: &atomic.Int64{}, fake: &fakeAccounts{
		registered: make(map[string]session.Account), codes: map[string]int{"secret-code": 1}, states: make(map[session.Character]character.State)}}
	logger, err := observability.NewLogger(harness.log, "json")
	if err != nil {
		t.Fatal(err)
	}
	saver := saving.New(saving.Options{Store: harness.fake, Reported: func(saving.Report) {}, Working: func(bool) {},
		Now: func() time.Time { return time.Now().Add(time.Duration(harness.late.Load())) }})
	go saver.Run(t.Context())
	running := game.New(game.Options{World: testWorld(t), Save: saver.Take})
	go running.Run(t.Context())
	options := Options{Accounts: harness.fake, Saver: saver, World: testWorld(t), Game: running, ArtRelease: "v1.2.3", Limits: testLimits(), Origins: []string{testOrigin}, Logger: logger, Metrics: observability.DefaultRegistry()}
	change(&options)
	packets := offerWebTransport(t, listener, &options)
	if packets != nil {
		harness.udpAddress = packets.LocalAddr().String()
	}
	harness.server = New(options)
	harness.address = listener.Addr().String()
	served := make(chan error, 1)
	go func() {
		if packets == nil {
			served <- harness.server.Serve(listener)
			return
		}
		served <- harness.server.Serve(listener, packets)
	}()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), longTime)
		defer cancel()
		select {
		case <-harness.server.stopping:
		default:
			if err := errors.Join(harness.server.StopAdmission(ctx), harness.server.Drain(ctx)); err != nil {
				t.Error(err)
			}
		}
		if err := <-served; err != nil {
			t.Error(err)
		}
		if count := harness.server.connections.Count() + harness.server.waiting.Count(); count != 0 {
			t.Errorf("%d connections are still counted", count)
		}
	})
	return harness
}

func (harness *harness) metric(line string) int {
	harness.Helper()
	text, err := harness.server.options.Metrics.OpenMetrics(1 << 18)
	if err != nil {
		harness.Fatal(err)
	}
	for _, found := range strings.Split(string(text), "\n") {
		if value, ok := strings.CutPrefix(found, line+" "); ok {
			var number int
			_, _ = fmt.Sscan(value, &number)
			return number
		}
	}
	return 0
}

func (harness *harness) waitFor(what string, condition func() bool) {
	harness.Helper()
	for deadline := time.Now().Add(longTime); !condition(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			harness.Fatal("this did not happen: " + what)
		}
	}
}

type browser struct {
	*harness
	// One of these.
	socket    *websocket.Conn
	transport *transportClient
	// Lists of characters are left out. After a login, one that plays enters with
	// its first character, and makes it if there is none.
	leavesOutLists, plays bool
}

func (harness *harness) dial(origin string) (*websocket.Conn, *http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), longTime)
	defer cancel()
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	return websocket.Dial(ctx, "ws://"+harness.address+Path, &websocket.DialOptions{HTTPHeader: header})
}

func (harness *harness) connect() *browser {
	harness.Helper()
	browser, _, err := harness.dialAny(testOrigin)
	if err != nil {
		harness.Fatal(err)
	}
	harness.Cleanup(browser.cut)
	return browser
}

func (harness *harness) greeted() *browser {
	harness.Helper()
	browser := harness.connect()
	browser.send(hello())
	if browser.next().GetHello() == nil {
		harness.Fatal("no hello")
	}
	browser.leavesOutLists = true
	return browser
}

func (browser *browser) sendBytes(kind websocket.MessageType, data []byte) error {
	if browser.transport != nil {
		return browser.transport.sendBytes(data)
	}
	ctx, cancel := context.WithTimeout(context.Background(), longTime)
	defer cancel()
	return browser.socket.Write(ctx, kind, data)
}

func (browser *browser) send(message *playv1alpha1.ClientMessage) {
	browser.Helper()
	data, err := play.EncodeClient(message, play.MinimumClientMessageBytes)
	if err != nil {
		browser.Fatal(err)
	}
	if err := browser.sendBytes(websocket.MessageBinary, data); err != nil {
		browser.Fatal(err)
	}
}

func (browser *browser) read() (*playv1alpha1.ServerMessage, error) {
	if browser.transport != nil {
		return browser.transport.read()
	}
	ctx, cancel := context.WithTimeout(context.Background(), longTime)
	defer cancel()
	_, data, err := browser.socket.Read(ctx)
	if err != nil {
		return nil, err
	}
	return play.DecodeServer(data)
}

// next returns the next message that is no sign of life, and answers those.
func (browser *browser) next() *playv1alpha1.ServerMessage {
	browser.Helper()
	for {
		message, err := browser.read()
		if err != nil {
			browser.Fatal(err)
		}
		if check := message.GetAliveCheck(); check != nil {
			// After a goodbye, which may be the next message, nobody listens.
			data, _ := play.EncodeClient(alive(check.GetNumber()), play.MinimumClientMessageBytes)
			_ = browser.sendBytes(websocket.MessageBinary, data)
			continue
		}
		if message.GetCharacters() != nil && browser.leavesOutLists {
			continue
		}
		return message
	}
}

// ordered leaves out positions, which can come between any two messages.
func (browser *browser) ordered() *playv1alpha1.ServerMessage {
	browser.Helper()
	for {
		if message := browser.next(); message.GetPositions() == nil {
			return message
		}
	}
}

func (browser *browser) login(name string) []byte {
	browser.Helper()
	browser.send(login(name, testPassword))
	token := browser.loggedIn()
	if browser.leavesOutLists {
		browser.choose(name)
	}
	return token
}

// choose enters with the first character, and makes it if there is none, unless
// the browser does not play.
func (browser *browser) choose(name string) {
	browser.Helper()
	browser.leavesOutLists = false
	list := browser.characters(0)
	if browser.plays {
		if len(list.GetCharacters()) == 0 {
			browser.send(makeCharacter(1, "Some"+strings.ToLower(strings.TrimSpace(name)), 2))
			browser.characters(1)
		}
		browser.send(enter(2, 1))
	}
	browser.leavesOutLists = true
}

func (browser *browser) loggedIn() []byte {
	browser.Helper()
	message := browser.next()
	if message.GetLoggedIn() == nil {
		browser.Fatalf("not logged in: %v %v", message.GetLoginRefused().GetReason(), message.GetGoodbye().GetReason())
	}
	return message.GetLoggedIn().GetToken()
}

func (browser *browser) refused(reason playv1alpha1.LoginRefused_Reason) uint32 {
	browser.Helper()
	message := browser.next()
	if message.GetLoginRefused() == nil || message.GetLoginRefused().GetReason() != reason {
		browser.Fatalf("want refused with %v, got %T with %v", reason, message.GetMessage(), message.GetLoginRefused().GetReason())
	}
	return message.GetLoginRefused().GetRetrySeconds()
}

// goodbye wants this goodbye, and then the end.
func (browser *browser) goodbye(reason playv1alpha1.Goodbye_Reason) {
	browser.Helper()
	message := browser.next()
	if message.GetGoodbye() == nil || message.GetGoodbye().GetReason() != reason {
		browser.Fatalf("want goodbye with %v, got %T with %v", reason, message.GetMessage(), message.GetGoodbye().GetReason())
	}
	if _, err := browser.read(); websocket.CloseStatus(err) != websocket.StatusNormalClosure && !errors.Is(err, io.EOF) {
		browser.Fatal("not closed in order:", err)
	}
}

// hello names what the server requires, and these features.
func hello(features ...playv1alpha1.Feature) *playv1alpha1.ClientMessage {
	features = append(slices.Clone(requiredFeatures), features...)
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Hello{Hello: &playv1alpha1.ClientHello{Features: features}}}
}

func login(name, password string) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Login{Login: &playv1alpha1.Login{Name: name, Password: password}}}
}

func resume(token []byte) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Resume{Resume: &playv1alpha1.Resume{Token: token}}}
}

func received() *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_TokenReceived{TokenReceived: &playv1alpha1.TokenReceived{}}}
}

func alive(number uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Alive{Alive: &playv1alpha1.Alive{Number: number}}}
}

func TestLoginCutAndComeBack(t *testing.T) { bothWays(t, testLoginCutAndComeBack) }

func testLoginCutAndComeBack(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	first := harness.connect()
	first.send(hello(0, 7, 7, 9_999)) // Unknown features are no problem.
	limits := first.next().GetHello().GetLimits()
	if limits.GetMaxMessageBytes() != 4096 || limits.GetLoginSeconds() != 10 || limits.GetSilenceSeconds() != 10 || limits.GetResumeSeconds() != 10 {
		t.Fatal(limits)
	}
	token := first.login(" ONE ")
	first.send(received())
	first.arrived(3)
	first.cut()
	harness.waitFor("the server notices the cut", func() bool { _, connected, _ := harness.server.sessions.Count(); return connected == 0 })

	second := harness.greeted()
	second.send(resume(token))
	next := second.loggedIn()
	if bytes.Equal(token, next) {
		t.Fatal("the token is not new")
	}
	// The answer may have been lost, so the token before still works, also
	// while the server believes in the other connection.
	third := harness.greeted()
	third.send(resume(token))
	newest := third.loggedIn()
	second.goodbye(playv1alpha1.Goodbye_REASON_TAKEN_OVER)
	third.send(received())
	third.send(alive(3)) // Not asked for: ignored.
	third.send(alive(4)) // Read only after the server has handled what came before.

	fourth := harness.greeted()
	harness.waitFor("the server knows that the token arrived", func() bool {
		return harness.metric(`atrinik_packets_total{direction="in",result="accepted"}`) == 11
	})
	for _, old := range [][]byte{token, next, make([]byte, 32)} {
		fourth.send(resume(old))
		fourth.refused(playv1alpha1.LoginRefused_REASON_TOKEN_ENDED)
	}
	fourth.send(resume(newest)) // After refusals the connection is still good.
	fourth.loggedIn()
	third.goodbye(playv1alpha1.Goodbye_REASON_TAKEN_OVER)
}

func TestComingBackTooLate(t *testing.T) { bothWays(t, testComingBackTooLate) }

func testComingBackTooLate(t *testing.T, way string) {
	harness := start(t, func(limits *Limits) { limits.Resume = time.Second }).over(way)
	browser := harness.greeted()
	token := browser.login("one")
	browser.cut()
	harness.waitFor("the character leaves", func() bool { present, _, _ := harness.server.sessions.Count(); return present == 0 })
	browser = harness.greeted()
	browser.send(resume(token))
	browser.refused(playv1alpha1.LoginRefused_REASON_TOKEN_ENDED)
	browser.login("one")
}

func TestLoginElsewhereTakesOver(t *testing.T) { bothWays(t, testLoginElsewhereTakesOver) }

func testLoginElsewhereTakesOver(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	first := harness.greeted()
	token := first.login("one")
	other := harness.greeted()
	other.login("two")
	second := harness.greeted()
	second.login("one")
	first.goodbye(playv1alpha1.Goodbye_REASON_TAKEN_OVER)
	third := harness.greeted()
	third.send(resume(token)) // The old page cannot take it back.
	third.refused(playv1alpha1.LoginRefused_REASON_TOKEN_ENDED)
	second.send(received())
	other.send(received())
	other.send(alive(1))
	if present, connected, _ := harness.server.sessions.Count(); present != 2 || connected != 2 {
		t.Fatal(present, connected)
	}
}

func TestManyLoginsWithOneAccountAtOnce(t *testing.T) {
	bothWays(t, testManyLoginsWithOneAccountAtOnce)
}

func testManyLoginsWithOneAccountAtOnce(t *testing.T, way string) {
	// Attempts count as failed until they are checked.
	harness := start(t, func(limits *Limits) { limits.FailedLoginsPerName, limits.FailedLoginsPerSource = 100, 100 }).over(way)
	var browsers []*browser
	for range 24 {
		browsers = append(browsers, harness.greeted())
	}
	var loggedIn, takenOver atomic.Int64
	var wait sync.WaitGroup
	for _, browser := range browsers {
		browser.send(login("one", testPassword))
		wait.Go(func() {
			for {
				message, err := browser.read()
				if err != nil {
					return
				}
				if message.GetLoggedIn() != nil {
					loggedIn.Add(1)
				}
				if refused := message.GetLoginRefused(); refused != nil {
					t.Error("refused:", refused.GetReason())
				}
				if message.GetGoodbye().GetReason() == playv1alpha1.Goodbye_REASON_TAKEN_OVER {
					takenOver.Add(1)
				}
			}
		})
	}
	harness.waitFor("one is left", func() bool {
		return loggedIn.Load() == int64(len(browsers)) && takenOver.Load() == int64(len(browsers)-1)
	})
	if present, connected, _ := harness.server.sessions.Count(); present != 1 || connected != 1 {
		t.Fatal(present, connected)
	}
	for _, browser := range browsers {
		browser.cut()
	}
	wait.Wait()
}

func TestWrongPasswords(t *testing.T) { bothWays(t, testWrongPasswords) }

func testWrongPasswords(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	first, second := harness.greeted(), harness.greeted()
	// Names that exist and names that do not get the same answers.
	for _, name := range []string{"one", "nobody"} {
		first.login("two") // A good login costs none of the attempts.
		first = harness.greeted()
		for attempt := range 5 {
			browser := []*browser{first, second}[attempt%2] // Another connection does not help.
			spelling := []string{name, strings.ToUpper(name), " " + name}[attempt%3]
			browser.send(login(spelling, "wrong"))
			if wait := browser.refused(playv1alpha1.LoginRefused_REASON_WRONG_NAME_OR_PASSWORD); wait != 0 {
				t.Fatal(wait)
			}
		}
		checks := harness.fake.checks.Load()
		first.send(login(name, testPassword))
		if wait := first.refused(playv1alpha1.LoginRefused_REASON_TOO_MANY_ATTEMPTS); wait < 1 || wait > 12 {
			t.Fatal(wait)
		}
		if harness.fake.checks.Load() != checks {
			t.Fatal("the password was checked beyond the limit")
		}
	}
}

func TestFailedLoginsFromOneAddressAtOnce(t *testing.T) {
	bothWays(t, testFailedLoginsFromOneAddressAtOnce)
}

func testFailedLoginsFromOneAddressAtOnce(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	begun := time.Now()
	var denied, limited atomic.Int64
	var wait sync.WaitGroup
	for index := range 40 {
		browser := harness.greeted()
		wait.Go(func() {
			data, _ := play.EncodeClient(login(fmt.Sprint("nobody", index), "wrong"), play.MinimumClientMessageBytes)
			if err := browser.sendBytes(websocket.MessageBinary, data); err != nil {
				t.Error(err)
				return
			}
			message, err := browser.read()
			if err != nil {
				t.Error(err)
				return
			}
			switch message.GetLoginRefused().GetReason() {
			case playv1alpha1.LoginRefused_REASON_WRONG_NAME_OR_PASSWORD:
				denied.Add(1)
			case playv1alpha1.LoginRefused_REASON_TOO_MANY_ATTEMPTS:
				limited.Add(1)
			}
		})
	}
	wait.Wait()
	// One more every three seconds, if this computer is that slow.
	if more := int64(time.Since(begun)/(3*time.Second)) + 1; denied.Load() < 20 || denied.Load() > 20+more || denied.Load()+limited.Load() != 40 {
		t.Fatalf("%d checked, %d limited", denied.Load(), limited.Load())
	}
}

func TestTroubleWithAccountsIsNoWrongPassword(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.FailedLoginsPerName, limits.FailedLoginsPerSource = 1, 1 })
	browser := harness.greeted()
	for range 3 { // None of these counts as a failed login.
		browser.send(login("busy", testPassword))
		if wait := browser.refused(playv1alpha1.LoginRefused_REASON_TOO_MANY_ATTEMPTS); wait != 5 {
			t.Fatal(wait)
		}
		browser.send(login("error", testPassword))
		browser.refused(playv1alpha1.LoginRefused_REASON_UNSPECIFIED)
	}
	browser.login("one")
}

func TestBadMessages(t *testing.T) { bothWays(t, testBadMessages) }

func testBadMessages(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	bystander := harness.greeted()
	bystander.login("three")
	encode := func(message *playv1alpha1.ClientMessage) []byte {
		data, err := play.EncodeClient(message, play.MinimumClientMessageBytes)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	// A field that nobody knows, as long as wanted.
	padding := func(length int) []byte {
		data := protowire.AppendTag(nil, 1000, protowire.BytesType)
		return protowire.AppendBytes(data, make([]byte, length-len(data)-protowire.SizeVarint(uint64(length))))
	}
	for name, test := range map[string]struct {
		state string
		data  []byte
		text  bool
	}{
		"login before hello":          {"new", encode(login("one", testPassword)), false},
		"unknown kind before hello":   {"new", padding(100), false},
		"nothing":                     {"new", nil, false},
		"damaged hello":               {"new", []byte{0x0a, 0x7f, 1}, false},
		"text":                        {"new", encode(hello()), true},
		"too large before hello":      {"new", append(encode(hello()), padding(4095)...), false},
		"second hello":                {"greeted", encode(hello()), false},
		"token received before login": {"greeted", encode(received()), false},
		"damaged":                     {"greeted", bytes.Repeat([]byte{0xff}, 100), false},
		"cut off":                     {"greeted", encode(login("one", testPassword))[:9], false},
		"too large":                   {"greeted", padding(4097), false},
		"huge":                        {"greeted", padding(1 << 20), false},
		"short token":                 {"greeted", []byte{0x1a, 3, 0x0a, 1, 0}, false},
		"empty name":                  {"greeted", []byte{0x12, 3, 0x12, 1, 'x'}, false},
		"login twice":                 {"playing", encode(login("one", testPassword)), false},
		"resume while playing":        {"playing", encode(resume(make([]byte, 32))), false},
		"token received twice":        {"received", encode(received()), false},
	} {
		t.Run(name, func(t *testing.T) {
			if test.text && way == overTransport {
				t.Skip("there is no text")
			}
			own := *harness
			own.T = t
			browser := own.connect()
			if test.state != "new" {
				browser.send(hello())
				browser.next()
				browser.leavesOutLists = true
			}
			if test.state == "playing" || test.state == "received" {
				browser.login("one")
			}
			if test.state == "received" {
				browser.send(received())
			}
			kind := websocket.MessageBinary
			if test.text {
				kind = websocket.MessageText
			}
			// Of a huge message the server does not wait for the rest.
			go func() { _ = browser.sendBytes(kind, test.data) }()
			browser.goodbyeOrCut(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
		})
	}
	largest := harness.greeted()
	if err := largest.sendBytes(websocket.MessageBinary, padding(4096)); err != nil { // Unknown, and just small enough.
		t.Fatal(err)
	}
	largest.login("two")
	bystander.send(received())
	if present, connected, _ := harness.server.sessions.Count(); connected != 2 || present < 2 {
		t.Fatal(present, connected)
	}
}

// While the server waits for the world, a bad message still gets its goodbye.
func TestBadMessageWhileEntering(t *testing.T) { bothWays(t, testBadMessageWhileEntering) }

func testBadMessageWhileEntering(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	for range 5 {
		browser := harness.greeted()
		browser.plays = false
		browser.login("one")
		browser.send(makeCharacter(1, "Someone", 2))
		browser.send(enter(2, 1))
		if err := browser.sendBytes(websocket.MessageBinary, []byte{0xff, 0xff, 0xff}); err != nil {
			t.Fatal(err)
		}
		var message *playv1alpha1.ServerMessage
		for message.GetGoodbye() == nil {
			message = browser.next()
		}
		if reason := message.GetGoodbye().GetReason(); reason != playv1alpha1.Goodbye_REASON_BAD_MESSAGE {
			t.Fatal(reason)
		}
	}
}

// goodbyeOrCut wants the goodbye, and does not mind how the line ends after it.
func (browser *browser) goodbyeOrCut(reason playv1alpha1.Goodbye_Reason) {
	browser.Helper()
	if message := browser.next(); message.GetGoodbye().GetReason() != reason {
		browser.Fatalf("got %T with %v", message.GetMessage(), message.GetGoodbye().GetReason())
	}
	for {
		if _, err := browser.read(); err != nil {
			return
		}
	}
}

func TestFloods(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.MessagesPerSecond = 1 })
	browser := harness.greeted()
	browser.login("one")
	go func() {
		data, _ := play.EncodeClient(alive(1), play.MinimumClientMessageBytes)
		for browser.sendBytes(websocket.MessageBinary, data) == nil {
		}
	}()
	browser.goodbyeOrCut(playv1alpha1.Goodbye_REASON_TOO_MANY_MESSAGES)

	// Pings are answered by the library, so they are counted too.
	pinging := harness.greeted()
	go func() {
		for {
			if _, err := pinging.read(); err != nil {
				return
			}
		}
	}()
	pings := 0
	for ; pings < 1_000; pings++ {
		ctx, cancel := context.WithTimeout(context.Background(), longTime)
		err := pinging.socket.Ping(ctx)
		cancel()
		if err != nil {
			break
		}
	}
	if pings < 30 || pings > 45 {
		t.Fatalf("ended after %d pings", pings)
	}
	harness.waitFor("both are counted", func() bool {
		return harness.metric(`atrinik_connections_ended_total{reason="too-many-messages",way="websocket"}`) == 2
	})
}

func TestTooManyConnections(t *testing.T) { bothWays(t, testTooManyConnections) }

func testTooManyConnections(t *testing.T, way string) {
	for name, test := range map[string]struct {
		change func(*Limits)
		login  bool
		metric string
	}{
		"in all":      {func(limits *Limits) { limits.Connections = 3 }, true, "connections"},
		"one address": {func(limits *Limits) { limits.ConnectionsPerAddress = 3 }, true, "connections-per-address"},
		"waiting":     {func(limits *Limits) { limits.WaitingPerAddress = 3 }, false, "waiting-per-address"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			harness := start(t, test.change).over(way)
			var browsers []*browser
			for index := range 3 {
				browser := harness.greeted()
				if test.login {
					browser.login([]string{"one", "two", "three"}[index])
				}
				browsers = append(browsers, browser)
			}
			harness.connect().goodbye(playv1alpha1.Goodbye_REASON_SERVER_FULL)
			if harness.metric(`atrinik_limits_reached_total{limit="`+test.metric+`"}`) != 1 {
				t.Fatal("not counted")
			}
			if test.login {
				browsers[0].cut()
				harness.waitFor("there is room", func() bool { return harness.server.connections.Count() == 2 })
			} else {
				browsers[0].login("one") // It no longer waits.
			}
			harness.greeted()
		})
	}
}

func TestSocketsThatSayNothing(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.ConnectionsPerAddress = 1 })
	var sockets []net.Conn
	for range 1 + spareAddressConnections + 1 {
		socket, err := net.Dial("tcp", harness.address)
		if err != nil {
			t.Fatal(err)
		}
		defer socket.Close()
		sockets = append(sockets, socket)
	}
	last := sockets[len(sockets)-1]
	_ = last.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := last.Read(make([]byte, 1)); err == nil || errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
		t.Fatal("one too many was not closed at once:", err)
	}
	// The others are closed when no request comes.
	_ = sockets[0].SetReadDeadline(time.Now().Add(longTime))
	if _, err := io.ReadAll(sockets[0]); isTimeout(err) {
		t.Fatal("a silent socket stays")
	}
	harness.waitFor("they are gone", func() bool { return harness.server.sockets.Count() == 0 })
}

func isTimeout(err error) bool {
	var timeout net.Error
	return errors.As(err, &timeout) && timeout.Timeout()
}

func TestTimes(t *testing.T) { bothWays(t, testTimes) }

func testTimes(t *testing.T, way string) {
	t.Run("no hello", func(t *testing.T) {
		t.Parallel()
		start(t, func(limits *Limits) { limits.Login = time.Second }).over(way).connect().goodbye(playv1alpha1.Goodbye_REASON_LOGIN_TIMEOUT)
	})
	t.Run("no login", func(t *testing.T) {
		t.Parallel()
		harness := start(t, func(limits *Limits) { limits.Login = time.Second }).over(way)
		browser, player := harness.greeted(), harness.greeted()
		player.login("one")
		browser.goodbye(playv1alpha1.Goodbye_REASON_LOGIN_TIMEOUT)
		player.send(received()) // Who is logged in stays.
	})
	t.Run("silence", func(t *testing.T) {
		t.Parallel()
		harness := start(t, func(limits *Limits) { limits.Silence, limits.AliveEvery = time.Second, 200*time.Millisecond }).over(way)
		quiet, answering := harness.greeted(), harness.greeted()
		begun, checks := time.Now(), 0 // Before the last message, which can take a while on a busy computer.
		quiet.login("one")
		answering.login("two")
		go func() {
			for {
				message, err := answering.read()
				if err != nil {
					return
				}
				data, _ := play.EncodeClient(alive(message.GetAliveCheck().GetNumber()), play.MinimumClientMessageBytes)
				_ = answering.sendBytes(websocket.MessageBinary, data)
			}
		}()
		for {
			message, err := quiet.read()
			if err != nil || time.Since(begun) > longTime {
				break
			}
			if message.GetAliveCheck() != nil {
				checks++
			}
		}
		if took := time.Since(begun); took < 900*time.Millisecond || took > 5*time.Second || checks < 3 {
			t.Fatalf("ended after %v and %d checks", took, checks)
		}
		harness.waitFor("only the answering one is left", func() bool { _, connected, _ := harness.server.sessions.Count(); return connected == 1 })
		time.Sleep(1200 * time.Millisecond)
		if _, connected, _ := harness.server.sessions.Count(); connected != 1 {
			t.Fatal("an answering connection ended")
		}
	})
}

func TestOnlyKnownPagesMayConnect(t *testing.T) { bothWays(t, testOnlyKnownPagesMayConnect) }

func testOnlyKnownPagesMayConnect(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	for _, origin := range []string{"", "null", "http://other.example", "https://page.example", "http://page.example:81", "http://page.example.evil.example", "http://" + harness.address} {
		browser, response, err := harness.dialAny(origin)
		if err == nil {
			browser.cut()
			t.Fatalf("%q may connect", origin)
		}
		if response == nil || response.StatusCode != http.StatusForbidden {
			t.Fatal(origin, err)
		}
	}
	for path, status := range map[string]int{"/": 404, "/v1/play/": 404, "/v1/play": 403} {
		response, err := http.Get("http://" + harness.address + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != status {
			t.Fatal(path, response.StatusCode)
		}
	}
}

func TestRefusesToListenForOthers(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := New(Options{Limits: testLimits(), Metrics: observability.DefaultRegistry()}).Serve(listener); err == nil {
		t.Fatal("listens without encryption for other computers")
	}
	// Not even with WebTransport, which is always encrypted: anybody could
	// have made its certificate.
	own, err := ownCertificate()
	if err != nil {
		t.Fatal(err)
	}
	here := listen(t, "127.0.0.1:0")
	defer here.Close()
	packets, err := net.ListenPacket("udp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer packets.Close()
	for _, webTransport := range []*WebTransport{nil, {Certificate: own.Get, Fingerprints: own.Fingerprints}} {
		if err := New(Options{Limits: testLimits(), WebTransport: webTransport, Metrics: observability.DefaultRegistry()}).Serve(here, packets); err == nil {
			t.Fatal("listens for other computers")
		}
	}
}

func TestShutdown(t *testing.T) { bothWays(t, testShutdown) }

func testShutdown(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	playing, waiting, checking := harness.greeted(), harness.greeted(), harness.greeted()
	playing.login("one")
	checking.send(login("slow", testPassword)) // Its password check never ends by itself.
	harness.waitFor("the check runs", func() bool { return harness.fake.checks.Load() == 2 })
	ctx, cancel := context.WithTimeout(context.Background(), longTime)
	defer cancel()
	if err := harness.server.StopAdmission(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := harness.dialAny(testOrigin); err == nil {
		t.Fatal("still open")
	}
	drained := make(chan error, 1)
	go func() { drained <- harness.server.Drain(ctx) }()
	playing.goodbye(playv1alpha1.Goodbye_REASON_SHUTTING_DOWN)
	waiting.goodbye(playv1alpha1.Goodbye_REASON_SHUTTING_DOWN)
	if err := <-drained; err != nil {
		t.Fatal(err)
	}
}

func TestSecretsStayInside(t *testing.T) { bothWays(t, testSecretsStayInside) }

func testSecretsStayInside(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	first := harness.greeted()
	token := first.login("one")
	second := harness.greeted()
	second.send(login("error", testPassword))
	second.refused(playv1alpha1.LoginRefused_REASON_UNSPECIFIED)
	second.send(login("panic", testPassword)) // Ends this connection only.
	if _, err := second.read(); err == nil {
		t.Fatal("the connection survived")
	}
	first.send(received())
	harness.waitFor("the log has it", func() bool { return strings.Contains(harness.log.String(), "connection.panic") })
	if !strings.Contains(harness.log.String(), `"diagnostic-id":"server_test.go:`) {
		t.Fatal("the log does not say where:", harness.log.String())
	}
	metrics, err := harness.server.options.Metrics.OpenMetrics(1 << 18)
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(harness.address)
	for _, secret := range []string{testPassword, string(token), fmt.Sprintf("%x", token), `"one"`, "disk of", "mistake with", host, port} {
		if strings.Contains(harness.log.String(), secret) || strings.Contains(string(metrics), secret) {
			t.Fatalf("%q is in the log or the metrics", secret)
		}
	}
}

// Everything at once, for the race detector; and nothing stays behind.
func TestChurn(t *testing.T) {
	before := runtime.NumGoroutine()
	t.Run("run", func(t *testing.T) {
		harness := start(t, func(limits *Limits) { limits.FailedLoginsPerName, limits.FailedLoginsPerSource = 1_000, 1_000 })
		var wait sync.WaitGroup
		for worker := range 12 {
			wait.Go(func() {
				var token []byte
				for round := range 25 {
					harness := *harness
					harness.way = []string{overSocket, overTransport}[(worker+round/2)%2]
					browser, _, err := harness.dialAny(testOrigin)
					if err != nil {
						t.Error(err)
						return
					}
					way := login([]string{"one", "two", "three", "nobody"}[(worker+round)%4], testPassword)
					if token != nil && round%2 == 1 {
						way = resume(token)
					}
					for _, message := range []*playv1alpha1.ClientMessage{hello(), way} {
						data, _ := play.EncodeClient(message, play.MinimumClientMessageBytes)
						_ = browser.sendBytes(websocket.MessageBinary, data)
					}
					for range 2 {
						if message, err := browser.read(); err == nil && message.GetLoggedIn() != nil {
							token = message.GetLoggedIn().GetToken()
						}
					}
					if round%3 == 0 {
						browser.close()
					}
					browser.cut()
				}
			})
		}
		wait.Wait()
		harness.waitFor("all have ended", func() bool { return harness.server.connections.Count() == 0 && harness.server.sockets.Count() == 0 })
		if _, connected, _ := harness.server.sessions.Count(); connected != 0 {
			t.Fatal("a cut connection still plays")
		}
	})
	for deadline := time.Now().Add(longTime); runtime.NumGoroutine() > before; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines before, %d after", before, runtime.NumGoroutine())
		}
	}
}
