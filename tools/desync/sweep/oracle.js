// Drives an external engine compiled to WebAssembly (bwsim) for sweep.
// usage: node oracle.js <engine.wasm> <data.pack.gz | data dir> <replay.rep> [unit pool of the Go engine, default 1700]
// Reads requests on stdin, one per line, frames non-decreasing:
//   d F H [hp]               -> "d F =" when the state hash is H (with hit points when hp is 1), else
//                               "d F <m,g;...12 players>|<idx,type,owner,x,y,flags,hp;...>"
//   c F owner multi i1 i2... -> "c F <inconsistent 0|1>"   (indexes are the engine's index modulo the Go engine's unit pool)
//   e                        -> "e <frame>" and exit
// Answers "ready <endFrame>" after loading, or "error <msg>".
const fs = require('fs'), path = require('path'), zlib = require('zlib');
const [, , wasmPath, dataPath, repPath, poolArg] = process.argv;
const POOL = Number(poolArg || 1700);
const out = s => fs.writeSync(1, s + '\n');
function fail(msg) { out('error ' + msg); process.exit(0); }

let b;
try {
  b = new WebAssembly.Instance(new WebAssembly.Module(fs.readFileSync(wasmPath)), {}).exports;
} catch (e) { fail('wasm ' + e.message); }
const mem = () => new Uint8Array(b.memory.buffer);
const put = u8 => { const p = b.bw_alloc(BigInt(u8.length)); mem().set(u8, Number(p)); return p; };
const addFile = (name, data) => { const n = new TextEncoder().encode(name); b.bw_add_file(put(n), BigInt(n.length), put(data), BigInt(data.length)); };

function walk(dir, base) {
  for (const n of fs.readdirSync(dir)) {
    const f = path.join(dir, n);
    if (fs.statSync(f).isDirectory()) walk(f, base + n + '/'); else addFile(base + n, fs.readFileSync(f));
  }
}

try {
  if (dataPath.endsWith('.gz')) {
    const d = zlib.gunzipSync(fs.readFileSync(dataPath));
    const hl = d.readUInt32LE(0);
    let c = 4 + hl;
    for (const a of JSON.parse(d.subarray(4, c).toString())) { addFile(a.name, d.subarray(c, c + a.len)); c += a.len; }
  } else walk(dataPath, '');
} catch (e) { fail('data ' + e.message); }

let endFrame = 0;
try {
  const raw = fs.readFileSync(repPath);
  let cap = 8 << 20, buf = b.bw_alloc(BigInt(cap)), rep = null;
  const rp = put(raw);
  for (;;) {
    const n = Number(b.bw_rep_to_drpl(rp, BigInt(raw.length), buf, BigInt(cap)));
    if (n) { rep = mem().slice(Number(buf), Number(buf) + n); break; }
    if (cap >= 64 << 20) fail('rep_to_drpl');
    cap *= 2; buf = b.bw_alloc(BigInt(cap));
  }
  const rc = b.bw_load(put(rep), BigInt(rep.length));
  if (rc !== 1) fail('bw_load ' + rc);
  const info = b.bw_alloc(28n);
  b.bw_map_info(info);
  endFrame = new DataView(b.memory.buffer, Number(info), 28).getUint32(24, true);
} catch (e) { fail('load ' + e.message); }

const UNIT = 72, MAXU = 4000;
const ubuf = b.bw_alloc(BigInt(UNIT * MAXU)), pbuf = b.bw_alloc(480n);
let snapFrame = -1, snap = null;

function stepTo(f) {
  while (Number(b.bw_current_frame()) < f) {
    const before = Number(b.bw_current_frame());
    b.bw_step(Math.min(64, f - before));
    if (Number(b.bw_current_frame()) === before) return false;
  }
  return true;
}

function units() {
  const fr = Number(b.bw_current_frame());
  if (fr === snapFrame) return snap;
  const n = Number(b.bw_hud_units(ubuf, BigInt(UNIT * MAXU)));
  const dv = new DataView(b.memory.buffer, Number(ubuf), n * UNIT);
  snap = [];
  for (let i = 0; i < n; i++) {
    const s = i * UNIT;
    snap.push({ index: dv.getUint32(s, true), type: dv.getUint16(s + 4, true), owner: dv.getUint8(s + 6), fl: dv.getUint8(s + 7) & 3, x: dv.getInt32(s + 8, true), y: dv.getInt32(s + 12, true), hp: dv.getInt32(s + 16, true) });
  }
  // A dying unit (0 hp) has no tag in the Go engine's test either.
  snap.byIndex = new Map(snap.filter(u => u.hp > 0).map(u => [u.index % POOL, u]));
  snap.sorted = [...snap].sort((p, q) => p.index % POOL - q.index % POOL);
  snapFrame = fr;
  return snap;
}

function resources() {
  if (Number(b.bw_hud_players(pbuf, 480n)) !== 12) return null;
  const dv = new DataView(b.memory.buffer, Number(pbuf), 480);
  const r = [];
  for (let p = 0; p < 12; p++) r.push([dv.getInt32(p * 40, true), dv.getInt32(p * 40 + 4, true)]);
  return r;
}

// Must match stateHash in main.go.
function stateHash(us, res, withHP) {
  let h = 2166136261 >>> 0;
  const add = v => { h = Math.imul((h ^ v) >>> 0, 16777619) >>> 0; };
  for (const u of us) { add(u.index % POOL); add(u.type); add(u.owner); add(u.x); add(u.y); add(u.fl); if (withHP) add(u.hp); }
  for (const [m, g] of res || []) { add(m); add(g); }
  return h >>> 0;
}

const ibuf = Buffer.alloc(1 << 16);
let pending = '';
function* lines() {
  for (;;) {
    let nl;
    while ((nl = pending.indexOf('\n')) >= 0) { const l = pending.slice(0, nl); pending = pending.slice(nl + 1); yield l; }
    let n;
    try { n = fs.readSync(0, ibuf, 0, ibuf.length, null); } catch (e) { if (e.code === 'EAGAIN') continue; if (e.code === 'EOF') return; throw e; }
    if (n === 0) return;
    pending += ibuf.toString('latin1', 0, n);
  }
}

out('ready ' + endFrame);
for (const line of lines()) {
  const a = line.split(' ');
  if (a[0] === 'e') { stepTo(endFrame); out('e ' + Number(b.bw_current_frame())); break; }
  const f = Number(a[1]);
  const reached = stepTo(f);
  if (a[0] === 'd') {
    if (!reached) { out('d ' + f + ' end'); continue; }
    const us = units(), res = resources();
    if (a[2] !== undefined && stateHash(us.sorted, res, a[3] === '1') === Number(a[2])) { out('d ' + f + ' ='); continue; }
    out('d ' + f + ' ' + (res || []).map(r => r.join(',')).join(';') + '|' + us.map(u => `${u.index % POOL},${u.type},${u.owner},${u.x},${u.y},${u.fl},${u.hp}`).join(';'));
  } else if (a[0] === 'c') {
    const owner = Number(a[2]), multi = a[3] === '1', m = units().byIndex;
    let bad = 0;
    for (let i = 4; i < a.length; i++) {
      const u = m.get(Number(a[i]));
      if (!u || (multi && u.owner !== owner)) { bad = 1; break; }
    }
    out('c ' + f + ' ' + bad);
  }
}
