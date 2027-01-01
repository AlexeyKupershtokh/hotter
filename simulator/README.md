# Hotter simulator

Open [the built page](../docs/simulator.html) locally in a modern browser. It includes all scripts, fonts and styles. Choose RU or EN, pick a workload, then use the walkthrough to inspect specific events. The pencil accepts up to 5,000 numeric keys. Hover over a block for an explanation, or click to pin it. Use the arrows beside the short slider to step through a request.

The initial view shows step 595 of the hot-key trace. Replay it to follow the key through seven stages. Use the short slider to scrub through one request and the lower slider to navigate the trace. Each row shows one partition. The purple outlines track counters of the most recently evicted key that is still absent. The animated substeps use a snapshot of the previous state. Totals and inspector tables report the completed request. The default configuration has four independent 12-slot partitions using Hotter, each with one FIFO slot, 384 two-bit counters and two 128-bin histories. The diagram shows both histories side by side. An orange outline marks the group receiving the completed interval. [Open History](https://alexeykupershtokh.github.io/hotter/simulator.html?view=history&lang=en) to compare both hit histograms and their tables. Select Smooth for the previous single-curve model with 16 counters per slot. The simulator explicitly selects four partitions to show partition skew. With 48 slots the Go constructor defaults to one partition. The teal threshold of five applies only to rendering.

Select **Why these blocks?** to see the problem each structure addresses. **Colors & keys** explains colors by area and the current workloadвЂ™s key families. In a scan, H identifies hot keys and B marks the one-off scan. The prefix stays with the numeric key and has no effect on hashing, admission or replay.

Each event button below the diagram pauses playback at the corresponding stage. The [halving event](https://alexeykupershtokh.github.io/hotter/simulator.html?scenario=cmsAge&lesson=3&event=halve&lang=en) isolates the division from the subsequent counter update. The [history event](https://alexeykupershtokh.github.io/hotter/simulator.html?scenario=decay&lesson=3&event=decay&lang=en) shows the old weights before the current interval is added.

## Walkthrough links

Use [CMS aging](https://alexeykupershtokh.github.io/hotter/simulator.html?scenario=cmsAge&lesson=3&lang=en), [history decay](https://alexeykupershtokh.github.io/hotter/simulator.html?scenario=decay&lesson=3&lang=en) or [age and rank](https://alexeykupershtokh.github.io/hotter/simulator.html?scenario=rankAge&lesson=3&lang=en) to jump to the relevant event. The frequency chart is computed from slot counts for display. Each partition shares a frequency sketch. Hotter fits two age curves. The [algorithm guide](../docs/guide.html) explains promotion, frequency updates and the relation to [EVA](https://www.cs.cmu.edu/~beckmann/publications/papers/2017.hpca.eva.pdf#page=5).

## Model boundaries

- `model.ts` implements the sequential `GetIfPresent` and `Set` on miss path in the standalone module. Keys and values are the same integer. Locks, concurrent loaders, invalidations, and arbitrary API mutations are outside this trace model.
- After 2C hits without an insertion in a Hotter partition of capacity C, the simulator records hits 1, 2, 18, 34 and so on per slot. A skipped model update is still a cache hit. The three aging lessons repeat requests as needed to reach the designated policy ticks. The one-in-eight counter used on stable write streams is outside this read-through trace.
- The initial 64-bit hash uses a reproducible seeded mix in place of randomized Go maphash. Routing, local mixing, packed sketch updates, epoch fitting, ranking and PCG sampling follow the Go implementation. The simulator displays all 128 age bins, including empty ones. Go allocates the observation arrays progressively. Both use 16-bit bucket heads and one-based chain indices.
- `traces.ts` tracks exact returns and a global equal-capacity LRU baseline separately from Hotter. The cache retains approximate frequencies after eviction. Collisions and aging affect those estimates.
- The seed controls hashing, victim draws and generated random workloads. The clock, refresh interval and aging period are local to each partition. The window, number of counters per slot and timing overrides are teaching controls.

## Live preview

Start the local preview with `npm run dev` in this directory after installing the dependencies. Open [the simulator](http://127.0.0.1:4173/) and keep the terminal running. Saving a TypeScript, CSS or HTML source rebuilds the page and reloads the preview. Ctrl+C stops the server.

## Build and test

Use Node.js 24 from this directory.

```sh
npm ci
npm run build
npm test
```

The build type-checks the TypeScript sources and emits `../docs/simulator.html`. The tests reproduce the 20 reference streams in `../testdata/streams.txt` using the injected hashes and random seeds from `../equivalence_test.go`. They also check the guided workloads, chains, occupancy, eviction history and deterministic rewind.
