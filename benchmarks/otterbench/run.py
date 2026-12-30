"""Measure standalone Hotter or the reference caches on the same Otter workloads."""

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
from tempfile import TemporaryDirectory
from zipfile import ZipFile

from charts import CAPS, REV

ROOT = Path(__file__).resolve().parent
REFERENCES = ("otter", "otter-hotter", "theine", "ristretto", "phuslu", "freelru",
              "sturdyc", "ccache", "ttlcache", "golang-lru")


def reference_source(fork, tmp):
    """Build the pinned fork with the lab's cache versions in a private copy."""
    archive = tmp / "source.zip"
    subprocess.run(["git", "-C", fork, "archive", "--format=zip", "-o", archive, REV,
                    "go.mod", "go.sum", "*.go", "benchmarks/go.mod", "benchmarks/go.sum"],
                   check=True)
    with ZipFile(archive) as source:
        source.extractall(tmp)
    suite = tmp / "benchmarks"
    lab = ROOT.parent / "lab"

    def versions(directory):
        mod = subprocess.check_output(["go", "mod", "edit", "-json"], cwd=directory)
        return {r["Path"]: r["Version"] for r in json.loads(mod)["Require"]}

    pins = versions(lab)
    updates = [f"-require={p}@{pins[p]}" for p, v in versions(suite).items() if pins[p] != v]
    if updates:
        subprocess.run(["go", "mod", "edit", *updates], cwd=suite, check=True)
    shutil.copyfile(lab / "go.sum", suite / "go.sum")
    return suite


def run(binary, args, out):
    with subprocess.Popen([str(binary), *args], cwd=ROOT, stdout=subprocess.PIPE, text=True) as proc:
        for line in proc.stdout:
            out.write(line.rstrip() + "\n")
            out.flush()
            print(line.rstrip(), flush=True)
    if proc.returncode:
        raise subprocess.CalledProcessError(proc.returncode, proc.args)


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--references", type=Path, metavar="FORK", help="Measure all fork caches using this checkout")
    cli.add_argument("--memory-only", action="store_true", help="Leave the throughput suite and logs untouched")
    args = cli.parse_args()
    with TemporaryDirectory() as tmp:
        source = reference_source(args.references, Path(tmp)) if args.references else ROOT
        for suite in (("memory",) if args.memory_only else ("memory", "throughput")):
            binary = Path(tmp) / (suite + (".exe" if os.name == "nt" else ""))
            command = ["go", "test", "-c"] if suite == "throughput" else ["go", "build"]
            subprocess.run([*command, "-mod=readonly", "-o", str(binary), "./" + suite], cwd=source, check=True)
            dest = ROOT / suite / "results" / ("references.txt" if args.references else suite + ".txt")
            dest.parent.mkdir(parents=True, exist_ok=True)
            partial = dest.with_suffix(".tmp")
            with partial.open("w", encoding="utf-8", newline="\n") as out:
                if suite == "memory":
                    caches = REFERENCES if args.references else ("hotter", "hotter-ttl")
                    for cache in caches:
                        for capacity in CAPS:
                            run(binary, [cache, str(capacity)], out)
                else:
                    for i in range(8):
                        print(f"Round {i + 1} of 8", flush=True)
                        for cpu, tests in (("1,2,4,8", "Cache"), ("8", "(Eviction|Large|Loading)")):
                            run(binary, ["-test.run=^$", "-test.cpu=" + cpu,
                                         "-test.bench=^Benchmark" + tests + "$", "-test.timeout=0"], out)
            partial.replace(dest)


if __name__ == "__main__":
    main()
