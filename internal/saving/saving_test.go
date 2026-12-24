package saving

import (
	"context"
	"errors"
	"maps"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/session"
)

// disk is a store that can fail or hang.
type disk struct {
	mu     sync.Mutex
	saved  map[session.Character]character.State
	saves  []int // how many characters each had
	masks  map[session.Character]character.Set
	broken bool
	hangs  chan struct{}
	works  []bool
	last   error
}

func (disk *disk) Save(_ context.Context, all []Saved) error {
	if disk.hangs != nil {
		<-disk.hangs
	}
	disk.mu.Lock()
	defer disk.mu.Unlock()
	if disk.broken {
		return errors.New("the disk is full")
	}
	disk.saves = append(disk.saves, len(all))
	for _, one := range all {
		disk.saved[one.ID] = one.State
		disk.masks[one.ID] = one.Changed
	}
	return nil
}

func (disk *disk) Load(_ context.Context, id session.Character) (character.State, error) {
	disk.mu.Lock()
	defer disk.mu.Unlock()
	return disk.saved[id], nil
}

func (disk *disk) setBroken(broken bool) {
	disk.mu.Lock()
	defer disk.mu.Unlock()
	disk.broken = broken
}

type bench struct {
	*Saver
	test *testing.T
	disk *disk
}

// run gives a test a Saver whose time passes at once.
func run(t *testing.T, test func(*testing.T, *bench)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		bench := &bench{test: t, disk: &disk{saved: make(map[session.Character]character.State), masks: make(map[session.Character]character.Set)}}
		bench.Saver = New(Options{Store: bench.disk,
			Reported: func(report Report) {
				bench.disk.mu.Lock()
				defer bench.disk.mu.Unlock()
				bench.disk.last = report.Err
			},
			Working: func(works bool) {
				bench.disk.mu.Lock()
				defer bench.disk.mu.Unlock()
				bench.disk.works = append(bench.disk.works, works)
			}})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go bench.Run(ctx)
		test(t, bench)
	})
}

// working returns whether saving worked, each time that this changed.
func (bench *bench) working() []bool {
	synctest.Wait()
	bench.disk.mu.Lock()
	defer bench.disk.mu.Unlock()
	return bench.disk.works
}

func at(x int32, changed character.Set, ids ...session.Character) []Saved {
	var all []Saved
	for _, id := range ids {
		all = append(all, Saved{id, character.State{Self: &character.Self{At: character.Place{Plane: "p", X: x}}}, changed})
	}
	return all
}

func (bench *bench) wants(want map[session.Character]int32) {
	bench.test.Helper()
	bench.disk.mu.Lock()
	defer bench.disk.mu.Unlock()
	found := make(map[session.Character]int32)
	for id, state := range bench.disk.saved {
		found[id] = state.Self.At.X
	}
	if !maps.Equal(found, want) {
		bench.test.Fatalf("saved %v instead of %v", found, want)
	}
}

func (bench *bench) latest(id session.Character) int32 {
	bench.test.Helper()
	state, err := bench.Load(bench.test.Context(), id)
	if err != nil || state.Self == nil {
		bench.test.Fatal(err, "nothing is known of character", id)
	}
	return state.Self.At.X
}

func TestSavesOnceASecondAtMost(t *testing.T) {
	run(t, func(t *testing.T, bench *bench) {
		for x := range int32(100) { // ten seconds
			bench.Take(at(x, 1, 1, session.Character(2+x%3)))
			time.Sleep(100 * time.Millisecond)
		}
		synctest.Wait()
		if saves := len(bench.disk.saves); saves < 10 || saves > 11 {
			t.Fatal(saves, "saves")
		}
		if err := bench.Finish(t.Context()); err != nil {
			t.Fatal(err)
		}
		bench.wants(map[session.Character]int32{1: 99, 2: 99, 3: 97, 4: 98})
		if bench.Unsaved() != 0 || len(bench.working()) != 0 {
			t.Fatal(bench.Unsaved(), bench.working())
		}
	})
}

func TestNothingIsLostWhileTheDiskIsFull(t *testing.T) {
	run(t, func(t *testing.T, bench *bench) {
		bench.disk.setBroken(true)
		bench.Take(at(1, 1, 1, 2))
		time.Sleep(3500 * time.Millisecond)
		bench.Take(at(2, 2, 1))
		time.Sleep(30 * time.Second)
		if len(bench.working()) != 1 || bench.working()[0] || bench.IsFailing() {
			t.Fatal("not unhealthy at once, or too strict:", bench.working())
		}
		if bench.latest(1) != 2 || bench.latest(2) != 1 {
			t.Fatal("an older self came back")
		}
		if time.Sleep(30 * time.Second); !bench.IsFailing() {
			t.Fatal("still lets people in after", bench.Unsaved())
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if err := bench.Finish(ctx); !errors.Is(err, ErrNotSaved) {
			t.Fatal(err)
		}
		bench.wants(nil)
		bench.disk.setBroken(false)
		time.Sleep(1100 * time.Millisecond)
		bench.wants(map[session.Character]int32{1: 2, 2: 1})
		if bench.disk.masks[1] != 3 || bench.disk.masks[2] != 1 {
			t.Fatal("a changed part was forgotten:", bench.disk.masks)
		}
		if bench.IsFailing() || len(bench.working()) != 2 || !bench.working()[1] || bench.disk.last != nil {
			t.Fatal(bench.working())
		}
	})
}

func TestDiskThatHangs(t *testing.T) {
	run(t, func(t *testing.T, bench *bench) {
		bench.disk.hangs = make(chan struct{})
		bench.Take(at(1, 1, 1, 2))
		time.Sleep(time.Second)
		bench.Take(at(2, 1, 2)) // It does not wait.
		if bench.latest(1) != 1 || bench.latest(2) != 2 {
			t.Fatal("what is being written is not known")
		}
		time.Sleep(10 * time.Second)
		if len(bench.working()) != 1 || bench.working()[0] {
			t.Fatal("not unhealthy")
		}
		if time.Sleep(50 * time.Second); !bench.IsFailing() {
			t.Fatal("still lets people in")
		}
		close(bench.disk.hangs)
		if err := bench.Finish(t.Context()); err != nil {
			t.Fatal(err)
		}
		bench.wants(map[session.Character]int32{1: 1, 2: 2})
		if bench.IsFailing() || len(bench.working()) != 2 {
			t.Fatal(bench.working())
		}
	})
}
