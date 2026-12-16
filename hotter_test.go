package hotter

import (
	"testing"
	"unsafe"
)

func TestHotterIntervals(t *testing.T) {
	c := Must(&Options[int, int]{MaximumSize: 1600, Shards: 1})
	s := &c.shards[0]
	if Hotter != 0 || s.split == nil || unsafe.Sizeof(*s.split) != 4096 {
		t.Fatal("default must use two curves in 4 KiB")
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
	if s.split[0].hits[bin(5)] != 1 || s.split[1].hits[bin(5)] != 0 {
		t.Fatal("promotion must close the interval in its starting class")
	}
	check(1, 1, 5)
	check(100, 1, 5)
	check(101, 1, 6)
	if s.split[1].hits[bin(101)] == 0 {
		t.Fatal("missing spaced repeat")
	}
	c.Invalidate(1)
	c.Set(1, 1)
	if e := s.entries[s.find(1, mix(c.hash(1)))]; e.class() != 0 || e.count() != 5 {
		t.Fatal("reinsertion should retain sketch evidence only")
	}
}

func TestHotterCollisionChain(t *testing.T) {
	c := Must(&Options[int, int]{MaximumSize: 32})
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
	if _, err := New(&Options[int, int]{MaximumSize: 2*(1<<27-1) + 1, Shards: 2}); err == nil {
		t.Fatal("oversized shard accepted")
	}
}
