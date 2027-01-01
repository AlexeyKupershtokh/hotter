package hotter

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCoarseClockExpiration(t *testing.T) {
	for _, p := range testPolicies {
		t.Run(p.name, func(t *testing.T) {
			// Hold the sample fixed while advancing real time for this shard.
			clock := NewCoarseClock(time.Hour)
			defer clock.Stop()
			c := Must(&Options[int, int]{MaximumSize: 4, Shards: 1, Policy: p.policy, TTL: time.Hour, Clock: clock})
			c.Set(1, 11)
			c.Set(2, 22)
			for range 16 {
				c.GetIfPresent(1)
			}
			e := c.shards[0].expiry
			deadline := e.written[0] + e.ttl
			advanceTTL(c, 2*time.Hour)
			atomic.StoreInt64(&clock.elapsed, int64(deadline-1))
			if v, ok := c.GetIfPresent(1); !ok || v != 11 {
				t.Fatal("expired before the sampled deadline")
			}
			atomic.StoreInt64(&clock.elapsed, int64(deadline))
			if _, ok := c.GetIfPresent(1); ok {
				t.Fatal("hit at the deadline")
			}
			if _, ok := c.GetEntryQuietly(1); ok {
				t.Fatal("quiet read at the deadline")
			}
			for k := range c.Keys() {
				if k == 1 {
					t.Fatal("iterated over an expired key")
				}
			}
			atomic.StoreInt64(&clock.elapsed, int64(e.written[1]+e.ttl))
			if v, err := c.Get(context.Background(), 1, LoaderFunc[int, int](func(context.Context, int) (int, error) {
				return 33, nil
			})); err != nil || v != 33 {
				t.Fatal(v, err)
			}
			if n := c.CleanUp(); n != 1 {
				t.Fatalf("removed %d entries, want 1", n)
			}
			// Loading stamped the real write time, even with a delayed sample.
			clock.Stop()
			if v, ok := c.GetIfPresent(1); !ok || v != 33 {
				t.Fatal("write inherited an old sample")
			}
		})
	}
}

func TestCoarseClockStop(t *testing.T) {
	clock := NewCoarseClock(time.Hour)
	defer clock.Stop()
	opts := &Options[int, int]{MaximumSize: 8, TTL: time.Hour, Clock: clock}
	a, b := Must(opts), Must(opts)
	for _, c := range []*Cache[int, int]{a, b} {
		c.Set(1, 1)
		advanceTTL(c, 2*time.Hour)
		if _, ok := c.GetIfPresent(1); !ok {
			t.Fatal("expected a delayed sample")
		}
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.GetIfPresent(1)
			clock.refresh(0)
			clock.Stop()
			clock.refresh(0)
			if _, ok := b.GetIfPresent(1); ok {
				t.Error("Stop left a stale clock")
			}
		}()
	}
	wg.Wait()
	if a.CleanUp() != 1 || b.CleanUp() != 1 {
		t.Fatal("precise checks did not resume")
	}
	var zero CoarseClock
	zero.Stop()
	for _, source := range []*CoarseClock{clock, &zero} {
		opts.Clock = source
		c := Must(opts)
		c.Set(2, 2)
		advanceTTL(c, 2*time.Hour)
		if _, ok := c.GetIfPresent(2); ok {
			t.Fatal("an inactive clock froze expiration")
		}
	}
	opts.TTL = 0
	if Must(opts).shards[0].expiry != nil {
		t.Fatal("TTL disabled but clock attached")
	}
}

func TestCoarseClockBusyShard(t *testing.T) {
	// Simulate a delayed timer without starting a goroutine.
	clock := &CoarseClock{origin: time.Now().Add(-2 * time.Hour), interval: time.Hour}
	c := Must(&Options[int, int]{MaximumSize: 8, TTL: time.Hour, Clock: clock})
	c.Set(1, 1)
	for range 4096 {
		if _, ok := c.GetIfPresent(1); !ok {
			t.Fatal("the clock expired a fresh write")
		}
	}
	if atomic.LoadInt64(&clock.elapsed) < int64(2*time.Hour) {
		t.Fatal("busy shard failed to advance a delayed clock")
	}
}

func TestTTLSharedDifferentWriteTimes(t *testing.T) {
	c := Must(&Options[int, int]{MaximumSize: 8, Shards: 1, TTL: time.Hour})
	c.Set(1, 11)
	c.Set(2, 22)
	advanceTTL(c, 40*time.Minute)
	c.Set(1, 111) // The oldest write is now in the second slot.
	for range 32 {
		c.GetIfPresent(1)
	}
	if !c.shards[0].ready.Load() {
		t.Fatal("shared phase did not start")
	}
	advanceTTL(c, 30*time.Minute)
	if _, ok := c.GetIfPresent(2); ok {
		t.Fatal("shared path missed the oldest deadline")
	}
	if v, ok := c.GetIfPresent(1); !ok || v != 111 {
		t.Fatal("the younger value expired early")
	}
}

func TestCoarseClockTicks(t *testing.T) {
	clock := NewCoarseClock(time.Millisecond)
	defer clock.Stop()
	c := Must(&Options[int, int]{MaximumSize: 8, TTL: time.Millisecond, Clock: clock})
	c.Set(1, 1)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := c.GetIfPresent(1); !ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("clock failed to advance")
		}
		time.Sleep(time.Millisecond)
	}
}
