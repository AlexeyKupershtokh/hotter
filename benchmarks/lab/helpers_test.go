package main

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
)

func studyParam(key, def string) string {
	if v := os.Getenv("WR_" + key); v != "" {
		return v
	}
	return def
}
func intParam(key string, def int) int {
	n, e := strconv.Atoi(studyParam(key, strconv.Itoa(def)))
	if e != nil || n < 1 {
		panic(key)
	}
	return n
}

func studyFile(name string) *os.File {
	dir := studyParam("DIR", "results/wr2")
	if e := os.MkdirAll(dir, 0755); e != nil {
		panic(e)
	}
	f, e := os.Create(filepath.Join(dir, name+".csv"))
	if e != nil {
		panic(e)
	}
	return f
}
func originalInput(t string) []uint64 {
	if t == "mixed" {
		a, b := trace("corda", 1<<40), trace("loop", 1<<40)
		return append(append(a, b...), a...)
	}
	return trace(t, 1<<40)
}

var originalSizes = map[string][]int{
	"ds1":    {1000000, 2000000, 3000000, 4000000, 5000000, 6000000, 7000000, 8000000},
	"p8":     {10000, 20000, 30000, 40000, 50000, 60000, 70000, 80000},
	"p3":     {25000, 50000, 100000, 200000, 300000, 400000, 500000, 600000},
	"s3":     {100000, 200000, 300000, 400000, 500000, 600000, 700000, 800000},
	"scarab": {1000, 5000, 10000, 25000, 50000, 75000, 100000, 125000},
	"zipf":   {500, 1000, 2000, 5000, 10000, 20000, 40000, 80000},
	"gli":    {250, 500, 750, 1000, 1250, 1500, 1750, 2000},
	"oltp":   {250, 500, 750, 1000, 1250, 1500, 1750, 2000},
	"mixed":  {250, 500, 750, 1000, 1250, 1500, 1750, 2000},
}

// All streams have disjoint warm-up and measurement intervals. Key generation,
// parsing, policy construction and the warm-up are outside the measured region.
func speedInput(name string) (prefix, measured []uint64, c int) {
	if name == "hits" || name == "misses" {
		c = 100000
		x := make([]uint64, c+1000000)
		r := rand.New(rand.NewPCG(4, 2026))
		for i := range x {
			x[i] = uint64(i)
			if name == "hits" && i >= c {
				x[i] = r.Uint64N(uint64(c))
			}
		}
		return x[:c], x[c:], c
	}
	x := trace(name, 50000000)
	c = max(1, distinct(x)/20)
	start := len(x) / 2
	return x[max(0, start-2*c):start], x[start:min(len(x), start+1000000)], c
}
