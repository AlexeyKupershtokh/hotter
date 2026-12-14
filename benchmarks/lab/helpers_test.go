package main

import (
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
	dir := studyParam("DIR", "results")
	if e := os.MkdirAll(dir, 0755); e != nil {
		panic(e)
	}
	f, e := os.Create(filepath.Join(dir, name+".csv"))
	if e != nil {
		panic(e)
	}
	return f
}

// All streams have disjoint warm-up and measurement intervals. Key generation,
// parsing, policy construction and the warm-up are outside the measured region.
func speedInput(name string) (prefix, measured []uint64, c int) {
	if name == "misses" {
		c = 100000
		x := make([]uint64, c+1000000)
		for i := range x {
			x[i] = uint64(i)
		}
		return x[:c], x[c:], c
	}
	x := trace(name, 50000000)
	c = max(1, distinct(x)/20)
	start := len(x) / 2
	return x[max(0, start-2*c):start], x[start:min(len(x), start+1000000)], c
}
