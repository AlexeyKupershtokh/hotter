import csv
import json
import os
import re
import subprocess
import sys
import time
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path

here = Path(__file__).resolve().parent
work = here.parent / ".work"
out = Path(
    os.environ.get("RESULTS", str(here.parents[2] / "results" / "hotter-comparison"))
).resolve()
out.mkdir(parents=True, exist_ok=True)
exe = work / "comparison" / "compare.exe"
new = ["TinyLFU", "S3-FIFO", "SIEVE", "Fido", "2Q"]
controls = [
    "Hotter",
    "Otter",
    "Theine",
    "Ristretto",
    "Sturdyc",
    "ARC",
    "LRU",
    "Optimal",
]


def run(cell):
    name, p, c, n = cell
    env = dict(os.environ, TRACE=name, POLICY=p, CAPACITY=str(c), GOMAXPROCS="2")
    proc = subprocess.run(
        [exe, "-test.run=^TestReplay$"],
        cwd=work,
        env=env,
        capture_output=True,
        check=False,
        text=True,
    )
    m = re.search(r"MEASURED (\d+) (\d+) (-?\d+)", proc.stdout)
    if proc.returncode or not m or int(m[1]) != n:
        raise ValueError((cell, proc.stdout[:900], proc.stderr[:500]))
    return [name, p, c, n, int(m[2]), 100 * int(m[2]) / n, int(m[3])]


def batch(grid, policies, title):
    dest = out / (title + ".csv")
    done = set()
    if dest.exists():
        with dest.open() as f:
            done = {
                (r["trace"], r["policy"], int(r["capacity"])) for r in csv.DictReader(f)
            }
    jobs = [
        (k, p, c, v["requests"])
        for k, v in grid.items()
        for c in v["caps"]
        for p in policies
        if (k, p, c) not in done
    ]
    jobs.sort(key=lambda j: -(j[3] * (1 + j[2] / 8000000)))
    begin = time.monotonic()
    errors = []
    with (
        dest.open("a", newline="") as f,
        ThreadPoolExecutor(int(os.environ.get("JOBS", "4"))) as pool,
    ):
        w = csv.writer(f)
        if not f.tell():
            w.writerow(
                [
                    "trace",
                    "policy",
                    "capacity",
                    "requests",
                    "hits",
                    "hit_pct",
                    "end_size",
                ]
            )
        for i, job in enumerate(as_completed([pool.submit(run, j) for j in jobs]), 1):
            try:
                row = job.result()
                w.writerow(row)
                f.flush()
                if i % 20 == 0 or i == len(jobs):
                    print(
                        title,
                        i,
                        len(jobs),
                        round(time.monotonic() - begin),
                        row[:3],
                        flush=True,
                    )
            except (ValueError, OSError, subprocess.SubprocessError) as e:
                errors.append(e)
                print(e, flush=True)
    if errors:
        raise SystemExit(len(errors))


if __name__ == "__main__":
    for phase in sys.argv[1:]:
        if phase == "original":
            batch(json.loads((here.parent / "grid.json").read_text()), new, phase)
        elif phase == "extra":
            batch(json.loads((here / "new.json").read_text()), new + controls, phase)
        elif phase in ("references", "reserve"):
            grid = json.loads((here.parent / "grid.json").read_text()) | json.loads(
                (here / "new.json").read_text()
            )
            if phase == "reserve":
                batch(grid, ["Fido-limited"], phase)
            else:
                sys.path.insert(0, str(here.parent))
                import replay

                replay.prepare(list(grid), json.loads((here / "new.json").read_text()))
                batch(grid, new + [p for p in controls if p not in ("Hotter", "Optimal")], phase)
        else:
            raise SystemExit(phase)
