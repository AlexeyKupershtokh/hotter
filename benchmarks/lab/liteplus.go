package main

import "math/rand/v2"

// LitePlus is a sequential policy simulator for complete uint64 keys.
// A one-based link uses 28 bits. The top four bits store resident evidence.
const linkMask uint32 = 1<<28 - 1
const halfCycle uint32 = 1 << 31

type liteEntry struct {
	key        uint64
	last, link uint32
}

func (s liteEntry) count() uint32 { return s.link >> 28 }
func (s liteEntry) next() uint32  { return s.link & linkMask }

type litePlus struct {
	entries                                    []liteEntry
	head                                       []uint32
	sketch                                     []byte
	hist                                       history
	seed                                       uint64
	rng                                        *rand.Rand
	now                                        uint64
	n, window, cursor, refresh, period, recent int
	q                                          float64
	adaptive, protect                          bool
	smooth                                     bool
	saturated, guard, boost                    float64
}

func init() {
	extra["LitePlus"] = func(c, r int) access { return newLitePlus(c, r).get }
	extra["Adaptive"] = func(c, r int) access { return newAdaptive(c, r).get }
	extra["Smooth"] = func(c, r int) access { return newSmooth(c, r).get }
}
func newSmooth(c, rep int) *litePlus {
	w := newLitePlus(c, rep)
	w.smooth = true
	return w
}
func newAdaptive(c, rep int) *litePlus {
	w := newLitePlus(c, rep)
	w.adaptive = true
	return w
}

// Count pairs of hits in the same long-interval bin. Ignore the first
// window slots of time: even an item rejected from the main cache can
// collect these hits. With no evidence we initially protect residents.
// Recompute from the decaying histogram before every new epoch.
func (h *history) concentrated(window, capacity int) bool {
	var mass, pairs float64
	end := bin(capacity / 4)
	for i := bin(window) + 1; i < len(h.hits); i++ {
		n := h.hits[i]
		mass += n
		if i > end {
			pairs += n * n
		}
	}
	if 10*pairs < mass*mass {
		return false
	}
	clear(h.value[:])
	return true
}

// The existing age histogram is already decayed. S is the chance that
// two draws outside the window coincide in the same long-interval bin.
// X is the share of hits that found a saturated resident counter.
func (h *history) smoothRank(window, capacity int, saturated float64) (guard, boost float64) {
	var mass, pairs, total float64
	start, end := bin(window), bin(capacity/4)
	for i, n := range h.hits {
		total += n
		if i > start {
			mass += n
			if i > end {
				pairs += n * n
			}
		}
	}
	s := min(1, pairs/max(1, mass*mass))
	x := min(1, saturated/max(1, total))
	t := 1 - s
	for range 5 {
		t *= t
	}
	g := (1 - t) * (1 - x)
	guard = g * g * g * g
	// Let old entries lose rank faster under saturation or uncertain protection.
	boost = 4 * (s*s*x + guard*(1-guard)*(1-s)*(1-s))
	for i := range h.value {
		h.value[i] *= 1 - guard
	}
	return guard, boost
}
func newLitePlus(c, rep int) *litePlus {
	if c < 1 || uint64(c) > uint64(linkMask) {
		panic("LitePlus: capacity must be in [1, 2^28-1]")
	}
	return &litePlus{
		entries: make([]liteEntry, c), head: make([]uint32, (c+1)/2), sketch: make([]byte, 8*c),
		seed:   rand.New(rand.NewPCG(uint64(rep), 91)).Uint64(),
		rng:    rand.New(rand.NewPCG(uint64(rep), 42)),
		window: max(1, c/100), refresh: max(128, c/4), period: 8 * c,
	}
}

// Increment only minima. Re-read each field to avoid incrementing it
// twice if two hashes coincide. The three nonzero levels map to 1,3,5.
func (w *litePlus) observe(h uint64) uint32 {
	var pos [4]int
	m := byte(3)
	for i := range 4 {
		j := scaleHash(h, len(w.sketch)*4)
		pos[i] = j
		m = min(m, w.sketch[j>>2]>>((j&3)*2)&3)
		h *= 0x9e3779b97f4a7c15
	}
	if m < 3 {
		for _, j := range pos {
			b := &w.sketch[j>>2]
			shift := (j & 3) * 2
			if (*b>>shift)&3 == m {
				*b += 1 << shift
			}
		}
		m++
	}
	return 2*uint32(m) - 1
}

// Rebase at half turns of the modulo-2^32 clock. Very old entries
// never appear young when the low word wraps. No scan on ordinary hits.
func (w *litePlus) rebase(now uint32) {
	for i := range w.n {
		e := &w.entries[i]
		if now-e.last >= halfCycle {
			e.last = now - (halfCycle - 1)
		}
	}
}
func (w *litePlus) tick() {
	w.now++
	if uint32(w.now)&(halfCycle-1) == 0 {
		w.rebase(uint32(w.now))
	}
	if w.now%uint64(w.refresh) == 0 {
		w.hist.fit(false)
		if w.adaptive {
			w.protect = w.hist.concentrated(w.window, len(w.entries))
		} else if w.smooth {
			w.saturated *= .875
			w.guard, w.boost = w.hist.smoothRank(w.window, len(w.entries), w.saturated)
		}
		w.q = (7*w.q + float64(w.recent)/float64(w.refresh)) / 8
		w.recent = 0
	}
	if w.now%uint64(w.period) == 0 {
		for i, b := range w.sketch {
			w.sketch[i] = (b >> 1) & 0x55
		}
	}
}
func (w *litePlus) unlink(i int) {
	p := &w.head[scaleHash(scramble(w.entries[i].key+w.seed), len(w.head))]
	for *p&linkMask != uint32(i+1) {
		p = &w.entries[(*p&linkMask)-1].link
	}
	*p = (*p &^ linkMask) | w.entries[i].next()
}
func (w *litePlus) place(i, b int, s liteEntry) {
	s.link = (s.link &^ linkMask) | w.head[b]
	w.head[b] = uint32(i + 1)
	w.entries[i] = s
}
func (w *litePlus) score(i int, discount float64) float64 {
	e := w.entries[i]
	age := int(uint32(w.now)-e.last) + 1
	return w.hist.value[bin(age)] + (float64(e.count())-discount)/(float64(w.period)+(w.q+w.boost)*float64(age))
}

// FIFO entrant plus 15 sampled residents. Draw four independent starts
// and visit 4+4+4+3 adjacent slots with circular wrap in the main region.
func (w *litePlus) victim() int {
	c := len(w.entries)
	victim := w.cursor
	if c == w.window {
		return victim
	}
	d := .5 + 2*w.guard
	if w.protect {
		d += 2
		// The entrant cannot beat even the smallest positive resident score.
		if w.entries[victim].count() <= 2 {
			return victim
		}
	}
	best := w.score(victim, d)
	if best <= 0 {
		return victim
	}
	for block := range 4 {
		j := w.window + w.rng.IntN(c-w.window)
		for range min(4, 15-4*block) {
			v := w.score(j, 0)
			if v < best {
				victim, best = j, v
			}
			j++
			if j == c {
				j = w.window
			}
		}
	}
	return victim
}
func (w *litePlus) get(k uint64) bool {
	w.tick()
	h := scramble(k + w.seed)
	b := scaleHash(h, len(w.head))
	f := w.observe(h)
	now := uint32(w.now)
	for j := w.head[b]; j != 0; j = w.entries[j-1].next() {
		s := &w.entries[j-1]
		if s.key == k {
			w.hist.finish(int(now-s.last), true)
			w.recent++
			if w.smooth && s.count() == 15 {
				w.saturated++
			}
			f = min(15, max(f, s.count()+1))
			s.last, s.link = now, s.next()|(f<<28)
			return true
		}
	}
	i := w.n
	if i == len(w.entries) {
		j := w.victim()
		w.hist.finish(int(now-w.entries[j].last), false)
		w.unlink(j)
		i = w.cursor
		if i != j {
			w.unlink(i)
			moved := w.entries[i]
			w.place(j, scaleHash(scramble(moved.key+w.seed), len(w.head)), moved)
		}
		w.cursor = (i + 1) % w.window
	} else {
		w.n++
	}
	w.place(i, b, liteEntry{k, now, f << 28})
	return false
}
