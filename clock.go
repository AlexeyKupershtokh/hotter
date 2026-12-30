package hotter

import (
	"sync"
	"sync/atomic"
	"time"
)

// CoarseClock samples monotonic time on one goroutine shared by any number
// of caches. Use NewCoarseClock to create one and Stop to release it.
// The zero value selects precise time. Do not copy a CoarseClock after use.
type CoarseClock struct {
	elapsed  int64 // atomic, negative after Stop
	origin   time.Time
	interval time.Duration
	stop     chan struct{}
	done     chan struct{}
	once     sync.Once
}

// NewCoarseClock samples time every interval. It panics if interval <= 0.
// Call Stop when the clock is no longer needed.
// Expiration can be observed late, especially if the goroutine is delayed.
// The interval is not a bound on staleness. Writes always use precise time.
func NewCoarseClock(interval time.Duration) *CoarseClock {
	t := time.NewTicker(interval)
	c := &CoarseClock{origin: time.Now(), interval: interval, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		for {
			select {
			case <-t.C:
				c.refresh(0)
			case <-c.stop:
				t.Stop()
				atomic.StoreInt64(&c.elapsed, -1)
				close(c.done)
				return
			}
		}
	}()
	return c
}

// A busy cache can help the ticker during periodic policy updates. Only
// publish if another update or Stop has not superseded this sample.
func (c *CoarseClock) refresh(minInterval time.Duration) {
	prev := atomic.LoadInt64(&c.elapsed)
	if prev < 0 {
		return
	}
	now := time.Since(c.origin)
	if now-time.Duration(prev) >= minInterval {
		atomic.CompareAndSwapInt64(&c.elapsed, prev, int64(now))
	}
}

// Stop releases the ticker and switches all caches using this clock to
// precise expiration checks. It is safe to call concurrently or repeatedly.
func (c *CoarseClock) Stop() {
	if c.stop != nil {
		c.once.Do(func() { close(c.stop) })
		<-c.done
	}
}
