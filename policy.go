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
	reusedBit         uint32 = 1 << 27 // Hotter reserves the high link bit for the interval class.
	linkMask          uint32 = 1<<28 - 1
	halfCycle         uint32 = 1 << 31
)

type slot[K comparable] struct {
	key        K
	last, link uint32 // clock, then four bits of frequency and a one-based chain link
}

func (s *slot[K]) class() uint32 { return (s.link & reusedBit) >> 27 }
func (s *slot[K]) count() uint32 { return s.link >> 28 }

type shard[K comparable, V any] struct {
	mu       sync.Mutex
	readRun  int
	ready    atomic.Bool
	gate     sync.RWMutex
	expiry   *expiry
	readHits []uint32
	steady   uint64
	pending  []uint8

	cmsFull                            []uint64 // one bit per Hotter slot, valid until the next sketch decay
	now, nextRefresh, nextDecay        uint64
	recent                             int
	saturated                          float64
	entries                            []slot[K]
	values                             []V
	head                               []uint32
	sketch                             []byte
	mask                               uint32
	adaptive, protect                  bool
	smooth                             bool
	n, window, cursor, refresh, period int
	q                                  float64
	split                              *splitHistory
	guard, boost                       float64
	high                               []uint32 // v2 only, high half of the request timestamp
	loads                              map[K]*flight[V]
	hash                               func(K) uint64
	rng                                *rand.Rand
	hist                               *history
}

func (s *shard[K, V]) init(c int, hash func(K) uint64, policy Policy) {
	s.hash = hash
	s.adaptive = policy == Adaptive
	s.smooth = policy == Smooth
	s.mask = linkMask
	if policy == Hotter {
		s.mask = reusedBit - 1
		s.split = new(splitHistory)
		s.readHits = make([]uint32, c)
		s.pending = make([]uint8, c)
		s.steady = uint64(c * 2)
		s.cmsFull = make([]uint64, (c+63)/64)
	} else {
		s.hist = new(history)
	}
	s.entries = make([]slot[K], c)
	s.values = make([]V, c)
	buckets := (c + 1) / 2
	if policy == Hotter {
		buckets = 2 * c
	}
	s.head = make([]uint32, buckets)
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
			s.guard, s.boost = s.split.refresh(s.window, len(s.entries), s.saturated, s.now > uint64(3*len(s.entries)))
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
	for j := s.head[b]; j != 0; j = s.entries[j-1].link & s.mask {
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
	if s.pending != nil && s.now >= s.steady && s.entries[i].count() >= 5 {
		s.pending[i]++
		if s.pending[i] < 8 {
			return
		}
		s.pending[i] = 0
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
	link := e.link & linkMask
	if s.split != nil {
		// Finish in the starting class. A spaced hit promotes the next interval.
		s.split[e.class()].finish(age, true)
		if age > max(1, s.window/4) {
			link |= reusedBit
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
	// Shared readers only need the link bits, but they load the entire word.
	// Only rank updates can run concurrently with those readers. Structural
	// changes wait for them in thaw.
	next := link | (f << 28)
	if next != e.link {
		if s.ready.Load() {
			atomic.StoreUint32(&e.link, next)
		} else {
			e.link = next
		}
	}
	if s.high != nil {
		s.high[i] = uint32(s.now >> 32)
	}
}

// Return the mixed hash for reuse when moving the entry.
func (s *shard[K, V]) unlink(i int) uint64 {
	h := mix(s.hash(s.entries[i].key))
	p := &s.head[index(h, len(s.head))]
	for *p&s.mask != uint32(i+1) {
		p = &s.entries[(*p&s.mask)-1].link
	}
	*p = (*p &^ s.mask) | (s.entries[i].link & s.mask)
	return h
}
func (s *shard[K, V]) place(i int, h uint64, e slot[K], v V) {
	b := index(h, len(s.head))
	e.link = (e.link &^ s.mask) | s.head[b]
	s.head[b] = uint32(i + 1)
	s.entries[i], s.values[i] = e, v
	// A reused slot may have cached saturation for a different key.
	if s.cmsFull != nil {
		s.pending[i] = 0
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
	if s.pending != nil {
		s.pending[to] = s.pending[from]
	}
	if s.high != nil {
		s.high[to] = s.high[from]
	}
}

func (s *shard[K, V]) score(i int, d float64) float64 {
	e := &s.entries[i]
	a := s.age(i) + 1
	var rate float64
	if s.split != nil {
		rate = float64(s.split[e.class()].value[bin(a)])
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
	if curves := s.split; curves != nil {
		now, period, ageWeight := uint32(s.now), float64(s.period), s.q+s.boost
		for block := range 4 {
			j := s.window + s.rng.IntN(c-s.window)
			for range min(4, 15-4*block) {
				e := &s.entries[j]
				a := int(now-e.last) + 1
				v := float64(curves[e.class()].value[bin(a)]) + float64(e.count())/(period+ageWeight*float64(a))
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
			s.split[s.entries[j].class()].finish(s.age(j), false)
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
	s.place(i, h, slot[K]{k, uint32(s.now), f << 28}, v)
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
		*s.split = splitHistory{}
	} else {
		*s.hist = history{}
	}
	s.protect = false
	s.saturated, s.guard, s.boost = 0, 0, 0
	s.n, s.cursor, s.recent, s.now, s.q = 0, 0, 0, 0, 0
	s.nextRefresh = uint64(s.refresh)
	s.nextDecay = uint64(s.period)
	s.steady = uint64(len(s.entries) * 2)
	clear(s.pending)
	s.loads = nil
	if s.expiry != nil {
		s.expiry.sweep = 0
	}
}

// Only a caller holding mu may open or close a read phase.
func (s *shard[K, V]) freeze() {
	clear(s.readHits[:s.n])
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
