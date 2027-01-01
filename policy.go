package hotter

import (
	"encoding/binary"
	"math/bits"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"
)

const (
	maxSketchEstimate        = 2*3 - 1 // 2-bit counters, mapped to 1, 3, 5
	halfCycle         uint32 = 1 << 31
)

type slot[K comparable] struct {
	key              K
	last             uint32
	link             uint16 // one-based index, immutable while shared readers are active
	frequency, flags uint8  // flags: bit 0 is the reuse class, bits 1–3 count pending hits
}

func (s *slot[K]) class() uint32  { return uint32(s.flags & 1) }
func (s *slot[K]) pending() uint8 { return s.flags >> 1 }
func (s *slot[K]) count() uint32  { return uint32(s.frequency) }

type shard[K comparable, V any] struct {
	// Keep the counters written on sampled hits away from the slice
	// headers used on every shared lookup to reduce false sharing.
	mu                          sync.Mutex
	readRun                     int
	now, nextRefresh, nextDecay uint64
	recent                      int
	saturated                   float64
	steady                      uint64
	split                       splitHistory
	cmsFull                     []uint64 // one bit per Hotter slot, valid until the next sketch decay
	sketch                      []byte
	adaptive, protect           bool
	smooth                      bool

	ready    atomic.Bool
	expiry   *expiry
	readHits []uint32
	entries  []slot[K]
	values   []V
	head     []uint16

	n, window, cursor, refresh, period int
	q                                  float64
	rates                              *splitRates
	guard, boost                       float64

	// RLock and RUnlock both write the reader count. Keep it away
	// from mu and the fields shared readers need while holding gate.
	gate  sync.RWMutex
	high  []uint32 // v2 only, high half of the request timestamp
	loads map[K]*flight[V]
	hash  func(K) uint64
	rng   *rand.Rand
	hist  *history
}

func (s *shard[K, V]) init(c int, hash func(K) uint64, policy Policy, bucketsPerSlot int) {
	s.hash = hash
	s.adaptive = policy == Adaptive
	s.smooth = policy == Smooth
	if policy == Hotter {
		s.split = newSplitHistory(c)
		s.rates = new(splitRates)
		s.steady = uint64(c * 2)
		s.cmsFull = make([]uint64, (c+63)/64)
	} else {
		s.hist = new(history)
	}
	s.entries = make([]slot[K], c)
	s.values = make([]V, c)
	s.head = make([]uint16, bucketsPerSlot*c)
	if policy == WaitRankV2 {
		s.sketch = make([]byte, 16*c)
		s.high = make([]uint32, c)
	} else if s.smooth {
		// Smooth uses 16 two-bit counters per slot.
		s.sketch = make([]byte, 4*c)
	} else {
		s.sketch = make([]byte, 8*c)
	}
	s.rng = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	s.window = max(1, c/100)
	s.refresh = max(128, c/4)
	s.period = 8 * c
	s.nextRefresh = uint64(s.refresh)
	s.nextDecay = uint64(s.period)
}

// Index the shard with the original hash and mix again for local buckets.
// Reusing the high bits here would concentrate each shard in a few buckets.
func mix(h uint64) uint64 {
	h ^= h >> 30
	h *= 0xbf58476d1ce4e5b9
	h ^= h >> 27
	h *= 0x94d049bb133111eb
	return h ^ (h >> 31)
}
func index(h uint64, n int) int { i, _ := bits.Mul64(h, uint64(n)); return int(i) }

// One update per sampled hit or insertion. A failed GetIfPresent followed
// by Set must not increment both the request clock and the sketch twice.
// Pass the resident slot on a hit, or -1 for an insertion.
func (s *shard[K, V]) observe(h uint64, i int) uint32 {
	s.now++
	if s.high == nil && uint32(s.now)&(halfCycle-1) == 0 {
		now := uint32(s.now)
		for i := range s.n {
			if now-s.entries[i].last >= halfCycle {
				s.entries[i].last = now - (halfCycle - 1)
			}
		}
	}
	if s.now == s.nextRefresh {
		if e := s.expiry; e != nil && e.clock.interval > 0 {
			e.clock.refresh(e.clock.interval)
		}
		s.nextRefresh += uint64(s.refresh)
		if s.split != nil {
			s.saturated *= .875
			s.guard, s.boost = s.split.refresh(s.rates, s.window, len(s.entries), s.saturated, s.now > uint64(3*len(s.entries)))
		} else {
			s.hist.fit()
			if s.adaptive {
				s.protect = s.hist.concentrated(s.window, len(s.entries))
			} else if s.smooth {
				s.saturated *= .875
				s.guard, s.boost = s.hist.smoothRank(s.window, len(s.entries), s.saturated)
			}
		}
		s.q = (7*s.q + float64(s.recent)/float64(s.refresh)) / 8
		s.recent = 0
	}
	if s.high != nil {
		return s.observeV2(h)
	}
	if s.now == s.nextDecay {
		s.nextDecay += uint64(s.period)
		clear(s.cmsFull)
		// Halve 32 two-bit counters at a time without crossing lanes.
		b := s.sketch
		for len(b) >= 8 {
			x := binary.LittleEndian.Uint64(b)
			binary.LittleEndian.PutUint64(b, (x>>1)&0x5555555555555555)
			b = b[8:]
		}
		for i, x := range b {
			b[i] = (x >> 1) & 0x55
		}
	}
	// Between decays counters only increase. Once all four reach 3,
	// another update for this key cannot change the sketch or its estimate.
	if i >= 0 && s.cmsFull != nil && s.cmsFull[i>>6]&(1<<(i&63)) != 0 {
		return maxSketchEstimate
	}
	f := s.updateSketch(h)
	if i >= 0 && s.cmsFull != nil && f == maxSketchEstimate {
		s.cmsFull[i>>6] |= 1 << (i & 63)
	}
	return f
}

func sketchCounter(sketch []byte, j int) byte { return (sketch[j>>2] >> ((j & 3) * 2)) & 3 }

// Write the value computed from the original minimum. Repeated
// positions are idempotent, including when several probes share a byte.
func writeCounter(sketch []byte, j int, v byte) {
	b := &sketch[j>>2]
	shift := (j & 3) * 2
	*b = (*b &^ (3 << shift)) | v<<shift
}

func (s *shard[K, V]) updateSketch(h uint64) uint32 {
	const step = 0x9e3779b97f4a7c15
	b := s.sketch
	n := len(b) * 4
	i0, i1, i2, i3 := index(h, n), index(h*step, n), index(h*step*step, n), index(h*step*step*step, n)
	a, c, d, e := sketchCounter(b, i0), sketchCounter(b, i1), sketchCounter(b, i2), sketchCounter(b, i3)
	m := min(a, c, d, e)
	if m == 3 {
		return maxSketchEstimate
	}
	if a == m {
		writeCounter(b, i0, m+1)
	}
	if c == m {
		writeCounter(b, i1, m+1)
	}
	if d == m {
		writeCounter(b, i2, m+1)
	}
	if e == m {
		writeCounter(b, i3, m+1)
	}
	return 2*uint32(m) + 1
}

func (s *shard[K, V]) find(k K, h uint64) int {
	return s.findIn(k, index(h, len(s.head)))
}
func (s *shard[K, V]) findIn(k K, b int) int {
	for j := s.head[b]; j != 0; j = s.entries[j-1].link {
		if s.entries[j-1].key == k {
			return int(j - 1)
		}
	}
	return -1
}

// After 2C policy events without insertion, process one of eight
// hits per established key. A partial group does not turn into extra
// frequency when the key leaves. The counters control sampling.
func (s *shard[K, V]) touch(i int, h uint64) {
	if s.split != nil && s.now >= s.steady && s.entries[i].count() >= 5 {
		e := &s.entries[i]
		e.flags += 2
		if e.pending() < 8 {
			return
		}
		e.flags &= 1
	}
	s.record(i, h)
}
func (s *shard[K, V]) record(i int, h uint64) {
	f := s.observe(h, i)
	e := &s.entries[i]
	age := s.age(i)
	s.recent++
	count := e.count()
	if (s.split != nil || s.smooth) && count == 15 {
		s.saturated++
	}
	if s.split != nil {
		// Finish in the starting class. A spaced hit promotes the next interval.
		s.split.finish(e.class(), age, true)
		if age > max(1, s.window/4) {
			e.flags |= 1
		}
		// The sketch sees sampled hits, including bursts.
		if age > len(s.entries)/16 {
			count++
		}
	} else {
		s.hist.finish(age, true)
		count++
	}
	f = min(15, max(f, count))
	e.last = uint32(s.now)
	e.frequency = uint8(f)
	if s.high != nil {
		s.high[i] = uint32(s.now >> 32)
	}
}

// Return the mixed hash for reuse when moving the entry.
func (s *shard[K, V]) unlink(i int) uint64 {
	h := mix(s.hash(s.entries[i].key))
	p := &s.head[index(h, len(s.head))]
	for *p != uint16(i+1) {
		p = &s.entries[*p-1].link
	}
	*p = s.entries[i].link
	return h
}
func (s *shard[K, V]) place(i int, h uint64, e slot[K], v V) {
	b := index(h, len(s.head))
	e.link = s.head[b]
	s.head[b] = uint16(i + 1)
	s.entries[i], s.values[i] = e, v
	// A reused slot may have cached saturation for a different key.
	if s.cmsFull != nil {
		s.cmsFull[i>>6] &^= 1 << (i & 63)
	}
}
func (s *shard[K, V]) move(from, to int) {
	h := s.unlink(from)
	e := s.entries[from]
	s.place(to, h, e, s.values[from])
	if s.expiry != nil {
		s.expiry.written[to] = s.expiry.written[from]
	}
	if s.high != nil {
		s.high[to] = s.high[from]
	}
}

func (s *shard[K, V]) score(i int, d float64) float64 {
	e := &s.entries[i]
	a := s.age(i) + 1
	var rate float64
	if s.rates != nil {
		rate = float64(s.rates[e.class()][bin(a)])
	} else {
		rate = s.hist.value[bin(a)]
	}
	return rate + (float64(e.count())-d)/(float64(s.period)+(s.q+s.boost)*float64(a))
}

func (s *shard[K, V]) victim() int {
	if s.expiry != nil {
		if i := s.expiry.victim(s.cursor, s.window); i >= 0 {
			return i
		}
	}
	c := len(s.entries)
	result := s.cursor
	if c == s.window {
		return result
	}
	if s.high != nil {
		return s.victimV2()
	}
	d := .5 + 2*s.guard
	if s.protect {
		d += 2
		// The entrant cannot beat even the smallest positive resident score.
		if s.entries[result].count() <= 2 {
			return result
		}
	}
	best := s.score(result, d)
	if best <= 0 {
		return result
	}
	// The split policy always uses the compact request clock. Keep the
	// same RNG order, tie handling and floating-point operations as score.
	if rates := s.rates; rates != nil {
		now, period, ageWeight := uint32(s.now), float64(s.period), s.q+s.boost
		for block := range 4 {
			j := s.window + s.rng.IntN(c-s.window)
			for range min(4, 15-4*block) {
				e := &s.entries[j]
				a := int(now-e.last) + 1
				v := float64(rates[e.class()][bin(a)]) + float64(e.count())/(period+ageWeight*float64(a))
				if v < best {
					best, result = v, j
				}
				j++
				if j == c {
					j = s.window
				}
			}
		}
		return result
	}
	// Sample four blocks, 4+4+4+3 positions in the main region.
	for block := range 4 {
		j := s.window + s.rng.IntN(c-s.window)
		for range min(4, 15-4*block) {
			if v := s.score(j, 0); v < best {
				best, result = v, j
			}
			j++
			if j == c {
				j = s.window
			}
		}
	}
	return result
}

// insert and remove require the shard lock. Live entries occupy [0,n).
func (s *shard[K, V]) insert(k K, h uint64, v V) {
	s.thaw()
	s.steady = s.now + 1 + uint64(len(s.entries)*2)
	f := s.observe(h, -1)
	i := s.n
	if i == len(s.entries) {
		j := s.victim()
		if s.split != nil {
			s.split.finish(s.entries[j].class(), s.age(j), false)
		} else {
			s.hist.finish(s.age(j), false)
		}
		s.unlink(j)
		i = s.cursor
		if i != j {
			s.move(i, j)
		}
		s.cursor = i + 1
		if s.cursor == s.window {
			s.cursor = 0
		}
	} else {
		s.n++
	}
	s.place(i, h, slot[K]{key: k, last: uint32(s.now), frequency: uint8(f)}, v)
	if s.expiry != nil {
		s.expiry.stamp(i)
	}
	if s.high != nil {
		s.high[i] = uint32(s.now >> 32)
	}
}

func (s *shard[K, V]) remove(i int) {
	s.thaw()
	s.steady = s.now + uint64(len(s.entries)*2)
	s.unlink(i)
	s.n--
	if i != s.n {
		s.move(s.n, i)
	}
	// Clear references retained by inactive slots.
	s.entries[s.n] = slot[K]{}
	var zero V
	s.values[s.n] = zero
}
func (s *shard[K, V]) clear() {
	s.thaw()
	clear(s.entries[:s.n])
	clear(s.values[:s.n])
	clear(s.head)
	clear(s.sketch)
	clear(s.cmsFull)
	if s.split != nil {
		clear(s.split)
		*s.rates = splitRates{}
	} else {
		*s.hist = history{}
	}
	s.protect = false
	s.saturated, s.guard, s.boost = 0, 0, 0
	s.n, s.cursor, s.recent, s.now, s.q = 0, 0, 0, 0, 0
	s.nextRefresh = uint64(s.refresh)
	s.nextDecay = uint64(s.period)
	s.steady = uint64(len(s.entries) * 2)
	s.loads = nil
	if s.expiry != nil {
		s.expiry.sweep = 0
	}
}

// Only a caller holding mu may open or close a read phase.
func (s *shard[K, V]) freeze() {
	// The first shared phase allocates counters once under mu. Reuse the
	// full array across compaction, replacements and InvalidateAll.
	if s.readHits == nil {
		s.readHits = make([]uint32, len(s.entries))
	} else {
		clear(s.readHits[:s.n])
	}
	// No write times can change in the shared phase. Readers can skip the
	// per-slot timestamp lookup until the oldest value reaches its TTL.
	if e := s.expiry; e != nil && s.n > 0 {
		e.oldest = slices.Min(e.written[:s.n])
	}
	s.ready.Store(true)
}

// Block new shared readers, then wait for readers of the old mapping
// before changing keys, values, or chains under mu.
func (s *shard[K, V]) thaw() {
	s.readRun = 0
	if s.ready.Load() {
		s.ready.Store(false)
		s.gate.Lock()
		s.gate.Unlock()
	}
}
