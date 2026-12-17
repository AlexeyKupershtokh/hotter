"""Render the fork-style measurements as a static page with switchable charts."""
import csv
from shutil import copyfile

from .charts import READS, CAPS, OUT, REV

FORK = "https://github.com/AlexeyKupershtokh/otter/tree/" + REV + "/benchmarks"
REPO = "https://github.com/AlexeyKupershtokh/hotter"
SOURCE = REPO + "/tree/main/benchmarks/otterbench"
STANDALONE = "hotter"


def report(out, table):
    dest = out / OUT.name
    if dest != OUT:
        dest.mkdir(exist_ok=True)
        for path in OUT.iterdir():
            if path.suffix in (".svg", ".csv"):
                copyfile(path, dest / path.name)

    def load(name):
        with (dest / name).open(encoding="utf-8") as stream:
            return list(csv.DictReader(stream))

    samples = load("throughput.csv")
    memory = load("memory.csv")
    speed = {(r["case"], r["distribution"], int(r["reader_pct"]), int(r["gomaxprocs"]), r["cache"]): r
             for r in samples}
    if len(speed) != 393 or len(memory) != 55:
        raise ValueError("Rebuild the Otter benchmark charts before rendering the site")

    def rate(case, dist, read, cpu=8):
        r = speed.get((case, dist, read, cpu, STANDALONE))
        return f'{float(r["median_ops_s"]) / 1e6:.2f}' if r else "—"

    def image(name, alt):
        if not (dest / name).is_file():
            raise FileNotFoundError(name)
        return (f'<a href="otterbench/{name}"><img loading="lazy" width="1080" height="480" '
                f'src="otterbench/{name}" alt="{alt}"></a>')

    def group(slug, title, note, panels):
        buttons = "".join(
            f'<button type="button" aria-pressed="{str(i == 0).lower()}" aria-controls="{slug}-{i}">{label}</button>'
            for i, (label, _) in enumerate(panels)
        )
        content = "".join(
            f'<div id="{slug}-{i}" class="choice"{"" if i == 0 else " hidden"}>{panel}</div>'
            for i, (_, panel) in enumerate(panels)
        )
        nav = f'<nav aria-label="{title}">{buttons}</nav>' if len(panels) > 1 else ""
        return f'<section class="panel bench" id="{slug}"><h2>{title}</h2><p>{note}</p>{nav}{content}</section>'

    workloads = [
        ("classic", "Classic", "Cache", "zipf", "",
         "32,768 slots and a Zipfian trace over 10,923 keys. Eight workers access a prefilled cache."),
        ("scaling", "Thread scaling", "Cache", "zipf", "scaling_",
         "The same eight workers run with GOMAXPROCS set to 1, 2, 4 and 8."),
        ("zipf", "Eviction · Zipf", "Eviction", "zipf", "eviction_zipf_",
         "8,192 slots for 32,768 possible keys. The most popular keys receive a disproportionate share of requests."),
        ("uniform", "Eviction · uniform", "Eviction", "uniform", "eviction_uniform_",
         "The same capacity and key range, with equal request probability. Only writes insert keys on misses."),
        ("large", "Large cache", "Large", "zipf", "large_zipf_",
         "1,048,576 slots, as many keys and a Zipfian trace of 4,194,304 requests. Shard imbalance can cause misses even here."),
        ("loading", "Loading", "Loading", "zipf", "loading_zipf_",
         "Each request calls the loading API on the Zipf eviction workload. The loader immediately returns its key."),
    ]
    summary = table(
        ["Hotter · M ops/s", *[f"{r}% reads" for r in READS]],
        [[f'<a href="#{slug}">{title}</a>', *[rate(case, dist, r) for r in READS]]
         for slug, title, case, dist, _, _ in workloads if slug != "scaling"],
    )
    mem = table(
        ["Hotter · slots", "Kept", "Δ MiB", "B/entry"],
        [[f'{int(r["capacity"]):,}', f'{int(r["kept"]):,}', f'{float(r["heap_mib"]):.2f}', r["bytes_per_kept_entry"]]
         for r in memory if r["cache"] == STANDALONE],
    )
    groups = []
    for slug, title, case, dist, prefix, note in workloads:
        panels = []
        for read in ((100,) if case == "Loading" else READS):
            label = f"{read}% reads"
            name = f"{prefix}reads={read},writes={100-read}.svg"
            rows = [r for k, r in speed.items() if k[:4] == (case, dist, read, 8)]
            if slug == "scaling":
                grid = table(["Cache · M ops/s", "1", "2", "4", "8"], [
                    [r["cache"], *[f'{float(speed[case, dist, read, c, r["cache"]]["median_ops_s"]) / 1e6:.3f}'
                                  for c in (1, 2, 4, 8)]] for r in rows])
            else:
                grid = table(["Cache", "Median M ops/s", "Min", "Max", "Read hits"], [
                    [r["cache"], *[f"{float(r[k]) / 1e6:.3f}" for k in ("median_ops_s", "min_ops_s", "max_ops_s")],
                     f'{float(r["median_hit_pct"]):.2f}%' if r["median_hit_pct"] else "—"] for r in rows])
            panels.append((label, image(name, f"{title} · {label}") + grid))
        groups.append(group(slug, title, note, panels))

    sizes = {(r["cache"], int(r["capacity"])): r["bytes_per_kept_entry"] for r in memory}
    by_size = table(["Cache · B/entry", *[f"{cap:,}" for cap in CAPS]], [
        [name, *[sizes[name, cap] for cap in CAPS]]
        for name in dict.fromkeys(r["cache"] for r in memory)
    ])
    panels = [("All capacities", image("memory.svg", "Memory overhead by capacity") + by_size + mem.replace('<div class="scroll">', '<div class="scroll occupancy">'))]
    for capacity in CAPS:
        grid = table(["Cache", "Kept", "Δ MiB", "B/entry"], [
            [r["cache"], f'{int(r["kept"]):,}', f'{float(r["heap_mib"]):.2f}', r["bytes_per_kept_entry"]]
            for r in memory if int(r["capacity"]) == capacity])
        panels.append((f"{capacity:,}", image(f"memory_{capacity}.svg", f"Memory at {capacity:,} slots") + grid))
    memory_section = group("memory", "Memory overhead", (
        "Fresh process per capacity. Each 32-byte string is its own value. Payloads are allocated before the first GC. "
        "Each insertion is followed by ten reads. The difference in live heap after GC is divided by the entries actually kept. "
        "Hotter has no TTL. The other caches use one-hour expiration, so the comparison includes the cost of that feature."
    ), panels)
    def standalone_ratio(case, dist, read):
        values = [float(speed[case, dist, read, 8, n]["median_ops_s"]) for n in ("hotter", "otter")]
        return values[0] / values[1]

    return f"""
<style>
.bench img{{width:100%;height:auto;display:block;margin:10px auto}}
.bench nav{{display:flex;flex-wrap:wrap;gap:6px}}
.bench .scroll:not(.occupancy) tbody tr:first-child td{{background:var(--pale);color:var(--accent);font-weight:650}}
.bench td,.bench th{{font-variant-numeric:tabular-nums}}
.jump{{display:flex;gap:8px 18px;flex-wrap:wrap;margin:14px 0 20px}}
@media(max-width:600px){{.bench th,.bench td{{font-size:12px;padding:6px}}}}
</style>
<h1>Hotter on the Otter benchmark suite</h1>
<p class="intro">The orange <strong>hotter</strong> series runs the standalone Go cache.
<strong>otter</strong> uses W-TinyLFU. <strong>otter-hotter</strong> runs the alternative eviction policy inside Otter.</p>
<div class="jump"><a href="#memory">Memory overhead</a>
{''.join(f'<a href="#{slug}">{title}</a>' for slug, title, *_ in workloads)}
<a href="#method">Method &amp; downloads</a></div>
<section class="panel"><h2>Standalone Hotter · eight workers</h2>
<p>Median throughput in millions of operations per second across eight rounds with GOMAXPROCS=8.
Reader percentages describe the share of workers. The mix of completed operations varies with their cost.</p>
{summary}
<p>Hotter reached {standalone_ratio("Cache", "zipf", 100):.0%} of Otter’s throughput on classic reads
and {standalone_ratio("Cache", "zipf", 50):.0%} with four readers and four writers.
On write-only eviction the ratios were {standalone_ratio("Eviction", "zipf", 0):.0%} for Zipfian traffic
and {standalone_ratio("Eviction", "uniform", 0):.0%} for uniform traffic.</p>
<p>Read-only workers can use <a href="guide.html">shared reads and per-key sampling</a>
once a partition has enough hits. Writes that replace values or change the set of keys end that phase.</p>
<p>Change the reader mix above each chart. Select a chart to open the SVG. Tables include the read hit ratio when available, since misses can cost less than hits.</p></section>
{memory_section}
{''.join(groups)}
<section class="prose" id="method"><h2>Method and downloads</h2>
<p>AMD Ryzen 5 5600 · 6 cores / 12 hardware threads · Windows 11 amd64 · Go 1.27.5.
The <a href="{FORK}">Otter suite</a> supplies the workload code, both Otter variants and the SVG renderer.
The reference caches use <a href="measurements.html#versions">these library versions</a>. Hotter and the reference caches ran separately.
The Hotter adapter uses the public GetIfPresent, Set and Get methods. Only capacity is tuned. The default policy is Hotter.
Expiration is unavailable in standalone Hotter.</p>
<p>The throughput tests generate random traces with the fork’s distributions. Thread scheduling, hash seeds and independent traces affect the results.
The minimum and maximum are the extremes of eight rounds. The memory figures are single observations of retained Go heap, excluding the string payloads.
For the separate uint64 test and latency percentiles see <a href="performance.html">Speed &amp; memory</a>.</p>
<p><a href="otterbench/throughput.csv">Throughput CSV</a> · <a href="otterbench/memory.csv">Memory CSV</a> ·
<a href="{SOURCE}/throughput/results/throughput.txt">Hotter throughput</a> ·
<a href="{SOURCE}/memory/results/memory.txt">Hotter memory</a> ·
<a href="{SOURCE}/throughput/results/references.txt">Reference throughput</a> ·
<a href="{SOURCE}/memory/results/references.txt">Reference memory</a> · <a href="{SOURCE}">Run the suite</a></p></section>
<script>
for (const section of document.querySelectorAll('.bench')) {{
  const buttons = section.querySelectorAll('button')
  for (const button of buttons) button.addEventListener('click', () => {{
    for (const b of buttons) {{
      b.setAttribute('aria-pressed', b === button)
      document.getElementById(b.getAttribute('aria-controls')).hidden = b !== button
    }}
  }})
}}
</script>"""
