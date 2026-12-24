package playserver

import (
	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/observability"
)

// traffic counts messages. It has every counter ready, because in a crowd many
// thousand are sent in a second.
type traffic struct {
	packets, bytes observability.Count
	kinds          map[string]kindTraffic
}

type kindTraffic struct{ messages, bytes observability.Count }

func newTraffic(metrics *observability.Registry, direction, way string, kinds []string) traffic {
	counter := func(name string, labels map[string]string) observability.Count {
		count, _ := metrics.Count(name, labels) // Without a counter, nothing is counted.
		return count
	}
	traffic := traffic{
		packets: counter("atrinik_packets_total", map[string]string{"direction": direction, "result": "accepted"}),
		bytes:   counter("atrinik_packet_bytes_total", map[string]string{"direction": direction}),
		kinds:   make(map[string]kindTraffic, len(kinds)),
	}
	for _, kind := range kinds {
		labels := map[string]string{"kind": kind}
		traffic.kinds[kind] = kindTraffic{counter("atrinik_messages_"+way+"_total", labels), counter("atrinik_message_bytes_"+way+"_total", labels)}
	}
	return traffic
}

// add counts one message.
func (traffic *traffic) add(kind string, bytes int) {
	counts := traffic.kinds[kind]
	counts.messages.Add(1)
	counts.bytes.Add(uint64(bytes))
}

func sentKind(message *playv1alpha1.ServerMessage) string {
	switch message.GetMessage().(type) {
	case *playv1alpha1.ServerMessage_Positions:
		return "positions"
	case *playv1alpha1.ServerMessage_Sight:
		return "sight"
	case *playv1alpha1.ServerMessage_Pieces:
		return "pieces"
	case *playv1alpha1.ServerMessage_Place:
		return "place"
	case *playv1alpha1.ServerMessage_Arrived:
		return "arrived"
	case *playv1alpha1.ServerMessage_AliveCheck:
		return "alive-check"
	case *playv1alpha1.ServerMessage_Hello:
		return "hello"
	case *playv1alpha1.ServerMessage_LoggedIn:
		return "logged-in"
	case *playv1alpha1.ServerMessage_LoginRefused:
		return "login-refused"
	case *playv1alpha1.ServerMessage_Goodbye:
		return "goodbye"
	}
	return "unknown"
}

func receivedKind(message *playv1alpha1.ClientMessage) string {
	switch message.GetMessage().(type) {
	case *playv1alpha1.ClientMessage_Steps:
		return "steps"
	case *playv1alpha1.ClientMessage_Alive:
		return "alive"
	case *playv1alpha1.ClientMessage_UseExit:
		return "use-exit"
	case *playv1alpha1.ClientMessage_Corrections:
		return "corrections"
	case *playv1alpha1.ClientMessage_Hello:
		return "hello"
	case *playv1alpha1.ClientMessage_Login:
		return "login"
	case *playv1alpha1.ClientMessage_Resume:
		return "resume"
	case *playv1alpha1.ClientMessage_TokenReceived:
		return "token-received"
	}
	return "unknown"
}
