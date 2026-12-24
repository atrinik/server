// Package session knows which connection plays for which account and with which
// character, and lets a player come back after the connection broke.
package session

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"sync"
	"time"
)

// Account identifies an account, apart from its name.
type Account int64

// Character identifies a character, apart from its account and name.
type Character int64

// Token lets a browser come back. It is a secret, like a password.
type Token [32]byte

// String keeps a token out of logs and errors.
func (Token) String() string { return "[redacted]" }

// GoString keeps a token out of logs and errors.
func (Token) GoString() string { return "[redacted]" }

var (
	// ErrTokenEnded means that the player has to log in again.
	ErrTokenEnded = errors.New("token has ended")
	// ErrTaken means that another connection has the account now.
	ErrTaken = errors.New("another connection has the account")
	// ErrChanged means that a character has left the world, or is there after
	// all.
	ErrChanged = errors.New("the character is not where it was")
)

type tokenHash [sha256.Size]byte

// presence is an account with a connection or shortly after.
type presence struct {
	account Account
	// The server accepts the newest token, and the one before it until the
	// browser has the newest.
	newest      tokenHash
	previous    tokenHash
	hasPrevious bool
	seat        *Seat
	// When the session ends, if it has no seat.
	ends time.Time

	// character is the one in the world, or 0. The player is there with it, or
	// at the list after a login from elsewhere.
	character Character
	isPlaying bool
	// When the character leaves the world, unless somebody plays with it.
	leaves time.Time
}

// Seat is one connection's hold on an account.
type Seat struct {
	registry *Registry
	number   uint64
	presence *presence
	taken    chan struct{}
	changed  chan struct{}
}

// Registry holds every account that is logged in. It keeps only hashes of
// tokens.
type Registry struct {
	window time.Duration
	now    func() time.Time
	left   func(Character)

	mu       sync.Mutex
	accounts map[Account]*presence
	tokens   map[tokenHash]*presence
	seats    int
	lastSeat uint64
}

// NewRegistry creates a registry. A session without a connection lasts for the
// window, and a character that nobody plays stays in the world for as long.
// Then left is called; it must not wait or use the registry.
func NewRegistry(window time.Duration, now func() time.Time, left func(Character)) *Registry {
	return &Registry{window: window, now: now, left: left, accounts: make(map[Account]*presence), tokens: make(map[tokenHash]*presence)}
}

// Login gives the account to a new connection after a login with the password.
// All earlier tokens end, and so does an earlier connection. The player is at
// the list then.
func (registry *Registry) Login(account Account) (*Seat, Token) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	current := registry.accounts[account]
	if current == nil {
		current = &presence{account: account}
		registry.accounts[account] = current
	} else {
		registry.expire(current)
		registry.endTokens(current)
		registry.accounts[account] = current // Its time may just have been over.
	}
	current.stopPlaying(registry)
	return registry.sit(current)
}

// Resume gives the account to a new connection that has a token. The token
// stays valid until the browser has the new one.
func (registry *Registry) Resume(token Token) (*Seat, Token, error) {
	hash := tokenHash(sha256.Sum256(token[:]))
	registry.mu.Lock()
	defer registry.mu.Unlock()
	current := registry.tokens[hash]
	if current == nil {
		return nil, Token{}, ErrTokenEnded
	}
	if registry.expire(current); registry.accounts[current.account] != current {
		return nil, Token{}, ErrTokenEnded
	}
	if current.isPlaying && current.seat != nil {
		current.leaves = registry.now().Add(registry.window) // As if the line had broken now.
	}
	// Whichever token it is, the browser has no newer one: the other one ends.
	registry.endTokens(current)
	current.previous, current.hasPrevious = hash, true
	registry.tokens[hash] = current
	seat, next := registry.sit(current)
	return seat, next, nil
}

func (registry *Registry) sit(current *presence) (*Seat, Token) {
	if current.seat != nil {
		close(current.seat.taken)
	} else {
		registry.seats++
	}
	var token Token
	_, _ = rand.Read(token[:]) // It never fails; Go ends the program instead.
	current.newest = sha256.Sum256(token[:])
	registry.tokens[current.newest] = current
	registry.lastSeat++
	current.seat = &Seat{registry: registry, number: registry.lastSeat, presence: current, taken: make(chan struct{}), changed: make(chan struct{}, 1)}
	return current.seat, token
}

func (registry *Registry) endTokens(current *presence) {
	delete(registry.tokens, current.newest)
	if current.hasPrevious {
		delete(registry.tokens, current.previous)
		current.hasPrevious = false
	}
}

// stopPlaying lets the character wait for its player, who is not there any
// more. The time counts from when the player last had it.
func (current *presence) stopPlaying(registry *Registry) {
	if current.isPlaying && current.seat != nil {
		current.leaves = registry.now().Add(registry.window)
	}
	current.isPlaying = false
}

// takeOut takes the character out of the world, if there is one.
func (registry *Registry) takeOut(current *presence) {
	if current.character != 0 {
		registry.left(current.character)
	}
	current.character, current.isPlaying = 0, false
}

// expire ends what is over by now: first the character's time, then that of
// the session.
func (registry *Registry) expire(current *presence) {
	now := registry.now()
	if current.character != 0 && !(current.isPlaying && current.seat != nil) && !now.Before(current.leaves) {
		registry.takeOut(current)
		if current.seat != nil {
			select {
			case current.seat.changed <- struct{}{}:
			default:
			}
		}
	}
	if current.seat == nil && !now.Before(current.ends) {
		registry.takeOut(current)
		registry.endTokens(current)
		delete(registry.accounts, current.account)
	}
}

// Expire takes out characters that nobody came back for, and ends sessions.
func (registry *Registry) Expire() {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	for _, current := range registry.accounts {
		registry.expire(current)
	}
}

// Count returns how many accounts have a session, how many of them have a
// connection, and how many of those play.
func (registry *Registry) Count() (sessions, connected, playing int) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	for _, current := range registry.accounts {
		if current.isPlaying && current.seat != nil {
			playing++
		}
	}
	return len(registry.accounts), registry.seats, playing
}

// Present returns the character of an account that is in the world, or 0.
func (registry *Registry) Present(account Account) Character {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if current := registry.accounts[account]; current != nil {
		registry.expire(current)
		return current.character
	}
	return 0
}

// Account is whose seat it is.
func (seat *Seat) Account() Account { return seat.presence.account }

// Number is higher than that of every earlier seat.
func (seat *Seat) Number() uint64 { return seat.number }

// Taken is closed when another connection got the account.
func (seat *Seat) Taken() <-chan struct{} { return seat.taken }

// Changed receives when the character has left the world because its time was
// over.
func (seat *Seat) Changed() <-chan struct{} { return seat.changed }

// Character returns the one in the world, or 0, and whether the player is
// there with it.
func (seat *Seat) Character() (character Character, isPlaying bool) {
	seat.registry.mu.Lock()
	defer seat.registry.mu.Unlock()
	return seat.presence.character, seat.presence.isPlaying
}

// Enter brings a character into the world, or back to one that is there. If
// another one of the account is there, that one leaves. The caller says whether
// the character was there when it looked. While enter runs nobody else gets the
// account, and nobody leaves; it must not wait or use the registry.
func (seat *Seat) Enter(character Character, wasThere bool, enter func()) error {
	registry := seat.registry
	registry.mu.Lock()
	defer registry.mu.Unlock()
	current := seat.presence
	if current.seat != seat {
		return ErrTaken
	}
	if (current.character == character) != wasThere {
		return ErrChanged
	}
	if !wasThere {
		registry.takeOut(current)
	}
	current.character, current.isPlaying = character, true
	enter()
	return nil
}

// StopPlaying leads a player who has just come back to the list without the
// character. Its time counts from when the player last had it.
func (seat *Seat) StopPlaying() {
	seat.registry.mu.Lock()
	defer seat.registry.mu.Unlock()
	if seat.presence.seat == seat {
		seat.presence.isPlaying = false
	}
}

// LeaveWorld takes the character out of the world. The player is at the list
// then.
func (seat *Seat) LeaveWorld() {
	seat.registry.mu.Lock()
	defer seat.registry.mu.Unlock()
	if seat.presence.seat == seat {
		seat.registry.takeOut(seat.presence)
	}
}

// TokenReceived ends the token before the newest one.
func (seat *Seat) TokenReceived() {
	registry := seat.registry
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if current := seat.presence; current.seat == seat && current.hasPrevious {
		delete(registry.tokens, current.previous)
		current.hasPrevious = false
	}
}

// Leave says that the connection has ended. The session waits for the player to
// come back. It does nothing if another connection has the account.
func (seat *Seat) Leave() {
	registry := seat.registry
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if current := seat.presence; current.seat == seat {
		current.ends = registry.now().Add(registry.window)
		if current.isPlaying {
			current.leaves = current.ends
		}
		current.seat = nil
		registry.seats--
	}
}
