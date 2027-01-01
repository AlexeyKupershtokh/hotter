package hotter

import (
	"context"
	"runtime"
	"sync"
	"testing"
)

func TestSharedPath(t *testing.T) {
	c := Must(&Options[int, int]{MaximumSize: 32, Shards: 1})
	c.hash = func(k int) uint64 { return uint64(k % 2) }
	s := &c.shards[0]
	s.hash = c.hash
	for r := range 100 {
		for k := range 55 {
			c.Set(k, k)
		}
		for k := range 11 {
			c.Invalidate(k)
		}
		c.Set(99, 99)
		for range 70 {
			c.GetIfPresent(99)
		}
		if !s.ready.Load() {
			t.Fatal("inactive")
		}
		for i := 0; i < s.n; i++ {
			k := s.entries[i].key
			if got := s.find(k, mix(s.hash(k))); got != i {
				t.Fatalf("chain for key %d led to slot %d, want %d", k, got, i)
			}
			if v, ok := c.GetIfPresent(k); !ok || v != k {
				t.Fatal(k, v, ok)
			}
		}
		switch r % 5 {
		case 0:
			c.InvalidateAll()
		case 1:
			c.Invalidate(99)
		case 2:
			c.ComputeIfPresent(99, func(v int) (int, ComputeOp) { return 77, WriteOp })
		case 3:
			c.Set(99, 77)
		case 4:
			_, _ = c.Get(context.Background(), 1000+r, LoaderFunc[int, int](func(_ context.Context, k int) (int, error) { return k, nil }))
			continue
		}
		if v, ok := c.GetIfPresent(99); (r%5 < 2 && ok) || (r%5 >= 2 && (!ok || v != 77)) {
			t.Fatal(v, ok)
		}
	}
}
func TestSharedRace(t *testing.T) {
	c := Must(&Options[int, int]{MaximumSize: 64, Shards: 1})
	var wg sync.WaitGroup
	done := make(chan struct{})
	for n := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := n; ; i++ {
				select {
				case <-done:
					return
				default:
				}
				k := i % 80
				if v, ok := c.GetIfPresent(k); ok && v != k && v != ^k {
					t.Error(k, v)
					return
				}
			}
		}()
	}
	for r := range 100 {
		for k := range 65 {
			c.Set(k, k)
		}
		for range 300 {
			c.GetIfPresent(64)
		}
		runtime.Gosched()
		c.Set(64, ^64)
		c.ComputeIfPresent(63, func(v int) (int, ComputeOp) { return ^63, WriteOp })
		c.Invalidate(64)
		if r%7 == 0 {
			c.InvalidateAll()
		}
	}
	close(done)
	wg.Wait()
}

func TestDefaultReadSampling(t *testing.T) {
	const capacity = 8
	for _, opt := range []Options[int, int]{{MaximumSize: capacity, Shards: 1}, {MaximumSize: capacity, Shards: 1, Policy: Hotter}} {
		c := Must(&opt)
		s := &c.shards[0]
		if len(s.head) != 3*capacity || s.split == nil {
			t.Fatal("wrong default policy")
		}
		c.Set(10, 100)
		c.Set(20, 200)
		for i := range 2 * capacity {
			if s.ready.Load() {
				t.Fatalf("early transition at %d", i)
			}
			if _, ok := c.GetIfPresent(10); !ok {
				t.Fatal("missing")
			}
			c.GetIfPresent(-1)
			c.GetEntryQuietly(20)
		}
		if !s.ready.Load() || s.now != 2+2*capacity {
			t.Fatal("expected shared reads")
		}
		start := s.now
		for n := 1; n <= 34; n++ {
			for _, k := range []int{10, 20} {
				if v, ok := c.GetIfPresent(k); !ok || v != k*10 {
					t.Fatal(k, v, ok)
				}
			}
			want := start + 2*uint64(min(n, 2)+max(0, n-2)/16)
			if s.now != want {
				t.Fatalf("read %d: clock %d, want %d", n, s.now, want)
			}
		}
		c.Set(10, 101)
		if s.ready.Load() || s.readRun != 0 {
			t.Fatal("replacement left shared path open")
		}
		for range 2 * capacity {
			c.GetIfPresent(10)
		}
		if !s.ready.Load() {
			t.Fatal("second shared phase missing")
		}
		start = s.now
		for range 3 {
			if v, ok := c.GetIfPresent(10); !ok || v != 101 {
				t.Fatal("stale value")
			}
		}
		if s.now != start+2 {
			t.Fatal("stale read counts")
		}
		c.InvalidateAll()
		if s.ready.Load() || s.now != 0 || s.readRun != 0 {
			t.Fatal("stale phase")
		}
	}
}

func TestSamplesFollowResident(t *testing.T) {
	c := Must(&Options[int, int]{MaximumSize: 4, Shards: 1})
	s := &c.shards[0]
	c.Set(1, 1)
	c.Set(2, 2)
	for range 8 {
		c.Set(2, 2)
	}
	start := s.now
	for range 7 {
		c.Set(2, 2)
	}
	if s.now != start || s.entries[1].pending() != 7 {
		t.Fatal("expected seven pending hits")
	}
	c.Set(2, 2)
	if s.now != start+1 || s.entries[1].pending() != 0 {
		t.Fatal("eighth hit was not recorded")
	}
	for range 3 {
		c.Set(2, 2)
	}
	c.Invalidate(1)
	if s.entries[0].key != 2 || s.entries[0].pending() != 3 {
		t.Fatal("compaction lost pending count")
	}
	c.Set(3, 3)
	if s.entries[1].pending() != 0 {
		t.Fatal("slot inherited pending count")
	}
	for range 8 {
		c.GetIfPresent(2)
	}
	if !s.ready.Load() {
		t.Fatal("missing shared phase")
	}
	if v, err := c.Get(context.Background(), 4, LoaderFunc[int, int](func(context.Context, int) (int, error) { return 40, nil })); err != nil || v != 40 || s.ready.Load() {
		t.Fatal("loader failed to exit shared phase", v, err)
	}
}
