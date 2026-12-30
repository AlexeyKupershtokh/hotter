package hotter

import (
	"sync/atomic"
	"time"
)

// A negative sample requests a fresh monotonic timestamp. A stopped
// CoarseClock switches to this same path.
var precise = CoarseClock{elapsed: -1}

// A shard allocates this state only when expiry is enabled. Write times
// use a monotonic clock independent of the policy's sampled access clock.
// Comparing elapsed times avoids overflow when the TTL is very large.
type expiry struct {
	written []time.Duration
	ttl     time.Duration
	clock   *CoarseClock
	oldest  time.Duration
	origin  time.Time
	sweep   int
}

func (e *expiry) stamp(i int) { e.written[i] = time.Since(e.origin) }

func (e *expiry) now() time.Duration {
	if t := atomic.LoadInt64(&e.clock.elapsed); t >= 0 {
		return time.Duration(t)
	}
	return time.Since(e.origin)
}

func (e *expiry) expiredAt(i int, now time.Duration) bool {
	return now-e.written[i] >= e.ttl
}

// A caller holding mu may insert after a miss. Remove a stale mapping
// before that happens so the key cannot occupy two slots.
func (s *shard[K, V]) liveIndex(i int) int {
	if s.expiry == nil {
		return i
	}
	return s.removeExpired(i)
}

func (s *shard[K, V]) removeExpired(i int) int {
	if e := s.expiry; i >= 0 && e.expiredAt(i, e.now()) {
		s.remove(i)
		return -1
	}
	return i
}

// Prefer an expired window candidate, then inspect a bounded part of the
// main region. Resume at the next slot even when a scan succeeds early.
func (e *expiry) victim(cursor, window int) int {
	now := e.now()
	if e.expiredAt(cursor, now) {
		return cursor
	}
	for range min(4, len(e.written)-window) {
		if e.sweep < window || e.sweep >= len(e.written) {
			e.sweep = window
		}
		i := e.sweep
		e.sweep++
		if e.expiredAt(i, now) {
			return i
		}
	}
	return -1
}

// CleanUp releases expired entries and returns the number removed. It
// scans one shard at a time, blocking mutations to that shard. A cache
// without a TTL has no expired entries.
func (c *Cache[K, V]) CleanUp() int {
	n := 0
	for i := range c.shards {
		s := &c.shards[i]
		e := s.expiry
		if e == nil {
			continue
		}
		s.mu.Lock()
		now := e.now()
		// Removal fills a hole from the end, which we already checked.
		for j := s.n - 1; j >= 0; j-- {
			if e.expiredAt(j, now) {
				s.remove(j)
				n++
			}
		}
		s.mu.Unlock()
	}
	return n
}
