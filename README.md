# Hotter

**Keep your hot data hotter.**

Inspired by the brilliant [Otter](https://github.com/maypok86/otter) library by Alexey Mayshev and contributors.

Hotter is a bounded, concurrent in-memory cache for Go. It adapts to changing access patterns by learning how long keys take to return. Each partition stores keys and values in fixed arrays and updates its eviction model synchronously. The library uses only the Go standard library.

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

## How it works

New keys enter a short FIFO window. When a key leaves the window, Hotter compares it with a sample of resident keys. The score combines recent frequency with an estimate of how many hits a slot can earn while waiting.

When keys tend to return after similar long intervals, Hotter gives residents more time to survive the gap. If a few very frequent keys dominate the hits, it relaxes that protection so new keys can compete. This happens automatically with just `MaximumSize` set.

The [algorithm guide](https://alexeykupershtokh.github.io/hotter/guide.html) walks through the storage layout, the scoring equations and the research behind them, including TinyLFU, the Gittins index, LHD and S3-FIFO.

## Trade-offs

- The capacity bounds entries. Slots are allocated up front. Memory for pointed-to values and pending loads is additional. There is no TTL, weighted eviction or background refresh.
- The default Smooth policy uses 16 two-bit sketch counters per slot (4 bytes). A smaller sketch saves memory but can overestimate frequency more often. The cache always respects `MaximumSize`. To use the savings for more entries, raise this limit explicitly.
- Independent partitions allow concurrent updates. Uneven traffic can leave space unused, and a hot key can serialize readers.
- Compute callbacks run under a lock. Keep them short and never re-enter this cache. Values are copied like Go map values. Synchronize mutations of shared objects yourself.
- Keys must compare equal to themselves. Floating-point NaNs are unsupported. Iterators snapshot one partition at a time.

## Measurements

[Otter's nine trace configurations](https://alexeykupershtokh.github.io/hotter/otter.html) · [31 additional workloads](https://alexeykupershtokh.github.io/hotter/extra.html) · [Throughput, latency and memory](https://alexeykupershtokh.github.io/hotter/performance.html) · [Raw results](https://alexeykupershtokh.github.io/hotter/measurements.html)

The hit-rate and heap measurements use the default Smooth policy with 16 counters per slot. The timing charts use the previous 32-counter default. The charts include workloads where Otter wins. Download a chart as SVG, inspect the CSV, or [rebuild the entire site locally](benchmarks/README.md).

```sh
go test ./...
go test -race ./...
go vet ./...
python benchmarks/site.py
```

## License

[Apache License 2.0](LICENSE). Benchmark inputs and third-party libraries retain their own licenses.
