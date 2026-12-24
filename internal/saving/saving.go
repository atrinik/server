// Package saving writes what the game hands over to storage, at its own pace.
// The game never waits for it.
package saving

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/session"
)

const (
	// pause is the time from the beginning of one save to that of the next.
	pause = time.Second
	// slowSave is how long a save may take before it counts as failed, though
	// it may still succeed.
	slowSave = 10 * time.Second
	// failingAfter is how old something may be that is not saved before nobody
	// new is let in.
	failingAfter = time.Minute
)

// ErrNotSaved means that something could not be saved before the server ended.
var ErrNotSaved = errors.New("what the last players did could not be saved")

// Saved is a character to be saved, with the parts that have changed.
type Saved struct {
	ID      session.Character
	State   character.State
	Changed character.Set
}

// Store keeps characters.
type Store interface {
	// Save writes all of them or none.
	Save(context.Context, []Saved) error
	// Load returns an empty state for a character that was never saved.
	Load(context.Context, session.Character) (character.State, error)
}

// Report is how one save went.
type Report struct {
	Characters int
	Took       time.Duration
	Err        error
}

// Options are what a Saver needs.
type Options struct {
	Store Store
	// Reported is called after each try, and Working when saving stops working
	// and when it works again. Neither may be nil.
	Reported func(Report)
	Working  func(bool)
	// Now is the clock, if it is not that of the computer.
	Now func() time.Time
}

// Saver holds what is not saved yet. Characters that have left the world stay
// here until they are, so that nobody comes back as an older self.
type Saver struct {
	options Options
	wake    chan struct{}

	mu sync.Mutex
	// waiting was handed over after the save that is writing now had begun.
	waiting, writing map[session.Character]Saved
	// since is when the oldest of waiting was handed over, and writingSince that
	// of writing.
	since, writingSince time.Time
	done                chan struct{} // closed once nothing is left; nil if nobody waits

	// telling is held while Working is called. The game never waits for it.
	telling sync.Mutex
	broken  bool
}

// New creates a Saver.
func New(options Options) *Saver {
	if options.Now == nil {
		options.Now = time.Now
	}
	return &Saver{options: options, wake: make(chan struct{}, 1), waiting: make(map[session.Character]Saved)}
}

// Take takes over characters as they all were at the same moment. What was
// handed over before and is not being written yet is replaced.
func (saver *Saver) Take(all []Saved) {
	if len(all) == 0 {
		return
	}
	saver.mu.Lock()
	if len(saver.waiting) == 0 {
		saver.since = saver.options.Now()
	}
	for _, one := range all {
		one.Changed |= saver.waiting[one.ID].Changed
		saver.waiting[one.ID] = one
	}
	saver.mu.Unlock()
	select {
	case saver.wake <- struct{}{}:
	default:
	}
}

// Load returns the newest state of a character that is not in the game. Whatever
// the game has said about it must have been handed over before.
func (saver *Saver) Load(ctx context.Context, id session.Character) (character.State, error) {
	if state, found := saver.Latest(id); found {
		return state, nil
	}
	return saver.options.Store.Load(ctx, id)
}

// Latest returns the newest state that is not saved yet, if there is one.
func (saver *Saver) Latest(id session.Character) (character.State, bool) {
	saver.mu.Lock()
	defer saver.mu.Unlock()
	if one, found := saver.waiting[id]; found {
		return one.State, true
	}
	one, found := saver.writing[id]
	return one.State, found
}

// Unsaved returns the age of the oldest thing that is not saved.
func (saver *Saver) Unsaved() time.Duration {
	saver.mu.Lock()
	defer saver.mu.Unlock()
	switch {
	case len(saver.writing) > 0:
		return saver.options.Now().Sub(saver.writingSince)
	case len(saver.waiting) > 0:
		return saver.options.Now().Sub(saver.since)
	}
	return 0
}

// IsFailing says that nothing could be saved for so long that nobody new should
// come in.
func (saver *Saver) IsFailing() bool { return saver.Unsaved() >= failingAfter }

// Run saves until ctx ends. Finish may be called meanwhile, and must not be
// called later.
func (saver *Saver) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		// A save that failed is tried again without anything new.
		for saver.isIdle() {
			select {
			case <-ctx.Done():
				return
			case <-saver.wake:
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		timer.Reset(pause)
		saver.save(ctx)
	}
}

func (saver *Saver) isIdle() bool {
	saver.mu.Lock()
	defer saver.mu.Unlock()
	return len(saver.waiting) == 0
}

func (saver *Saver) save(ctx context.Context) {
	saver.mu.Lock()
	saver.writing, saver.waiting = saver.waiting, make(map[session.Character]Saved)
	saver.writingSince = saver.since
	all := make([]Saved, 0, len(saver.writing))
	for _, one := range saver.writing {
		all = append(all, one)
	}
	saver.mu.Unlock()

	start := time.Now()
	isOver := false
	slow := time.AfterFunc(slowSave, func() {
		saver.telling.Lock()
		defer saver.telling.Unlock()
		if !isOver {
			saver.setWorking(false)
		}
	})
	err := saver.options.Store.Save(ctx, all)
	slow.Stop()

	saver.options.Reported(Report{Characters: len(all), Took: time.Since(start), Err: err})
	saver.telling.Lock()
	isOver = true
	saver.setWorking(err == nil)
	saver.telling.Unlock()

	saver.mu.Lock()
	defer saver.mu.Unlock()
	if err != nil {
		// What came since is newer, but may have fewer parts.
		for id, older := range saver.writing {
			newer, found := saver.waiting[id]
			if !found {
				newer = older
			}
			newer.Changed |= older.Changed
			saver.waiting[id] = newer
		}
		saver.since = saver.writingSince
	}
	saver.writing = nil
	if saver.done != nil && len(saver.waiting) == 0 {
		close(saver.done)
		saver.done = nil
	}
}

// setWorking tells it if it has changed. The caller holds telling.
func (saver *Saver) setWorking(works bool) {
	if saver.broken == works { // It is the other way round now.
		saver.broken = !works
		saver.options.Working(works)
	}
}

// Finish waits until everything is saved. Nothing may be handed over any more.
func (saver *Saver) Finish(ctx context.Context) error {
	saver.mu.Lock()
	if len(saver.waiting) == 0 && len(saver.writing) == 0 {
		saver.mu.Unlock()
		return nil
	}
	if saver.done == nil {
		saver.done = make(chan struct{})
	}
	done := saver.done
	saver.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ErrNotSaved
	}
}
