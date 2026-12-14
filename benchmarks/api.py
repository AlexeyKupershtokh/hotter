"""Collect real library results, with one process and an empty cache per cell."""
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
import argparse, csv, json, os, subprocess

here = Path(__file__).resolve().parent
grid = json.loads((here / "grid.json").read_text())
modes = ["Hotter", "One", "SmoothAPI"]

def collect(directory, output, traces, jobs):
    exe = here / ".work" / ("hitrate.exe" if os.name == "nt" else "hitrate")
    exe.parent.mkdir(exist_ok=True)
    subprocess.run(["go","build","-o",exe,"benchmarks/cmd/hitrate/main.go"],cwd=here.parent,check=True)
    output.parent.mkdir(exist_ok=True,parents=True)
    def cell(task):
        t,c,m=task
        raw=subprocess.check_output([exe,"-data",directory,"-trace",t,"-capacity",str(c),"-mode",m],text=True)
        n,h,shards=map(int,raw.split())
        if n!=grid[t]["requests"] or not 0<=h<=n: raise ValueError(task)
        return t,m,c,n,h,100*h/n,shards
    todo=[(t,c,m) for t in traces for c in grid[t]["caps"] for m in modes]
    with output.open("w",newline="") as stream, ThreadPoolExecutor(jobs) as pool:
        out=csv.writer(stream,lineterminator="\n")
        out.writerow(["trace","policy","capacity","requests","hits","hit_pct","shards"])
        for i,row in enumerate(pool.map(cell,todo),1):
            out.writerow(row)
            if i%24==0:
                stream.flush()
                print(i,len(todo),row[0],flush=True)

if __name__=="__main__":
    cli=argparse.ArgumentParser()
    cli.add_argument("--data",type=Path,required=True)
    cli.add_argument("--output",type=Path,required=True)
    cli.add_argument("--jobs",type=int,default=4)
    cli.add_argument("--traces",default=",".join(grid))
    args=cli.parse_args()
    collect(args.data,args.output,args.traces.split(","),args.jobs)
