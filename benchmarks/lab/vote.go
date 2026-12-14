package main

import (
	"container/list"
	"github.com/maypok86/otter/v2"
)

// VoteCache runs Otter and S3-FIFO on keys only. A hit is counted solely
// in the single resident map, before either expert sees the current key.
type voteCache struct {
	c              int
	a              *otter.Cache[uint64, struct{}]
	b              *s3
	resident       map[uint64]*voter
	buckets        [4]list.List
	lead, discount float64
}
type voter struct {
	mask int
	elem *list.Element
}

func init() {
	extra["VoteCache"] = func(c, rep int) access { return newVote(c).get }
}
func newVote(c int) *voteCache {
	v := &voteCache{c: c, b: newS3(c), resident: make(map[uint64]*voter, c), discount: 1 - 1/float64(c)}
	v.a = otter.Must(&otter.Options[uint64, struct{}]{
		MaximumSize: c, InitialCapacity: c, Executor: func(f func()) { f() },
		OnAtomicDeletion: func(e otter.DeletionEvent[uint64, struct{}]) { v.drop(e.Key, 1) },
	})
	v.b.onEvict = func(k uint64) { v.drop(k, 2) }
	return v
}
func (v *voteCache) drop(k uint64, bit int) {
	if r := v.resident[k]; r != nil {
		v.move(k, r, r.mask&^bit)
	}
}
func (v *voteCache) move(k uint64, r *voter, mask int) {
	if r.elem != nil {
		if mask == r.mask {
			return
		}
		v.buckets[r.mask].Remove(r.elem)
	}
	r.mask = mask
	r.elem = v.buckets[mask].PushBack(k)
}
func (v *voteCache) get(k uint64) bool {
	r, hit := v.resident[k]
	// Tentative tag, no payload is required until the victim is known.
	if !hit {
		r = &voter{}
		v.resident[k] = r
	}
	v.move(k, r, 3)
	_, ha := v.a.GetIfPresent(k)
	if !ha {
		v.a.Set(k, struct{}{})
	}
	hb := v.b.get(k)
	v.lead *= v.discount
	if ha != hb {
		if ha {
			v.lead++
		} else {
			v.lead--
		}
	}
	if len(v.resident) > v.c {
		// Discard unsupported entries first. There must be a key absent
		// from the leading expert because it holds at most c keys.
		idx := 0
		if v.buckets[0].Len() == 0 {
			idx = 2
			if v.lead < 0 {
				idx = 1
			}
		}
		q := &v.buckets[idx]
		delete(v.resident, q.Remove(q.Front()).(uint64))
	}
	return hit
}
