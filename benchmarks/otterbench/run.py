"""Run only standalone Hotter using the fork's throughput and memory protocol."""

import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parent


def run(binary, args, out):
    data = subprocess.check_output([str(binary), *args], cwd=ROOT, text=True)
    data = "".join(line.rstrip() + "\n" for line in data.splitlines())
    out.write(data)
    out.flush()
    print(data, end="", flush=True)


def main():
    with TemporaryDirectory() as tmp:
        for suite in ("memory", "throughput"):
            binary = Path(tmp) / (suite + (".exe" if os.name == "nt" else ""))
            command = ["go", "test", "-c"] if suite == "throughput" else ["go", "build"]
            subprocess.run([*command, "-o", str(binary), "./" + suite], cwd=ROOT, check=True)
            dest = ROOT / suite / "results" / (suite + ".txt")
            dest.parent.mkdir(parents=True, exist_ok=True)
            partial = dest.with_suffix(".tmp")
            with partial.open("w", encoding="utf-8", newline="\n") as out:
                if suite == "memory":
                    for capacity in (1000, 10000, 25000, 100000, 1000000):
                        run(binary, ["hotter", str(capacity)], out)
                else:
                    for i in range(8):
                        print(f"Round {i + 1} of 8", flush=True)
                        for cpu, tests in (("1,2,4,8", "Cache"), ("8", "(Eviction|Large|Loading)")):
                            run(binary, ["-test.run=^$", "-test.cpu=" + cpu,
                                         "-test.bench=^Benchmark" + tests + "$", "-test.timeout=0"], out)
            partial.replace(dest)


if __name__ == "__main__":
    main()
