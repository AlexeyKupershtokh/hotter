package main

import (
	"fmt"
	"os"
	"sync"
	"testing"
)

// Keep the event order inside each trial. Capture phase boundaries without
// clearing the cache.
func TestSmoothReplay(t *testing.T) {
	if os.Getenv("WR_SMOOTH") == "" {
		t.Skip()
	}
	out := studyFile("repeats")
	defer out.Close()
	fmt.Fprintln(out, "trace,capacity,policy,rep,phase,requests,hits,avg_guard,avg_boost")
	for _, name := range []string{"gli", "mixed", "p3", "ds1"} {
		x := originalInput(name)
		ends := []int{len(x)}
		runs := map[string]int{"gli": 32, "mixed": 10, "p3": 5, "ds1": 3}[name]
		if name == "mixed" {
			ends = []int{135702, 641202, len(x)}
		}
		if name == "p3" {
			ends = nil
			for i := 1; i <= 8; i++ {
				ends = append(ends, i*len(x)/8)
			}
		}
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan bool, intParam("JOBS", 7))
		for rep := 1; rep <= runs; rep++ {
			for _, c := range originalSizes[name] {
				for _, p := range []string{"LitePlus", "Adaptive", "Smooth"} {
					sem <- true
					wg.Add(1)
					go func() {
						defer func() { wg.Done(); <-sem }()
						w := map[string]func(int, int) *litePlus{"LitePlus": newLitePlus, "Adaptive": newAdaptive, "Smooth": newSmooth}[p](c, rep)
						start := 0
						for j, end := range ends {
							hits := 0
							var guard, boost float64
							for _, k := range x[start:end] {
								if w.get(k) {
									hits++
								}
								if w.protect {
									guard++
								} else {
									guard += w.guard
								}
								boost += w.boost
							}
							n := end - start
							start = end
							mu.Lock()
							_, err := fmt.Fprintf(out, "%s,%d,%s,%d,%d,%d,%d,%.8f,%.8f\n", name, c, p, rep, j+1, n, hits, guard/float64(n), boost/float64(n))
							mu.Unlock()
							if err != nil {
								t.Error(err)
							}
						}
					}()
				}
			}
		}
		wg.Wait()
		fmt.Println(name, len(x), runs, "complete")
	}
}
