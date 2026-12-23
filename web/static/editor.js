// editor.js: piano roll and drum step sequencer for the open MIDI clip.
import { act, enumOf } from './api.js';
import { S, h, clear, findClip, noteName, snap, r3, barBeats, DRUM_ROWS, bus, fmtPos } from './state.js';
import { run, select, setView, toast, unlockAudio } from './app.js';
import { drag } from './arrange.js';
import { api } from './api.js';
import { midiControl } from './midi-in.js';

const KEYW = 52, RH = 14, LO = 24, HI = 108;
let mode = null; // 'roll' | 'steps' (null = by instrument)
let playheadEl = null;
let curClip = null;

const xOf = b => KEYW + b * S.ezoom;
const yOf = p => (HI - p) * RH;

export function renderEditor(pane) {
  const old = pane.querySelector('.nm-roll-scroll');
  const focus = document.activeElement.closest('.nm-note')?.dataset.id;
  const position = old && !pane.hidden && curClip?.id === S.editClip
    ? [old.scrollLeft, old.scrollTop] : null;
  clear(pane);
  let { clip, track } = findClip(S.editClip);
  if (!clip || clip.kind !== 'midi') {
    // fall back to the first MIDI clip of the selected track
    const t = S.p.tracks.find(t => t.id === S.sel.track) || S.p.tracks.find(t => (t.clips || []).some(c => c.kind === 'midi'));
    const c = t && (t.clips || []).find(c => c.kind === 'midi');
    if (c) { S.editClip = c.id; clip = c; track = t; }
  }
  if (!clip) {
    pane.append(h('div.ui-empty.nm-empty', null,
      h('p', null, 'No MIDI clip is open. Double-click a MIDI clip in Arrange, hum an idea in Capture, or double-click an instrument lane to make one.'),
      h('button.ui-button', { 'data-variant': 'primary', onclick: () => setView('capture') }, 'Hum an idea')));
    return;
  }
  curClip = clip;
  const isDrums = track.instrument && ['drums', 'drumkit2'].includes(track.instrument.type);
  const m = mode || (isDrums ? 'steps' : 'roll');
  const sel = [...S.selNotes].filter(id => clip.notes && clip.notes.some(n => n.id === id));
  const ids = sel.join(',');
  const needSel = fn => () => sel.length ? fn() : toast('Select notes first (click, Shift-click, or drag a box).', 'warn');

  const head = h('div.nm-toolbar', { role: 'toolbar', 'aria-label': 'Note tools' },
    h('strong.nm-cliptitle', null, `${track.name} · ${clip.name || 'clip'}`),
    h('span.ui-muted', null, `${fmtPos(clip.start)} · ${r3(clip.length / barBeats())} bars${clip.transpose ? ` · transposed ${clip.transpose > 0 ? '+' : ''}${clip.transpose}` : ''}`),
    h('div.ui-button-group.nm-seg', { role: 'group', 'aria-label': 'Editor mode' },
      h('button.ui-button', { 'data-size': 'sm', 'aria-pressed': String(m === 'roll'), onclick: () => { mode = 'roll'; renderEditor(pane); } }, 'Piano roll'),
      h('button.ui-button', { 'data-size': 'sm', 'aria-pressed': String(m === 'steps'), onclick: () => { mode = 'steps'; renderEditor(pane); } }, 'Steps')),
    h('label.nm-inline', null, 'Grid ', h('select.ui-select', { onchange: e => { S.grid = parseFloat(e.target.value); renderEditor(pane); } },
      [['1/4', 1], ['1/8', 0.5], ['1/16', 0.25], ['1/32', 0.125], ['1/8T', 1 / 3], ['1/16T', 1 / 6]].map(([l, v]) => h('option', { value: v, selected: Math.abs(v - S.grid) < 1e-6 }, l)))),
    h('button.ui-button', { 'data-size': 'sm', title: 'Quantize to the grid (Q)', onclick: () => quantize(clip, sel, false) }, 'Quantize'),
    h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'primary', title: 'Play this clip with the original take underneath', onclick: () => audition(clip, false) }, clip.source ? '▶ vs take' : '▶ Clip'),
    midiControl(() => renderEditor(pane)),
  );

  const selBar = h('div.nm-toolbar.nm-selbar', { role: 'toolbar', 'aria-label': 'Selected notes' },
    h('span.ui-muted', null, sel.length ? `${sel.length} selected` : 'No notes selected'),
    h('button.ui-button', { 'data-size': 'sm', title: 'Selected notes down an octave', onclick: needSel(() => run(() => act('pianoroll:octave', 'note.set', { clip: clip.id, notes: ids, octaves: -1 }))) }, 'Oct −'),
    h('button.ui-button', { 'data-size': 'sm', title: 'Selected notes up an octave', onclick: needSel(() => run(() => act('pianoroll:octave', 'note.set', { clip: clip.id, notes: ids, octaves: 1 }))) }, 'Oct +'),
    h('button.ui-button', { 'data-size': 'sm', title: 'Split the selected note at the playhead', onclick: needSel(() => {
      const n = clip.notes.find(n => n.id === sel[0]);
      const at = S.cursor - clip.start;
      if (!(at > n.start && at < n.start + n.length)) { toast('Move the playhead inside the note to split it there.', 'warn'); return; }
      run(() => act('pianoroll:split', 'note.split', { clip: clip.id, note: n.id, at: r3(at) }));
    }) }, 'Split'),
    h('button.ui-button', { 'data-size': 'sm', title: 'Merge the selected notes into one', onclick: needSel(() => run(() => act('pianoroll:merge', 'note.merge', { clip: clip.id, notes: ids }))) }, 'Merge'),
    h('label.nm-inline', null, 'Vel ', h('input.ui-range', {
      type: 'range', min: 0.05, max: 1, step: 0.01, 'aria-label': 'Velocity of selected notes',
      value: sel.length ? clip.notes.find(n => n.id === sel[0]).velocity : 0.8,
      onchange: e => sel.length ? run(() => act('pianoroll:velocity', 'note.set', { clip: clip.id, notes: ids, velocity: parseFloat(e.target.value) })) : toast('Select notes first.', 'warn'),
    })),
    h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', 'data-tone': 'danger', onclick: needSel(() => { S.selNotes.clear(); run(() => act('pianoroll:delete', 'note.remove', { clip: clip.id, notes: ids })); }) }, 'Delete'),
  );

  pane.append(head, selBar, more(clip, track, sel, isDrums));
  if (m === 'steps') pane.append(steps(clip, track));
  else {
    pane.append(roll(clip, track, sel));
    if (position) {
      const sc = pane.querySelector('.nm-roll-scroll');
      [sc.scrollLeft, sc.scrollTop] = position;
      if (focus) [...sc.querySelectorAll('.nm-note')].find(n => n.dataset.id === focus)?.focus({ preventScroll: true });
    }
  }
}

function more(clip, track, sel, isDrums) {
  const d = h('details.ui-disclosure.nm-more', { open: !!S.moreOpen, ontoggle: e => { S.moreOpen = e.target.open; } }, h('summary', null, 'More: transpose, vary, generate, re-transcribe'));
  const strength = h('input.ui-input', { type: 'number', min: 0, max: 1, step: 0.05, value: 1, 'aria-label': 'Quantize strength' });
  const varyKind = h('select.ui-select', { 'aria-label': 'Variation' }, enumOf('clip.vary', 'kind').map(k => h('option', null, k)));
  const varyAmt = h('input.ui-input', { type: 'number', min: 0, max: 1, step: 0.05, value: 0.5, 'aria-label': 'Variation amount' });
  const seed = h('input.ui-input', { type: 'number', min: 0, value: S.p.seed || 1, 'aria-label': 'Seed' });
  const style = h('select.ui-select', { 'aria-label': 'Pattern style' }, enumOf('pattern.generate', 'style').map(k => h('option', { selected: isDrums ? k === 'four-floor' : k === 'root-pulse' }, k)));
  const bars = h('input.ui-input', { type: 'number', min: 1, max: 16, value: Math.max(1, Math.round(clip.length / barBeats())), 'aria-label': 'Bars' });
  const root = h('input.ui-input', { value: 'C2', 'aria-label': 'Root note', size: 4 });
  const replace = h('input', { type: 'checkbox', checked: true });
  const ids = sel.join(',');
  d.append(h('div.nm-moregrid', null,
    h('fieldset.nm-fs', null, h('legend', null, 'Pitch'),
      h('button.ui-button', { 'data-size': 'sm', onclick: () => run(() => act('pianoroll:transpose', 'clip.transpose', { clip: clip.id, semitones: -1, notes: ids || undefined })) }, '−1'),
      h('button.ui-button', { 'data-size': 'sm', onclick: () => run(() => act('pianoroll:transpose', 'clip.transpose', { clip: clip.id, semitones: 1, notes: ids || undefined })) }, '+1'),
      h('button.ui-button', { 'data-size': 'sm', onclick: () => run(() => act('pianoroll:transpose', 'clip.transpose', { clip: clip.id, semitones: 12, notes: ids || undefined })) }, '+12'),
      h('button.ui-button', { 'data-size': 'sm', title: `Snap notes to ${S.p.scale}`, onclick: () => run(() => act('pianoroll:snap-key', 'clip.transpose', { clip: clip.id, semitones: 0, snapToKey: true, notes: ids || undefined })) }, 'Snap to key')),
    h('fieldset.nm-fs', null, h('legend', null, 'Quantize'),
      h('label.nm-inline', null, 'Strength ', strength),
      h('button.ui-button', { 'data-size': 'sm', onclick: () => quantize(clip, sel, false, parseFloat(strength.value)) }, 'Starts'),
      h('button.ui-button', { 'data-size': 'sm', onclick: () => quantize(clip, sel, true, parseFloat(strength.value)) }, 'Starts + ends')),
    h('fieldset.nm-fs', null, h('legend', null, 'Vary (seeded, repeatable)'),
      varyKind, varyAmt, h('label.nm-inline', null, 'Seed ', seed),
      h('button.ui-button', { 'data-size': 'sm', onclick: () => run(() => act(isDrums ? 'steps:vary' : 'pianoroll:vary', 'clip.vary', { clip: clip.id, kind: varyKind.value, amount: parseFloat(varyAmt.value), seed: parseInt(seed.value, 10) })) }, 'Vary')),
    h('fieldset.nm-fs', null, h('legend', null, 'Generate'),
      style, h('label.nm-inline', null, 'Bars ', bars), isDrums ? null : h('label.nm-inline', null, 'Root ', root),
      h('label.nm-inline', null, replace, ' replace'),
      h('button.ui-button', { 'data-size': 'sm', onclick: () => run(() => act(isDrums ? 'steps:generate' : 'pianoroll:generate', 'pattern.generate', { clip: clip.id, style: style.value, bars: parseInt(bars.value, 10), seed: parseInt(seed.value, 10), root: isDrums ? undefined : root.value, replace: replace.checked })) }, 'Generate')),
    clip.source ? retranscribe(clip, track) : null,
  ));
  return d;
}

function retranscribe(clip, track) {
  const q = h('select.ui-select', { 'aria-label': 'Quantize' }, [['Off', 0], ['1/8', 0.5], ['1/16', 0.25]].map(([l, v]) => h('option', { value: v }, l)));
  const ks = h('input', { type: 'checkbox' });
  const dl = h('input', { type: 'checkbox' });
  const mc = h('input.ui-input', { type: 'number', min: 0, max: 1, step: 0.05, value: (clip.source.params && clip.source.params.minConfidence) || 0.5, 'aria-label': 'Minimum confidence' });
  return h('fieldset.nm-fs', null, h('legend', null, 'Re-transcribe from the take (replaces these notes)'),
    h('label.nm-inline', null, 'Quantize ', q), h('label.nm-inline', null, ks, ' snap to key'), h('label.nm-inline', null, dl, ' drop unsure notes'),
    h('label.nm-inline', null, 'Min confidence ', mc),
    h('button.ui-button', { 'data-size': 'sm', onclick: () => run(() => act('pianoroll:retranscribe', 'transcribe.run', { asset: clip.source.asset, clip: clip.id, offsetSec: clip.source.startSec, quantize: parseFloat(q.value), keySnap: ks.checked, dropLow: dl.checked, minConfidence: parseFloat(mc.value) })) }, 'Re-transcribe'));
}

function quantize(clip, sel, ends, strength, viaKey) {
  run(() => act(viaKey ? 'key:q' : 'pianoroll:quantize', 'clip.quantize', { clip: clip.id, grid: S.grid, strength: strength === undefined ? 1 : strength, ends: !!ends, notes: sel.length ? sel.join(',') : undefined }));
}

export async function audition(clip, viaCapture) {
  await unlockAudio();
  const bb = barBeats();
  const args = { start: clip.start, end: clip.start + clip.length, play: true, client: api.client, tail: 'auto', name: 'audition.wav' };
  if (clip.source) { args.withSource = clip.id; args.sourceGain = -3; }
  return run(() => act(viaCapture ? 'capture:audition' : 'pianoroll:audition', 'render.preview', args), clip.source ? 'Playing the notes with the original take underneath' : 'Playing the clip');
}

let clickRedraw = 0;
function roll(clip, track, sel) {
  const content = clip.loopLength > 0 ? clip.loopLength : clip.length;
  const width = KEYW + Math.max(clip.length, content) * S.ezoom + 80;
  const height = (HI - LO + 1) * RH;
  const grid = h('div.nm-proll', { style: { width: width + 'px', height: height + 'px', '--rh': RH + 'px', '--bw': S.ezoom + 'px', '--gw': S.ezoom * S.grid + 'px', '--bar': S.ezoom * barBeats() + 'px', '--kw': KEYW + 'px' } });
  // keys + row shading
  for (let p = HI; p >= LO; p--) {
    const black = [1, 3, 6, 8, 10].includes(p % 12);
    grid.append(h('div.nm-krow', { dataset: { black: String(black), c: String(p % 12 === 0) }, style: { top: yOf(p) + 'px' } }, h('span.nm-key', null, p % 12 === 0 ? noteName(p) : '')));
  }
  grid.append(h('div.nm-pend', { style: { left: xOf(clip.length) + 'px' }, title: 'Clip end' }));
  if (clip.loopLength > 0) grid.append(h('div.nm-pend.loop', { style: { left: xOf(clip.loopLength) + 'px' }, title: 'Loop length' }));
  const notesEl = [];
  for (const n of clip.notes || []) {
    const el = h('div.nm-note', {
      dataset: { id: n.id, low: String(!!n.flag), picked: String(S.selNotes.has(n.id)) },
      style: { left: xOf(n.start) + 'px', top: yOf(n.pitch) + 1 + 'px', width: Math.max(4, n.length * S.ezoom - 1) + 'px', height: RH - 2 + 'px', opacity: 0.45 + 0.55 * n.velocity },
      title: `${noteName(n.pitch)} at ${r3(n.start)} for ${r3(n.length)} beats · velocity ${r3(n.velocity)}${n.flag ? ` · ${n.flag}${n.confidence !== undefined ? ' (' + r3(n.confidence) + ')' : ''}` : ''}`,
      role: 'button', tabindex: 0, 'aria-label': `${noteName(n.pitch)} at beat ${r3(n.start)}${n.flag ? ', low confidence' : ''}`,
    }, n.length * S.ezoom > 28 ? noteName(n.pitch) : '');
    el.append(h('div.nm-nh'));
    el.addEventListener('pointerdown', e => {
      el.focus({ preventScroll: true });
      noteDown(e, n, el, clip);
    });
    el.addEventListener('keydown', e => {
      if (e.key !== 'Enter' && e.key !== ' ') return;
      e.preventDefault();
      e.stopPropagation();
      if (!e.shiftKey) S.selNotes.clear();
      if (S.selNotes.has(n.id)) S.selNotes.delete(n.id); else S.selNotes.add(n.id);
      renderEditor(document.getElementById('v-editor'));
    });
    el.addEventListener('dblclick', e => { e.stopPropagation(); S.selNotes.delete(n.id); run(() => act('pianoroll:delete', 'note.remove', { clip: clip.id, notes: n.id })); });
    grid.append(el);
    notesEl.push(el);
  }
  grid.addEventListener('dblclick', e => {
    if (e.target.closest('.nm-note')) return;
    clearTimeout(clickRedraw);
    const r = grid.getBoundingClientRect();
    const b = Math.floor((e.clientX - r.left - KEYW) / S.ezoom / S.grid) * S.grid;
    const p = HI - Math.floor((e.clientY - r.top) / RH);
    if (b < 0 || p < LO || p > HI) return;
    run(() => act('pianoroll:draw-note', 'note.add', { clip: clip.id, pitch: p, start: r3(b), length: S.grid, velocity: 0.8 }));
  });
  // box select
  grid.addEventListener('pointerdown', e => {
    if (e.target.closest('.nm-note') || e.button !== 0) return;
    const r = grid.getBoundingClientRect();
    const x0 = e.clientX - r.left, y0 = e.clientY - r.top;
    if (x0 < KEYW) return;
    const box = h('div.nm-box');
    grid.append(box);
    if (!e.shiftKey) S.selNotes.clear();
    drag(e, ev => {
      const x1 = ev.clientX - r.left, y1 = ev.clientY - r.top;
      Object.assign(box.style, { left: Math.min(x0, x1) + 'px', top: Math.min(y0, y1) + 'px', width: Math.abs(x1 - x0) + 'px', height: Math.abs(y1 - y0) + 'px' });
    }, ev => {
      const x1 = ev.clientX - r.left, y1 = ev.clientY - r.top;
      const bx0 = (Math.min(x0, x1) - KEYW) / S.ezoom, bx1 = (Math.max(x0, x1) - KEYW) / S.ezoom;
      const p0 = HI - Math.max(y0, y1) / RH, p1 = HI - Math.min(y0, y1) / RH;
      if (Math.abs(x1 - x0) > 3 || Math.abs(y1 - y0) > 3) {
        for (const n of clip.notes || []) if (n.start + n.length > bx0 && n.start < bx1 && n.pitch + 1 > p0 && n.pitch < p1) S.selNotes.add(n.id);
        box.remove();
        renderEditor(document.getElementById('v-editor'));
        return;
      }
      // A plain click moves the playhead. Update in place and redraw a moment
      // later, so the second click of a double-click lands on the same grid.
      S.cursor = clip.start + Math.max(0, snap(bx0));
      box.remove();
      for (const el of notesEl) el.dataset.picked = String(S.selNotes.has(el.dataset.id));
      movePlayhead(S.cursor);
      clearTimeout(clickRedraw);
      clickRedraw = setTimeout(() => renderEditor(document.getElementById('v-editor')), 350);
    });
  });
  playheadEl = h('div.nm-playhead.nm-pplayhead');
  grid.append(playheadEl);
  movePlayhead(S.cursor);

  const scroll = h('div.nm-scroll.nm-roll-scroll', null, grid);
  const vel = velocityLane(clip, width);
  scroll.addEventListener('scroll', () => { vel.scrollLeft = scroll.scrollLeft; });
  const wrap = h('div.nm-rollwrap', null, scroll, vel);
  // centre on the notes the first time
  // centre on the notes whenever a different clip is opened; keep the view while editing the same one
  requestAnimationFrame(() => {
    if (!scroll.isConnected || S.rollFor === clip.id) return;
    S.rollFor = clip.id;
    const ps = (clip.notes || []).map(n => n.pitch);
    const mid = ps.length ? (Math.max(...ps) + Math.min(...ps)) / 2 : 60;
    scroll.scrollTop = Math.max(0, yOf(mid) - scroll.clientHeight / 2);
    const first = (clip.notes || []).reduce((m, n) => Math.min(m, n.start), Infinity);
    scroll.scrollLeft = Number.isFinite(first) && first * S.ezoom > scroll.clientWidth ? first * S.ezoom - 40 : 0;
  });
  return wrap;
}

function velocityLane(clip, width) {
  const lane = h('div.nm-vel', { 'aria-label': 'Velocity lane: drag bars to change velocity' });
  const inner = h('div.nm-velinner', { style: { width: width + 'px' } });
  for (const n of clip.notes || []) {
    const bar = h('div.nm-velbar', { dataset: { picked: String(S.selNotes.has(n.id)) }, style: { left: xOf(n.start) + 'px', height: Math.round(n.velocity * 56) + 'px' }, title: `velocity ${r3(n.velocity)}` });
    bar.addEventListener('pointerdown', e => {
      const r = inner.getBoundingClientRect();
      let v = n.velocity;
      drag(e, ev => { v = Math.max(0.05, Math.min(1, (r.bottom - ev.clientY) / 56)); bar.style.height = Math.round(v * 56) + 'px'; },
        () => run(() => act('pianoroll:velocity', 'note.set', { clip: clip.id, notes: S.selNotes.has(n.id) ? [...S.selNotes].join(',') : n.id, velocity: r3(v) })));
    });
    inner.append(bar);
  }
  lane.append(inner);
  return lane;
}

function noteDown(e, n, el, clip) {
  e.stopPropagation();
  if (e.button !== 0) return;
  if (e.shiftKey) { S.selNotes.has(n.id) ? S.selNotes.delete(n.id) : S.selNotes.add(n.id); }
  else if (!S.selNotes.has(n.id)) S.selNotes = new Set([n.id]);
  document.querySelectorAll('.nm-note').forEach(x => { x.dataset.picked = String(S.selNotes.has(x.dataset.id)); });
  const resize = e.target.classList.contains('nm-nh');
  const x0 = e.clientX, y0 = e.clientY;
  const ids = [...S.selNotes];
  const els = ids.map(id => document.querySelector(`.nm-note[data-id="${CSS.escape(id)}"]`)).filter(Boolean);
  let moved = false;
  drag(e, ev => {
    const dx = (ev.clientX - x0) / S.ezoom, dy = Math.round((y0 - ev.clientY) / RH);
    if (Math.abs(ev.clientX - x0) > 3 || Math.abs(ev.clientY - y0) > 4) moved = true;
    if (!moved) return;
    if (resize) el.style.width = Math.max(4, (n.length + snap(dx)) * S.ezoom - 1) + 'px';
    else els.forEach(x => { x.style.transform = `translate(${snap(dx) * S.ezoom}px, ${-dy * RH}px)`; });
  }, ev => {
    if (!moved) { renderEditor(document.getElementById('v-editor')); return; }
    const dx = snap((ev.clientX - x0) / S.ezoom), dy = Math.round((y0 - ev.clientY) / RH);
    if (resize) {
      const len = Math.max(S.grid, r3(n.length + dx));
      run(() => act('pianoroll:resize-note', 'note.set', { clip: clip.id, notes: n.id, length: len }));
    } else if (dx || dy) {
      if (ids.length === 1) run(() => act('pianoroll:drag-note', 'note.set', { clip: clip.id, notes: n.id, start: Math.max(0, r3(n.start + dx)), pitch: n.pitch + dy }));
      else run(() => act('pianoroll:drag-note', 'note.set', { clip: clip.id, notes: ids.join(','), delta: r3(dx), semitones: dy }));
    }
  });
}

function steps(clip, track) {
  const g = S.grid > 0 ? S.grid : 0.25;
  const n = Math.max(1, Math.round(clip.length / g));
  const used = new Set((clip.notes || []).map(x => x.pitch));
  const rows = DRUM_ROWS.filter(([, p], i) => i < 6 || used.has(p));
  const hidden = DRUM_ROWS.filter(r => !rows.includes(r));
  const wrap = h('div.nm-scroll.nm-steps-scroll');
  const tbl = h('div.nm-steps', { role: 'grid', 'aria-label': 'Step sequencer', style: { '--n': n } });
  for (const [label, pitch] of rows) {
    const row = h('div.nm-srow', { role: 'row' });
    const hits = h('input.ui-input.nm-euc', { type: 'number', min: 0, max: n, value: 4, 'aria-label': `${label} Euclidean hits` });
    row.append(h('div.nm-slabel', { role: 'rowheader' }, label,
      h('span.nm-stools', null, hits, h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', title: `Spread ${label} hits evenly`, onclick: () => run(() => act('steps:euclid', 'pattern.euclid', { clip: clip.id, pitch, hits: parseInt(hits.value, 10), steps: n, grid: g })) }, 'Euclid'),
        h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', title: `Type a ${label} pattern (x = hit, X = accent, . = rest)`, onclick: () => {
          const cur = Array.from({ length: n }, (_, i) => (clip.notes || []).some(x => x.pitch === pitch && Math.abs(x.start - i * g) < 1e-6) ? 'x' : '.').join('');
          const s = prompt(`${label}: x = hit, X = accent, . = rest`, cur);
          if (s !== null) run(() => act('steps:row', 'pattern.steps', { clip: clip.id, pitch, steps: s, grid: g }));
        } }, 'Type'))));
    for (let i = 0; i < n; i++) {
      const start = r3(i * g);
      const note = (clip.notes || []).find(x => x.pitch === pitch && Math.abs(x.start - start) < 1e-6);
      const beatStart = Math.abs((i * g) % 1) < 1e-6;
      const cell = h('button.nm-step', {
        role: 'gridcell', 'aria-pressed': String(!!note), 'aria-label': `${label} step ${i + 1}${note ? ' on' : ''}`,
        dataset: { beat: String(beatStart), bar: String(Math.abs((i * g) % barBeats()) < 1e-6), acc: String(!!note && note.velocity > 0.9) },
        onclick: e => {
          if (note) run(() => act('steps:toggle', 'note.remove', { clip: clip.id, notes: note.id }));
          else run(() => act('steps:toggle', 'note.add', { clip: clip.id, pitch, start, length: g, velocity: e.shiftKey ? 1 : 0.8 }));
        },
      });
      row.append(cell);
    }
    tbl.append(row);
  }
  wrap.append(tbl);
  const add = hidden.length ? h('select.ui-select', { 'aria-label': 'Show another drum', onchange: e => {
    const p = parseInt(e.target.value, 10);
    if (p) run(() => act('steps:toggle', 'note.add', { clip: clip.id, pitch: p, start: 0, length: g, velocity: 0.8 }));
  } }, h('option', { value: '' }, '+ Drum row…'), hidden.map(([l, p]) => h('option', { value: p }, l))) : null;
  return h('div', null, wrap, h('div.nm-toolbar', null, add, h('span.ui-muted', null, 'Click a step to toggle it. Shift-click for an accent. Tempo, swing and loop come from the song.')));
}

function movePlayhead(beat) {
  if (!playheadEl || !curClip) return;
  const b = beat - curClip.start;
  playheadEl.style.left = xOf(Math.max(0, b)) + 'px';
  playheadEl.hidden = b < 0 || b > curClip.length;
}
bus.addEventListener('playhead', e => movePlayhead(e.detail));

export function editorKey(e) {
  const { clip } = findClip(S.editClip);
  if (!clip) return false;
  const sel = [...S.selNotes].filter(id => clip.notes && clip.notes.some(n => n.id === id));
  const k = e.key.toLowerCase();
  if (k === 'q' && !e.ctrlKey && !e.metaKey) { quantize(clip, sel, false, 1, true); return true; }
  if (!sel.length) return false;
  const ids = sel.join(',');
  if (k === 'delete' || k === 'backspace') { e.preventDefault(); S.selNotes.clear(); run(() => act('key:delete', 'note.remove', { clip: clip.id, notes: ids })); return true; }
  if (k === 'arrowup' || k === 'arrowdown') {
    e.preventDefault();
    const d = k === 'arrowup' ? 1 : -1;
    run(() => act('key:arrows-notes', 'note.set', e.shiftKey ? { clip: clip.id, notes: ids, octaves: d } : { clip: clip.id, notes: ids, semitones: d }));
    return true;
  }
  if (k === 'arrowleft' || k === 'arrowright') {
    e.preventDefault();
    run(() => act('key:arrows-notes', 'note.set', { clip: clip.id, notes: ids, delta: (k === 'arrowleft' ? -1 : 1) * S.grid }));
    return true;
  }
  return false;
}

export { select };
