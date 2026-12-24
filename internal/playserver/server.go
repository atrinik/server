// Package playserver lets browsers connect, log in and come back. It owns the
// connections; accounts and sessions know nothing about them.
package playserver

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/atrinik/server/internal/accounts"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/limit"
	"github.com/atrinik/server/internal/observability"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
	"github.com/coder/websocket"
)

// Path is where the game is.
const Path = "/v1/play"

const (
	// Connections beyond the limits that may exist for a moment, to be told
	// that the server is full or before they say what they want.
	// Browsers also fetch pieces with up to 6 connections each.
	spareConnections        = 1024
	spareAddressConnections = 64

	// Files of the page being sent at once. Slow browsers can take long, and
	// must leave room for whoever wants to play. A page asks for about 30, and
	// friends in one home share an address.
	pageDownloads        = spareConnections / 2
	addressPageDownloads = 128

	rememberedKeys = 16_384

	// reportsEvery is less than the minute after which a browser reports its
	// corrections, because one report can take longer to arrive than the next.
	reportsEvery = 30 * time.Second

	// goodbyeTime is how long a browser may take to answer the goodbye.
	goodbyeTime = 3 * time.Second

	// lateBytes is how much may still arrive after the goodbye.
	lateBytes = 1 << 20

	// frameBytes is the most that a WebSocket adds to a message sent whole, and
	// recordBytes what encryption adds if its head travels apart.
	frameBytes  = 14
	recordBytes = 2 * 32

	// Proxies keep connections for later, usually for up to 2 minutes. One that
	// ends just when the proxy wants to use it is an error for some player.
	proxyIdleTime = 3 * time.Minute
)

// Limits are the operator's settings. The caller has checked them.
type Limits struct {
	Connections           int
	ConnectionsPerAddress int
	WaitingPerAddress     int
	FailedLoginsPerName   int
	FailedLoginsPerSource int
	MessageBytes          int
	MessagesPerSecond     int
	MessageBurst          int
	// Messages with steps have limits of their own.
	StepsPerSecond int
	StepBurst      int
	Login          time.Duration
	Silence        time.Duration
	AliveEvery     time.Duration
	Write          time.Duration
	Resume         time.Duration
	// Requests for pieces from one address.
	PieceRequests          int
	PieceRequestsPerSecond int
}

// Accounts knows the accounts and their characters. Its errors are those of the
// package accounts.
type Accounts interface {
	Authenticate(ctx context.Context, name, password string) (session.Account, error)
	CheckInvite(ctx context.Context, code string) error
	Register(ctx context.Context, code, name, password string) (session.Account, error)
	Characters(context.Context, session.Account) ([]accounts.Character, error)
	FirstCharacter(context.Context, session.Account) (session.Character, error)
	MakeCharacter(ctx context.Context, account session.Account, name, look string) (session.Character, error)
	NameCharacter(ctx context.Context, account session.Account, id session.Character, name string) error
}

// Options are what a server needs.
type Options struct {
	Accounts Accounts
	Saver    Saver
	World    *world.World
	Game     *game.Game
	// ArtRelease is told to pages; empty if it is not known.
	ArtRelease string
	Limits     Limits
	// Origins are the pages that may connect, as browsers write them.
	Origins []string
	// Certificate, if there is one, encrypts all connections.
	Certificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	// WebTransport, if the server offers it.
	WebTransport *WebTransport
	// Proxies, if there are any, are the only addresses that may connect. They
	// encrypt instead, and say who connects through them.
	Proxies []netip.Addr
	// Page is the folder with the web client, if this server has it.
	Page    string
	Logger  *observability.Logger
	Metrics *observability.Registry
}

// WebTransport is what only that needs.
type WebTransport struct {
	Certificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	// Fingerprints are the SHA-256 of the certificates in use now and next, for
	// browsers that could not trust them otherwise; nil if they can.
	Fingerprints func() [][sha256.Size]byte
}

type loginName struct {
	source netip.Prefix
	name   string
}

// Server serves the game on one listener.
type Server struct {
	options  Options
	sessions *session.Registry
	http     *http.Server
	quic     []*quicListener // none without WebTransport

	sockets       *limit.Counter[netip.Prefix] // TCP and QUIC connections of any kind
	connections   *limit.Counter[netip.Prefix] // connections to the game
	waiting       *limit.Counter[netip.Prefix] // of these, not yet logged in
	failedNames   *limit.Buckets[loginName]
	failedSources *limit.Buckets[netip.Prefix]
	takenNames    *limit.Buckets[session.Account] // of characters
	pieceRequests *limit.Buckets[netip.Prefix]
	downloads     *limit.Counter[netip.Prefix] // files of the page

	// base ends when connections must end at once.
	base    context.Context
	abandon context.CancelFunc
	// stopping is closed when connections should say goodbye.
	stopping chan struct{}

	// These are written to the log once.
	stranger, silentProxy sync.Once

	sent, received traffic
	dropped        observability.Count
	corrections    [4]observability.Count // by size
	reportsEvery   time.Duration          // between two reports of corrections that count

	mu      sync.Mutex
	stopped bool
	running sync.WaitGroup
}

// New creates a server.
func New(options Options) *Server {
	limits := options.Limits
	addressSockets, idleTime := limits.ConnectionsPerAddress+spareAddressConnections, 5*time.Second
	if len(options.Proxies) > 0 { // Everybody comes from the same address.
		addressSockets, idleTime = limits.Connections+spareConnections, proxyIdleTime
	}
	server := &Server{
		options:       options,
		sessions:      session.NewRegistry(limits.Resume, time.Now, options.Game.Remove),
		sockets:       limit.NewCounter[netip.Prefix](limits.Connections+spareConnections, addressSockets),
		connections:   limit.NewCounter[netip.Prefix](limits.Connections, limits.ConnectionsPerAddress),
		waiting:       limit.NewCounter[netip.Prefix](limits.Connections, limits.WaitingPerAddress),
		failedNames:   limit.NewBuckets[loginName](limits.FailedLoginsPerName, time.Minute, rememberedKeys),
		failedSources: limit.NewBuckets[netip.Prefix](limits.FailedLoginsPerSource, time.Minute, rememberedKeys),
		takenNames:    limit.NewBucketsWithBurst[session.Account](takenNames, takenNamesPerMinute/60, rememberedKeys),
		pieceRequests: limit.NewBucketsWithBurst[netip.Prefix](limits.PieceRequests, float64(limits.PieceRequestsPerSecond), rememberedKeys),
		downloads:     limit.NewCounter[netip.Prefix](pageDownloads, addressPageDownloads),
		stopping:      make(chan struct{}),
		reportsEvery:  reportsEvery,
	}
	server.base, server.abandon = context.WithCancel(context.Background())
	server.sent = newTraffic(options.Metrics, "out", "sent", observability.SentKinds)
	server.received = newTraffic(options.Metrics, "in", "received", observability.ReceivedKinds)
	server.dropped, _ = options.Metrics.Count("atrinik_positions_dropped_total", nil)
	for index, size := range observability.CorrectionSizes {
		server.corrections[index], _ = options.Metrics.Count("atrinik_corrections_total", map[string]string{"size": size})
	}
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	server.http = &http.Server{
		Handler:   http.HandlerFunc(server.serveHTTP),
		Protocols: &protocols,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: options.Certificate},
		ConnContext: func(ctx context.Context, line net.Conn) context.Context {
			if encrypted, ok := line.(*tls.Conn); ok {
				line = encrypted.NetConn()
			}
			return context.WithValue(ctx, lineKey{}, line)
		},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       idleTime,
		MaxHeaderBytes:    8 << 10,
		// The library's messages contain addresses.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	return server
}

// Serve serves until StopAdmission. Without a certificate or a proxy, the
// listener must be on this computer only. Packets are UDP ports with
// the same number for WebTransport, if it is offered. Drain closes them.
func (server *Server) Serve(listener net.Listener, packets ...net.PacketConn) error {
	encrypted := server.options.Certificate != nil
	if (len(packets) > 0) != (server.options.WebTransport != nil) {
		return errors.New("WebTransport needs both a certificate and a port")
	}
	if !encrypted && len(server.options.Proxies) == 0 {
		if address, ok := listener.Addr().(*net.TCPAddr); !ok || !address.IP.IsLoopback() {
			return errors.New("the game listener is reachable from other computers")
		}
		for _, packets := range packets {
			if address, ok := packets.LocalAddr().(*net.UDPAddr); !ok || !address.IP.IsLoopback() {
				return errors.New("the game listener is reachable from other computers")
			}
		}
	}
	for _, packets := range packets {
		if err := server.startQUIC(packets); err != nil {
			return err
		}
	}
	done := make(chan struct{})
	defer close(done)
	go server.housekeep(done)
	limited := &limitedListener{Listener: listener, server: server}
	var err error
	if encrypted {
		err = server.http.ServeTLS(limited, "", "")
	} else {
		err = server.http.Serve(limited)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (server *Server) startQUIC(packets net.PacketConn) error {
	server.mu.Lock()
	defer server.mu.Unlock()
	if server.stopped {
		return packets.Close()
	}
	listening, err := server.listenQUIC(packets)
	if err != nil {
		return errors.New("WebTransport cannot be offered on this port")
	}
	server.quic = append(server.quic, listening)
	go listening.serve()
	return nil
}

// StopAdmission closes the listeners.
func (server *Server) StopAdmission(context.Context) error {
	server.mu.Lock()
	server.stopped = true
	quic := slices.Clone(server.quic)
	server.mu.Unlock()
	for _, listening := range quic {
		_ = listening.listener.Close()
	}
	return server.http.Close()
}

// Drain says goodbye to every connection and waits until all have ended. Call
// it once, after StopAdmission.
func (server *Server) Drain(ctx context.Context) error {
	close(server.stopping)
	ended := make(chan struct{})
	go func() {
		server.running.Wait()
		close(ended)
	}()
	defer func() {
		server.abandon()
		for _, listening := range server.quic {
			listening.close()
		}
	}()
	// Part of the time is kept for connections that do not answer.
	politely := goodbyeTime
	if deadline, ok := ctx.Deadline(); ok {
		politely = min(politely, time.Until(deadline)/2)
	}
	polite := time.NewTimer(politely)
	defer polite.Stop()
	select {
	case <-ended:
		return nil
	case <-polite.C:
	case <-ctx.Done():
	}
	server.abandon()
	select {
	case <-ended:
		return nil
	case <-ctx.Done():
		return errors.New("connections did not end in time")
	}
}

func (server *Server) housekeep(done <-chan struct{}) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case now := <-ticker.C:
			server.sessions.Expire()
			server.failedNames.Expire(now)
			server.failedSources.Expire(now)
			server.pieceRequests.Expire(now)
			server.takenNames.Expire(now)
			_, _, playing := server.sessions.Count()
			server.gauge("atrinik_connected_clients", server.connections.Count())
			server.gauge("atrinik_playing_clients", playing)
			server.gauge("atrinik_unsaved_seconds", int(server.options.Saver.Unsaved()/time.Second))
		}
	}
}

func (server *Server) begin() bool {
	server.mu.Lock()
	defer server.mu.Unlock()
	if server.stopped {
		return false
	}
	server.running.Add(1)
	return true
}

func (server *Server) serveHTTP(response http.ResponseWriter, request *http.Request) {
	switch path := request.URL.Path; {
	case path == Path:
		server.servePlay(response, request)
	case path == InfoPath:
		server.serveInfo(response, request)
	case strings.HasPrefix(path, PiecesPath):
		server.servePiece(response, request)
	case server.options.Page != "" && !strings.HasPrefix(path, "/v1/"):
		server.servePage(response, request)
	default:
		http.NotFound(response, request)
	}
}

func (server *Server) servePlay(response http.ResponseWriter, request *http.Request) {
	if !server.begin() {
		http.Error(response, "the server is stopping", http.StatusServiceUnavailable)
		return
	}
	defer server.running.Done()
	defer server.contain("websocket")
	source, ok := server.admitPage(response, request)
	if !ok {
		return
	}
	line, ok := request.Context().Value(lineKey{}).(*countedConn)
	if !ok {
		http.Error(response, "unknown connection", http.StatusInternalServerError)
		return
	}
	connection := newConnection(server, source, &line.arrivals, 0, func() { _ = line.Close() })
	defer connection.cancel()
	socket, err := websocket.Accept(response, request, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // The origin was checked above, more strictly.
		OnPingReceived:     func(context.Context, []byte) bool { return connection.control() },
		OnPongReceived:     func(context.Context, []byte) { connection.control() },
	})
	if err != nil {
		connection.keepLine() // The refusal still has to be sent.
		server.count("atrinik_connections_total", 1, "result", "rejected")
		return
	}
	defer func() { _ = socket.CloseNow() }()
	socket.SetReadLimit(-1) // The way checks the size, to be able to answer.
	connection.way = &socketWay{socket}
	connection.serve()
}

// admitPage lets exactly the listed pages connect: the same host is not
// enough, as any name can be made to point to this computer. It returns whom
// the limits count.
func (server *Server) admitPage(response http.ResponseWriter, request *http.Request) (netip.Prefix, bool) {
	if origins := request.Header.Values("Origin"); len(origins) != 1 || !slices.Contains(server.options.Origins, origins[0]) {
		server.count("atrinik_connections_total", 1, "result", "rejected")
		http.Error(response, "this page may not connect", http.StatusForbidden)
		return netip.Prefix{}, false
	}
	source, err := server.source(request)
	if err != nil {
		server.count("atrinik_connections_total", 1, "result", "rejected")
		http.Error(response, "unknown address", http.StatusBadRequest)
		return netip.Prefix{}, false
	}
	return source, true
}

// contain keeps a mistake in one connection away from the others.
func (server *Server) contain(way string) {
	if recover() == nil {
		return
	}
	server.count("atrinik_connections_ended_total", 1, "way", way, "reason", "internal-error")
	server.reportPanic()
}

// containRequest does the same for a request. It has no answer then.
func (server *Server) containRequest() {
	if recover() == nil {
		return
	}
	server.reportPanic()
	panic(http.ErrAbortHandler)
}

func (server *Server) reportPanic() {
	server.options.Logger.Event(context.Background(), slog.LevelError, "network", "connection.panic",
		"a connection ended because of a mistake in the server", observability.String("diagnostic-id", observability.PanicPlace()))
}

func (server *Server) count(name string, delta int, labels ...string) {
	set := make(map[string]string, len(labels)/2)
	for index := 0; index+1 < len(labels); index += 2 {
		set[labels[index]] = labels[index+1]
	}
	_ = server.options.Metrics.AddCounter(name, uint64(delta), set)
}

func (server *Server) gauge(name string, value int) {
	_ = server.options.Metrics.SetGauge(name, uint64(value), nil)
}

func (server *Server) limited(what string) {
	server.count("atrinik_limits_reached_total", 1, "limit", what)
}

// refuseStranger counts a connection past the proxy. The address is not logged.
func (server *Server) refuseStranger() {
	server.limited("proxy-only")
	server.stranger.Do(func() {
		server.options.Logger.Event(context.Background(), slog.LevelWarn, "network", "proxy.stranger",
			"somebody other than the named proxy connected and was refused; if nobody can play, the proxy has another address; this is said only once")
	})
}

// limitedListener closes connections at once that are far beyond the limits,
// before they have said anything.
type limitedListener struct {
	net.Listener
	server *Server
}

func (listener *limitedListener) Accept() (net.Conn, error) {
	for {
		accepted, err := listener.Listener.Accept()
		if err != nil {
			return nil, err
		}
		remote, err := netip.ParseAddrPort(accepted.RemoteAddr().String())
		if err != nil {
			_ = accepted.Close()
			continue
		}
		if len(listener.server.options.Proxies) > 0 && !listener.server.isProxy(remote.Addr()) {
			listener.server.refuseStranger()
			_ = accepted.Close()
			continue
		}
		source := limit.Address(remote.Addr())
		if inAll, forSource := listener.server.sockets.Enter(source); !inAll || !forSource {
			listener.server.limited("sockets")
			_ = accepted.Close()
			continue
		}
		return &countedConn{Conn: accepted, leave: sync.OnceFunc(func() { listener.server.sockets.Leave(source) })}, nil
	}
}

// countedConn is one TCP connection.
type countedConn struct {
	net.Conn
	arrivals
	leave func()
}

// arrivals tells how much arrives on a line.
type arrivals struct {
	// received is called with the size of all that arrives, once it is set.
	received atomic.Pointer[func(int) error]
}

// lineKey finds the TCP or QUIC connection of a request.
type lineKey struct{}

func (connection *countedConn) Read(data []byte) (int, error) {
	count, err := connection.Conn.Read(data)
	if received := connection.received.Load(); received != nil && err == nil {
		err = (*received)(count)
	}
	return count, err
}

func (connection *countedConn) Close() error {
	defer connection.leave()
	return connection.Conn.Close()
}
