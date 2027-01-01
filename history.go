package hotter

import "math/bits"

const nBins = 128

type pool struct{ hits, time float64 }

type interval[T float32 | float64] struct{ ends, hits, partial T }

type history struct {
	bins  [nBins]interval[float64]
	value [nBins]float64
}

// The two classes occupy equal halves of one buffer. Only completed
// intervals need storage. A fixed table keeps victim sampling independent
// of the current horizon. Unobserved ages have zero rate.
type splitHistory []interval[float32]
type splitRates [2][nBins]float32

func newSplitHistory(capacity int) splitHistory {
	// Cover 64 shard capacities in policy events, rounded up to a
	// multiple of eight bins. This includes the whole packet range.
	n := 8 * (1 + bin(64*capacity)/8)
	return make(splitHistory, 2*n)
}

func (h *splitHistory) grow(b int) {
	n := len(*h) / 2
	m := min(nBins, max(n+16, 8*(1+b/8)))
	next := make(splitHistory, 2*m)
	copy(next[:m], (*h)[:n])
	copy(next[m:], (*h)[n:])
	*h = next
}

func (h *splitHistory) finish(group uint32, age int, hit bool) {
	b, offset := binAndOffset(age)
	if b >= len(*h)/2 {
		h.grow(b)
	}
	c := &(*h)[int(group)*(len(*h)/2)+b]
	c.ends++
	c.partial += float32(offset + 1)
	if hit {
		c.hits++
	}
}

func (h splitHistory) refresh(rates *splitRates, window, capacity int, saturated float64, warm bool) (float64, float64) {
	n := len(h) / 2
	end := max(fitCurve(h[:n], rates[0][:n]), fitCurve(h[n:], rates[1][:n]))
	// The two curves rank entries separately but share admission protection.
	var hits [nBins]float64
	for i := 1; i < end; i++ {
		hits[i] = float64(h[i].hits) + float64(h[n+i].hits)
	}
	guard, boost, total := protection(hits[:end], window, capacity, saturated)
	// Reconsider the decision on every refresh.
	if guard > .25 && h.packet(capacity, warm, total) {
		return 0, 0
	}
	// Bins after end are already zero. A rounded scale of one is a no-op.
	if scale := float32(1 - guard); scale != 1 {
		for i := range rates {
			v := rates[i][:end]
			for j := range v {
				v[j] *= scale
			}
		}
	}
	return guard, boost
}

func (h *history) smoothRank(window, capacity int, saturated float64) (float64, float64) {
	var hits [nBins]float64
	for i := range h.bins {
		hits[i] = h.bins[i].hits
	}
	guard, boost, _ := protection(hits[:], window, capacity, saturated)
	for i := range h.value {
		h.value[i] *= 1 - guard
	}
	return guard, boost
}

// The existing age histogram is already decayed. S is the chance that
// two draws outside the window coincide in the same long-interval bin.
// X is the share of hits that found a saturated resident counter.
func protection(hits []float64, window, capacity int, saturated float64) (guard, boost, total float64) {
	var mass, pairs float64
	start, end := bin(window), bin(capacity/4)
	for i, n := range hits {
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
	return guard, boost, total
}

// Count pairs of hits in the same long-interval bin. Ignore the first
// window slots of time: even an item rejected from the main cache can
// collect these hits. With no evidence we initially protect residents.
// Recompute from the decaying histogram before every new epoch.
func (h *history) concentrated(window, capacity int) bool {
	var mass, pairs float64
	end := bin(capacity / 4)
	for i := bin(window) + 1; i < len(h.bins); i++ {
		n := h.bins[i].hits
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

// Age is measured in requests, starting at one. Four bins per octave.
// Maximum age is 2^32-1. The clock is rebased every half-cycle.
func bin(t int) int {
	b, _ := binAndOffset(t)
	return b
}

// The first eight bins have width one. Setting bit 2 clamps the shift
// to zero for small ages. The low d bits give the offset in a bin of width 2^d.
func binAndOffset(age int) (int, int) {
	d := bits.Len(uint(age)|4) - 3
	return 4*d + (age >> d), age & ((1 << d) - 1)
}

func binWidth(b int) int { return 1 << max(0, b/4-1) }

// A completed interval contributes full exposure to all earlier bins
// and partial exposure to its last bin. Eviction ends it without a hit.
func (h *history) finish(age int, hit bool) {
	b, offset := binAndOffset(age)
	h.bins[b].ends++
	h.bins[b].partial += float64(offset + 1)
	if hit {
		h.bins[b].hits++
	}
}

func (h *history) fit() int {
	return fitCurve(h.bins[:], h.value[:])
}

// The upper hull of cumulative (time, hits) computed right to left.
// Once a pool is dominated by its right neighbor, merge them.
// The first slope for each starting age is its best forward hit/time ratio.
// Return the exclusive upper bound of the fitted bins.
func fitCurve[T float32 | float64](bins []interval[T], value []T) int {
	var stack [nBins]pool
	top := 0
	longer := 0.0
	// Empty trailing bins have zero slope. A positive slope never
	// merges with this tail, so it cannot affect earlier bins.
	b := len(bins) - 1
	for b > 0 && bins[b] == (interval[T]{}) {
		b--
	}
	end := b + 1
	clear(value[end:])
	for ; b >= 1; b-- {
		width := float64(binWidth(b))
		c := &bins[b]
		p := pool{float64(c.hits), (longer+1)*width + float64(c.partial)}
		longer += float64(c.ends)
		c.hits *= .875
		c.ends *= .875
		c.partial *= .875
		for top > 0 && p.hits*stack[top-1].time <= stack[top-1].hits*p.time {
			top--
			p.hits += stack[top].hits
			p.time += stack[top].time
		}
		stack[top] = p
		top++
		value[b] = T(p.hits / p.time)
	}
	return end
}

func (h splitHistory) packet(capacity int, warm bool, total float64) bool {
	// Narrow band on cold start. Once the shard has observed three
	// capacities, allow a wider spread and longer series of repeats.
	lo, hi := bin(capacity/4)+1, bin(capacity)
	fraction := .25
	if warm {
		lo, hi = bin(capacity/8), bin(capacity*3/2)
		fraction = 1.0 / 16
	}
	var first, reused float64
	for i := lo; i <= hi; i++ {
		first += float64(h[i].hits)
		reused += float64(h[len(h)/2+i].hits)
	}
	if first <= float64(capacity)/32 {
		return false
	}
	if !warm && total <= max(8, float64(capacity)/16) {
		return false
	}
	return first > total*.8 || first > total*fraction && first+reused > total*(63.0/64)
}
