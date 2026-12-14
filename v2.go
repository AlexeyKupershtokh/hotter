package hotter

// The full policy retains a wide timestamp per slot. The history supports
// at most 2^32-1 requests, including the next request used in the score.
func (s *shard[K, V]) age(i int) int {
	last := s.entries[i].last
	if s.high == nil {
		return int(uint32(s.now) - last)
	}
	t := uint64(s.high[i])<<32 | uint64(last)
	return int(min(s.now-t, 1<<32-2))
}

// All four counters are incremented, including repeated positions. The
// estimate is the minimum over the four individual post-increment values.
func (s *shard[K, V]) observeV2(h uint64) uint32 {
	if s.now%uint64(s.period) == 0 {
		for i, b := range s.sketch {
			s.sketch[i] = (b >> 1) & 0x77
		}
	}
	f := byte(15)
	for range 4 {
		j := index(h, len(s.sketch)*2)
		b := &s.sketch[j>>1]
		shift := (j & 1) * 4
		v := (*b >> shift) & 15
		if v < 15 {
			*b += 1 << shift
			v++
		}
		f = min(f, v)
		h *= 0x9e3779b97f4a7c15
	}
	return uint32(f)
}

func (s *shard[K, V]) victimV2() int {
	result := s.cursor
	best := s.score(result, 1)
	for range 15 {
		j := s.window + s.rng.IntN(len(s.entries)-s.window)
		if v := s.score(j, 0); v < best {
			best, result = v, j
		}
	}
	return result
}
