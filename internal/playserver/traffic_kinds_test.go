package playserver

import (
	"slices"
	"testing"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/observability"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Every kind of message has a counter of its own.
func TestEveryKindIsCounted(t *testing.T) {
	t.Parallel()
	check := func(all []string, message protoreflect.Message, kind func() string) {
		fields := message.Descriptor().Oneofs().ByName("message").Fields()
		found := []string{"unknown"}
		for index := range fields.Len() {
			field := fields.Get(index)
			message.Set(field, message.NewField(field))
			if slices.Contains(found, kind()) || !slices.Contains(all, kind()) {
				t.Errorf("%s counts as %s", field.Name(), kind())
			}
			found = append(found, kind())
			message.Clear(field)
		}
		if kind() != "unknown" || len(found) != len(all) {
			t.Error(found, "are not", all)
		}
	}
	sent, received := &playv1alpha1.ServerMessage{}, &playv1alpha1.ClientMessage{}
	check(observability.SentKinds, sent.ProtoReflect(), func() string { return sentKind(sent) })
	check(observability.ReceivedKinds, received.ProtoReflect(), func() string { return receivedKind(received) })
}

func TestTrafficIsCounted(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	player := harness.seeing()
	player.login("one")
	player.arrives()
	for _, line := range []string{
		`atrinik_messages_received_total{kind="hello"}`, `atrinik_messages_received_total{kind="login"}`,
		`atrinik_messages_sent_total{kind="hello"}`, `atrinik_messages_sent_total{kind="logged-in"}`,
		`atrinik_messages_sent_total{kind="arrived"}`,
	} {
		if count := harness.metric(line); count != 1 {
			t.Error(line, count)
		}
	}
	// After the last message the counters follow a moment later.
	harness.waitFor("all bytes are counted by kind", func() bool {
		for _, way := range []struct {
			direction, name string
			kinds           []string
		}{{"in", "received", observability.ReceivedKinds}, {"out", "sent", observability.SentKinds}} {
			messages, bytes := 0, 0
			for _, kind := range way.kinds {
				messages += harness.metric(`atrinik_messages_` + way.name + `_total{kind="` + kind + `"}`)
				bytes += harness.metric(`atrinik_message_bytes_` + way.name + `_total{kind="` + kind + `"}`)
			}
			if messages == 0 || messages != harness.metric(`atrinik_packets_total{direction="`+way.direction+`",result="accepted"}`) ||
				bytes != harness.metric(`atrinik_packet_bytes_total{direction="`+way.direction+`"}`) {
				return false
			}
		}
		return true
	})
}
