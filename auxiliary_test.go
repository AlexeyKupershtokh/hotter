package hotter

import (
	"math"
	"slices"
	"testing"
	"unsafe"
)

func emptySplit(h splitHistory) bool {
	for _, c := range h {
		if c != (interval[float32]{}) {
			return false
		}
	}
	return true
}

func TestGrowthPreservesIntervals(t *testing.T) {
	for _, capacity := range []int{1, 2, 7, 205, 1000, 11112, maxShardSlots} {
		h, full := newSplitHistory(capacity), make(splitHistory, 2*nBins)
		var rates, all splitRates
		if len(h)/2 <= bin(capacity*3/2) || len(h)/2 >= nBins {
			t.Fatal("bad initial horizon", capacity)
		}
		window := max(1, capacity/100)
		for i, age := range []int{1, 17, 31, 125, 2047, 2048, 8191, 1 << 17, 1 << 25, 1 << 31, math.MaxUint32} {
			for j := range 33 {
				h.finish(uint32(j&1), age, j%3 != 0)
				full.finish(uint32(j&1), age, j%3 != 0)
			}
			a, b := h.refresh(&rates, window, capacity, 3, i%2 == 1)
			c, d := full.refresh(&all, window, capacity, 3, i%2 == 1)
			if a != c || b != d || rates != all {
				t.Fatal(capacity, age, "different rates or protection")
			}
			n := len(h) / 2
			if n > nBins || !slices.Equal(h[:n], full[:n]) || !slices.Equal(h[n:], full[nBins:nBins+n]) {
				t.Fatal(capacity, age, "different history")
			}
		}
		clear(h)
		if len(h) != 2*nBins || !emptySplit(h) {
			t.Fatal("reset must reuse the storage")
		}
	}
}

func TestReadCounterLifetime(t *testing.T) {
	const capacity = 1024
	c := Must(&Options[int, int]{MaximumSize: capacity, Shards: 1})
	s := &c.shards[0]
	c.Set(0, 77)
	for range 2*capacity - 1 {
		c.GetIfPresent(0)
	}
	if s.readHits != nil || s.ready.Load() {
		t.Fatal("premature read buffer")
	}
	c.GetIfPresent(0)
	if len(s.readHits) != capacity || !s.ready.Load() {
		t.Fatal("first shared phase")
	}
	p := &s.readHits[0]
	c.GetIfPresent(0)
	c.InvalidateAll()
	for k := range capacity {
		c.Set(k, 77)
	}
	for range 2 * capacity {
		c.GetIfPresent(0)
	}
	if !s.ready.Load() || p != &s.readHits[0] || *p != 0 {
		t.Fatal("counters must be cleared and reused")
	}
	if unsafe.Sizeof(s.entries[0]) != 16 {
		t.Fatal("packing the sampling count must not increase slot size")
	}
}
