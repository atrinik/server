package session

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"
)

type clock struct{ now time.Time }

func newTestRegistry() (*Registry, *clock) {
	clock := &clock{time.Unix(1_000, 0)}
	return NewRegistry(30*time.Second, func() time.Time { return clock.now }, func(Character) {}), clock
}

func mustResume(t *testing.T, registry *Registry, token Token) (*Seat, Token) {
	t.Helper()
	seat, next, err := registry.Resume(token)
	if err != nil {
		t.Fatal(err)
	}
	return seat, next
}

func mustHaveEnded(t *testing.T, registry *Registry, tokens ...Token) {
	t.Helper()
	for index, token := range tokens {
		if _, _, err := registry.Resume(token); !errors.Is(err, ErrTokenEnded) {
			t.Fatalf("token %d still works", index)
		}
	}
}

func isTaken(seat *Seat) bool {
	select {
	case <-seat.Taken():
		return true
	default:
		return false
	}
}

func TestComesBackUntilTheWindowEnds(t *testing.T) {
	t.Parallel()
	registry, clock := newTestRegistry()
	seat, token := registry.Login(1)
	clock.now = clock.now.Add(time.Hour) // While connected, time does not matter.
	registry.Expire()
	seat.Leave()
	clock.now = clock.now.Add(30*time.Second - 1)
	registry.Expire()
	seat, token = mustResume(t, registry, token)
	seat.Leave()
	clock.now = clock.now.Add(30 * time.Second)
	// Exactly at the end it is over, also before Expire has run.
	mustHaveEnded(t, registry, token)
	if present, connected := registry.Count(); present != 0 || connected != 0 || len(registry.tokens) != 0 {
		t.Fatalf("left behind: %d present, %d connected, %d tokens", present, connected, len(registry.tokens))
	}
}

func TestLostAnswerDoesNoHarm(t *testing.T) {
	t.Parallel()
	registry, _ := newTestRegistry()
	_, first := registry.Login(1)
	_, lost := mustResume(t, registry, first)
	// The answer with the second token got lost, so the first comes again.
	seat, third := mustResume(t, registry, first)
	mustHaveEnded(t, registry, lost)
	seat.TokenReceived()
	mustHaveEnded(t, registry, first)
	// Using the newest token also proves that it arrived.
	_, fourth := mustResume(t, registry, third)
	_, _ = mustResume(t, registry, fourth)
	mustHaveEnded(t, registry, third)
}

func TestLoginEndsAllEarlierTokensAndTheConnection(t *testing.T) {
	t.Parallel()
	registry, _ := newTestRegistry()
	_, first := registry.Login(1)
	old, second := mustResume(t, registry, first)
	other, otherToken := registry.Login(2)
	seat, newest := registry.Login(1)
	if !isTaken(old) || isTaken(seat) || isTaken(other) {
		t.Fatal("the wrong connection ended")
	}
	mustHaveEnded(t, registry, first, second)
	// The old connection has no say any more.
	old.TokenReceived()
	old.Leave()
	if present, connected := registry.Count(); present != 2 || connected != 2 {
		t.Fatalf("%d present, %d connected", present, connected)
	}
	mustResume(t, registry, newest)
	mustResume(t, registry, otherToken)
}

func TestOldConnectionCannotEndTheTokenOfTheNewOne(t *testing.T) {
	t.Parallel()
	registry, _ := newTestRegistry()
	old, first := registry.Login(1)
	_, _ = mustResume(t, registry, first) // Its answer gets lost.
	old.TokenReceived()                   // Arrives late.
	mustResume(t, registry, first)
}

func TestTokensStayOutOfText(t *testing.T) {
	t.Parallel()
	_, token := func() (*Seat, Token) { r, _ := newTestRegistry(); return r.Login(1) }()
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		if text := fmt.Sprintf(format, token); text != "[redacted]" {
			t.Fatalf("%s shows %s", format, text)
		}
	}
	if text := fmt.Sprintf("%v", struct{ Token Token }{token}); !strings.Contains(text, "redacted") {
		t.Fatal(text)
	}
}

func TestOneConnectionPerCharacterWhateverHappens(t *testing.T) {
	t.Parallel()
	registry := NewRegistry(time.Millisecond, time.Now, func(Character) {})
	var wait sync.WaitGroup
	for worker := range 8 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			random := rand.New(rand.NewPCG(1, uint64(worker)))
			var seat *Seat
			var token Token
			for range 2_000 {
				switch random.IntN(5) {
				case 0:
					seat, token = registry.Login(Character(random.IntN(3)))
				case 1:
					if next, newer, err := registry.Resume(token); err == nil {
						seat, token = next, newer
					}
				case 2:
					registry.Expire()
				case 3:
					if seat != nil {
						seat.Leave()
					}
				case 4:
					if seat != nil {
						seat.TokenReceived()
					}
				}
				registry.mu.Lock()
				seats := 0
				for _, current := range registry.characters {
					if current.seat != nil {
						seats++
						if isTaken(current.seat) {
							t.Error("a connection that ended has the character")
						}
					}
				}
				if seats != registry.seats || len(registry.tokens) > 2*len(registry.characters) {
					t.Errorf("%d seats counted as %d; %d tokens", seats, registry.seats, len(registry.tokens))
				}
				registry.mu.Unlock()
			}
		}()
	}
	wait.Wait()
}
