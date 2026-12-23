// mixer.js: channel strips with gain, pan, mute/solo, routing, inserts, sends
// and meters. Track meters follow the render's per-track meter envelope; the
// master meter reads the live Web Audio output.
import { act, query, liveUpdates } from './api.js';
import { S, h, clear, findTrack } from './state.js';
import { midiControl } from './midi-in.js';
import { run, renderView, select, trackSettings, audio, toast, stop } from './app.js';

const meters = new Map(); // track id -> element

let socket;

function syncOutput() {
  const button = document.getElementById('live-output');
  if (!button) return;
  button.textContent = S.live ? 'Use browser output' : 'Use live output';
  const record = document.getElementById('live-record');
  record.hidden = !S.live || !(S.live.recording || S.live.device.hasIn || S.p.tracks.some(t => t.kind === 'instrument' && t.armed));
  record.textContent = S.live?.recording ? 'Stop and keep' : 'Record armed tracks';
  button.disabled = !!S.live?.recording;
  document.getElementById('live-input').hidden = !!S.live;
  const label = document.getElementById('output-state');
  label.textContent = S.live
    ? [S.live.countingIn ? 'Count-in' : S.live.recording ? 'Recording' : '', S.live.device.backend, S.live.device.rate + ' Hz', S.live.device.outPeriod + ' frames', S.live.stats.Underruns + ' underruns', S.live.error].filter(Boolean).join(' · ')
    : 'Browser preview';
}

async function toggleOutput(e) {
  const button = e.currentTarget;
  button.disabled = true;
  const input = document.getElementById('live-input').value;
  const r = S.live
    ? await run(() => act('mixer:live-off', 'audio.close', {}))
    : await run(() => act('mixer:live-on', 'audio.set', { period: 256, ...(input ? { input } : {}) }));
  button.disabled = false;
  if (r) connectOutput(r.result);
}

export async function restoreOutput() {
  const r = await query('mixer:output', 'audio.status');
  if (!socket) connectOutput(r.result);
}

function connectOutput(result) {
  socket?.close();
  socket = null;
  S.live = result.open ? result : null;
  syncOutput();
  if (!S.live) return;
  audio.stop();
  const ws = socket = liveUpdates();
  ws.onmessage = event => {
    if (ws !== socket) return;
    const state = JSON.parse(event.data);
    if (state.command) return;
    if (!state.open) { socket = null; ws.close(); }
    S.live = state.open ? state : null;
    syncOutput();
  };
  ws.onclose = () => {
    if (ws !== socket) return;
    socket = null;
    toast('Live connection lost. Switch to browser output to release the device.', 'warn');
  };
}

function inputSelector() {
  const select = h('select.ui-select', { id: 'live-input', 'aria-label': 'Live capture device' },
    h('option', { value: '' }, 'No live input'));
  query('mixer:inputs', 'audio.devices', { backend: 'pulse', capture: true, optional: true }).then(r => {
    if (r.warnings?.length) {
      select.disabled = true;
      select.title = r.warnings.join(' · ');
      select.options[0].textContent = 'PulseAudio input unavailable';
    }
    for (const d of r.result || []) select.append(h('option', { value: d.id }, d.name));
  }).catch(() => { select.disabled = true; });
  return select;
}

async function recordArmed() {
  if (S.live?.recording) return stop();
  if (!S.p.tracks.some(t => ['audio', 'instrument'].includes(t.kind) && t.armed)) {
    toast('Arm an audio or instrument track in Arrange first.', 'warn');
    return;
  }
  await run(() => act('mixer:record', 'transport.record', { beat: S.cursor, countIn: S.p.metronome.countInBars }));
}

export function renderMixer(pane) {
  clear(pane);
  meters.clear();
  const p = S.p;
  const buses = p.tracks.filter(t => t.kind === 'bus');
  const strips = h('div.nm-strips', { role: 'list' });
  for (const t of p.tracks) strips.append(strip(t, buses));
  strips.append(strip(p.master, buses, true));
  pane.append(
    h('div.nm-toolbar', { role: 'toolbar' },
      h('button.ui-button', { 'data-size': 'sm', onclick: async () => { const r = await run(() => act('tracks:add', 'track.add', { kind: 'bus', name: 'Bus ' + (buses.length + 1) })); if (r) select('track', r.result.id, r.result.id); } }, '+ Effect bus'),
      p.tracks.some(t => t.kind === 'instrument' && t.armed) ? midiControl(renderView) : null,
      h('button.ui-button', { 'data-size': 'sm', onclick: chainDialog }, 'Effect chains'),
      h('button.ui-button', { 'data-size': 'sm', onclick: mixDialog }, 'Groups and scenes'),
      inputSelector(),
      h('button.ui-button', { id: 'live-record', 'data-size': 'sm', onclick: recordArmed }),
      h('button.ui-button', { id: 'live-output', 'data-size': 'sm', onclick: toggleOutput }),
      h('span.ui-muted', { id: 'output-state' })),
    h('div.nm-scroll.nm-mixer-scroll', null, strips));
  syncOutput();
}

// Preview at most once per animation frame. The change handler owns the
// single undoable edit. A disconnected socket releases its held controls.
export function liveSlider(input, track, target, read = Number) {
  let pending, active;
  const send = args => act('mixer:preview', 'live.control', { track, target, ...args }, { socket: active })
    .catch(err => toast(err.message, 'warn'));
  const release = () => {
    cancelAnimationFrame(pending);
    if (active?.readyState === WebSocket.OPEN) send({ release: true });
    active = null;
  };
  input.addEventListener('input', () => {
    cancelAnimationFrame(pending);
    pending = requestAnimationFrame(() => {
      if (!input.isConnected || socket?.readyState !== WebSocket.OPEN) return;
      active = socket;
      send({ value: read(input.value) });
    });
  });
  for (const event of ['change','blur','pointercancel','pointerup']) input.addEventListener(event, release);
}

function strip(t, buses, isMaster) {
  const meter = h('div.nm-meter', { role: 'meter', 'aria-label': `${t.name} level`, 'aria-valuemin': -60, 'aria-valuemax': 6 }, h('div.nm-meterfill'), h('div.nm-meterpeak'));
  meters.set(isMaster ? '__master' : t.id, meter);
  const gain = h('input.nm-fader', {
    type: 'range', min: -60, max: 12, step: 0.1, value: t.gain, 'aria-label': `${t.name} gain`, orient: 'vertical',
    oninput: e => { gv.textContent = fmtDb(parseFloat(e.target.value)); },
    onchange: e => run(() => act('mixer:gain', 'track.set', { track: t.id, gain: parseFloat(e.target.value) })),
    ondblclick: () => run(() => act('mixer:gain', 'track.set', { track: t.id, gain: 0 })),
  });
  const gv = h('output.nm-val', null, fmtDb(t.gain));
  const pan = h('input.ui-range.nm-pan', {
    type: 'range', min: -1, max: 1, step: 0.01, value: t.pan, 'aria-label': `${t.name} pan`,
    onchange: e => run(() => act('mixer:pan', 'track.set', { track: t.id, pan: parseFloat(e.target.value) })),
    ondblclick: () => run(() => act('mixer:pan', 'track.set', { track: t.id, pan: 0 })),
  });
  liveSlider(gain, t.id, 'gain');
  liveSlider(pan, t.id, 'pan');
  const s = h('div.nm-strip', { role: 'listitem', dataset: { id: t.id, kind: t.kind }, style: { '--tc': t.color || '' } },
    h('button.nm-stripname', { onclick: () => trackSettings(t.id), title: 'Show instrument and effects' }, t.name),
    h('div.nm-inserts', null,
      (t.inserts || []).map(fx => h('div.nm-ins', { dataset: { bypass: String(fx.bypass), id: fx.id } },
        h('button.nm-insname', { onclick: () => select('effect', fx.id, t.id), title: 'Edit effect' }, fx.type),
        h('button.nm-tb', { 'aria-pressed': String(!fx.bypass), title: fx.bypass ? 'Bypassed: click to enable' : 'On: click to bypass', onclick: () => run(() => act('fx:bypass', 'fx.set', { effect: fx.id, bypass: !fx.bypass })) }, '⏻'))),
      h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', onclick: () => select('track', t.id, t.id) }, '+ fx')),
    !isMaster && t.kind !== 'bus' ? h('div.nm-sends', null,
      (t.sends || []).map(sd => h('label.nm-send', { title: `Send to ${(findTrack(sd.bus) || {}).name}` },
        h('span', null, '→ ' + ((findTrack(sd.bus) || {}).name || sd.bus)),
        h('input.ui-range', { type: 'range', min: -60, max: 6, step: 0.5, value: sd.level, 'aria-label': `Send level to ${(findTrack(sd.bus) || {}).name}`,
          onchange: e => run(() => act('mixer:send-level', 'send.set', { send: sd.id, level: parseFloat(e.target.value) })) }),
        h('button.nm-tb', { title: 'Remove send', 'aria-label': 'Remove send', onclick: () => run(() => act('mixer:remove-send', 'send.remove', { send: sd.id })) }, '×'))),
      buses.length ? h('select.ui-select.nm-addsend', { 'aria-label': `Add a send from ${t.name}`, onchange: e => { const b = e.target.value; e.target.value = ''; if (b) run(() => act('mixer:add-send', 'send.add', { track: t.id, bus: b, level: -12 })); } },
        h('option', { value: '' }, '+ send'), buses.filter(b => !(t.sends || []).some(x => x.bus === b.id)).map(b => h('option', { value: b.id }, b.name))) : null) : null,
    h('div.nm-panrow', null, h('span', null, 'L'), pan, h('span', null, 'R')),
    h('div.nm-faderrow', null, meter, gain),
    gv,
    !isMaster ? h('div.nm-ms', null,
      h('button.nm-tb', { 'aria-pressed': String(t.mute), onclick: () => run(() => act('mixer:mute', 'track.set', { track: t.id, mute: !t.mute })) }, 'M'),
      h('button.nm-tb', { 'aria-pressed': String(t.solo), onclick: () => run(() => act('mixer:solo', 'track.set', { track: t.id, solo: !t.solo })) }, 'S')) : null,
    !isMaster ? h('select.ui-select.nm-out', { 'aria-label': `${t.name} output`, onchange: e => run(() => act('mixer:output', 'track.set', { track: t.id, output: e.target.value })) },
      h('option', { value: 'master', selected: t.output === 'master' }, '→ Master'),
      buses.filter(b => b.id !== t.id).map(b => h('option', { value: b.id, selected: t.output === b.id }, '→ ' + b.name))) : h('div.nm-out.ui-muted', null, 'Output'),
  );
  return s;
}

const fmtDb = v => (v > 0 ? '+' : '') + v.toFixed(1) + ' dB';

const peaks = new Map();
export function tickMeters(audio) {
  if (!meters.size) return;
  const now = performance.now();
  for (const [id, el] of meters) {
    if (!document.body.contains(el)) continue;
    const level = id === '__master' ? S.live?.output : S.live?.tracks?.find(t => t.track === id);
    const v = level ? Math.max(level.PeakL, level.PeakR) : id === '__master' ? audio.masterPeak() : audio.trackLevel(id);
    const db = v > 0 ? 20 * Math.log10(v) : -90;
    const frac = Math.max(0, Math.min(1, (db + 60) / 66));
    el.firstChild.style.height = (frac * 100).toFixed(1) + '%';
    el.dataset.clip = String(db > -0.1);
    const pk = peaks.get(id) || { v: 0, t: 0 };
    if (frac > pk.v || now - pk.t > 1500) { pk.v = frac; pk.t = now; peaks.set(id, pk); }
    el.lastChild.style.bottom = (pk.v * 100).toFixed(1) + '%';
    el.setAttribute('aria-valuenow', db.toFixed(0));
  }
}

async function chainDialog() {
  let choices;
  try { choices = (await query('chains:list', 'chain.list')).result; }
  catch (e) { toast(e.message, 'warn'); return; }
  const track = h('select.ui-select', { name: 'track' }, [...S.p.tracks, S.p.master].map(t =>
    h('option', { value: t.id }, t.name || t.id)));
  const name = h('input.ui-input', { name: 'name', placeholder: 'New chain name' });
  const remove = h('button.ui-button', { disabled: true, onclick: () =>
    submit(() => act('chains:remove', 'chain.remove', { name: chain.value })) }, 'Remove saved chain');
  const chain = h('select.ui-select', { name: 'chain', onchange: () => {
    remove.disabled = !choices.find(x => x.name === chain.value)?.user;
  } }, choices.map(c => h('option', { value: c.name }, c.use + ' · ' + c.label + ' (' + c.count + ')')));
  const dlg = h('dialog#chains.ui-dialog', { 'aria-label': 'Effect chains' },
    h('h2', null, 'Effect chains'),
    h('label.nm-field', null, 'Track', track),
    h('label.nm-field', null, 'Chain', chain),
    h('div.nm-row', null, h('button.ui-button', { onclick: () =>
      submit(() => act('chains:apply', 'chain.apply', { track: track.value, name: chain.value })) }, 'Append chain'), remove),
    h('label.nm-field', null, 'Save all inserts on this track', name),
    h('div.nm-row', null, h('button.ui-button', { onclick: () =>
      submit(() => act('chains:save', 'chain.save', { track: track.value, name: name.value })) }, 'Save chain'),
    h('button.ui-button', { onclick: () => dlg.close() }, 'Close')));
  function submit(fn) { dlg.close(); run(fn); }
  dlg.onclose = () => dlg.remove();
  document.body.append(dlg);
  dlg.showModal();
}

function mixDialog() {
  const p = S.p;
  const name = h('input.ui-input', { placeholder: 'Group or scene name', 'aria-label': 'Name' });
  const members = h('select.ui-select', { multiple: true, size: 4, 'aria-label': 'Members' },
    p.tracks.map(t => h('option', { value: t.id }, t.name)));
  const membersNow = () => Array.from(members.selectedOptions, x => x.value);
  const gain = h('input.ui-input', { 'aria-label': 'Group gain', type: 'number', min: -70, max: 12, step: .1, value: 0 });
  const mute = h('input', { type: 'checkbox' }), solo = h('input', { type: 'checkbox' });
  const groups = h('select.ui-select', { 'aria-label': 'Group', onchange: load }, (p.groups || []).map(g => h('option', { value: g.id }, g.name)));
  const scenes = h('select.ui-select', { 'aria-label': 'Scene' }, (p.scenes || []).map(s => h('option', { value: s.id }, s.name)));
  function load() {
    const g = p.groups?.find(x => x.id === groups.value);
    if (!g) return;
    gain.value = g.gain;
    mute.checked = !!g.mute;
    solo.checked = !!g.solo;
    for (const option of members.options) option.selected = findTrack(option.value)?.group === g.id;
  }
  load();
  const button = (label, fn) => h('button.ui-button', { onclick: () => { dlg.close(); run(fn); } }, label);
  const dlg = h('dialog#mix-settings.ui-dialog', { 'aria-labelledby': 'mix-title' }, h('section.nm-card', null,
    h('h2#mix-title', null, 'Groups and scenes'), name,
    h('h3', null, 'VCA groups'), h('p.ui-hint', null, 'Select one or more tracks. A track can belong to one group.'),
    groups.options.length ? groups : null, members,
    button('Create group', () => act('group:add', 'group.add', { name: name.value, tracks: membersNow() })),
    groups.options.length ? h('div.nm-row', null, h('label.nm-inline', null, 'Gain dB', gain),
      h('label.nm-inline', null, mute, 'Mute'), h('label.nm-inline', null, solo, 'Solo'),
      button('Update group', () => act('group:set', 'group.set', { group: groups.value, tracks: membersNow(), gain: Number(gain.value), mute: mute.checked, solo: solo.checked })),
      button('Remove group', () => act('group:remove', 'group.remove', { group: groups.value }))) : null,
    h('h3', null, 'Mixer scenes'),
    h('p.ui-hint', null, 'Recall restores channel levels, pan, mute, solo, trim, polarity, width, inserts and sends. Groups stay as they are.'),
    button('Save scene', () => act('scene:save', 'scene.save', { name: name.value })),
    scenes.options.length ? h('div.nm-row', null, scenes,
      button('Recall scene', () => act('scene:recall', 'scene.recall', { scene: scenes.value })),
      button('Remove scene', () => act('scene:remove', 'scene.remove', { scene: scenes.value }))) : null,
    h('button.ui-button', { onclick: () => dlg.close() }, 'Close')));
  dlg.onclose = () => dlg.remove();
  document.body.append(dlg);
  dlg.showModal();
}
