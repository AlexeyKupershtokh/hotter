package hotter

import (
	"math"
	"testing"
	"time"
	"unsafe"
)

func TestAutomaticSizing(t *testing.T) {
	check := func(c int) {
		n := defaultShards(c)
		if n < min(4, c) || n > c || (c-1)/n >= maxShardSlots ||
			(c > 1 && n < defaultShards(c-1)) {
			t.Fatalf("%d entries, %d shards", c, n)
		}
	}
	for c := 1; c <= 200_000; c++ {
		check(c)
	}
	for n := 1; n <= 65536; n++ {
		for _, d := range []int{-1, 0, 1} {
			check(maxShardSlots*n + d)
		}
	}
	check(math.MaxInt)
	if _, err := New(&Options[int, int]{MaximumSize: math.MaxInt}); err == nil {
		t.Fatal("accepted an unaddressable cache")
	}
	for _, n := range []int{1, 2, 3, 4, 5, 7, 64, 1000, 65535, 65536, 100003} {
		c := Must(&Options[uint64, uint64]{MaximumSize: n})
		var total int
		for i := range c.shards {
			s := &c.shards[i]
			k := len(s.entries)
			if k < 1 || k > maxShardSlots || k < n/c.Shards() || k > 1+(n-1)/c.Shards() || len(s.head) != 3*k {
				t.Fatal(n, i, k)
			}
			total += k
		}
		if total != n || c.Shards() != defaultShards(n) || n <= 64 && c.Shards() != min(n, 4) {
			t.Fatal(n, total, c.Shards())
		}
	}
	if unsafe.Sizeof(slot[uint64]{}) != 16 {
		t.Fatal("unexpected slot size")
	}
}

func TestDefaultShardCapacityAndTTL(t *testing.T) {
	for _, p := range testPolicies {
		for _, size := range []int{4, 7, 1024, 65536} {
			c := Must(&Options[int, int]{MaximumSize: size, Policy: p.policy, TTL: time.Hour})
			// Route exactly one key to each slot, including the remainder.
			n := c.Shards()
			width := uint64(math.MaxUint64) / uint64(n)
			c.hash = func(k int) uint64 { return uint64(k%n)*width + width/2 + uint64(k) }
			for i := range c.shards {
				c.shards[i].hash = c.hash
			}
			for k := range size {
				c.Set(k, ^k)
			}
			if c.EstimatedSize() != size {
				t.Fatal(p.name, size, c.EstimatedSize())
			}
			for k := range size {
				if v, ok := c.GetIfPresent(k); !ok || v != ^k {
					t.Fatal(p.name, size, k)
				}
			}
			advanceTTL(c, 2*time.Hour)
			if c.CleanUp() != size || c.EstimatedSize() != 0 {
				t.Fatal(p.name, size, "expired entries")
			}
		}
	}
}

func TestUint16Indices(t *testing.T) {
	for _, p := range testPolicies {
		for _, n := range []int{1, 2} {
			if _, err := New(&Options[int, int]{MaximumSize: n*maxShardSlots + 1, Shards: n, Policy: p.policy}); err == nil {
				t.Fatal(p.name, n)
			}
		}
		c := Must(&Options[int, int]{MaximumSize: maxShardSlots, Shards: 1, Policy: p.policy})
		s := &c.shards[0]
		// Pair the last two keys in one chain at the representable limit.
		c.hash = func(k int) uint64 {
			if k == maxShardSlots-1 {
				k--
			}
			return mix(uint64(k + 1))
		}
		s.hash = c.hash
		for i := range maxShardSlots {
			c.Set(i, ^i)
		}
		last := maxShardSlots - 1
		b := index(mix(s.hash(last)), len(s.head))
		if s.head[b] != maxShardSlots || s.entries[last].link != maxShardSlots-1 {
			t.Fatal(p.name, "broken chain")
		}
		for range 3 {
			for k := range maxShardSlots {
				if v, ok := c.GetIfPresent(k); !ok || v != ^k {
					t.Fatal(p.name, k)
				}
			}
		}
		c.Invalidate(last - 1)
		if v, ok := c.GetIfPresent(last); !ok || v != ^last {
			t.Fatal(p.name, "move")
		}
		c.Set(last+1, 42)
		c.Set(last+2, 43)
		if v, ok := c.GetIfPresent(last + 2); !ok || v != 43 || c.EstimatedSize() != maxShardSlots {
			t.Fatal(p.name, "eviction")
		}
	}
}
