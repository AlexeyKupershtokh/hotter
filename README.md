# Hotter

**Keep your hot data hotter.**

Created by [Alexey Kupershtokh](https://github.com/AlexeyKupershtokh) · Inspired by [Otter](https://github.com/maypok86/otter)

Hotter is a bounded, concurrent in-memory cache for Go. It adapts to changing access patterns by learning how long keys take to return. Each partition stores keys and values in fixed arrays. During sustained reads, callers can look up keys in parallel and the eviction model learns from a sample of hits per key. The library uses only the Go standard library.

[Documentation](https://alexeykupershtokh.github.io/hotter/) · [How Hotter works](https://alexeykupershtokh.github.io/hotter/guide.html) · [Go reference](https://pkg.go.dev/github.com/AlexeyKupershtokh/hotter) · [Benchmarks](benchmarks/README.md)

## Install

Go 1.24 or newer on a 64-bit platform.

```sh
go get github.com/AlexeyKupershtokh/hotter@main
```

## Usage

```go
package main

import (
    "context"
    "fmt"

    "github.com/AlexeyKupershtokh/hotter"
)

func main() {
    c := hotter.Must(&hotter.Options[string, int]{MaximumSize: 10_000})
    c.Set("visits", 41)
    c.ComputeIfPresent("visits", func(v int) (int, hotter.ComputeOp) {
        return v + 1, hotter.WriteOp
    })
    fmt.Println(c.GetIfPresent("visits")) // 42 true

    loader := hotter.LoaderFunc[string, int](func(ctx context.Context, key string) (int, error) {
        return 7, nil
    })
    fmt.Println(c.Get(context.Background(), "users", loader)) // 7 <nil>
    c.Invalidate("visits")
}
```

Use `hotter.New` for an error instead of a panic on invalid options. Use `GetEntryQuietly` to look up a key without recording a hit. Concurrent calls to `Get` for a missing key share a load. The loader runs outside the lock using the first caller’s context. Individual waiters can cancel. Failed loads are never cached.

### Optional expiration

Set `TTL` to limit how long each value stays visible after a write. This example uses the standard library's `time` package.

```go
c := hotter.Must(&hotter.Options[string, int]{
    MaximumSize: 10_000,
    TTL:         5 * time.Minute,
})
c.Set("visits", 41)
```

All five policies support expiration. A successful insertion, replacement, load or `WriteOp` starts a new lifetime. Reads, `CancelOp` and `SetIfAbsent` on a live key leave it unchanged. An expired key behaves like a missing key, so `Get` can load it again. Each iterator takes a fresh snapshot of live values per partition.

Expired slots may retain references and count toward `EstimatedSize` until reclaimed. Call `c.CleanUp()` to release them explicitly. It scans one partition at a time and returns the number removed. Hotter runs no background cleanup task.

The default `TTL: 0` disables expiration and avoids both timestamp storage and clock reads. A negative TTL is invalid.

By default each expiration check reads monotonic time directly. If late expiration is acceptable, share a sampled clock across caches to reduce the cost of reads.

```go
clock := hotter.NewCoarseClock(time.Millisecond)
defer clock.Stop()

c := hotter.Must(&hotter.Options[string, int]{
    MaximumSize: 10_000,
    TTL:         5 * time.Minute,
    Clock:       clock,
})
c.Set("visits", 41)
```

Each clock runs one goroutine. Busy partitions also refresh a delayed sample during periodic policy updates. Writes still record the actual write time. Lookups, conditional updates, iterators and `CleanUp` use the latest sample. A delayed timer can keep a value visible past its TTL for longer than the sampling interval. Use the default clock for strict expiration. Calling `Stop` switches all attached caches back to precise checks.

## How it works

New keys enter a short FIFO window. When a key leaves the window, Hotter compares it with a sample of resident keys. The score combines recent frequency with an estimate of how many hits a slot can earn while waiting.

The default policy, `hotter.Hotter`, learns separate return patterns for new entries and entries that have already been reused after a gap. A burst of immediate hits can raise the frequency estimate without moving an entry to the second group. This grouping builds on the reuse classes in [EVA (HPCA 2017)](https://www.cs.cmu.edu/~beckmann/publications/papers/2017.hpca.eva.pdf#page=5).

When keys tend to return after similar long intervals, Hotter gives residents more time to survive the gap. If a few very frequent keys dominate the hits, it relaxes that protection so new keys can compete. Hotter also uses the two interval histories to recognize repeated batches. When most returns look like another pass over a batch, it temporarily drops the extra protection so the next batch can enter. It rechecks at each history update. This happens automatically with just `MaximumSize` set.

Hotter automatically switches to shared reads after `2C` successful `GetIfPresent` calls in a partition with `C` slots and no mapping changes. It counts every hit separately for each key, recording the first two and then every sixteenth in the model. A write closes the shared read phase before changing data. Other stable workloads can also sample hits. Sampling affects eviction estimates and the model clock. All lookups still compare full keys and respect the configured expiration settings.

The [algorithm guide](https://alexeykupershtokh.github.io/hotter/guide.html) walks through the storage layout, the scoring equations and the research behind them, including TinyLFU, the Gittins index, LHD and S3-FIFO.

## Trade-offs

- The capacity bounds entries. Slots are allocated up front. Memory for pointed-to values and pending loads is additional. There is no weighted eviction or background refresh.
- With `Shards: 0`, `New` picks the partition count once from `MaximumSize`. Small caches use one partition up to 2,047 slots, two at 2,048 and three at 3,072. The count grows more slowly for larger caches. Each partition holds at most 65,535 slots. For all policies, an explicit `Shards` value must be between `ceil(MaximumSize / 65535)` and `MaximumSize`, inclusive. `New` returns an error for an invalid count.
- `BucketsPerSlot` controls the size of the hash index. Zero uses 3 buckets per slot for Hotter and 1 for every other policy. Set `BucketsPerSlot: 4` to shorten collision chains at a cost of 2 extra bytes per slot over the Hotter default before allocator rounding. `New` sizes the index once. The setting leaves capacity and the eviction policy unchanged.
- For uint64 keys and values, the default policy initially reserves about 38.125 bytes per slot in arrays before rounding, plus the interval model per partition. The slot arrays include 8 bytes of two-bit sketch counters, 6 bytes of bucket heads and one bit to skip redundant sketch probes. Sampling progress fits in the slot. Bucket heads and chain links use one-based uint16 indices with zero marking the end of a chain. Enabling TTL adds 8 bytes per slot for the write time. Set `Policy: hotter.Smooth` for the previous single-curve policy with 16 two-bit counters per slot (4 bytes).
- On the first transition to shared reads, Hotter allocates a 4-byte atomic counter per slot of that partition. The interval model keeps a 1 KiB score table and two growing histograms, up to 4 KiB total before rounding. An unusually long return interval can extend the histograms. These allocations happen under the partition lock. Both buffers are retained for reuse across writes and `InvalidateAll`. Allow 42.125 bytes per slot plus up to 4 KiB per partition, partition metadata, allocator rounding, and any optional TTL data when sizing a warmed cache.
- Independent partitions allow concurrent updates. Uneven traffic can leave space unused. Readers of a hot key contend on its counter. Writers wait for active shared readers in their partition.
- Compute callbacks run under a lock. Keep them short and never re-enter this cache. Values are copied like Go map values. Synchronize mutations of shared objects yourself.
- Keys must compare equal to themselves. Floating-point NaNs are unsupported. Iterators snapshot one partition at a time.

## Measurements

[Otter benchmark suite](https://alexeykupershtokh.github.io/hotter/performance.html#classic) · [Memory per retained entry](https://alexeykupershtokh.github.io/hotter/performance.html#memory) · [Run standalone Hotter](benchmarks/otterbench/README.md)

[Otter's nine trace configurations](https://alexeykupershtokh.github.io/hotter/otter.html) · [31 additional workloads](https://alexeykupershtokh.github.io/hotter/extra.html) · [Throughput, latency and memory](https://alexeykupershtokh.github.io/hotter/performance.html) · [Raw results](https://alexeykupershtokh.github.io/hotter/measurements.html)

The charts use the default Hotter policy. Hit rates were measured with expiration disabled. Memory results show both the default with expiration disabled and a one-hour write TTL with precise checks. Throughput and latency come from an earlier run with expiration disabled. See the [measured versions](https://alexeykupershtokh.github.io/hotter/measurements.html#versions) for each series. The charts include workloads where Otter wins. Download a chart as SVG, inspect the CSV, or [rebuild the entire site locally](benchmarks/README.md).

```sh
go test ./...
go test -race ./...
go vet ./...
python benchmarks/site.py
```

## License

[Apache License 2.0](LICENSE). Benchmark inputs and third-party libraries retain their own licenses.
