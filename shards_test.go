package hotter

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"
	"unsafe"
)

func TestBucketsPerSlot(t *testing.T) {
	for _, p := range testPolicies {
		for _, ratio := range []uint8{0, 1, 3, 4, 255} {
			c := Must(&Options[int, int]{MaximumSize: 103, Shards: 4, Policy: p.policy, BucketsPerSlot: ratio})
			want := int(ratio)
			if ratio == 0 {
				want = 1
				if p.policy == Hotter {
					want = 3
				}
			}
			for j := range c.shards {
				s := &c.shards[j]
				if len(s.head) != want*len(s.entries) {
					t.Fatalf("%s ratio %d shard %d has %d heads for %d slots", p.name, ratio, j, len(s.head), len(s.entries))
				}
			}
		}
	}
}

func TestBucketCountPreservesHits(t *testing.T) {
	const size = 257
	makeCache := func(ratio uint8) *Cache[uint64, uint64] {
		c := Must(&Options[uint64, uint64]{MaximumSize: size, Shards: 1, BucketsPerSlot: ratio})
		c.hash = func(k uint64) uint64 { return mix(k + 1) }
		c.shards[0].hash = c.hash
		c.shards[0].rng = rand.New(rand.NewPCG(17, 27))
		return c
	}
	a, b := makeCache(3), makeCache(4)
	for k := range uint64(size) {
		a.Set(k, ^k)
		b.Set(k, ^k)
	}
	r := rand.New(rand.NewPCG(8, 37))
	for i := range 20000 {
		// Reach shared reads, then alternate reads and evictions.
		k := r.Uint64N(size)
		if i >= 4*size {
			k = r.Uint64N(2 * size)
		}
		x, hit := a.GetIfPresent(k)
		y, other := b.GetIfPresent(k)
		if hit != other || x != y || hit && x != ^k || i < 4*size && !hit {
			t.Fatalf("request %d, key %d: 3C (%d, %t), 4C (%d, %t)", i, k, x, hit, y, other)
		}
		if !hit {
			a.Set(k, ^k)
			b.Set(k, ^k)
		}
	}
}

func TestAutomaticSizing(t *testing.T) {
	for _, tc := range []struct{ capacity, want int }{
		{1, 1}, {1023, 1}, {1024, 1}, {2047, 1}, {2048, 2},
		{3071, 2}, {3072, 3}, {4096, 4}, {10_000, 9},
		{10_240, 10}, {11_264, 10}, {100_000, 28}, {1_000_000, 90},
	} {
		if got := defaultShards(tc.capacity); got != tc.want {
			t.Fatalf("defaultShards(%d) = %d, want %d", tc.capacity, got, tc.want)
		}
	}
	check := func(c int) {
		n := defaultShards(c)
		if n < 1 || n > c || (c-1)/n >= maxShardSlots ||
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
	for _, n := range []int{1, 2, 3, 4, 5, 7, 64, 1000, 2047, 2048, 3073, 65535, 65536, 100003} {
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
		if total != n || c.Shards() != defaultShards(n) {
			t.Fatal(n, total, c.Shards())
		}
	}
	if unsafe.Sizeof(slot[uint64]{}) != 16 {
		t.Fatal("unexpected slot size")
	}
}

func TestDefaultShardCapacityAndTTL(t *testing.T) {
	for _, p := range testPolicies {
		for _, size := range []int{4, 7, 1024, 2048, 3073, 65536} {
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
