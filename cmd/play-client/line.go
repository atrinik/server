package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/frame"
	"github.com/coder/websocket"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
	"github.com/quic-go/webtransport-go"
)

// line is a connection to the server, one way or the other.
type line interface {
	write(ctx context.Context, data []byte, isLatest bool) error
	read(ctx context.Context) ([]byte, error)
	cut()
}

const (
	overSocket    = "websocket"
	overTransport = "webtransport"

	// Browsers wait this long for WebTransport before they use a WebSocket.
	transportPatience = 3 * time.Second
)

var (
	errBroke            = errors.New("the connection broke")
	errUnreachable      = errors.New("the server cannot be reached")
	errOtherPage        = errors.New("the server does not let this page connect; see its -allow-origin")
	errOtherCertificate = errors.New("this is another certificate than the server announced")
	errNotOffered       = errors.New("the server does not offer WebTransport")
)

// connect opens a line. If no way was asked for, it does as browsers do, and
// remembers what works.
func (client *client) connect(ctx context.Context) (line, error) {
	if client.way == overSocket {
		return client.openSocket(ctx)
	}
	short, cancel := context.WithTimeout(ctx, transportPatience)
	defer cancel()
	opened, err := client.openTransport(short)
	if err == nil || client.way == overTransport {
		return opened, err
	}
	client.way = overSocket
	return client.openSocket(ctx)
}

type socketLine struct{ socket *websocket.Conn }

func (client *client) openSocket(ctx context.Context) (line, error) {
	socket, response, err := websocket.Dial(ctx, client.address, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {client.origin}}})
	if err != nil {
		return nil, refusal(response)
	}
	socket.SetReadLimit(play.MaximumServerMessageBytes)
	return &socketLine{socket}, nil
}

func refusal(response *http.Response) error {
	if response != nil && response.StatusCode == http.StatusForbidden {
		return errOtherPage
	}
	return errUnreachable
}

func (line *socketLine) write(ctx context.Context, data []byte, _ bool) error {
	return line.socket.Write(ctx, websocket.MessageBinary, data)
}

func (line *socketLine) read(ctx context.Context) ([]byte, error) {
	kind, data, err := line.socket.Read(ctx)
	if err == nil && kind != websocket.MessageBinary {
		err = play.ErrMalformed
	}
	return data, err
}

func (line *socketLine) cut() { _ = line.socket.CloseNow() }

type transportLine struct {
	quic    *quic.Conn
	session *webtransport.Session
	stream  *webtransport.Stream
	arrived chan []byte
}

func (client *client) openTransport(ctx context.Context) (line, error) {
	settings, err := client.askForTransport(ctx)
	if err != nil {
		return nil, err
	}
	opened := &transportLine{arrived: make(chan []byte)}
	transport := webtransport.Transport{
		TLSClientConfig: settings,
		QUICConfig:      &quic.Config{EnableDatagrams: true, EnableStreamResetPartialDelivery: true},
		DialAddr: func(ctx context.Context, address string, settings *tls.Config, config *quic.Config) (*quic.Conn, error) {
			var err error
			opened.quic, err = quic.DialAddrEarly(ctx, address, settings, config)
			return opened.quic, err
		},
	}
	defer transport.Close()
	response, session, err := transport.Dial(ctx, "http"+strings.TrimPrefix(strings.Replace(client.address, "ws://", "wss://", 1), "ws"), http.Header{"Origin": {client.origin}})
	if err != nil {
		return nil, refusal(response)
	}
	opened.session = session
	if opened.stream, err = session.OpenStream(); err != nil {
		opened.cut()
		return nil, errBroke
	}
	go opened.listen()
	go opened.catch()
	return opened, nil
}

// askForTransport reads whether the server offers WebTransport, and which
// certificate to trust.
func (client *client) askForTransport(ctx context.Context) (*tls.Config, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(client.pieces, "pieces/")+"info", nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Origin", client.origin)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, errUnreachable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, refusal(response)
	}
	var info struct {
		WebTransport *struct {
			CertificateSHA256 []string `json:"certificate_sha256"`
		} `json:"webtransport"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<16)).Decode(&info); err != nil {
		return nil, errors.New("what the server says about itself cannot be read")
	}
	if info.WebTransport == nil {
		return nil, errNotOffered
	}
	settings := &tls.Config{MinVersion: tls.VersionTLS13}
	if known := info.WebTransport.CertificateSHA256; len(known) > 0 {
		address, err := url.Parse(client.address)
		if err != nil {
			return nil, errUnreachable
		}
		return trustOnly(ctx, address.Host, known)
	}
	return settings, nil
}

// trustOnly trusts the server's certificate if its fingerprint is known. No
// authority vouches for it, so a first connection without trust fails, and
// that shows the certificate.
func trustOnly(ctx context.Context, address string, known []string) (*tls.Config, error) {
	settings := &tls.Config{MinVersion: tls.VersionTLS13, NextProtos: []string{http3.NextProtoH3}, RootCAs: x509.NewCertPool()}
	conn, err := quic.DialAddr(ctx, address, settings, nil)
	if err == nil {
		_ = conn.CloseWithError(0, "")
		return nil, errOtherCertificate
	}
	refused, ok := errors.AsType[*tls.CertificateVerificationError](err)
	if !ok || len(refused.UnverifiedCertificates) == 0 {
		return nil, errUnreachable
	}
	fingerprint := sha256.Sum256(refused.UnverifiedCertificates[0].Raw)
	if !slices.Contains(known, hex.EncodeToString(fingerprint[:])) {
		return nil, errOtherCertificate
	}
	settings.RootCAs.AddCert(refused.UnverifiedCertificates[0])
	// It is always for this name, but the server may listen at 127.0.0.2.
	settings.ServerName = "localhost"
	return settings, nil
}

func (line *transportLine) listen() {
	reader := bufio.NewReader(line.stream)
	for {
		data, err := frame.Read(reader, func() int64 { return play.MaximumServerMessageBytes })
		if err != nil {
			line.cut()
			return
		}
		line.pass(data)
	}
}

func (line *transportLine) catch() {
	for {
		data, err := line.session.ReceiveDatagram(context.Background())
		if err != nil {
			return
		}
		line.pass(data)
	}
}

func (line *transportLine) pass(data []byte) {
	select {
	case line.arrived <- data:
	case <-line.quic.Context().Done():
	}
}

func (line *transportLine) read(ctx context.Context) ([]byte, error) {
	select {
	case data := <-line.arrived:
		return data, nil
	case <-line.quic.Context().Done():
		return nil, errBroke
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (line *transportLine) write(ctx context.Context, data []byte, isLatest bool) error {
	if isLatest {
		return line.session.SendDatagram(data)
	}
	deadline, _ := ctx.Deadline()
	_ = line.stream.SetWriteDeadline(deadline)
	_, err := line.stream.Write(frame.Append(nil, data))
	return err
}

func (line *transportLine) cut() { _ = line.quic.CloseWithError(0, "") }
