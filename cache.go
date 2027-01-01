// Package hotter provides a bounded concurrent cache with adaptive eviction.
//
// Each shard owns its policy, keys, values and mutex. A lookup that finds a
// key records it in local counters. In stable phases only a sample of hits
// updates the eviction model. A failed lookup records no event
// until insertion. An optional TTL expires values after a write. Caches
// start no goroutines. An optional shared CoarseClock starts one.
// Values are copied as in a Go map. Mutations of objects they point to are the caller's
// responsibility. Use reflexive keys (no floating-point NaNs).
package hotter

import (
	"cmp"
	"errors"
	"hash/maphash"
	"iter"
	"math"
	"strconv"
	"sync/atomic"
	"time"
)

// Policy selects the admission and eviction algorithm used in each shard.
type Policy uint8

const (
	// Hotter is the default. It learns separate return intervals for new
	// entries and entries with a spaced repeat, and discounts rapid bursts.
	// During repeated batches it can temporarily relax resident protection.
	Hotter Policy = iota
	// WaitRankV2 uses four-bit counters and independent victim samples.
	WaitRankV2
	// Adaptive protects residents during long loops.
	Adaptive
	// Smooth learns a single return curve and uses a smaller frequency sketch.
	Smooth
	// LitePlus uses a fixed admission penalty with conservative two-bit counters.
	LitePlus
)

// Options configures a fixed-size cache. Memory for all slots is reserved by New.
// Hotter may grow interval histories and allocate shared-read counters later.
type Options[K comparable, V any] struct {
	// MaximumSize is the total number of entries, divided evenly across shards.
	MaximumSize int
	// Shards controls concurrency. Zero sizes shards automatically, starting
	// at four (or MaximumSize if smaller). An explicit count must leave at
	// most 65,535 entries per shard.
	Shards int
	// Policy defaults to Hotter.
	Policy Policy
	// BucketsPerSlot sets the number of hash buckets per entry of capacity.
	// Zero selects 3 for Hotter and 1 for the other policies. Each additional
	// bucket costs two bytes per slot before allocator rounding.
	BucketsPerSlot uint8
	// TTL limits the lifetime of a value after insertion or replacement.
	// Reads do not extend it. Zero disables expiration. Negative values are invalid.
	// Expired values are absent from lookups and may be retained in memory
	// until a mutation reclaims their slot or CleanUp removes them.
	TTL time.Duration
	// Clock selects sampled expiration checks. With a CoarseClock, entries
	// may remain visible past their TTL until the next sample. By default
	// each check reads monotonic time directly. Ignored when TTL is zero.
	Clock *CoarseClock
}

// Cache must be constructed with New or Must. Do not copy it after first use.
type Cache[K comparable, V any] struct {
	shards  []shard[K, V]
	hash    func(K) uint64
	maximum int
}

// Entry is a snapshot of a mapping.
type Entry[K comparable, V any] struct {
	Key   K
	Value V
}

const maxShardSlots = math.MaxUint16 // zero is the end of a chain

// Interpolate between a four-shard floor, square-root growth, and a
// fixed upper bound on the number of slots per shard. The integer lower
// bound also protects against rounding down at a uint16 boundary.
func defaultShards(capacity int) int {
	const scale = 128
	c := float64(capacity)
	x := c / maxShardSlots
	target := int(math.Round(math.Sqrt(16 + c/scale + x*x)))
	return min(capacity, max(target, 1+(capacity-1)/maxShardSlots))
}

// New constructs a cache. Keys must be valid Go map keys.
func New[K comparable, V any](o *Options[K, V]) (*Cache[K, V], error) {
	if strconv.IntSize != 64 {
		return nil, errors.New("hotter: requires a 64-bit platform")
	}
	if o == nil || o.MaximumSize <= 0 {
		return nil, errors.New("hotter: MaximumSize must be positive")
	}
	if o.TTL < 0 {
		return nil, errors.New("hotter: TTL must not be negative")
	}
	policy := o.Policy
	if policy > LitePlus {
		return nil, errors.New("hotter: invalid policy")
	}
	defaults := [...]uint8{Hotter: 3, WaitRankV2: 1, Adaptive: 1, Smooth: 1, LitePlus: 1}
	bucketsPerSlot := int(cmp.Or(o.BucketsPerSlot, defaults[policy]))
	n, c := o.Shards, o.MaximumSize
	if n < 0 || n > c {
		return nil, errors.New("hotter: Shards must be between zero and MaximumSize")
	}
	if n == 0 {
		n = defaultShards(c)
	} else if (c-1)/n >= maxShardSlots {
		return nil, errors.New("hotter: a shard holds at most 65535 entries, set Shards to zero or at least " + strconv.Itoa(1+(c-1)/maxShardSlots))
	}
	// Even a slot with a zero-size key uses eight bytes of metadata.
	if c > math.MaxInt/8 {
		return nil, errors.New("hotter: slot storage exceeds address space")
	}
	seed := maphash.MakeSeed()
	cache := &Cache[K, V]{maximum: c, shards: make([]shard[K, V], n), hash: func(k K) uint64 { return maphash.Comparable(seed, k) }}
	for i := range cache.shards {
		size := c / n
		if i < c%n {
			size++
		}
		cache.shards[i].init(size, cache.hash, policy, bucketsPerSlot)
		if o.TTL > 0 {
			e := &expiry{
				ttl:     o.TTL,
				written: make([]time.Duration, size),
			}
			if o.Clock != nil && !o.Clock.origin.IsZero() {
				e.clock, e.origin = o.Clock, o.Clock.origin
			} else {
				e.clock, e.origin = &precise, time.Now()
			}
			cache.shards[i].expiry = e
		}
	}
	return cache, nil
}

// Must is like New but panics on invalid options.
func Must[K comparable, V any](o *Options[K, V]) *Cache[K, V] {
	c, err := New(o)
	if err != nil {
		panic(err)
	}
	return c
}

func (c *Cache[K, V]) route(k K) (*shard[K, V], uint64) {
	if k != k {
		panic("hotter: non-reflexive key")
	}
	h := c.hash(k)
	return &c.shards[index(h, len(c.shards))], mix(h)
}

// GetIfPresent returns the current value. The accelerated path counts
// reads independently per slot while the mapping stays unchanged.
// The first two hits and then every sixteenth also update the model.
func (c *Cache[K, V]) GetIfPresent(k K) (V, bool) {
	s, h := c.route(k)
	b := index(h, len(s.head))
	var zero V
	// Recheck under the shared lock in case a writer closed the phase.
	// Release the shared lock before taking mu to preserve lock ordering.
	if s.ready.Load() {
		s.gate.RLock()
		if s.ready.Load() {
			j := s.head[b]
			for j != 0 {
				i := j - 1
				if s.entries[i].key == k {
					if e := s.expiry; e != nil {
						now := e.now()
						if now-e.oldest >= e.ttl && e.expiredAt(int(i), now) {
							s.gate.RUnlock()
							return zero, false
						}
					}
					seq := atomic.AddUint32(&s.readHits[i], 1)
					if seq > 2 && (seq-2)&15 != 0 {
						v := s.values[i]
						s.gate.RUnlock()
						return v, true
					}
					break
				}
				// The link is separate from rank data and fixed until thaw.
				j = s.entries[i].link
			}
			if j == 0 {
				s.gate.RUnlock()
				return zero, false
			}
		}
		s.gate.RUnlock()
	}
	s.mu.Lock()
	if i := s.find(k, h); i >= 0 && (s.expiry == nil || !s.expiry.expiredAt(i, s.expiry.now())) {
		if s.readRun == 2*len(s.entries) {
			s.record(i, h)
		} else {
			s.touch(i, h)
		}
		if s.split != nil && s.readRun < 2*len(s.entries) {
			s.readRun++
			if s.readRun == 2*len(s.entries) {
				s.freeze()
			}
		}
		v := s.values[i]
		s.mu.Unlock()
		return v, true
	}
	s.mu.Unlock()
	return zero, false
}

// GetEntry returns a snapshot, recording the same hit as GetIfPresent.
func (c *Cache[K, V]) GetEntry(k K) (Entry[K, V], bool) {
	v, ok := c.GetIfPresent(k)
	if !ok {
		return Entry[K, V]{}, false
	}
	return Entry[K, V]{k, v}, true
}

// GetEntryQuietly retrieves the entry without changing its eviction rank.
func (c *Cache[K, V]) GetEntryQuietly(k K) (Entry[K, V], bool) {
	s, h := c.route(k)
	b := index(h, len(s.head))
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.findIn(k, b); i >= 0 && (s.expiry == nil || !s.expiry.expiredAt(i, s.expiry.now())) {
		return Entry[K, V]{k, s.values[i]}, true
	}
	return Entry[K, V]{}, false
}

// Set stores v and returns (v,true) on insertion or (previous,false) on replacement.
func (c *Cache[K, V]) Set(k K, v V) (V, bool) { return c.set(k, v, true) }

// SetIfAbsent atomically inserts v only when k is absent. It returns the
// resulting value and whether insertion occurred.
func (c *Cache[K, V]) SetIfAbsent(k K, v V) (V, bool) { return c.set(k, v, false) }

func (c *Cache[K, V]) set(k K, v V, overwrite bool) (V, bool) {
	s, h := c.route(k)
	b := index(h, len(s.head))
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.liveIndex(s.findIn(k, b)); i >= 0 {
		old := s.values[i]
		if overwrite {
			s.thaw()
			s.values[i] = v
			if s.expiry != nil {
				s.expiry.stamp(i)
			}
		}
		s.touch(i, h)
		return old, false
	}
	if s.loads != nil {
		delete(s.loads, k)
	}
	s.insert(k, h, v)
	return v, true
}

// Invalidate removes the mapping and prevents a pending loader from restoring it.
func (c *Cache[K, V]) Invalidate(k K) (V, bool) {
	s, h := c.route(k)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loads != nil {
		delete(s.loads, k)
	}
	if i := s.liveIndex(s.find(k, h)); i >= 0 {
		v := s.values[i]
		s.remove(i)
		return v, true
	}
	var zero V
	return zero, false
}

// ComputeOp is the action returned by a Compute callback.
type ComputeOp uint8

const (
	CancelOp ComputeOp = iota
	WriteOp
	InvalidateOp
)

// Compute atomically transforms one mapping and returns its resulting state.
// The callback runs under a shard lock. It must not re-enter this cache.
func (c *Cache[K, V]) Compute(k K, fn func(V, bool) (V, ComputeOp)) (V, bool) {
	s, h := c.route(k)
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.liveIndex(s.find(k, h))
	var old, zero V
	if i >= 0 {
		old = s.values[i]
	}
	v, op := fn(old, i >= 0)
	switch op {
	case WriteOp:
		delete(s.loads, k)
		if i >= 0 {
			s.thaw()
			s.values[i] = v
			if s.expiry != nil {
				s.expiry.stamp(i)
			}
			s.touch(i, h)
		} else {
			s.insert(k, h, v)
		}
		return v, true
	case InvalidateOp:
		delete(s.loads, k)
		if i >= 0 {
			s.remove(i)
		}
		return zero, false
	case CancelOp:
		return old, i >= 0
	default:
		panic("hotter: invalid ComputeOp")
	}
}

// ComputeIfAbsent calls fn under the shard lock if absent. True cancels insertion.
func (c *Cache[K, V]) ComputeIfAbsent(k K, fn func() (V, bool)) (V, bool) {
	return c.Compute(k, func(old V, found bool) (V, ComputeOp) {
		if found {
			return old, CancelOp
		}
		v, cancel := fn()
		if cancel {
			return v, CancelOp
		}
		return v, WriteOp
	})
}

// ComputeIfPresent calls fn under the shard lock only if present.
func (c *Cache[K, V]) ComputeIfPresent(k K, fn func(V) (V, ComputeOp)) (V, bool) {
	return c.Compute(k, func(old V, found bool) (V, ComputeOp) {
		if !found {
			return old, CancelOp
		}
		return fn(old)
	})
}

// InvalidateAll clears all mappings and history atomically. In-flight loads
// still return to existing callers but cannot populate the cleared cache.
func (c *Cache[K, V]) InvalidateAll() {
	for i := range c.shards {
		c.shards[i].mu.Lock()
	}
	for i := range c.shards {
		c.shards[i].clear()
	}
	for i := len(c.shards) - 1; i >= 0; i-- {
		c.shards[i].mu.Unlock()
	}
}

// GetMaximum returns the configured global bound.
func (c *Cache[K, V]) GetMaximum() uint64 { return uint64(c.maximum) }

// Shards returns the number of independent policy regions.
func (c *Cache[K, V]) Shards() int { return len(c.shards) }

// EstimatedSize counts occupied slots one shard at a time. It includes
// expired entries until they are reclaimed by mutations or CleanUp.
func (c *Cache[K, V]) EstimatedSize() int {
	n := 0
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.Lock()
		n += s.n
		s.mu.Unlock()
	}
	return n
}

// All iterates over a snapshot of each shard. Callbacks run outside the locks.
func (c *Cache[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		var buf []Entry[K, V]
		for i := range c.shards {
			s := &c.shards[i]
			s.mu.Lock()
			buf = buf[:0]
			var now time.Duration
			if s.expiry != nil {
				now = s.expiry.now()
			}
			for j := range s.n {
				if e := s.expiry; e != nil && e.expiredAt(j, now) {
					continue
				}
				buf = append(buf, Entry[K, V]{s.entries[j].key, s.values[j]})
			}
			s.mu.Unlock()
			for _, e := range buf {
				if !yield(e.Key, e.Value) {
					return
				}
			}
		}
	}
}

// Keys iterates over the keys with the same snapshot semantics as All.
func (c *Cache[K, V]) Keys() iter.Seq[K] {
	return func(yield func(K) bool) {
		for k := range c.All() {
			if !yield(k) {
				return
			}
		}
	}
}

// Values iterates over the values with the same snapshot semantics as All.
func (c *Cache[K, V]) Values() iter.Seq[V] {
	return func(yield func(V) bool) {
		for _, v := range c.All() {
			if !yield(v) {
				return
			}
		}
	}
}
