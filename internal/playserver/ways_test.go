package playserver

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/certificate"
	"github.com/atrinik/server/internal/frame"
	"github.com/coder/websocket"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/webtransport-go"
)

const (
	overSocket    = "websocket"
	overTransport = "webtransport"
)

// bothWays runs a test once over WebSockets and once over WebTransport.
func bothWays(t *testing.T, test func(t *testing.T, way string)) {
	t.Parallel()
	for _, way := range []string{overSocket, overTransport} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			test(t, way)
		})
	}
}

// over chooses the way for browsers that connect from now on.
func (harness *harness) over(way string) *harness {
	harness.way = way
	return harness
}

var ownCertificate = sync.OnceValues(certificate.NewOwn)

// offerWebTransport opens the UDP port beside the listener.
func offerWebTransport(t *testing.T, listener net.Listener, options *Options) net.PacketConn {
	t.Helper()
	if _, ok := listener.(*net.TCPListener); !ok || len(options.Proxies) > 0 {
		return nil
	}
	if options.WebTransport == nil {
		options.WebTransport = &WebTransport{Certificate: options.Certificate}
		if options.Certificate == nil {
			own, err := ownCertificate()
			if err != nil {
				t.Fatal(err)
			}
			options.WebTransport = &WebTransport{Certificate: own.Get, Fingerprints: own.Fingerprints}
		}
	}
	packets, err := net.ListenPacket("udp", "127.0.0.1:0") // Another test may have the same port.
	if err != nil {
		t.Fatal(err)
	}
	return packets
}

// transportClient is a browser's end of WebTransport.
type transportClient struct {
	line    *quic.Conn
	session *webtransport.Session
	stream  *webtransport.Stream
	arrived chan arrival
}

type arrival struct {
	message    *playv1alpha1.ServerMessage
	isDatagram bool
	err        error
}

func clientQUIC() *quic.Config {
	return &quic.Config{EnableDatagrams: true, EnableStreamResetPartialDelivery: true, RequireStreamCreditRelease: true}
}

// dialTransport connects as a page does, with the fingerprints or a trusted
// certificate.
func (harness *harness) dialTransport(origin string, trusted *x509.Certificate) (*transportClient, *http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), longTime)
	defer cancel()
	settings := &tls.Config{InsecureSkipVerify: true, VerifyPeerCertificate: func(certificates [][]byte, _ [][]*x509.Certificate) error {
		if !slices.Contains(harness.server.options.WebTransport.Fingerprints(), sha256.Sum256(certificates[0])) {
			return errors.New("another fingerprint")
		}
		return nil
	}}
	if trusted != nil {
		settings = &tls.Config{RootCAs: x509.NewCertPool(), ServerName: "play.example"}
		settings.RootCAs.AddCert(trusted)
	}
	client := &transportClient{arrived: make(chan arrival, 1024)}
	quicSettings := clientQUIC()
	if harness.window > 0 {
		quicSettings.InitialStreamReceiveWindow, quicSettings.MaxStreamReceiveWindow = harness.window, harness.window
	}
	transport := &webtransport.Transport{TLSClientConfig: settings, QUICConfig: quicSettings,
		DialAddr: func(ctx context.Context, address string, settings *tls.Config, config *quic.Config) (*quic.Conn, error) {
			if harness.relay != nil {
				address = harness.relay.address()
			}
			line, err := quic.DialAddr(ctx, address, settings, config)
			client.line = line
			return line, err
		}}
	defer transport.Close()
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	response, session, err := transport.Dial(ctx, "https://"+harness.udpAddress+Path, header)
	if err != nil {
		return nil, response, err
	}
	client.session = session
	if client.stream, err = session.OpenStream(); err != nil {
		return nil, response, err
	}
	if _, err := client.stream.Write(nil); err != nil { // Or the server would not hear of it yet.
		return nil, response, err
	}
	if !harness.deaf {
		go client.listen()
	}
	go client.catch()
	return client, response, nil
}

// listen reads the stream. A page closes the connection when that has ended.
func (client *transportClient) listen() {
	reader := bufio.NewReader(client.stream)
	for {
		data, err := frame.Read(reader, func() int64 { return play.MaximumServerMessageBytes })
		var message *playv1alpha1.ServerMessage
		if err == nil {
			message, err = play.DecodeServer(data)
		}
		if err == nil && message.GetPositions() != nil {
			err = errors.New("positions on the stream")
		}
		client.arrived <- arrival{message: message, err: err}
		if err != nil {
			_ = client.session.CloseWithError(0, "")
			return
		}
	}
}

func (client *transportClient) catch() {
	for {
		data, err := client.session.ReceiveDatagram(context.Background())
		if err != nil {
			return
		}
		message, err := play.DecodeServer(data)
		if err == nil && (message.GetPositions() == nil || len(data) > play.MaximumLatestBytes) {
			err = errors.New("this is no datagram")
		}
		select {
		case client.arrived <- arrival{message, true, err}:
		default: // Nobody reads. Datagrams may be lost.
		}
	}
}

func (client *transportClient) sendBytes(data []byte) error {
	if message, err := play.DecodeClient(data, play.MinimumClientMessageBytes); err == nil && play.IsLatestFromClient(message) {
		return client.session.SendDatagram(data)
	}
	_ = client.stream.SetWriteDeadline(time.Now().Add(longTime))
	_, err := client.stream.Write(frame.Append(nil, data))
	return err
}

func (client *transportClient) read() (*playv1alpha1.ServerMessage, error) {
	select {
	case next := <-client.arrived:
		return next.message, next.err
	case <-time.After(longTime):
		return nil, context.DeadlineExceeded
	}
}

// cut ends the connection at once, as when a page is closed.
func (browser *browser) cut() {
	if browser.transport != nil {
		_ = browser.transport.line.CloseWithError(0, "")
		return
	}
	_ = browser.socket.CloseNow()
}

// dialAny connects over the harness's way.
func (harness *harness) dialAny(origin string) (*browser, *http.Response, error) {
	if harness.way == overTransport {
		client, response, err := harness.dialTransport(origin, nil)
		return &browser{harness: harness, transport: client}, response, err
	}
	socket, response, err := harness.dial(origin)
	return &browser{harness: harness, socket: socket}, response, err
}

// arrived waits until the server has read that many messages.
func (browser *browser) arrived(count int) {
	browser.Helper()
	browser.waitFor("the messages arrive", func() bool {
		return browser.metric(`atrinik_packets_total{direction="in",result="accepted"}`) >= count
	})
}

// close ends the connection in order.
func (browser *browser) close() {
	if browser.transport != nil {
		_ = browser.transport.session.CloseWithError(0, "")
		return
	}
	_ = browser.socket.Close(websocket.StatusNormalClosure, "")
}
