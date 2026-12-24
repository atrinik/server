// Command play-client is a small browser stand-in for trying the server: it
// logs in, cuts the line and comes back.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/passwordinput"
	"github.com/coder/websocket"
)

const patience = 15 * time.Second

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(arguments []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("play-client", flag.ContinueOnError)
	flags.SetOutput(stderr)
	server := flags.String("server", "ws://127.0.0.1:13327/v1/play", "server address")
	origin := flags.String("origin", "", "page to claim to be (default: the server's own address)")
	name := flags.String("name", "", "account name")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if *name == "" || flags.NArg() != 0 {
		return errors.New("usage: play-client -name NAME [-server ADDRESS] [-origin PAGE]")
	}
	address, err := url.Parse(*server)
	if err != nil || (address.Scheme != "wss" && address.Scheme != "ws") {
		return errors.New("the server address must start with ws:// or wss://")
	}
	if ip := net.ParseIP(address.Hostname()); address.Scheme == "ws" && address.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("the password would cross the network unprotected; use wss://")
	}
	if *origin == "" {
		*origin = "http" + strings.TrimPrefix(address.Scheme, "ws") + "://" + address.Host
	}
	lines := bufio.NewReader(stdin)
	password, _, err := passwordinput.Read(stdin, lines, stderr, "Password: ")
	if err != nil {
		return err
	}

	client := &client{address: address.String(), origin: *origin, output: stdout}
	defer client.cut()
	if err := client.enter(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Login{
		Login: &playv1alpha1.Login{Name: *name, Password: password}}}); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Logged in. Type cut, back or quit.")
	for {
		line, err := lines.ReadString('\n')
		switch strings.TrimSpace(line) {
		case "cut":
			client.cut()
			fmt.Fprintln(stdout, "The line is cut. The character waits.")
		case "back":
			if err := client.enter(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Resume{
				Resume: &playv1alpha1.Resume{Token: client.token}}}); err != nil {
				return err
			}
			fmt.Fprintln(stdout, "Back again, without the password.")
		case "quit":
			return nil
		case "":
		default:
			fmt.Fprintln(stdout, "Type cut, back or quit.")
		}
		if err != nil {
			return nil // The input has ended.
		}
	}
}

type client struct {
	address, origin string
	output          io.Writer
	token           []byte
	socket          *websocket.Conn
	ended           chan struct{}
}

// cut ends the connection without a word, as a lost network does.
func (client *client) cut() {
	if client.socket != nil {
		_ = client.socket.CloseNow()
		<-client.ended
		client.socket = nil
	}
}

// enter opens a new connection and logs in or comes back.
func (client *client) enter(way *playv1alpha1.ClientMessage) error {
	client.cut()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	socket, response, err := websocket.Dial(ctx, client.address, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {client.origin}}})
	if err != nil {
		if response != nil && response.StatusCode == http.StatusForbidden {
			return errors.New("the server does not let this page connect; see its -allow-origin")
		}
		return errors.New("the server cannot be reached")
	}
	socket.SetReadLimit(play.MaximumServerMessageBytes)
	entered := false
	defer func() {
		if !entered {
			_ = socket.CloseNow()
		}
	}()
	if err := write(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Hello{Hello: &playv1alpha1.ClientHello{}}}); err != nil {
		return err
	}
	for !entered {
		message, err := read(ctx, socket)
		if err != nil {
			return err
		}
		switch kind := message.GetMessage().(type) {
		case *playv1alpha1.ServerMessage_Hello:
			err = write(ctx, socket, way)
		case *playv1alpha1.ServerMessage_LoggedIn:
			client.token = kind.LoggedIn.GetToken()
			err = write(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_TokenReceived{TokenReceived: &playv1alpha1.TokenReceived{}}})
			entered = err == nil
		case *playv1alpha1.ServerMessage_LoginRefused:
			if seconds := kind.LoginRefused.GetRetrySeconds(); seconds > 0 {
				return fmt.Errorf("refused: %s, try again in %d s", kind.LoginRefused.GetReason(), seconds)
			}
			return fmt.Errorf("refused: %s", kind.LoginRefused.GetReason())
		default:
			err = answer(ctx, socket, message)
		}
		if err != nil {
			return err
		}
	}
	client.socket, client.ended = socket, make(chan struct{})
	go client.stay(socket, client.ended)
	return nil
}

// stay answers the signs of life until the connection ends.
func (client *client) stay(socket *websocket.Conn, ended chan struct{}) {
	defer close(ended)
	for {
		message, err := read(context.Background(), socket)
		if err == nil {
			err = answer(context.Background(), socket, message)
		}
		if err != nil {
			if goodbye := new(goodbyeError); errors.As(err, &goodbye) {
				fmt.Fprintln(client.output, goodbye)
			}
			return
		}
	}
}

type goodbyeError struct{ reason playv1alpha1.Goodbye_Reason }

func (goodbye *goodbyeError) Error() string {
	return fmt.Sprintf("the server said goodbye: %s", goodbye.reason)
}

func answer(ctx context.Context, socket *websocket.Conn, message *playv1alpha1.ServerMessage) error {
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ServerMessage_AliveCheck:
		return write(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Alive{Alive: &playv1alpha1.Alive{Number: kind.AliveCheck.GetNumber()}}})
	case *playv1alpha1.ServerMessage_Goodbye:
		return &goodbyeError{kind.Goodbye.GetReason()}
	}
	return nil
}

func write(ctx context.Context, socket *websocket.Conn, message *playv1alpha1.ClientMessage) error {
	data, err := play.EncodeClient(message, play.MinimumClientMessageBytes)
	if err != nil {
		return err
	}
	if err := socket.Write(ctx, websocket.MessageBinary, data); err != nil {
		return errors.New("the connection broke")
	}
	return nil
}

func read(ctx context.Context, socket *websocket.Conn) (*playv1alpha1.ServerMessage, error) {
	kind, data, err := socket.Read(ctx)
	if err != nil {
		return nil, errors.New("the connection broke")
	}
	if kind != websocket.MessageBinary {
		return nil, play.ErrMalformed
	}
	return play.DecodeServer(data)
}
