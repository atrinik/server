package playserver

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/atrinik/protocol/play"
	"github.com/coder/websocket"
)

// way is how messages travel between one browser and the server: a WebSocket
// or WebTransport. Nothing else in the server knows which one it is.
type way interface {
	// name is the label in the metrics.
	name() string
	// lanes are where messages arrive. One goroutine reads each.
	lanes() []lane
	// send returns errSlow if the browser takes nothing for that long. Only
	// one goroutine sends.
	send(message outgoing, timeout time.Duration) error
	// finish closes in order after the last message, so that it arrives. It
	// waits for the browser until ctx ends.
	finish(ctx context.Context)
}

// lane is one row of messages from the browser. Between two lanes there is no
// order.
type lane struct {
	// ordered and latest say which kinds of messages may come here.
	ordered, latest bool
	// read returns one encoded message. The error play.ErrMalformed or
	// play.ErrTooLarge means that something came that is none, errClosed that
	// the browser has ended the connection, errUnsure that it may have, and errOver that this lane has
	// ended and another one will say why.
	read func(ctx context.Context, maximum func() int64) ([]byte, error)
}

// outgoing is one encoded message for the browser.
type outgoing struct {
	data []byte
	// A latest message may be lost, or left out for one with a newer tick.
	isLatest bool
	tick     uint32
}

var (
	errClosed = errors.New("the browser has closed the connection")
	errUnsure = errors.New("the connection has ended, perhaps because the browser closed it")
	errOver   = errors.New("nothing more comes here")
	errSlow   = errors.New("the browser takes nothing")
)

// socketWay is a WebSocket: every binary message is one of ours.
type socketWay struct{ socket *websocket.Conn }

func (*socketWay) name() string { return "websocket" }

func (way *socketWay) lanes() []lane { return []lane{{ordered: true, latest: true, read: way.read}} }

func (way *socketWay) read(ctx context.Context, maximum func() int64) ([]byte, error) {
	kind, reader, err := way.socket.Reader(ctx)
	if err != nil {
		return nil, socketError(err)
	}
	data, err := readAtMost(reader, maximum())
	switch {
	case err != nil && !errors.Is(err, play.ErrTooLarge):
		return nil, socketError(err)
	case err == nil && kind != websocket.MessageBinary:
		return data, play.ErrMalformed
	}
	return data, err
}

func socketError(err error) error {
	if websocket.CloseStatus(err) != -1 {
		return errClosed
	}
	return err
}

func (way *socketWay) send(message outgoing, timeout time.Duration) error {
	// The line is closed when the connection ends, so nothing else is needed
	// to stop this.
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	err := way.socket.Write(ctx, websocket.MessageBinary, message.data)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errSlow
	}
	return err
}

func (way *socketWay) finish(context.Context) {
	_ = way.socket.Close(websocket.StatusNormalClosure, "")
}

// readAtMost reads all there is. If that is too much, it says so.
func readAtMost(reader io.Reader, maximum int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, maximum+1))
	if err == nil && int64(len(data)) > maximum {
		err = play.ErrTooLarge
	}
	return data, err
}
