//go:build comparison

package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestReplay(t *testing.T) {
	name, p := os.Getenv("TRACE"), os.Getenv("POLICY")
	if name == "" {
		t.Skip()
	}
	c, err := strconv.Atoi(os.Getenv("CAPACITY"))
	if err != nil || c <= 0 {
		t.Fatal(c, err)
	}
	var x []uint64
	if name == "mixed" {
		a, b := trace("corda", 1<<40), trace("loop", 1<<40)
		x = append(append(append(make([]uint64, 0, len(a)*2+len(b)), a...), b...), a...)
	} else {
		x = trace(name, 1<<40)
	}
	hits, size := 0, -1
	if cache := productAdapter(strings.ToLower(p)); cache != nil {
		cache.Init(c)
		defer cache.Close()
		for _, k := range x {
			if v, ok := cache.Get(k); ok {
				if v != k {
					t.Fatal("payload")
				}
				hits++
			} else {
				cache.Set(k, k)
			}
		}
	} else if p == "Optimal" {
		hits = optimal(nextUses(x), c)
	} else {
		cache := candidate(p, c)
		for _, k := range x {
			if visit(cache, k) {
				hits++
			}
		}
		size = cache.EstimatedSize()
		if size > c {
			t.Fatal("over capacity", size, c)
		}
	}
	fmt.Println("MEASURED", len(x), hits, size)
}
