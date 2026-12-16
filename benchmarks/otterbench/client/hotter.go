// Adapted from the Otter adapter at 4e6f497 (Apache-2.0) for standalone Hotter.
package client

import (
	"context"

	"github.com/AlexeyKupershtokh/hotter"
)

type Hotter[K comparable, V any] struct {
	client *hotter.Cache[K, V]
	loader hotter.Loader[K, V]
}

func (c *Hotter[K, V]) Init(capacity int) {
	c.client = hotter.Must(&hotter.Options[K, V]{MaximumSize: capacity, Policy: hotter.Hotter})
}

func (c *Hotter[K, V]) InitLoading(capacity int, load func(K) V) {
	c.Init(capacity)
	c.loader = hotter.LoaderFunc[K, V](func(_ context.Context, key K) (V, error) {
		return load(key), nil
	})
}

func (c *Hotter[K, V]) Name() string { return "hotter" }

func (c *Hotter[K, V]) Get(key K) (V, bool) {
	return c.client.GetIfPresent(key)
}

func (c *Hotter[K, V]) Load(key K) V {
	v, err := c.client.Get(context.Background(), key, c.loader)
	if err != nil {
		panic(err)
	}
	return v
}

func (c *Hotter[K, V]) Set(key K, value V) {
	c.client.Set(key, value)
}

func (c *Hotter[K, V]) Close() {
	c.client = nil
	c.loader = nil
}
