// Package playserver lets browsers connect, log in and come back. It owns the
// connections; accounts and sessions know nothing about them.
package playserver

import (
	"context"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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

	rememberedKeys = 16_384

	// goodbyeTime is how long a browser may take to answer the goodbye.
	goodbyeTime = 3 * time.Second

	// lateBytes is how much may still arrive after the goodbye.
	lateBytes = 1 << 20

	// frameBytes is the most that a WebSocket adds to a message sent whole.
	frameBytes = 14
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
	Login                 time.Duration
	Silence               time.Duration
	AliveEvery            time.Duration
	Write                 time.Duration
	Resume                time.Duration
	// Requests for pieces from one address.
	PieceRequests          int
	PieceRequestsPerSecond int
}

// Accounts checks a name and a password.
type Accounts interface {
	Authenticate(ctx context.Context, name, password string) (session.Character, error)
}

// Options are what a server needs.
type Options struct {
	Accounts Accounts
	World    *world.World
	// ArtRelease is told to pages; empty if it is not known.
	ArtRelease string
	Limits     Limits
	// Origins are the pages that may connect, as browsers write them.
	Origins []string
	Logger  *observability.Logger
	Metrics *observability.Registry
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

	sockets       *limit.Counter[netip.Prefix] // TCP connections of any kind
	connections   *limit.Counter[netip.Prefix] // connections to the game
	waiting       *limit.Counter[netip.Prefix] // of these, not yet logged in
	failedNames   *limit.Buckets[loginName]
	failedSources *limit.Buckets[netip.Prefix]
	pieceRequests *limit.Buckets[netip.Prefix]

	// base ends when connections must end at once.
	base    context.Context
	abandon context.CancelFunc
	// stopping is closed when connections should say goodbye.
	stopping chan struct{}

	mu      sync.Mutex
	stopped bool
	running sync.WaitGroup
}

// New creates a server.
func New(options Options) *Server {
	limits := options.Limits
	server := &Server{
		options:       options,
		sessions:      session.NewRegistry(limits.Resume, time.Now),
		sockets:       limit.NewCounter[netip.Prefix](limits.Connections+spareConnections, limits.ConnectionsPerAddress+spareAddressConnections),
		connections:   limit.NewCounter[netip.Prefix](limits.Connections, limits.ConnectionsPerAddress),
		waiting:       limit.NewCounter[netip.Prefix](limits.Connections, limits.WaitingPerAddress),
		failedNames:   limit.NewBuckets[loginName](limits.FailedLoginsPerName, time.Minute, rememberedKeys),
		failedSources: limit.NewBuckets[netip.Prefix](limits.FailedLoginsPerSource, time.Minute, rememberedKeys),
		pieceRequests: limit.NewBucketsWithBurst[netip.Prefix](limits.PieceRequests, float64(limits.PieceRequestsPerSecond), rememberedKeys),
		stopping:      make(chan struct{}),
	}
	server.base, server.abandon = context.WithCancel(context.Background())
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	server.http = &http.Server{
		Handler:   http.HandlerFunc(server.serveHTTP),
		Protocols: &protocols,
		ConnContext: func(ctx context.Context, line net.Conn) context.Context {
			return context.WithValue(ctx, lineKey{}, line)
		},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       5 * time.Second,
		MaxHeaderBytes:    8 << 10,
		// The library's messages contain addresses.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	return server
}

// Serve serves until StopAdmission. The listener must be on this computer only,
// because nothing here is encrypted.
func (server *Server) Serve(listener net.Listener) error {
	if address, ok := listener.Addr().(*net.TCPAddr); !ok || !address.IP.IsLoopback() {
		return errors.New("the game listener is reachable from other computers")
	}
	done := make(chan struct{})
	defer close(done)
	go server.housekeep(done)
	err := server.http.Serve(&limitedListener{Listener: listener, server: server})
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// StopAdmission closes the listener.
func (server *Server) StopAdmission(context.Context) error {
	server.mu.Lock()
	server.stopped = true
	server.mu.Unlock()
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
	defer server.abandon()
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
			_, playing := server.sessions.Count()
			server.gauge("atrinik_connected_clients", server.connections.Count())
			server.gauge("atrinik_playing_clients", playing)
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
	defer server.contain()

	// Exactly these pages: the same host is not enough, as any name can be
	// made to point to this computer.
	if origins := request.Header.Values("Origin"); len(origins) != 1 || !slices.Contains(server.options.Origins, origins[0]) {
		server.count("atrinik_connections_total", 1, "result", "rejected")
		http.Error(response, "this page may not connect", http.StatusForbidden)
		return
	}
	remote, err := netip.ParseAddrPort(request.RemoteAddr)
	if err != nil {
		http.Error(response, "unknown address", http.StatusBadRequest)
		return
	}
	line, ok := request.Context().Value(lineKey{}).(*countedConn)
	if !ok {
		http.Error(response, "unknown connection", http.StatusInternalServerError)
		return
	}
	connection := newConnection(server, limit.Address(remote.Addr()), line)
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
	connection.socket = socket
	connection.serve()
}

// contain keeps a mistake in one connection away from the others.
func (server *Server) contain() {
	if recover() == nil {
		return
	}
	server.count("atrinik_connections_ended_total", 1, "way", "websocket", "reason", "internal-error")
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
		"a connection ended because of a mistake in the server", observability.String("diagnostic-id", panicPlace()))
}

// panicPlace names the source line, because a panic's text could contain
// anything.
func panicPlace() string {
	var callers [32]uintptr
	frames := runtime.CallersFrames(callers[:runtime.Callers(2, callers[:])])
	panicking := false
	for {
		frame, more := frames.Next()
		inRuntime := len(frame.Function) > 8 && frame.Function[:8] == "runtime."
		if panicking && !inRuntime {
			return filepath.Base(frame.File) + ":" + strconv.Itoa(frame.Line)
		}
		panicking = panicking || frame.Function == "runtime.gopanic"
		if !more {
			return "unknown"
		}
	}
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
	leave func()
	// received is called with the size of all that arrives, once it is set.
	received atomic.Pointer[func(int) error]
}

// lineKey finds the TCP connection of a request.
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
