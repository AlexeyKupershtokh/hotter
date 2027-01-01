package hotter

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
)

func ExampleCache() {
	c := Must(&Options[string, int]{MaximumSize: 1024})
	c.Set("a", 10)
	c.ComputeIfPresent("a", func(n int) (int, ComputeOp) { return n + 1, WriteOp })
	fmt.Println(c.GetIfPresent("a"))
	// Output: 11 true
}
func TestOptions(t *testing.T) {
	for _, o := range []*Options[int, int]{nil, {}, {MaximumSize: -1}, {MaximumSize: 3, Shards: 4}, {MaximumSize: 10, Shards: -1}, {MaximumSize: 1 << 16, Shards: 1}} {
		if _, e := New(o); e == nil {
			t.Fatal(o)
		}
	}
	c := Must(&Options[int, int]{MaximumSize: 100003})
	total := 0
	for i := range c.shards {
		total += len(c.shards[i].entries)
	}
	if total != 100003 || c.Shards() != 28 || c.GetMaximum() != 100003 {
		t.Fatal(total)
	}
}
func TestSemantics(t *testing.T) {
	c := Must(&Options[string, string]{MaximumSize: 2, Shards: 1})
	if v, ok := c.Set("foo", "1"); !ok || v != "1" {
		t.Fatal(v, ok)
	}
	if v, ok := c.Set("foo", "2"); ok || v != "1" {
		t.Fatal(v, ok)
	}
	if v, ok := c.SetIfAbsent("foo", "3"); ok || v != "2" {
		t.Fatal(v, ok)
	}
	n := c.shards[0].now
	if e, ok := c.GetEntryQuietly("foo"); !ok || e.Key != "foo" || e.Value != "2" || c.shards[0].now != n {
		t.Fatal(e)
	}
	if e, ok := c.GetEntry("foo"); !ok || e.Value != "2" || c.shards[0].now != n+1 {
		t.Fatal(e)
	}
	if _, ok := c.ComputeIfAbsent("b", func() (string, bool) { return "x", true }); ok {
		t.Fatal()
	}
	if v, ok := c.ComputeIfAbsent("b", func() (string, bool) { return "x", false }); !ok || v != "x" {
		t.Fatal()
	}
	if v, ok := c.ComputeIfPresent("b", func(v string) (string, ComputeOp) { return v + "y", WriteOp }); !ok || v != "xy" {
		t.Fatal()
	}
	if v, ok := c.ComputeIfPresent("b", func(v string) (string, ComputeOp) { return "", CancelOp }); !ok || v != "xy" {
		t.Fatal()
	}
	if _, ok := c.ComputeIfPresent("b", func(v string) (string, ComputeOp) { return "", InvalidateOp }); ok {
		t.Fatal()
	}
	if !slices.Equal(slices.Collect(c.Keys()), []string{"foo"}) || !slices.Equal(slices.Collect(c.Values()), []string{"2"}) {
		t.Fatal()
	}
	for k := range c.All() {
		if v, ok := c.Invalidate(k); !ok || v != "2" {
			t.Fatal(v)
		}
	}
	if c.EstimatedSize() != 0 {
		t.Fatal()
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected panic")
			}
		}()
		c.Compute("foo", func(string, bool) (string, ComputeOp) { panic(1) })
	}()
	c.Set("after", "panic")
}
func TestRandomReference(t *testing.T) {
	r := rand.New(rand.NewPCG(123, 1))
	for _, cap := range []int{1, 2, 3, 7, 128, 201, 1001} {
		c := Must(&Options[int, int]{MaximumSize: cap, Shards: 1})
		s := &c.shards[0]
		ref := map[int]int{}
		for i := 0; i < 20000; i++ {
			k := r.IntN(cap * 3)
			prev, has := ref[k]
			switch r.IntN(10) {
			case 0, 1:
				if v, ok := c.Invalidate(k); v != prev || ok != has {
					t.Fatalf("invalidate %v", k)
				}
				delete(ref, k)
			case 2, 3, 4:
				if v, ok := c.GetIfPresent(k); ok != has || v != prev {
					t.Fatal("get", k)
				}
			default:
				if v, insert := c.Set(k, i); insert == has || (has && v != prev) || (!has && v != i) {
					t.Fatal(v)
				}
				ref[k] = i
				if len(ref) > cap {
					// Identify the sole victim via the new dense array, independent of chains.
					seen := map[int]bool{}
					for _, e := range s.entries {
						seen[e.key] = true
					}
					if !seen[k] || len(seen) != cap {
						t.Fatal("duplicate or lost candidate")
					}
					for key := range ref {
						if !seen[key] {
							delete(ref, key)
						}
					}
				}
			}
			if i%89 != 0 {
				continue
			}
			if len(ref) != c.EstimatedSize() || s.n > cap {
				t.Fatal("capacity")
			}
			for k, v := range ref {
				if e, ok := c.GetEntryQuietly(k); !ok || e.Key != k || e.Value != v {
					t.Fatal(k, v, e)
				}
			}
			count := 0
			for b, j := range s.head {
				for j != 0 {
					e := s.entries[j-1]
					count++
					if count > s.n || int(j) > s.n || e.count() == 0 || index(mix(s.hash(e.key)), len(s.head)) != b {
						t.Fatal("bad link")
					}
					j = e.link
				}
			}
			if count != s.n {
				t.Fatal(count, s.n)
			}
		}
	}
}
func TestContendedCompute(t *testing.T) {
	c := Must(&Options[string, int]{MaximumSize: 111, Shards: 8})
	var wg sync.WaitGroup
	var added atomic.Int64
	for range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, fresh := c.SetIfAbsent("count", 0); fresh {
				added.Add(1)
			}
			for range 2000 {
				c.Compute("count", func(v int, _ bool) (int, ComputeOp) { return v + 1, WriteOp })
			}
		}()
	}
	wg.Wait()
	if v, _ := c.GetIfPresent("count"); v != 48000 || added.Load() != 1 {
		t.Fatal(v, added.Load())
	}
}

var testPolicies = []struct {
	policy Policy
	name   string
}{
	{LitePlus, "Lite+"},
	{WaitRankV2, "WaitRank2"},
	{Adaptive, "Adaptive"},
	{Smooth, "Smooth"},
	{Hotter, "Hotter"},
}

func TestConcurrentMutation(t *testing.T) {
	for _, tt := range testPolicies {
		t.Run(tt.name, func(t *testing.T) { checkConcurrentMutation(t, tt.policy) })
	}
}

func checkConcurrentMutation(t *testing.T, kind Policy) {
	c := Must(&Options[int, uint64]{MaximumSize: 809, Shards: 11, Policy: kind})
	var wg sync.WaitGroup
	for id := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := rand.New(rand.NewPCG(uint64(id), 3))
			for n := range 15000 {
				k := r.IntN(2000)
				value := ^uint64(k)
				switch r.IntN(6) {
				case 0:
					c.Set(k, value)
				case 1:
					c.Invalidate(k)
				case 2:
					c.SetIfAbsent(k, value)
				case 3:
					if v, ok := c.GetIfPresent(k); ok && v != value {
						t.Error("wrong value")
						return
					}
				case 4:
					c.ComputeIfAbsent(k, func() (uint64, bool) { return value, false })
				case 5:
					if e, ok := c.GetEntryQuietly(k); ok && e.Value != value {
						t.Error("wrong quiet value")
						return
					}
				}
				if id == 0 && n%1000 == 0 {
					c.InvalidateAll()
				}
				if n%1024 == 0 {
					if c.EstimatedSize() > 809 {
						t.Error("size")
					}
					for key, val := range c.All() {
						if val != ^uint64(key) {
							t.Error(key, val)
						}
					}
				}
			}
		}()
	}
	wg.Wait()
	c.InvalidateAll()
	if c.EstimatedSize() != 0 {
		t.Fatal("clear")
	}
}
func TestLoad(t *testing.T) {
	for op := range 4 {
		c := Must(&Options[string, int]{MaximumSize: 4, Shards: 1})
		started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		loader := LoaderFunc[string, int](func(context.Context, string) (int, error) { close(started); <-release; return 1, nil })
		go func() {
			defer close(done)
			if v, e := c.Get(context.Background(), "a", loader); v != 1 || e != nil {
				t.Error(v, e)
			}
		}()
		<-started
		// Other operations on the same shard must proceed during a load.
		c.Set("b", 3)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, e := c.Get(ctx, "a", loader); !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
		switch op {
		case 1:
			c.Set("a", 2)
		case 2:
			c.Invalidate("a")
		case 3:
			c.InvalidateAll()
		}
		close(release)
		<-done
		if v, ok := c.GetIfPresent("a"); ok != (op < 2) || ok && v != op+1 {
			t.Fatal(op, v, ok)
		}
	}
}
func TestSingleLoadAndError(t *testing.T) {
	c := Must(&Options[int, int]{MaximumSize: 20})
	var calls atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := c.Get(context.Background(), 1, LoaderFunc[int, int](func(ctx context.Context, k int) (int, error) { calls.Add(1); <-start; return 123, nil }))
			if v != 123 || e != nil {
				t.Error(v, e)
			}
		}()
	}
	close(start)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal("load count", calls.Load())
	}
	err := errors.New("fail")
	if _, e := c.Get(context.Background(), 2, LoaderFunc[int, int](func(context.Context, int) (int, error) { return 9, err })); e != err {
		t.Fatal(e)
	}
	if _, ok := c.GetIfPresent(2); ok {
		t.Fatal("cached error")
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected panic")
			}
		}()
		c.Get(context.Background(), 2, LoaderFunc[int, int](func(context.Context, int) (int, error) { panic(1) }))
	}()
	if v, e := c.Get(context.Background(), 2, LoaderFunc[int, int](func(context.Context, int) (int, error) { return 4, nil })); v != 4 || e != nil {
		t.Fatal(v, e)
	}
}
func TestWrapAndAllocations(t *testing.T) {
	c := Must(&Options[uint64, uint64]{MaximumSize: 123, Shards: 1})
	s := &c.shards[0]
	c.Set(7, 7)
	s.now = (1 << 31) - 1
	c.Set(8, 8)
	s.now = (1 << 32) - 1
	c.Set(9, 9)
	if s.entries[0].last != halfCycle+1 {
		t.Fatal("time wrap")
	}
	var i uint64
	if v := testing.AllocsPerRun(20000, func() {
		i++
		if _, ok := c.GetIfPresent(i); !ok {
			c.Set(i, i)
		}
	}); v != 0 {
		t.Fatal(v)
	}
}
