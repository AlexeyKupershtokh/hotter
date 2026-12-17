# Otter workload suite for standalone Hotter

[Throughput charts](https://alexeykupershtokh.github.io/hotter/performance.html#classic) · [Memory charts](https://alexeykupershtokh.github.io/hotter/performance.html#memory) · [Raw Go benchmarks](throughput/results/throughput.txt) · [Raw memory samples](memory/results/memory.txt)

The [standalone adapter](client/hotter.go) selects the default Hotter policy with the requested maximum entry count and automatic sharding. The separate `otter-hotter` series uses Otter’s storage and concurrency with its own Hotter eviction policy. The other ten series have separate raw [throughput](throughput/results/references.txt) and [memory](memory/results/references.txt) logs.

## Reproduce the measurements

From the Hotter repository root, use Python 3.11+, Git and 64-bit Go 1.26+. The reference run used Go 1.27.5 on Windows 11 amd64 with a Ryzen 5 5600 (6 cores, 12 hardware threads). Run on an idle machine. Each `run.py` command replaces only its own pair of logs. Skip either or both to reuse saved measurements.

```sh
git clone --branch feat/hotter-eviction https://github.com/AlexeyKupershtokh/otter.git ../otter-bench-source
python benchmarks/otterbench/run.py
python benchmarks/otterbench/run.py --references ../otter-bench-source
python benchmarks/otterbench/charts.py ../otter-bench-source
python benchmarks/site.py
```

If the fork is already available, pass its path to the scripts and skip the clone. The reference runner exports the pinned revision to a temporary directory and applies the versions in [lab/go.mod](../lab/go.mod) before building. The fork checkout stays untouched. [charts.py](charts.py) checks all 393 groups of eight rounds and 55 memory samples, then runs the fork’s two SVG generators with a wider chart and a color for standalone Hotter. All series are available as [throughput CSV](../../docs/otterbench/throughput.csv) and [memory CSV](../../docs/otterbench/memory.csv).

## Measurement details

- [Throughput](throughput/bench_test.go) uses Go RunParallel and eight workers. Each of eight rounds runs all five classic mixes with GOMAXPROCS 1, 2, 4 and 8, followed by eviction, large-cache and loading tests at 8. The tests use Go’s default one-second calibration target. Reader percentages assign goroutines. They need not match the proportions of completed operations.
- Keys and values are precomputed strings. The classic workload has 32,768 slots for 10,923 possible Zipfian keys. Eviction uses 8,192 slots for 32,768 possible keys, with Zipfian and uniform request streams. The large test preloads 1,048,576 keys into as many slots. Per-shard limits may cause misses even then. A plain read miss never inserts a key. Loading goes through Get with an immediate loader on the Zipfian eviction stream.
- Medians use reported ops/s. Min and max describe observed rounds. Hit percentages use reads only. The loading API returns a value on both paths, so that test has no read-hit counter. Random traces, scheduling and cache hash seeds vary across runs. Small differences should be treated cautiously.
- [Memory](memory/main.go) uses one process per capacity. It allocates 32-byte decimal strings before the baseline and stores each key as its own value. After every Set it performs ten lookups. The difference between two post-GC HeapAlloc snapshots excludes the preallocated string payloads and includes the live cache. The denominator counts keys still present. The fork’s MB label denotes MiB. This is separate from the uint64 per-capacity benchmark.
- Standalone Hotter has no expiration API. The throughput suite omits the expiration workload. The memory comparison includes the one-hour expiration cost for the reference caches only.

## Source

Adapted from [AlexeyKupershtokh/otter](https://github.com/AlexeyKupershtokh/otter/tree/4e6f497fd5b5fc10b02c36d75684aa8c24be3d1e/benchmarks), based on maypok86/otter. The adapted client, throughput and memory code is covered by the [Apache 2.0 license](LICENSE-otter). The Go module is separate so that the library keeps its standard-library-only dependency set.
