// Command sharedmemory measures the same full cache before and after
// every shard has entered its shared read phase.
package main

import (
	"flag"
	"fmt"
	"runtime"
	"time"

	"github.com/AlexeyKupershtokh/hotter"
)

func liveHeap() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

func measure(slots int, ttl time.Duration, rep int, buckets uint8) {
	before := liveHeap()
	c := hotter.Must(&hotter.Options[uint64, uint64]{MaximumSize: slots, TTL: ttl, BucketsPerSlot: buckets})
	for k := range uint64(2 * slots) {
		c.Set(k, ^k)
	}
	if c.EstimatedSize() != slots {
		panic("not all shards filled")
	}
	filled := liveHeap() - before
	// Each shard of capacity C now holds exactly C live entries.
	// Two scans give it 2C successful lookups with no intervening writes.
	for range 2 {
		hits := 0
		for key := range c.Keys() {
			if v, ok := c.GetIfPresent(key); !ok || v != ^key {
				panic("incorrect lookup")
			}
			hits++
		}
		if hits != slots {
			panic("incomplete scan")
		}
	}
	shared := liveHeap() - before
	runtime.KeepAlive(c)
	fmt.Printf("%d,%d,%d,%d,%d,%d\n", slots, c.Shards(), ttl/time.Second, rep, filled, shared)
}

func main() {
	buckets := flag.Uint("buckets", 0, "hash buckets per slot (0 uses the policy default)")
	flag.Parse()
	if *buckets > 255 {
		panic("buckets must fit in uint8")
	}
	runtime.GOMAXPROCS(1)
	fmt.Println("capacity,shards,ttl_seconds,rep,filled_bytes,shared_bytes")
	for _, slots := range []int{1000, 10000, 100000, 500000, 1000000} {
		for _, ttl := range []time.Duration{0, time.Hour} {
			for rep := 1; rep <= 5; rep++ {
				measure(slots, ttl, rep, uint8(*buckets))
			}
		}
	}
}
