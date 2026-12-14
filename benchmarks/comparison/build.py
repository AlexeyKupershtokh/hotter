"""Share the lab's trace reader, offline bound and original adapters without copying files."""

import json
import subprocess
import sys
from pathlib import Path

here = Path(__file__).resolve().parent
lab = here.parent / "lab"
work = here.parent / ".work" / "comparison"
work.mkdir(parents=True, exist_ok=True)
sys.path.insert(0, str(here.parent))
import replay

if not replay.up.exists():
    replay.build()
assert (
    subprocess.check_output(
        ["git", "-C", replay.up, "rev-parse", "HEAD"], text=True
    ).strip()
    == replay.rev
)
replay.prepare(list(replay.grid))
overlay = work / "overlay.json"
overlay.write_text(
    json.dumps(
        {
            "Replace": {
                str(here / ("lab_" + p)): str(lab / p)
                for p in ["main.go", "optimal.go", "original_test.go"]
            }
        }
    )
)
subprocess.run(
    [
        "go",
        "test",
        "-tags=comparison",
        "-overlay",
        str(overlay),
        "-c",
        "-o",
        str(work / "compare.exe"),
        ".",
    ],
    cwd=here,
    check=True,
)
