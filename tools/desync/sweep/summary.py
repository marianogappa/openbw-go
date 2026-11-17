"""Summarise sweep JSONL rows: classes per pool, and the first divergence of each game where the Go engine is
wrong, grouped by a coarse signature. usage: python3 summary.py rows.jsonl [-v]"""
import collections
import json
import sys

rows = [json.loads(l) for l in open(sys.argv[1]) if l.strip()]
verbose = '-v' in sys.argv


def category(r):
    if r['lobby'] == 'ums':
        return 'ums'
    if r['players'] <= 2:
        return '1v1'
    return {'tvb': 'tvb-team', 'melee': 'melee-team', 'ffa': 'ffa'}.get(r['lobby'], r['lobby'])


def ours_wrong(r):
    return r['class'] in ('ours-wrong', 'both-wrong/ours-first', 'both-wrong/same') or \
        r['class'].startswith('oracle-failure/ours-desynced') or r['class'] == 'ours-desynced'


print('## Classes per pool\n')
pools = collections.defaultdict(collections.Counter)
for r in rows:
    pools[(r['pool'], category(r))][r['class']] += 1
for k in sorted(pools):
    c = pools[k]
    n = sum(c.values())
    print(f"{k[0]:7} {k[1]:11} n={n:4} " + ', '.join(f'{cls}={v}' for cls, v in c.most_common()))

print('\n## Tag test (ours) per pool, games that load\n')
for pool in sorted({r['pool'] for r in rows}):
    rs = [r for r in rows if r['pool'] == pool and not r.get('error')]
    bad = [r for r in rs if r['ours']['count'] >= 20]
    o = [r for r in rs if r.get('oracle') and not r['oracle'].get('error')]
    obad = [r for r in o if r['oracle']['count'] >= 20]
    div = [r for r in o if r['diverge'] >= 0]
    print(f"{pool}: load {len(rs)}/{len([r for r in rows if r['pool'] == pool])}, ours desynced {len(bad)}, "
          f"oracle ran {len(o)}, oracle desynced {len(obad)}, state diverged {len(div)}")


def sig(r):
    u = (r.get('divergeUnits') or [{}])[0]
    a, b = u.get('ours') or {}, u.get('oracle') or {}
    t = a.get('type') or b.get('type') or '-'
    return f"{category(r)} | {r.get('divergeKind') or 'no-divergence'} | {t}"


print('\n## Games where ours is wrong, by first-divergence signature\n')
groups = collections.defaultdict(list)
for r in rows:
    if ours_wrong(r):
        groups[sig(r)].append(r)
for k, g in sorted(groups.items(), key=lambda kv: -len(kv[1])):
    print(len(g), k)
    if verbose:
        for r in g[:6]:
            u = (r.get('divergeUnits') or [{}])[0]
            print('   ', r['name'], r['map'], r['layout'], 'end', r['endFrame'], 'div', r['diverge'], 'tag', r['ours']['first'],
                  r['ours']['onset'], r['ours']['count'], 'oracle', (r.get('oracle') or {}).get('count'), json.dumps(u)[:300])
