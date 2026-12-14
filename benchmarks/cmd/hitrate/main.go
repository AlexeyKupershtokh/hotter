// Command hitrate runs a trace against Hotter through its public API.
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"

	"github.com/AlexeyKupershtokh/hotter"
)

func main() {
	dir := flag.String("data", ".work/data", "directory of decoded uint64 LE traces")
	name := flag.String("trace", "zipf", "trace identifier")
	cap := flag.Int("capacity", 500, "entries")
	mode := flag.String("mode", "Hotter", "Hotter (defaults), One (one shard), or SmoothAPI (one shard)")
	flag.Parse()
	opts := hotter.Options[uint64, uint64]{MaximumSize: *cap}
	switch *mode {
	case "Hotter":
	case "One":
		opts.Shards = 1
	case "SmoothAPI":
		opts.Shards = 1
		opts.Policy = hotter.Smooth
	default:
		panic("unknown mode")
	}
	cache := hotter.Must(&opts)
	var hits, n int
	visit := func(k uint64) {
		n++
		if v, ok := cache.GetIfPresent(k); ok {
			if v != k {
				panic("incorrect payload")
			}
			hits++
		} else {
			cache.Set(k, k)
		}
	}
	if *name == "zipf" {
		z := rand.NewZipf(rand.New(rand.NewSource(1)), 1.0001, 10, 50000000)
		for range 1000000 {
			visit(z.Uint64())
		}
	} else {
		parts := []string{*name}
		if *name == "mixed" {
			parts = []string{"corda", "loop", "corda"}
		}
		buf := make([]byte, 128<<10)
		for _, part := range parts {
			f, err := os.Open(filepath.Join(*dir, part+".bin"))
			if err != nil {
				panic(err)
			}
			for {
				size, err := io.ReadFull(f, buf)
				if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
					panic(err)
				}
				if size%8 != 0 {
					panic("incomplete key")
				}
				for i := 0; i < size; i += 8 {
					visit(binary.LittleEndian.Uint64(buf[i:]))
				}
				if err != nil {
					break
				}
			}
			if err := f.Close(); err != nil {
				panic(err)
			}
		}
	}
	if cache.EstimatedSize() > *cap {
		panic("capacity exceeded")
	}
	fmt.Println(n, hits, cache.Shards())
}
