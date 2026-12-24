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
	if _, connected, _ := registry.Count(); len(registry.accounts) != 0 || connected != 0 || len(registry.tokens) != 0 {
		t.Fatalf("left behind: %d accounts, %d connected, %d tokens", len(registry.accounts), connected, len(registry.tokens))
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
	if _, connected, _ := registry.Count(); connected != 2 {
		t.Fatalf("%d connected", connected)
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

// watched is a registry that notes who is in the world.
type watched struct {
	*Registry
	clock *clock
	world map[Character]int
}

func newWatched() *watched {
	watched := &watched{clock: &clock{time.Unix(1_000, 0)}, world: make(map[Character]int)}
	watched.Registry = NewRegistry(30*time.Second, func() time.Time { return watched.clock.now }, func(character Character) { watched.world[character]-- })
	return watched
}

func (watched *watched) enter(t *testing.T, seat *Seat, character Character, wasThere bool) {
	t.Helper()
	if err := seat.Enter(character, wasThere, func() {
		if !wasThere {
			watched.world[character]++
		}
	}); err != nil {
		t.Fatal(err)
	}
}

func (watched *watched) pass(time time.Duration) {
	watched.clock.now = watched.clock.now.Add(time)
	watched.Expire()
}

// wants says which characters are in the world, and for which one the seat has.
func (watched *watched) wants(t *testing.T, seat *Seat, character Character, isPlaying bool) {
	t.Helper()
	if found, plays := seat.Character(); found != character || plays != isPlaying {
		t.Fatalf("character %d, playing: %v", found, plays)
	}
	for one, times := range watched.world {
		if want := map[bool]int{true: 1}[one == character]; times != want {
			t.Fatalf("character %d is in the world %d times", one, times)
		}
	}
}

func TestEnterAndLeave(t *testing.T) {
	t.Parallel()
	registry := newWatched()
	seat, _ := registry.Login(1)
	registry.wants(t, seat, 0, false)
	registry.enter(t, seat, 11, false)
	registry.wants(t, seat, 11, true)
	if present, connected, playing := registry.Count(); present != 1 || connected != 1 || playing != 1 || registry.Present(1) != 11 || registry.Present(2) != 0 {
		t.Fatal(present, connected, playing)
	}
	registry.pass(time.Hour)
	registry.wants(t, seat, 11, true)
	seat.LeaveWorld()
	seat.LeaveWorld()
	registry.wants(t, seat, 0, false)
	if err := seat.Enter(11, true, func() { t.Error("entered") }); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	registry.enter(t, seat, 12, false)
	registry.wants(t, seat, 12, true)
}

func TestComesBackToWhereThePlayerWas(t *testing.T) {
	t.Parallel()
	registry := newWatched()
	seat, token := registry.Login(1)
	seat.Leave()
	seat, token = mustResume(t, registry.Registry, token)
	registry.wants(t, seat, 0, false)
	registry.enter(t, seat, 11, false)
	seat.Leave()
	registry.pass(29 * time.Second)
	seat, _ = mustResume(t, registry.Registry, token)
	registry.wants(t, seat, 11, true)
	seat.Leave()
	registry.pass(30 * time.Second)
	registry.wants(t, seat, 0, false)
}

func TestCharacterWaitsAfterLoginElsewhere(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(*watched, *Seat) (*Seat, Token){
		"while playing": func(registry *watched, _ *Seat) (*Seat, Token) { return registry.Login(1) },
		"after a break": func(registry *watched, seat *Seat) (*Seat, Token) {
			seat.Leave()
			return registry.Login(1)
		},
		// Later breaks do not make the time longer.
		"with more breaks": func(registry *watched, _ *Seat) (*Seat, Token) {
			seat, token := registry.Login(1)
			for range 5 {
				seat.Leave()
				registry.pass(2 * time.Second)
				seat, token, _ = registry.Resume(token)
			}
			registry.clock.now = registry.clock.now.Add(-10 * time.Second)
			return seat, token
		},
		"at the list after a break": func(registry *watched, _ *Seat) (*Seat, Token) {
			seat, token := registry.Login(1)
			registry.enter(t, seat, 11, true)
			seat.Leave()
			registry.pass(10 * time.Second)
			seat, token, _ = registry.Resume(token)
			seat.StopPlaying()
			registry.clock.now = registry.clock.now.Add(-10 * time.Second)
			return seat, token
		},
		"at the list after coming back": func(registry *watched, _ *Seat) (*Seat, Token) {
			seat, token := registry.Login(1)
			registry.enter(t, seat, 11, true)
			registry.pass(time.Hour)
			seat, token, _ = registry.Resume(token)
			seat.StopPlaying()
			return seat, token
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			registry := newWatched()
			first, _ := registry.Login(1)
			registry.enter(t, first, 11, false)
			seat, token := prepare(registry, first)
			registry.wants(t, seat, 11, false)
			if err := first.Enter(11, true, nil); !errors.Is(err, ErrTaken) {
				t.Fatal(err)
			}
			first.LeaveWorld() // It has no say.
			registry.pass(29 * time.Second)
			registry.wants(t, seat, 11, false)
			select {
			case <-seat.Changed():
				t.Fatal("nothing has changed")
			default:
			}
			registry.pass(time.Second)
			registry.wants(t, seat, 0, false)
			<-seat.Changed()
			mustResume(t, registry.Registry, token) // The session goes on.
		})
	}
}

func TestEnteringAfterLoginElsewhere(t *testing.T) {
	t.Parallel()
	registry := newWatched()
	first, _ := registry.Login(1)
	registry.enter(t, first, 11, false)
	seat, _ := registry.Login(1)
	if err := seat.Enter(11, false, nil); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	registry.enter(t, seat, 11, true)
	registry.pass(time.Hour)
	registry.wants(t, seat, 11, true)
	seat, _ = registry.Login(1)
	registry.enter(t, seat, 12, false) // The other one leaves.
	registry.wants(t, seat, 12, true)
}

func TestOneConnectionPerAccountWhateverHappens(t *testing.T) {
	t.Parallel()
	var world sync.Map // whose accounts are the characters divided by 10
	left := func(character Character) {
		if _, was := world.LoadAndDelete(character); !was {
			t.Error("left twice:", character)
		}
	}
	registry := NewRegistry(time.Millisecond, time.Now, left)
	var wait sync.WaitGroup
	for worker := range 8 {
		wait.Go(func() {
			random := rand.New(rand.NewPCG(1, uint64(worker)))
			var seat *Seat
			var token Token
			for range 2_000 {
				action := random.IntN(7)
				switch {
				case action == 0:
					seat, token = registry.Login(Account(random.IntN(3)))
				case action == 1:
					if next, newer, err := registry.Resume(token); err == nil {
						seat, token = next, newer
					}
				case action == 2:
					registry.Expire()
				case seat == nil:
				case action == 3:
					seat.Leave()
				case action == 4:
					seat.TokenReceived()
				case action == 5:
					character := Character(int(seat.Account())*10 + 1 + random.IntN(2))
					there, _ := seat.Character()
					_ = seat.Enter(character, there == character, func() {
						if _, was := world.LoadOrStore(character, true); was != (there == character) {
							t.Error("entered twice, or not at all:", character)
						}
					})
				case action == 6:
					seat.LeaveWorld()
				}
				registry.mu.Lock()
				seats, characters := 0, 0
				for account, current := range registry.accounts {
					if current.character != 0 {
						characters++
						if _, is := world.Load(current.character); !is || Account(current.character/10) != account {
							t.Error("not in the world:", current.character)
						}
					}
					if current.seat != nil {
						seats++
						if isTaken(current.seat) {
							t.Error("a connection that ended has the account")
						}
					}
				}
				world.Range(func(any, any) bool { characters--; return true })
				if seats != registry.seats || len(registry.tokens) > 2*len(registry.accounts) || characters != 0 {
					t.Errorf("%d seats counted as %d; %d tokens; %d characters too many", seats, registry.seats, len(registry.tokens), characters)
				}
				registry.mu.Unlock()
			}
		})
	}
	wait.Wait()
}
