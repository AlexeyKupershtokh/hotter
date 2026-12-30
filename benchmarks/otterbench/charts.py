"""Rebuild the comparison from the two sets of measured logs."""
import argparse
import csv
import math
import re
import subprocess
from collections import defaultdict
from pathlib import Path
from statistics import median
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parent
DOCS = ROOT.parents[1] / "docs"
OUT = DOCS / "otterbench"
REV = "4e6f497fd5b5fc10b02c36d75684aa8c24be3d1e"
READS = (100, 75, 50, 25, 0)
CAPS = (1000, 10000, 25000, 100000, 1000000)
CASES = [("Cache", "zipf"), ("Eviction", "zipf"), ("Eviction", "uniform"),
         ("Large", "zipf"), ("Loading", "zipf")]


def parse(lines):
    rates = defaultdict(list)
    hits = defaultdict(list)
    for line in lines:
        if not line.startswith("Benchmark"):
            continue
        fields = line.split()
        match = re.fullmatch(r"Benchmark(\w+)/dist=(\w+)/cache=([\w-]+)/reads=(\d+)%(?:-(\d+))?", fields[0])
        if not match or "ops/s" not in fields:
            raise ValueError(line)
        bench, dist, name, reads, procs = match.groups()
        key = (bench, dist, int(reads), int(procs or 1), name)
        rates[key].append(float(fields[fields.index("ops/s") - 1]))
        if "hit%" in fields:
            hits[key].append(float(fields[fields.index("hit%") - 1]))
    if not rates or any(len(v) != 8 or not all(math.isfinite(x) and x > 0 for x in v) for v in rates.values()):
        raise ValueError("Expected eight positive samples per case")
    for k in rates:
        if k[0] != "Loading" and k[2] and (len(hits[k]) != 8 or not all(0 <= x <= 100 for x in hits[k])):
            raise ValueError(f"Missing read counters for {k}")
    return rates, hits


def summarize(results):
    memory = {}
    for line in results["memory"]:
        name, cap, mb, _, size, _, kept, _ = line.split()
        key = name, int(cap)
        if key in memory or not 0 < int(kept) <= int(cap) or int(size) <= 0:
            raise ValueError(line)
        memory[key] = (int(kept), float(mb), int(size))
    names = list(dict.fromkeys(k[0] for k in memory))
    if names[:2] != ["hotter", "hotter-ttl"] or len(names) != 12 or set(memory) != {(n, c) for n in names for c in CAPS}:
        raise ValueError("Incomplete memory grid")
    if "throughput" in results:
        summarize_throughput(results["throughput"], set(names) - {"hotter-ttl"})
    with (OUT / "memory.csv").open("w", newline="", encoding="utf-8") as stream:
        write = csv.writer(stream, lineterminator="\n").writerow
        write(["cache", "capacity", "kept", "heap_mib", "bytes_per_kept_entry"])
        for k, values in memory.items():
            write([*k, *values])
    print(f"Verified {len(memory)} memory samples.")


def summarize_throughput(lines, names):
    rates, hits = parse(lines)
    loaders = set(names) - {"freelru", "ristretto", "golang-lru"}
    expected = {(case, dist, read, cpu, name) for case, dist in CASES
                for read in ((100,) if case == "Loading" else READS)
                for cpu in ((1, 2, 4, 8) if case == "Cache" else (8,))
                for name in (loaders if case == "Loading" else names)}
    if rates.keys() != expected:
        raise ValueError(f"Unexpected throughput grid: {rates.keys() ^ expected}")
    with (OUT / "throughput.csv").open("w", newline="", encoding="utf-8") as stream:
        write = csv.writer(stream, lineterminator="\n").writerow
        write(["case", "distribution", "reader_pct", "gomaxprocs", "cache", "median_ops_s",
               "median_hit_pct", "min_ops_s", "max_ops_s", "rounds"])
        for k, values in rates.items():
            hit = round(median(hits[k]), 5) if hits[k] else ""
            write([*k, median(values), hit, min(values), max(values), len(values)])
    print(f"Verified {len(rates)} throughput medians.")


def build(fork, tmp, memory_only):
    def original(path):
        command = ["git", "-C", str(fork), "show", REV + ":" + path]
        return subprocess.check_output(command).decode("utf-8")

    # The chart commands import only the chart package from the fork.
    # Build them in a temporary module without editing the checkout.
    suites = ("memory",) if memory_only else ("throughput", "memory")
    for file in ("go.mod", "benchmarks/go.mod", "benchmarks/go.sum",
                 "benchmarks/internal/chart/chart.go", *(f"benchmarks/{s}/cmd/main.go" for s in suites)):
        source = original(file)
        if file.endswith("chart.go"):
            source = source.replace("width  = 900", "width  = 1080")
            source = source.replace('"otter":', '"hotter": "#d24b14",\n\t"hotter-ttl": "#9b548e",\n\t"otter":')
        (tmp / file).parent.mkdir(parents=True, exist_ok=True)
        (tmp / file).write_text(source, encoding="utf-8")
    results = {}
    for suite in suites:
        path = f"{suite}/results/{suite}.txt"
        current = (ROOT / path).read_text(encoding="utf-8").splitlines()
        references = (ROOT / suite / "results" / "references.txt").read_text(encoding="utf-8").splitlines()
        # Keep standalone Hotter first in each legend.
        results[suite] = current + references
    OUT.mkdir(exist_ok=True)
    summarize(results)
    for suite, lines in results.items():
        path = tmp / (suite + ".txt")
        path.write_text("\n".join(lines) + "\n", encoding="utf-8")
        subprocess.run(["go", "run", "./" + suite + "/cmd", str(path), str(OUT)],
                       cwd=tmp / "benchmarks", check=True)


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("fork", type=Path, help="Otter checkout containing " + REV)
    cli.add_argument("--memory-only", action="store_true", help="Rebuild only the memory CSV and SVG files")
    args = cli.parse_args()
    with TemporaryDirectory() as temp:
        build(args.fork, Path(temp), args.memory_only)
