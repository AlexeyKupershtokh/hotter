package main

import (
	"math/bits"
	"math/rand/v2"
)

// Online, sequential policy simulator for uint64 keys. The clock and the
// saturating resident count share one word. Hash collisions compare full keys.
type record struct{ key, stamp uint64 }

func (r record) frequency() uint64 { return r.stamp & 15 }
func (r record) age(now int) int {
	// Keep extremely old objects inside the last supported histogram bin.
	return min(now-int(r.stamp>>4), int(1<<32-2))
}

// Four sketch probes. Size and masks are fixed when the cache is created.
type packedSketch struct {
	buf              []byte
	bits, mask, keep byte
}

func newSketch(n int, width byte) packedSketch {
	if width != 2 && width != 4 {
		panic("invalid counter width")
	}
	m := byte(1<<width - 1)
	// Clear each field's high bit after halving (0x77 or 0x55).
	return packedSketch{make([]byte, n*int(width)/8), width, m, 255 - (255/m)*(1<<(width-1))}
}
func (s packedSketch) halve() {
	for i, v := range s.buf {
		s.buf[i] = (v >> 1) & s.keep
	}
}
func scaleHash(h uint64, n int) int {
	a, _ := bits.Mul64(h, uint64(n))
	return int(a)
}
func scramble(h uint64) uint64 {
	h ^= h >> 30
	h *= 0xbf58476d1ce4e5b9
	h ^= h >> 27
	h *= 0x94d049bb133111eb
	return h ^ (h >> 31)
}
func (s packedSketch) observe(h uint64) uint64 {
	f := s.mask
	for range 4 {
		// Choose a random bit, then round down to the containing field.
		bit := scaleHash(h, len(s.buf)*8)
		i, shift := bit>>3, byte(bit&7)&(8-s.bits)
		v := (s.buf[i] >> shift) & s.mask
		if v < s.mask {
			s.buf[i] += 1 << shift
			v++
		}
		f = min(f, v)
		h *= 0x9e3779b97f4a7c15
	}
	return uint64(f)
}

type waitRank2 struct {
	slots                                           []record
	head, next                                      []uint32 // one-based indices, 0 is end of chain
	sketch                                          packedSketch
	hist                                            history
	seed                                            uint64
	rng                                             *rand.Rand
	n, window, cursor, now, refresh, period, recent int
	q                                               float64
	evidence, adaptive                              bool // controls for ablation tests
}

func init() {
	for _, name := range []string{"WaitRank2", "Lite", "Packed", "Evidence", "Clock"} {
		extra[name] = func(c, r int) access { return newWait2(c, r, name).get }
	}
}
func newWait2(c, rep int, name string) *waitRank2 {
	if c < 1 || uint64(c) > 1<<32-1 {
		panic("invalid capacity")
	}
	// Scale the number of counters with the aging period. Four probes
	// per observation keep the mean increments per field at one per epoch.
	period, width := 4*c, byte(4)
	switch name {
	case "WaitRank2":
		period = 8 * c
	case "Lite":
		period, width = 8*c, 2
	case "Packed", "Evidence", "Clock":
	default:
		panic("unknown policy")
	}
	return &waitRank2{slots: make([]record, c), head: make([]uint32, (c+1)/2), next: make([]uint32, c),
		sketch: newSketch(period*4, width), period: period, window: max(1, c/100), refresh: max(128, c/4),
		seed: rand.New(rand.NewPCG(uint64(rep), 91)).Uint64(), rng: rand.New(rand.NewPCG(uint64(rep), 42)),
		evidence: name != "Packed", adaptive: name != "Packed" && name != "Evidence"}
}
func (w *waitRank2) unlink(i int) {
	p := &w.head[scaleHash(scramble(w.slots[i].key+w.seed), len(w.head))]
	for *p != uint32(i+1) {
		p = &w.next[*p-1]
	}
	*p = w.next[i]
}
func (w *waitRank2) place(i int, s record) {
	b := scaleHash(scramble(s.key+w.seed), len(w.head))
	w.next[i] = w.head[b]
	w.head[b] = uint32(i + 1)
	w.slots[i] = s
}

// Reuse the forward-density index from v1. Only the frequency term
// discounts the waiting time by the recent hit fraction.
func (w *waitRank2) victim() int {
	c := len(w.slots)
	q := w.q
	if !w.adaptive {
		q = 1
	}
	victim, best := w.cursor, 1e100
	for trial := range sampleSize {
		j := w.cursor
		if trial > 0 {
			if c == w.window {
				break
			}
			j = w.window + w.rng.IntN(c-w.window)
		}
		s := w.slots[j]
		a, f := s.age(w.now)+1, s.frequency()
		if trial == 0 {
			// A FIFO entrant must show evidence beyond its first request.
			f--
		}
		v := w.hist.value[bin(a)] + float64(f)/(float64(8*c)+q*float64(a))
		if v < best {
			victim, best = j, v
		}
	}
	return victim
}

func (w *waitRank2) get(k uint64) bool {
	w.now++
	if w.now%w.refresh == 0 {
		w.hist.fit(false)
		w.q = (7*w.q + float64(w.recent)/float64(w.refresh)) / 8
		w.recent = 0
	}
	if w.now%w.period == 0 {
		w.sketch.halve()
	}
	h := scramble(k + w.seed)
	f := w.sketch.observe(h)
	for j := w.head[scaleHash(h, len(w.head))]; j != 0; j = w.next[j-1] {
		s := &w.slots[j-1]
		if s.key == k {
			w.hist.finish(s.age(w.now), true)
			w.recent++
			if w.evidence {
				// Aging or noise in the sketch cannot erase a resident hit.
				f = min(15, max(f, s.frequency()+1))
			}
			s.stamp = uint64(w.now)<<4 | f
			return true
		}
	}
	i := w.n
	if i == len(w.slots) {
		j := w.victim()
		w.hist.finish(w.slots[j].age(w.now), false)
		w.unlink(j)
		i = w.cursor
		if i != j {
			w.unlink(i)
			w.place(j, w.slots[i])
		}
		w.cursor = (i + 1) % w.window
	} else {
		w.n++
	}
	w.place(i, record{k, uint64(w.now)<<4 | f})
	return false
}
