"""One command for the fixed input grid, policy baselines and concurrent Go API."""

import argparse
import csv
import gzip
import hashlib
import json
import lzma
import os
import re
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from api import collect, grid, here

work = here / ".work"
data = work / "data"
up = work / "otter"
lab = here / "lab"
rev = "d280b153f762a84d38d6de9976dfbb33632eb008"
github = "https://raw.githubusercontent.com/"
cachemon = "https://s3.amazonaws.com/cache-datasets/cache_dataset_oracleGeneral/"
libsim = github + "1a1a11a/libCacheSim/9fb64effd98517b3939f64b1da806be0ade518fa/data/"


def run(*args, **kw):
    subprocess.run(args, check=True, **kw)


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def download(url, dest, prefix=False):
    if not dest.exists():
        temp = dest.with_suffix(".partial")
        opts = ["--range", "0-33554431", "--max-filesize", "33554432"] if prefix else []
        run(
            "curl",
            "-fsSL",
            "--retry",
            "3",
            "--connect-timeout",
            "30",
            "--speed-limit",
            "1",
            "--speed-time",
            "180",
            *opts,
            url,
            "-o",
            temp,
        )
        temp.replace(dest)
    return dest


def prepare(names, extra=None):
    data.mkdir(exist_ok=True, parents=True)
    names = set(names) - {"zipf"}
    if extra:
        if any(not (data / (t + ".bin")).exists() for t in extra):
            run(sys.executable, here / "comparison" / "datasets.py")
        for t, meta in extra.items():
            dest = data / (t + ".bin")
            if digest(dest) != meta["u64le_sha256"]:
                raise ValueError(f"Bad trace {dest}")
            names.remove(t)
    if "mixed" in names:
        names.remove("mixed")
        names.update(["corda", "loop"])
    for manifest in sorted((here / "inputs").glob("*.csv")):
        with manifest.open() as f:
            rows = list(csv.DictReader(f))
        for r in rows:
            name = r["trace"]
            if name not in names:
                continue
            names.remove(name)
            dest = data / (name + ".bin")
            if not dest.exists():
                import numpy as np

                path = r["file"]
                print("Preparing", name, flush=True)
                if manifest.stem == "manifest":
                    rel = "benchmarks/simulator/trace/" + path
                    src = up / rel
                    if not src.exists():
                        src = download(
                            github + "maypok86/otter/" + rev + "/" + rel, data / Path(path).name
                        )
                    if digest(src) != r["source_sha256"]:
                        raise ValueError(path)
                    if path.startswith("arc/"):
                        start, count = np.loadtxt(src, dtype=np.int64, usecols=(0, 1), unpack=True)
                        keys = np.repeat(start - count.cumsum() + count, count) + np.arange(
                            count.sum(), dtype=np.int64
                        )
                    elif path.startswith("lirs/"):
                        keys = np.loadtxt(src, dtype=np.uint64)
                    else:
                        with (gzip.open if src.suffix == ".gz" else lzma.open)(src, "rb") as f:
                            keys = np.frombuffer(f.read(), dtype=">u8")
                elif manifest.stem == "public":
                    src = download(libsim + path, data / path)
                    if digest(src) != r["source_sha256"]:
                        raise ValueError(path)
                    col = 1 if name == "twitter" else 4
                    with src.open("rb") as f:
                        next(f)
                        keys = np.fromiter((int(line.split(b",")[col]) for line in f), dtype="<u8")
                else:
                    import zstandard as zstd

                    prefix = manifest.stem in ("fresh", "holdout") or r.get("extent") == "prefix"
                    src = download(cachemon + path, data / (name + ".zst"), prefix)
                    with (
                        src.open("rb") as f,
                        zstd.ZstdDecompressor().stream_reader(f, read_across_frames=True) as db,
                    ):
                        raw = db.read(int(r["requests"]) * 24) if prefix else db.read()
                    keys = np.frombuffer(
                        raw, dtype=[("t", "<u4"), ("id", "<u8"), ("size", "<u4"), ("next", "<i8")]
                    )["id"]
                block = np.ascontiguousarray(keys, dtype="<u8")
                if hashlib.sha256(block).hexdigest() != r["u64le_sha256"]:
                    raise ValueError(path)
                block.tofile(dest)
                del keys, block
            if digest(dest) != r["u64le_sha256"]:
                raise ValueError(f"Bad trace {dest}")
    if names:
        raise ValueError(names)


def build():
    if not up.exists():
        run("git", "clone", "--no-checkout", "https://github.com/maypok86/otter.git", up)
        run("git", "-C", up, "checkout", "--detach", rev)
    if subprocess.check_output(["git", "-C", up, "rev-parse", "HEAD"], text=True).strip() != rev:
        raise ValueError("Unexpected Otter revision")
    if subprocess.check_output(["git", "-C", up, "status", "--porcelain", "--untracked-files=no"]):
        raise ValueError("Modified Otter checkout")
    exe = work / ("reference.exe" if os.name == "nt" else "reference")
    run("go", "test", "-c", "-mod=readonly", "-o", exe, ".", cwd=lab)
    return exe


def comparisons(exe, dest, names, jobs):
    policies = "otter theine ristretto sturdyc arc lru optimal".split()
    tasks = [(t, p, str(c)) for t in names for c in grid[t]["caps"] for p in policies]

    def cell(task):
        t, p, c = task
        env = dict(os.environ, GRID_TRACE=t, GRID_POLICY=p, GRID_CAP=c, GOMAXPROCS="2")
        log = subprocess.check_output(
            [exe, "-test.run=^TestOriginal$", "-test.v", "-test.timeout=90m"],
            cwd=work,
            env=env,
            text=True,
        )
        a, b, d, n, h = re.search(r"^MEASURED (\S+) (\S+) (\d+) (\d+) (\d+)$", log, re.M).groups()
        if (a, b, d) != task or int(n) != grid[t]["requests"]:
            raise ValueError(task)
        return t, p, c, n, h, 100 * int(h) / int(n)

    with (dest / "baseline.csv").open("w", newline="") as out, ThreadPoolExecutor(jobs) as pool:
        w = csv.writer(out, lineterminator="\n")
        w.writerow(["trace", "policy", "capacity", "requests", "hits", "hit_pct"])
        for i, r in enumerate(pool.map(cell, tasks), 1):
            w.writerow(r)
            if i % 8 == 0:
                out.flush()
                print("Baselines", i, len(tasks), r[0], flush=True)


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument(
        "suite",
        choices=["quick", "api", "compare", "speed", "memory", "all"],
        nargs="?",
        default="quick",
    )
    cli.add_argument("--traces", help="Comma-separated IDs for api or compare")
    selection = cli.add_mutually_exclusive_group()
    selection.add_argument(
        "--hotter-only",
        action="store_true",
        help="Run Hotter alone for speed, memory or all 40 traces plus both suites",
    )
    selection.add_argument(
        "--otter-only",
        action="store_true",
        help="Run Otter alone for speed, memory or both (all)",
    )
    cli.add_argument("--jobs", type=int, default=3)
    cli.add_argument("--output", type=Path, default=work / "run")
    args = cli.parse_args()
    if args.jobs < 1:
        cli.error("jobs must be positive")
    if (args.hotter_only or args.otter_only) and args.suite not in ("speed", "memory", "all"):
        cli.error("select a single cache with speed, memory or all")
    if args.traces and args.suite not in ("api", "compare"):
        cli.error("use --traces with api or compare")
    dest = args.output.resolve()
    if dest.exists() and any(dest.iterdir()):
        cli.error("use an empty --output directory")
    dest.mkdir(exist_ok=True, parents=True)
    work.mkdir(exist_ok=True)
    overall = args.suite == "all"
    extra = {}
    if overall and args.hotter_only:
        extra = json.loads((here / "comparison" / "new.json").read_text(encoding="utf-8"))
        grid.update(extra)
    names = args.traces.split(",") if args.traces else list(grid)
    if not set(names) <= grid.keys() or len(set(names)) != len(names):
        cli.error("unknown or repeated trace")
    if args.suite == "quick":
        names = ["zipf"]
    if not args.otter_only and (overall or args.suite in ("quick", "api", "compare")):
        prepare(names, extra)
        collect(data, dest / "hotter.csv", names, args.jobs)
    if args.suite not in ("quick", "api"):
        exe = build()
        if (overall and not (args.hotter_only or args.otter_only)) or args.suite == "compare":
            comparisons(exe, dest, names, args.jobs)
        for suite, test, key, needed in [
            ("speed", "Scaling", "SCALING", "p3,s3,p8,ds1,twitter"),
            ("memory", "SharedMemory", "SHARED_MEMORY", ""),
        ]:
            if overall or suite == args.suite:
                if needed:
                    prepare(needed.split(","))
                env = dict(os.environ, WR_RUNS="4", WR_DIR=str(dest))
                env["WR_HOTTER_ONLY"] = "1" if args.hotter_only else "0"
                env["WR_OTTER_ONLY"] = "1" if args.otter_only else "0"
                env["WR_" + key] = "1"
                run(
                    exe,
                    "-test.run=^Test" + test + "$",
                    "-test.v",
                    "-test.timeout=3h",
                    cwd=work,
                    env=env,
                )
    print("Measurements:", dest)
