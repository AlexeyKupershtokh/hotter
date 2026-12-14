package main

import (
	"bufio"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"sync"
)

const realTraces = "oltp,gli,p3,corda,scarab,s3,p8,ds1,twitter,cloud"
const generated = "zipf,cycle,shift"
const originals = "LRU,ARC,SIEVE,S3-FIFO,OPT,Otter"

var extra = map[string]func(int, int) access{}

func trace(name string, n int) []uint64 {
	switch name {
	case "zipf", "cycle", "shift":
		n = min(n, 1000000)
		x := make([]uint64, n)
		r := rand.New(rand.NewSource(1))
		z := rand.NewZipf(r, 1.0001, 10, 50000000)
		for i := range x {
			switch name {
			case "zipf":
				x[i] = z.Uint64()
			case "cycle":
				x[i] = uint64(i % 5000)
			case "shift":
				// A rotating set of hot objects, interleaved with a scan of unique objects.
				if r.Intn(10) < 8 {
					x[i] = uint64(2000*(i/50000) + r.Intn(2000))
				} else {
					x[i] = uint64(1000000 + i)
				}
			}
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

type job struct {
	policy             string
	pct, capacity, rep int
}

func main() {
	traces := flag.String("traces", realTraces+","+generated, "comma-separated file stems or generators")
	policies := flag.String("policies", originals+",WaitRank,NoIndex,Local", "comma-separated policies")
	pcts := flag.String("pct", "1,2,5,10,20", "percentages of unique keys")
	runs := flag.Int("runs", 5, "replicates per randomized policy")
	workers := flag.Int("jobs", 5, "parallel independent simulations")
	limit := flag.Int("limit", 2000000, "read at most this many requests per trace")
	out := flag.String("out", "results/raw.csv", "output table")
	flag.Parse()
	if *runs < 1 || *workers < 1 || *limit < 1 {
		panic("invalid settings")
	}
	f, e := os.Create(*out)
	if e != nil {
		panic(e)
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	fmt.Fprintln(w, "trace,requests,distinct,percent,capacity,policy,rep,hits,hit_rate")
	var mu sync.Mutex
	for _, name := range strings.Split(*traces, ",") {
		x := trace(name, *limit)
		n := len(x)
		d := distinct(x)
		if n == 0 {
			panic("empty trace")
		}
		fmt.Fprintln(os.Stderr, name, n, d)
		var next []int
		if strings.Contains(","+*policies+",", ",OPT,") {
			next = nextUses(x)
		}
		jobs := make(chan job)
		var wg sync.WaitGroup
		for i := 0; i < *workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range jobs {
					h := 0
					if j.policy == "OPT" {
						h = optimal(next, j.capacity)
					} else {
						var get access
						if makePolicy, ok := extra[j.policy]; ok {
							get = makePolicy(j.capacity, j.rep)
						} else {
							get = baseline(j.policy, j.capacity)
						}
						for _, k := range x {
							if get(k) {
								h++
							}
						}
					}
					if h > n-d {
						panic("impossible hits")
					}
					mu.Lock()
					fmt.Fprintf(w, "%s,%d,%d,%d,%d,%s,%d,%d,%.12f\n", name, n, d, j.pct, j.capacity, j.policy, j.rep, h, float64(h)/float64(n))
					if e := w.Flush(); e != nil {
						panic(e)
					}
					mu.Unlock()
				}
			}()
		}
		for _, s := range strings.Split(*pcts, ",") {
			pct, e := strconv.Atoi(s)
			if e != nil || pct < 1 || pct > 100 {
				panic("bad percentage")
			}
			c := max(1, d*pct/100)
			for _, policy := range strings.Split(*policies, ",") {
				count := 1
				if _, ok := extra[policy]; ok || policy == "Otter" {
					count = *runs
				}
				for r := 1; r <= count; r++ {
					jobs <- job{policy, pct, c, r}
				}
			}
		}
		close(jobs)
		wg.Wait()
	}
}
