// arrange.js: multitrack timeline with clips, sections, markers, loop region,
// takes and automation lanes.
import { act, upload } from './api.js';
import { S, h, clear, barBeats, snap, songEnd, findTrack, findClip, fmtPos, r3, bus, emit } from './state.js';
import { run, trackSettings, select, seek, toast, setView, refresh } from './app.js';

const HEAD = 176;     // track header width
const ROW = 80;       // track row height
const AUTO_ROW = 56;
let asnap = 1;        // arrange snap in beats (0 = off)
let playheadEl = null;

const xOf = b => HEAD + b * S.zoom;
const bOf = x => (x - HEAD) / S.zoom;

export function renderArrange(pane) {
  const p = S.p;
  clear(pane);
  const end = songEnd();
  const width = Math.max(pane.clientWidth, HEAD + end * S.zoom + 200);
  const bb = barBeats();

  // toolbar: the common path first, the rest in a disclosure
  const tb = h('div.nm-toolbar', { role: 'toolbar', 'aria-label': 'Arrange tools' },
    h('select.ui-select', { 'aria-label': 'Add track', onchange: e => { const v = e.target.value; e.target.value = ''; if (v) addTrack(v); } },
      h('option', { value: '' }, '+ Track…'),
      ['keys', 'bass', 'lead', 'pad', 'drums', 'sampler'].map(i => h('option', { value: 'instrument:' + i }, i[0].toUpperCase() + i.slice(1))),
      h('option', { value: 'audio' }, 'Audio track'), h('option', { value: 'bus' }, 'Effect bus')),
    h('button.ui-button', { 'data-size': 'sm', title: 'Split selected clips at the playhead (S)', onclick: splitSel }, 'Split'),
    h('button.ui-button', { 'data-size': 'sm', title: 'Duplicate selected clips (Ctrl+D)', onclick: dupSel }, 'Duplicate'),
    h('button.ui-button', { 'data-size': 'sm', title: 'Delete selected clips (Delete)', onclick: delSel }, 'Delete'),
    h('button.ui-button', { 'data-size': 'sm', title: 'Add a marker at the playhead (M)', onclick: () => addMarker() }, 'Marker'),
    h('button.ui-button', { 'data-size': 'sm', title: 'Add a section starting at the playhead', onclick: addSection }, 'Section'),
    h('label.nm-inline', null, 'Snap ', h('select.ui-select', { onchange: e => { asnap = parseFloat(e.target.value); } },
      [['Bar', bb], ['Beat', 1], ['1/8', 0.5], ['1/16', 0.25], ['Off', 0]].map(([l, v]) => h('option', { value: v, selected: v === asnap }, l)))),
    h('button.ui-button', { 'data-size': 'sm', onclick: () => {
      S.zoom = Math.max(6, Math.min(200, (pane.clientWidth - HEAD - 28) / Math.max(4, end - 4 * bb)));
      renderArrange(pane);
    } }, 'Fit song'),
    h('button.ui-button', { 'data-size': 'sm', onclick: rippleDialog }, 'Ripple…'),
    h('button.ui-button', { 'data-size': 'sm', onclick: launchDialog }, 'Launcher'),
    h('span.nm-zoom', { role: 'group', 'aria-label': 'Zoom' },
      h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', 'aria-label': 'Zoom out', onclick: () => { S.zoom = Math.max(6, S.zoom / 1.4); renderArrange(pane); } }, '−'),
      h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', 'aria-label': 'Zoom in', onclick: () => { S.zoom = Math.min(200, S.zoom * 1.4); renderArrange(pane); } }, '+')),
  );

  const grid = h('div.nm-agrid', { style: { width: width + 'px' } });

  // ruler with bars, markers, loop region
  const ruler = h('div.nm-ruler', { style: { width: width + 'px' }, title: 'Click to move the playhead · Shift-drag to set the loop region' });
  ruler.append(h('div.nm-corner', { style: { width: HEAD + 'px' } }, fmtPos(S.cursor)));
  for (let b = 0; b <= end; b += bb) {
    ruler.append(h('div.nm-bar', { style: { left: xOf(b) + 'px' } }, String(b / bb + 1)));
  }
  if (p.loop && p.loop.end > p.loop.start) {
    ruler.append(h('div.nm-loop', { dataset: { on: String(p.loop.enabled) }, style: { left: xOf(p.loop.start) + 'px', width: (p.loop.end - p.loop.start) * S.zoom + 'px' } }));
  }
  for (const m of p.markers || []) {
    ruler.append(h('button.nm-marker', {
      dataset: { id: m.id }, style: { left: xOf(m.beat) + 'px' }, title: `${m.name} at ${fmtPos(m.beat)}`,
      onclick: e => { e.stopPropagation(); select('marker', m.id); },
      ondblclick: e => { e.stopPropagation(); seek(m.beat); },
    }, '▾ ' + m.name));
  }
  ruler.addEventListener('pointerdown', e => {
    if (e.target.closest('.nm-marker')) return;
    const rect = ruler.getBoundingClientRect();
    const b0 = Math.max(0, bOf(e.clientX - rect.left));
    if (!e.shiftKey) { seek(snap(b0, asnap || 0.25)); return; }
    let b1 = b0;
    const ghost = h('div.nm-loop', { dataset: { on: 'true' } });
    ruler.append(ghost);
    drag(e, ev => {
      b1 = Math.max(0, bOf(ev.clientX - rect.left));
      const a = snap(Math.min(b0, b1), asnap || 1), z = snap(Math.max(b0, b1), asnap || 1);
      Object.assign(ghost.style, { left: xOf(a) + 'px', width: (z - a) * S.zoom + 'px' });
    }, () => {
      const a = snap(Math.min(b0, b1), asnap || 1), z = snap(Math.max(b0, b1), asnap || 1);
      if (z > a) run(() => act('timeline:loop-region', 'loop.set', { enabled: true, start: a, end: z }));
      else ghost.remove();
    });
  });
  grid.append(ruler);

  // sections lane
  const secRow = h('div.nm-secrow', { style: { width: width + 'px' } }, h('div.nm-rowhead', { style: { width: HEAD + 'px' } }, 'Sections'));
  for (const s of p.sections || []) {
    secRow.append(h('button.nm-section', {
      dataset: { id: s.id }, style: { left: xOf(s.start) + 'px', width: s.length * S.zoom + 'px', ...(s.color ? { '--sec': s.color } : {}) },
      title: `${s.name}: ${fmtPos(s.start)} for ${s.length / bb} bars`,
      onclick: () => select('section', s.id),
      ondblclick: () => seek(s.start),
    }, s.name));
  }
  grid.append(secRow);

  // tracks
  for (const t of p.tracks) {
    grid.append(trackRow(t, width));
    const lane = S.autoLane[t.id];
    if (lane) grid.append(autoRow(t, lane, width));
  }
  grid.append(h('div.nm-addrow', { style: { width: HEAD + 'px' } },
    h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', onclick: () => addTrack('instrument:keys') }, '+ Instrument'),
    h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', onclick: () => addTrack('audio') }, '+ Audio')));

  playheadEl = h('div.nm-playhead', { 'aria-hidden': 'true' });
  grid.append(playheadEl);
  movePlayhead(S.cursor);

  const scroll = h('div.nm-scroll.nm-arrange-scroll', null, grid);
  pane.append(tb, scroll);
  if (!p.tracks.length) {
    pane.append(h('div.ui-empty.nm-empty', null,
      h('p', null, 'Empty song. Hum an idea in Capture, or add an instrument track and double-click its lane to make a clip.'),
      h('button.ui-button', { 'data-variant': 'primary', onclick: () => setView('capture') }, 'Hum an idea')));
  }
  markSelection();
}

function markSelection() {
  document.querySelectorAll('.nm-clip').forEach(el => el.toggleAttribute('data-picked', S.selClips.has(el.dataset.id)));
}

function trackRow(t, width) {
  const row = h('div.nm-trow', { dataset: { track: t.id, kind: t.kind }, style: { width: width + 'px', height: ROW + 'px' } });
  const inst = t.instrument ? t.instrument.type : t.kind;
  const head = h('div.nm-thead', { style: { width: HEAD + 'px', '--tc': t.color || '' }, dataset: { id: t.id }, onclick: e => { if (!e.target.closest('button,input')) select('track', t.id, t.id); } },
    h('button.nm-settings', { title: 'Track settings', 'aria-label': 'Settings for ' + t.name, onclick: () => trackSettings(t.id) }, 'Settings'),
    h('div.nm-tname', { title: 'Double-click to rename', ondblclick: () => rename(t) }, t.name),
    h('div.nm-tsub', null, inst + (t.instrument && t.instrument.preset ? ' · ' + t.instrument.preset.split('/').pop() : '')),
    h('div.nm-tbtns', null,
      h('button.nm-tb', { 'aria-pressed': String(t.mute), title: 'Mute', onclick: () => run(() => act('mixer:mute', 'track.set', { track: t.id, mute: !t.mute })) }, 'M'),
      h('button.nm-tb', { 'aria-pressed': String(t.solo), title: 'Solo', onclick: () => run(() => act('mixer:solo', 'track.set', { track: t.id, solo: !t.solo })) }, 'S'),
      ['audio', 'instrument'].includes(t.kind) ? h('button.nm-tb.nm-arm', { 'aria-pressed': String(t.armed), title: 'Arm for recording', onclick: () => run(() => act('tracks:arm', 'track.set', { track: t.id, armed: !t.armed })) }, '●') : null,
      t.kind !== 'bus' ? h('button.nm-tb', { 'aria-pressed': String(!!S.autoLane[t.id]), title: 'Show automation', onclick: () => { S.autoLane[t.id] = S.autoLane[t.id] ? null : ((t.automation || [])[0] || {}).param || 'gain'; bus.dispatchEvent(new Event('rerender')); renderAgain(); } }, 'A') : null,
    ));
  const lane = h('div.nm-lane', { style: { left: HEAD + 'px', width: (width - HEAD) + 'px' } });
  lane.addEventListener('dblclick', e => {
    if (e.target !== lane) return;
    const b = Math.max(0, bOf(e.clientX - row.getBoundingClientRect().left));
    const bb = barBeats();
    if (t.kind === 'instrument') run(() => act('timeline:new-clip', 'clip.add', { track: t.id, start: Math.floor(b / bb) * bb, length: bb }));
  });
  lane.addEventListener('pointerdown', e => { if (e.target === lane && !e.shiftKey) { S.selClips.clear(); markSelection(); } });
  // drop a WAV on a track lane
  lane.addEventListener('dragover', e => { e.preventDefault(); lane.dataset.drop = '1'; });
  lane.addEventListener('dragleave', () => { delete lane.dataset.drop; });
  lane.addEventListener('drop', async e => {
    e.preventDefault(); delete lane.dataset.drop;
    const f = e.dataTransfer.files && e.dataTransfer.files[0];
    if (!f) return;
    const b = snap(Math.max(0, bOf(e.clientX - row.getBoundingClientRect().left)), asnap || 1);
    await dropFile(f, t, b);
  });
  for (const c of t.clips || []) lane.append(clipEl(c, t));
  row.append(head, lane);
  return row;
}

async function dropFile(f, t, beat) {
  const isMidi = /\.midi?$/i.test(f.name);
  if (isMidi) {
    await run(() => upload('library:import-midi', 'midi', f, f.name));
    return;
  }
  const r = await run(() => upload('timeline:drop-asset', 'wav', f, f.name.replace(/\.[^.]+$/, '')));
  if (!r) return;
  const asset = r.result.asset ? r.result.asset.id : r.result.id;
  let track = t;
  if (!track || track.kind !== 'audio') {
    const tr = await run(() => act('tracks:add', 'track.add', { kind: 'audio', name: f.name.replace(/\.[^.]+$/, '') }));
    if (!tr) return;
    track = { id: tr.result.id || (tr.result.track && tr.result.track.id) };
  }
  await run(() => act('timeline:drop-asset', 'clip.add', { track: track.id, start: beat, asset }), `Placed ${f.name} at ${fmtPos(beat)}`);
}

function clipEl(c, t) {
  const takeMuted = c.takeGroup && c.muted;
  const el = h('div.nm-clip', {
    dataset: { id: c.id, kind: c.kind, take: c.takeGroup || '', muted: String(!!c.muted || takeMuted) },
    style: { left: c.start * S.zoom + 'px', width: Math.max(4, c.length * S.zoom) + 'px' },
    tabindex: 0, role: 'button',
    'aria-label': `${c.name || c.kind + ' clip'} at ${fmtPos(c.start)}, ${r3(c.length)} beats${c.takeGroup ? ', take group ' + c.takeGroup : ''}${c.muted ? ', muted' : ''}`,
  });
  el.append(h('span.nm-clipname', null, (c.takeGroup ? '⧉ ' : '') + (c.name || (c.kind === 'midi' ? 'MIDI' : 'Audio'))));
  if (c.kind === 'midi' && c.notes && c.notes.length) {
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('class', 'nm-cmini');
    svg.setAttribute('preserveAspectRatio', 'none');
    const lo = Math.min(...c.notes.map(n => n.pitch)), hi = Math.max(...c.notes.map(n => n.pitch));
    const span = Math.max(12, hi - lo + 1);
    const content = c.loopLength > 0 ? c.loopLength : c.length;
    svg.setAttribute('viewBox', `0 0 ${c.length} ${span}`);
    for (let off = 0; off < c.length; off += content) {
      for (const n of c.notes) {
        if (n.start + off >= c.length) continue;
        const r = document.createElementNS('http://www.w3.org/2000/svg', 'rect');
        r.setAttribute('x', n.start + off); r.setAttribute('width', Math.max(0.05, Math.min(n.length, c.length - n.start - off)));
        r.setAttribute('y', hi - n.pitch + (span - (hi - lo + 1)) / 2); r.setAttribute('height', 0.8);
        if (n.flag) r.setAttribute('class', 'low');
        svg.append(r);
      }
      if (!(c.loopLength > 0)) break;
    }
    el.append(svg);
  }
  if (c.kind === 'audio') {
    if (c.fadeIn > 0) el.append(h('div.nm-fade.in', { style: { width: Math.min(c.length * S.zoom, c.fadeIn * (S.p.tempo / 60) * S.zoom) + 'px' } }));
    if (c.fadeOut > 0) el.append(h('div.nm-fade.out', { style: { width: Math.min(c.length * S.zoom, c.fadeOut * (S.p.tempo / 60) * S.zoom) + 'px' } }));
  }
  const lh = h('div.nm-handle.l', { title: 'Drag to trim the start' });
  const rh = h('div.nm-handle.r', { title: 'Drag to change length' });
  el.append(lh, rh);

  el.addEventListener('click', e => e.stopPropagation());
  el.addEventListener('dblclick', e => {
    e.stopPropagation();
    if (c.kind === 'midi') { S.editClip = c.id; setView('editor'); }
    else if (c.takeGroup && c.muted) run(() => act('timeline:take-select', 'take.select', { clip: c.id }), 'Take selected');
  });
  el.addEventListener('keydown', e => {
    if (e.key === 'Enter') { S.selClips = new Set([c.id]); select('clip', c.id, t.id); markSelection(); }
  });
  el.addEventListener('pointerdown', e => {
    if (e.button !== 0) return;
    e.stopPropagation();
    if (e.shiftKey || e.ctrlKey || e.metaKey) { S.selClips.has(c.id) ? S.selClips.delete(c.id) : S.selClips.add(c.id); }
    else if (!S.selClips.has(c.id)) S.selClips = new Set([c.id]);
    markSelection();
    select('clip', c.id, t.id);
    if (c.kind === 'midi') S.editClip = c.id;
    const mode = e.target === lh ? 'trim' : e.target === rh ? 'len' : 'move';
    const x0 = e.clientX, y0 = e.clientY;
    const ids = [...S.selClips];
    const els = ids.map(id => document.querySelector(`.nm-clip[data-id="${CSS.escape(id)}"]`)).filter(Boolean);
    let moved = false;
    drag(e, ev => {
      const dx = (ev.clientX - x0) / S.zoom, dy = ev.clientY - y0;
      if (Math.abs(ev.clientX - x0) > 3 || Math.abs(dy) > 6) moved = true;
      if (!moved) return;
      if (mode === 'move') {
        const d = snap(dx, asnap);
        els.forEach(x => { x.style.transform = `translate(${d * S.zoom}px, ${Math.round(dy / ROW) * ROW}px)`; });
      } else if (mode === 'len') {
        el.style.width = Math.max(4, (c.length + snap(dx, asnap || 0.25)) * S.zoom) + 'px';
      } else {
        const d = snap(dx, asnap || 0.25);
        el.style.left = (c.start + d) * S.zoom + 'px';
        el.style.width = Math.max(4, (c.length - d) * S.zoom) + 'px';
      }
    }, ev => {
      if (!moved) return;
      const dx = (ev.clientX - x0) / S.zoom, dy = ev.clientY - y0;
      if (mode === 'move') {
        const d = snap(dx, asnap);
        const rows = Math.round(dy / ROW);
        const args = { ids: ids.join(','), delta: d };
        if (rows) {
          const idx = S.p.tracks.findIndex(x => x.id === t.id) + rows;
          const dest = S.p.tracks[Math.max(0, Math.min(S.p.tracks.length - 1, idx))];
          if (dest && dest.id !== t.id) args.track = dest.id;
        }
        if (d === 0 && !args.track) { renderAgain(); return; }
        run(() => act('timeline:drag-clip', 'clip.move', args));
      } else if (mode === 'len') {
        const len = Math.max(asnap || 0.25, c.length + snap(dx, asnap || 0.25));
        run(() => act('clip:length-drag', 'clip.set', { clip: c.id, length: len }));
      } else {
        const ns = c.start + snap(dx, asnap || 0.25);
        run(() => act('timeline:trim-handles', 'clip.trim', { clip: c.id, start: ns }));
      }
    });
  });
  return el;
}

function autoRow(t, param, width) {
  const lane = (t.automation || []).find(l => l.param === param);
  const row = h('div.nm-arow', { style: { width: width + 'px', height: AUTO_ROW + 'px' } });
  const params = autoParams(t);
  const head = h('div.nm-thead.nm-ahead', { style: { width: HEAD + 'px' } },
    h('select.ui-select', { 'aria-label': `Automation parameter for ${t.name}`, onchange: e => { S.autoLane[t.id] = e.target.value; renderAgain(); } },
      params.map(([v, l]) => h('option', { value: v, selected: v === param }, l + ((t.automation || []).some(x => x.param === v && x.points.length) ? ' •' : '')))),
    h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', title: 'Remove this lane', onclick: () => run(() => act('automation:clear', 'automation.clear', { track: t.id, param })) }, 'Clear'));
  const [lo, hi, isLog] = paramRange(t, param);
  const area = h('div.nm-alane', { style: { left: HEAD + 'px', width: (width - HEAD) + 'px' }, title: 'Click to add a point · drag to draw · Alt-click a point to delete it' });
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('class', 'nm-autosvg');
  svg.setAttribute('width', width - HEAD); svg.setAttribute('height', AUTO_ROW);
  const pts = lane ? lane.points.slice().sort((a, b) => a.beat - b.beat) : [];
  // log-scaled parameters (cutoff, delay time…) get a log lane so low values are drawable
  const norm = v => isLog ? Math.log(Math.max(v, lo) / lo) / Math.log(hi / lo) : (v - lo) / (hi - lo || 1);
  const denorm = f => isLog ? lo * Math.pow(hi / lo, f) : lo + (hi - lo) * f;
  const yOf = v => AUTO_ROW - 4 - (AUTO_ROW - 8) * norm(v);
  const vOf = y => denorm((AUTO_ROW - 4 - y) / (AUTO_ROW - 8));
  if (pts.length) {
    const pl = document.createElementNS('http://www.w3.org/2000/svg', 'polyline');
    const coords = pts.map(pt => `${pt.beat * S.zoom},${yOf(pt.value)}`);
    coords.push(`${width},${yOf(pts[pts.length - 1].value)}`);
    coords.unshift(`0,${yOf(pts[0].value)}`);
    pl.setAttribute('points', coords.join(' '));
    svg.append(pl);
    for (const pt of pts) {
      const c = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
      c.setAttribute('cx', pt.beat * S.zoom); c.setAttribute('cy', yOf(pt.value)); c.setAttribute('r', 5);
      const title = document.createElementNS('http://www.w3.org/2000/svg', 'title');
      title.textContent = `${fmtPos(pt.beat)}: ${r3(pt.value)}`;
      c.append(title);
      c.addEventListener('pointerdown', e => {
        e.stopPropagation();
        if (e.button === 2) return; // right-click deletes through the contextmenu handler below
        if (e.altKey) { run(() => act('automation:delete-point', 'automation.remove-point', { track: t.id, param, beat: pt.beat })); return; }
        drag(e, ev => {
          const r = area.getBoundingClientRect();
          c.setAttribute('cx', Math.max(0, ev.clientX - r.left)); c.setAttribute('cy', Math.max(4, Math.min(AUTO_ROW - 4, ev.clientY - r.top)));
        }, ev => {
          const r = area.getBoundingClientRect();
          const nb = snap(Math.max(0, (ev.clientX - r.left) / S.zoom), asnap ? Math.min(asnap, 0.25) : 0);
          const nv = clamp(vOf(ev.clientY - r.top), lo, hi);
          run(() => act('automation:draw', 'automation.set', { track: t.id, param, points: pts.map(x => x === pt ? { beat: nb, value: r3(nv) } : x) }));
        });
      });
      c.addEventListener('contextmenu', e => { e.preventDefault(); run(() => act('automation:delete-point', 'automation.remove-point', { track: t.id, param, beat: pt.beat })); });
      svg.append(c);
    }
  }
  area.append(svg);
  area.addEventListener('pointerdown', e => {
    if (e.target.tagName === 'circle') return;
    const r = area.getBoundingClientRect();
    const drawn = [];
    const add = ev => {
      const b = snap(Math.max(0, (ev.clientX - r.left) / S.zoom), 0.25);
      const v = r3(clamp(vOf(ev.clientY - r.top), lo, hi));
      if (!drawn.length || drawn[drawn.length - 1].beat !== b) drawn.push({ beat: b, value: v });
    };
    add(e);
    drag(e, add, () => {
      if (drawn.length === 1) {
        run(() => act('automation:click-point', 'automation.add-point', { track: t.id, param, beat: drawn[0].beat, value: drawn[0].value }));
      } else {
        const a = drawn[0].beat, z = drawn[drawn.length - 1].beat;
        const lo2 = Math.min(a, z), hi2 = Math.max(a, z);
        const keep = pts.filter(x => x.beat < lo2 || x.beat > hi2);
        run(() => act('automation:draw', 'automation.set', { track: t.id, param, points: [...keep, ...drawn].sort((x, y) => x.beat - y.beat) }));
      }
    });
  });
  row.append(head, area);
  return row;
}

const clamp = (v, a, b) => Math.max(a, Math.min(b, v));

export function autoParams(t) {
  const out = [['gain', 'Volume (dB)'], ['pan', 'Pan']];
  if (t.instrument && S.catalog) {
    const def = S.catalog.instruments.find(i => i.type === t.instrument.type);
    for (const p of (def ? def.params : [])) if (p.scale !== 'enum') out.push(['inst/' + p.name, 'Inst: ' + p.label]);
  }
  for (const fx of t.inserts || []) {
    const def = S.catalog && S.catalog.effects.find(e => e.type === fx.type);
    out.push([`fx/${fx.id}/mix`, `${def ? def.label : fx.type}: Mix`]);
    for (const p of (def ? def.params : [])) if (p.scale !== 'enum') out.push([`fx/${fx.id}/${p.name}`, `${def.label}: ${p.label}`]);
  }
  for (const s of t.sends || []) out.push([`send/${s.id}/level`, `Send to ${(findTrack(s.bus) || {}).name || s.bus}`]);
  return out;
}

export function paramRange(t, param) {
  if (param === 'gain') return [-60, 12];
  if (param === 'pan') return [-1, 1];
  if (param.endsWith('/mix')) return [0, 1];
  if (param.startsWith('send/')) return [-60, 12];
  if (S.catalog) {
    let def = null, name = '';
    if (param.startsWith('inst/') && t.instrument) {
      def = S.catalog.instruments.find(i => i.type === t.instrument.type); name = param.slice(5);
    } else if (param.startsWith('fx/')) {
      const [, id, pn] = param.split('/');
      const fx = (t.inserts || []).find(e => e.id === id);
      def = fx && S.catalog.effects.find(e => e.type === fx.type); name = pn;
    }
    const pd = def && def.params.find(x => x.name === name);
    if (pd) return [pd.min, pd.max, pd.scale === 'log' && pd.min > 0];
  }
  return [0, 1];
}

function renderAgain() { const pane = document.getElementById('v-arrange'); if (pane && !pane.hidden) renderArrange(pane); }

function movePlayhead(beat) {
  if (playheadEl) playheadEl.style.left = xOf(beat) + 'px';
}
bus.addEventListener('playhead', e => movePlayhead(e.detail));

// drag tracks pointer movement until release (works for mouse, pen and touch)
export function drag(e, onMove, onUp) {
  const target = e.target;
  try { target.setPointerCapture(e.pointerId); } catch (_) { /* svg */ }
  const mv = ev => onMove(ev);
  const up = ev => {
    target.removeEventListener('pointermove', mv);
    target.removeEventListener('pointerup', up);
    target.removeEventListener('pointercancel', up);
    onUp(ev);
  };
  target.addEventListener('pointermove', mv);
  target.addEventListener('pointerup', up);
  target.addEventListener('pointercancel', up);
}

async function addTrack(v) {
  if (v.startsWith('instrument:')) {
    const inst = v.split(':')[1];
    const r = await run(() => act('tracks:add', 'track.add', { kind: 'instrument', instrument: inst }));
    if (r) select('track', r.result.id, r.result.id);
  } else {
    const r = await run(() => act('tracks:add', 'track.add', { kind: v }));
    if (r) select('track', r.result.id, r.result.id);
  }
}

function rename(t) {
  const name = prompt('Track name', t.name);
  if (name && name !== t.name) run(() => act('tracks:rename', 'track.set', { track: t.id, name }));
}

function splitSel(viaKey) {
  const ids = [...S.selClips].filter(id => { const { clip } = findClip(id); return clip && S.cursor > clip.start && S.cursor < clip.start + clip.length; });
  if (!ids.length) { toast('Select a clip under the playhead to split it.', 'warn'); return; }
  run(() => act(viaKey === true ? 'key:s' : 'timeline:split', 'clip.split', { ids: ids.join(','), at: S.cursor }));
}
function dupSel(viaKey) {
  if (!S.selClips.size) { toast('Select one or more clips first.', 'warn'); return; }
  run(() => act(viaKey === true ? 'key:ctrl+d' : 'timeline:duplicate', 'clip.duplicate', { ids: [...S.selClips].join(',') }));
}
function delSel(viaKey) {
  if (!S.selClips.size) { toast('Select one or more clips first.', 'warn'); return; }
  const ids = [...S.selClips].join(',');
  S.selClips.clear();
  run(() => act(viaKey === true ? 'key:delete' : 'timeline:delete-clip', 'clip.remove', { ids }));
}
function addMarker(viaKey) {
  run(() => act(viaKey === true ? 'key:m' : 'timeline:add-marker', 'marker.add', { beat: S.cursor, name: 'Marker ' + ((S.p.markers || []).length + 1) }));
}
function addSection() {
  const bb = barBeats();
  const start = Math.floor(S.cursor / bb) * bb;
  const name = String.fromCharCode(65 + ((S.p.sections || []).length % 26));
  run(() => act('arrange:add-section', 'section.add', { name, start, length: bb * 4 }));
}

export function arrangeKey(e) {
  const mod = e.ctrlKey || e.metaKey;
  const k = e.key.toLowerCase();
  if (k === 'delete' || k === 'backspace') { delSel(true); e.preventDefault(); return true; }
  if (mod && k === 'd') { e.preventDefault(); dupSel(true); return true; }
  if (!mod && k === 's') { splitSel(true); return true; }
  if (!mod && k === 'm') { addMarker(true); return true; }
  if ((k === 'arrowleft' || k === 'arrowright') && S.selClips.size) {
    e.preventDefault();
    const d = (k === 'arrowleft' ? -1 : 1) * (asnap || 0.25);
    run(() => act('key:arrows', 'clip.move', { ids: [...S.selClips].join(','), delta: d }));
    return true;
  }
  return false;
}

bus.addEventListener('rerender', () => {});
export { emit, refresh };

function rippleDialog() {
  const input = (name, value) => h('input.ui-input', { type: 'number', step: 'any', min: 0, name, value, required: true });
  const at = input('at', 0);
  const length = input('length', barBeats());
  const mode = h('select.ui-select', { name: 'mode' },
    h('option', { value: 'insert' }, 'Insert time'), h('option', { value: 'cut' }, 'Cut time'));
  const dialog = h('dialog#ripple.ui-dialog', { 'aria-labelledby': 'ripple-title' },
    h('form.nm-card', { onsubmit: e => {
      e.preventDefault();
      const args = { mode: mode.value, at: Number(at.value), length: Number(length.value) };
      dialog.close();
      run(() => act('arrange:ripple', 'time.ripple', args));
    } },
    h('h2#ripple-title', null, 'Ripple across all tracks'),
    h('p', null, 'Cuts remove the selected beats. Clips crossing the edges split. Sustained notes restart after the edit. Undo restores the song.'),
    h('label.nm-field', null, 'Action', mode), h('label.nm-field', null, 'Start beat (0 is the beginning)', at),
    h('label.nm-field', null, 'Length in beats', length),
    h('div.nm-row', null, h('button.ui-button', { type: 'submit' }, 'Apply to all tracks'),
      h('button.ui-button', { type: 'button', onclick: () => dialog.close() }, 'Cancel'))));
  dialog.onclose = () => dialog.remove();
  document.body.append(dialog);
  dialog.showModal();
}

function launchDialog() {
  const p = S.p;
  const name = h('input.ui-input', { placeholder: 'Row name', 'aria-label': 'Row name' });
  const tracks = p.tracks.filter(t => t.clips.length);
  const cells = tracks.map(t => h('select.ui-select', { 'aria-label': t.name, name: t.id },
    h('option', { value: '' }, 'Arrangement'),
    t.clips.map(c => h('option', { value: c.id }, (c.name || c.id) + ' · ' + fmtPos(c.start)))));
  const at = h('input.ui-input', { type: 'number', name: 'at', min: 0, step: 'any', value: Math.max(0, ...tracks.flatMap(t => t.clips.map(c => c.start + c.length))) });
  const repeat = h('input.ui-input', { type: 'number', name: 'repeat', min: 1, max: 64, value: 1 });
  const grid = h('select.ui-select', { 'aria-label': 'Launch grid' },
    [[-1, 'Next bar'], [1, 'Next beat'], [0, 'Now']].map(([value, label]) => h('option', { value }, label)));
  function edit(label, fn) {
    return h('button.ui-button', { onclick: () => { dlg.close(); run(fn); } }, label);
  }
  const play = args => run(() => act('launch:play', 'launcher.play', { ...args, grid: Number(grid.value) }));
  const dlg = h('dialog#launch.ui-dialog', { 'aria-labelledby': 'launch-title' },
    h('section.nm-card', null, h('h2#launch-title', null, 'Clip launcher'),
      h('p.ui-hint', null, 'Choose one clip per track. Live launch uses Mixer live output on the project server.'),
      tracks.map((t, i) => h('label.nm-field', null, t.name, cells[i])),
      h('div.nm-row', null, name, edit('Save row', () => act('launch:add', 'launcher.add', { name: name.value, clips: cells.map(c => c.value).filter(Boolean) }))),
      h('div.nm-row', null, grid, h('button.ui-button', { onclick: () => play({ back: true }) }, 'Return to arrangement')),
      h('div.nm-row', null, h('label.nm-field', null, 'Write at beat', at), h('label.nm-field', null, 'Copies per clip', repeat)),
      (p.launcher?.rows || []).map(r => h('div.nm-row', null, h('strong', null, r.name),
        h('button.ui-button', { onclick: () => play({ row: r.id }) }, 'Launch'),
        edit('Write clips', () => act('launch:write', 'launcher.write', { row: r.id, at: Number(at.value), repeat: Number(repeat.value) })),
        edit('Remove row', () => act('launch:remove', 'launcher.remove', { row: r.id })))),
      h('button.ui-button', { onclick: () => dlg.close() }, 'Close')));
  dlg.onclose = () => dlg.remove();
  document.body.append(dlg);
  dlg.showModal();
}
