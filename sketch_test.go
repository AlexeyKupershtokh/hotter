package hotter

import (
	"bytes"
	"testing"
)

func lower(b int) int {
	if b < 4 {
		return b
	}
	return (4 + b%4) << (b/4 - 1)
}

func TestBinAndOffset(t *testing.T) {
	for b := range nBins {
		if binWidth(b) != lower(b+1)-lower(b) {
			t.Fatalf("wrong width for bin %d", b)
		}
		for _, age := range []int{lower(b), lower(b+1) - 1} {
			got, offset := binAndOffset(age)
			if got != b || offset != age-lower(b) {
				t.Fatalf("age %d: got bin %d offset %d, want %d and %d", age, got, offset, b, age-lower(b))
			}
		}
	}
}

// Independently replay every event into unpacked counters, including
// collisions, repeated probes, resident moves, slot reuse and aging.
func TestSketchSaturation(t *testing.T) {
	const size = 67
	cache := Must(&Options[int, int]{MaximumSize: size, Shards: 1})
	s := &cache.shards[0]
	cache.hash = func(k int) uint64 { return uint64(k % 97) }
	s.hash = cache.hash
	ref := make([]byte, 32*size)
	packed := make([]byte, len(s.sketch))
	for pass := range 2 {
		for step := 1; step <= 10*s.period; step++ {
			key := step / 7 % 151
			if step%23 == 0 {
				cache.Invalidate(key)
			}
			cache.Set(key, key)
			if step%s.period == 0 {
				for j := range ref {
					ref[j] /= 2
				}
			}
			h := mix(cache.hash(key))
			var pos [4]int
			m := byte(3)
			for i := range pos {
				pos[i] = index(h, len(ref))
				m = min(m, ref[pos[i]])
				h *= 0x9e3779b97f4a7c15
			}
			for _, j := range pos {
				if ref[j] == m && m < 3 {
					ref[j]++
				}
			}
			clear(packed)
			for j, v := range ref {
				packed[j/4] |= v << (2 * (j % 4))
			}
			if !bytes.Equal(packed, s.sketch) {
				t.Fatalf("pass %d, step %d: sketch drift", pass, step)
			}
			if s.nextRefresh != uint64((step/s.refresh+1)*s.refresh) || s.nextDecay != uint64((step/s.period+1)*s.period) {
				t.Fatalf("pass %d, step %d: event schedule drift", pass, step)
			}
		}
		s.clear()
		clear(ref)
	}
}
