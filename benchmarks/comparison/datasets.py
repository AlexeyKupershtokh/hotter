"""Retrieve only 1M leading requests, lock the exact decoded keys."""

import hashlib
import json
import subprocess
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import numpy as np
import zstandard as zstd

here = Path(__file__).resolve().parent
base = "https://s3.amazonaws.com/cache-datasets/cache_dataset_oracleGeneral/"
sources = {
    "think1": ("ThinkAhead C1", "2026-alibaba-thinkahead/c1"),
    "think2": ("ThinkAhead C2", "2026-alibaba-thinkahead/c2"),
    "think3": ("ThinkAhead C3", "2026-alibaba-thinkahead/c3"),
    "kv24": ("Meta KV · Jan 2024", "2022_metaKV/202401_kv_traces_all_sort.csv"),
    "wiki16": ("Wikipedia · 2016u", "2019_wiki/wiki_2016u"),
    "msrproxy": ("MSR · PRXY 0", "2007_msr/msr_prxy_0"),
    "msrusr": ("MSR · USR 1", "2007_msr/msr_usr_1"),
    "rnha": ("Meta CDN · RNHA", "2022_metaCDN/meta_rnha"),
    "tw1": ("Twitter · Cluster 1", "2020_twitter/cluster1"),
}


def digest(b):
    return hashlib.sha256(b).hexdigest()


def get(name):
    label, path = sources[name]
    url = (
        base + path + ".oracleGeneral" + (".sample10" if name == "tw1" else "") + ".zst"
    )
    tmp = here.parent / ".work" / "comparison" / (name + ".zst")
    tmp.parent.mkdir(exist_ok=True, parents=True)
    if name in ("think2", "think3"):
        expected = {"think2": 840814, "think3": 914240}[name]
    else:
        expected = 1000000
    partial = tmp.with_suffix(".partial")
    if not tmp.exists():
        if not partial.exists():
            partial.touch()
        while True:
            with (
                partial.open("rb") as f,
                zstd.ZstdDecompressor().stream_reader(f, read_across_frames=True) as db,
            ):
                if len(db.read(24 * expected)) == 24 * expected:
                    break
            offset = partial.stat().st_size
            if offset >= 24000000:
                raise ValueError(name)
            block = subprocess.check_output(
                [
                    "curl",
                    "-fsSL",
                    "--retry",
                    "3",
                    "--range",
                    f"{offset}-{offset + 2097151}",
                    "--max-filesize",
                    "2097152",
                    "--max-time",
                    "240",
                    url,
                ]
            )
            if not block:
                raise ValueError(name)
            with partial.open("ab") as f:
                f.write(block)
        partial.replace(tmp)
    with (
        tmp.open("rb") as f,
        zstd.ZstdDecompressor().stream_reader(f, read_across_frames=True) as db,
    ):
        raw = db.read(24000000)
    assert len(raw) == 24 * expected, (name, len(raw))
    ids = np.ascontiguousarray(
        np.frombuffer(
            raw, dtype=[("t", "<u4"), ("id", "<u8"), ("size", "<u4"), ("next", "<i8")]
        )["id"]
    )
    d = len(np.unique(ids))
    caps = [d * i // 100 for i in [1, 2, 3, 5, 7, 10, 15, 20]]
    assert min(caps) > 0 and len(set(caps)) == 8
    item = {
        "name": label,
        "url": url,
        "requests": len(ids),
        "distinct": d,
        "caps": caps,
        "u64le_sha256": digest(ids),
    }
    if name in locked:
        assert locked[name] == item, name
    dest = here.parent / ".work" / "data" / (name + ".bin")
    dest.parent.mkdir(parents=True, exist_ok=True)
    if dest.exists():
        assert digest(dest.read_bytes()) == item["u64le_sha256"]
    else:
        ids.tofile(dest)
    print(name, d, flush=True)
    return name, item


if __name__ == "__main__":
    manifest = here / "new.json"
    locked = json.loads(manifest.read_text()) if manifest.exists() else {}
    with ThreadPoolExecutor(7) as pool:
        items = dict(pool.map(get, sources))
    if locked:
        assert items == locked
    else:
        manifest.write_text(json.dumps(items, indent=2) + "\n")
