package limit

import (
	"net/netip"
	"sync"
	"testing"
	"time"
)

func TestAddressIsOneIPv4OrOneIPv6Network(t *testing.T) {
	t.Parallel()
	same := func(left, right string) bool {
		return Address(netip.MustParseAddr(left)) == Address(netip.MustParseAddr(right))
	}
	if !same("192.0.2.1", "::ffff:192.0.2.1") || same("192.0.2.1", "192.0.2.2") {
		t.Fatal("IPv4")
	}
	if !same("2001:db8::1", "2001:db8::ffff:0:0:1") || !same("fe80::1%a", "fe80::2%b") || same("2001:db8::1", "2001:db8:0:1::1") {
		t.Fatal("IPv6")
	}
}

func TestBucketsRefuseAndRefill(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_000, 0)
	buckets := NewBuckets[string](5, time.Minute, 2)
	for range 5 {
		if _, ok := buckets.Take("a", now); !ok {
			t.Fatal("refused too early")
		}
	}
	if wait, ok := buckets.Take("a", now); ok || wait != 12*time.Second {
		t.Fatalf("ok %v, wait %v", ok, wait)
	}
	if _, ok := buckets.Take("a", now.Add(11*time.Second)); ok {
		t.Fatal("refilled too early")
	}
	if _, ok := buckets.Take("a", now.Add(12*time.Second)); !ok {
		t.Fatal("not refilled")
	}
	buckets.Return("a")
	if _, ok := buckets.Take("a", now.Add(12*time.Second)); !ok {
		t.Fatal("not returned")
	}
	if _, ok := buckets.Take("b", now); !ok {
		t.Fatal("another key was refused")
	}
	if wait, ok := buckets.Take("c", now); ok || wait <= 0 {
		t.Fatal("remembers more keys than it may")
	}
	buckets.Expire(now.Add(13 * time.Second)) // b is full again, a is not.
	if _, ok := buckets.Take("c", now.Add(13*time.Second)); !ok || len(buckets.buckets) != 2 {
		t.Fatal("did not forget a full bucket")
	}
	buckets.Return("unknown")
}

func TestCounterLimitsBoth(t *testing.T) {
	t.Parallel()
	counter := NewCounter[string](3, 2)
	enter := func(key string, wantAll, wantKey bool) {
		t.Helper()
		if all, key := counter.Enter(key); all != wantAll || key != wantKey {
			t.Fatalf("all %v, key %v", all, key)
		}
	}
	enter("a", true, true)
	enter("a", true, true)
	enter("a", true, false)
	enter("b", true, true)
	enter("c", false, true)
	counter.Leave("a")
	enter("c", true, true)
	for _, key := range []string{"a", "b", "c"} {
		counter.Leave(key)
	}
	if counter.Count() != 0 || len(counter.byKey) != 0 {
		t.Fatal("left something behind")
	}
}

func TestCounterNeverGoesOver(t *testing.T) {
	t.Parallel()
	counter := NewCounter[int](10, 4)
	var wait sync.WaitGroup
	for worker := range 16 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for range 1_000 {
				if all, key := counter.Enter(worker % 4); all && key {
					if count := counter.Count(); count > 10 {
						t.Errorf("%d at once", count)
					}
					counter.Leave(worker % 4)
				}
			}
		}()
	}
	wait.Wait()
	if counter.Count() != 0 {
		t.Fatal("left something behind")
	}
}
