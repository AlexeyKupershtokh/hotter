package hotter

import (
	"context"
	"errors"
)

// Loader retrieves the value associated with a missing key.
type Loader[K comparable, V any] interface {
	Load(context.Context, K) (V, error)
}

// LoaderFunc adapts a function to Loader.
type LoaderFunc[K comparable, V any] func(context.Context, K) (V, error)

func (fn LoaderFunc[K, V]) Load(ctx context.Context, k K) (V, error) { return fn(ctx, k) }

type flight[V any] struct {
	done  chan struct{}
	value V
	err   error
}

// ErrLoaderAborted is delivered to waiters when a loader panics or exits.
var ErrLoaderAborted = errors.New("hotter: loader aborted")

// Get coalesces concurrent misses for one key. The leader runs Load outside
// all locks using its context. Waiters can cancel their own wait. Failed
// loads are not cached. Concurrent Set and Invalidate take precedence over
// the eventual cache fill. A loader must not wait on its own flight.
func (c *Cache[K, V]) Get(ctx context.Context, k K, loader Loader[K, V]) (V, error) {
	var zero V
	if ctx == nil {
		panic("hotter: nil context")
	}
	ctxErr := ctx.Err()
	s, h := c.route(k)
	s.mu.Lock()
	if i := s.liveIndex(s.find(k, h)); i >= 0 {
		s.touch(i, h)
		v := s.values[i]
		s.mu.Unlock()
		return v, nil
	}
	if ctxErr != nil {
		s.mu.Unlock()
		return zero, ctxErr
	}
	if prev := s.loads[k]; prev != nil {
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case <-prev.done:
			return prev.value, prev.err
		}
	}
	if s.loads == nil {
		s.loads = make(map[K]*flight[V])
	}
	f := &flight[V]{done: make(chan struct{}), err: ErrLoaderAborted}
	s.loads[k] = f
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		defer close(f.done)
		if s.loads[k] == f {
			delete(s.loads, k)
			if f.err == nil {
				s.insert(k, h, f.value)
			}
		}
	}()
	f.value, f.err = loader.Load(ctx, k)
	return f.value, f.err
}
