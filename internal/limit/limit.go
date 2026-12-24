// Package limit counts how often and how many at once. Nothing in it waits.
package limit

import (
	"net/netip"
	"sync"
	"time"
)

// Address is whom a limit counts: one IPv4 address, or a whole IPv6 /64,
// because one customer usually has all of that.
func Address(address netip.Addr) netip.Prefix {
	address = address.Unmap().WithZone("")
	bits := 32
	if address.Is6() {
		bits = 64
	}
	prefix, _ := address.Prefix(bits) // The zero value for a zero address.
	return prefix
}

// Bucket allows Burst at once, and then PerSecond. It starts full. It is not
// safe for use by several goroutines.
type Bucket struct {
	Burst     float64
	PerSecond float64
	used      float64
	at        time.Time
}

// Take uses one. If there is none, it returns how long to wait for the next.
func (bucket *Bucket) Take(now time.Time) (wait time.Duration, ok bool) {
	return bucket.TakeMany(1, now)
}

// TakeMany uses that many, or none if there are too few.
func (bucket *Bucket) TakeMany(count float64, now time.Time) (wait time.Duration, ok bool) {
	bucket.refill(now)
	if bucket.used+count > bucket.Burst {
		return time.Duration((bucket.used + count - bucket.Burst) / bucket.PerSecond * float64(time.Second)), false
	}
	bucket.used += count
	return 0, true
}

func (bucket *Bucket) refill(now time.Time) {
	if passed := now.Sub(bucket.at).Seconds(); passed > 0 {
		bucket.used = max(0, bucket.used-passed*bucket.PerSecond)
	}
	bucket.at = now
}

// Buckets has one bucket for each key.
type Buckets[Key comparable] struct {
	burst     float64
	perSecond float64
	maximum   int

	mu      sync.Mutex
	buckets map[Key]*Bucket
}

// NewBuckets allows count at once for each key, and then count in each period.
// It remembers at most maximum keys.
func NewBuckets[Key comparable](count int, period time.Duration, maximum int) *Buckets[Key] {
	return NewBucketsWithBurst[Key](count, float64(count)/period.Seconds(), maximum)
}

// NewBucketsWithBurst allows burst at once for each key, and then perSecond.
func NewBucketsWithBurst[Key comparable](burst int, perSecond float64, maximum int) *Buckets[Key] {
	return &Buckets[Key]{burst: float64(burst), perSecond: perSecond, maximum: maximum, buckets: make(map[Key]*Bucket)}
}

// Take uses one of the key's. While too many keys are in use, it refuses new
// ones.
func (buckets *Buckets[Key]) Take(key Key, now time.Time) (wait time.Duration, ok bool) {
	buckets.mu.Lock()
	defer buckets.mu.Unlock()
	bucket := buckets.buckets[key]
	if bucket == nil {
		if len(buckets.buckets) >= buckets.maximum {
			return time.Duration(float64(time.Second) / buckets.perSecond), false
		}
		bucket = &Bucket{Burst: buckets.burst, PerSecond: buckets.perSecond, at: now}
		buckets.buckets[key] = bucket
	}
	return bucket.Take(now)
}

// Return gives back one that was taken.
func (buckets *Buckets[Key]) Return(key Key) {
	buckets.mu.Lock()
	defer buckets.mu.Unlock()
	if bucket := buckets.buckets[key]; bucket != nil {
		bucket.used = max(0, bucket.used-1)
	}
}

// Expire forgets keys that have used none. Call it now and then.
func (buckets *Buckets[Key]) Expire(now time.Time) {
	buckets.mu.Lock()
	defer buckets.mu.Unlock()
	for key, bucket := range buckets.buckets {
		if bucket.refill(now); bucket.used == 0 {
			delete(buckets.buckets, key)
		}
	}
}

// Count returns how many keys are remembered.
func (buckets *Buckets[Key]) Count() int {
	buckets.mu.Lock()
	defer buckets.mu.Unlock()
	return len(buckets.buckets)
}

// Counter limits how many exist at once, in all and for each key.
type Counter[Key comparable] struct {
	total  int
	perKey int

	mu    sync.Mutex
	all   int
	byKey map[Key]int
}

// NewCounter creates a counter.
func NewCounter[Key comparable](total, perKey int) *Counter[Key] {
	return &Counter[Key]{total: total, perKey: perKey, byKey: make(map[Key]int)}
}

// Enter counts one more, if there is room. Then Leave must follow once.
func (counter *Counter[Key]) Enter(key Key) (inAll, forKey bool) {
	counter.mu.Lock()
	defer counter.mu.Unlock()
	inAll, forKey = counter.all < counter.total, counter.byKey[key] < counter.perKey
	if inAll && forKey {
		counter.all++
		counter.byKey[key]++
	}
	return inAll, forKey
}

// Leave counts one less.
func (counter *Counter[Key]) Leave(key Key) {
	counter.mu.Lock()
	defer counter.mu.Unlock()
	counter.all--
	if counter.byKey[key]--; counter.byKey[key] == 0 {
		delete(counter.byKey, key)
	}
}

// Count returns how many there are.
func (counter *Counter[Key]) Count() int {
	counter.mu.Lock()
	defer counter.mu.Unlock()
	return counter.all
}
