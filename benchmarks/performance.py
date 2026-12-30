"""Build the shared speed and memory page from the two benchmark protocols."""
import csv
import math
from collections import defaultdict
from pathlib import Path
from shutil import copyfile
from statistics import median

from otterbench.charts import CAPS, OUT, READS

ROOT = Path(__file__).parent
CACHES = ("hotter", "otter")
HEAP_CACHES = ("hotter", "hotter-ttl", "otter")
LABELS = {"hotter": "Hotter", "hotter-ttl": "Hotter TTL", "otter": "Otter"}
WORKERS = (1, 2, 4, 8, 12)
TRACES = {"p3": "P3", "s3": "S3", "p8": "P8", "ds1": "DS1", "twitter": "Twitter 52"}
CASES = {
    "classic": ("Classic", "Cache", "zipf", "", "32,768 slots for 10,923 possible keys. A prefilled cache serves Zipfian lookups and updates."),
    "zipf": ("Eviction · Zipf", "Eviction", "zipf", "eviction_zipf_", "8,192 slots for 32,768 possible keys. Popular keys receive most of the traffic."),
    "uniform": ("Eviction · uniform", "Eviction", "uniform", "eviction_uniform_", "8,192 slots for 32,768 possible keys. Each key has the same probability when generating the trace."),
    "large": ("Large cache", "Large", "zipf", "large_zipf_", "1,048,576 slots, as many keys and 4,194,304 Zipfian requests. Uneven shard occupancy can cause misses."),
    "loading": ("Loading", "Loading", "zipf", "loading_zipf_", "All workers call Get with an immediate loader on the Zipf eviction workload. Only caches with a loading API participate. The API returns a value on both paths, so there is no hit counter."),
}


def switch(name, choices, default):
    """Give each selector its own group, including nested selectors."""
    buttons, panels = [], []
    for key, label, content in choices:
        active = key == default
        buttons.append(f'<button type="button" aria-controls="{key}" aria-pressed="{str(active).lower()}">{label}</button>')
        panels.append(f'<div class="option" id="{key}"{"" if active else " hidden"}>{content}</div>')
    return (f'<div class="switch"><nav aria-label="{name}">{"".join(buttons)}</nav>'
            f'{"".join(panels)}</div>')


def meter(cache, value, limit, digits=2):
    return (f'<div class="meter {cache}" title="{cache} · {value:,.3f}">'
            f'<span aria-hidden="true"><i style="width:{100*value/limit:.3f}%"></i></span>'
            f'<b><span class="visually-hidden">{cache} </span>{value:,.{digits}f}</b></div>')


def pairs(rows, unit, digits=2, caches=CACHES):
    """All series share a zero baseline and one maximum within each chart."""
    ceiling = max(max(values) for _, values in rows)
    labels = "".join(f'<b class="{cache}">{LABELS[cache]}</b>' for cache in caches)
    legend = f'<div class="pair-key"><span>{unit}</span>{labels}</div>'
    body = []
    for title, values in rows:
        bars = "".join(meter(cache, value, ceiling, digits) for cache, value in zip(caches, values, strict=True))
        body.append(f'<div class="pair"><div>{title}</div><div>{bars}</div></div>')
    return legend + "".join(body)


def control_results(load):
    # Separate five-round checks. Never substitute these for the main samples.
    checks = {}
    for r in load("trace-check.csv"):
        key = r["policy"], r["mode"], int(r["rep"]), r["trace"]
        n, elapsed = int(r["requests"]), int(r["ticks_ns"])
        expected = n - int(r["hits"]) if r["mode"] == "fill" else 0
        if (key in checks or r["kind"] != "u64" or elapsed <= 0 or int(r["sets"]) != expected
                or n != int(r["reads"]) or n != (500_000 if r["trace"] == "twitter" else 1_000_000)):
            raise ValueError(f"Invalid trace check {key}")
        checks[key] = elapsed
    mixes = {}
    for r in load("reader-mix.csv"):
        key = r["cache"], r["workload"], r["mode"], int(r["rep"])
        rate, reads = float(r["ops_s"]) / 1e6, float(r["actual_read_pct"])
        if (key in mixes or not math.isfinite(rate) or rate <= 0 or not 0 <= reads <= 100
                or (r["mode"] != "mix" and abs(reads - 50) > 0.01)):
            raise ValueError(f"Invalid reader mix {key}")
        mixes[key] = rate, reads
    if len(checks) != 100 or len(mixes) != 90:
        raise ValueError("Incomplete protocol checks")

    def replay(p, mode):
        return median(4.5e9 / sum(checks[p, mode, i, t] for t in TRACES) for i in range(1, 6))

    traces = pairs([(label, [replay(p, mode) for p in CACHES])
                    for mode, label in [("read", "Lookup only"), ("fill", "Fill on miss")]], "M requests/s")
    panels = []
    for workload, label in [("uniform", "Uniform"), ("zipf", "Zipf"), ("classic", "Classic")]:
        def field(p, mode, col):
            return median(mixes[p, workload, mode, i][col] for i in range(1, 6))

        chart = pairs([(title, [field(p, mode, 0) for p in CACHES]) for mode, title in [
            ("mix", "4 read + 4 write"), ("balanced", "Alternating"), ("shuffled", "Shuffled")]], "M calls/s")
        note = (f'<p>With four readers, reads accounted for <strong>{field("hotter", "mix", 1):.1f}%</strong> '
                f'of Hotter calls and <strong>{field("otter", "mix", 1):.1f}%</strong> of Otter calls.</p>')
        panels.append(("mix-" + workload, label, note + chart))
    return traces, switch("Read mix workload", panels, "mix-uniform")


def report(out, table, rates, local):
    dest = out / OUT.name
    if dest != OUT:
        dest.mkdir(exist_ok=True)
        for path in OUT.iterdir():
            if path.suffix in (".svg", ".csv"):
                copyfile(path, dest / path.name)

    def load(name):
        with (dest / name).open(encoding="utf-8") as stream:
            return list(csv.DictReader(stream))

    samples, memory = load("throughput.csv"), load("memory.csv")
    speed = {(r["case"], r["distribution"], int(r["reader_pct"]), int(r["gomaxprocs"]), r["cache"]): r
             for r in samples}
    sizes = {(r["cache"], int(r["capacity"])): r for r in memory}
    memory_names = list(dict.fromkeys(r["cache"] for r in memory))
    names = [p for p in memory_names if p != "hotter-ttl"]
    if (len(samples) != 393 or len(speed) != 393 or len(memory) != 60 or len(memory_names) != 12
            or sizes.keys() != {(p, c) for p in memory_names for c in CAPS}
            or len(names) != 11 or set(names) != {r["cache"] for r in samples}
            or any(int(r["rounds"]) != 8 for r in samples)):
        raise ValueError("Rebuild the Otter benchmark charts before rendering the site")

    def real(metric, count):
        return [median(rates[metric, cache.title(), count]) for cache in CACHES]

    def chart_link(prefix, readers):
        return svg_link(f"{prefix}reads={readers},writes={100-readers}.svg")

    def svg_link(filename):
        if not (dest / filename).is_file():
            raise ValueError(f"Missing {filename}")
        return f'<a class="svg-link" href="otterbench/{filename}">Original SVG ↗</a>'

    def reader_tabs(slug, render):
        return switch("Share of reader workers", [
            (f"{slug}-{i}", f"{r}% readers", render(r)) for i, r in enumerate(READS)
        ], f"{slug}-2")

    def string_pairs(read):
        rows = []
        for slug, (title, case, dist, _, _) in CASES.items():
            if slug == "loading":
                continue
            rows.append((f'<a href="#{slug}-{READS.index(read)}">{title}</a>', [
                float(speed[case, dist, read, 8, p]["median_ops_s"]) / 1e6 for p in CACHES]))
        return pairs(rows, "M calls/s")

    def comparison(case, dist, prefix, read):
        rows = [speed[case, dist, read, 8, p] for p in names if (case, dist, read, 8, p) in speed]
        limit = max(float(r["median_ops_s"]) for r in rows) / 1e6
        grid = table(["Cache", "Median · M calls/s", "Min", "Max", "Read hits"], [
            [r["cache"], meter(r["cache"], float(r["median_ops_s"]) / 1e6, limit, 3),
             *[f'{float(r[k])/1e6:.3f}' for k in ("min_ops_s", "max_ops_s")],
             f'{float(r["median_hit_pct"]):.2f}%' if r["median_hit_pct"] else "—"] for r in rows
        ])
        return grid + chart_link(prefix, read)

    cases = []
    for slug, (title, case, dist, prefix, note) in CASES.items():
        def render(read):
            return comparison(case, dist, prefix, read)

        body = render(100) if slug == "loading" else reader_tabs(slug, render)
        cases.append((slug, title, f'<p>{note}</p>' + body))

    def scaling(read):
        return table(["Cache · M calls/s", "1", "2", "4", "8"], [
            [p, *[f'{float(speed["Cache", "zipf", read, cpu, p]["median_ops_s"])/1e6:.3f}'
                  for cpu in (1, 2, 4, 8)]] for p in names
        ]) + chart_link("scaling_", read)

    cases.append(("scaling", "CPU scaling", "<p>Classic workload with eight workers throughout. "
                  "Columns show GOMAXPROCS, the limit on simultaneous Go execution.</p>" + reader_tabs("scaling", scaling)))

    all_sizes = table(["Cache · B/entry", *[f"{c:,}" for c in CAPS]], [
        [p, *[sizes[p, c]["bytes_per_kept_entry"] for c in CAPS]] for p in memory_names
    ]) + svg_link("memory.svg")
    capacities = [("memory-0", "All capacities", all_sizes)]
    for i, c in enumerate(CAPS, 1):
        limit = max(int(sizes[p, c]["bytes_per_kept_entry"]) for p in memory_names)
        grid = table(["Cache", "Bytes per entry", "Kept", "Heap Δ · MiB"], [
            [p, meter(p, int(sizes[p, c]["bytes_per_kept_entry"]), limit, 0),
             f'{int(sizes[p,c]["kept"]):,}', f'{float(sizes[p,c]["heap_mib"]):.2f}'] for p in memory_names])
        capacities.append((f"memory-{i}", f"{c:,}", grid + svg_link(f"memory_{c}.svg")))

    def by_workers(metrics, unit, default):
        return switch("Worker count", [
            (f"workers-{w}", str(w), pairs([(label, real(t, w)) for t, label in metrics], unit))
            for w in WORKERS], f"workers-{default}")

    def trend(key, unit):
        return pairs([(f"{w} worker" if w == 1 else f"{w} workers", real(key, w)) for w in WORKERS], unit, 3)

    reading, mixing = control_results(load)
    values = {
        "PLATFORM": "Local replay · saved results for the other workloads" if local else
                    "AMD Ryzen 5 5600 · 6 cores / 12 threads · Windows 11 amd64 · Go 1.27.5",
        "REAL": by_workers([("total", "Five traces"), *TRACES.items()], "M requests/s", 8),
        "STRING": reader_tabs("readers", string_pairs),
        "READING": reading,
        "MIXING": mixing,
        "TREND": switch("Integer workload", [
            ("trace-" + key, label, trend(key, "M requests/s")) for key, label in [
                ("total", "Five traces"), *TRACES.items(), ("hits", "All hits"), ("same", "One hot key"), ("misses", "All misses")
            ]], "trace-total"),
        "LATENCY": switch("Latency percentile", [
            ("latency-" + key, label, trend(key, "µs per request")) for key, label in [
                ("p50", "p50"), ("p95", "p95"), ("p99", "p99"), ("p999", "p99.9")
            ]], "latency-p99"),
        "SUITE": switch("String workload", cases, "classic"),
        "INTHEAP": pairs([(f"{c:,}", [median(rates["heap", LABELS[p], c]) for p in HEAP_CACHES])
                          for c in (10000, 100000, 500000)], "Bytes / slot", 3, HEAP_CACHES),
        "STRHEAP": pairs([(f"{c:,}", [int(sizes[p,c]["bytes_per_kept_entry"]) for p in HEAP_CACHES])
                          for c in CAPS], "Bytes / entry", 0, HEAP_CACHES),
        "MEMORY": switch("String cache capacity", capacities, "memory-0"),
    }
    template = (ROOT / "performance.html").read_text(encoding="utf-8")
    for key, value in values.items():
        template = template.replace("{{" + key + "}}", value)
    return template
