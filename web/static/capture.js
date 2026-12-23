// capture.js: browser mic recording with count-in, overdub, latency
// compensation and hum-to-notes; WAV import; server-side device capture.
import { act, query, upload, api, enumOf } from './api.js';
import { Recorder } from './audio.js';
import { S, h, clear, barBeats, beatToSec, fmtPos, r3, bus, findClip } from './state.js';
import { run, toast, status, audio, unlockAudio, setView, refresh } from './app.js';
import { audition } from './editor.js';

const C = {
  rec: null, open: false, label: '', deviceId: localStorage.getItem('nm-mic') || '',
  devices: [], error: '', recording: false, armedAt: 0, downbeat: 0, mode: 'hum',
  track: '', playAlong: false, monitor: false, startBeat: 0, timer: null, meterRaf: 0,
  quant: 0, keysnap: false, droplow: false, preset: '',
  lastTake: null, lastResult: null, measuring: false, measured: null,
};

function micError(e) {
  const n = e && e.name;
  if (n === 'NotAllowedError' || n === 'SecurityError') return 'Microphone permission was refused. Allow the microphone for this page in the browser\'s site settings, then press Enable input again.';
  if (n === 'NotFoundError' || n === 'OverconstrainedError') return 'No input device was found (or the chosen one is gone). Plug one in or pick another.';
  if (n === 'NotReadableError') return 'The input device is busy or failed to start. Close other apps using it and try again.';
  return (e && e.message) || String(e);
}

async function openInput() {
  await unlockAudio();
  C.error = '';
  try {
    if (!C.rec) C.rec = new Recorder(audio);
    const info = await C.rec.open(C.deviceId);
    C.open = true; C.label = info.label;
    C.rec.setMonitor(C.monitor);
    C.devices = await Recorder.devices();
  } catch (e) {
    C.open = false; C.error = micError(e);
  }
  rerender();
}

function latencyToUse() {
  if (S.p.recordOffsetMs) return { ms: S.p.recordOffsetMs, src: 'calibrated in this project' };
  const est = audio.latencyMs() + (C.rec && C.rec.stream ? inputLatencyMs() : 0);
  return { ms: Math.round(est * 10) / 10, src: 'estimated by the browser (not calibrated)' };
}
function inputLatencyMs() {
  const t = C.rec.stream.getAudioTracks()[0];
  const s = t && t.getSettings ? t.getSettings() : {};
  return s.latency ? s.latency * 1000 : 0;
}

async function startRecording() {
  if (C.recording) return;
  if (!C.open) { await openInput(); if (!C.open) return; }
  const p = S.p;
  C.startBeat = S.cursor;
  let song = null;
  if (C.playAlong) {
    status('Rendering the song to play along…');
    const r = await run(() => act('transport:play', 'render.preview', { start: C.startBeat, client: api.client, name: 'overdub-guide.wav' }));
    if (!r) return;
    song = r.result;
  }
  const beats = Math.round((p.metronome.countInBars || 0) * barBeats());
  C.rec.start();
  C.recording = true;
  C.armedAt = audio.ctx.currentTime;
  C.downbeat = beats > 0 ? audio.countIn(beats, p.tempo, Math.round(barBeats()), 0.4) : audio.ctx.currentTime + 0.1;
  if (song) await audio.playFile({ file: song.path, startSec: song.startSec }, C.downbeat - audio.ctx.currentTime);
  C.timer = setInterval(() => updateClock(), 100);
  rerender();
}

function updateClock() {
  const el = document.getElementById('cap-clock');
  if (!el || !C.recording) return;
  const t = audio.ctx.currentTime - C.downbeat;
  el.textContent = t < 0 ? `count-in ${Math.ceil(-t * S.p.tempo / 60)}` : `${t.toFixed(1)} s`;
}

async function stopRecording(keep) {
  if (!C.recording) return;
  clearInterval(C.timer);
  C.recording = false;
  audio.stop();
  if (!keep) { C.rec.cancel(); status('Take discarded'); rerender(); return; }
  const recStart = C.rec.startCtxTime || C.armedAt;
  const pre = Math.max(0, C.downbeat - recStart);
  const blob = await C.rec.stop();
  const name = `take-${new Date().toISOString().slice(11, 19).replace(/:/g, '')}`;
  status('Saving take…');
  const up = await run(() => upload('capture:upload-take', 'wav', blob, name, 'recorded'));
  if (!up) return;
  const asset = up.result.asset;
  const lat = latencyToUse();
  const args = { asset: asset.id, start: C.startBeat, preSeconds: r3(pre), latencyMs: lat.ms, name };
  if (C.track) args.track = C.track;
  const t = await run(() => act('capture:keep-take', 'record.add-take', args), `Kept ${name}: ${asset.duration.toFixed(1)} s, latency ${lat.ms} ms ${lat.src}`);
  if (!t) return;
  C.lastTake = { asset, clip: t.result.clip.id, track: t.result.track, pre };
  C.track = C.track || t.result.track;
  C.lastResult = null;
  if (C.mode === 'hum') await transcribe();
  rerender();
}

function takeOffset(tk) {
  const c = findClip(tk.clip).clip;
  return c && c.kind === 'audio' ? c.offset : tk.pre + latencyToUse().ms / 1000;
}

async function transcribe() {
  const tk = C.lastTake;
  if (!tk) return;
  const f = document.getElementById('cap-form');
  const val = n => f && f.elements[n];
  const args = {
    asset: tk.asset.id,
    start: C.startBeat,
    // start where the take's audio clip starts, so transcribing again after
    // "Start at first note" does not shift twice
    offsetSec: r3(takeOffset(tk)),
    alignStart: val('align') ? val('align').checked : false,
    alignClip: val('align') && val('align').checked && findClip(tk.clip).clip ? tk.clip : undefined,
    quantize: val('quant') ? parseFloat(val('quant').value) : 0,
    keySnap: val('keysnap') ? val('keysnap').checked : false,
    dropLow: val('droplow') ? val('droplow').checked : false,
    preset: val('preset') && val('preset').value ? val('preset').value : undefined,
  };
  const t0 = performance.now();
  const r = await run(() => act('capture:transcribe', 'transcribe.run', args));
  if (!r) return;
  const res = r.result;
  C.lastResult = { ...res, uiMs: Math.round(performance.now() - t0) };
  const clipId = res.clip;
  if (clipId) { S.editClip = clipId; S.selNotes.clear(); }
  status(`${res.count} notes from the take (${res.flaggedLowConfidence} flagged unsure) · analysis ${res.analysisMs} ms, end to end ${C.lastResult.uiMs} ms`);
  rerender();
}

async function measureLatency() {
  if (!C.open) { await openInput(); if (!C.open) return; }
  C.measuring = true; rerender();
  C.rec.start();
  const ctx = audio.ctx;
  await new Promise(r => setTimeout(r, 50));
  const t0 = ctx.currentTime + 0.2;
  for (let i = 0; i < 3; i++) {
    const o = ctx.createOscillator(); const g = ctx.createGain();
    o.frequency.value = 2000; g.gain.setValueAtTime(0.8, t0 + i); g.gain.exponentialRampToValueAtTime(0.0001, t0 + i + 0.01);
    o.connect(g).connect(ctx.destination); o.start(t0 + i); o.stop(t0 + i + 0.02);
  }
  await new Promise(r => setTimeout(r, 3600));
  const expected = t0 - (C.rec.startCtxTime || t0 - 0.2);
  const blob = await C.rec.stop();
  const up = await run(() => upload('capture:upload-take', 'wav', blob, 'latency-check', 'recorded'));
  C.measuring = false;
  if (!up) { rerender(); return; }
  const r = await run(() => act('capture:measure-latency', 'record.measure-latency', { asset: up.result.asset.id, expectedSec: r3(expected) }));
  C.measured = r ? r.result : null;
  rerender();
}

async function importWav(file, ui) {
  const r = await run(() => upload(ui, 'wav', file, file.name.replace(/\.[^.]+$/, '')));
  if (!r) return;
  const asset = r.result.asset;
  const args = { asset: asset.id, start: S.cursor, preSeconds: 0, latencyMs: 0, name: asset.name };
  if (C.track) args.track = C.track;
  const t = await run(() => act('capture:keep-take', 'record.add-take', args), `Imported ${file.name} at ${fmtPos(S.cursor)}`);
  if (!t) return;
  C.lastTake = { asset, clip: t.result.clip.id, track: t.result.track, pre: 0 };
  C.startBeat = S.cursor;
  C.lastResult = null;
  if (C.mode === 'hum') await transcribe();
  rerender();
}

function meterLoop() {
  cancelAnimationFrame(C.meterRaf);
  const cv = document.getElementById('cap-meter');
  if (!cv || !C.open) return;
  const g = cv.getContext('2d');
  const tick = () => {
    if (!document.body.contains(cv)) return;
    const v = C.rec ? C.rec.level() : 0;
    const db = v > 0 ? 20 * Math.log10(v) : -90;
    const w = cv.width, hgt = cv.height;
    g.clearRect(0, 0, w, hgt);
    const frac = Math.max(0, Math.min(1, (db + 60) / 60));
    g.fillStyle = db > -1 ? '#e5484d' : db > -12 ? '#f3c46f' : '#7cd9aa';
    g.fillRect(0, 0, w * frac, hgt);
    cv.setAttribute('aria-valuenow', db.toFixed(0));
    cv.title = `${db.toFixed(1)} dBFS`;
    C.meterRaf = requestAnimationFrame(tick);
  };
  tick();
}

function rerender() {
  const pane = document.getElementById('v-capture');
  if (pane && !pane.hidden) renderCapture(pane);
}

export function renderCapture(pane) {
  clear(pane);
  const p = S.p;
  const audioTracks = p.tracks.filter(t => t.kind === 'audio');
  const lat = latencyToUse();

  const devSel = h('select.ui-select', { 'aria-label': 'Input device', onchange: e => { C.deviceId = e.target.value; localStorage.setItem('nm-mic', C.deviceId); if (C.open) openInput(); } },
    h('option', { value: '' }, 'Default input'),
    C.devices.map(d => h('option', { value: d.deviceId, selected: d.deviceId === C.deviceId }, d.label || 'Input ' + d.deviceId.slice(0, 6))));

  const input = h('section.nm-card', { 'aria-labelledby': 'cap-h1' },
    h('h2#cap-h1', null, '1 · Input'),
    h('div.nm-row', null, devSel,
      h('button.ui-button', { onclick: openInput, 'aria-pressed': String(C.open) }, C.open ? 'Input on' : 'Enable input'),
      h('canvas#cap-meter.nm-meterbar', { width: 240, height: 14, role: 'meter', 'aria-label': 'Input level', 'aria-valuemin': -60, 'aria-valuemax': 0 })),
    C.error ? h('div.ui-alert', { role: 'alert', dataset: { tone: 'danger' } }, C.error) : null,
    C.open ? h('p.ui-hint', null, `Listening on “${C.label}”. Input monitoring is ${C.monitor ? 'on: use headphones to avoid feedback' : 'off'}.`) :
      h('p.ui-hint', null, 'The browser asks for microphone permission the first time. Nothing is sent anywhere: takes are saved into this project folder.'),
    h('label.nm-inline', null, h('input', { type: 'checkbox', checked: C.monitor, onchange: e => { C.monitor = e.target.checked; if (C.rec) C.rec.setMonitor(C.monitor); } }), ' Monitor input (hear yourself)'),
  );

  const form = h('form#cap-form.nm-card', { onsubmit: e => e.preventDefault(), 'aria-labelledby': 'cap-h2' },
    h('h2#cap-h2', null, '2 · Take'),
    h('div.ui-button-group.nm-seg', { role: 'radiogroup', 'aria-label': 'What to make' },
      h('button.ui-button', { type: 'button', role: 'radio', 'aria-checked': String(C.mode === 'hum'), onclick: () => { C.mode = 'hum'; rerender(); } }, 'Hum → notes'),
      h('button.ui-button', { type: 'button', role: 'radio', 'aria-checked': String(C.mode === 'audio'), onclick: () => { C.mode = 'audio'; rerender(); } }, 'Audio take')),
    h('div.nm-row', null,
      h('label.nm-inline', null, 'Into ', h('select.ui-select', { onchange: e => { C.track = e.target.value; } },
        h('option', { value: '' }, 'a new audio track'), audioTracks.map(t => h('option', { value: t.id, selected: t.id === C.track }, t.name)))),
      h('label.nm-inline', null, 'at ', h('strong', null, fmtPos(S.cursor))),
      h('label.nm-inline', null, 'Count-in ', h('select.ui-select', { onchange: e => run(() => act('capture:count-in', 'metronome.set', { countInBars: parseInt(e.target.value, 10) })) },
        [0, 1, 2, 4].map(n => h('option', { value: n, selected: n === p.metronome.countInBars }, n + (n === 1 ? ' bar' : ' bars'))))),
      h('label.nm-inline', null, h('input', { type: 'checkbox', checked: C.playAlong, onchange: e => { C.playAlong = e.target.checked; } }), ' Play the song while recording')),
    C.mode === 'hum' ? h('div.nm-row', null,
      h('label.nm-inline', null, 'Quantize ', h('select.ui-select', { name: 'quant', onchange: e => { C.quant = Number(e.target.value); } }, [['Off', 0], ['1/8', 0.5], ['1/16', 0.25]].map(([l, v]) => h('option', { value: v, selected: v === C.quant }, l)))),
      h('label.nm-inline', null, h('input', { type: 'checkbox', name: 'keysnap', checked: C.keysnap, onchange: e => { C.keysnap = e.target.checked; } }), ` Snap to ${p.scale}`),
      h('label.nm-inline', { title: 'Skip the silence before the first note, and move the take with the notes' }, h('input', { type: 'checkbox', name: 'align', checked: C.align !== false, onchange: e => { C.align = e.target.checked; } }), ' Start at first note'),
      h('label.nm-inline', null, h('input', { type: 'checkbox', name: 'droplow', checked: C.droplow, onchange: e => { C.droplow = e.target.checked; } }), ' Drop unsure notes'),
      h('label.nm-inline', null, 'Sound ', h('select.ui-select', { name: 'preset', onchange: e => { C.preset = e.target.value; } }, h('option', { value: '', selected: !C.preset }, 'default lead'),
        ['lead/liquid-sine', 'lead/saw-lead', 'lead/square-whistle'].map(x => h('option', { value: x, selected: x === C.preset }, x.split('/')[1]))))) : null,
    h('div.nm-row.nm-recrow', null,
      C.recording ?
        [h('button.ui-button', { type: 'button', 'data-variant': 'primary', onclick: () => stopRecording(true) }, '■ Stop and keep'),
          h('button.ui-button', { type: 'button', onclick: () => stopRecording(false) }, '✕ Cancel'),
          h('output#cap-clock.nm-clock', null, '…')] :
        [h('button.ui-button.nm-recbtn', { type: 'button', 'data-variant': 'primary', disabled: C.measuring, onclick: startRecording }, '● Record'),
          h('label.ui-button', { 'data-variant': 'quiet' }, 'Import audio…', h('input.ui-visually-hidden', { type: 'file', accept: '.wav,.wave,.bwf,.rf64,.aif,.aiff,.aifc,.mp3,.mp2,.flac,.ogg,.oga,.opus,audio/wav,audio/x-wav', onchange: e => e.target.files[0] && importWav(e.target.files[0], 'capture:import-wav') }))]),
    h('p.ui-hint', null, `Latency compensation: ${lat.ms} ms, ${lat.src}. The original take is kept untouched in assets/.`),
  );
  form.addEventListener('dragover', e => { e.preventDefault(); form.dataset.drop = '1'; });
  form.addEventListener('dragleave', () => { delete form.dataset.drop; });
  form.addEventListener('drop', e => { e.preventDefault(); delete form.dataset.drop; const f = e.dataTransfer.files[0]; if (f) importWav(f, 'capture:drop-wav'); });

  // result of the last take
  let result = null;
  if (C.lastTake) {
    const r = C.lastResult;
    const clip = S.editClip ? findClip(S.editClip).clip : null;
    result = h('section.nm-card', { 'aria-labelledby': 'cap-h3' },
      h('h2#cap-h3', null, '3 · Result'),
      h('p', null, `Take “${C.lastTake.asset.name}”: ${C.lastTake.asset.duration.toFixed(2)} s at ${C.lastTake.asset.sampleRate} Hz.`),
      r ? h('p', null, `${r.count} notes · ${r.flaggedLowConfidence} unsure (dashed in the piano roll) · tracker ${r.analysisMs} ms · end to end ${r.uiMs} ms.`) : null,
      h('div.nm-row', null,
        h('button.ui-button', { onclick: transcribe }, r ? 'Transcribe again' : 'Turn into notes'),
        r && clip ? h('button.ui-button', { 'data-variant': 'primary', onclick: () => audition(clip, true) }, '▶ Notes vs take') : null,
        r ? h('button.ui-button', { onclick: () => setView('editor') }, 'Edit notes') : null),
      h('p.ui-hint', null, 'Monophonic only: chords are not transcribed. Silence is ignored and doubtful notes are flagged rather than guessed.'));
  }

  // latency
  const latCard = h('details.ui-disclosure.nm-card', null, h('summary', null, 'Latency'),
    h('p', null, `Browser output latency: ${audio.ctx ? audio.latencyMs().toFixed(1) : '?'} ms. Project compensation: ${p.recordOffsetMs} ms (0 = use the browser estimate).`),
    h('div.nm-row', null,
      h('label.nm-inline', null, 'Compensation ms ', h('input.ui-input', { type: 'number', step: 0.1, value: p.recordOffsetMs, onchange: e => run(() => act('capture:latency', 'record.set-latency', { ms: parseFloat(e.target.value) || 0 })) })),
      h('button.ui-button', { onclick: measureLatency, disabled: C.measuring || C.recording }, C.measuring ? 'Measuring…' : 'Measure with speakers → mic')),
    C.measured ? h('p', null, `Measured round trip: ${C.measured.latencyMs} ms. `, h('button.ui-button', { 'data-size': 'sm', onclick: () => run(() => act('capture:latency', 'record.set-latency', { ms: C.measured.latencyMs })) }, 'Use it')) : null,
    h('p.ui-hint', null, 'Measuring plays three clicks through the speakers and records them, so it needs speakers and a mic that can hear them (no headphones).'));

  // server-side capture helper
  const srv = h('details.ui-disclosure.nm-card', { ontoggle: async e => { if (e.target.open && !C.srvDevices) { const r = await query('capture:devices', 'device.list'); C.srvDevices = r.result; rerender(); } } },
    h('summary', null, 'Record on this computer\'s audio input (server helper)'),
    serverCapture());

  pane.append(h('div.nm-scroll.nm-capture', null, input, form, result, latCard, srv));
  if (C.srvDevices) srv.open = true;
  meterLoop();
}

function serverCapture() {
  const d = C.srvDevices;
  if (!d) return h('p.ui-muted', null, 'Looking for capture helpers…');
  const list = d.capture || [];
  const dev = h('select.ui-select', { 'aria-label': 'Server input device' }, list.map(x => h('option', { value: x.id }, `${x.name || x.id}${x.virtual ? ' (virtual)' : ''}`)));
  const secs = h('input.ui-input', { type: 'number', min: 1, max: 1800, value: 8, 'aria-label': 'Seconds' });
  return h('div', null,
    h('p.ui-hint', null, (d.notes || []).join(' ') || 'Uses parec, pw-record, arecord or sox when installed. Same as `noisemachine record capture`.'),
    list.length ? h('div.nm-row', null, dev, h('label.nm-inline', null, secs, ' s'),
      h('button.ui-button', { onclick: () => run(() => act('capture:record', 'record.capture', { device: dev.value, seconds: parseFloat(secs.value), start: S.cursor, track: C.track || undefined, transcribe: C.mode === 'hum', alignStart: C.mode === 'hum' && C.align !== false })) }, '● Record')) :
      h('p', null, 'No capture device was found on this computer.'));
}

bus.addEventListener('record-toggle', () => { if (C.recording) stopRecording(true); else startRecording(); });
