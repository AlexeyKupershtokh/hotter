package hotter

import (
	"crypto/sha256"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
)

// Reference sequences are computed by the original simulators in the benchmark
// module. Override only the hash and PRNG in this single-shard test.
func TestReferenceStreams(t *testing.T) {
	var lines strings.Builder
	for _, policy := range []Policy{LitePlus, WaitRankV2, Adaptive, Smooth} {
		for _, c := range []int{1, 17, 257, 4096} {
			cache := Must(&Options[uint64, uint64]{MaximumSize: c, Shards: 1, Policy: policy})
			seed := rand.New(rand.NewPCG(11, 91)).Uint64()
			cache.hash = func(k uint64) uint64 { return k + seed }
			s := &cache.shards[0]
			s.hash = cache.hash
			s.rng = rand.New(rand.NewPCG(11, 42))
			r := rand.New(rand.NewPCG(1234, 567))
			x := make([]byte, 150000)
			for i := range x {
				k := r.Uint64N(uint64(3 * c))
				if i%5 == 0 {
					k %= uint64(c/4 + 1)
				}
				if (policy == Adaptive || policy == Smooth) && i >= 50000 && i < 100000 {
					k = uint64(i % (c + c/2))
				}
				if v, ok := cache.GetIfPresent(k); ok {
					if v != ^k {
						t.Fatal("corrupt value")
					}
					x[i] = 1
				} else {
					cache.Set(k, ^k)
				}
			}
			fmt.Fprintf(&lines, "%s %d %x\n", []string{"Lite+", "WaitRank2", "Adaptive", "Smooth"}[policy], c, sha256.Sum256(x))
		}
	}
	data, err := os.ReadFile("testdata/streams.txt")
	if err != nil || strings.ReplaceAll(string(data), "\r\n", "\n") != lines.String() {
		t.Fatal("policy drift", err, lines.String())
	}
}
func TestWideClock(t *testing.T) {
	c := Must(&Options[int, int]{MaximumSize: 3, Policy: WaitRankV2})
	s := &c.shards[0]
	c.Set(0, 0)
	s.now = 1 << 32
	c.Set(1, 1)
	c.Set(2, 2)
	c.Invalidate(1)
	if s.age(0) != 1<<32-2 || s.age(1) != 0 {
		t.Fatal("clock truncation")
	}
	if v, ok := c.GetIfPresent(2); !ok || v != 2 || s.age(1) != 0 {
		t.Fatal(v, ok)
	}
}
