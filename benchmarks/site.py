"""Generate the static Pages site from measured hits, durations and heap deltas."""
import argparse, csv, html, json, math, shutil
from collections import defaultdict
from pathlib import Path
from statistics import median, mean

base=Path(__file__).resolve().parent
repo="https://github.com/AlexeyKupershtokh/hotter"
revision="d280b153f762a84d38d6de9976dfbb33632eb008"
cli=argparse.ArgumentParser(description=__doc__)
cli.add_argument("--out",type=Path,default=base.parent/"docs")
cli.add_argument("--run",type=Path,help="Overlay new complete cells on the published data in a separate site")
args=cli.parse_args()
out=args.out.resolve()
source=base.parent/"docs/data"
if args.run and out==source.parent:cli.error("use --out with --run to keep the original snapshot")
out.mkdir(parents=True,exist_ok=True)
data=out/"data"
if source!=data:shutil.copytree(source,data,dirs_exist_ok=True)
(out/".nojekyll").touch()
grid=json.loads((base/"grid.json").read_text())
def rows(f):
    with (data/f).open(newline="",encoding="utf-8") as file:return list(csv.DictReader(file))
def write(f,records):
    with (data/f).open("w",newline="",encoding="utf-8") as file:
        w=csv.DictWriter(file,fieldnames=records[0],lineterminator="\n")
        w.writeheader()
        w.writerows(records)

if args.run:
    for f in ["hotter.csv","smooth/runs.csv","smooth/extra/runs.csv","smooth/scaling.csv","smooth/heap.csv","smooth/pooled.csv","smooth/repeats.csv"]:
        new=args.run/f
        if not new.exists():continue
        with new.open(newline="") as file: values=list(csv.DictReader(file))
        if not values:raise ValueError(new)
        if f.endswith("runs.csv") or f=="hotter.csv":
            old=rows(f)
            key=lambda r:(r["trace"],r["policy"],r["capacity"])
            idx={key(r):r for r in old}
            for r in values:
                original=idx[key(r)]
                original.update(r)
                if "source" in original:original.update(source="replay",seconds="")
            values=old
        write(f,values)

links={"index":"Overview","guide":"WaitRank","otter":"Otter traces","extra":"More traces","performance":"Speed & memory","measurements":"All runs"}
def page(key,body,script=""):
    nav="".join(f'<a class="{"active" if key==slug else ""}" href="{slug}.html">{title}</a>' for slug,title in links.items())
    notice='<p class="strap">Local replay · New measurements over the published reference data</p>' if args.run else ''
    result=f'''<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Hotter · {links[key]}</title><style>{(base/"base.css").read_text(encoding="utf-8")}</style></head>
<body><main><div class="top"><a class="brand" href="index.html">Hotter</a>{nav}<a href="{repo}">GitHub ↗</a></div>
{notice}{body}
<footer>Hotter · Apache-2.0 &nbsp; / &nbsp; <a href="{repo}/tree/main/benchmarks">Reproduce the measurements</a> &nbsp; / &nbsp; <a href="https://github.com/maypok86/otter">Inspired by Otter</a></footer>
</main>''' + (script or "</body></html>")
    (out/(key+".html")).write_text(result,encoding="utf-8")
def table(head,body):
    return '<div class="scroll"><table><thead><tr>'+''.join(f'<th>{x}</th>' for x in head)+'</tr></thead><tbody>'+''.join('<tr>'+''.join(f'<td>{x}</td>' for x in row)+'</tr>' for row in body)+'</tbody></table></div>'

main="zipf s3 ds1 p8 gli oltp scarab mixed p3".split()
more=[r['trace'] for r in rows("smooth/extra/summary.csv")]
if set(grid)!=set(main+more):raise ValueError("trace set mismatch")
names=dict(zip(main,"Zipf S3 DS1 P8 Glimpse OLTP Scarab Mixed P3".split()))
names.update(dict(zip(more,["Alibaba 119","Tencent 10011","CloudPhysics W87","Twitter 10","Meta CDN","Meta KV","MSR proj1","Meta Storage 3","MSR prn1","MSR proj0","Meta Storage 2","Wikipedia U","Tencent Photo 2","MSR hm0","MSR prn0","Meta Storage 1","Wikipedia T","Tencent Photo 1","Twitter 52","CloudPhysics IO","Corda","LOOP"])))
extents={r["trace"]:r["extent"] for r in rows("smooth/extra/summary.csv")}
series="otter theine ristretto sturdyc arc lru optimal LitePlus WaitRank2 WaitRank Lite SIEVE S3-FIFO VoteCache Adaptive Smooth One SmoothAPI Hotter".split()
colors=dict(zip(series,"5470c6 91cc75 fac858 ee6666 ea7ccc 9a60b4 6e7074 00715f cc3e14 33516d 27a4d5 91813d 2f4554 a44277 d10055 391aaa 008e9b 8b52d0 e14b0c".split()))
labels=dict(LitePlus="Lite+ sim",WaitRank2="WaitRank v2",WaitRank="WaitRank v1",Lite="WaitRank Lite",Adaptive="Adaptive sim",Smooth="Smooth sim",One="Hotter Lite+ · 1",SmoothAPI="Hotter Smooth · 1",Hotter="Hotter default")
obs={}
for path in ["smooth/runs.csv","smooth/extra/runs.csv","hotter.csv"]:
    for r in rows(path):
        t=r["trace"]
        c,n,h=int(r["capacity"]),int(r["requests"]),int(r["hits"])
        p="otter" if r["policy"]=="Otter" else r["policy"]
        k=t,c,p
        if k in obs or c not in grid[t]["caps"] or n!=grid[t]["requests"] or not 0<=h<=n or abs(h*100/n-float(r["hit_pct"]))>1e-7:raise ValueError(k)
        obs[k]=h
if len(obs)!=2952:raise ValueError(f"Expected 2952 measurements, found {len(obs)}")
def gallery(key,traces,ps):
    extra=key=="extra"
    entries=[]
    for t in traces:
        caps,n=grid[t]["caps"],grid[t]["requests"]
        matrix=[[obs[t,c,p] for c in caps] for p in ps]
        top=max(10,math.ceil(max(map(max,matrix))*10/n)*10)
        desc="First million requests" if extents.get(t)=="prefix" else ("Generated stream" if t=="zipf" else "Full input")
        entries.append(dict(id=t,name=names[t],n=n,caps=caps,hits=matrix,top=top,tick=5 if top<=40 else 10,info=desc))
    payload=dict(traces=entries,extra=extra,revision=revision,series=[dict(id=p,name=labels.get(p,p),color="#"+colors[p]) for p in ps])
    script=(base/"gallery.html").read_text(encoding="utf-8").replace("DATASET_HERE",json.dumps(payload,separators=(",",":")))
    heading="Additional datasets" if extra else "Otter simulator traces"
    note="Eight capacities at 1, 2, 3, 5, 7, 10, 15 and 20% of unique keys, rounded down. Nine full inputs and thirteen prefixes. Corda and LOOP also form Mixed." if extra else "The eight original capacities for each Otter trace, in slots. Mixed runs Corda, LOOP and Corda again without resetting the cache. Zipf uses seed 1. Optimal is an offline upper bound."
    opts="".join(f'<option value="{i}">{labels.get(p,p)}</option>' for i,p in enumerate(ps))
    page(key,f'''<header><div><h1>{heading}</h1><p id="subtitle"></p></div><button id="save">Download CSV</button></header>
<p>{note}</p><p><strong>Hotter default</strong> uses Lite+ and automatic sharding. “· 1” uses one shard. All three use the public API. The other WaitRank lines show policy simulations. <a href="guide.html">How the policies work</a></p>
<nav aria-label="Traces"></nav>
<div class="tools"><div class="buttons"><button data-preset="all">All {len(ps)}</button><button data-preset="orig">{"Earlier series" if extra else "Original seven"}</button><button data-preset="wr">Otter + Hotter</button><button data-preset="trio">Default + Smooth vs Otter</button></div>
<div class="line"><label><input id="delta" type="checkbox"> Difference in pp vs</label><select aria-label="Reference" id="baseline">{opts}</select></div></div>
<div id="charts"></div><p>Each point is one cold start with equal entry limits. Hover or tap a capacity to inspect its hit ratio. Toggle a series in any legend to update every plot. Random sampling can change results on replay. The tables highlight the best online hit ratio.</p>
<p><a id="src">Otter configs</a> · <a id="docs">Original charts</a> · <a href="measurements.html">Data and protocol</a></p>''',script)

gallery("otter",main,series)
gallery("extra",more,"otter LitePlus Adaptive Smooth WaitRank2 SIEVE One SmoothAPI Hotter".split())

# Throughput uses pooled wall time within each pass. Percentiles use latency passes.
rates=defaultdict(list)
times=defaultdict(lambda:[0,0])
for r in rows("smooth/scaling.csv"):
    if r["pass"]!="rate":continue
    t,p,w=r["trace"],r["policy"],int(r["workers"])
    n,e=int(r["requests"]),int(r["elapsed_ns"])
    rates[t,p,w].append(1000*n/e)
    if t in ("p3","s3","p8","ds1","twitter"):
        pair=times[p,w,r["rep"]]
        pair[0]+=n
        pair[1]+=e
for (p,w,i),(n,e) in times.items():
    if n!=4500000:raise ValueError("Incomplete performance pass")
    rates["total",p,w].append(1000*n/e)
for r in rows("smooth/pooled.csv"):
    for q in ["p50","p95","p99","p999"]:
        rates[q,r["policy"],int(r["workers"])].append(int(r[q+"_ns"])/1000)
for r in rows("smooth/heap.csv"):
    rates["heap",r["policy"],int(r["capacity"])].append(int(r["heap_delta"])/int(r["capacity"]))
lines={"Otter":"#5470c6","Lite+":"#df4f16","Adaptive":"#00715f","Smooth":"#652ca5"}
workers=[1,2,4,8,12]
caps=[10000,100000,500000]
def graph(t,title,xs=workers):
    vals={p:[median(rates[t,p,i]) for i in xs] for p in lines}
    upper=max(map(max,vals.values()))
    tick=next(i for i in [.05,.1,.25,.5,1,1.5,2,4,5,10,20,25,30,40,50,100] if i*5>=upper)
    xx=lambda j:52+360*j/(len(xs)-1)
    yy=lambda v:199-35*v/tick
    svg=f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 456 265" role="img" aria-label="{title}" font-family="system-ui,sans-serif" font-size="13" fill="#404650"><title>{title}</title>'
    for i in range(6):
        y=yy(i*tick)
        svg+=f'<path d="M43 {y}H433" stroke="#dce4ef"/><text x="36" y="{y+4}" text-anchor="end">{i*tick:g}</text>'
    for i,w in enumerate(xs):
        svg+=f'<text x="{xx(i)}" y="221" text-anchor="middle">{w:,}</text>'
    for j,(p,color) in enumerate(lines.items()):
        pts=' '.join(f'{xx(i)},{yy(v):.2f}' for i,v in enumerate(vals[p]))
        svg+=f'<polyline points="{pts}" stroke="{color}" stroke-width="2.4" fill="none"/>'
        for i,v in enumerate(vals[p]):
            svg+=f'<circle cx="{xx(i)}" cy="{yy(v):.2f}" r="{5-.65*j}" stroke="{color}" fill="white" stroke-width="1.7"><title>{p} · {xs[i]:,} · {v:.3f}</title></circle>'
        svg+=f'<rect x="{19+j*109}" y="243" width="17" height="9" fill="{color}"/><text x="{41+j*109}" y="252">{p}</text>'
    cols=["Slots" if t=="heap" else "Workers",*lines]
    points=[[f"{i:,}"]+[f"{median(rates[t,p,i]):.3f}" for p in lines] for i in xs]
    return f'<section class="panel"><h2>{title}</h2><p>By {"capacity" if t=="heap" else "worker count"} · median</p>'+svg+'</svg><details><summary>Exact values</summary>'+table(cols,points)+'</details></section>'

figures=[graph("total","Throughput · M requests/s"),graph("p99","p99 latency · µs"),graph("heap","Live heap · bytes/slot",caps),graph("p50","p50 latency · µs"),graph("p95","p95 latency · µs"),graph("p999","p99.9 latency · µs")]
for t,label in zip(["hits","same","misses","p3","s3","p8","ds1","twitter"],["All hits","One hot key","All misses","P3","S3","P8","DS1","Twitter 52"]):
    figures.append(graph(t,label+" · M requests/s"))
page("performance",'''<h1>Speed and memory</h1>
<p class="intro">Windows amd64 · Ryzen 5 5600 · Go 1.27.5. Earlier public API measurements of the same cache implementation, before the package rename. Lite+ is Hotter’s default. Otter uses its default executor here.</p>
<div class="split">'''+''.join(figures[:6])+'''</div>
<section class="prose"><h2>Reading the measurements</h2>
<p>Four rotated passes at each worker count. Each pass covers a million requests each from P3, S3, P8 and DS1, and half a million from Twitter 52. We start halfway through each trace with a warm-up of up to twice the capacity. Capacity is 5% of distinct keys. Throughput divides total requests by total elapsed time. Latencies come from separate passes sampling one request per 16. The median of each pooled percentile is shown above.</p>
<p>The heap chart measures the median of five differences in Go HeapAlloc after GC using uint64 keys and values. It includes the preallocated slots. It does not measure process RSS or peak memory. Larger objects change the result. Shards allow independent updates, but a very hot key concentrates lock contention. Check the all-hit cases below before extrapolating from mixed traffic.</p>
<p><a href="data/smooth/scaling.csv">Raw timings</a> · <a href="data/smooth/pooled.csv">Latency passes</a> · <a href="data/smooth/heap.csv">Heap samples</a></p></section>
<h1>Individual workloads</h1><p class="intro">The three synthetic workloads use a capacity of 100,000. They are excluded from the five-trace aggregate.</p><div class="split">'''+''.join(figures[6:])+'</div>')

archive=defaultdict(list)
for path in sorted(data.rglob("*.csv")):
    sub=path.relative_to(data)
    group=sub.parts[0] if len(sub.parts)>1 else "initial"
    with path.open() as f:count=sum(1 for _ in f)-1
    archive[group].append(f'<a href="data/{sub.as_posix()}">{sub.as_posix()} ({count:,})</a>')
def summary(ts):
    def stats(tgroup):
        return [f'{mean(100*obs[t,c,p]/grid[t]["requests"] for t in tgroup for c in grid[t]["caps"]):.3f}%' for p in ["otter","Hotter","One","SmoothAPI"]]
    return stats(ts)
columns=["Traces","Otter","Hotter default","Lite+ · 1","Smooth · 1"]
summaryTable=table(columns,[[text,*summary(ts)] for text,ts in [("Otter grid",main),("Additional",more)]])
def bytrace(t):
    link="otter" if t in main else "extra"
    return [f'<a href="{link}.html#{t}">{names[t]}</a>',*summary([t])]
page("measurements",'''<h1>Measurements</h1><p class="intro">Equal weight per capacity and trace. Hit ratios use the public libraries on the same input at equal entry limits. One cold run per point. Smooth was developed on the original workloads. Small differences may change across runs.</p>
<section class="prose"><h2>Public API results</h2>'''+summaryTable+'<br>'+table(columns,[bytrace(t) for t in main+more])+'''<p><a href="data/hotter.csv">744 Hotter API measurements</a> · <a href="data/smooth/runs.csv">Otter grid</a> · <a href="data/smooth/extra/runs.csv">Extra datasets</a></p></section>
<section class="prose"><h2>Protocol and provenance</h2><p>We call GetIfPresent and insert on a miss. Hotter default uses automatic sharding. Each “· 1” series uses one shard. Otter uses the original simulator adapter with a synchronous executor, adaptive W-TinyLFU and initial capacity equal to the limit. The benchmark counts requests, ignoring object size and future-use hints. The offline optimal policy is the only one with access to future requests.</p>
<p>The original grid includes 16 earlier series and three new API series. The additional grid includes six earlier series and three new ones. The old WaitRank curves use sequential policy simulations, including a fixed seed and hash. Randomized production hashes and partitioning can change admission decisions. Capacity labels follow Otter’s equally spaced categories.</p>
<p>Inputs come from <a href="https://github.com/maypok86/otter/tree/d280b153f762a84d38d6de9976dfbb33632eb008/benchmarks/simulator">Otter</a>, <a href="https://github.com/1a1a11a/libCacheSim/tree/9fb64effd98517b3939f64b1da806be0ade518fa/data">libCacheSim</a> and <a href="https://github.com/cacheMon/cache_dataset">CacheMon</a> (CC BY 4.0). The runner decodes object IDs and truncates selected streams to their first million requests. The archive contains aggregate results. The traces remain with their providers.</p>
<h2>CSV archive</h2><p>The snapshot includes previous experiments, exploratory tuning, summaries and repeat runs. Some files overlap. Row counts do not represent independent observations. Historical files keep their original names and units. The replay updates inputs to the charts, leaving historic summaries as published.</p>'''+''.join(f'<details class="archive"><summary>{key} · {len(files)} files</summary>'+''.join(files)+'</details>' for key,files in archive.items())+'</section>')
for key in ["index","guide"]:
    page(key,(base/(key+".html")).read_text(encoding="utf-8").replace("SUMMARY_TABLE",summaryTable))
print("Verified",len(obs),"points across",len(grid),"traces. Site:",out)
