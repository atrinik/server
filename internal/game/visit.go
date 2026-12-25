package game

import (
	"cmp"
	"errors"
	"slices"
	"sync"
)

// mostWaitingBytes is how much a slow connection may leave behind.
const mostWaitingBytes = 256 << 10

var (
	// ErrSlow means that a connection did not take away what its player was
	// told.
	ErrSlow = errors.New("the connection is too slow")
	// ErrBroken means that a mistake in the game has ended the visit.
	ErrBroken = errors.New("the game made a mistake")
)

// Direction is where one step goes, with x to the east and y to the south.
// Only the direction counts. Without one the character stands still.
type Direction struct{ X, Y int8 }

// Tile is a tile of the plane that the player is on.
type Tile struct{ Level, X, Y int32 }

type step struct {
	number uint32
	x, y   int8
}

type wish struct {
	arrival uint32
	tile    Tile
}

// Visit is a connection's view of the game. Both sides may use it at any time.
type Visit struct {
	wake chan struct{}

	mu       sync.Mutex
	steps    []step
	received uint32 // the newest step that has come
	asked    bool   // steps have come since the last answer
	wish     *wish
	requests []Request
	// isAnswering: the game has answered a request, and the player does not have
	// the answer yet.
	isAnswering bool
	updates     []Update
	waiting     int // bytes, about
	dropped     int // positions, since the last TakeDropped
	err         error
}

func newVisit() *Visit { return &Visit{wake: make(chan struct{}, 1)} }

// Steps hands over the steps up to and with number last. Those that have come
// before are left out.
func (visit *Visit) Steps(last uint32, directions []Direction) {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	visit.asked = true
	for index, direction := range directions {
		number := last - uint32(len(directions)-1-index)
		if number <= visit.received {
			continue
		}
		visit.received = number
		visit.steps = append(visit.steps, step{number, direction.X, direction.Y})
	}
	// The rest came too late to be made.
	if extra := len(visit.steps) - mostLateSteps - mostStepsPerTick; extra > 0 {
		visit.steps = append(visit.steps[:0], visit.steps[extra:]...)
	}
}

// UseExit asks for the exit on a tile. Only the newest wish counts.
func (visit *Visit) UseExit(arrival uint32, tile Tile) {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	visit.wish = &wish{arrival, tile}
}

// Wake receives when there may be something to take.
func (visit *Visit) Wake() <-chan struct{} { return visit.wake }

// Take returns what the player is told next, or why the visit has ended.
func (visit *Visit) Take() ([]Update, error) {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	updates := visit.updates
	visit.updates, visit.waiting = nil, 0
	return updates, visit.err
}

// TakeDropped returns how many positions newer ones have replaced since the
// last time, before anybody took them.
func (visit *Visit) TakeDropped() int {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	dropped := visit.dropped
	visit.dropped = 0
	return dropped
}

// newest is the number of the newest step that has come.
func (visit *Visit) newest() uint32 {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	return visit.received
}

func (visit *Visit) takeWish() *wish {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	wish := visit.wish
	visit.wish = nil
	return wish
}

func (visit *Visit) takeStep() (step, bool) {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	if len(visit.steps) == 0 {
		return step{}, false
	}
	next := visit.steps[0]
	visit.steps = append(visit.steps[:0], visit.steps[1:]...)
	return next, true
}

// leaveOut drops the oldest steps until no more than count wait. It returns
// the last one that it dropped, or 0.
func (visit *Visit) leaveOut(count int) uint32 {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	extra := len(visit.steps) - count
	if extra <= 0 {
		return 0
	}
	last := visit.steps[extra-1].number
	visit.steps = append(visit.steps[:0], visit.steps[extra:]...)
	return last
}

// takeAsked says whether the player waits for an answer to steps.
func (visit *Visit) takeAsked() bool {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	asked := visit.asked
	visit.asked = false
	return asked
}

// give adds an update, and leaves it to the caller to signal. Of positions, only
// the newest count: the last update has them all.
func (visit *Visit) give(update Update) {
	visit.mu.Lock()
	if visit.err == nil {
		if last := len(visit.updates) - 1; last >= 0 {
			before := &visit.updates[last]
			positions := before.positions() + update.positions()
			if update.Arrived == nil {
				update.keep(before)
			}
			visit.dropped += positions - update.positions()
			before.Self, before.Moved = nil, nil
			if before.isEmpty() {
				visit.updates = visit.updates[:last]
			}
		}
		visit.updates = append(visit.updates, update)
		if visit.waiting += update.size(); visit.waiting > mostWaitingBytes {
			visit.updates, visit.err = nil, ErrSlow
		}
	}
	visit.mu.Unlock()
}

// keep takes over the positions of the update before, where there are no newer
// ones. Whoever is not mentioned since has not moved, or is not to be told of.
func (update *Update) keep(before *Update) {
	if update.Self == nil {
		update.Self = before.Self
	}
	if len(before.Moved) == 0 {
		return
	}
	// Every list is in the order of the numbers.
	byID := func(one Other, id uint32) int { return cmp.Compare(one.ID, id) }
	moved := make([]Other, 0, len(before.Moved)+len(update.Moved))
	newer := update.Moved
	for _, one := range before.Moved {
		for len(newer) > 0 && newer[0].ID < one.ID {
			moved, newer = append(moved, newer[0]), newer[1:]
		}
		if len(newer) > 0 && newer[0].ID == one.ID {
			continue
		}
		if update.Sight != nil {
			_, hasMoved := slices.BinarySearchFunc(update.Sight.Moved, one.ID, byID)
			_, isGone := slices.BinarySearch(update.Sight.Gone, one.ID)
			// These are not in order: some are known already.
			isDescribed := slices.ContainsFunc(update.Sight.Others, func(newcomer Newcomer) bool { return newcomer.ID == one.ID })
			if hasMoved || isGone || isDescribed {
				continue
			}
		}
		moved = append(moved, one)
	}
	update.Moved = append(moved, newer...)
}

// isBehind says whether so much waits that what is only for showing is better
// left out.
func (visit *Visit) isBehind() bool {
	visit.mu.Lock()
	defer visit.mu.Unlock()
	return visit.waiting > mostWaitingBytes/4
}

func (visit *Visit) fail(err error) {
	visit.mu.Lock()
	visit.err = err
	visit.mu.Unlock()
	visit.signal()
}

func (visit *Visit) signal() {
	select {
	case visit.wake <- struct{}{}:
	default:
	}
}
