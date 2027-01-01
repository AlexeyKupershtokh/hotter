package hotter

import (
	"math"
	"testing"
)

func TestSmoothResponse(t *testing.T) {
	measure := func(s, x float64) (float64, float64) {
		var h history
		h.bins[bin(50)].hits = 1000 * (1 - math.Sqrt(s))
		h.bins[bin(1700)].hits = 1000 * math.Sqrt(s)
		h.value[bin(100)] = 1
		g, b := h.smoothRank(10, 1000, 1000*x)
		if g < 0 || g > 1 || b < 0 || math.IsNaN(g+b) || h.value[bin(100)] != 1-g {
			t.Fatal(g, b)
		}
		return g, b
	}
	last := -1.
	for i := range 1001 {
		g, _ := measure(float64(i)/1000, 0)
		if g < last {
			t.Fatal("not monotone")
		}
		last = g
	}
	l, _ := measure(.1-1e-8, 0)
	r, _ := measure(.1+1e-8, 0)
	if r-l > 1e-6 || l <= 0 || r >= 1 {
		t.Fatal("discontinuity", l, r)
	}
	g, b := measure(1, 1)
	if g != 0 || b != 4 {
		t.Fatal(g, b)
	}
	g, b = measure(1, 0)
	if g != 1 || b != 0 {
		t.Fatal(g, b)
	}
	var empty history
	if g, b := empty.smoothRank(10, 1000, 0); g != 0 || b != 0 {
		t.Fatal("no evidence")
	}
}

func TestDefaultPolicySelection(t *testing.T) {
	for _, policy := range []Policy{Hotter, Smooth, LitePlus, Adaptive, WaitRankV2} {
		opts := Options[int, int]{MaximumSize: 10_000, Policy: policy}
		c, err := New(&opts)
		if err != nil {
			t.Fatal(err)
		}
		if opts.Policy != policy {
			t.Fatal("New modified caller options")
		}
		for i := range c.shards {
			want := policy == Smooth
			s := &c.shards[i]
			bytesPerSlot := 8
			if want {
				bytesPerSlot = 4
			} else if policy == WaitRankV2 {
				bytesPerSlot = 16
			}
			if len(s.sketch) != bytesPerSlot*len(s.entries) {
				t.Fatalf("policy %d, partition %d: got %d sketch bytes for %d slots", policy, i, len(s.sketch), len(s.entries))
			}
			if s.smooth != want || (s.split != nil) != (policy == Hotter) || (s.hist != nil) != (policy != Hotter) {
				t.Fatalf("policy %d, partition %d: unexpected protection mode", policy, i)
			}
		}
	}
}

func TestSmoothAndHotterPhases(t *testing.T) {
	for _, tt := range testPolicies {
		if tt.policy == Hotter || tt.policy == Smooth {
			t.Run(tt.name, func(t *testing.T) { checkPhases(t, tt.policy) })
		}
	}
}

func checkPhases(t *testing.T, policy Policy) {
	c := Must(&Options[uint64, uint64]{MaximumSize: 1024, Shards: 1, Policy: policy})
	s := &c.shards[0]
	var high, fast float64
	for i := range 45000 {
		k := uint64(i % 1500)
		if _, ok := c.GetIfPresent(k); !ok {
			c.Set(k, k)
		}
		high = max(high, s.guard)
		fast = max(fast, s.boost)
	}
	if high < .5 || fast < 1 {
		t.Fatal(high, fast)
	}
	c.InvalidateAll()
	if s.guard+s.boost+s.saturated != 0 || s.n != 0 ||
		(policy == Hotter && (!emptySplit(s.split) || *s.rates != (splitRates{}))) ||
		(policy == Smooth && *s.hist != (history{})) {
		t.Fatal("reset")
	}
	var k uint64
	if v := testing.AllocsPerRun(20000, func() {
		k++
		if _, ok := c.GetIfPresent(k); !ok {
			c.Set(k, k)
		}
	}); v != 0 {
		t.Fatal(v)
	}
}
