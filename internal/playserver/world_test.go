package playserver

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/world"
	"github.com/coder/websocket"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

const featureWorld = playv1alpha1.Feature_FEATURE_WORLD

// seeing is a browser that knows the messages about the world.
func (harness *harness) seeing() *browser {
	harness.Helper()
	browser := harness.connect()
	browser.send(hello(playv1alpha1.Feature_FEATURE_WALKING))
	if features := browser.next().GetHello().GetFeatures(); !slices.Equal(features, []playv1alpha1.Feature{featureWorld, playv1alpha1.Feature_FEATURE_WALKING, playv1alpha1.Feature_FEATURE_CHARACTERS}) {
		harness.Fatal(features)
	}
	browser.leavesOutLists, browser.plays = true, true
	return browser
}

// arrives reads what follows a login, and returns the names of the pieces.
func (browser *browser) arrives() []string {
	browser.Helper()
	arrived := browser.ordered().GetArrived()
	position := arrived.GetSelf().GetPosition()
	if arrived.GetArrival() != 1 || arrived.GetPlane() != "overworld" || arrived.GetChunkTiles() != 32 || arrived.GetOwnId() != 1 ||
		position.GetLevel() != 0 || position.GetX() != 36*1024+512 || position.GetY() != 1651*1024+512 {
		browser.Fatal(arrived)
	}
	if walking := arrived.GetWalking(); walking.GetRadius() != 0.3 || walking.GetSpeed() != 0.34 || walking.GetMaxClimb() != 12 || walking.GetThingRadius() != 358 {
		browser.Fatal(walking)
	}
	var names []string
	for _, chunk := range browser.ordered().GetPieces().GetChunks() {
		if chunk.GetLevel() == -1 && chunk.GetX() != 1 {
			browser.Fatal("told of the hidden room's chunk")
		}
		for _, name := range chunk.GetNames() {
			names = append(names, world.Name(name).String())
		}
	}
	if len(names) != 3 {
		browser.Fatal(names)
	}
	if place := browser.ordered().GetPlace(); place.GetName() != "Test Town" || place.GetMusic() != "calm.ogg" {
		browser.Fatal(place)
	}
	things := browser.ordered().GetSight().GetThings()
	if len(things) != 1 || things[0].GetId() != 1 || things[0].GetKind() != playv1alpha1.Thing_KIND_PLAYER || things[0].GetPosition().GetX() != position.GetX() || things[0].GetBody() != 0 ||
		things[0].GetImage() != "human.111" || things[0].GetAnimation() != "human_male" {
		browser.Fatal(things)
	}
	return names
}

func (harness *harness) get(path string, change func(*http.Request)) (*http.Response, []byte) {
	harness.Helper()
	request, err := http.NewRequest(http.MethodGet, "http://"+harness.address+path, nil)
	if err != nil {
		harness.Fatal(err)
	}
	request.Header.Set("Origin", testOrigin)
	request.Header.Set("Accept-Encoding", "identity") // Or the library unpacks by itself.
	if change != nil {
		change(request)
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: longTime}
	response, err := client.Do(request)
	if err != nil {
		harness.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		harness.Fatal(err)
	}
	return response, data
}

func TestArriveFetchAndComeBack(t *testing.T) { bothWays(t, testArriveFetchAndComeBack) }

func testArriveFetchAndComeBack(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	first := harness.seeing()
	token := first.login("one")
	names := first.arrives()
	for _, name := range names {
		response, data := harness.get(PiecesPath+name, nil)
		if response.StatusCode != http.StatusOK || twpiece.NameOf(data).String() != name {
			t.Fatal(name, response.Status)
		}
	}
	first.send(received())
	first.arrived(3)
	first.cut()

	second := harness.seeing()
	second.send(resume(token))
	second.loggedIn()
	if again := second.arrives(); !slices.Equal(names, again) {
		t.Fatal(names, again)
	}
	if listed := harness.metric("atrinik_pieces_listed_total"); listed != 6 {
		t.Fatal("listed:", listed)
	}
	for _, secret := range append(names, "Test Town", "overworld", "1651") {
		if strings.Contains(harness.log.String(), secret) {
			t.Fatal("the log names", secret)
		}
	}
}

func steps(last uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Steps{Steps: &playv1alpha1.Steps{
		Last: last, Steps: []*playv1alpha1.Step{{X: 127}},
	}}}
}

func useExit() *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_UseExit{UseExit: &playv1alpha1.UseExit{Arrival: 1, X: 38, Y: 1658}}}
}

// The door is three tiles south of the start.
func TestWalkThroughADoor(t *testing.T) { bothWays(t, testWalkThroughADoor) }

func testWalkThroughADoor(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	browser := harness.seeing()
	browser.login("one")
	browser.arrives()
	go func() {
		// As a browser does, and with every message repeating the last steps.
		for last := uint32(1); ; last++ {
			message := &playv1alpha1.Steps{Last: last}
			for range min(last, 5) {
				message.Steps = append(message.Steps, &playv1alpha1.Step{Y: 127})
			}
			data, _ := play.EncodeClient(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Steps{Steps: message}}, play.MinimumClientMessageBytes)
			if browser.sendBytes(websocket.MessageBinary, data) != nil {
				return
			}
			time.Sleep(game.TickTime)
		}
	}()
	sights, opened, last := uint32(1), false, uint32(0)
	for {
		message := browser.next()
		if sight := message.GetSight(); sight != nil {
			sights++
			for _, tile := range sight.GetTiles() {
				opened = opened || tile.GetX() == 36 && tile.GetY() == 1654 && tile.GetDoor() == playv1alpha1.Tile_DOOR_OPEN && !tile.GetBlocked()
			}
		}
		if positions := message.GetPositions(); positions != nil {
			self := positions.GetSelf()
			if positions.GetArrival() != 1 || way == overSocket && positions.GetSights() != sights || self.GetLastStep() < last {
				t.Fatal(positions, "after", sights, "sights and step", last)
			}
			last = self.GetLastStep()
			if y := self.GetPosition().GetY(); y >= 1655*1024 {
				break
			}
		}
	}
	if !opened {
		t.Fatal("went through a closed door")
	}
}

func TestExitToAnotherPlane(t *testing.T) { bothWays(t, testExitToAnotherPlane) }

func testExitToAnotherPlane(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	browser := harness.seeing()
	browser.login("one")
	browser.arrives()
	go func() {
		for last := uint32(1); last < 200; last++ {
			data, _ := play.EncodeClient(steps(last), play.MinimumClientMessageBytes)
			if browser.sendBytes(websocket.MessageBinary, data) != nil {
				return
			}
			time.Sleep(game.TickTime)
		}
	}()
	for {
		if arrived := browser.next().GetArrived(); arrived != nil {
			if arrived.GetArrival() != 2 || arrived.GetPlane() != "hall" || arrived.GetOwnId() != 2 || arrived.GetSelf().GetLastStep() == 0 {
				t.Fatal(arrived)
			}
			break
		}
	}
	if pieces := browser.ordered().GetPieces(); len(pieces.GetChunks()) != 1 {
		t.Fatal(pieces)
	}
	next := browser.ordered()
	if next.GetPlace() == nil && next.GetSight() == nil {
		t.Fatal(next)
	}
}

// Steps beyond the limit are left out; only a flood ends the connection.
func TestTooManySteps(t *testing.T) { bothWays(t, testTooManySteps) }

func testTooManySteps(t *testing.T, way string) {
	harness := start(t, func(limits *Limits) { limits.StepsPerSecond, limits.StepBurst = 20, 20 }).over(way)
	browser := harness.seeing()
	browser.login("one")
	browser.arrives()
	for last := range uint32(200) {
		browser.send(steps(last + 1))
		time.Sleep(2 * time.Millisecond) // Of many datagrams at once, some are lost.
	}
	browser.send(received()) // The connection is still good.
	harness.waitFor("steps are left out", func() bool { return harness.metric(`atrinik_limits_reached_total{limit="steps"}`) >= 100 })
	if ended := harness.metric(`atrinik_connections_ended_total{reason="too-many-messages",way="` + way + `"}`); ended != 0 {
		t.Fatal("ended")
	}
	go func() {
		data, _ := play.EncodeClient(steps(1), play.MinimumClientMessageBytes)
		for browser.sendBytes(websocket.MessageBinary, data) == nil {
		}
	}()
	harness.waitFor("a flood ends it", func() bool {
		return harness.metric(`atrinik_connections_ended_total{reason="too-many-messages",way="`+way+`"}`) == 1
	})
}

func TestBrowserWithoutTheWorld(t *testing.T) { bothWays(t, testBrowserWithoutTheWorld) }

func testBrowserWithoutTheWorld(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	for _, message := range []*playv1alpha1.ClientMessage{steps(1), useExit()} {
		early := harness.seeing()
		early.send(message)
		early.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
		// It hears nothing of the world, and may not speak of it.
		old := harness.greeted()
		old.login("one")
		old.send(message)
		old.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
	}
	if listed := harness.metric("atrinik_pieces_listed_total"); listed != 0 {
		t.Fatal("listed:", listed)
	}
}

func TestPieceRequests(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	browser := harness.seeing()
	browser.login("one")
	name := browser.arrives()[0]

	response, plain := harness.get(PiecesPath+name, nil)
	header := response.Header
	if header.Get("Cache-Control") != "public, max-age=31536000, immutable" || header.Get("Access-Control-Allow-Origin") != testOrigin ||
		header.Get("Vary") != "Origin, Accept-Encoding" || header.Get("Content-Encoding") != "" || header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal(header)
	}
	response, packed := harness.get(PiecesPath+name, func(request *http.Request) { request.Header.Set("Accept-Encoding", "deflate, GZIP") })
	reader, err := gzip.NewReader(strings.NewReader(string(packed)))
	if err != nil || response.Header.Get("Content-Encoding") != "gzip" || len(packed) >= len(plain) {
		t.Fatal(err, response.Header)
	}
	if data, err := io.ReadAll(reader); err != nil || string(data) != string(plain) {
		t.Fatal("the packed piece is different", err)
	}
	// A page of the server's own address is not named by the browser.
	response, _ = harness.get(PiecesPath+name, func(request *http.Request) {
		request.Header.Del("Origin")
		request.Host = strings.TrimPrefix(testOrigin, "http://")
	})
	if response.StatusCode != http.StatusOK || response.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal(response.Status, response.Header)
	}

	for _, wrong := range []string{"", "x", name[1:], name + "0", strings.ToUpper(name), strings.Repeat("0", 32), strings.Repeat("g", 32), name + "/", "../info"} {
		response, _ := harness.get(PiecesPath+wrong, nil)
		if response.StatusCode != http.StatusNotFound || response.Header.Get("Cache-Control") != "no-store" {
			t.Fatal(wrong, response.Status, response.Header)
		}
	}
	for _, path := range []string{PiecesPath + name, InfoPath} {
		for _, wrong := range []struct {
			status int
			change func(*http.Request)
		}{
			{http.StatusForbidden, func(request *http.Request) { request.Header.Set("Origin", "http://other.example") }},
			// Some other name that points to this computer.
			{http.StatusForbidden, func(request *http.Request) { request.Header.Del("Origin"); request.Host = "other.example" }},
			{http.StatusForbidden, func(request *http.Request) { request.Header.Add("Origin", testOrigin) }},
			{http.StatusMethodNotAllowed, func(request *http.Request) { request.Method = http.MethodPost }},
		} {
			response, _ := harness.get(path, wrong.change)
			if response.StatusCode != wrong.status || response.Header.Get("Access-Control-Allow-Origin") != "" {
				t.Fatal(path, response.Status, response.Header)
			}
		}
	}
	for result, want := range map[string]int{"accepted": 3, "not-found": 9, "rejected": 4} {
		if got := harness.metric(`atrinik_piece_requests_total{result="` + result + `"}`); got != want {
			t.Errorf("%s: %d", result, got)
		}
	}
	if sent := harness.metric("atrinik_piece_bytes_total"); sent != 2*len(plain)+len(packed) {
		t.Error("bytes:", sent)
	}
}

func TestMistakeInARequestIsNoticed(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	options := harness.server.options
	options.World = nil
	request := httptest.NewRequest(http.MethodGet, PiecesPath+strings.Repeat("0", 32), nil)
	request.Header.Set("Origin", testOrigin)
	defer func() {
		if recover() != http.ErrAbortHandler {
			t.Error("the request got an answer")
		}
		if log := harness.log.String(); !strings.Contains(log, "connection.panic") || !strings.Contains(log, "world.go:") {
			t.Error(log)
		}
	}()
	New(options).serveHTTP(httptest.NewRecorder(), request)
}

func TestAddressesAreForgotten(t *testing.T) {
	t.Parallel()
	requests := start(t, nil).server.pieceRequests
	requests.Take(netip.MustParsePrefix("192.0.2.1/32"), time.Now())
	if requests.Count() != 1 {
		t.Fatal("nothing is remembered")
	}
	for deadline := time.Now().Add(longTime); requests.Count() != 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("an address is remembered for good")
		}
	}
}

func TestInfo(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	response, data := harness.get(InfoPath, nil)
	fingerprints := harness.server.options.WebTransport.Fingerprints()
	want := fmt.Sprintf(`{"art_release":"v1.2.3","webtransport":{"certificate_sha256":["%x","%x"]}}`, fingerprints[0], fingerprints[1])
	if response.StatusCode != http.StatusOK || strings.TrimSpace(string(data)) != want ||
		response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("Access-Control-Allow-Origin") != testOrigin {
		t.Fatal(response.Status, response.Header, string(data))
	}
}

func TestTooManyPieceRequests(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.PieceRequests, limits.PieceRequestsPerSecond = 3, 1 })
	path := PiecesPath + strings.Repeat("0", 32) // Looking for names costs as much.
	refused := 0
	for range 10 {
		response, _ := harness.get(path, nil)
		if response.StatusCode != http.StatusTooManyRequests {
			continue
		}
		refused++
		if wait, err := strconv.Atoi(response.Header.Get("Retry-After")); err != nil || wait != 1 || response.Header.Get("Access-Control-Expose-Headers") != "Retry-After" || response.Header.Get("Access-Control-Allow-Origin") != testOrigin {
			t.Fatal(response.Header)
		}
	}
	if refused == 0 || harness.metric(`atrinik_limits_reached_total{limit="piece-requests"}`) != refused || harness.metric(`atrinik_piece_requests_total{result="over-limit"}`) != refused {
		t.Fatal("refused:", refused)
	}
	harness.waitFor("requests are possible again", func() bool {
		time.Sleep(200 * time.Millisecond)
		response, _ := harness.get(path, nil)
		return response.StatusCode == http.StatusNotFound
	})
}
