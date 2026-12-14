package main

import (
	"container/list"
	"fmt"
	"github.com/hashicorp/golang-lru/arc/v2"
	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/maypok86/otter/v2"
)

type access func(uint64) bool

func baseline(name string, c int) access {
	switch name {
	case "Otter":
		// Match upstream's benchmarks/simulator/internal/policy/product/otter.go.
		o := otter.Must(&otter.Options[uint64, uint64]{MaximumSize: c, InitialCapacity: c, Executor: func(f func()) { f() }})
		return func(k uint64) bool {
			_, ok := o.GetIfPresent(k)
			if !ok {
				o.Set(k, k)
				if o.EstimatedSize() > c {
					panic("Otter over capacity")
				}
			}
			return ok
		}
	case "LRU":
		l, e := lru.New[uint64, uint64](c)
		if e != nil {
			panic(e)
		}
		return func(k uint64) bool {
			_, ok := l.Get(k)
			if !ok {
				l.Add(k, k)
			}
			return ok
		}
	case "ARC":
		l, e := arc.NewARC[uint64, uint64](c)
		if e != nil {
			panic(e)
		}
		return func(k uint64) bool {
			_, ok := l.Get(k)
			if !ok {
				l.Add(k, k)
			}
			return ok
		}
	case "SIEVE":
		return (&sieve{c: c, items: make(map[uint64]*list.Element, c)}).get
	case "S3-FIFO":
		return newS3(c).get
	default:
		panic(fmt.Sprintf("unknown policy %q", name))
	}
}

// Oldest is at the front. The hand moves from older to newer entries.
type entry struct {
	key   uint64
	count uint8
}
type sieve struct {
	c     int
	queue list.List
	items map[uint64]*list.Element
	hand  *list.Element
}

func (s *sieve) get(k uint64) bool {
	if el := s.items[k]; el != nil {
		el.Value.(*entry).count = 1
		return true
	}
	if s.queue.Len() == s.c {
		for {
			if s.hand == nil {
				s.hand = s.queue.Front()
			}
			e := s.hand
			s.hand = e.Next()
			victim := e.Value.(*entry)
			if victim.count == 0 {
				delete(s.items, victim.key)
				s.queue.Remove(e)
				break
			}
			victim.count = 0
		}
	}
	s.items[k] = s.queue.PushBack(&entry{key: k})
	return false
}

// S3-FIFO, Yang et al., SOSP 2023, Algorithm 1. One slot per object.
// Cap total occupancy at c; promotion transfers the entry and resets the counter.
type s3 struct {
	c, smallTarget     int
	small, main, ghost list.List
	items              map[uint64]*entry
	ghosts             map[uint64]*list.Element
	onEvict            func(uint64)
}

func (s *s3) remove(k uint64) {
	delete(s.items, k)
	if s.onEvict != nil {
		s.onEvict(k)
	}
}

func newS3(c int) *s3 {
	return &s3{c: c, smallTarget: (c + 9) / 10, items: make(map[uint64]*entry, c), ghosts: make(map[uint64]*list.Element, c)}
}
func (s *s3) evictMain() {
	for {
		a := s.main.Remove(s.main.Front()).(*entry)
		if a.count == 0 {
			s.remove(a.key)
			return
		}
		a.count--
		s.main.PushBack(a)
	}
}
func (s *s3) get(k uint64) bool {
	if e := s.items[k]; e != nil {
		e.count = min(e.count+1, 3)
		return true
	}
	for len(s.items) >= s.c {
		if s.small.Len() < s.smallTarget && s.main.Len() != 0 {
			s.evictMain()
			break
		}
		a := s.small.Remove(s.small.Front()).(*entry)
		if a.count > 1 {
			a.count = 0
			s.main.PushBack(a)
			if s.main.Len() > s.c-s.smallTarget {
				s.evictMain()
			}
			continue
		}
		s.remove(a.key)
		s.ghosts[a.key] = s.ghost.PushBack(a.key)
		if s.ghost.Len() > s.c-s.smallTarget {
			delete(s.ghosts, s.ghost.Remove(s.ghost.Front()).(uint64))
		}
	}
	e := &entry{key: k}
	if g := s.ghosts[k]; g != nil {
		s.ghost.Remove(g)
		delete(s.ghosts, k)
		s.main.PushBack(e)
	} else {
		s.small.PushBack(e)
	}
	s.items[k] = e
	return false
}
