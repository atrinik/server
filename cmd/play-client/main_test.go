package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/accounts"
	"github.com/atrinik/server/internal/certificate"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/observability"
	"github.com/atrinik/server/internal/playserver"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/weather"
	"github.com/atrinik/server/internal/world"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

// listenOnBoth opens a TCP and a UDP port with the same number. A free one of
// TCP can be taken for UDP, and Windows keeps whole ranges of them for itself.
func listenOnBoth(t *testing.T) (net.Listener, net.PacketConn) {
	t.Helper()
	for range 100 {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		if packets, err := net.ListenPacket("udp", listener.Addr().String()); err == nil {
			return listener, packets
		}
		defer listener.Close() // Only later, so that the next one is another.
	}
	t.Fatal("no port is free for both")
	return nil, nil
}

// The real accounts, the real server and the real client together.
func TestLogInCutTheLineAndComeBack(t *testing.T) {
	t.Parallel()
	store, err := accounts.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, name := range []string{"someone", "slow", "watcher", "walker"} {
		err := store.Add(t.Context(), name, "a long password")
		account, wrong := store.Authenticate(t.Context(), name, "a long password")
		_, missing := store.MakeCharacter(t.Context(), account, "The "+name, "human_male", nil)
		if err := errors.Join(err, wrong, missing); err != nil {
			t.Fatal(err)
		}
	}
	town, err := world.Load(t.Context(), "../../internal/world/testdata/town.twpack")
	if err != nil {
		t.Fatal(err)
	}
	listener, packets := listenOnBoth(t)
	var log bytes.Buffer
	logger, err := observability.NewLogger(&log, "json")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	own, err := certificate.NewOwn()
	if err != nil {
		t.Fatal(err)
	}
	saver := saving.New(saving.Options{Store: store, Reported: func(saving.Report) {}, Working: func(bool) {}})
	go saver.Run(t.Context())
	running := game.New(game.Options{World: town, Save: saver.Take})
	go running.Run(t.Context())
	server := playserver.New(playserver.Options{
		Accounts: store, Saver: saver, World: town, Game: running, Logger: logger, Metrics: observability.DefaultRegistry(), Origins: []string{"http://" + address},
		WebTransport: &playserver.WebTransport{Certificate: own.Get, Fingerprints: own.Fingerprints},
		Limits: playserver.Limits{
			Connections: 10, ConnectionsPerAddress: 10, WaitingPerAddress: 10, FailedLoginsPerName: 5, FailedLoginsPerSource: 20,
			MessageBytes: 4096, MessagesPerSecond: 20, MessageBurst: 40, StepsPerSecond: 40, StepBurst: 80, Login: 10 * time.Second, Silence: 10 * time.Second,
			AliveEvery: time.Second, Write: 10 * time.Second, Resume: 10 * time.Second,
			PieceRequests: 500, PieceRequestsPerSecond: 50,
		},
	})
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener, packets) }()

	try := func(input string, arguments ...string) (string, error) {
		var output bytes.Buffer
		input = strings.Replace(input, "\n", "\nenter 1\n", 1) // after the password
		err := run(append([]string{"-server", "ws://" + address + playserver.Path}, arguments...), strings.NewReader(input), &output, &output)
		return output.String(), err
	}
	for _, way := range []string{overSocket, overTransport} {
		output, err := try("a long password\ncut\nback\nback\nquit\n", "-name", "Someone", "-way", way)
		if err != nil || strings.Count(output, "Back again") != 2 {
			t.Fatal(way, output, err)
		}
	}
	output, err := try("a long password\ncut\nback\nback\nquit\n", "-name", "Someone")
	if err != nil || strings.Count(output, "Back again") != 2 ||
		!strings.Contains(output, `You are in "Test Town": overworld, level 0, tile 36,1651. The music is "calm.ogg".`) ||
		strings.Count(output, "Fetched 3 pieces") != 1 || strings.Count(output, "Fetched 0 pieces") != 2 {
		t.Fatal(output, err)
	}
	// Through the door, round the wall, past the pad on the straight way, and then
	// over it into another plane.
	output, err = try("a long password\ngo 36 1657\ngo 38 1654\ngo nowhere\nuse\ngo 44 1651\ngo 52 1651\ngo 48 1651\nlook\ngo 34 1634\ngo 42 1658\ngo 38 1658\nuse\nquit\n", "-name", "someone")
	if err != nil || !strings.Contains(output, "tile 36,1657") || !strings.Contains(output, "tile 52,1651") || !strings.Contains(output, "there is no way that you can see") ||
		!strings.Contains(output, "Type go and a tile") || !strings.Contains(output, "Nothing happens") ||
		!strings.Contains(output, "An exit took you along") || !strings.Contains(output, "hall, level 0, tile 37,1637") ||
		!strings.Contains(output, "The server corrected 0 of them") {
		t.Fatal(output, err)
	}
	// Also over a slow line. After an exit to another plane a browser knows the
	// tiles there only later, so corrections there do not count.
	slow := delay(t, address, 60*time.Millisecond)
	late, err := try("a long password\ngo 36 1657\ngo 36 1651\ngo 36 1657\nquit\n", "-name", "slow", "-server", "ws://"+slow+playserver.Path, "-origin", "http://"+address)
	for _, output := range []string{output, late} {
		clean, corrected := 0, 0
		for line := range strings.Lines(output) {
			// A step can be on its way while an exit leads to another plane.
			if strings.Contains(line, "corrected ") && !strings.Contains(line, "An exit took you along") {
				if strings.Contains(line, "corrected 0 of them") {
					clean++
				} else {
					corrected++
				}
			}
		}
		if err != nil || clean < 3 || corrected > 0 {
			t.Fatal(output, err)
		}
	}
	// Two people meet: one watches the other walk away and come back.
	watching := make(chan string)
	go func() {
		output, err := try("a long password\ngo 37 1649\ngo 36 1649\ngo 34 1649\ngo 36 1649\ngo 34 1649\ngo 36 1649\ngo 34 1649\nquit\n", "-name", "watcher")
		watching <- fmt.Sprint(output, err)
	}()
	output, err = try("a long password\ngo 40 1651\ngo 36 1651\nquit\n", "-name", "walker")
	if watched := <-watching; err != nil || !strings.Contains(output, "is here: tile") ||
		!strings.Contains(watched, "is here: tile") || !strings.Contains(watched, "walks past tile") {
		t.Fatal(output, watched, err)
	}
	for name, arguments := range map[string][]string{
		"WRONG_NAME_OR_PASSWORD": {"-name", "nobody"},
		"does not let this page": {"-name", "someone", "-origin", "http://other.example"},
		"use wss://":             {"-name", "someone", "-server", "ws://192.0.2.1/v1/play"},
		"must start with":        {"-name", "someone", "-server", "http://127.0.0.1/"},
		"usage":                  {},
	} {
		if output, err := try("a long password\n", arguments...); err == nil || !strings.Contains(err.Error(), name) || strings.Contains(output+err.Error(), "a long password") {
			t.Fatal(name, output, err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.StopAdmission(ctx); err != nil {
		t.Fatal(err)
	}
	if err := server.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}

// serveOnce runs a server with this state until stop is called, which waits
// until everything is saved. New characters begin in Brynknot.
func serveOnce(t *testing.T, state, pack string, log *bytes.Buffer) (address string, store *accounts.Store, stop func()) {
	t.Helper()
	return serveFrom(t, state, pack, world.Brynknot(), log)
}

// loaded has the worlds of all tests by their pack and beginning. Nothing changes
// a world, and a big one takes seconds.
var loaded sync.Map

func loadOnce(pack string, beginning *twpiece.Tile) (*world.World, error) {
	key := fmt.Sprint(pack, beginning)
	if known, ok := loaded.Load(key); ok {
		return known.(*world.World), nil
	}
	town, err := world.LoadFrom(context.Background(), pack, beginning)
	if err == nil {
		loaded.Store(key, town)
	}
	return town, err
}

// serveFrom is serveOnce, but new characters begin elsewhere.
func serveFrom(t *testing.T, state, pack string, beginning *twpiece.Tile, log io.Writer) (address string, store *accounts.Store, stop func()) {
	t.Helper()
	store, err := accounts.Open(t.Context(), state)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pack, "/") {
		pack = "../../internal/world/testdata/" + pack + ".twpack"
	}
	town, err := loadOnce(pack, beginning)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	logger, err := observability.NewLogger(log, "json")
	if err != nil {
		t.Fatal(err)
	}
	address = listener.Addr().String()
	saver := saving.New(saving.Options{Store: store, Reported: func(saving.Report) {}, Working: func(bool) {}})
	saves, stopSaves := context.WithCancel(context.Background())
	loop, stopLoop := context.WithCancel(context.Background())
	var sky *weather.Sky
	if calendar := town.Calendar(town.Start().Plane); calendar != nil {
		// It snows in the village, and lies deep in the mountains. The real world has
		// neither, and its own weather.
		depth := uint8(90)
		var forced []weather.Forced
		if slices.ContainsFunc(town.WeatherAreas(), func(area weather.Area) bool { return area.ID == "village" }) {
			forced = []weather.Forced{{Area: "village", Strengths: [weather.Wind]uint8{0, 100, 0}}, {Area: "mountains", Strengths: [weather.Wind]uint8{0, 60, 80}, Depth: &depth}}
		}
		sky, err = weather.New(town.WeatherAreas(), weather.Secret{}, calendar.When(weather.Date{Year: 3, Month: 1, Day: 5, Hour: 12}), forced)
		if err != nil {
			t.Fatal(err)
		}
	}
	running := game.New(game.Options{World: town, Sky: sky, Save: saver.Take})
	server := playserver.New(playserver.Options{
		Accounts: store, Saver: saver, World: town, Game: running, Logger: logger, Metrics: observability.DefaultRegistry(), Origins: []string{"http://" + address},
		Limits: playserver.Limits{
			Connections: 10, ConnectionsPerAddress: 10, WaitingPerAddress: 10, FailedLoginsPerName: 20, FailedLoginsPerSource: 20,
			MessageBytes: 4096, MessagesPerSecond: 20, MessageBurst: 40, StepsPerSecond: 40, StepBurst: 80, Login: 10 * time.Second, Silence: 10 * time.Second,
			AliveEvery: time.Second, Write: 10 * time.Second, Resume: 10 * time.Second,
			PieceRequests: 500, PieceRequestsPerSecond: 50,
		},
	})
	var all sync.WaitGroup
	all.Go(func() { saver.Run(saves) })
	ended, served := make(chan struct{}), make(chan error, 1)
	go func() {
		defer close(ended)
		running.Run(loop)
	}()
	go func() { served <- server.Serve(listener) }()
	return address, store, func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := errors.Join(server.StopAdmission(ctx), server.Drain(ctx), <-served)
		stopLoop()
		<-ended
		err = errors.Join(err, saver.Finish(ctx))
		stopSaves()
		all.Wait()
		if err := errors.Join(err, store.Close()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRegisterMakeRestartAndStandThere(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	var log bytes.Buffer
	address, store, stop := serveOnce(t, state, "town", &log)
	code, err := store.AddInvite(t.Context(), 1, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var said strings.Builder
	try := func(input string, arguments ...string) (string, error) {
		var output bytes.Buffer
		err := run(append([]string{"-server", "ws://" + address + playserver.Path, "-name", "my login"}, arguments...), strings.NewReader(input), &output, &output)
		said.WriteString(output.String())
		return output.String(), err
	}
	wants := func(output string, err error, all ...string) {
		t.Helper()
		if err != nil {
			t.Fatal(output, err)
		}
		for _, want := range all {
			_, rest, found := strings.Cut(output, want)
			if !found {
				t.Fatalf("no %q in %s", want, output)
			}
			output = rest
		}
	}
	if _, err := try("0000-0000-0000-0000\na long password\n", "-register"); err == nil || !strings.Contains(err.Error(), "WRONG_INVITE") {
		t.Fatal(err)
	}
	output, err := try(code+"\na long password\ngo 36 1657\nenter 1\nmake 1 Mira Test\nmake 1 mira test\nenter 1\nmake 1 Other\ngo 36 1657\nquit\n", "-register")
	wants(output, err, "You have no characters yet.", "Looks for a new one: 1 dwarf female, 2 human male.", "You stay here", "refused: REASON_UNSPECIFIED",
		`1: Mira Test, dwarf female, in "Test Town"`, "refused: REASON_NAME_TAKEN", "tile 36,1651", "leave the world first", "tile 36,1657")
	stop()

	address, _, stop = serveOnce(t, state, "town", &log)
	output, err = try("a long password\nenter 1\ngo 38 1657\nleave\nmake 2 Second One\nenter 2\ncut\nback\nleave\nenter 1\ngo 36 1657\nquit\n")
	wants(output, err, "1: Mira Test", "tile 36,1657", "tile 38,1657", "1: Mira Test", "2: Second One, human male", "tile 36,1651", "Back again", "tile 36,1651", "tile 38,1657", "corrected 0 of them", "tile 36,1657")
	if _, err := try("a long password\nquit\n", "-name", "nobody"); err == nil {
		t.Fatal("somebody else")
	}
	stop()
	for _, secret := range []string{code, strings.ReplaceAll(code, "-", ""), "a long password", "my login", "Mira"} {
		if strings.Contains(log.String(), secret) || secret != "Mira" && strings.Contains(said.String(), secret) {
			t.Fatal("was told or logged:", secret)
		}
	}
}

func TestTrustOnlyTheAnnouncedCertificate(t *testing.T) {
	t.Parallel()
	own, err := certificate.NewOwn()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := quic.ListenAddr("127.0.0.2:0", &tls.Config{GetCertificate: own.Get, NextProtos: []string{http3.NextProtoH3}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address := listener.Addr().String()
	announced := own.Fingerprints()
	known := []string{hex.EncodeToString(announced[1][:]), hex.EncodeToString(announced[0][:])}
	trusted, err := trustOnly(t.Context(), address, known)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := quic.DialAddr(t.Context(), address, trusted, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.CloseWithError(0, "")
	if _, err := trustOnly(t.Context(), address, known[:1]); !errors.Is(err, errOtherCertificate) {
		t.Fatal(err)
	}
}

// delay passes connections on to an address, with a delay both ways.
func delay(t *testing.T, address string, by time.Duration) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	type part struct {
		due  time.Time
		data []byte
	}
	pass := func(from, to net.Conn) {
		parts := make(chan part, 10_000)
		go func() {
			defer to.Close()
			for part := range parts {
				time.Sleep(time.Until(part.due))
				if _, err := to.Write(part.data); err != nil {
					return
				}
			}
		}()
		defer close(parts)
		for {
			data := make([]byte, 64<<10)
			count, err := from.Read(data)
			if err != nil {
				return
			}
			parts <- part{time.Now().Add(by), data[:count]}
		}
	}
	go func() {
		for {
			near, err := listener.Accept()
			if err != nil {
				return
			}
			far, err := net.Dial("tcp", address)
			if err != nil {
				near.Close()
				return
			}
			go pass(near, far)
			go pass(far, near)
		}
	}()
	return listener.Addr().String()
}

// numberOf finds the number before some text.
func numberOf(t *testing.T, output, text string) string {
	t.Helper()
	for line := range strings.Lines(output) {
		if number, rest, found := strings.Cut(strings.TrimSpace(line), ": "); found && strings.HasPrefix(rest, text) {
			return number
		}
	}
	t.Fatalf("no %q in %s", text, output)
	return ""
}

// This is what somebody can do with items, also after the server has started
// again.
func TestItemsStayWithTheirOwner(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	var log bytes.Buffer
	address, store, stop := serveOnce(t, state, "items", &log)
	if err := store.Add(t.Context(), "carrier", "a long password"); err != nil {
		t.Fatal(err)
	}
	try := func(input string) string {
		t.Helper()
		var output bytes.Buffer
		if err := run([]string{"-server", "ws://" + address + playserver.Path, "-name", "carrier"}, strings.NewReader("a long password\n"+input+"quit\n"), &output, &output); err != nil {
			t.Fatal(output.String(), err)
		}
		return output.String()
	}
	look := try("make 1 Mira\nenter 1\nthings\nitems\nhelp\ntake\nput 1\nclose\nwear 1 tail\nbag 1\n")
	for _, want := range []string{"nothing is open", `"tail" is not known`, "type help", "takeall THING"} {
		if !strings.Contains(look, want) {
			t.Fatal(want, look)
		}
	}
	// The first numbers of things and items are the same each time.
	apples, chest := numberOf(t, look, "item 3 apple"), numberOf(t, look, "chest chest at tile 35,1651")
	inside := try("enter 1\nopen " + chest + "\ntakeall " + chest + "\ntake " + apples + " 2\ntake 9999\n")
	if !strings.Contains(inside, "REASON_GONE") || !strings.Contains(inside, "5 apples") {
		t.Fatal(inside)
	}
	list := try("enter 1\nitems\n")
	sword, helmet := numberOf(t, list, "sword ("), numberOf(t, list, "helmet (")
	did := try("enter 1\nwear " + sword + "\nexamine " + sword + "\nopen " + chest + "\nput " + helmet + "\nput " + sword + "\ndropmoney 3\n")
	if strings.Count(did, "Done.") != 6 || !strings.Contains(did, "worn: ") || !strings.Contains(did, "Worth 100 copper") {
		t.Fatal(did)
	}
	back := try("enter 1\nopen " + chest + "\nitems\n")
	if back = try("enter 1\nopen " + chest + "\nget " + numberOf(t, back, "sword (") + "\n"); !strings.Contains(back, "Done.") {
		t.Fatal(back)
	}
	try("enter 1\nwear " + numberOf(t, try("enter 1\nitems\n"), "sword (") + "\n")
	stop()
	address, _, stop = serveOnce(t, state, "items", &log)
	again := try("enter 1\nitems\n")
	stop()
	if strings.Contains(again, "helmet") || !strings.Contains(again, "You carry 4 copper") || !strings.Contains(again, "5 apples") ||
		!strings.Contains(again, "sword (") || strings.Count(again, "worn: ") != 1 {
		t.Fatal(again)
	}
}

// What is carried comes after what is in sight. Whoever asks in between gets
// all of it, and not what a client without it knows.
func TestItemsAreShownOnceAllAreTold(t *testing.T) {
	t.Parallel()
	inventory := func(isStart, hasMore bool, id uint32, name string) *playv1alpha1.ServerMessage {
		return &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Inventory{Inventory: &playv1alpha1.Inventory{
			IsStart: isStart, HasMore: hasMore, Items: []*playv1alpha1.Item{{Id: id, Name: name, Count: 1}},
		}}}
	}
	var output bytes.Buffer
	client := &client{output: &output, ended: make(chan struct{})}
	client.news = make(chan struct{}, 1)
	client.forget()
	client.carried, client.serverHasItems, client.arrived = make(map[uint32]*playv1alpha1.Item), true, &playv1alpha1.Arrived{}
	shown := make(chan error, 1)
	show := func() {
		_, err := client.handle([]string{"items"})
		shown <- err
	}
	isWaiting := func() {
		t.Helper()
		select {
		case err := <-shown:
			t.Fatal("not all is told yet:", output.String(), err)
		case <-time.After(50 * time.Millisecond):
		}
	}
	go show()
	isWaiting()
	client.hear(inventory(true, true, 1, "sword"))
	isWaiting()
	client.hear(inventory(false, false, 2, "helmet"))
	if err := <-shown; err != nil || !strings.Contains(output.String(), "2 items") {
		t.Fatal(output.String(), err)
	}
	// A large change comes in parts as well.
	client.hear(inventory(false, true, 3, "axe"))
	go show()
	isWaiting()
	client.hear(inventory(false, false, 4, "shield"))
	if err := <-shown; err != nil || !strings.Contains(output.String(), "4 items") {
		t.Fatal(output.String(), err)
	}
	// The next character has a list of its own.
	client.hear(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Characters{Characters: &playv1alpha1.Characters{}}})
	client.arrived = &playv1alpha1.Arrived{}
	go show()
	isWaiting()
	close(client.ended)
	if err := <-shown; !errors.Is(err, errBroke) {
		t.Fatal(err)
	}
}

// heard can be read while the client writes.
type heard struct {
	mu   sync.Mutex
	text strings.Builder
}

func (heard *heard) Write(data []byte) (int, error) {
	heard.mu.Lock()
	defer heard.mu.Unlock()
	return heard.text.Write(data)
}

func (heard *heard) String() string {
	heard.mu.Lock()
	defer heard.mu.Unlock()
	return heard.text.String()
}

func TestFightARat(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	var log bytes.Buffer
	address, store, stop := serveOnce(t, state, "fights", &log)
	defer stop()
	if err := store.Add(t.Context(), "fighter", "a long password"); err != nil {
		t.Fatal(err)
	}
	reader, input := io.Pipe()
	output, finished := &heard{}, make(chan error, 1)
	go func() {
		finished <- run([]string{"-server", "ws://" + address + playserver.Path, "-name", "fighter"}, reader, output, output)
	}()
	say := func(line string) {
		if _, err := io.WriteString(input, line+"\n"); err != nil {
			t.Error(err)
		}
	}
	wait := func(wanted string) {
		t.Helper()
		for deadline := time.Now().Add(time.Minute); !strings.Contains(output.String(), wanted); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("no %q in %s", wanted, output.String())
			}
		}
	}
	say("a long password")
	say("make 2 Mira")
	say("enter 1")
	say("fight")
	wait("nobody is here whom you could fight")
	wait("is here: tile 40,165")
	say("self")
	wait("level 1 with 0 experience; the next begins with 2000")
	// Whoever wins, somebody dies.
	say("fight")
	say("rest")
	wait("You are well.")
	say("quit")
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if told := output.String(); !strings.Contains(told, "Hit: ") || strings.Contains(told, "Big rat") == strings.Contains(told, "You died, by big rat.") {
		t.Fatal(told)
	}
}

// console is somebody at the command line.
type console struct {
	*testing.T
	input    *io.PipeWriter
	output   *heard
	finished chan error
}

func (one *console) say(line string) {
	if _, err := io.WriteString(one.input, line+"\n"); err != nil {
		one.Error(err)
	}
}

// until asks for something again and again, until the newest answer has it.
func (one *console) until(line, wanted, unwanted string) string {
	one.Helper()
	for deadline := time.Now().Add(time.Minute); ; {
		before := len(one.output.String())
		one.say(line)
		time.Sleep(50 * time.Millisecond)
		if told := one.output.String()[before:]; strings.Contains(told, wanted) && (unwanted == "" || !strings.Contains(told, unwanted)) {
			return told
		} else if time.Now().After(deadline) {
			one.Fatalf("no %q in %s", wanted, told)
		}
	}
}

// number finds the number of something in the answer to a line.
func (one *console) number(line, name string) string {
	one.Helper()
	return numberOf(one.T, one.until(line, ": "+name, ""), name)
}

// twoPlayers are Mira and Theo, in one place of a world.
func twoPlayers(t *testing.T, pack, choices string) (mira, theo *console, leave func()) {
	t.Helper()
	var log bytes.Buffer
	address, store, stop := serveOnce(t, t.TempDir(), pack, &log)
	var both []*console
	for _, name := range []string{"mira", "theo"} {
		if err := store.Add(t.Context(), name, "a long password"); err != nil {
			t.Fatal(err)
		}
		reader, input := io.Pipe()
		one := &console{t, input, &heard{}, make(chan error, 1)}
		go func() {
			one.finished <- run([]string{"-server", "ws://" + address + playserver.Path, "-name", name}, reader, one.output, one.output)
		}()
		both = append(both, one)
		one.say("a long password")
		one.say("make 2 " + strings.ToUpper(name[:1]) + name[1:] + choices)
		one.say("enter 1")
	}
	return both[0], both[1], func() {
		t.Helper()
		defer stop()
		for _, one := range both {
			one.say("quit")
			if err := <-one.finished; err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Two players see what the other one wears, and who puts something off.
func TestTwoSeeEachOther(t *testing.T) {
	t.Parallel()
	mira, theo, leave := twoPlayers(t, "looks", "")
	defer leave()
	const wears, bare = "Mira\n    head: helmet #8a94a0\n", "Mira\n"
	theo.until("seen", wears, "")
	mira.until("seen", wears, "")
	mira.until("seen", "Theo\n    head: helmet #8a94a0\n", "")
	helmet := ""
	for _, line := range strings.Split(mira.until("items", "helmet", ""), "\n") {
		if number, what, found := strings.Cut(strings.TrimSpace(line), ": "); found && strings.HasPrefix(what, "helmet") {
			helmet = number
		}
	}
	mira.say("takeoff " + helmet)
	theo.until("seen", bare, wears)
	mira.say("sit")
	theo.until("seen", "Mira, sitting\n", "")
	mira.until("seen", "Mira, sitting\n", "")
	mira.say("stand")
	theo.until("seen", bare, "sitting")
}

// A cape and a pot of dye come out of a chest. The other one sees the new colour,
// and the old one after it was washed.
func TestDyeing(t *testing.T) {
	t.Parallel()
	mira, theo, leave := twoPlayers(t, "dyes", "")
	defer leave()
	mira.until("people", "dyer", "")
	mira.say("go 36 1649")
	mira.say("open " + mira.number("things", "chest"))
	for _, name := range []string{"cape", "black pot"} {
		mira.say("get " + mira.number("items", name))
	}
	cape := mira.number("items", "cape (")
	mira.say("wear " + cape)
	theo.until("seen", "cloak: cape #7a1f1c", "")
	mira.until("examine "+cape, "colour 1 is #7a1f1c and takes dye", "")
	mira.say("dye " + cape + " 1 " + mira.number("items", "black pot"))
	theo.until("seen", "cloak: cape #000000", "")
	mira.until("items", "colour 1 dyed black", "black pot")
	mira.say("talk " + mira.number("people", "dyer"))
	wash := mira.number("offers", "service: wash")
	mira.say("buy " + wash + " 1 " + cape)
	theo.until("seen", "cloak: cape #7a1f1c", "")
	mira.until("items", "cape", "dyed")
}

// Jewellery needs a hole at some places. Others see what is large enough.
func TestPiercing(t *testing.T) {
	t.Parallel()
	mira, theo, leave := twoPlayers(t, "jewels", "")
	defer leave()
	mira.until("people", "jeweller", "")
	mira.say("go 38 1649")
	mira.say("open " + mira.number("things", "chest"))
	for _, name := range []string{"hair flower", "ear drops", "nose ring", "copper coins"} {
		mira.say("get " + mira.number("items", name))
	}
	mira.say("wear " + mira.number("items", "hair flower"))
	theo.until("seen", "hair: flower #7a1f1c", "")
	mira.until("wear "+mira.number("items", "ear drops"), "NOT_PIERCED", "Done")
	mira.until("wear "+mira.number("items", "nose ring"), "NOT_PIERCED", "Done")
	mira.say("talk " + mira.number("people", "jeweller"))
	mira.say("buy " + mira.number("offers", "service: pierce nose"))
	mira.say("buy " + mira.number("offers", "service: pierce ears"))
	mira.until("buy "+mira.number("offers", "service: pierce ears"), "NOT_POSSIBLE", "Done")
	mira.say("wear " + mira.number("items", "nose ring"))
	mira.say("wear " + mira.number("items", "ear drops"))
	theo.until("seen", "ears: ear_drops #b08d3c #8a94a0", "nose")
}

// A character is made with red hair, somebody else sees it, and it has another
// colour after the barber.
func TestChoosingALook(t *testing.T) {
	t.Parallel()
	mira, theo, leave := twoPlayers(t, "choices", " 3=7 90=#00ff00")
	defer leave()
	theo.until("seen", "Mira\n    chosen 3=7 90=#00ff00\n", "")
	mira.until("seen", "Theo\n    chosen 3=7 90=#00ff00\n", "")
	mira.until("people", "barber", "")
	mira.say("go 39 1649")
	mira.say("talk " + mira.number("people", "barber"))
	mira.until("offers", "service: change (3=7|1|2 1=1|2 2=1|2|3 90=0|1|#RRGGBB)", "service: first")
	mira.until("buy "+mira.number("offers", "service: change")+" 3=1", "TOO_LITTLE_MONEY", "")
	mira.until("sell 1 3=1", errItemUsage.Error(), "Done")
	theo.until("seen", "Mira\n    chosen 3=7 90=#00ff00\n", "")
}

// Whoever has not chosen anything pays nothing for the first time.
func TestTheFirstLookIsFree(t *testing.T) {
	t.Parallel()
	mira, theo, leave := twoPlayers(t, "choices", "")
	defer leave()
	mira.until("people", "barber", "")
	mira.say("go 39 1649")
	mira.say("talk " + mira.number("people", "barber"))
	mira.say("buy " + mira.number("offers", "service: first") + " 2=3 1=2")
	theo.until("seen", "Mira\n    chosen 1=2 2=3\n", "")
	mira.until("offers", "service: change", "service: first")
}

// A talk, a quest and the journal, also after the server has started again.
func TestTalkAndJournal(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	var log bytes.Buffer
	address, store, stop := serveOnce(t, state, "talks", &log)
	if err := store.Add(t.Context(), "talker", "a long password"); err != nil {
		t.Fatal(err)
	}
	try := func(input string) string {
		t.Helper()
		var output bytes.Buffer
		if err := run([]string{"-server", "ws://" + address + playserver.Path, "-name", "talker"}, strings.NewReader("a long password\n"+input+"quit\n"), &output, &output); err != nil {
			t.Fatal(output.String(), err)
		}
		return output.String()
	}
	look := try("make 1 Mira\nenter 1\ngo 36 1649\npeople\nanswer 1\nsay hello\ntalk\ntalk x\njournal\nhelp\n")
	for _, want := range []string{"nobody talks with you", "The journal has 0 quests", "answer NUMBER"} {
		if !strings.Contains(look, want) {
			t.Fatal(want, look)
		}
	}
	woman := numberOf(t, look, "old woman")
	said := try("enter 1\ngo 36 1649\ntalk " + woman + "\nsay staff\nanswer 9\nanswer 1\nanswer 1\nbye\nanswer 1\njournal\n")
	for _, want := range []string{"A rat has my staff, miss.", "2) Bye.", "NOT_UNDERSTOOD", "REASON_GONE", "The one over there.", "something new in the journal", "Thank you.",
		"nobody talks with you", "The Stolen Staff: running", "(0 of 1 Her Staff)"} {
		if !strings.Contains(said, want) {
			t.Fatal(want, said)
		}
	}
	stop()
	address, _, stop = serveOnce(t, state, "talks", &log)
	defer stop()
	if after := try("enter 1\njournal\n"); !strings.Contains(after, "The Stolen Staff: running") || !strings.Contains(after, "(0 of 1 Her Staff)") {
		t.Fatal(after)
	}
}

// Buy a sword, sell a rat's loot, and see the priest, also after the server has
// started again.
func TestTradeAndServices(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	var log bytes.Buffer
	address, store, stop := serveOnce(t, state, "talks", &log)
	if err := store.Add(t.Context(), "trader", "a long password"); err != nil {
		t.Fatal(err)
	}
	try := func(input string) string {
		t.Helper()
		var output bytes.Buffer
		if err := run([]string{"-server", "ws://" + address + playserver.Path, "-name", "trader"}, strings.NewReader("a long password\n"+input+"quit\n"), &output, &output); err != nil {
			t.Fatal(output.String(), err)
		}
		return output.String()
	}
	look := try("make 1 Mira\nenter 1\noffers\ngo 36 1649\npeople\nitems\nhelp\n")
	for _, want := range []string{"no trade window is open", "sell ITEM [COUNT]"} {
		if !strings.Contains(look, want) {
			t.Fatal(want, look)
		}
	}
	merchant := numberOf(t, look, "merchant")
	said := try("enter 1\ngo 36 1649\ntalk " + merchant + "\noffers\nbuy 1\nbuy x\nsell 0\nleaveshop\nbuy 1\n")
	for _, want := range []string{"merchant trades with you.", "1: sword (2000 g", "for 120 copper", "lamp", "1 left", "flame bolt", "and 2 swords", "TOO_LITTLE_MONEY", "Come back with money.", "no trade window is open"} {
		if !strings.Contains(said, want) {
			t.Fatal(want, said)
		}
	}
	stop()
	address, _, stop = serveOnce(t, state, "talks", &log)
	defer stop()
	look = try("enter 1\ngo 39 1649\npeople\n")
	if after := try("enter 1\ngo 39 1649\ntalk " + numberOf(t, look, "priest") + "\noffers\nbuy 1\nbye\n"); !strings.Contains(after, "you wake up here") ||
		!strings.Contains(after, "service: rest for 110 copper") || !strings.Contains(after, "NOT_POSSIBLE") || !strings.Contains(after, "You do not need that.") {
		t.Fatal(after)
	}
}

// Learn a spell from a trader and shoot a rat with it, and with a bow. The spell
// and its quick slot are there after the server has started again.
func TestShootAndCast(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	var log bytes.Buffer
	address, store, stop := serveOnce(t, state, "shots", &log)
	if err := store.Add(t.Context(), "archer", "a long password"); err != nil {
		t.Fatal(err)
	}
	try := func(input string) string {
		t.Helper()
		var output bytes.Buffer
		if err := run([]string{"-server", "ws://" + address + playserver.Path, "-name", "archer"}, strings.NewReader("a long password\n"+input+"quit\n"), &output, &output); err != nil {
			t.Fatal(output.String(), err)
		}
		return output.String()
	}
	stopAndGive := func() {
		t.Helper()
		stop()
		var again *accounts.Store
		var err error
		if again, err = accounts.Open(t.Context(), state); err != nil {
			t.Fatal(err)
		}
		one, err := again.Load(t.Context(), 1)
		if err != nil {
			t.Fatal(err)
		}
		one.Self.Money = 7000
		one.Items.List = append(one.Items.List, character.Item{Definition: "bow", Count: 1, Slot: "ranged"}, character.Item{Definition: "arrow", Count: 30, Slot: "ammunition"})
		if err := again.Save(t.Context(), []saving.Saved{{ID: 1, State: one, Changed: one.Changed(&character.State{})}}); err != nil {
			t.Fatal(err)
		}
		if err := again.Close(); err != nil {
			t.Fatal(err)
		}
		address, _, stop = serveOnce(t, state, "shots", &log)
	}
	if said := try("make 1 Mira\nenter 1\ngo 40 1650\nshoot to 64\nshoot x\ncast\ncast 1 to 0\nslot 1 item 999\nspells\nhelp\n"); !strings.Contains(said, "NOTHING_TO_SHOOT") ||
		!strings.Contains(said, "REASON_GONE") || !strings.Contains(said, "cast SPELL [THING]") {
		t.Fatal(said)
	}
	stopAndGive()
	look := try("enter 1\ngo 43 1650\npeople\n")
	bought := try("enter 1\ntalk " + numberOf(t, look, "teacher") + "\noffers\nbuy 1\nbuy 1\nspells\ncast 1 to 64\nshoot to 0\nslot 2 spell 1\nspells\n")
	for _, want := range []string{"the spell magic dart for 6000 copper", "ALREADY_KNOWN", "1: magic dart, 4 mana, 12 tiles, line", "It flies: dart.111", "It flies: arrow.111", "slot 2: the spell magic dart"} {
		if !strings.Contains(bought, want) {
			t.Fatal(want, bought)
		}
	}
	stop()
	address, _, stop = serveOnce(t, state, "shots", &log)
	defer stop()
	if after := try("enter 1\nself\nspells\n"); !strings.Contains(after, "slot 2: the spell magic dart") {
		t.Fatal(after)
	}
}

// The client works out date and weather by itself, for each area that it knows.
func TestWeather(t *testing.T) {
	t.Parallel()
	mira, theo, leave := twoPlayers(t, "weather", "")
	defer leave()
	mira.until("weather", " on day 5 of ", "")
	mira.until("weather", "village (here): ", "")
	told := mira.until("weather", "snow ", "")
	if strings.Contains(told, "secret_vault") || strings.Contains(told, "mountains") {
		t.Error(told)
	}
	theo.until("weather", "\nwood: ", "")
}

// Somebody walks into the snow, gets cold, and warms up by a fire.
func TestCold(t *testing.T) {
	t.Parallel()
	state, log := t.TempDir(), &bytes.Buffer{}
	address, store, stop := serveFrom(t, state, "winter", &twpiece.Tile{Plane: "overworld", X: 209, Y: 1642}, log)
	defer stop()
	if err := store.Add(t.Context(), "mira", "a long password"); err != nil {
		t.Fatal(err)
	}
	reader, input := io.Pipe()
	mira := &console{t, input, &heard{}, make(chan error, 1)}
	go func() {
		mira.finished <- run([]string{"-server", "ws://" + address + playserver.Path, "-name", "mira"}, reader, mira.output, mira.output)
	}()
	mira.say("a long password")
	mira.say("make 2 Mira")
	mira.say("enter 1")
	mira.until("weather", "Deep snow slows. Fog hides.", "")
	mira.until("self", "You are 1 cold of 100, and it goes to 100.", "")
	mira.say("go 206 1642")
	mira.until("self", "Health", "cold of 100")
	mira.say("quit")
	if err := <-mira.finished; err != nil {
		t.Fatal(err)
	}
}
