// Package session knows which connection plays which character, and lets a
// player come back after the connection broke.
package session

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"sync"
	"time"
)

// Character identifies a character, apart from its account and name.
type Character int64

// Token lets a browser come back. It is a secret, like a password.
type Token [32]byte

// String keeps a token out of logs and errors.
func (Token) String() string { return "[redacted]" }

// GoString keeps a token out of logs and errors.
func (Token) GoString() string { return "[redacted]" }

// ErrTokenEnded means that the player has to log in again.
var ErrTokenEnded = errors.New("token has ended")

type tokenHash [sha256.Size]byte

// presence is a character in the world, with a connection or shortly after.
type presence struct {
	character Character
	// The server accepts the newest token, and the one before it until the
	// browser has the newest.
	newest      tokenHash
	previous    tokenHash
	hasPrevious bool
	seat        *Seat
	// When the character leaves the world, if it has no seat.
	leaves time.Time
}

// Seat is one connection's hold on a character.
type Seat struct {
	registry *Registry
	number   uint64
	presence *presence
	taken    chan struct{}
}

// Registry holds every character in the world. It keeps only hashes of tokens.
type Registry struct {
	window time.Duration
	now    func() time.Time
	left   func(Character)

	mu         sync.Mutex
	characters map[Character]*presence
	tokens     map[tokenHash]*presence
	seats      int
	lastSeat   uint64
}

// NewRegistry creates a registry. A character without a connection stays for
// the window. Then left is called; it must not wait or use the registry.
func NewRegistry(window time.Duration, now func() time.Time, left func(Character)) *Registry {
	return &Registry{window: window, now: now, left: left, characters: make(map[Character]*presence), tokens: make(map[tokenHash]*presence)}
}

// Login gives the character to a new connection after a login with the
// password. All earlier tokens end, and so does an earlier connection.
func (registry *Registry) Login(character Character) (*Seat, Token) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	current := registry.characters[character]
	if current == nil {
		current = &presence{character: character}
		registry.characters[character] = current
	} else {
		registry.endTokens(current)
	}
	return registry.sit(current)
}

// Resume gives the character to a new connection that has a token. The token
// stays valid until the browser has the new one.
func (registry *Registry) Resume(token Token) (*Seat, Token, error) {
	hash := tokenHash(sha256.Sum256(token[:]))
	registry.mu.Lock()
	defer registry.mu.Unlock()
	current := registry.tokens[hash]
	if current == nil {
		return nil, Token{}, ErrTokenEnded
	}
	if registry.gone(current) {
		registry.remove(current)
		return nil, Token{}, ErrTokenEnded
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
	current.seat = &Seat{registry: registry, number: registry.lastSeat, presence: current, taken: make(chan struct{})}
	return current.seat, token
}

func (registry *Registry) endTokens(current *presence) {
	delete(registry.tokens, current.newest)
	if current.hasPrevious {
		delete(registry.tokens, current.previous)
		current.hasPrevious = false
	}
}

func (registry *Registry) gone(current *presence) bool {
	return current.seat == nil && !registry.now().Before(current.leaves)
}

func (registry *Registry) remove(current *presence) {
	registry.endTokens(current)
	delete(registry.characters, current.character)
	registry.left(current.character)
}

// Expire removes characters whose time to come back is over.
func (registry *Registry) Expire() {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	for _, current := range registry.characters {
		if registry.gone(current) {
			registry.remove(current)
		}
	}
}

// Count returns how many characters are in the world, and how many of them
// have a connection.
func (registry *Registry) Count() (present, connected int) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	return len(registry.characters), registry.seats
}

// Character is whose seat it is.
func (seat *Seat) Character() Character { return seat.presence.character }

// Number is higher than that of every earlier seat.
func (seat *Seat) Number() uint64 { return seat.number }

// Taken is closed when another connection got the character.
func (seat *Seat) Taken() <-chan struct{} { return seat.taken }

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

// Leave says that the connection has ended. The character waits for the player
// to come back. It does nothing if another connection has the character.
func (seat *Seat) Leave() {
	registry := seat.registry
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if current := seat.presence; current.seat == seat {
		current.seat = nil
		current.leaves = registry.now().Add(registry.window)
		registry.seats--
	}
}
