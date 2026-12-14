package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	liteplus "github.com/AlexeyKupershtokh/hotter"
	"github.com/maypok86/otter/v2"
	"github.com/maypok86/otter/v2/benchmarks/simulator/lab/internal/benchclock"
)

type sharedCache interface {
	GetIfPresent(uint64) (uint64, bool)
	Set(uint64, uint64) (uint64, bool)
	EstimatedSize() int
}

func makeShared(policy string, c int, n int) (sharedCache, int) {
	switch policy {
	case "Lite+", "WaitRank2", "Adaptive", "Smooth":
		kind := liteplus.LitePlus
		if policy == "Smooth" {
			kind = liteplus.Smooth
		}
		if policy == "Adaptive" {
			kind = liteplus.Adaptive
		}
		if policy == "WaitRank2" {
			kind = liteplus.WaitRankV2
		}
		cache := liteplus.Must(&liteplus.Options[uint64, uint64]{MaximumSize: c, Shards: n, Policy: kind})
		return cache, cache.Shards()
	case "Otter":
		cache := otter.Must(&otter.Options[uint64, uint64]{MaximumSize: c, InitialCapacity: c})
		return cache, 0
	}
	panic(policy)
}
func settle(cache sharedCache) {
	if o, ok := cache.(*otter.Cache[uint64, uint64]); ok {
		o.CleanUp()
	}
}
func shutdown(cache sharedCache) {
	if o, ok := cache.(*otter.Cache[uint64, uint64]); ok {
		o.StopAllGoroutines()
	}
}

// Exercise the same public operations on both implementations. Check the
// returned payload, including presence of nonzero values for the zero key.
func visit(cache sharedCache, k uint64) bool {
	if value, ok := cache.GetIfPresent(k); ok {
		if value != ^k {
			panic("wrong hit payload")
		}
		return true
	}
	if value, _ := cache.Set(k, ^k); value != ^k {
		panic("wrong Set payload")
	}
	return false
}

func sharedInput(t string) (warm, keys []uint64, c int) {
	switch t {
	case "same":
		return []uint64{0}, make([]uint64, 1000000), 100000
	case "hits":
		// Leave slack to fit every key in a sharded cache even with random placement.
		const hot = 75000
		r := rand.New(rand.NewPCG(4, 2026))
		x := make([]uint64, hot+1000000)
		for i := range hot {
			x[i] = uint64(i)
		}
		for i := hot; i < len(x); i++ {
			x[i] = r.Uint64N(hot)
		}
		return x[:hot], x[hot:], 100000
	default:
		return speedInput(t)
	}
}

type timing struct {
	latencies                             []int64
	elapsed, drain                        int64
	hits, samples                         int
	quantiles                             [4]int64
	startSize, rawSize, finalSize, shards int
}

func ranks(x []int64) [4]int64 {
	if len(x) == 0 {
		return [4]int64{}
	}
	slices.Sort(x)
	var a [4]int64
	for i, p := range []int{500, 950, 990, 999} {
		a[i] = x[(len(x)*p+999)/1000-1]
	}
	return a
}

// 128-request chunks preserve local order while allowing concurrent workers
// to progress without a per-request dispatcher. Each region of 16 requests
// has one pseudo-random latency probe, chosen before measurement.
func parallelPass(p string, workers, capacity int, warm, keys []uint64, probes []byte, nShards int) timing {
	cache, shards := makeShared(p, capacity, nShards)
	defer shutdown(cache)
	for _, k := range warm {
		visit(cache, k)
	}
	settle(cache)
	out := timing{startSize: cache.EstimatedSize(), shards: shards}
	var cursor atomic.Int64
	var ready, done sync.WaitGroup
	ready.Add(workers)
	done.Add(workers)
	start := make(chan struct{})
	totals := make([]int, workers)
	var latency []int64
	if probes != nil {
		latency = make([]int64, len(probes))
	}
	const batch = 128
	for w := range workers {
		go func() {
			n := 0
			ready.Done()
			<-start
			for {
				i := int(cursor.Add(batch)) - batch
				if i >= len(keys) {
					break
				}
				end := min(len(keys), i+batch)
				if probes == nil {
					for _, k := range keys[i:end] {
						if visit(cache, k) {
							n++
						}
					}
				} else {
					for j := i; j < end; j += 16 {
						lo := j / 16
						idx := j + int(probes[lo])
						for _, k := range keys[j:idx] {
							if visit(cache, k) {
								n++
							}
						}
						k := keys[idx]
						stamp := benchclock.Read()
						hit := visit(cache, k)
						latency[lo] = benchclock.Since(stamp)
						if hit {
							n++
						}
						for _, k := range keys[idx+1 : min(j+16, end)] {
							if visit(cache, k) {
								n++
							}
						}
					}
				}
			}
			totals[w] = n
			done.Done()
		}()
	}
	ready.Wait()
	runtime.GC()
	begin := benchclock.Read()
	close(start)
	done.Wait()
	out.elapsed = benchclock.Since(begin)
	out.rawSize = cache.EstimatedSize()
	drain := benchclock.Read()
	settle(cache)
	out.drain = benchclock.Since(drain)
	out.finalSize = cache.EstimatedSize()
	for _, n := range totals {
		out.hits += n
	}
	out.samples = len(latency)
	out.latencies = latency
	out.quantiles = ranks(latency)
	runtime.KeepAlive(cache)
	return out
}

func TestScaling(t *testing.T) {
	if os.Getenv("WR_SCALING") != "1" {
		t.Skip("run in a separate process")
	}
	before := runtime.GOMAXPROCS(0)
	defer runtime.GOMAXPROCS(before)
	prev := debug.SetGCPercent(100)
	defer debug.SetGCPercent(prev)
	out := studyFile("scaling")
	defer out.Close()
	fmt.Fprintln(out, "trace,policy,workers,rep,pass,capacity,shards,warmup,requests,hits,elapsed_ns,samples,p50_ns,p95_ns,p99_ns,p999_ns,size_start,size_end,size_drained,drain_ns")
	fmt.Println(runtime.Version(), runtime.GOOS, runtime.GOARCH, "logical CPUs", runtime.NumCPU())
	fmt.Println(benchclock.Calibrate())
	empty := make([]int64, 100000)
	for i := range empty {
		empty[i] = benchclock.Since(benchclock.Read())
	}
	fmt.Println("empty measurements (p50/p95/p99/p999 ns)", ranks(empty))
	type key struct {
		p            string
		workers, rep int
	}
	pools := make(map[key]map[int64]int)
	var order []key
	for _, name := range []string{"hits", "misses", "same", "p3", "s3", "p8", "ds1", "twitter"} {
		runtime.GOMAXPROCS(4)
		warm, keys, c := sharedInput(name)
		fmt.Println("begin", name, len(warm), len(keys), c)
		counts := []int{1, 2, 4, 8, 12}
		for rep := 1; rep <= intParam("RUNS", 5); rep++ {
			r := rand.New(rand.NewPCG(998, uint64(rep)))
			probes := make([]byte, (len(keys)+15)/16)
			for i := range probes {
				probes[i] = byte(r.IntN(min(16, len(keys)-16*i)))
			}
			for step := range counts {
				workers := counts[(step+rep-1)%len(counts)]
				runtime.GOMAXPROCS(workers)
				names := rotatedPolicies(rep + step)
				for _, mode := range []string{"rate", "latency"} {
					var ticks []byte
					if mode == "latency" {
						ticks = probes
						slices.Reverse(names)
					}
					for _, p := range names {
						m := parallelPass(p, workers, c, warm, keys, ticks, 0)
						if (name == "hits" || name == "same") && m.hits != len(keys) || name == "misses" && m.hits != 0 {
							t.Fatal(name, p, workers, m.hits)
						}
						if p != "Otter" && m.rawSize > c {
							t.Fatal("over capacity")
						}
						q := m.quantiles
						if ticks != nil {
							if q[0] <= 0 {
								t.Fatal("insufficient timer resolution")
							}
							if name != "hits" && name != "same" && name != "misses" {
								k := key{p, workers, rep}
								h := pools[k]
								if h == nil {
									h = make(map[int64]int)
									pools[k] = h
									order = append(order, k)
								}
								for _, v := range m.latencies {
									h[v]++
								}
							}
						}
						_, err := fmt.Fprintf(out, "%s,%s,%d,%d,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d\n",
							name, p, workers, rep, mode, c, m.shards, len(warm), len(keys), m.hits, m.elapsed, m.samples, q[0], q[1], q[2], q[3], m.startSize, m.rawSize, m.finalSize, m.drain)
						if err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			fmt.Println(name, "rep", rep, "complete")
		}
	}
	combo := studyFile("pooled")
	defer combo.Close()
	fmt.Fprintln(combo, "policy,workers,rep,samples,p50_ns,p95_ns,p99_ns,p999_ns")
	for _, k := range order {
		x := make([]int64, 0, 281250)
		for v, count := range pools[k] {
			for range count {
				x = append(x, v)
			}
		}
		q := ranks(x)
		if _, err := fmt.Fprintf(combo, "%s,%d,%d,%d,%d,%d,%d,%d\n", k.p, k.workers, k.rep, len(x), q[0], q[1], q[2], q[3]); err != nil {
			t.Fatal(err)
		}
	}
}

func rotatedPolicies(start int) []string {
	names := []string{"Lite+", "WaitRank2", "Otter"}
	if os.Getenv("WR_COMPARE") == "adaptive" {
		names[1] = "Adaptive"
	} else if os.Getenv("WR_COMPARE") == "smooth" {
		names = []string{"Lite+", "Adaptive", "Smooth", "Otter"}
	}
	i := start % len(names)
	return append(names[i:], names[:i]...)
}

func TestSharedMemory(t *testing.T) {
	if os.Getenv("WR_SHARED_MEMORY") != "1" {
		t.Skip("separate retained-heap test")
	}
	out := studyFile("heap")
	defer out.Close()
	fmt.Fprintln(out, "policy,rep,capacity,shards,size,heap_delta,bytes_per_capacity")
	for _, cap := range []int{10000, 100000, 500000} {
		for rep := 1; rep <= 5; rep++ {
			order := rotatedPolicies(rep)
			for _, p := range order {
				var a, b runtime.MemStats
				runtime.GC()
				runtime.GC()
				runtime.ReadMemStats(&a)
				cache, shards := makeShared(p, cap, 0)
				rng := rand.New(rand.NewPCG(uint64(rep), 2026))
				for range 10 * cap {
					visit(cache, rng.Uint64N(uint64(4*cap)))
				}
				settle(cache)
				runtime.GC()
				runtime.GC()
				runtime.ReadMemStats(&b)
				size := cache.EstimatedSize()
				shutdown(cache)
				runtime.KeepAlive(cache)
				delta := int64(b.HeapAlloc) - int64(a.HeapAlloc)
				if delta <= 0 {
					t.Fatal("invalid delta")
				}
				fmt.Fprintf(out, "%s,%d,%d,%d,%d,%d,%.8f\n", p, rep, cap, shards, size, delta, float64(delta)/float64(cap))
			}
		}
		fmt.Println("memory", cap, "complete")
	}
}

func TestLatencyRanks(t *testing.T) {
	t.Log(benchclock.Calibrate())
	x := make([]int64, 10000)
	for i := range x {
		x[i] = int64(len(x) - i)
	}
	if ranks(x) != [4]int64{5000, 9500, 9900, 9990} {
		t.Fatal("incorrect percentile")
	}
	for _, p := range []string{"Otter", "Lite+", "WaitRank2", "Adaptive", "Smooth"} {
		x := make([]uint64, 1601)
		for i := range x {
			x[i] = uint64(i % 100)
		}
		probes := make([]byte, 101)
		for i := 0; i < 100; i++ {
			probes[i] = byte(i % 16)
		}
		for _, w := range []int{1, 2, 4, 8, 12} {
			for _, ticks := range [][]byte{nil, probes} {
				res := parallelPass(p, w, 1000, x[:100], x, ticks, 0)
				if res.hits != len(x) || res.samples != len(ticks) || res.finalSize != 100 {
					t.Fatal(w, p, res)
				}
			}
		}
	}
}
