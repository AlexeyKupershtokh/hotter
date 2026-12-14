package main

import "testing"

func TestCandidates(t *testing.T) {
	for _, name := range []string{"Hotter", "TinyLFU", "S3-FIFO", "SIEVE", "Fido", "Fido-limited", "2Q"} {
		t.Run(name, func(t *testing.T) {
			for _, limit := range []int{10, 500, 5000} {
				cache := candidate(name, limit)
				for _, k := range []uint64{0, 1, 1 << 63, ^uint64(0)} {
					if visit(cache, k) || !visit(cache, k) {
						t.Fatalf("first miss or repeat hit incorrect for %d", k)
					}
				}
				for i := range 3 * limit {
					visit(cache, uint64(i))
				}
				n := cache.EstimatedSize()
				if name == "Fido-limited" {
					n += max(8, n/768)
				}
				if n <= 0 || n > limit {
					t.Fatalf("size %d against %d", n, limit)
				}
			}
		})
	}
}
