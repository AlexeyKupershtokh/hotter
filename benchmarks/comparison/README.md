# Hit rate on 40 traces

This isolated module adds [Evict](https://github.com/floatdrop/evict/tree/v0.5.0) policies Evict/TinyLFU, Evict/S3-FIFO and SIEVE, [Fido](https://github.com/codeGROOVE-dev/fido/tree/v1.11.0) and [HashiCorp 2Q](https://github.com/hashicorp/golang-lru/tree/v2.0.7). It only measures hit rate. The module path lets Go reuse the internal Otter simulator adapters from the project's pinned checkout.

## Reproduce

To refresh all 11 online competitors while retaining Hotter and Optimal, follow the [reference replay instructions](../README.md#refresh-the-other-caches). The main run uses one observation per cell, eight concurrent processes and GOMAXPROCS=2 per process. Use a fresh RESULTS directory when changing versions or concurrency. The runner resumes existing cells without checking their build.

Short traces can be sensitive to scheduling. In ten additional sweeps of GLI, Ristretto v2.4.2 had a median hit rate of 44.92% when the eight capacities ran sequentially and 36.27% when they ran concurrently. Ten sequential sweeps of Mixed with SIEVE ranged from 8.94% to 21.44%. Each sweep averages the eight capacities. These diagnostic runs are excluded from the ranking. Repeat individual comparisons before attributing changes to a new version.

### Original extension study

From this directory use Python 3.11+, 64-bit Go 1.26+, curl and Git. The reference run used Go 1.27.5 on Windows amd64.

```sh
python -m pip install -r ../requirements.txt
python build.py
go test .
python datasets.py
python run.py original extra reserve
python report.py
```

The default output is `../../../results/hotter-comparison`. Set RESULTS to another directory for a fresh run. The runner resumes missing points in its three CSV files. JOBS controls the number of separate processes, each with GOMAXPROCS=2. Four is the default. Reduce it on memory-constrained hosts. This run used 9 for original, 8 for extra and 3 for reserve. The largest DS1 cells use several GB each.

The HTML is self-contained. For optional PNGs, a ZIP and browser checks, run `python preview.py` with Playwright for Python and Chrome installed. The CSV and HTML generator uses only the standard library. The gallery inherits styling and interactions from the project. Build uses a Go overlay generated under `../.work/comparison`. If maintaining dependencies use GOFLAGS=-overlay=../.work/comparison/overlay.json with go mod tidy after building.

## Reading the results

- The 31 original traces keep [the fixed grid](../grid.json). Eight archived series from `../../docs/data/{otter,extra}.csv` provide 1,984 cells. The five added libraries supply 1,240 new ones.
- The [nine additional streams](new.json) come from [CacheMon](https://github.com/cacheMon/cache_dataset) (CC BY 4.0). Each has 8 capacities and 13 fresh series, for 936 cells. ThinkAhead C2 and C3 are complete. The other seven use the first million requests. The trace manifest records URLs, SHA-256 hashes of the little-endian IDs, counts, distinct keys and exact capacities. Caches see only IDs, one entry per key. Capacities use 1, 2, 3, 5, 7, 10, 15 and 20 percent of distinct IDs rounded down.
- Each point starts cold, looks up the key and inserts on miss. Hits are validated against the stored value. The original adapters retain their own synchronization. Otter uses the simulator's synchronous executor. Optimal uses offline Belady with bypass. Sampling and random hashing may move results across runs.
- Every [workload family](weights.py) has weight 1. Its traces split that weight equally. Each trace averages all eight capacities. Subsets retain the global trace weights and divide by the sum of included weights. The strict win percentage uses the same weights. A strict win requires a higher hit rate than every other online implementation at the same point. Optimal is excluded. No tuning or selection by results.
- Fido can return additional keys in its [pending eviction ring](https://github.com/codeGROOVE-dev/fido/blob/v1.11.0/s3fifo.go#L429-L432). The main ranking uses its default Size setting. The separate 320-point sensitivity check uses the largest positive N with N + max(8, floor(N/768)) at most the requested capacity. Changing N also affects internal thresholds. The difference cannot be attributed solely to the ring.
- `all.csv` includes all 4,480 cells and their origin. Filter out Fido-limited for the main ranking. `by-trace.csv` and `summary.csv` hold the trace means and overall results. A negative end_size in the replay logs means the simulator adapter did not report a final size.
