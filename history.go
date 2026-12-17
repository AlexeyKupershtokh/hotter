package hotter

import "math/bits"

const nBins = 128

type pool struct{ hits, time float64 }

// Both layouts store 4 KiB per shard. Fit always computes slopes in float64.
type curve[T float32 | float64] struct{ ends, hits, partial, value [nBins]T }
type history = curve[float64]
type splitHistory [2]curve[float32]

func (h *splitHistory) refresh(window, capacity int, saturated float64, warm bool) (float64, float64) {
	end := max(h[0].fit(), h[1].fit())
	// The two curves rank entries separately but share admission protection.
	var hits [nBins]float64
	for i := 1; i < end; i++ {
		hits[i] = float64(h[0].hits[i]) + float64(h[1].hits[i])
	}
	guard, boost, total := protection(hits[:end], window, capacity, saturated)
	// Reconsider the decision on every refresh.
	if guard > .25 && h.packet(capacity, warm, total) {
		return 0, 0
	}
	// Bins after end are already zero. A rounded scale of one is a no-op.
	if scale := float32(1 - guard); scale != 1 {
		for i := range h {
			v := h[i].value[:end]
			for j := range v {
				v[j] *= scale
			}
		}
	}
	return guard, boost
}

func (h *curve[T]) smoothRank(window, capacity int, saturated float64) (float64, float64) {
	var hits [nBins]float64
	for i, n := range h.hits {
		hits[i] = float64(n)
	}
	guard, boost, _ := protection(hits[:], window, capacity, saturated)
	for i := range h.value {
		h.value[i] *= T(1 - guard)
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
func (h *curve[T]) concentrated(window, capacity int) bool {
	var mass, pairs float64
	end := bin(capacity / 4)
	for i := bin(window) + 1; i < len(h.hits); i++ {
		n := float64(h.hits[i])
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
func (h *curve[T]) finish(age int, hit bool) {
	b, offset := binAndOffset(age)
	h.ends[b]++
	h.partial[b] += T(offset + 1)
	if hit {
		h.hits[b]++
	}
}

// The upper hull of cumulative (time, hits) computed right to left.
// Once a pool is dominated by its right neighbor, merge them.
// The first slope for each starting age is its best forward hit/time ratio.
// Return the exclusive upper bound of the fitted bins.
func (h *curve[T]) fit() int {
	var stack [nBins]pool
	top := 0
	longer := 0.0
	// Empty trailing bins have zero slope. A positive slope never
	// merges with this tail, so it cannot affect earlier bins.
	b := nBins - 1
	for b > 0 && h.ends[b] == 0 && h.hits[b] == 0 && h.partial[b] == 0 {
		b--
	}
	end := b + 1
	clear(h.value[end:])
	for ; b >= 1; b-- {
		width := float64(binWidth(b))
		p := pool{float64(h.hits[b]), (longer+1)*width + float64(h.partial[b])}
		longer += float64(h.ends[b])
		h.hits[b] *= .875
		h.ends[b] *= .875
		h.partial[b] *= .875
		for top > 0 && p.hits*stack[top-1].time <= stack[top-1].hits*p.time {
			top--
			p.hits += stack[top].hits
			p.time += stack[top].time
		}
		stack[top] = p
		top++
		h.value[b] = T(p.hits / p.time)
	}
	return end
}

func (h *splitHistory) packet(capacity int, warm bool, total float64) bool {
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
		first += float64(h[0].hits[i])
		reused += float64(h[1].hits[i])
	}
	if first <= float64(capacity)/32 {
		return false
	}
	if !warm && total <= max(8, float64(capacity)/16) {
		return false
	}
	return first > total*.8 || first > total*fraction && first+reused > total*(63.0/64)
}
