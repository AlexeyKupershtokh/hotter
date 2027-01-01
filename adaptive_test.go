package hotter

import "testing"

func TestConcentration(t *testing.T) {
	var h history
	if !h.concentrated(10, 1000) {
		t.Fatal("cold start")
	}
	h.bins[bin(50)].hits = 500
	h.fit()
	if h.concentrated(10, 1000) || h.value[bin(50)] == 0 {
		t.Fatal("short repeats")
	}
	h.bins[bin(4)].hits = 1e5 // the FIFO window alone can serve these
	h.bins[bin(1600)].hits = 500
	h.fit()
	if !h.concentrated(10, 1000) || h.value != [nBins]float64{} {
		t.Fatal("missing long loop")
	}
	h.bins[bin(50)].hits += 5000
	h.fit()
	if h.concentrated(10, 1000) || h.value[bin(50)] == 0 {
		t.Fatal("failed to restore age bonus")
	}
}
func TestAdaptiveLifecycle(t *testing.T) {
	c := Must(&Options[uint64, uint64]{MaximumSize: 1024, Shards: 1, Policy: Adaptive})
	s := &c.shards[0]
	for i := range 16000 {
		c.Set(uint64(i%1500), 1)
	}
	if !s.protect {
		t.Fatal("expected protection")
	}
	for i := range 16000 {
		c.Set(uint64(i%80), 1)
	}
	if s.protect {
		t.Fatal("expected ordinary mode")
	}
	var k uint64
	if n := testing.AllocsPerRun(20000, func() { k++; c.Set(k, k) }); n != 0 {
		t.Fatal(n)
	}
	c.InvalidateAll()
	if s.protect || !s.adaptive || s.n != 0 || *s.hist != (history{}) {
		t.Fatal("clear")
	}
	if _, err := New(&Options[int, int]{Policy: Policy(255), MaximumSize: 4}); err == nil {
		t.Fatal("invalid policy")
	}
}
