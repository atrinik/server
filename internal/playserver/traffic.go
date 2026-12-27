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
	case *playv1alpha1.ServerMessage_Characters:
		return "characters"
	case *playv1alpha1.ServerMessage_Refused:
		return "refused"
	case *playv1alpha1.ServerMessage_Leaving:
		return "leaving"
	case *playv1alpha1.ServerMessage_Saving:
		return "saving"
	case *playv1alpha1.ServerMessage_Done:
		return "done"
	case *playv1alpha1.ServerMessage_Inventory:
		return "inventory"
	case *playv1alpha1.ServerMessage_Contents:
		return "contents"
	case *playv1alpha1.ServerMessage_Closed:
		return "closed"
	case *playv1alpha1.ServerMessage_ItemDetails:
		return "item-details"
	case *playv1alpha1.ServerMessage_Reading:
		return "reading"
	case *playv1alpha1.ServerMessage_Own:
		return "own"
	case *playv1alpha1.ServerMessage_Targeted:
		return "targeted"
	case *playv1alpha1.ServerMessage_Fight:
		return "fight"
	case *playv1alpha1.ServerMessage_Died:
		return "died"
	case *playv1alpha1.ServerMessage_Speech:
		return "speech"
	case *playv1alpha1.ServerMessage_TalkEnded:
		return "talk-ended"
	case *playv1alpha1.ServerMessage_Line:
		return "line"
	case *playv1alpha1.ServerMessage_Journal:
		return "journal"
	case *playv1alpha1.ServerMessage_Trade:
		return "trade"
	case *playv1alpha1.ServerMessage_TradeEnded:
		return "trade-ended"
	case *playv1alpha1.ServerMessage_Calendar:
		return "calendar"
	case *playv1alpha1.ServerMessage_Weather:
		return "weather"
	case *playv1alpha1.ServerMessage_Lightning:
		return "lightning"
	case *playv1alpha1.ServerMessage_WeatherCalled:
		return "weather-called"
	case *playv1alpha1.ServerMessage_Dyed:
		return "dyed"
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
	case *playv1alpha1.ClientMessage_Register:
		return "register"
	case *playv1alpha1.ClientMessage_MakeCharacter:
		return "make-character"
	case *playv1alpha1.ClientMessage_NameCharacter:
		return "name-character"
	case *playv1alpha1.ClientMessage_Enter:
		return "enter"
	case *playv1alpha1.ClientMessage_Leave:
		return "leave"
	case *playv1alpha1.ClientMessage_Stay:
		return "stay"
	case *playv1alpha1.ClientMessage_Take:
		return "take"
	case *playv1alpha1.ClientMessage_TakeAll:
		return "take-all"
	case *playv1alpha1.ClientMessage_Drop:
		return "drop"
	case *playv1alpha1.ClientMessage_DropMoney:
		return "drop-money"
	case *playv1alpha1.ClientMessage_Put:
		return "put"
	case *playv1alpha1.ClientMessage_Wear:
		return "wear"
	case *playv1alpha1.ClientMessage_TakeOff:
		return "take-off"
	case *playv1alpha1.ClientMessage_UseBag:
		return "use-bag"
	case *playv1alpha1.ClientMessage_UseItem:
		return "use-item"
	case *playv1alpha1.ClientMessage_Examine:
		return "examine"
	case *playv1alpha1.ClientMessage_Open:
		return "open"
	case *playv1alpha1.ClientMessage_Close:
		return "close"
	case *playv1alpha1.ClientMessage_Target:
		return "target"
	case *playv1alpha1.ClientMessage_Shoot:
		return "shoot"
	case *playv1alpha1.ClientMessage_Cast:
		return "cast"
	case *playv1alpha1.ClientMessage_SetQuickSlot:
		return "set-quick-slot"
	case *playv1alpha1.ClientMessage_Talk:
		return "talk"
	case *playv1alpha1.ClientMessage_Answer:
		return "answer"
	case *playv1alpha1.ClientMessage_EndTalk:
		return "end-talk"
	case *playv1alpha1.ClientMessage_Accept:
		return "accept"
	case *playv1alpha1.ClientMessage_Sell:
		return "sell"
	case *playv1alpha1.ClientMessage_EndTrade:
		return "end-trade"
	case *playv1alpha1.ClientMessage_Sit:
		return "sit"
	case *playv1alpha1.ClientMessage_Dye:
		return "dye"
	}
	return "unknown"
}
