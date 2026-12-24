package playserver

import (
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// relay passes UDP packets on between browsers and the server, or loses,
// doubles and delays them.
type relay struct {
	front   net.PacketConn
	server  net.Addr
	treat   atomic.Pointer[treatment]
	mu      sync.Mutex
	outward map[string]net.PacketConn
	toward  atomic.Int64 // packets for the server
}

// treatment returns after how long each copy of a packet arrives. Without one
// it is lost.
type treatment func(toServer bool) []time.Duration

func asIs(bool) []time.Duration { return []time.Duration{0} }

func lost(bool) []time.Duration { return nil }

// badly loses one packet of ten, doubles one, and lets some overtake others.
func badly(bool) []time.Duration {
	late := func() time.Duration { return time.Duration(5+rand.IntN(30)) * time.Millisecond }
	switch rand.IntN(10) {
	case 0:
		return nil
	case 1:
		return []time.Duration{late(), late() + 100*time.Millisecond}
	default:
		return []time.Duration{late()}
	}
}

func newRelay(t *testing.T, server string, treat treatment) *relay {
	t.Helper()
	front, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address, err := net.ResolveUDPAddr("udp", server)
	if err != nil {
		t.Fatal(err)
	}
	relay := &relay{front: front, server: address, outward: make(map[string]net.PacketConn)}
	relay.set(treat)
	t.Cleanup(relay.close)
	go relay.run()
	return relay
}

func (relay *relay) set(treat treatment) { relay.treat.Store(&treat) }

func (relay *relay) address() string { return relay.front.LocalAddr().String() }

func (relay *relay) close() {
	_ = relay.front.Close()
	relay.mu.Lock()
	defer relay.mu.Unlock()
	for _, back := range relay.outward {
		_ = back.Close()
	}
}

func (relay *relay) pass(toServer bool, data []byte, by net.PacketConn, to net.Addr) {
	data = append([]byte(nil), data...)
	for _, delay := range (*relay.treat.Load())(toServer) {
		if delay == 0 {
			_, _ = by.WriteTo(data, to)
			continue
		}
		time.AfterFunc(delay, func() { _, _ = by.WriteTo(data, to) })
	}
}

func (relay *relay) run() {
	buffer := make([]byte, 2048)
	for {
		size, browser, err := relay.front.ReadFrom(buffer)
		if err != nil {
			return
		}
		relay.mu.Lock()
		back := relay.outward[browser.String()]
		if back == nil {
			if back, err = net.ListenPacket("udp", "127.0.0.1:0"); err != nil {
				relay.mu.Unlock()
				return
			}
			relay.outward[browser.String()] = back
			go func() {
				buffer := make([]byte, 2048)
				for {
					size, _, err := back.ReadFrom(buffer)
					if err != nil {
						return
					}
					relay.pass(false, buffer[:size], relay.front, browser)
				}
			}()
		}
		relay.mu.Unlock()
		relay.toward.Add(1)
		relay.pass(true, buffer[:size], back, relay.server)
	}
}
