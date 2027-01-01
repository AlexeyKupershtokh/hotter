package hotter

import (
	"math/rand/v2"
	"testing"
)

// Stream shared with simulator/test.ts. Each batch is read twice, then
// discarded. Protecting the old batch would crowd out the next one.
func TestHotterBatches(t *testing.T) {
	const capacity, width, batches = 1024, 768, 24
	c := Must(&Options[uint64, uint64]{MaximumSize: capacity, Shards: 1})
	s := &c.shards[0]
	c.hash = func(k uint64) uint64 { return mix(k + 1) }
	s.hash = c.hash
	s.rng = rand.New(rand.NewPCG(11, 42))
	hits := 0
	for i := range 2 * width * batches {
		k := uint64(i/(2*width)*width + i%width)
		if v, ok := c.GetIfPresent(k); ok {
			if v != ^k || i%(2*width) < width {
				t.Fatalf("unexpected hit at request %d", i)
			}
			hits++
		} else {
			c.Set(k, ^k)
		}
	}
	if hits != 18391 {
		t.Fatalf("got %d of %d second-pass hits, want 18391", hits, width*batches)
	}
}

func TestHotterPacketProtection(t *testing.T) {
	const capacity = 1024
	h := newSplitHistory(capacity)
	var rates splitRates
	add := func(group, age, n int) {
		for range n {
			h.finish(uint32(group), age, true)
		}
	}
	// Mid-range first returns can override both terms on cold start.
	add(0, 768, 256)
	if g, b := h.refresh(&rates, 10, capacity, 4, false); g != 0 || b != 0 || rates[0][bin(768)] == 0 {
		t.Fatalf("batch protection g=%g b=%g, rate=%g", g, b, rates[0][bin(768)])
	}
	// Long recurring loops must be able to restore protection.
	add(1, 2048, 4096)
	if g, _ := h.refresh(&rates, 10, capacity, 0, true); g <= .25 {
		t.Fatalf("protection did not recover, g=%g", g)
	}
	// After warmup, a smaller first-return share and a wider band qualify.
	clear(h)
	rates = splitRates{}
	add(0, 1280, 128)
	add(1, 1280, 1024)
	if g, _ := h.refresh(&rates, 10, capacity, 0, false); g <= .25 {
		t.Fatal("applied warm thresholds on cold start")
	}
	if g, b := h.refresh(&rates, 10, capacity, 0, true); g != 0 || b != 0 {
		t.Fatalf("warm batch protection g=%g b=%g", g, b)
	}
}

func TestHotterIntervals(t *testing.T) {
	c := Must(&Options[int, int]{MaximumSize: 1600, Shards: 1})
	s := &c.shards[0]
	if Hotter != 0 || s.split == nil || len(s.split) != 2*64 || s.rates == nil {
		t.Fatal("unexpected initial history size")
	}
	c.Set(1, 1)
	check := func(gap int, group, count uint32) {
		t.Helper()
		for range gap - 1 {
			c.Set(2, 2)
		}
		if _, ok := c.GetIfPresent(1); !ok {
			t.Fatal("missing key")
		}
		e := s.entries[0]
		if e.class() != group || e.count() != count {
			t.Fatalf("gap %d: class %d, frequency %d, want %d and %d", gap, e.class(), e.count(), group, count)
		}
	}
	check(1, 0, 3)
	check(1, 0, 5)
	check(4, 0, 5)
	check(5, 1, 5)
	if s.split[bin(5)].hits != 1 || s.split[len(s.split)/2+bin(5)].hits != 0 {
		t.Fatal("promotion must close the interval in its starting class")
	}
	check(1, 1, 5)
	check(100, 1, 5)
	check(101, 1, 6)
	if s.split[len(s.split)/2+bin(101)].hits == 0 {
		t.Fatal("missing spaced repeat")
	}
	c.Invalidate(1)
	c.Set(1, 1)
	if e := s.entries[s.find(1, mix(c.hash(1)))]; e.class() != 0 || e.count() != 5 {
		t.Fatal("reinsertion should retain sketch evidence only")
	}
}

func TestHotterCollisionChain(t *testing.T) {
	c := Must(&Options[int, int]{MaximumSize: 32, Shards: 1})
	s := &c.shards[0]
	c.hash = func(int) uint64 { return 0 }
	s.hash = c.hash
	for k := range 4 {
		c.Set(k, k)
	}
	for k := range 4 {
		c.GetIfPresent(k)
	}
	c.Invalidate(2) // Repair the link from key 3, then move it into the hole.
	for _, k := range []int{0, 1, 3} {
		i := s.find(k, 0)
		if i < 0 || s.entries[i].class() != 1 || s.values[i] != k {
			t.Fatalf("lost key or class for %d", k)
		}
	}
}

func TestHotterShardLimit(t *testing.T) {
	const capacity = 64*maxShardSlots + 1
	if _, err := New(&Options[int, int]{MaximumSize: capacity, Shards: 64}); err == nil {
		t.Fatal("accepted 65,536 slots in a shard")
	}
	if n := defaultShards(capacity); n < 65 || (capacity-1)/n >= maxShardSlots {
		t.Fatalf("got %d shards for %d slots", n, capacity)
	}
}
