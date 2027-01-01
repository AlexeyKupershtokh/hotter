package hotter

import (
	"context"
	"math"
	"slices"
	"sync"
	"testing"
	"time"
)

// Advance the origin only while no goroutine is using the cache. Real
// elapsed time is negligible relative to the hour-long TTLs in these tests.
func advanceTTL[K comparable, V any](c *Cache[K, V], d time.Duration) {
	for i := range c.shards {
		e := c.shards[i].expiry
		e.origin = e.origin.Add(-d)
	}
}

func TestTTLConfiguration(t *testing.T) {
	e := expiry{ttl: time.Second, written: []time.Duration{time.Second}}
	if e.expiredAt(0, 2*time.Second-1) || !e.expiredAt(0, 2*time.Second) {
		t.Fatal("expiry boundary")
	}
	if _, err := New(&Options[int, int]{MaximumSize: 1, TTL: -1}); err == nil {
		t.Fatal("negative TTL allowed")
	}
	for _, p := range testPolicies {
		c := Must(&Options[int, int]{MaximumSize: 8, Policy: p.policy})
		if c.shards[0].expiry != nil || c.CleanUp() != 0 {
			t.Fatal("unexpected TTL state", p.name)
		}
	}
	c := Must(&Options[int, int]{MaximumSize: 1, TTL: time.Duration(math.MaxInt64)})
	advanceTTL(c, time.Hour)
	c.Set(1, 2)
	if v, ok := c.GetIfPresent(1); !ok || v != 2 {
		t.Fatal("TTL overflow")
	}
}

func TestTTLAfterWrite(t *testing.T) {
	for _, p := range testPolicies {
		t.Run(p.name, func(t *testing.T) {
			c := Must(&Options[int, int]{MaximumSize: 16, Shards: 1, Policy: p.policy, TTL: time.Hour})
			for i := range 6 {
				c.Set(i, i)
			}
			advanceTTL(c, 40*time.Minute)
			if v, ok := c.Set(1, 10); v != 1 || ok {
				t.Fatal(v, ok)
			}
			c.ComputeIfPresent(2, func(int) (int, ComputeOp) { return 20, WriteOp })
			if v, ok := c.SetIfAbsent(3, 30); v != 3 || ok {
				t.Fatal(v, ok)
			}
			c.Compute(4, func(int, bool) (int, ComputeOp) { return 40, CancelOp })
			if _, ok := c.GetEntry(5); !ok {
				t.Fatal("early expiry")
			}
			if _, err := c.Get(context.Background(), 3, nil); err != nil {
				t.Fatal(err)
			}
			advanceTTL(c, 30*time.Minute)
			if _, ok := c.GetEntryQuietly(3); ok {
				t.Fatal("SetIfAbsent extended TTL")
			}
			if _, ok := c.GetEntry(4); ok {
				t.Fatal("CancelOp extended TTL")
			}
			if _, ok := c.GetIfPresent(5); ok {
				t.Fatal("read extended TTL")
			}
			if got := slices.Sorted(c.Keys()); !slices.Equal(got, []int{1, 2}) {
				t.Fatal(got)
			}
			if got := slices.Sorted(c.Values()); !slices.Equal(got, []int{10, 20}) {
				t.Fatal(got)
			}
			if v, ok := c.Invalidate(0); ok || v != 0 {
				t.Fatal("invalidated an expired key", v, ok)
			}
			if v, ok := c.SetIfAbsent(3, 33); v != 33 || !ok {
				t.Fatal(v, ok)
			}
			if v, ok := c.Set(4, 44); v != 44 || !ok {
				t.Fatal(v, ok)
			}
			c.ComputeIfPresent(5, func(int) (int, ComputeOp) { t.Fatal("called on expired key"); return 0, CancelOp })
			if v, ok := c.ComputeIfAbsent(5, func() (int, bool) { return 55, false }); v != 55 || !ok {
				t.Fatal(v, ok)
			}
			advanceTTL(c, 40*time.Minute)
			if n := c.CleanUp(); n != 2 || c.EstimatedSize() != 3 {
				t.Fatal(n, c.EstimatedSize())
			}
			for k := 3; k <= 5; k++ {
				if v, ok := c.GetIfPresent(k); !ok || v != 11*k {
					t.Fatal(k, v, ok)
				}
			}
			c.InvalidateAll()
			c.Set(7, 7)
			if n := c.CleanUp(); n != 0 || c.EstimatedSize() != 1 {
				t.Fatal("reused stale timestamp")
			}
		})
	}
}

func TestTTLSharedMissAndLoad(t *testing.T) {
	c := Must(&Options[int, int]{MaximumSize: 8, Shards: 1, TTL: time.Hour})
	c.Set(3, 30)
	for range 16 {
		c.GetIfPresent(3)
	}
	s := &c.shards[0]
	if !s.ready.Load() {
		t.Fatal("expected concurrent reads")
	}
	before, hits := s.now, s.readHits[0]
	advanceTTL(c, 2*time.Hour)
	for range 32 {
		if _, ok := c.GetIfPresent(3); ok {
			t.Fatal("stale hit")
		}
	}
	if s.now != before || s.readHits[0] != hits {
		t.Fatal("learned from a miss")
	}
	loader := LoaderFunc[int, int](func(context.Context, int) (int, error) {
		// The cache must start the new lifetime after loading.
		advanceTTL(c, 2*time.Hour)
		return 31, nil
	})
	if v, err := c.Get(context.Background(), 3, loader); v != 31 || err != nil {
		t.Fatal(v, err)
	}
	if v, ok := c.GetIfPresent(3); !ok || v != 31 || c.EstimatedSize() != 1 {
		t.Fatal(v, ok)
	}
	advanceTTL(c, time.Hour)
	if _, ok := c.GetIfPresent(3); ok {
		t.Fatal("loaded value did not expire")
	}
}

func TestTTLEvictionAndCompaction(t *testing.T) {
	for _, p := range testPolicies {
		for _, size := range []int{1, 2, 8, 1024} {
			c := Must(&Options[int, int]{MaximumSize: size, Shards: 1, Policy: p.policy, TTL: time.Hour})
			for k := range size {
				c.Set(k, k)
			}
			advanceTTL(c, time.Hour)
			for k := range size {
				c.Set(k+size, k)
			}
			if n := c.CleanUp(); n != 0 || c.EstimatedSize() != size {
				t.Fatal(p.name, size, n)
			}
			for k := range size {
				if v, ok := c.GetIfPresent(k + size); !ok || v != k {
					t.Fatal(p.name, size, k, v, ok)
				}
			}
		}
	}
	c := Must(&Options[int, int]{MaximumSize: 3, Shards: 1, TTL: time.Hour})
	c.Set(0, 0)
	c.Set(1, 1)
	advanceTTL(c, 30*time.Minute)
	c.Set(2, 2)
	c.Invalidate(0) // The last, younger entry moves to the first slot.
	advanceTTL(c, 40*time.Minute)
	if n := c.CleanUp(); n != 1 {
		t.Fatal(n)
	}
	if v, ok := c.GetIfPresent(2); !ok || v != 2 {
		t.Fatal("compaction lost timestamp")
	}
}

func TestTTLCleanUpReleasesValues(t *testing.T) {
	c := Must(&Options[int, *int]{MaximumSize: 100, Shards: 4, TTL: time.Hour})
	for k := range 100 {
		c.Set(k, &k)
	}
	before := c.EstimatedSize()
	advanceTTL(c, time.Hour)
	for range c.All() {
		t.Fatal("iteration included an expired value")
	}
	if c.EstimatedSize() != before || c.CleanUp() != before || c.CleanUp() != 0 {
		t.Fatal("incorrect number of expired slots")
	}
	for i := range c.shards {
		for _, v := range c.shards[i].values {
			if v != nil {
				t.Fatal("inactive slot retained a pointer")
			}
		}
	}
}

func TestConcurrentTTLAndCollisions(t *testing.T) {
	for _, ttl := range []time.Duration{0, time.Millisecond} {
		c := Must(&Options[int, int]{MaximumSize: 64, Shards: 1, TTL: ttl})
		c.hash = func(int) uint64 { return 0 }
		c.shards[0].hash = c.hash
		for i := range 64 {
			c.Set(i, ^i)
		}
		for range 128 {
			c.GetIfPresent(0)
		}
		var wg sync.WaitGroup
		for id := range 6 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for n := range 3000 {
					k := (n + id) % 64
					if v, ok := c.GetIfPresent(k); ok && v != ^k {
						t.Errorf("wrong value at %d", k)
						return
					}
					if id == 0 && n%64 == 0 {
						c.CleanUp()
						c.Set(k, ^k)
					}
				}
			}()
		}
		wg.Wait()
	}
}
