package main

import (
	"math/bits"
	"math/rand/v2"
)

// WaitRank is an online policy simulator, not a concurrent key/value store.
// One table for the entire cache, no saved identifiers of evicted items.
const nBins = 128
const sampleSize = 16

type slot struct {
	key        uint64
	last, freq int
}
type pool struct{ hits, time float64 }
type history struct{ ends, hits, partial, value [nBins]float64 }
type waitRank struct {
	slots                        []slot
	index                        map[uint64]int
	now, window, cursor, refresh int
	counters                     []byte
	seed                         uint64
	rng                          *rand.Rand
	h                            history
	mode                         string
}

func init() {
	for _, mode := range []string{"WaitRank", "NoIndex", "Local"} {
		extra[mode] = func(c, r int) access { return newWait(c, r, mode).get }
	}
}
func newWait(c, rep int, mode string) *waitRank {
	return &waitRank{
		slots: make([]slot, 0, c), index: make(map[uint64]int, c),
		window: max(1, c/100), refresh: max(128, c/4), counters: make([]byte, 16*c),
		rng:  rand.New(rand.NewPCG(uint64(rep), 42)),
		seed: rand.New(rand.NewPCG(uint64(rep), 91)).Uint64(), mode: mode,
	}
}

// Age is measured in requests, starting at one. Four bins per octave.
// The runner uses traces far shorter than the last supported age (2^32-1).
func bin(t int) int {
	if t < 4 {
		return t
	}
	d := bits.Len(uint(t)) - 3
	return 4*d + (t >> d)
}
func lower(b int) int {
	if b < 4 {
		return b
	}
	return (4 + b%4) << (b/4 - 1)
}

// A completed interval contributes full exposure to all earlier bins
// and partial exposure to its last bin. Eviction ends it without a hit.
func (h *history) finish(age int, hit bool) {
	b := bin(age)
	h.ends[b]++
	h.partial[b] += float64(age - lower(b) + 1)
	if hit {
		h.hits[b]++
	}
}

// The upper hull of cumulative (time, hits) computed right to left.
// Once a pool is dominated by its right neighbor, merge them.
// The first slope for each starting age is its best forward hit/time ratio.
func (h *history) fit(local bool) {
	var stack [nBins]pool
	top := 0
	longer := 0.0
	for b := nBins - 1; b >= 1; b-- {
		width := float64(lower(b+1) - lower(b))
		p := pool{h.hits[b], (longer+1)*width + h.partial[b]}
		longer += h.ends[b]
		h.hits[b] *= .875
		h.ends[b] *= .875
		h.partial[b] *= .875
		for !local && top > 0 && p.hits*stack[top-1].time <= stack[top-1].hits*p.time {
			top--
			p.hits += stack[top].hits
			p.time += stack[top].time
		}
		stack[top] = p
		top++
		h.value[b] = p.hits / p.time
	}
}

// Four hashed positions in one shared counter array. The estimate is
// recorded on access, so evaluating a victim needs no sketch lookup.
func (w *waitRank) count(k uint64) int {
	if w.now%(cap(w.slots)*4) == 0 {
		for i := range w.counters {
			w.counters[i] >>= 1
		}
	}
	h := k + w.seed
	h ^= h >> 30
	h *= 0xbf58476d1ce4e5b9
	h ^= h >> 27
	h *= 0x94d049bb133111eb
	h ^= h >> 31
	v := byte(255)
	for range 4 {
		i, _ := bits.Mul64(h, uint64(len(w.counters)))
		if w.counters[i] < 255 {
			w.counters[i]++
		}
		v = min(v, w.counters[i])
		h *= 0x9e3779b97f4a7c15
	}
	return int(v)
}

// The outgoing FIFO entry competes with 15 sampled residents. Equal
// scores favor the incumbent. Age is the age at the next request.
func (w *waitRank) victim() int {
	c := len(w.slots)
	i, best := w.cursor, 1e100
	for trial := range sampleSize {
		j := w.cursor
		if trial > 0 {
			if c == w.window {
				break
			}
			j = w.window + w.rng.IntN(c-w.window)
		}
		s := w.slots[j]
		a := w.now - s.last + 1
		rate := w.h.value[bin(a)]
		scale := float64(8*c + a)
		v := rate + float64(s.freq-1)/scale
		if trial > 0 {
			v += 1 / scale
		}
		if v < best {
			best = v
			i = j
		}
	}
	return i
}
func (w *waitRank) get(k uint64) bool {
	w.now++
	if w.mode != "NoIndex" && w.now%w.refresh == 0 {
		w.h.fit(w.mode == "Local")
	}
	f := w.count(k)
	if i, ok := w.index[k]; ok {
		s := &w.slots[i]
		w.h.finish(w.now-s.last, true)
		s.last = w.now
		s.freq = f
		return true
	}
	i := len(w.slots)
	if i == cap(w.slots) {
		j := w.victim()
		w.h.finish(w.now-w.slots[j].last, false)
		delete(w.index, w.slots[j].key)
		i = w.cursor
		if j != i {
			w.slots[j] = w.slots[i]
			w.index[w.slots[j].key] = j
		}
		w.cursor = (i + 1) % w.window
	} else {
		w.slots = append(w.slots, slot{})
	}
	w.slots[i] = slot{k, w.now, f}
	w.index[k] = i
	return false
}
