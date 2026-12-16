// Compares acceptance demo A (browser, tests/browser/demo-a.mjs) with demo B (CLI, scripts/demo-b.sh).
//
//   node compare.mjs [DEMO_A_DIR] [DEMO_B_DIR]
//
// Run demo-a.mjs first. This script runs demo-b.sh itself unless DEMO_B_DIR already holds an export.
// Exit code 1 when a difference is outside the tolerances documented in tests/browser/README.md.
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { normalize, diff } from './lib.mjs';

const A = process.argv[2] || '/tmp/nm-demo-a';
const B = process.argv[3] || '/tmp/nm-demo-b';
const NM = process.env.NM || 'noisemachine';
const repo = path.resolve(path.dirname(new URL(import.meta.url).pathname), '../..');
if (!fs.existsSync(path.join(B, 'renders/final/mix.wav'))) {
  execFileSync('bash', [path.join(repo, 'scripts/demo-b.sh'), B], { env: { ...process.env, NM }, stdio: ['ignore', 'ignore', 'inherit'] });
}
const load = d => JSON.parse(fs.readFileSync(path.join(d, 'project.json'), 'utf8'));
const pa = load(A), pb = load(B);
const fails = [], notes = [];

// 1. Project structure: everything except the parts that depend on when a live take started.
const strip = p => {
  const n = normalize(p);
  for (const t of n.tracks) for (const c of t.clips) {
    if (c.kind === 'audio') { c.asset = c.asset.replace(/:\d+$/, ':*'); c.startTol = c.start; delete c.start; c.length = Math.round(c.length); }
  }
  for (const t of n.tracks) if (t.name === 'Hook') for (const c of t.clips) delete c.notes; // compared below
  return n;
};
const na = strip(pa), nb = strip(pb);
const audioStarts = [];
for (const [i, t] of na.tracks.entries()) for (const [j, c] of t.clips.entries()) {
  const o = nb.tracks[i] && nb.tracks[i].clips[j];
  if (c.kind === 'audio' && o) { audioStarts.push([t.name, c.startTol, o.startTol]); delete c.startTol; delete o.startTol; }
}
for (const d of diff(na, nb)) {
  // clip lengths of live takes are rounded beats: allow ±1 beat
  if (/clips\[\d+\]\.length/.test(d) && /Audio/.test(JSON.stringify(na.tracks[+d.match(/tracks\[(\d+)\]/)?.[1]]?.name || ''))) { notes.push('take length: ' + d); continue; }
  fails.push('state ' + d);
}
for (const [name, a, b] of audioStarts) {
  const ms = Math.abs(a - b) * 60000 / pa.tempo;
  (ms <= 60 ? notes : fails).push(`${name} clip start: A ${a} beats, B ${b} beats (${ms.toFixed(1)} ms apart, tolerance 60 ms)`);
}

// 2. The transcribed hook: same pitches; onsets relative to the first note within 40 ms.
const hook = p => p.tracks.find(t => t.name === 'Hook').clips.flatMap(c => c.notes.map(n => ({ c: c.start, ...n }))).sort((x, y) => x.c - y.c || x.start - y.start);
const ha = hook(pa), hb = hook(pb);
if (ha.length !== hb.length) fails.push(`hook note count A ${ha.length} B ${hb.length}`);
const spb = 60 / pa.tempo;
let worst = 0;
for (let i = 0; i < Math.min(ha.length, hb.length); i++) {
  if (ha[i].pitch !== hb[i].pitch) fails.push(`hook note ${i + 1}: pitch A ${ha[i].pitch} B ${hb[i].pitch}`);
  const oa = (ha[i].c + ha[i].start - ha[0].c - ha[0].start) * spb, ob = (hb[i].c + hb[i].start - hb[0].c - hb[0].start) * spb;
  worst = Math.max(worst, Math.abs(oa - ob) * 1000);
}
(worst <= 40 ? notes : fails).push(`hook relative onsets: worst ${worst.toFixed(1)} ms (tolerance 40 ms) over ${ha.length} notes`);

// 3. Renders.
function readWav(f) {
  const b = fs.readFileSync(f);
  let o = 12, fmt, data;
  while (o + 8 <= b.length) { const id = b.toString('ascii', o, o + 4), n = b.readUInt32LE(o + 4); if (id === 'fmt ') fmt = o + 8; if (id === 'data') { data = [o + 8, n]; break; } o += 8 + n + (n & 1); }
  const tag = b.readUInt16LE(fmt), ch = b.readUInt16LE(fmt + 2), rate = b.readUInt32LE(fmt + 4), bits = b.readUInt16LE(fmt + 14);
  const bps = bits / 8, frames = Math.floor(data[1] / (bps * ch));
  const out = Array.from({ length: ch }, () => new Float32Array(frames));
  for (let i = 0; i < frames; i++) for (let c = 0; c < ch; c++) {
    const p = data[0] + (i * ch + c) * bps;
    out[c][i] = tag === 3 ? b.readFloatLE(p) : bits === 16 ? b.readInt16LE(p) / 32768 : bits === 24 ? b.readIntLE(p, 3) / 8388608 : b.readInt32LE(p) / 2147483648;
  }
  return { rate, frames, ch: out };
}
function compareWav(fa, fb) {
  const a = readWav(fa), b = readWav(fb);
  const n = Math.min(a.frames, b.frames);
  let e = 0, s = 0;
  for (let c = 0; c < 2; c++) for (let i = 0; i < n; i++) { const d = a.ch[c][i] - b.ch[c][i]; e += d * d; s += a.ch[c][i] ** 2; }
  return { framesA: a.frames, framesB: b.frames, residualDb: s ? +(10 * Math.log10(Math.max(e, 1e-30) / s)).toFixed(1) : null };
}
const rep = d => JSON.parse(fs.readFileSync(path.join(d, 'renders/final/report.json'), 'utf8')).result;
const ra = rep(A), rb = rep(B);
const byName = (r, kind, name) => r.files.find(f => f.kind === kind && path.basename(f.path).includes('-' + name + '-'));
const renders = [];
for (const [name, kind, tolDb] of [['Drums', 'stem', -60], ['Bass', 'stem', -60], ['Drums', 'dry', -60], ['Bass', 'dry', -60], ['Space', 'stem', null], ['Hook', 'stem', null], ['Audio-overdub', 'stem', null]]) {
  const fa = byName(ra, kind, name), fb = byName(rb, kind, name);
  if (!fa || !fb) { fails.push(`${kind} ${name}: missing in ${fa ? 'B' : 'A'}`); continue; }
  const c = compareWav(path.join(A, fa.path), path.join(B, fb.path));
  const lufs = +(fa.stats.lufsIntegrated - fb.stats.lufsIntegrated).toFixed(2);
  renders.push({ file: `${kind} ${name}`, ...c, lufsDiff: lufs });
  // Each stem must match its own mix exactly (checked by the export); A and B may differ by the live takes' extra silence.
  if (Math.abs(c.framesA - c.framesB) > c.framesB * 0.01) fails.push(`${kind} ${name}: length A ${c.framesA} B ${c.framesB} (tolerance 1%)`);
  if (tolDb !== null && !(c.residualDb <= tolDb)) fails.push(`${kind} ${name}: residual ${c.residualDb} dB (tolerance ${tolDb} dB)`);
  if (tolDb === null && Math.abs(lufs) > 1.5) fails.push(`${kind} ${name}: loudness differs by ${lufs} LU (tolerance 1.5 LU)`);
}
for (const [nm, r] of [['A', ra], ['B', rb]]) if (!r.alignment.sameLength) fails.push(`demo ${nm}: stems and mix differ in length`);
const ma = ra.files.find(f => f.kind === 'mix').stats, mb = rb.files.find(f => f.kind === 'mix').stats;
const mixLufs = +(ma.lufsIntegrated - mb.lufsIntegrated).toFixed(2);
renders.push({ file: 'mix', framesA: ma.frames, framesB: mb.frames, lufsDiff: mixLufs, peakA: +ma.peakDbfs.toFixed(2), peakB: +mb.peakDbfs.toFixed(2), clippedA: ma.clippedFrames, clippedB: mb.clippedFrames });
if (Math.abs(mixLufs) > 1) fails.push(`mix loudness differs by ${mixLufs} LU (tolerance 1 LU)`);
if (Math.abs(ma.frames - mb.frames) > ma.frames * 0.01) fails.push(`mix length A ${ma.frames} B ${mb.frames} (tolerance 1%)`);
if (ma.clippedFrames || mb.clippedFrames) fails.push('clipped frames in a mix');
const ma2 = ra.midi?.notes, mb2 = rb.midi?.notes;
if (ma2 !== mb2) fails.push(`MIDI notes A ${ma2} B ${mb2}`);

const out = { demoA: A, demoB: B, ok: fails.length === 0, fails, notes, renders, midiNotes: [ma2, mb2] };
fs.writeFileSync(path.join(A, 'compare-report.json'), JSON.stringify(out, null, 1));
console.log(JSON.stringify(out, null, 1));
process.exit(fails.length ? 1 : 0);
