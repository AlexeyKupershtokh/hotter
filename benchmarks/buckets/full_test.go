// Package buckets benchmarks Hotter through its public API at full occupancy.
package buckets

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/AlexeyKupershtokh/hotter"
)

func BenchmarkFullCache(b *testing.B) {
	for _, capacity := range []int{1_000, 10_000, 100_000, 1_000_000} {
		for _, work := range []string{"hit", "miss", "mixed"} {
			for _, ratio := range []uint8{3, 4} {
				b.Run(fmt.Sprintf("%d/%s/%dC", capacity, work, ratio), func(b *testing.B) {
					fullCache(b, capacity, work, ratio)
				})
			}
		}
	}
}

func fullCache(b *testing.B, capacity int, work string, ratio uint8) {
	c := hotter.Must(&hotter.Options[uint64, uint64]{MaximumSize: capacity, BucketsPerSlot: ratio})
	for k := range uint64(2 * capacity) {
		c.Set(k, ^k)
	}
	resident := make([]uint64, 0, capacity)
	for k := range c.Keys() {
		resident = append(resident, k)
	}
	if len(resident) != capacity {
		b.Fatal("incomplete fill")
	}
	// Enter shared reads and consume the first two samples for every key.
	for range 4 {
		for _, k := range resident {
			if v, ok := c.GetIfPresent(k); !ok || v != ^k {
				b.Fatal("missing resident")
			}
		}
	}
	r := rand.New(rand.NewPCG(31, 901))
	keys := make([]uint64, 1<<20)
	for i := range keys {
		switch work {
		case "hit":
			keys[i] = resident[r.IntN(capacity)]
		case "miss":
			keys[i] = 1<<63 | r.Uint64()
		case "mixed":
			keys[i] = r.Uint64N(uint64(2 * capacity))
		}
	}
	insert := work == "mixed"
	var workers, hits atomic.Uint64
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		// Stagger reads so workers do not start with the same key.
		i := (workers.Add(1) - 1) * uint64(len(keys)) / uint64(runtime.GOMAXPROCS(0))
		var local uint64
		for pb.Next() {
			k := keys[i&uint64(len(keys)-1)]
			i++
			if _, ok := c.GetIfPresent(k); ok {
				local++
			} else if insert {
				c.Set(k, ^k)
			}
		}
		hits.Add(local)
	})
	b.StopTimer()
	n := hits.Load()
	if c.EstimatedSize() != capacity || work == "hit" && n != uint64(b.N) || work == "miss" && n != 0 {
		b.Fatal("unexpected occupancy or hit count")
	}
	b.ReportMetric(100*float64(n)/float64(b.N), "%hits")
}
