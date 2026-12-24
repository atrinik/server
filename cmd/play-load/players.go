package main

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/game"
	"github.com/coder/websocket"
	"golang.org/x/sync/errgroup"
)

var positionsNumber = uint64((&playv1alpha1.ServerMessage{}).ProtoReflect().Descriptor().Fields().ByName("positions").Number())

// playAll plays until the server ends the first connection.
func playAll(ctx context.Context, settings settings) error {
	group, ctx := errgroup.WithContext(ctx)
	for number := range settings.players {
		group.Go(func() error {
			// Not all at once, and not all in step.
			if !sleep(ctx, time.Duration(number)*2*time.Millisecond) {
				return nil
			}
			return playOne(ctx, settings, number+1)
		})
	}
	return group.Wait()
}

func sleep(ctx context.Context, duration time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(duration):
		return true
	}
}

// playOne logs in and walks, as a browser does.
func playOne(ctx context.Context, settings settings, number int) error {
	socket, _, err := websocket.Dial(ctx, "ws://"+settings.connect+"/v1/play", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {origin}}})
	if err != nil {
		return err
	}
	defer func() { _ = socket.CloseNow() }()
	socket.SetReadLimit(play.MaximumServerMessageBytes)
	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error {
		if err := send(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Hello{Hello: &playv1alpha1.ClientHello{
			Features: []playv1alpha1.Feature{playv1alpha1.Feature_FEATURE_WORLD, playv1alpha1.Feature_FEATURE_WALKING}}}}); err != nil {
			return err
		}
		hasArrived := false
		for {
			_, data, err := socket.Read(ctx)
			if err != nil {
				return err
			}
			if isPositions(data) {
				continue
			}
			message, err := play.DecodeServer(data)
			if err != nil {
				return err
			}
			switch kind := message.GetMessage().(type) {
			case *playv1alpha1.ServerMessage_Hello:
				err = send(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Login{
					Login: &playv1alpha1.Login{Name: fmt.Sprint(number), Password: "any"}}})
			case *playv1alpha1.ServerMessage_LoggedIn:
				err = send(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_TokenReceived{TokenReceived: &playv1alpha1.TokenReceived{}}})
			case *playv1alpha1.ServerMessage_AliveCheck:
				err = send(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Alive{Alive: &playv1alpha1.Alive{Number: kind.AliveCheck.GetNumber()}}})
			case *playv1alpha1.ServerMessage_Arrived:
				if !hasArrived {
					hasArrived = true
					group.Go(func() error { return walk(ctx, socket, settings, number) })
				}
			case *playv1alpha1.ServerMessage_Goodbye:
				err = fmt.Errorf("the server said goodbye: %s", kind.Goodbye.GetReason())
			case *playv1alpha1.ServerMessage_LoginRefused:
				err = fmt.Errorf("refused: %s", kind.LoginRefused.GetReason())
			}
			if err != nil {
				return err
			}
		}
	})
	return group.Wait()
}

// walk makes a step 20 times a second, and sends the last five each time.
func walk(ctx context.Context, socket *websocket.Conn, settings settings, number int) error {
	random := rand.New(rand.NewPCG(3, uint64(number)))
	walker := walker{crowd: settings.crowd}
	ticker := time.NewTicker(game.TickTime)
	defer ticker.Stop()
	var steps []*playv1alpha1.Step
	for last := uint32(1); ; last++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		way := walker.next(random)
		if steps = append(steps, &playv1alpha1.Step{X: int32(way.X), Y: int32(way.Y)}); len(steps) > 5 {
			steps = steps[1:]
		}
		if err := send(ctx, socket, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Steps{Steps: &playv1alpha1.Steps{Last: last, Steps: steps}}}); err != nil {
			return err
		}
	}
}

func send(ctx context.Context, socket *websocket.Conn, message *playv1alpha1.ClientMessage) error {
	data, err := play.EncodeClient(message, play.MinimumClientMessageBytes)
	if err != nil {
		return err
	}
	return socket.Write(ctx, websocket.MessageBinary, data)
}
