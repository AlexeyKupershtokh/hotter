package main

import (
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/maypok86/otter/v2/benchmarks/simulator/internal/policy/product"
)

// Built in a private module under the simulator import path. Its product
// adapters are imported directly from the pinned checkout without edits.
func productAdapter(p string) product.Policy[uint64, uint64] {
	switch p {
	case "otter", "Otter":
		return &product.Otter[uint64, uint64]{}
	case "theine":
		return &product.Theine[uint64, uint64]{}
	case "sturdyc":
		return &product.Sturdyc{}
	case "ristretto":
		return &product.Ristretto[uint64, uint64]{}
	case "lru":
		return &product.LRU[uint64, uint64]{}
	case "arc":
		return &product.ARC[uint64, uint64]{}
	}
	return nil
}

func TestOriginal(t *testing.T) {
	name, p := os.Getenv("GRID_TRACE"), os.Getenv("GRID_POLICY")
	c, e := strconv.Atoi(os.Getenv("GRID_CAP"))
	if e != nil || c < 1 {
		t.Fatal(c, e)
	}
	const limit = 1 << 40
	var x []uint64
	if name == "mixed" {
		a, b := trace("corda", limit), trace("loop", limit)
		x = append(append(append(make([]uint64, 0, 2*len(a)+len(b)), a...), b...), a...)
	} else {
		x = trace(name, limit)
	}
	hits := 0
	if client := productAdapter(p); client != nil {
		client.Init(c)
		defer client.Close()
		for _, k := range x {
			if v, ok := client.Get(k); ok {
				if v != k {
					t.Fatal("wrong value")
				}
				hits++
			} else {
				client.Set(k, k)
			}
		}
	} else if p == "optimal" {
		hits = optimal(nextUses(x), c)
	} else {
		var get access
		if init, ok := extra[p]; ok {
			get = init(c, 1)
		} else {
			get = baseline(p, c)
		}
		for _, k := range x {
			if get(k) {
				hits++
			}
		}
	}
	fmt.Printf("MEASURED %s %s %d %d %d\n", name, p, c, len(x), hits)
}
