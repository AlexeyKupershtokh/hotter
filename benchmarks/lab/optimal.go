package main

// nextUse[i] is the next occurrence after request i. n denotes no future use.
func nextUses(x []uint64) []int {
	next := make([]int, len(x))
	last := map[uint64]int{}
	for i := len(x) - 1; i >= 0; i-- {
		p, ok := last[x[i]]
		if !ok {
			p = len(x)
		}
		next[i] = p
		last[x[i]] = i
	}
	return next
}

// Belady with bypass. Heap priorities are request positions, so no heap keys
// or stale entries are needed. A hit is a request with an active position.
func optimal(next []int, c int) (hits int) {
	h := make([]int, 0, c)
	pos := make([]int, len(next))
	for t, u := range next {
		i := pos[t] - 1
		if i >= 0 {
			hits++
			if u == len(next) {
				u = h[len(h)-1]
				h = h[:len(h)-1]
				if i == len(h) {
					continue
				}
			}
		} else if u == len(next) {
			continue
		} else if len(h) == c {
			if u > h[0] {
				continue
			}
			pos[h[0]] = 0
			i = 0
		} else {
			i = len(h)
			h = append(h, 0)
		}
		// Replace, then restore the max heap in the required direction.
		for i > 0 && h[(i-1)/2] < u {
			h[i] = h[(i-1)/2]
			pos[h[i]] = i + 1
			i = (i - 1) / 2
		}
		for 2*i+1 < len(h) {
			j := 2*i + 1
			if j+1 < len(h) && h[j+1] > h[j] {
				j++
			}
			if h[j] < u {
				break
			}
			h[i] = h[j]
			pos[h[i]] = i + 1
			i = j
		}
		h[i] = u
		pos[u] = i + 1
	}
	return
}
