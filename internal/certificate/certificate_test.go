package certificate

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/atrinik/server/internal/certificate/certificatetest"
)

func (files *Files) number() int64 { return files.current.Load().Leaf.SerialNumber.Int64() }

func replace(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFilesThatCannotBeUsed(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for want, spoil := range map[*problem]func(folder, certificate, key string){
		errMissing:    func(_, certificate, _ string) { _ = os.Remove(certificate) },
		errUnreadable: func(_, _, key string) { _ = os.Remove(key); _ = os.Mkdir(key, 0o700) },
		errBroken:     func(_, certificate, _ string) { replace(t, certificate, "not a certificate") },
		errNotYetValid: func(folder, _, _ string) {
			certificatetest.Write(t, folder, 1, now.Add(time.Hour), now.Add(2*time.Hour))
		},
		errExpired: func(folder, _, _ string) {
			certificatetest.Write(t, folder, 1, now.Add(-2*time.Hour), now.Add(-time.Hour))
		},
	} {
		folder := t.TempDir()
		certificatetest.Write(t, folder, 1, now.Add(-time.Hour), now.Add(time.Hour))
		certificate, key := certificatetest.Paths(folder)
		if _, err := Open(certificate, key); err != nil {
			t.Fatal(err)
		}
		spoil(folder, certificate, key)
		if _, err := Open(certificate, key); !errors.Is(err, want) {
			t.Errorf("%s: %v", want.reason, err)
		}
	}
	// The key of another certificate, and a file far too large.
	folder, other := t.TempDir(), t.TempDir()
	certificatetest.Write(t, folder, 1, now.Add(-time.Hour), now.Add(time.Hour))
	certificatetest.Write(t, other, 2, now.Add(-time.Hour), now.Add(time.Hour))
	certificate, key := certificatetest.Paths(folder)
	_, otherKey := certificatetest.Paths(other)
	if _, err := Open(certificate, otherKey); !errors.Is(err, errBroken) {
		t.Error(err)
	}
	replace(t, key, strings.Repeat("x", maximumBytes+1))
	if _, err := Open(certificate, key); !errors.Is(err, errUnreadable) {
		t.Error(err)
	}
}

func TestRenewal(t *testing.T) {
	t.Parallel()
	folder, start := t.TempDir(), time.Now().Truncate(time.Second) // Certificates know no fractions.
	certificate, key := certificatetest.Paths(folder)
	certificatetest.Write(t, folder, 1, start.Add(-day), start.Add(99*day))
	files, err := open(certificate, key, start)
	if err != nil {
		t.Fatal(err)
	}
	expect := func(when string, after time.Duration, number int64, want *News) {
		t.Helper()
		news, ok := files.look(start.Add(after))
		if ok != (want != nil) || (ok && news != *want) || files.number() != number {
			t.Fatalf("%s: %+v %t, certificate %d", when, news, ok, files.number())
		}
	}
	expect("nothing new", time.Minute, 1, nil)

	// Its tool writes the certificate first and the key a moment later.
	oldKey, err := os.ReadFile(key)
	if err != nil {
		t.Fatal(err)
	}
	certificatetest.Write(t, folder, 2, start.Add(-day), start.Add(100*day))
	newKey, err := os.ReadFile(key)
	if err != nil {
		t.Fatal(err)
	}
	replace(t, key, string(oldKey))
	expect("half of it", time.Hour, 1, &News{Problem: "broken", DaysLeft: 98})
	expect("still half", 2*time.Hour, 1, nil)
	expect("still half the next day", 26*time.Hour, 1, &News{Problem: "broken", DaysLeft: 97})
	replace(t, key, string(newKey))
	expect("both", 27*time.Hour, 2, &News{Renewed: true, DaysLeft: 98})
	expect("nothing new again", 28*time.Hour, 2, nil)

	// Whatever is wrong with the next one, this one stays.
	certificatetest.Write(t, folder, 3, start.Add(-2*day), start.Add(-day))
	expect("expired", 29*time.Hour, 2, &News{Problem: "expired", DaysLeft: 98})
	if err := os.Remove(certificate); err != nil {
		t.Fatal(err)
	}
	expect("missing", 30*time.Hour, 2, &News{Problem: "missing", DaysLeft: 98})

	// It ends without another one.
	expect("ending", 80*day, 2, &News{Problem: "missing", DaysLeft: 20})
	expect("ending, an hour later", 80*day+time.Hour, 2, nil)
	expect("over", 100*day+time.Hour, 2, &News{Problem: "missing", DaysLeft: -1})
	certificatetest.Write(t, folder, 4, start.Add(99*day), start.Add(200*day))
	expect("renewed at last", 101*day, 4, &News{Renewed: true, DaysLeft: 99})
}

func TestTellsOnceADayThatItEnds(t *testing.T) {
	t.Parallel()
	folder, start := t.TempDir(), time.Now().Truncate(time.Second) // Certificates know no fractions.
	certificatetest.Write(t, folder, 1, start.Add(-90*day), start.Add(day+time.Hour))
	files, err := open(folder+"/certificate.pem", folder+"/key.pem", start)
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		after time.Duration
		left  int64
		told  bool
	}{{0, 1, true}, {time.Hour, 1, false}, {day, 0, true}, {2 * day, -1, true}, {2*day + time.Hour, -1, false}} {
		news, told := files.look(start.Add(check.after))
		if told != check.told || news.DaysLeft != check.left || news.Problem != "" || news.Renewed {
			t.Errorf("after %s: %+v %t", check.after, news, told)
		}
	}
}

func TestWatch(t *testing.T) {
	t.Parallel()
	folder, now := t.TempDir(), time.Now()
	certificatetest.Write(t, folder, 1, now.Add(-time.Hour), now.Add(time.Hour))
	files, err := Open(certificatetest.Paths(folder))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	news, ended := make(chan News, 100), make(chan struct{})
	go func() {
		defer close(ended)
		files.Watch(ctx, time.Millisecond, func(told News) { news <- told })
	}()
	certificatetest.Write(t, folder, 2, now.Add(-time.Hour), now.Add(time.Hour))
	for deadline := time.After(10 * time.Second); ; {
		select {
		case told := <-news:
			if !told.Renewed {
				continue // It looked between the two files.
			}
		case <-deadline:
			t.Fatal("the new certificate was not noticed")
		}
		break
	}
	if used, err := files.Get(nil); err != nil || used.Leaf.SerialNumber.Int64() != 2 {
		t.Fatal(err)
	}
	cancel()
	<-ended
}
