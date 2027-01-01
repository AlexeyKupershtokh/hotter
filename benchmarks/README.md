# Reproducing Hotter benchmarks

Run commands from the repository root. The library has no third-party dependencies. Benchmark code and its dependencies live in separate modules. Use Python 3.11+ and 64-bit Go. The simulator module needs Go 1.26+ and Git. The original measurements used Windows amd64 and Go 1.27.5.

[Cache library versions](https://alexeykupershtokh.github.io/hotter/measurements.html#versions) · [Hit rates by trace](https://alexeykupershtokh.github.io/hotter/#trace-rates)

## Otter throughput and memory suite

[Run standalone Hotter or regenerate the comparison charts](otterbench/README.md). This suite uses string keys, Go parallel benchmarks and memory per retained entry. The commands below rebuild the shared [Speed and memory page](https://alexeykupershtokh.github.io/hotter/performance.html) from saved measurements.

### How to compare throughput

The [shared page](https://alexeykupershtokh.github.io/hotter/performance.html) shows millions of requests/s for the integer replay and millions of API calls/s for the string suite. The integer replay counts a lookup and its insertion on a miss as a single request. In the string suite, a worker does one type of operation. Only the loading test fills misses on behalf of a reader. Compare each pair of bars on its own scale.

The [protocol checks](https://alexeykupershtokh.github.io/hotter/performance.html#controls) are separate five-run snapshots at eight workers. The main runners leave these files unchanged.

- [Trace check](../docs/otterbench/trace-check.csv) uses the five real inputs from the integer benchmark and the same 128-request blocks. Each pass begins with a fresh cache warmed by lookup and insertion on miss. During measurement, `read` only looks up keys and `fill` also inserts after misses. Each repetition pools 4.5 million requests over the sum of `ticks_ns` across the five traces. The chart takes the median of these five rates.
- [Reader mix](../docs/otterbench/reader-mix.csv) uses the string benchmarks for Hotter and Otter. The `mix` test measures four readers and four writers. Actual read percentage is 100 times the sum of read hits and misses divided by the Go benchmark iteration count. The `balanced` test alternates reads and writes per worker. The `shuffled` test uses a repeating 65,536-operation pattern with 128 reads and 128 writes per shuffled block of 256. The final block can be partial. Read percentages and throughput use separate medians. Ordering, scheduling and random seeds also vary across runs.

## Compare 3C and 4C at full capacity

From the `benchmarks` module, run the public API benchmark with one and eight workers.

```sh
go test ./buckets -run '^$' -bench '^BenchmarkFullCache$' -benchtime=800000x '-cpu=1,8' -count=5
```

Each run fills the cache with twice its capacity in distinct keys and verifies full occupancy. Four scans enable shared reads and consume the initial samples. The timed inputs are uniform resident keys, absent keys without insertion, or a uniform working set twice the capacity with insertion on miss. The benchmark reports time per request and the percentage of hits. The fixed iteration count keeps each worker within one pass over the generated keys. Independent caches use independent hash seeds, so compare distributions across runs.

## Refresh only Hotter memory

Both suites measure standalone Hotter with expiration disabled and with a one-hour write TTL using the default precise clock. The integer test reports bytes per configured slot. Its saved Otter reference has expiration disabled. The string test reports bytes per retained entry. Its reference caches use one-hour expiration. The published Hotter memory refresh used `GOMAXPROCS=1`. Set it in the environment for this run only.

Use a fresh output directory and the [pinned Otter fork](otterbench/README.md) for SVG generation. These commands preserve all saved timing, hit-rate and reference cache samples.

```sh
python benchmarks/replay.py memory --hotter-only --output benchmarks/.work/heap
python benchmarks/otterbench/run.py --memory-only
python benchmarks/otterbench/charts.py ../otter-bench-source --memory-only
python benchmarks/site.py --run benchmarks/.work/heap --out benchmarks/.work/heap-site
```

Review the preview and copy only `benchmarks/.work/heap-site/data/heap.csv` into `docs/data/`. The string memory CSV and SVGs are written directly to `docs/otterbench/`. Run `python benchmarks/site.py` to rebuild the published pages.

### Measure shared read counters

Run `go run benchmarks/cmd/sharedmemory/main.go` from the repository root to reproduce the [shared read measurements](cmd/sharedmemory/results.csv). The command sets GOMAXPROCS to 1. It measures the same uint64 cache twice, after inserting twice its capacity in unique keys and after two complete scans of the resident set. A full partition with C slots receives 2C successful lookups in the scans, activating its shared read counters. Both sizes are HeapAlloc deltas from before construction after two garbage collections. Divide each delta by capacity for bytes per slot. There are five repetitions with TTL disabled and five with a precise one-hour write TTL. This is a separate workload from the randomized integer benchmark above.

Use `-buckets` to compare the same capacities with different numbers of hash buckets per slot. The [3C baseline](cmd/sharedmemory/results.csv) and [4C results](cmd/sharedmemory/results-4c.csv) were measured at [28b41ef](https://github.com/AlexeyKupershtokh/hotter/commit/28b41ef69131eac617c2f36dc5903b68dbe73513) with Go 1.27.5 on Windows amd64. The allocator rounds each partition's bucket array separately, so the observed difference can vary from the nominal two bytes per slot.

```sh
go run benchmarks/cmd/sharedmemory/main.go -buckets 3 > heap-3c.csv
go run benchmarks/cmd/sharedmemory/main.go -buckets 4 > heap-4c.csv
```

## Rebuild the site from saved measurements

```sh
python benchmarks/site.py
python -m http.server 8000 --directory docs --bind 127.0.0.1
```

Open [the local site](http://127.0.0.1:8000/). The generator needs only the Python standard library. The six main pages work offline. Keep the CSV and SVG downloads alongside them. The previous otterbench.html address forwards to performance.html. Commit regenerated files under `docs/` to update GitHub Pages. CI checks for a clean rebuild.

## Run a small experiment

For the repeated-batch check, run `go run benchmarks/cmd/batches/main.go` from the repository root. Each of five runs starts with 8,192 empty slots and reads 524,288 keys. The client scans a batch in order twice or three times before moving to disjoint keys. With 1,000 passes the trace ends while still cycling through the same 10,240 keys. The [saved samples](cmd/batches/results.csv) use independent random seeds. These synthetic streams are separate from the 40-trace ranking.

```sh
python benchmarks/replay.py quick --output benchmarks/.work/zipf
python benchmarks/site.py --run benchmarks/.work/zipf --out benchmarks/.work/preview
```

Open `benchmarks/.work/preview/otter.html#zipf`. This refreshes the eight displayed Hotter points for Zipf in a local copy. No external trace or Python package is needed. Use a new output directory for each run. Each chart uses the published rows for cells outside the selected replay.

## Replay the comparisons

Install curl, Git, Go 1.26+ and the pinned Python dependencies in a virtual environment. For example, with [uv](https://docs.astral.sh/uv/), prefix the commands below with `uv run --python 3.12 --with-requirements benchmarks/requirements.txt` or activate a Python 3.12 environment first.

```sh
python -m pip install -r benchmarks/requirements.txt
python benchmarks/replay.py compare --traces gli,loop --output benchmarks/.work/small
python benchmarks/replay.py all --jobs 3 --output benchmarks/.work/full
python benchmarks/site.py --run benchmarks/.work/full --out benchmarks/.work/full-site
```

To refresh Hotter alone in the integer benchmarks, run `python benchmarks/replay.py speed --hotter-only --output benchmarks/.work/speed` or use `memory` with a separate output directory. Preview with `python benchmarks/site.py --run benchmarks/.work/speed --out benchmarks/.work/speed-site`. The generator checks that every Hotter measurement is present and keeps the saved Otter rows.

| Suite | Measurements |
| --- | --- |
| `quick` | Generated Zipf, 8 capacities |
| `api` | Public Hotter API across the original 31 workloads |
| `compare` | Hotter, Otter, Theine, Ristretto, Sturdyc, ARC, LRU and offline Optimal |
| `speed` | Throughput and separate sampled latency passes with 1, 2, 4, 8 and 12 workers |
| `memory` | Five retained heap measurements per size for Hotter, Hotter TTL and Otter |
| `all` | The original 1,984 hit ratios, speed and memory |
| `all --hotter-only` | Standalone Hotter on all 40 traces at eight capacities, speed, latency and memory |
| `all --otter-only` | Otter speed, latency and memory on integer keys |

To refresh only Hotter across both benchmark protocols, run these commands from the repository root. Use the pinned Otter fork checkout described in [the string benchmark instructions](otterbench/README.md) for the chart generator. No other cache is timed.

```sh
python benchmarks/replay.py all --hotter-only --jobs 4 --output benchmarks/.work/hotter-all
python benchmarks/otterbench/run.py
python benchmarks/otterbench/charts.py ../otter-bench-source
python benchmarks/site.py --run benchmarks/.work/hotter-all --out benchmarks/.work/hotter-preview
```

The integer preview overlays the new Hotter rows on the saved comparisons. The string chart generator writes directly to `docs/otterbench/` using the saved logs for both groups.

### Refresh the other caches

Use a new output directory. Run the commands in order so trace replays and timed runs do not compete for CPU. The hit-rate runner uses the versions in [comparison/go.mod](comparison/go.mod). The timing and memory suites use [lab/go.mod](lab/go.mod). The [Otter fork](otterbench/README.md) provides the string benchmarks and both Otter variants.

```sh
python benchmarks/comparison/build.py
python benchmarks/replay.py all --otter-only --output benchmarks/.work/references
RESULTS=benchmarks/.work/references JOBS=8 python benchmarks/comparison/run.py references reserve
python benchmarks/otterbench/run.py --references ../otter-bench-source
python benchmarks/otterbench/charts.py ../otter-bench-source
python benchmarks/site.py --run benchmarks/.work/references --out benchmarks/.work/reference-site
```

The preview replaces 3,520 hit rates (11 online policies × 40 traces × 8 capacities), Otter timings and heap measurements. It preserves standalone Hotter and offline Optimal. The 320 Fido reserve checks stay in `reserve.csv` outside the ranking. To refresh the published data, copy the five CSVs from the preview's `data/` into `docs/data/` and run `python benchmarks/site.py`.

Use `--traces` with `api` or `compare` to select IDs in [grid.json](grid.json). Full runs process billions of events. Allow several GB of RAM and disk space and substantial time. Use `--jobs 1` to limit parallel replays. Avoid background load when measuring timing. The input cache is in `benchmarks/.work/data`. SHA-256 checks cover decoded little-endian uint64 IDs. Upstream changes and unavailable sources fail the run rather than substituting another trace.

## Extend the hit-rate comparison

The original `all` suite covers 31 traces and eight series. The [comparison runner](comparison/README.md) adds five libraries to those 31 traces and runs all 13 series on [nine more streams](comparison/new.json). Together they give 4,160 points. The separate Fido reserve check stays outside the main tables.

After the comparison run, use `python benchmarks/site.py --run ../results/hotter-comparison --out benchmarks/.work/extended` from the repository root. To update just the hit-rate snapshot, copy `otter.csv` and `extra.csv` from the preview's data folder into `docs/data/` and rebuild the site.

## Reading the results

The single hit-rate ranking gives each [workload family](comparison/weights.py) total weight 1. Every trace in a family of size N receives weight 1/N. Each trace averages its eight cold runs. The overall score averages the 25 family means. Subsets keep the global weights and divide by the sum of the included trace weights. The gap to Optimal uses unrounded scores. Changing the weights only requires rebuilding the site from CSV.

- [Public API](cmd/hitrate/main.go) uses GetIfPresent then Set on a miss. Hotter uses its default policy with two return curves, 32 two-bit counters per slot and per-key sampling during stable periods. Hit ratios count all hits returned by the API, including those not sampled by the model. The initial state is empty. Hash seeds and victim sampling are randomized. Each point is one observation and exact reproduction of the ratios is not expected.
- [Inputs](inputs/) pin trace IDs, lengths, unique counts and checksums. The nine primary grids follow [Otter](https://github.com/maypok86/otter/tree/d280b153f762a84d38d6de9976dfbb33632eb008/benchmarks/simulator). Zipf uses seed 1. Corda and LOOP also appear separately. Additional grids use 1, 2, 3, 5, 7, 10, 15 and 20% of unique keys rounded down. The 31 additional workloads use eleven complete inputs and twenty first-million prefixes. Inputs include [libCacheSim](https://github.com/1a1a11a/libCacheSim/tree/9fb64effd98517b3939f64b1da806be0ade518fa/data) and [CacheMon](https://github.com/cacheMon/cache_dataset) (CC BY 4.0). Only object IDs are decoded. Sizes and future-use hints are discarded.
- The isolated [lab](lab) uses Otter’s simulator import prefix to run its internal adapters unchanged from the pinned checkout. It is local to this benchmark and is not published as an Otter module. The offline optimal policy can bypass insertion. The default Otter executor is used for speed and heap, a synchronous one for hit ratios.
- [Scaling code](lab/scaling_test.go) checks returned values. Each worker count has four timing repetitions. Latency is probed on one request per 16 in separate passes. For Windows amd64 the benchmark clock requires an invariant, synchronized TSC. Other platforms use Go monotonic time. The memory test compares HeapAlloc after two GCs before and after filling a fresh cache, with the cache kept live. This excludes separately allocated payload buffers.

## Publish a fresh run

The five [published CSV files](../docs/data/) are the inputs for the charts. The generator checks the trace lengths, capacities, series and hit counts. Running with `--run` replaces measured points in a separate preview and retains the published data for everything else. Speed and heap results must cover the entire grid for each measured cache.

After reviewing a full run, copy the five CSVs from `benchmarks/.work/full-site/data/` to `docs/data/`, update the hardware and Go version in [site.py](site.py) and run `python benchmarks/site.py`. Commit the updated files. GitHub Pages serves `docs/` from the main branch.
