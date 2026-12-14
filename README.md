# Hotter

**Keep your hot data hotter.**

Inspired by the brilliant [Otter](https://github.com/maypok86/otter) library by Alexey Mayshev and contributors.

Hotter is a bounded, concurrent in-memory cache for Go. It uses WaitRank to weigh how often a key has been useful against the cost of waiting for its next hit. Each shard stores keys and values in fixed arrays and updates its eviction model synchronously. The library uses only the Go standard library.

[Documentation](https://alexeykupershtokh.github.io/hotter/) · [WaitRank explained](https://alexeykupershtokh.github.io/hotter/guide.html) · [Go reference](https://pkg.go.dev/github.com/AlexeyKupershtokh/hotter) · [Benchmarks](benchmarks/README.md)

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

## Choosing a policy

| Policy | How it works |
| --- | --- |
| `hotter.LitePlus` (default) | A small FIFO window, two-bit frequency sketch, per-entry evidence and sampled eviction. |
| `hotter.Smooth` | Continuously adjusts protection using the concentration of long reuse intervals and frequency saturation. |
| `hotter.Adaptive` | Switches protection on or off based on the interval histogram. |
| `hotter.WaitRankV2` | Wider frequency counters and timestamps, with independent victim samples. |

```go
c := hotter.Must(&hotter.Options[uint64, string]{
    MaximumSize: 100_000,
    Policy:      hotter.Smooth,
    Shards:      1, // one eviction region, useful when comparing policies
})
```

The [algorithm guide](https://alexeykupershtokh.github.io/hotter/guide.html) walks through the storage layout, the scoring equations and the research behind them, including TinyLFU, the Gittins index, LHD and S3-FIFO.

## Trade-offs

- The capacity bounds entries. Slots are allocated up front. Memory for pointed-to values and pending loads is additional. There is no TTL, weighted eviction or background refresh.
- The default shard count is one per 1,024 slots rounded down, between 1 and 64. Each shard has a mutex and its own admission model. A full shard can evict while another has free space. A very hot key can serialize readers.
- Compute callbacks run under the shard lock. Keep them short and never re-enter this cache. Values are copied like Go map values. Synchronize mutations of shared objects yourself.
- Keys must compare equal to themselves. Floating-point NaNs are unsupported. Each shard holds at most 2²⁸ − 1 entries. Iterators snapshot one shard at a time.

## Measurements

[Otter's nine trace configurations](https://alexeykupershtokh.github.io/hotter/otter.html) · [22 additional workloads](https://alexeykupershtokh.github.io/hotter/extra.html) · [Throughput, latency and memory](https://alexeykupershtokh.github.io/hotter/performance.html) · [Raw results](https://alexeykupershtokh.github.io/hotter/measurements.html)

The charts separate public library calls from single-threaded policy simulations. They include workloads where Otter wins. Download a chart as SVG, inspect the CSV, or [rebuild the entire site locally](benchmarks/README.md).

```sh
go test ./...
go test -race ./...
go vet ./...
python benchmarks/site.py
```

## License

[Apache License 2.0](LICENSE). Benchmark inputs and third-party libraries retain their own licenses.
