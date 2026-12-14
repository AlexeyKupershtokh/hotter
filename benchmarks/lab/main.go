package main

import (
	"encoding/binary"
	"io"
	"math/rand"
	"os"
)

func trace(name string, n int) []uint64 {
	if name == "zipf" {
		x := make([]uint64, 1000000)
		z := rand.NewZipf(rand.New(rand.NewSource(1)), 1.0001, 10, 50000000)
		for i := range x {
			x[i] = z.Uint64()
		}
		return x
	}
	f, e := os.Open("data/" + name + ".bin")
	if e != nil {
		panic(e)
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		panic(e)
	}
	if st.Size()%8 != 0 {
		panic("bad trace size")
	}
	n = min(n, int(st.Size()/8))
	b := make([]byte, n*8)
	if _, e = io.ReadFull(f, b); e != nil {
		panic(e)
	}
	x := make([]uint64, n)
	for i := range x {
		x[i] = binary.LittleEndian.Uint64(b[i*8:])
	}
	return x
}
func distinct(x []uint64) int {
	seen := make(map[uint64]struct{})
	for _, k := range x {
		seen[k] = struct{}{}
	}
	return len(seen)
}
