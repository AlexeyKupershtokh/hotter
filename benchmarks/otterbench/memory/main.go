// Adapted from AlexeyKupershtokh/otter at 4e6f497 (Apache-2.0).
// Measure standalone Hotter with expiration disabled or a one-hour write TTL.
package main

import (
	"fmt"
	"log"
	"math"
	"os"
	"runtime"
	"strconv"
	"time"

	"github.com/AlexeyKupershtokh/hotter"
)

// keyLength is the length of every key. Values share the keys' memory.
const keyLength = 32

var keys []string

func round(num float64) int {
	return int(num + math.Copysign(0.5, num))
}

func toFixed(num float64, precision int) float64 {
	output := math.Pow(10, float64(precision))
	return float64(round(num*output)) / output
}

func toMB(bytes uint64) float64 {
	return float64(bytes) / 1024 / 1024
}

// liveHeap returns the size of the live heap.
func liveHeap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: memory <hotter|hotter-ttl> <capacity>")
	}
	name := os.Args[1]
	stringCapacity := os.Args[2]
	capacity, err := strconv.Atoi(stringCapacity)
	if err != nil {
		log.Fatal(err)
	}

	if capacity < 1 {
		log.Fatal("expected a positive capacity")
	}
	var ttl time.Duration
	switch name {
	case "hotter":
	case "hotter-ttl":
		ttl = time.Hour
	default:
		log.Fatal("expected hotter or hotter-ttl")
	}

	// The keys and values are allocated before the measurement, so only
	// the memory that the cache itself needs is counted.
	keys = make([]string, 0, capacity)
	for i := 0; i < capacity; i++ {
		keys = append(keys, fmt.Sprintf("%0*d", keyLength, i))
	}

	before := liveHeap()
	contains := newHotter(capacity, ttl)
	after := liveHeap()

	// A cache that drops writes would look smaller than it is, so count
	// the entries that it actually kept. This also keeps the cache alive
	// until the measurement is done.
	var entries int
	for _, key := range keys {
		if contains(key) {
			entries++
		}
	}
	runtime.KeepAlive(contains)

	overhead := after - before
	perEntry := 0.0
	if entries > 0 {
		perEntry = float64(overhead) / float64(entries)
	}
	fmt.Printf("%s\t%d\t%v MB\t%.0f B/entry\t%d entries\n",
		name,
		capacity,
		toFixed(toMB(overhead), 2),
		perEntry,
		entries,
	)
}

func newHotter(capacity int, ttl time.Duration) func(string) bool {
	cache := hotter.Must(&hotter.Options[string, string]{MaximumSize: capacity, TTL: ttl})
	for _, key := range keys {
		cache.Set(key, key)
		for i := 0; i < 10; i++ {
			cache.GetIfPresent(key)
		}
	}

	return func(key string) bool {
		_, ok := cache.GetIfPresent(key)
		return ok
	}
}
