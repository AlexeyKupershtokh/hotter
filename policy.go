package hotter

import (
	"math/bits"
	"math/rand/v2"
	"sync"
)

const (
	reusedBit uint32 = 1 << 27 // Hotter reserves the high link bit for the interval class.
	linkMask  uint32 = 1<<28 - 1
	halfCycle uint32 = 1 << 31
)

type slot[K comparable] struct {
	key        K
	last, link uint32 // clock, then four bits of frequency and a one-based chain link
}

func (s *slot[K]) class() uint32 { return (s.link & reusedBit) >> 27 }
func (s *slot[K]) count() uint32 { return s.link >> 28 }

type shard[K comparable, V any] struct {
	mu                                         sync.Mutex
	entries                                    []slot[K]
	values                                     []V
	head                                       []uint32
	sketch                                     []byte
	high                                       []uint32 // v2 only, high half of the request timestamp
	loads                                      map[K]*flight[V]
	hash                                       func(K) uint64
	rng                                        *rand.Rand
	now                                        uint64
	n, window, cursor, refresh, period, recent int
	q                                          float64
	mask                                       uint32
	hist                                       *history
	split                                      *splitHistory
	adaptive, protect                          bool
	smooth                                     bool
	saturated, guard, boost                    float64
}

func (s *shard[K, V]) init(c int, hash func(K) uint64, policy Policy) {
	s.hash = hash
	s.adaptive = policy == Adaptive
	s.smooth = policy == Smooth
	s.mask = linkMask
	if policy == Hotter {
		s.mask = reusedBit - 1
		s.split = new(splitHistory)
	} else {
		s.hist = new(history)
	}
	s.entries = make([]slot[K], c)
	s.values = make([]V, c)
	s.head = make([]uint32, (c+1)/2)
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

// Exactly one update per hit or insertion. A failed GetIfPresent followed
// by Set must not increment both the request clock and the sketch twice.
func (s *shard[K, V]) observe(h uint64) uint32 {
	s.now++
	if s.high == nil && uint32(s.now)&(halfCycle-1) == 0 {
		now := uint32(s.now)
		for i := range s.n {
			if now-s.entries[i].last >= halfCycle {
				s.entries[i].last = now - (halfCycle - 1)
			}
		}
	}
	if s.now%uint64(s.refresh) == 0 {
		if s.split != nil {
			s.saturated *= .875
			s.guard, s.boost = s.split.refresh(s.window, len(s.entries), s.saturated)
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
	if s.now%uint64(s.period) == 0 {
		for i, b := range s.sketch {
			s.sketch[i] = (b >> 1) & 0x55
		}
	}
	var pos [4]int
	m := byte(3)
	for i := range pos {
		j := index(h, len(s.sketch)*4)
		pos[i] = j
		m = min(m, s.sketch[j>>2]>>((j&3)*2)&3)
		h *= 0x9e3779b97f4a7c15
	}
	if m < 3 {
		for _, j := range pos {
			b := &s.sketch[j>>2]
			shift := (j & 3) * 2
			if (*b>>shift)&3 == m {
				*b += 1 << shift
			}
		}
		m++
	}
	return 2*uint32(m) - 1
}

func (s *shard[K, V]) find(k K, h uint64) int {
	for j := s.head[index(h, len(s.head))]; j != 0; j = s.entries[j-1].link & s.mask {
		if s.entries[j-1].key == k {
			return int(j - 1)
		}
	}
	return -1
}

func (s *shard[K, V]) touch(i int, h uint64) {
	f := s.observe(h)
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
		// The sketch still sees every hit, including bursts.
		if age > len(s.entries)/16 {
			count++
		}
	} else {
		s.hist.finish(age, true)
		count++
	}
	f = min(15, max(f, count))
	e.last, e.link = uint32(s.now), link|(f<<28)
	if s.high != nil {
		s.high[i] = uint32(s.now >> 32)
	}
}
func (s *shard[K, V]) unlink(i int) {
	p := &s.head[index(mix(s.hash(s.entries[i].key)), len(s.head))]
	for *p&s.mask != uint32(i+1) {
		p = &s.entries[(*p&s.mask)-1].link
	}
	*p = (*p &^ s.mask) | (s.entries[i].link & s.mask)
}
func (s *shard[K, V]) place(i int, h uint64, e slot[K], v V) {
	b := index(h, len(s.head))
	e.link = (e.link &^ s.mask) | s.head[b]
	s.head[b] = uint32(i + 1)
	s.entries[i], s.values[i] = e, v
}
func (s *shard[K, V]) move(from, to int) {
	s.unlink(from)
	e := s.entries[from]
	s.place(to, mix(s.hash(e.key)), e, s.values[from])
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
	f := s.observe(h)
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
		s.cursor = (i + 1) % s.window
	} else {
		s.n++
	}
	s.place(i, h, slot[K]{k, uint32(s.now), f << 28}, v)
	if s.high != nil {
		s.high[i] = uint32(s.now >> 32)
	}
}

func (s *shard[K, V]) remove(i int) {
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
	clear(s.entries[:s.n])
	clear(s.values[:s.n])
	clear(s.head)
	clear(s.sketch)
	if s.split != nil {
		*s.split = splitHistory{}
	} else {
		*s.hist = history{}
	}
	s.protect = false
	s.saturated, s.guard, s.boost = 0, 0, 0
	s.n, s.cursor, s.recent, s.now, s.q = 0, 0, 0, 0, 0
	s.loads = nil
}
