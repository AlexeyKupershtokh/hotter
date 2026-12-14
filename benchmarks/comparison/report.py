"""Validate counts and render the original Hotter gallery with the extended series."""

import csv
import json
import math
import statistics

from run import controls, here, new, out


def read(path):
    with path.open(encoding="utf-8-sig") as f:
        return list(csv.DictReader(f))


def write(filename, rows):
    with (out / filename).open("w", encoding="utf8", newline="") as f:
        w = csv.DictWriter(f, fieldnames=rows[0].keys())
        w.writeheader()
        w.writerows(rows)


def payload(page):
    html = (docs / (page + ".html")).read_text(encoding="utf8")
    return json.loads(html.split('id="data">', 1)[1].split("</script>", 1)[0])


docs = here.parents[1] / "docs"
d = payload("otter")
d["traces"] += payload("extra")["traces"]
old = json.loads((here.parent / "grid.json").read_text())
fresh = json.loads((here / "new.json").read_text())
assert len(old) == 31 and len(fresh) == 9 and not old.keys() & fresh.keys()
grid = old | fresh
d["traces"] = [t for t in d["traces"] if t["id"] in old]
d["series"] = [p for p in d["series"] if p["name"] in controls]
for t in d["traces"]:
    assert t["caps"] == old[t["id"]]["caps"] and t["n"] == old[t["id"]]["requests"]
    t.pop("hits")
for name, v in fresh.items():
    d["traces"].append(
        {
            "id": name,
            "name": v["name"],
            "caps": v["caps"],
            "n": v["requests"],
            "info": "New · "
            + ("Full input" if v["requests"] < 1000000 else "First million requests"),
        }
    )
assert len(d["traces"]) == len(grid) == len({t["id"] for t in d["traces"]})
hot = d["series"].pop()
check = "Fido-limited"
extraColors = {
    "TinyLFU": "#00827e",
    "S3-FIFO": "#0062a1",
    "SIEVE": "#855320",
    "Fido": "#bd1668",
    "2Q": "#394650",
    check: "#d18dbe",
}
assert list(extraColors) == new + [check]
d["series"] += [{"id": p, "name": p, "color": c} for p, c in extraColors.items()] + [
    hot
]
policies = [p["name"] for p in d["series"]]
colors = {p["name"]: p["color"] for p in d["series"]}
assert set(policies) == set(controls + new + [check])
regular = [p for p in policies if p != check]
online = [p for p in regular if p != "Optimal"]
hits = {}
raw = []
for path, source in [
    (docs / "data" / "otter.csv", "archive"),
    (docs / "data" / "extra.csv", "archive"),
    (out / "original.csv", "original"),
    (out / "extra.csv", "extra"),
    (out / "reserve.csv", "reserve"),
]:
    for row in read(path):
        t, p = row["trace"], row["policy"]
        if source == "archive" and (t not in old or p not in controls):
            continue
        c, n, h = [int(row[x]) for x in ["capacity", "requests", "hits"]]
        assert c in grid[t]["caps"] and n == grid[t]["requests"] and 0 <= h <= n
        assert (t, c, p) not in hits and abs(h * 100 / n - float(row["hit_pct"])) < 1e-8
        hits[t, c, p] = h
        raw.append(
            {
                "trace": t,
                "policy": p,
                "capacity": c,
                "requests": n,
                "hits": h,
                "hit_pct": h * 100 / n,
                "source": source,
            }
        )
assert len(hits) == len(grid) * 8 * len(policies), len(hits)
for t in d["traces"]:
    key = t["id"]
    t["hits"] = [[hits[key, c, p] for c in t["caps"]] for p in policies]
    t["top"] = max(10, math.ceil(max(map(max, t["hits"])) * 10 / t["n"]) * 10)
    t["tick"] = 5 if t["top"] <= 40 else 10
    for c in t["caps"]:
        for p in online + [check]:
            if hits[key, c, p] > hits[key, c, "Optimal"]:
                print("Above offline bound", key, c, p)
                assert p == "Fido"
write("all.csv", sorted(raw, key=lambda r: (r["trace"], r["capacity"], r["policy"])))


def mean(ts, p):
    return statistics.fmean(
        hits[t, c, p] * 100 / grid[t]["requests"] for t in ts for c in grid[t]["caps"]
    )


def wins(ts, p):
    return sum(
        hits[t, c, p] > max(hits[t, c, q] for q in online if q != p)
        for t in ts
        for c in grid[t]["caps"]
    )


def rank(ts):
    return sorted(online, key=lambda p: -mean(ts, p))


ordered = rank(grid)
summary = [
    {
        "policy": p,
        "original": mean(old, p),
        "additional": mean(fresh, p),
        "overall": mean(grid, p),
        "gap_pp": mean(grid, "Optimal") - mean(grid, p),
        "strict_wins": wins(grid, p) if p in online else "",
    }
    for p in ordered + ["Optimal", check]
]
write("summary.csv", summary)
pertrace = []
for t in d["traces"]:
    k = t["id"]
    rates = {p: mean([k], p) for p in policies}
    pertrace.append(
        dict(
            trace=k,
            name=t["name"],
            suite="new" if k in fresh else "original",
            winner=" / ".join(
                p for p in online if rates[p] == max(rates[q] for q in online)
            ),
            **rates,
        )
    )
write("by-trace.csv", pertrace)
rows = ""
for r in summary[:-1]:
    p = r["policy"]
    cells = ""
    for col, group in [("original", old), ("additional", fresh), ("overall", grid)]:
        win = p == rank(group)[0]
        cells += f'<td class="{"win" if win else ""}"><span class="meter" style="width:{r[col] * 1.6:.3f}%;background:{colors[p]}"></span><b>{r[col]:.3f}%</b></td>'
    rows += f'<tr><td><i style="background:{colors[p]}"></i>{p}</td>{cells}<td>{r["gap_pp"]:.3f}</td><td>{r["strict_wins"]}</td></tr>'
traceRows = ""
for r in pertrace:
    traceRows += (
        f'<tr><td><a href="#{r["trace"]}">{r["name"]}</a></td><td>{r["winner"]}</td>'
        + "".join(
            f'<td class="{"win" if p in r["winner"].split(" / ") else ""}">{r[p]:.2f}</td>'
            for p in ordered + ["Optimal"]
        )
        + "</tr>"
    )
options = "".join(f'<option value="{i}">{p}</option>' for i, p in enumerate(policies))
links = " · ".join(f'<a href="{v["url"]}">{v["name"]}</a>' for v in fresh.values())
reserve = mean(grid, "Fido") - mean(grid, check)
alternative = [check if p == "Fido" else p for p in online]


def strict(p):
    return sum(
        hits[t, c, p] > max(hits[t, c, q] for q in alternative if q != p)
        for t in grid
        for c in grid[t]["caps"]
    )


print("Limited wins", strict(check), "Hotter wins in same comparison", strict("Hotter"))

diffs = [
    (abs(hits[t, c, "Fido"] - hits[t, c, check]) * 100 / grid[t]["requests"], t, c)
    for t in grid
    for c in grid[t]["caps"]
]
maximum, mt, mc = max(diffs)
head = (here / "layout.html").read_text(encoding="utf8")
for k, v in {
    "css": (here.parent / "base.css").read_text(encoding="utf8"),
    "rows": rows,
    "limitedWins": strict(check),
    "hotWins": strict("Hotter"),
    "traceRows": traceRows,
    "traceHeads": "".join(f"<th>{p}</th>" for p in ordered + ["Optimal"]),
    "options": options,
    "links": links,
    "reserve": f"{reserve:+.3f}",
    "limited": f"{mean(grid, check):.3f}",
    "maximum": f"{maximum:.3f}",
    "mt": mt,
    "mc": mc,
}.items():
    head = head.replace("{{" + k + "}}", str(v))
gallery = (here.parent / "gallery.html").read_text(encoding="utf8")


def sub(old, new):
    global gallery
    assert old in gallery, old
    gallery = gallery.replace(old, new)


sub(
    "const presets={all,orig:all.slice(0,7),wr:[0,all.length-1]};",
    """const main=all.filter(i=>P[i].id!=='Fido-limited'),hot=all.length-1;
const presets={all:main,orig:[...all.slice(0,7),hot],fresh:[0,7,8,9,10,11,hot],wr:[0,hot],reserve:[10,12],top:[0,6,7,hot]};""",
)
sub("let selected=new Set(all);", "let selected=new Set(main);")

sub('P[i].id!=="optimal"', 'P[i].id!=="optimal"&&P[i].id!=="Fido-limited"')
sub('P[i].id==="optimal"?-1', '(P[i].id==="optimal"||P[i].id==="Fido-limited")?-1')

sub('P.length+" series · "', '"13 серий и проверка Fido · "')
sub('" traces · 8 capacities each · "', '" трасс · 8 ёмкостей · "')
sub('" measurements"', '" точек"')
sub("Toggle across all charts", "Переключить на всех графиках")
sub("All values by capacity", "Все значения по ёмкостям")
sub("Download SVG", "Скачать SVG")
sub("requests per point", "запросов на точку")
sub("Capacity <select", "Ёмкость <select")
sub(
    'const el=document.createElement("article");',
    'if(t.info.startsWith("New"))a.className="new";const el=document.createElement("article");',
)
sub("DATASET_HERE", json.dumps(d, separators=(",", ":")))
(out / "index.html").write_text(head + gallery, encoding="utf8")
print("Validated", len(hits), "cells.", out / "index.html")
for r in summary:
    print(
        r["policy"],
        *[round(r[k], 3) for k in ("original", "additional", "overall")],
        r["strict_wins"],
    )
