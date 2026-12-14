package main

import (
	"github.com/AlexeyKupershtokh/hotter"
	"github.com/codeGROOVE-dev/fido"
	"github.com/floatdrop/evict/s3fifo"
	"github.com/floatdrop/evict/sieve"
	"github.com/floatdrop/evict/tinylfu"
	lru "github.com/hashicorp/golang-lru/v2"
)

type sharedCache interface {
	GetIfPresent(uint64) (uint64, bool)
	Set(uint64, uint64) (uint64, bool)
	EstimatedSize() int
}

type TinyLFU struct{ *tinylfu.Cache[uint64, uint64] }

func (x TinyLFU) GetIfPresent(k uint64) (uint64, bool) { return x.Get(k) }
func (x TinyLFU) EstimatedSize() int                   { return x.Len() }
func (x TinyLFU) Set(k, v uint64) (uint64, bool)       { x.Cache.Set(k, v); return v, true }

type S3FIFO struct{ *s3fifo.Cache[uint64, uint64] }

func (x S3FIFO) GetIfPresent(k uint64) (uint64, bool) { return x.Get(k) }
func (x S3FIFO) EstimatedSize() int                   { return x.Len() }
func (x S3FIFO) Set(k, v uint64) (uint64, bool)       { x.Cache.Set(k, v); return v, true }

type SIEVE struct{ *sieve.Cache[uint64, uint64] }

func (x SIEVE) GetIfPresent(k uint64) (uint64, bool) { return x.Get(k) }
func (x SIEVE) EstimatedSize() int                   { return x.Len() }
func (x SIEVE) Set(k, v uint64) (uint64, bool)       { x.Cache.Set(k, v); return v, true }

type Fido struct{ *fido.Cache[uint64, uint64] }

func (x Fido) GetIfPresent(k uint64) (uint64, bool) { return x.Get(k) }
func (x Fido) EstimatedSize() int                   { return x.Len() }
func (x Fido) Set(k, v uint64) (uint64, bool)       { x.Cache.Set(k, v); return v, true }

type TwoQ struct {
	*lru.TwoQueueCache[uint64, uint64]
}

func (x TwoQ) GetIfPresent(k uint64) (uint64, bool) { return x.Get(k) }
func (x TwoQ) EstimatedSize() int                   { return x.Len() }
func (x TwoQ) Set(k, v uint64) (uint64, bool)       { x.Add(k, v); return v, true }
func candidate(p string, c int) sharedCache {
	switch p {
	case "Hotter":
		return hotter.Must(&hotter.Options[uint64, uint64]{MaximumSize: c})
	case "TinyLFU":
		return TinyLFU{tinylfu.New[uint64, uint64](c)}
	case "S3-FIFO":
		return S3FIFO{s3fifo.New[uint64, uint64](c)}
	case "SIEVE":
		return SIEVE{sieve.New[uint64, uint64](c)}
	case "Fido":
		return Fido{fido.New[uint64, uint64](fido.Size(c))}
	case "Fido-limited":
		n := c
		for n+max(8, n/768) > c {
			n--
		}
		if n <= 0 {
			panic("Fido reserve exceeds limit")
		}
		return candidate("Fido", n)
	case "2Q":
		x, err := lru.New2Q[uint64, uint64](c)
		if err != nil {
			panic(err)
		}
		return TwoQ{x}
	}
	panic(p)
}

func visit(cache sharedCache, k uint64) bool {
	if value, ok := cache.GetIfPresent(k); ok {
		if value != ^k {
			panic("incorrect hit payload")
		}
		return true
	}
	cache.Set(k, ^k)
	return false
}
