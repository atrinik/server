package playserver

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/atrinik/server/internal/frame"
	"github.com/atrinik/server/internal/limit"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
	"github.com/quic-go/webtransport-go"
)

const (
	// openTime is how long a browser may take from the end of the handshake
	// until its stream is there. Whoever has none by then only holds a place.
	// The handshake may pause for as long, and takes twice as long at most.
	openTime = 5 * time.Second

	// What may arrive before it is read. The library would allow megabytes.
	streamWindow = 64 << 10
	lineWindow   = 128 << 10

	// Browsers open three streams for HTTP/3 itself, and one for the game
	// beside the one of the request. Some open another to see that unknown ones
	// do no harm. More than these stay closed.
	mostStreams     = 4
	mostSideStreams = 6

	// packetBytes is what each packet counts beside its content, because small
	// ones cost work too.
	packetBytes = 64

	// spareBytes a second are for the handshake and for packets that only
	// confirm others or carry steps.
	spareBytes = 32 << 10
)

// quicListener is where browsers connect with WebTransport.
type quicListener struct {
	server    *Server
	packets   net.PacketConn
	transport *quic.Transport
	listener  *quic.EarlyListener
	library   *webtransport.Server
}

func (server *Server) listenQUIC(packets net.PacketConn) (*quicListener, error) {
	listening := &quicListener{server: server, packets: packets}
	listening.transport = &quic.Transport{
		Conn: packets,
		// The sender of a first packet can be forged. So everybody first proves
		// that answers reach them, before anything is kept or counted.
		VerifySourceAddress: func(net.Addr) bool { return true },
		// The library lets whoever has been here skip that for a day.
		MaxTokenAge: time.Nanosecond,
		ConnContext: listening.enter,
	}
	// The library's messages contain addresses.
	silent := slog.New(slog.DiscardHandler)
	listening.library = &webtransport.Server{
		H3: &http3.Server{Handler: http.HandlerFunc(server.serveWebTransport), MaxHeaderBytes: 8 << 10, Logger: silent},
		// Checked before, in the same way as for WebSockets.
		CheckOrigin: func(*http.Request) bool { return true },
	}
	var err error
	listening.listener, err = listening.transport.ListenEarly(
		http3.ConfigureTLSConfig(&tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: server.options.WebTransport.Certificate}),
		&quic.Config{
			HandshakeIdleTimeout: openTime,
			// The game itself notices silence earlier, and says why it ends.
			MaxIdleTimeout:                   server.options.Limits.Login + 2*server.options.Limits.Silence,
			InitialStreamReceiveWindow:       streamWindow,
			MaxStreamReceiveWindow:           streamWindow,
			InitialConnectionReceiveWindow:   lineWindow,
			MaxConnectionReceiveWindow:       lineWindow,
			MaxIncomingStreams:               mostStreams,
			MaxIncomingUniStreams:            mostSideStreams,
			EnableDatagrams:                  true,
			EnableStreamResetPartialDelivery: true,
			RequireStreamCreditRelease:       true,
		})
	if err != nil {
		return nil, errors.Join(err, listening.transport.Close())
	}
	return listening, nil
}

// quicLine is one QUIC connection.
type quicLine struct {
	arrivals
	library *webtransport.Server
	conn    *quic.Conn
	// used is set by the first request for the game. There is no second one.
	used atomic.Bool
}

func (line *quicLine) cut() {
	_ = line.conn.CloseWithError(quic.ApplicationErrorCode(http3.ErrCodeNoError), "")
}

// enter counts a connection like a TCP connection, or refuses it. The library
// ends ctx with the connection.
func (listening *quicListener) enter(ctx context.Context, client *quic.ClientInfo) (context.Context, error) {
	remote, err := netip.ParseAddrPort(client.RemoteAddr.String())
	if err != nil {
		return nil, err
	}
	source, sockets := limit.Address(remote.Addr()), listening.server.sockets
	if inAll, forSource := sockets.Enter(source); !inAll || !forSource {
		listening.server.limited("sockets")
		return nil, errors.New("too many connections")
	}
	context.AfterFunc(ctx, func() { sockets.Leave(source) })
	return context.WithValue(ctx, lineKey{}, &quicLine{library: listening.library}), nil
}

// serve accepts connections until the listener is closed.
func (listening *quicListener) serve() {
	for {
		conn, err := listening.listener.Accept(context.Background())
		if err != nil {
			return
		}
		line, ok := conn.Context().Value(lineKey{}).(*quicLine)
		if !ok {
			_ = conn.CloseWithError(quic.ApplicationErrorCode(http3.ErrCodeInternalError), "")
			continue
		}
		line.conn = conn
		go func() { _ = listening.library.ServeQUICConn(conn) }()
		go line.watch()
	}
}

// close ends all that is left.
func (listening *quicListener) close() {
	_ = listening.library.Close()
	_ = listening.transport.Close()
	_ = listening.packets.Close()
}

// watch ends a connection on which too much arrives, whatever it is, or which
// does not become one to the game.
func (line *quicLine) watch() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	started, counted := time.Now(), 0
	for {
		select {
		case <-line.conn.Context().Done():
			return
		case <-ticker.C:
		}
		received := line.received.Load()
		if received == nil {
			if time.Since(started) >= openTime {
				line.cut()
				return
			}
			continue
		}
		stats := line.conn.ConnectionStats()
		arrived := int(stats.BytesReceived + packetBytes*stats.PacketsReceived)
		if (*received)(arrived-counted) != nil {
			line.cut()
			return
		}
		counted = arrived
	}
}

func (server *Server) serveWebTransport(response http.ResponseWriter, request *http.Request) {
	line, ok := request.Context().Value(lineKey{}).(*quicLine)
	if !ok || request.URL.Path != Path || request.Method != http.MethodConnect || line.used.Swap(true) {
		http.NotFound(response, request)
		return
	}
	if !server.begin() {
		http.Error(response, "the server is stopping", http.StatusServiceUnavailable)
		return
	}
	defer server.running.Done()
	defer server.contain("webtransport")
	source, ok := server.admitPage(response, request)
	if !ok {
		return // The line is cut when openTime has passed, so the answer arrives.
	}
	session, err := line.library.Upgrade(response, request)
	if err != nil {
		http.Error(response, "this is not WebTransport with datagrams", http.StatusBadRequest)
		server.count("atrinik_connections_total", 1, "result", "rejected")
		return
	}
	defer line.cut()
	opening, cancel := context.WithTimeout(server.base, openTime)
	defer cancel()
	stream, err := session.AcceptStream(opening)
	if err != nil {
		server.count("atrinik_connections_total", 1, "result", "rejected")
		return
	}
	connection := newConnection(server, source, &line.arrivals, spareBytes, line.cut)
	defer connection.cancel()
	way := &streamWay{
		line: line, session: session, stream: stream, reader: bufio.NewReaderSize(stream, 512),
		hasNews: make(chan struct{}, 1),
		dropped: func(count int) { server.count("atrinik_position_datagrams_dropped_total", count) },
	}
	go way.sendLatest(connection.ctx)
	connection.way = way
	connection.serve()
}

// streamWay is WebTransport: ordered messages on the one stream that the
// browser opens, in both directions, and latest ones as datagrams.
type streamWay struct {
	line    *quicLine
	session *webtransport.Session
	stream  *webtransport.Stream
	reader  *bufio.Reader
	dropped func(int)

	// The newest positions wait here while the network takes no more.
	mu      sync.Mutex
	tick    uint32
	waiting [][]byte
	hasNews chan struct{}
}

func (*streamWay) name() string { return "webtransport" }

func (way *streamWay) lanes() []lane {
	return []lane{{ordered: true, read: way.readStream}, {latest: true, read: way.readDatagram}}
}

func (way *streamWay) readStream(_ context.Context, maximum func() int64) ([]byte, error) {
	data, err := frame.Read(way.reader, maximum)
	if _, ok := errors.AsType[*http3.Error](err); ok {
		// The session broke off. If the browser closed the whole connection,
		// that says so a moment later.
		select {
		case <-way.line.conn.Context().Done():
		case <-time.After(reasonTime):
		}
	}
	if err != nil && (errors.Is(err, io.EOF) || way.isClosed(err)) {
		return nil, errClosed
	}
	return data, err
}

// isClosed says whether the browser has closed the session or the whole
// connection. Often it does one right after the other.
func (way *streamWay) isClosed(err error) bool {
	for _, err := range []error{err, context.Cause(way.line.conn.Context())} {
		if ended, ok := errors.AsType[*webtransport.SessionError](err); ok && ended.Remote {
			return true
		}
		if ended, ok := errors.AsType[*quic.ApplicationError](err); ok && ended.Remote {
			return true
		}
	}
	return false
}

func (way *streamWay) readDatagram(ctx context.Context, _ func() int64) ([]byte, error) {
	data, err := way.session.ReceiveDatagram(ctx)
	if err != nil {
		return nil, errOver // The stream ends at the same time and says why.
	}
	return data, nil
}

func (way *streamWay) send(message outgoing, timeout time.Duration) error {
	if message.isLatest {
		way.replace(message)
		return nil
	}
	_ = way.stream.SetWriteDeadline(time.Now().Add(timeout))
	_, err := way.stream.Write(frame.Append(nil, message.data))
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return errSlow
	}
	return err
}

// replace lets positions wait instead of older ones. The library's own way to
// send a datagram can wait for the browser without an end.
func (way *streamWay) replace(message outgoing) {
	way.mu.Lock()
	if way.tick != message.tick {
		if len(way.waiting) > 0 {
			way.dropped(len(way.waiting))
		}
		way.tick, way.waiting = message.tick, nil
	}
	way.waiting = append(way.waiting, message.data)
	way.mu.Unlock()
	select {
	case way.hasNews <- struct{}{}:
	default:
	}
}

func (way *streamWay) sendLatest(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-way.hasNews:
		}
		for data := way.take(); data != nil; data = way.take() {
			if way.session.SendDatagram(data) != nil {
				way.dropped(1) // Too large for this network, or the connection has ended.
			}
		}
	}
}

func (way *streamWay) take() []byte {
	way.mu.Lock()
	defer way.mu.Unlock()
	if len(way.waiting) == 0 {
		return nil
	}
	data := way.waiting[0]
	way.waiting = way.waiting[1:]
	return data
}

// finish waits until the browser closes the connection, which it does after a
// goodbye. Closing it from here could overtake the goodbye.
func (way *streamWay) finish(ctx context.Context) {
	_ = way.stream.Close()
	select {
	case <-way.session.Context().Done():
	case <-ctx.Done():
	}
}
