import { renderVocal } from './vocal.js';
import { bindRange } from '/vendor/ui-kit/range.js';
// app.js: shell, transport, tabs, shortcuts, refresh loop.
import { api, act, query, loadManifest, connectEvents, enumOf, CommandError } from './api.js';
import { Audio } from './audio.js';
import { S, h, clear, fmtPos, secToBeat, beatToSec, NOTE_NAMES, bus, emit, findClip } from './state.js';
import { renderArrange, arrangeKey } from './arrange.js';
import { renderEditor, editorKey } from './editor.js';
import { renderGuided, recording } from './guided.js';
import { renderCapture } from './capture.js';
import { renderMixer, tickMeters, restoreOutput } from './mixer.js';
import { renderInspector } from './inspector.js';
import { renderExport, renderLibrary, renderMaster } from './export.js';

export const audio = new Audio();
const $ = id => document.getElementById(id);

// ---------- feedback ----------
export function toast(msg, tone = 'info', ms = 4500) {
  const t = h('div.nm-toast', { role: tone === 'error' ? 'alert' : 'status', dataset: { tone } }, msg);
  $('toasts').append(t);
  setTimeout(() => t.remove(), ms);
}
export function status(msg) { $('status-msg').textContent = msg || ''; }

// run executes a UI action and reports errors in words a person can act on.
export async function run(fn, okMsg) {
  try {
    const r = await fn();
    if (r && r.warnings && r.warnings.length) toast(r.warnings.join(' · '), 'warn', 7000);
    if (okMsg) status(okMsg);
    await refresh();
    return r;
  } catch (e) {
    if (e instanceof CommandError && e.code === 'conflict') {
      toast('The project changed in another window or the CLI; showing the latest version. Try again.', 'warn');
      await refresh(true);
    } else {
      toast(e.message || String(e), 'error', 8000);
      console.error(e);
      await refresh().catch(() => {});
      if (S.p) renderTop(true); // put a refused header value back to the real one
    }
    return null;
  }
}

// ---------- state ----------
let refreshing = null;
export async function refresh(force) {
  if (refreshing) { await refreshing; if (!force) return; }
  refreshing = (async () => {
    const r = await query('app:load', 'state.get');
    const p = r.result;
    const changed = force || !S.p || p.revision !== S.p.revision;
    S.p = p;
    api.revision = p.revision;
    if (changed) renderAll();
    $('save-state').textContent = `saved · rev ${p.revision}`;
    $('save-state').dataset.state = 'saved';
  })();
  try { await refreshing; } finally { refreshing = null; }
}

export function renderAll() {
  if (!S.p) return;
  if (S.editClip && !findClip(S.editClip).clip) S.editClip = null;
  renderTop();
  renderView();
  renderInspector($('inspector'));
  savePrefs();
}

export function renderView() {
  const pane = $('v-' + S.view);
  if (!pane || !S.p) return;
  const keep = pane.querySelector('.nm-scroll');
  const sx = keep ? keep.scrollLeft : 0, sy = keep ? keep.scrollTop : 0;
  switch (S.view) {
    case 'guided': renderGuided(pane); break;
    case 'arrange': renderArrange(pane); break;
    case 'editor': renderEditor(pane); break;
    case 'capture': renderCapture(pane); break;
    case 'vocal': renderVocal(pane); break;
    case 'master': renderMaster(pane); break;
    case 'mixer': renderMixer(pane); break;
    case 'export': renderExport(pane); break;
    case 'library': renderLibrary(pane); break;
  }
  const sc = pane.querySelector('.nm-scroll');
  if (sc && keep) { sc.scrollLeft = sx; sc.scrollTop = sy; }
}

let syncSwing;
function renderTop(force) {
  const p = S.p;
  const setVal = force ? (el, v) => { el.value = v; } : setFieldVal;
  setVal($('proj-name'), p.name);
  setVal($('tempo'), p.tempo);
  setVal($('sig-num'), p.timeSigNum);
  setVal($('sig-den'), String(p.timeSigDen));
  setVal($('key'), NOTE_NAMES[p.keyRoot]);
  setVal($('scale'), p.scale);
  setVal($('swing'), p.swing);
  (syncSwing ??= bindRange($('swing')))();
  $('btn-loop').setAttribute('aria-pressed', String(!!p.loop.enabled));
  $('btn-metro').setAttribute('aria-pressed', String(!!p.metronome.enabled));
  document.title = `${p.name} · Noise Machine`;
}
function setFieldVal(el, v) { if (document.activeElement !== el) el.value = v; }

export function select(kind, id, track) {
  S.sel = { kind, id, track: track || null };
  renderInspector($('inspector'));
  document.querySelectorAll('[data-selected]').forEach(e => e.removeAttribute('data-selected'));
  if (id) document.querySelectorAll(`[data-id="${CSS.escape(id)}"]`).forEach(e => e.setAttribute('data-selected', ''));
}

export function trackSettings(id) {
  select('track', id, id);
  if (matchMedia('(max-width:960px)').matches) document.body.classList.add('nm-show-inspector');
  $('inspector').scrollTop = 0;
}

export function setView(v) {
  if (v === 'inspector') { document.body.classList.toggle('nm-show-inspector'); return; }
  document.body.classList.remove('nm-show-inspector');
  if (recording() && v !== 'guided') { toast('Finish or cancel the take first.'); return; }
  if (S.view !== 'guided') S.fullView = S.view;
  document.body.classList.toggle('guided', v === 'guided');
  S.view = v;
  document.querySelectorAll('.nm-tabs [role=tab]').forEach(b => b.setAttribute('aria-selected', String(b.dataset.view === v)));
  document.querySelectorAll('.nm-pane').forEach(p => { p.hidden = p.dataset.pane !== v; });
  renderView();
  savePrefs();
}

function savePrefs() {
  try {
    localStorage.setItem('nm-prefs', JSON.stringify({ view: S.view, fullView: S.fullView, guideStep: S.guideStep, zoom: S.zoom, ezoom: S.ezoom, grid: S.grid, editClip: S.editClip, cursor: S.cursor, autoLane: S.autoLane }));
  } catch (_) { /* private mode */ }
}
function loadPrefs() {
  try {
    const p = JSON.parse(localStorage.getItem('nm-prefs') || '{}');
    Object.assign(S, { view: p.view || 'arrange', fullView: p.fullView, guideStep: p.guideStep || 0, zoom: p.zoom || S.zoom, ezoom: p.ezoom || 96, grid: p.grid || 0.25, editClip: p.editClip || null, cursor: p.cursor || 0, autoLane: p.autoLane || {} });
  } catch (_) { /* ignore */ }
}

// ---------- transport ----------
export async function unlockAudio() {
  try {
    await audio.unlock();
    $('status-audio').textContent = `Sound on · ${audio.ctx.sampleRate} Hz · output latency ${audio.latencyMs().toFixed(0)} ms`;
    $('status-audio').dataset.state = 'on';
  } catch (e) { toast(e.message, 'error'); }
}

const playArgs = start => ({ start, loop: !!S.p.loop.enabled, client: api.client, target: 'clients' });

export async function play(fromBeat) {
  if (S.live) return run(() => act('transport:live-play', 'transport.play', { beat: fromBeat ?? S.cursor }));
  await unlockAudio();
  const start = fromBeat !== undefined ? fromBeat : S.cursor;
  $('btn-play').dataset.state = 'rendering';
  status('Rendering preview…');
  const r = await run(() => act('transport:play-button', 'playback.play', playArgs(start)));
  $('btn-play').dataset.state = '';
  if (r && r.result) status(`Preview rendered in ${(r.result.renderSec || 0).toFixed(2)} s (${r.result.durationSec.toFixed(1)} s of audio, peak ${r.result.peakDbfs} dBFS)`);
}

export async function stop() {
  if (S.live) {
    const r = await run(() => act('transport:live-stop', 'transport.stop', {}));
    if (r) S.cursor = r.result.beat;
    if (r?.result.session) {
      const session = r.result.session;
      const kept = await run(() => act('mixer:keep', 'recording.keep', { session }), 'Recorded takes added');
      if (!kept) toast('Recording saved in session ' + session, 'warn');
    }
    return;
  }
  const pos = audio.position();
  audio.stop();
  if (pos !== null) S.cursor = Math.max(0, secToBeat(pos));
  await run(() => act('transport:stop', 'playback.stop', { client: api.client }));
}

export async function seek(beat) {
  S.cursor = Math.max(0, beat);
  updatePos();
  if (S.live) return run(() => act('transport:live-seek', 'transport.seek', { beat: S.cursor }));
  await run(() => act('timeline:ruler-click', 'playback.seek', { beat: S.cursor, client: api.client }));
}

async function onPlayback(ev) {
  const msg = ev.data || ev;
  try {
    if (msg.action === 'play') {
      if (!audio.unlocked) { toast('The CLI asked this window to play, but sound is locked here. Click the page once.', 'warn'); return; }
      await audio.playFile(msg);
    } else if (msg.action === 'stop') {
      audio.stop();
    } else if (msg.action === 'seek') {
      S.cursor = msg.beat;
      updatePos();
    }
  } catch (e) { toast(e.message, 'error'); }
}

function updatePos() {
  if (!S.p) return;
  const sec = audio.position();
  const beat = S.live?.playing ? S.live.beat : sec === null ? S.cursor : secToBeat(sec);
  $('pos').textContent = fmtPos(beat);
  $('btn-play').setAttribute('aria-pressed', String(S.live?.playing ?? audio.playing));
  emit('playhead', beat);
}

function frame() {
  updatePos();
  tickMeters(audio);
  const peak = S.live ? Math.max(S.live.output.PeakL, S.live.output.PeakR) : audio.masterPeak();
  $('output-meter').value = Math.max(-60, 20 * Math.log10(peak || 0.001));
  const label = S.live ? 'DSP ' + Math.round(100 * S.live.renderLoad) + '%' : 'Browser';
  if ($('render-load').textContent !== label) $('render-load').textContent = label;
  requestAnimationFrame(frame);
}

// ---------- top bar wiring ----------
function wireTop() {
  $('btn-play').onclick = () => (S.live?.playing ?? audio.playing) ? stop() : play();
  $('btn-stop').onclick = () => stop();
  $('btn-rec').onclick = () => { setView('capture'); emit('record-toggle'); };
  $('btn-loop').onclick = () => run(() => act('transport:loop', 'loop.set', { enabled: !S.p.loop.enabled }));
  $('btn-metro').onclick = () => run(() => act('transport:metronome', 'metronome.set', { enabled: !S.p.metronome.enabled }));
  $('btn-undo').onclick = () => run(() => act('edit:undo', 'undo', {}), 'Undone');
  $('btn-redo').onclick = () => run(() => act('edit:redo', 'redo', {}), 'Redone');
  $('proj-name').onchange = e => run(() => act('project:name', 'project.set', { name: e.target.value }));
  $('tempo').onchange = e => run(() => act('transport:tempo', 'project.set', { tempo: parseFloat(e.target.value) }));
  $('sig-num').onchange = e => run(() => act('transport:timesig', 'project.set', { timeSigNum: parseInt(e.target.value, 10) }));
  $('sig-den').onchange = e => run(() => act('transport:timesig', 'project.set', { timeSigDen: e.target.value }));
  $('key').onchange = e => run(() => act('transport:key', 'project.set', { key: e.target.value }));
  $('scale').onchange = e => run(() => act('transport:scale', 'project.set', { scale: e.target.value }));
  $('swing').onchange = e => run(() => act('transport:swing', 'project.set', { swing: parseFloat(e.target.value) }));
  $('status-audio').onclick = async () => {
    if (!audio.ctx || audio.ctx.state !== 'running') return unlockAudio();
    const r = await run(() => query('transport:clients', 'playback.clients'));
    if (r) toast(`${r.result.length} playback window${r.result.length === 1 ? '' : 's'} attached: ` + r.result.map(c => `${c.label || c.id}${c.audioUnlocked ? ' (sound on)' : ' (sound locked)'}`).join(', '));
  };
  $('btn-help').onclick = () => $('help').showModal();
  $('help-close').onclick = () => $('help').close();
  document.querySelector('.nm-tabs a')?.addEventListener('click', e => {
    if (recording()) { e.preventDefault(); toast('Finish or cancel the take first.'); }
  });
  document.querySelectorAll('.nm-tabs [role=tab]').forEach(b => { b.onclick = () => setView(b.dataset.view); });
  for (const k of enumOf('project.set', 'key')) $('key').append(h('option', null, k));
  for (const s of enumOf('project.set', 'scale')) $('scale').append(h('option', null, s));
  // the first gesture anywhere unlocks sound so the CLI can play through this tab
  const first = () => { unlockAudio(); window.removeEventListener('pointerdown', first, true); window.removeEventListener('keydown', first, true); };
  window.addEventListener('pointerdown', first, true);
  window.addEventListener('keydown', first, true);
}

// ---------- shortcuts ----------
function typing(e) {
  const t = e.target;
  return t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable);
}
function onKey(e) {
  if (typing(e) || recording()) return;
  if (document.querySelector('dialog[open]')) return;
  const mod = e.ctrlKey || e.metaKey;
  if (e.key === ' ') {
    e.preventDefault();
    if (S.live) return S.live.playing ? stop() : play();
    if (audio.playing) {
      const pos = audio.position();
      audio.stop();
      if (pos !== null) S.cursor = Math.max(0, secToBeat(pos));
      run(() => act('shortcut:space', 'playback.stop', { client: api.client }));
    } else {
      unlockAudio().then(() => run(() => act('shortcut:space', 'playback.play', playArgs(S.cursor))));
    }
    return;
  }
  if (mod && e.key.toLowerCase() === 'z') {
    e.preventDefault();
    if (e.shiftKey) run(() => act('key:ctrl+shift+z', 'redo', {}), 'Redone');
    else run(() => act('key:ctrl+z', 'undo', {}), 'Undone');
    return;
  }
  if (e.key === '?') { $('help').showModal(); return; }
  if (!mod && /^[1-6]$/.test(e.key)) { setView(['arrange', 'editor', 'capture', 'mixer', 'export', 'library'][+e.key - 1]); return; }
  if (!mod && e.key.toLowerCase() === 'l') { $('btn-loop').click(); return; }
  if (!mod && e.key.toLowerCase() === 'r') { $('btn-rec').click(); return; }
  if (S.view === 'editor' && editorKey(e)) return;
  if (S.view === 'arrange') arrangeKey(e);
}

// ---------- boot ----------
async function boot() {
  loadPrefs();
  try {
    await loadManifest();
  } catch (e) {
    document.body.prepend(h('div.ui-alert', { role: 'alert' }, 'Cannot reach the Noise Machine server. Is `noisemachine serve` still running?'));
    return;
  }
  wireTop();
  document.addEventListener('keydown', onKey);
  bus.addEventListener('refresh', () => refresh());
  api.onBusy = n => {
    const el = $('save-state');
    if (el.dataset.state === 'down') return;
    if (n > 0) { el.textContent = 'working…'; el.dataset.state = 'busy'; }
    else if (S.p) { el.textContent = `saved · rev ${S.p.revision}`; el.dataset.state = 'saved'; }
  };
  api.onJob = info => {
    const el = $('status-job');
    clear(el);
    if (info.status === 'running') {
      el.append(h('progress.nm-progress', { max: 1, value: info.progress || 0 }), h('span', null, ` ${info.command} ${Math.round((info.progress || 0) * 100)}% ${info.message || ''} `),
        h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', onclick: () => run(() => act('status:cancel-job', 'job.cancel', { id: info.id })) }, 'Cancel'));
    }
    emit('job', info);
  };
  connectEvents({
    hello: () => { status('Connected'); refresh(); restoreOutput().catch(e => toast(e.message, 'warn')); },
    state: ev => { if (ev.revision !== api.revision || ev.client !== api.client) refresh(); },
    playback: onPlayback,
    down: () => { $('save-state').textContent = 'reconnecting…'; $('save-state').dataset.state = 'down'; },
  });
  audio.onEnded = () => updatePos();
  await refresh(true);
  setView(S.view);
  requestAnimationFrame(frame);
}

// exposed for the browser test harness and for debugging
window.nm = { S, api, audio, refresh, setView, select, play, stop, seek, beatToSec };
boot();
