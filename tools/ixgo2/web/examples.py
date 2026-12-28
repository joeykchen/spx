"""Run a local SPX Web site against every test and tutorial, one process at a time."""
import argparse, csv, hashlib, json, re, subprocess
from pathlib import Path

parser = argparse.ArgumentParser(description=__doc__)
for key in ['spx', 'site', 'out']:
    parser.add_argument(key, type=Path)
parser.add_argument('--baseline', type=Path)
parser.add_argument('--seconds', type=int, default=3)
args = parser.parse_args()
out = args.out
out.mkdir(parents=True, exist_ok=False)
runner = Path(__file__).with_name('run.cjs')
projects = sorted(p.parent.relative_to(args.spx) for group in ['test','tutorial']
                  for p in (args.spx/group).glob('*/main.spx'))
sites = {'candidate': args.site}
if args.baseline:
    sites['baseline'] = args.baseline
versions = {k:hashlib.sha256((v/'ispx.wasm').read_bytes()).hexdigest() for k,v in sites.items()}
for name in ['runner.html','game.js','go.wasm.exec.js','engine.wasm','engine.js','engine.zip','builder.js']:
    if args.baseline:
        assert (args.baseline/name).read_bytes()==(args.site/name).read_bytes(), name
columns=['project','runtime','result','loadBuildMs','firstUpdateMs','updates','updateHz','frameGapP95ms','callbackMeanMs','callbackP95ms','notes']
with (out/'examples.tsv').open('w', newline='') as f:
    writer=csv.DictWriter(f,fieldnames=columns,delimiter='\t')
    writer.writeheader()
    for i, rel in enumerate(projects):
        for label in list(sites)[::(-1 if i%2 else 1)]:
            target=out/label/rel
            target.mkdir(parents=True)
            row={'project':str(rel),'runtime':label}
            try:
                run=subprocess.run(['node',str(runner),str(sites[label]),str(args.seconds),'start',
                                    str(args.spx/rel)],capture_output=True,timeout=20)
                log=run.stderr.decode(errors='replace')
                (target/'stderr.log').write_text(log)
                proof='SPX_CI_TEST_OK' in log
                failures=[s for s in log.splitlines() if re.search(r'PEN_DEMO_FAIL|panic:|^FAIL|^ERROR|fatal error',s)]
                if run.returncode:
                    row.update(result='build-error' if 'failed to build' in log else 'runtime-error',
                               notes=(failures or [log.strip()])[0][:300].replace('\n',' '))
                else:
                    obj=json.loads(run.stdout)
                    (target/'data.json').write_bytes(run.stdout)
                    assert obj['wasmHash']==versions[label] and obj['sameInstance'] and 'Stopped' in log
                    init=obj['history'][0]
                    measured=obj['measured']['updates']
                    def fmt(n): return '' if n is None else round(n,3)
                    exited=obj.get('exitCode')==0
                    row.update(result='exit-ok' if exited else 'started',loadBuildMs=fmt(init['buildMs']),
                        firstUpdateMs=fmt(init.get('updatesFirstMs')),updates=measured['count'],
                        notes='SPX_CI_TEST_OK' if proof else ' | '.join(failures[:2])[:300])
                    if not exited:
                        row.update(updateHz=fmt(measured['hz']),frameGapP95ms=fmt(measured['p95ms']),
                                   callbackMeanMs=fmt(obj['callbackMeanMs']),callbackP95ms=fmt(obj['callbackP95Ms']))
            except subprocess.TimeoutExpired:
                row['result']='timeout'
            writer.writerow(row)
            f.flush()
            print(label,rel,row['result'],flush=True)
