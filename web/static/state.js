import { bindRange } from '/vendor/ui-kit/range.js';
// state.js: shared UI state and small DOM helpers.

export const S = {
  p: null,                 // the project, exactly as state.get returns it
  view: 'arrange',
  sel: { kind: null, id: null, track: null }, // kind: track|clip|section|marker|effect
  selClips: new Set(),
  selNotes: new Set(),
  editClip: null,          // clip open in the note editor
  cursor: 0,               // playhead beat when stopped
  zoom: innerWidth >= 1200 ? Math.round((innerWidth - 560) / 18) : 28,                // arrange px per beat
  ezoom: 96,               // editor px per beat
  grid: 0.25,              // beats
  autoLane: {},            // track id -> automation param shown
  catalog: null,
  presets: {},
  lastTake: null,          // {asset, clip, track}
  lastExport: null,
};

export const NOTE_NAMES = ['C', 'C#', 'D', 'D#', 'E', 'F', 'F#', 'G', 'G#', 'A', 'A#', 'B'];
export const noteName = n => NOTE_NAMES[((n % 12) + 12) % 12] + (Math.floor(n / 12) - 1);

// Drum kit rows (General MIDI numbers, mirrored from internal/catalog).
export const DRUM_ROWS = [
  ['Kick', 36], ['Snare', 38], ['Clap', 39], ['Rim', 37], ['Closed hat', 42], ['Open hat', 46],
  ['Low tom', 45], ['Mid tom', 47], ['High tom', 50], ['Crash', 49], ['Ride', 51], ['Cowbell', 56], ['Perc', 60], ['Zap', 61],
];

// h builds an element: h('button.ui-button', {onclick}, 'text').
export function h(tag, attrs, ...kids) {
  const [head, ...cls] = tag.split('.');
  const [name, id] = head.split('#');
  const el = document.createElement(name || 'div');
  if (id) el.id = id;
  if (cls.length) el.className = cls.join(' ');
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v === undefined || v === null || v === false) continue;
      if (k.startsWith('on') && typeof v === 'function') el.addEventListener(k.slice(2), v);
      else if (k === 'style' && typeof v === 'object') Object.assign(el.style, v);
      else if (k === 'dataset') Object.assign(el.dataset, v);
      else if (k in el && k !== 'list' && typeof v !== 'string') el[k] = v;
      else el.setAttribute(k, v === true ? '' : v);
    }
  }
  for (const k of kids.flat(Infinity)) {
    if (k === null || k === undefined || k === false) continue;
    el.append(k instanceof Node ? k : document.createTextNode(String(k)));
  }
  if (el.matches("input.ui-range")) bindRange(el);
  return el;
}

export function clear(el) { while (el.firstChild) el.removeChild(el.firstChild); return el; }

export const barBeats = () => S.p ? S.p.timeSigNum * 4 / S.p.timeSigDen : 4;
export const snap = (b, g = S.grid) => g > 0 ? Math.round(b / g) * g : b;
export const r3 = x => Math.round(x * 1000) / 1000;

export function fmtPos(beat) {
  const bb = barBeats();
  const bar = Math.floor(beat / bb + 1e-9);
  const rest = beat - bar * bb;
  return `${bar + 1}:${(rest + 1).toFixed(2)}`;
}

function tempoPts() {
  return (S.p.tempoPoints || []).slice().sort((a, b) => a.beat - b.beat);
}

// seconds <-> beats through the tempo map (same rules as model.Project).
export function beatToSec(b) {
  let t = 0, cur = 0, bpm = S.p.tempo;
  for (const tp of tempoPts()) {
    if (tp.beat <= 0) { bpm = tp.bpm; continue; }
    if (tp.beat >= b) break;
    t += (tp.beat - cur) * 60 / bpm; cur = tp.beat; bpm = tp.bpm;
  }
  return t + (b - cur) * 60 / bpm;
}
export function secToBeat(sec) {
  let t = 0, cur = 0, bpm = S.p.tempo;
  for (const tp of tempoPts()) {
    if (tp.beat <= 0) { bpm = tp.bpm; continue; }
    const seg = (tp.beat - cur) * 60 / bpm;
    if (t + seg >= sec) break;
    t += seg; cur = tp.beat; bpm = tp.bpm;
  }
  return cur + (sec - t) * bpm / 60;
}

export function findTrack(id) {
  if (!S.p) return null;
  if (S.p.master && S.p.master.id === id) return S.p.master;
  return S.p.tracks.find(t => t.id === id) || null;
}
export function findClip(id) {
  for (const t of (S.p ? S.p.tracks : [])) {
    const c = (t.clips || []).find(c => c.id === id);
    if (c) return { clip: c, track: t };
  }
  return { clip: null, track: null };
}
export function findEffect(id) {
  for (const t of [...(S.p ? S.p.tracks : []), S.p && S.p.master].filter(Boolean)) {
    const e = (t.inserts || []).find(e => e.id === id);
    if (e) return { fx: e, track: t };
  }
  return { fx: null, track: null };
}
export const songEnd = () => {
  let end = 16;
  for (const t of S.p.tracks) for (const c of t.clips || []) end = Math.max(end, c.start + c.length);
  for (const s of S.p.sections || []) end = Math.max(end, s.start + s.length);
  return Math.ceil((end + barBeats() * 4) / barBeats()) * barBeats();
};

// num reads a number input, returning undefined when empty.
export function num(el) { const v = parseFloat(el.value); return Number.isFinite(v) ? v : undefined; }

// labeled field helper
export function field(label, input, hint) {
  return h('label.nm-field', null, h('span.nm-field-label', null, label), input, hint ? h('span.ui-hint', null, hint) : null);
}

export const bus = new EventTarget();
export const emit = (name, detail) => bus.dispatchEvent(new CustomEvent(name, { detail }));
