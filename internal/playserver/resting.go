package playserver

import (
	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/game"
)

// restRequest translates a request to sit down or stand up. It returns nil if
// the message is something else.
func restRequest(message *playv1alpha1.ClientMessage) *game.Request {
	kind, isSit := message.GetMessage().(*playv1alpha1.ClientMessage_Sit)
	if !isSit {
		return nil
	}
	return &game.Request{Number: kind.Sit.GetRequest(), Act: game.Rest, Down: kind.Sit.GetDown(), LastStep: kind.Sit.GetLastStep()}
}

// sitting returns nil for whoever stands.
func sitting(sits game.Sitting) *playv1alpha1.Sitting {
	if sits == (game.Sitting{}) {
		return nil
	}
	return &playv1alpha1.Sitting{From: sits.From, Seated: sits.Seated}
}
