// Command batches measures repeated scans through the default public API.
package main

import (
	"fmt"

	"github.com/AlexeyKupershtokh/hotter"
)

func main() {
	const slots, requests = 8192, 524288
	fmt.Println("width,passes,slots,rep,requests,hits,hit_pct")
	// With 1000 passes the stream ends before the first batch changes.
	for _, test := range []struct{ width, passes int }{{6144, 2}, {6144, 3}, {10240, 2}, {10240, 1000}} {
		for rep := 1; rep <= 5; rep++ {
			cache := hotter.Must(&hotter.Options[uint64, uint64]{MaximumSize: slots})
			hits := 0
			for i := range requests {
				batch := i / (test.width * test.passes)
				k := uint64(batch*test.width + i%test.width)
				if v, ok := cache.GetIfPresent(k); ok {
					if v != ^k {
						panic("incorrect payload")
					}
					hits++
				} else {
					cache.Set(k, ^k)
				}
			}
			if cache.EstimatedSize() > slots {
				panic("capacity exceeded")
			}
			fmt.Printf("%d,%d,%d,%d,%d,%d,%.8f\n", test.width, test.passes, slots, rep, requests, hits, 100*float64(hits)/requests)
		}
	}
}
