"""Generate the static Pages site from measured hits, durations and heap deltas."""

import argparse
import csv
import json
import math
import re
from collections import defaultdict
from pathlib import Path
from statistics import median

from otterbench.view import report as otter_report
from comparison.weights import (
    FAMILIES, WEIGHT, hit_fraction, hit_rate, percent, row_heat, validate_families,
)

base = Path(__file__).resolve().parent
repo = "https://github.com/AlexeyKupershtokh/hotter"
revision = "d280b153f762a84d38d6de9976dfbb33632eb008"
cli = argparse.ArgumentParser(description=__doc__)
cli.add_argument("--out", type=Path, default=base.parent / "docs")
cli.add_argument(
    "--run", type=Path, help="Overlay new complete cells on the published data in a separate site"
)
args = cli.parse_args()
out = args.out.resolve()
source = base.parent / "docs" / "data"
if args.run and out == base.parent / "docs":
    cli.error("use --out with --run to keep the original snapshot")
out.mkdir(parents=True, exist_ok=True)
data = out / "data"
data.mkdir(exist_ok=True)
changes = {}
(out / ".nojekyll").touch()
grid = json.loads((base / "grid.json").read_text())


def rows(f):
    if f in changes:
        return changes[f]
    return load_csv(source / f)


def write(f, records):
    with (data / f).open("w", newline="", encoding="utf-8") as file:
        w = csv.DictWriter(file, fieldnames=records[0], lineterminator="\n")
        w.writeheader()
        w.writerows(records)


def load_csv(path):
    with path.open(newline="", encoding="utf-8") as file:
        return list(csv.DictReader(file))


lines = {"Otter": "#5470c6", "Hotter": "#df4f16"}
extended = args.run and (args.run / "original.csv").is_file()
if extended and not (args.run / "extra.csv").is_file():
    cli.error("the comparison run also needs extra.csv")
if args.run and not extended and not any(
    (args.run / f).is_file() for f in ("hotter.csv", "baseline.csv", "references.csv", "scaling.csv", "heap.csv")
):
    cli.error("no replay results found in --run")
if args.run and (args.run / "scaling.csv").exists() != (args.run / "pooled.csv").exists():
    cli.error("a speed run must include scaling.csv and pooled.csv together")
for f, count in [("scaling.csv", 640), ("pooled.csv", 40), ("heap.csv", 30)]:
    key_fields = {
        "scaling.csv": ("trace", "workers", "pass"),
        "pooled.csv": ("workers",),
        "heap.csv": ("capacity",),
    }
    def cell(r):
        return tuple(r[field] for field in ("policy", "rep", *key_fields[f]))

    if args.run and (args.run / f).exists():
        fresh = load_csv(args.run / f)
        measured = {r["policy"] for r in fresh}
        if measured in ({"Hotter"}, {"Otter"}):
            saved = rows(f)
            updated = {cell(r): r for r in fresh}
            if len(updated) != len(fresh) or updated.keys() != {cell(r) for r in saved if r["policy"] in measured}:
                raise ValueError(f"Incomplete {next(iter(measured))} results in {f}")
            fresh = [updated.get(cell(r), r) for r in saved]
        changes[f] = fresh
    records = rows(f)
    keys = {cell(r) for r in records}
    if (
        len(records) != count
        or len(keys) != count
        or set(r["policy"] for r in records) != set(lines)
    ):
        raise ValueError(f"Incomplete performance results in {f}")
    if data != source:
        write(f, records)

links = {
    "index": "Overview",
    "guide": "How it works",
    "otter": "Otter traces",
    "extra": "More traces",
    "performance": "Speed & memory",
    "measurements": "All runs",
}


def page(key, body, script=""):
    title = "Hotter Cache" if key == "index" else f"Hotter Cache · {links[key]}"
    nav = "".join(
        f'<a class="{"active" if key == slug else ""}" href="{slug}.html">{title}</a>'
        for slug, title in links.items()
    )
    notice = (
        '<p class="strap">Local replay · New measurements over the published reference data</p>'
        if args.run
        else ""
    )
    result = f'''<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{title}</title><style>{(base / "base.css").read_text(encoding="utf-8")}</style></head>
<body><main><div class="top"><a class="brand" href="index.html">Hotter Cache</a>{nav}<a href="{repo}">GitHub ↗</a></div>
{notice}{body}
<footer>Hotter · Apache-2.0 &nbsp; / &nbsp; <a href="measurements.html#versions">Library versions</a> &nbsp; / &nbsp; <a href="{repo}/tree/main/benchmarks">Reproduce the measurements</a> &nbsp; / &nbsp; <a href="https://github.com/maypok86/otter">Inspired by Otter</a></footer>
</main>''' + (script or "</body></html>")
    (out / (key + ".html")).write_text(result, encoding="utf-8", newline="\n")


def table(head, body, *, heat=None):
    def cell(i, j, value):
        if heat is None or (i, j) not in heat:
            return f"<td>{value}</td>"
        rank, level, gap = heat[i, j]
        shade = "heat cool" if level > .5 else "heat"
        return (
            f'<td class="{shade}" data-rank="{rank}" '
            f'title="{head[j]} · Rank {rank} · Gap {percent(gap):.6f} pp" '
            f'style="--level:{float(level):.6f}">{value}</td>'
        )

    table_class = ' class="heatmap"' if heat is not None else ""
    return (
        f'<div class="scroll"><table{table_class}><thead><tr>'
        + "".join(f"<th>{x}</th>" for x in head)
        + "</tr></thead><tbody>"
        + "".join(
            "<tr>" + "".join(cell(i, j, x) for j, x in enumerate(row)) + "</tr>"
            for i, row in enumerate(body)
        )
        + "</tbody></table></div>"
    )


main = "zipf s3 ds1 p8 gli oltp scarab mixed p3".split()
more = [t for t in grid if t not in main]
if set(grid) != set(main + more):
    raise ValueError("trace set mismatch")
names = dict(zip(main, "Zipf S3 DS1 P8 Glimpse OLTP Scarab Mixed P3".split()))
names.update(
    dict(
        zip(
            more,
            [
                "Alibaba 119",
                "Tencent 10011",
                "CloudPhysics W87",
                "Twitter 10",
                "Meta CDN",
                "Meta KV",
                "MSR proj1",
                "Meta Storage 3",
                "MSR prn1",
                "MSR proj0",
                "Meta Storage 2",
                "Wikipedia U",
                "Tencent Photo 2",
                "MSR hm0",
                "MSR prn0",
                "Meta Storage 1",
                "Wikipedia T",
                "Tencent Photo 1",
                "Twitter 52",
                "CloudPhysics IO",
                "Corda",
                "LOOP",
            ],
        )
    )
)
extents = {t: grid[t]["extent"] for t in more}
original = main + more
additional = json.loads((base / "comparison" / "new.json").read_text(encoding="utf-8"))
if grid.keys() & additional.keys():
    raise ValueError("Duplicate trace ID")
for t, spec in additional.items():
    names[t] = spec["name"]
    extents[t] = "prefix" if spec["requests"] == 1_000_000 else "full"
grid.update(additional)
validate_families(grid)
groups = [
    ("Otter grid (9)", main),
    ("Additional traces (22)", more),
    ("Extended grid (9)", list(additional)),
    ("All 40", list(grid)),
]
more = more + list(additional)
series = "otter theine ristretto sturdyc arc lru optimal tinylfu s3-fifo sieve fido 2q Hotter".split()
colors = dict(zip(series, "5470c6 91cc75 fac858 ee6666 ea7ccc 9a60b4 6e7074 00827e 0062a1 855320 bd1668 394650 e14b0c".split()))
labels = {
    "otter": "Otter",
    "theine": "Theine",
    "ristretto": "Ristretto",
    "sturdyc": "Sturdyc",
    "arc": "ARC",
    "lru": "LRU",
    "optimal": "Optimal",
    "tinylfu": "Evict/TinyLFU",
    "s3-fifo": "Evict/S3-FIFO",
    "sieve": "SIEVE",
    "fido": "Fido",
    "2q": "2Q",
}


policy_ids = {name: key for key, name in labels.items()}
notes = json.loads((base / "trace-notes.json").read_text(encoding="utf-8"))
if notes["traces"].keys() != grid.keys():
    raise ValueError("Expected one description per trace")


def observations(records):
    result = {}
    for r in records:
        t = r["trace"]
        c, n, h = int(r["capacity"]), int(r["requests"]), int(r["hits"])
        name = r["policy"]
        p = "Hotter" if name == "Hotter" else policy_ids.get(name, name.lower())
        k = t, c, p
        if (
            k in result
            or p not in series
            or c not in grid[t]["caps"]
            or n != grid[t]["requests"]
            or not 0 <= h <= n
            or not math.isclose(h * 100 / n, float(r["hit_pct"]), abs_tol=1e-7)
        ):
            raise ValueError(f"Invalid hit ratio or duplicate measurement {k}")
        result[k] = h
    return result


obs = {}
for f, traces in [("otter.csv", main), ("extra.csv", more)]:
    batch = observations(rows(f))
    if {t for t, c, p in batch} != set(traces):
        raise ValueError(f"Unexpected traces in {f}")
    obs.update(batch)
if extended:
    for f, ts, ps in [
        ("original.csv", original, ["tinylfu", "s3-fifo", "sieve", "fido", "2q"]),
        ("extra.csv", additional, series),
    ]:
        batch = observations(load_csv(args.run / f))
        if batch.keys() != {(t, c, p) for t in ts for c in grid[t]["caps"] for p in ps}:
            raise ValueError(f"Incomplete comparison in {f}")
        obs.update(batch)
if args.run:
    if (args.run / "references.csv").exists():
        batch = observations(load_csv(args.run / "references.csv"))
        if batch.keys() != {k for k in obs if k[2] not in ("Hotter", "optimal")}:
            raise ValueError("Incomplete reference cache replay")
        obs.update(batch)
    for f in ["hotter.csv", "baseline.csv"]:
        if (args.run / f).exists():
            obs.update(observations(load_csv(args.run / f)))
if (
    len(grid) != 40
    or any(len(g["caps"]) != 8 or len(set(g["caps"])) != 8 for g in grid.values())
    or len(obs) != len(grid) * 8 * len(series)
):
    raise ValueError(f"Expected 40 traces × 8 capacities × 13 policies, found {len(obs)} points")


def gallery(key, traces, ps):
    extra = key == "extra"
    entries = []
    for t in traces:
        caps, n = grid[t]["caps"], grid[t]["requests"]
        source_name, description = notes["traces"][t]
        matrix = [[obs[t, c, p] for c in caps] for p in ps]
        top = max(10, math.ceil(max(map(max, matrix)) * 10 / n) * 10)
        desc = (
            "First million requests"
            if extents.get(t) == "prefix"
            else ("Generated stream" if t == "zipf" else "Full input")
        )
        entries.append(
            dict(
                id=t,
                name=names[t],
                n=n,
                caps=caps,
                hits=matrix,
                top=top,
                tick=5 if top <= 40 else 10,
                info=desc,
                description=description,
                sourceName=source_name,
                sourceUrl=notes["sources"][source_name],
            )
        )
    payload = dict(
        traces=entries,
        extra=extra,
        revision=revision,
        series=[dict(id=p, name=labels.get(p, p), color="#" + colors[p]) for p in ps],
    )
    script = (
        (base / "gallery.html")
        .read_text(encoding="utf-8")
        .replace("DATASET_HERE", json.dumps(payload, separators=(",", ":")))
    )
    write(
        key + ".csv",
        [
            dict(
                trace=t,
                policy=labels.get(p, p),
                capacity=c,
                requests=grid[t]["requests"],
                hits=obs[t, c, p],
                hit_pct=100 * obs[t, c, p] / grid[t]["requests"],
            )
            for t in traces
            for c in grid[t]["caps"]
            for p in ps
        ],
    )
    heading = "Additional datasets" if extra else "Otter simulator traces"
    note = (
        "Eight capacities at 1, 2, 3, 5, 7, 10, 15 and 20% of unique keys, rounded down. Eleven full inputs and twenty first-million prefixes. Corda and LOOP also form Mixed. Optimal is an offline upper bound."
        if extra
        else "The eight original capacities for each Otter trace, in slots. Mixed runs Corda, LOOP and Corda again without resetting the cache. Zipf uses seed 1. Optimal is an offline upper bound."
    )
    opts = "".join(f'<option value="{i}">{labels.get(p, p)}</option>' for i, p in enumerate(ps))
    page(
        key,
        f"""<header><div><h1>{heading}</h1><p id="subtitle"></p></div><button id="save">Download CSV</button></header>
<p>{note}</p><p><strong>Hotter</strong> uses the public API with two reuse histories. <a href="guide.html">How Hotter works</a> · <a href="data/{key}.csv">Raw counts</a></p>
<nav aria-label="Traces"></nav>
<div class="tools"><div class="buttons"><button data-preset="all">All {len(ps)}</button><button data-preset="orig">Original seven</button><button data-preset="wr">Otter + Hotter</button></div>
<div class="line"><label><input id="delta" type="checkbox"> Difference in pp vs</label><select aria-label="Reference" id="baseline">{opts}</select></div></div>
<div id="charts"></div><p>Each point is one cold start at the requested capacity. Fido can serve additional pending evictions. See the protocol below. Hover or tap a capacity to inspect its hit ratio. Toggle a series in any legend to update every plot. Random sampling can change results on replay. The tables highlight the best online hit ratio.</p>
<p><a id="src">Otter configs</a> · <a id="docs">Original charts</a> · <a href="measurements.html">Data and protocol</a></p>""",
        script,
    )


gallery("otter", main, series)
gallery("extra", more, series)

# Throughput uses pooled wall time within each pass. Percentiles use latency passes.
rates = defaultdict(list)
times = defaultdict(lambda: [0, 0])
for r in rows("scaling.csv"):
    if r["pass"] != "rate":
        continue
    t, p, w = r["trace"], r["policy"], int(r["workers"])
    n, e = int(r["requests"]), int(r["elapsed_ns"])
    rates[t, p, w].append(1000 * n / e)
    if t in ("p3", "s3", "p8", "ds1", "twitter"):
        pair = times[p, w, r["rep"]]
        pair[0] += n
        pair[1] += e
for (p, w, i), (n, e) in times.items():
    if n != 4500000:
        raise ValueError("Incomplete performance pass")
    rates["total", p, w].append(1000 * n / e)
for r in rows("pooled.csv"):
    for q in ["p50", "p95", "p99", "p999"]:
        rates[q, r["policy"], int(r["workers"])].append(int(r[q + "_ns"]) / 1000)
for r in rows("heap.csv"):
    rates["heap", r["policy"], int(r["capacity"])].append(int(r["heap_delta"]) / int(r["capacity"]))
workers = [1, 2, 4, 8, 12]
caps = [10000, 100000, 500000]


def graph(t, title, xs=workers):
    vals = {p: [median(rates[t, p, i]) for i in xs] for p in lines}
    upper = max(map(max, vals.values()))
    tick = next(
        (
            i
            for i in [0.05, 0.1, 0.25, 0.5, 1, 1.5, 2, 4, 5, 10, 20, 25, 30, 40, 50, 100]
            if i * 5 >= upper
        ),
        math.ceil(upper / 5),
    )
    xx = lambda j: 52 + 360 * j / (len(xs) - 1)
    yy = lambda v: 199 - 35 * v / tick
    svg = f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 456 265" role="img" aria-label="{title}" font-family="system-ui,sans-serif" font-size="13" fill="#404650"><title>{title}</title>'
    for i in range(6):
        y = yy(i * tick)
        svg += f'<path d="M43 {y}H433" stroke="#dce4ef"/><text x="36" y="{y + 4}" text-anchor="end">{i * tick:g}</text>'
    for i, w in enumerate(xs):
        svg += f'<text x="{xx(i)}" y="221" text-anchor="middle">{w:,}</text>'
    for j, (p, color) in enumerate(lines.items()):
        pts = " ".join(f"{xx(i)},{yy(v):.2f}" for i, v in enumerate(vals[p]))
        svg += f'<polyline points="{pts}" stroke="{color}" stroke-width="2.4" fill="none"/>'
        name = p
        for i, v in enumerate(vals[p]):
            svg += f'<circle cx="{xx(i)}" cy="{yy(v):.2f}" r="{5 - 0.65 * j}" stroke="{color}" fill="white" stroke-width="1.7"><title>{name} · {xs[i]:,} · {v:.3f}</title></circle>'
        svg += f'<rect x="{128 + j * 109}" y="243" width="17" height="9" fill="{color}"/><text x="{150 + j * 109}" y="252">{name}</text>'
    cols = ["Slots" if t == "heap" else "Workers", "Otter", "Hotter"]
    points = [[f"{i:,}"] + [f"{median(rates[t, p, i]):.3f}" for p in lines] for i in xs]
    return (
        f'<section class="panel"><h2>{title}</h2><p>By {"capacity" if t == "heap" else "worker count"} · median</p>'
        + svg
        + "</svg><details><summary>Exact values</summary>"
        + table(cols, points)
        + "</details></section>"
    )


figures = [
    graph("total", "Throughput · M requests/s"),
    graph("p99", "p99 latency · µs"),
    graph("heap", "Live heap · bytes/slot", caps),
    graph("p50", "p50 latency · µs"),
    graph("p95", "p95 latency · µs"),
    graph("p999", "p99.9 latency · µs"),
]
for t, label in zip(
    ["hits", "same", "misses", "p3", "s3", "p8", "ds1", "twitter"],
    ["All hits", "One hot key", "All misses", "P3", "S3", "P8", "DS1", "Twitter 52"],
):
    figures.append(graph(t, label + " · M requests/s"))
platform = "Windows amd64 · Ryzen 5 5600 · Go 1.27.5."
if changes:
    platform = "Local replay. The machine and Go version may differ from the published results."
page(
    "performance",
    f"""<h1>Speed and memory</h1>
<p><a href="otterbench.html">Otter benchmark suite · throughput by read/write mix and memory per retained entry →</a></p>
<p class="intro">{platform} Hotter uses two return curves, 32 two-bit counters per slot and <a href="guide.html">per-key read sampling</a>. Otter uses its default executor here.</p>
<div class="split">"""
    + "".join(figures[:6])
    + """</div>
<section class="prose"><h2>Reading the measurements</h2>
<p>Hotter and Otter ran separately on the same machine, with four repetitions at each worker count. Each pass covers a million requests each from P3, S3, P8 and DS1, and half a million from Twitter 52. We start halfway through each trace with a warm-up of up to twice the capacity. Capacity is 5% of distinct keys. Throughput divides total requests by total elapsed time. Latencies come from separate passes sampling one request per 16. The median of each pooled percentile is shown above.</p>
<p>The heap chart measures the median of five differences in Go HeapAlloc after GC using uint64 keys and values. It includes the preallocated slots. It does not measure process RSS or peak memory. Larger objects change the result. Partitions allow independent updates, but a very hot key concentrates lock contention. Check the all-hit cases below before extrapolating from mixed traffic.</p>
<p><a href="data/scaling.csv">Raw timings</a> · <a href="data/pooled.csv">Latency passes</a> · <a href="data/heap.csv">Heap samples</a></p></section>
<h1>Individual workloads</h1><p class="intro">The three synthetic workloads use a capacity of 100,000. They are excluded from the five-trace aggregate.</p><div class="split">"""
    + "".join(figures[6:])
    + "</div>",
)


def trace_link(t):
    link = "otter" if t in main else "extra"
    return f'<a href="{link}.html#{t}">{names[t]}</a>'


def comparison_table(datasets, policies, *, show_gaps):
    # Both tables compare exact gaps, even when displaying rounded hit rates.
    body, cells = [], {}
    for i, (title, traces) in enumerate(datasets):
        rates = {p: hit_fraction(traces, p, grid, obs) for p in series}
        gaps = {p: rates["optimal"] - rates[p] for p in policies if p != "optimal"}
        levels = row_heat(gaps)
        for j, p in enumerate(policies, 1):
            if p in levels:
                cells[i, j] = (*levels[p], gaps[p])
        if show_gaps:
            body.append([title, *(f"{percent(gaps[p]):.3f}" for p in policies)])
        else:
            body.append([title, *(f"{percent(rates[p]):.3f}%" for p in policies)])
    head = ["Traces" if show_gaps else "Trace", *(labels.get(p, p) for p in policies)]
    direction = "Lower gaps are better." if show_gaps else "Higher hit rates are better."
    legend = (
        '<div class="heat-key"><span>Worst</span><i aria-hidden="true"></i><span>Best</span>'
        f'<span>Per row · 70% rank, 30% relative position between extremes. {direction}</span></div>'
    )
    return legend + table(head, body, heat=cells)


traces = main + more
policies = sorted(
    (p for p in series if p != "optimal"),
    key=lambda p: hit_rate(traces, p, grid, obs),
    reverse=True,
)
trace_rows = [(trace_link(t), [t]) for t in traces]


def library_versions():
    # Use the same module versions as the replay and the string benchmark runner.
    versions = {}
    for suite in ("comparison", "lab"):
        module = (base / suite / "go.mod").read_text(encoding="utf-8")
        for path, version in re.findall(r"^\s*(github\.com/\S+)\s+(v\S+)", module, re.M):
            if versions.setdefault(path, version) != version:
                raise ValueError(f"Conflicting benchmark versions for {path}")

    def library(name, path, usage, build=None):
        url = "https://github.com/" + "/".join(path.split("/")[:2])
        return [f'<a href="{url}">{name}</a>', build or versions["github.com/" + path], usage]

    return table(["Cache library", "Version or branch", "Benchmark series"], [
        library("Hotter", "AlexeyKupershtokh/hotter", "Hotter", "main · 2026-12-17"),
        library("Otter", "maypok86/otter", "Otter · hit rate and integer tests", "main · 2026-12-02"),
        library("Otter fork", "AlexeyKupershtokh/otter", "otter, otter-hotter · string tests", "feat/hotter-eviction · 2026-12-15"),
        library("CCache", "karlseguin/ccache/v3", "ccache"),
        library("Evict", "floatdrop/evict", "Evict/TinyLFU, Evict/S3-FIFO, SIEVE"),
        library("Fido", "codeGROOVE-dev/fido", "Fido"),
        library("FreeLRU", "elastic/go-freelru", "freelru"),
        library("HashiCorp ARC", "hashicorp/golang-lru/arc/v2", "ARC"),
        library("HashiCorp LRU", "hashicorp/golang-lru/v2", "LRU, 2Q, golang-lru"),
        library("Phuslu LRU", "phuslu/lru", "phuslu"),
        library("Ristretto", "dgraph-io/ristretto/v2", "Ristretto"),
        library("Sturdyc", "viccon/sturdyc", "Sturdyc"),
        library("Theine", "Yiling-J/theine-go", "Theine"),
        library("TTLCache", "jellydator/ttlcache/v3", "ttlcache"),
    ])


family_table = table(
    ["Workload family", "Traces", "Weight per trace"],
    [
        [name, ", ".join(trace_link(t) for t in members), str(WEIGHT[members[0]])]
        for name, members in FAMILIES.items()
    ],
)


page(
    "measurements",
    """<h1>Measurements</h1><p class="intro">Each workload family has equal weight in the overall hit rate. Hit ratios use the public libraries on the same input at the requested capacities. One cold run per point. Small differences may change across runs.</p>
<section class="prose" id="versions"><h2>Library versions</h2>
<p>Tagged releases use their Go module versions. Branch builds show the source date. Optimal is the offline Bélády algorithm with bypass.</p>"""
    + library_versions()
    + """</section><section class="prose" id="trace-gaps"><h2>Gap to Optimal</h2>
<p id="trace-rates">Each value is the offline optimum minus the measured hit rate in percentage points. Compare <a href="index.html#trace-rates">hit rates by trace</a>.</p>"""
    + comparison_table(groups + trace_rows, policies, show_gaps=True)
    + """<p><a href="data/otter.csv">Otter grid</a> · <a href="data/extra.csv">Extra datasets</a></p></section>
<section class="prose" id="weights"><h2>Trace weights</h2>
<p>We group traces by source and workload. Each family has a total weight of 1, divided equally among its traces. Each trace averages its eight capacities. For any subset, we keep the weights below and divide by their sum within the subset.</p>
<p>The MSR servers serve different purposes, so only volumes with the same role share a weight. Mixed measures the transition between Corda and LOOP with a warm cache and forms its own family.</p>"""
    + family_table
    + """</section>
<section class="prose"><h2>Protocol and provenance</h2><p>We call GetIfPresent and insert on a miss. Hotter uses the public API with two reuse histories, 32 two-bit sketch counters per slot and per-key read sampling. Otter uses the original simulator adapter with a synchronous executor, adaptive W-TinyLFU and initial capacity equal to the limit. The benchmark counts requests, ignoring object size and future-use hints. Only Optimal looks ahead. It can skip an insertion if every cached key will be needed sooner.</p>
<p><a href="https://github.com/floatdrop/evict/tree/v0.5.0">Evict</a> provides Evict/TinyLFU, Evict/S3-FIFO and SIEVE. <a href="https://github.com/floatdrop/evict/blob/v0.5.0/s3fifo/s3fifo.go">Evict/S3-FIFO</a> uses the standard 10% small queue target within each shard. It remembers fingerprints of evicted keys. A match guides the next insertion and counts as a miss. Evict/TinyLFU combines adaptive window sizing and TinyLFU admission with FIFO queues that give frequently accessed entries additional chances. The other two are <a href="https://github.com/codeGROOVE-dev/fido/tree/v1.11.0">Fido</a> and <a href="https://github.com/hashicorp/golang-lru/tree/v2.0.7">HashiCorp 2Q</a>. All five use default settings apart from capacity.</p>
<p>Fido can still serve up to max(8, floor(capacity / 768)) entries from its <a href="https://github.com/codeGROOVE-dev/fido/blob/v1.11.0/s3fifo.go#L429-L432">pending eviction buffer</a>. This matters most at small capacities. The <a href="https://github.com/AlexeyKupershtokh/hotter/tree/main/benchmarks/comparison">comparison runner</a> includes a separate check that counts this buffer against the limit.</p>
<p>Each series uses the same keys in the same order. Each point is a single observation. Randomized hashes, sampling and scheduling can change results. The reference replay used eight concurrent processes. See the <a href="https://github.com/AlexeyKupershtokh/hotter/tree/main/benchmarks/comparison#reproduce">repeat runs on GLI and Mixed</a> for examples.</p>
<p>Capacity labels follow Otter’s equally spaced categories.</p>
<p>Inputs come from <a href="https://github.com/maypok86/otter/tree/d280b153f762a84d38d6de9976dfbb33632eb008/benchmarks/simulator">Otter</a>, <a href="https://github.com/1a1a11a/libCacheSim/tree/9fb64effd98517b3939f64b1da806be0ade518fa/data">libCacheSim</a> and <a href="https://github.com/cacheMon/cache_dataset">CacheMon</a> (CC BY 4.0). The runner decodes object IDs and truncates selected streams to their first million requests. The traces remain with their providers.</p>
<h2>Download the measurements</h2><p><a href="data/otter.csv">Original capacities</a> · <a href="data/extra.csv">Additional workloads</a> · <a href="data/scaling.csv">Timings</a> · <a href="data/pooled.csv">Latency passes</a> · <a href="data/heap.csv">Heap samples</a></p>
<p>Build every chart from the five CSV files with <code>python benchmarks/site.py</code>. See the <a href="https://github.com/AlexeyKupershtokh/hotter/tree/main/benchmarks">replay instructions</a> to run the benchmarks again.</p></section>""",
)
page(
    "index",
    (base / "index.html")
    .read_text(encoding="utf-8")
    .replace("FAMILY_COUNT", str(len(FAMILIES)))
    .replace("HIT_RATES", comparison_table(
        [("All 40", traces)] + trace_rows, policies + ["optimal"], show_gaps=False
    )),
)
page("guide", (base / "guide.html").read_text(encoding="utf-8"))
links["otterbench"] = "Otter benchmark suite"
page("otterbench", otter_report(out, table))
print("Verified", len(obs), "measurements across", len(grid), "traces. Site:", out)
