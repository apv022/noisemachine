import { liveSlider } from './mixer.js';
// inspector.js: details for the current selection: instrument, effects,
// sampler zones, automation, clip, section, marker and song settings.
import { act, query, enumOf } from './api.js';
import { S, h, clear, findTrack, findClip, findEffect, fmtPos, r3, barBeats, field, noteName, num } from './state.js';
import { run, select, toast, audio, unlockAudio, setView, refresh } from './app.js';
import { autoParams } from './arrange.js';
import { upload } from './api.js';

let catalogLoading = null;
async function ensureCatalog() {
  if (S.catalog) return;
  if (!catalogLoading) catalogLoading = query('app:catalog', 'catalog.list').then(r => { S.catalog = r.result; });
  await catalogLoading;
}
async function presets(kind, force) {
  if (!S.presets[kind] || force) {
    const r = await query(kind && S.catalog && S.catalog.effects.some(e => e.type === kind) ? 'fx:preset' : 'instrument:preset', 'preset.list', { kind });
    S.presets[kind] = r.result || [];
  }
  return S.presets[kind];
}

export async function renderInspector(el) {
  if (!S.p) return;
  await ensureCatalog();
  clear(el);
  const s = S.sel;
  let body = null;
  if (s.kind === 'clip') {
    const { clip, track } = findClip(s.id);
    if (clip) body = clipPanel(clip, track);
  } else if (s.kind === 'section') {
    const sec = (S.p.sections || []).find(x => x.id === s.id);
    if (sec) body = sectionPanel(sec);
  } else if (s.kind === 'marker') {
    const m = (S.p.markers || []).find(x => x.id === s.id);
    if (m) body = markerPanel(m);
  } else if (s.kind === 'effect') {
    const { fx, track } = findEffect(s.id);
    if (track) body = trackPanel(track, fx.id);
  } else if (s.kind === 'track') {
    const t = findTrack(s.id);
    if (t) body = trackPanel(t);
  }
  el.append(body || songPanel());
}

// ---------- parameter controls ----------
function toSlider(p, v) { return p.scale === 'log' ? Math.log(v / p.min) / Math.log(p.max / p.min) : (v - p.min) / (p.max - p.min); }
function fromSlider(p, x) { return p.scale === 'log' ? p.min * Math.pow(p.max / p.min, x) : p.min + x * (p.max - p.min); }
function fmtVal(p, v) {
  if (p.scale === 'enum') return (p.options || [])[Math.round(v)] || v;
  if (p.scale === 'bool') return v >= 0.5 ? 'on' : 'off';
  const a = Math.abs(v);
  const s = p.scale === 'int' ? String(Math.round(v)) : a >= 1000 ? v.toFixed(0) : a >= 10 ? v.toFixed(1) : v.toFixed(3).replace(/0+$/, '').replace(/\.$/, '');
  return s + (p.unit ? ' ' + p.unit : '');
}

function paramControl(p, value, onCommit, idp, track, prefix) {
  const v = value === undefined ? p.default : value;
  const id = `${idp}-${p.name}`.replace(/[^a-zA-Z0-9_-]/g, '_');
  let input;
  const out = h('output.nm-pval', { for: id }, fmtVal(p, v));
  if (p.scale === 'enum') {
    input = h('select.ui-select', { id, onchange: e => onCommit(parseInt(e.target.value, 10)) }, (p.options || []).map((o, i) => h('option', { value: i, selected: Math.round(v) === i }, o)));
  } else if (p.scale === 'bool') {
    input = h('input', { id, type: 'checkbox', checked: v >= 0.5, onchange: e => onCommit(e.target.checked ? 1 : 0) });
  } else if (p.scale === 'int') {
    input = h('input.ui-input.nm-int', { id, type: 'number', min: p.min, max: p.max, step: 1, value: Math.round(v), onchange: e => onCommit(parseInt(e.target.value, 10)) });
  } else {
    // slider for feel, plus a number box for an exact value
    const exact = h('input.nm-pval', { type: 'number', step: 'any', min: p.min, max: p.max, value: Number(v.toPrecision(5)), 'aria-label': `${p.label} value${p.unit ? ' (' + p.unit + ')' : ''}`, title: p.unit || '',
      onchange: e => { const x = parseFloat(e.target.value); if (Number.isFinite(x)) onCommit(Math.min(p.max, Math.max(p.min, x))); } });
    input = h('input.ui-range', {
      id, type: 'range', min: 0, max: 1, step: 0.001, value: toSlider(p, v),
      oninput: e => { exact.value = Number(fromSlider(p, parseFloat(e.target.value)).toPrecision(4)); },
      onchange: e => onCommit(Number(fromSlider(p, parseFloat(e.target.value)).toPrecision(5))),
      ondblclick: () => onCommit(p.default),
    });
    liveSlider(input, track, prefix + p.name, x => Math.max(p.min, Math.min(p.max, fromSlider(p, Number(x)))));
    return h('div.nm-param', { title: p.desc || '' }, h('label', { for: id }, p.label), input, exact);
  }
  return h('div.nm-param', { title: p.desc || '' }, h('label', { for: id }, p.label), input, out);
}

function paramGroup(params, values, onCommit, idp, track, prefix) {
  const common = params.filter(p => !p.advanced);
  const adv = params.filter(p => p.advanced);
  return h('div', null,
    h('div.nm-params', null, common.map(p => paramControl(p, values[p.name], v => onCommit(p.name, v), idp, track, prefix))),
    adv.length ? h('details.ui-disclosure.nm-adv', null, h('summary', null, `Advanced (${adv.length})`),
      h('div.nm-params', null, adv.map(p => paramControl(p, values[p.name], v => onCommit(p.name, v), idp, track, prefix)))) : null);
}

// ---------- track ----------
function trackPanel(t, focusFx) {
  const isMaster = t.kind === 'master';
  const wrap = h('div.nm-insp');
  wrap.append(h('div.nm-insp-head', null,
    h('h2', null, t.name),
    !isMaster ? h('input.nm-color', { type: 'color', value: t.color || '#888888', 'aria-label': 'Track colour', onchange: e => run(() => act('tracks:color', 'track.set', { track: t.id, color: e.target.value })) }) : null));

  if (!isMaster) {
    wrap.append(h('div.nm-row', null,
      h('input.ui-input', { value: t.name, 'aria-label': 'Track name', onchange: e => run(() => act('tracks:rename', 'track.set', { track: t.id, name: e.target.value })) }),
      h('button.ui-button', { 'data-size': 'sm', title: 'Move up', 'aria-label': 'Move track up', onclick: () => run(() => act('tracks:drag-reorder', 'track.move', { track: t.id, index: Math.max(0, S.p.tracks.indexOf(t) - 1) })) }, '↑'),
      h('button.ui-button', { 'data-size': 'sm', title: 'Move down', 'aria-label': 'Move track down', onclick: () => run(() => act('tracks:drag-reorder', 'track.move', { track: t.id, index: S.p.tracks.indexOf(t) + 1 })) }, '↓'),
      h('button.ui-button', { 'data-size': 'sm', onclick: () => run(() => act('tracks:duplicate', 'track.duplicate', { track: t.id })) }, 'Duplicate'),
      h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', 'data-tone': 'danger', onclick: () => { if (confirm(`Remove track “${t.name}”? Undo brings it back; recorded audio files stay in assets/.`)) { select(null, null); run(() => act('tracks:remove', 'track.remove', { ids: t.id })); } } }, 'Remove')));
  }

  if (t.kind === 'instrument') wrap.append(scoreControls(t));
  if (t.instrument?.type === 'drumkit2') {
    const buses = S.p.tracks.filter(b => b.kind === 'bus');
    wrap.append(h('details#drum-outputs', null, h('summary', null, 'Piece outputs'),
      enumOf('drum.output', 'part').map(part => field(part, h('select.ui-select', { 'aria-label': part + ' output',
        onchange: e => run(() => act('kit:output', 'drum.output', { track: t.id, part, bus: e.target.value || undefined })) },
        h('option', { value: '' }, 'Main kit'), buses.map(b => h('option', { value: b.id, selected: t.outputs?.[part] === b.id }, b.name)))))));
  }
  wrap.append(h('details#channel-input', null, h('summary', null, 'Trim and stereo width'),
    field('Input trim dB', h('input.ui-input', { type: 'number', min: -40, max: 40, step: .1, value: t.trim || 0, onchange: e => run(() => act('track:trim', 'track.set', { track: t.id, trim: num(e.target) })) })),
    field('Width', h('input.ui-input', { type: 'number', min: 0, max: 2, step: .01, value: t.width ?? 1, onchange: e => run(() => act('track:width', 'track.set', { track: t.id, width: num(e.target) })) })),
    h('label.nm-inline', null, h('input', { type: 'checkbox', checked: t.polarity, onchange: e => run(() => act('track:polarity', 'track.set', { track: t.id, polarity: e.target.checked })) }), 'Invert polarity')));
  if (t.kind === 'instrument' || t.kind === 'audio') {
    wrap.append(h('section.nm-isec', { id: 'track-print' }, h('h3', null, 'Render track'),
      t.frozen ? h('p.ui-hint', null, 'Playing the frozen audio. Unfreeze to hear edits to clips and effects.') :
        h('p.ui-hint', null, 'Freeze keeps the source. Bounce adds an audio track and mutes the original. Join replaces all clips on this audio track.'),
      h('div.nm-row', null,
        t.frozen ? h('button.ui-button', { onclick: () => run(() => act('track:unfreeze', 'track.unfreeze', { track: t.id })) }, 'Unfreeze') :
          h('button.ui-button', { onclick: () => run(() => act('track:freeze', 'track.freeze', { track: t.id })) }, 'Freeze'),
        !t.frozen ? h('button.ui-button', { onclick: () => run(() => act('track:bounce', 'track.bounce', { track: t.id })) }, 'Bounce') : null,
        !t.frozen && t.kind === 'audio' ? h('button.ui-button', { onclick: () => run(() => act('track:join', 'clip.join', { track: t.id })) }, 'Join all clips') : null)));
  }
  if (t.kind === 'audio') {
    wrap.append(generator(t));
    wrap.append(h('section.nm-isec', null, h('h3', null, 'Live recording'),
      field('Input', h('select.ui-select', { onchange: e => run(() => act('track:input', 'track.set', { track: t.id, input: e.target.value })) },
        ['1', '2', '1+2'].map(value => h('option', { value, selected: value === (t.input || '1') }, value)))),
      field('Monitor', h('select.ui-select', { onchange: e => run(() => act('track:monitor', 'track.set', { track: t.id, monitor: e.target.value })) },
        ['auto', 'on', 'off'].map(value => h('option', { value, selected: value === (t.monitor || 'auto') }, value)))),
      h('p.ui-hint', null, 'Use headphones for monitoring. Choose off for a loopback input.')));
  }
  if (t.instrument) wrap.append(instrumentPanel(t));
  wrap.append(effectsPanel(t, focusFx));
  if (!isMaster) wrap.append(automationPanel(t));
  return wrap;
}

function searchPresets(kind, select, current) {
  let patches = [];
  const filter = h('input.ui-input', { type: 'search', placeholder: 'Name or tag…', 'aria-label': 'Search ' + kind + ' presets', oninput: update });
  function update() {
    select.options.length = 1;
    const term = filter.value.trim().toLowerCase();
    for (const p of patches) {
      if (![p.name, p.label, ...(p.tags || [])].join(' ').toLowerCase().includes(term)) continue;
      select.append(h('option', { value: p.name, selected: p.name === current }, (p.label || p.name) + (p.source === 'project' ? ' (yours)' : '')));
    }
    select.disabled = select.options.length === 1;
  }
  presets(kind).then(list => { patches = list; filter.hidden = !list.length; update(); });
  return filter;
}

let matchLevel = false;
function instrumentPanel(t) {
  const inst = t.instrument;
  const def = S.catalog.instruments.find(i => i.type === inst.type);
  const presetSel = h('select.ui-select', { 'aria-label': 'Preset', onchange: e => { if (e.target.value) run(() => act('instrument:preset', 'instrument.set', { track: t.id, preset: e.target.value, matchLevel: matchLevel && !e.target.value.startsWith("user/") })); } },
    h('option', { value: '' }, inst.preset ? inst.preset : '(custom)'));
  const sec = h('section.nm-isec', { 'aria-label': 'Instrument' },
    h('h3', null, 'Instrument'),
    h('div.nm-row', null,
      h('select.ui-select', { 'aria-label': 'Instrument type', onchange: e => run(() => act('instrument:type', 'instrument.set', { track: t.id, type: e.target.value })) },
        S.catalog.instruments.map(i => h('option', { value: i.type, selected: i.type === inst.type }, i.label))),
      searchPresets(inst.type, presetSel, inst.preset), presetSel,
      h('label.nm-inline', { title: 'Applies to the next built-in preset. Sampler levels depend on the loaded audio.' },
        h('input', { type: 'checkbox', checked: matchLevel, onchange: e => { matchLevel = e.target.checked; } }), 'Match preset levels'),
      inst.presetTrim ? h('span.ui-hint', null, inst.presetTrim.toFixed(2) + ' dB before inserts') : null),
    def ? h('p.ui-hint', null, def.desc) : null,
    def ? paramGroup(def.params, inst.params || {}, (name, value) => run(() => act('instrument:knob', 'instrument.param', { track: t.id, param: name, value })), 'i' + t.id, t.id, 'inst/') : null,
    h('div.nm-row', null,
      h('button.ui-button', { 'data-size': 'sm', onclick: () => { const n = prompt('Save these settings as a preset named (lowercase letters, digits and -)'); if (n) run(async () => { const r = await act('instrument:save-preset', 'preset.save', { track: t.id, name: n }); await presets(inst.type, true); return r; }, `Saved preset ${n}`); } }, 'Save preset'),
      inst.preset && (S.p.userPresets || []).some(u => u.name === inst.preset) ? h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', onclick: () => run(async () => { const r = await act('instrument:delete-preset', 'preset.delete', { name: inst.preset }); await presets(inst.type, true); return r; }) }, 'Delete preset') : null));
  if (inst.type === 'sampler') sec.append(zonesPanel(t));
  return sec;
}

function zonesPanel(t) {
  const zones = t.instrument.zones || [];
  const assets = (S.p.assets || []).filter(a => a.kind !== 'blob');
  const assetSel = h('select.ui-select', { 'aria-label': 'Sample to add' }, assets.map(a => h('option', { value: a.id }, a.name)));
  const box = h('div.nm-zones', null,
    h('h4', null, 'Sample zones'),
    zones.length ? zones.map(z => zoneRow(t, z)) : h('p.ui-hint', null, 'No samples yet. Add one from the project, or drop a WAV here.'),
    h('div.nm-row', null, assets.length ? assetSel : null,
      assets.length ? h('button.ui-button', { 'data-size': 'sm', onclick: () => run(() => act('sampler:add-zone', 'zone.add', { track: t.id, asset: assetSel.value, root: 60 })) }, 'Add zone') : null,
      h('label.ui-button', { 'data-size': 'sm' }, 'WAV…', h('input.ui-visually-hidden', { type: 'file', accept: '.wav,audio/wav', onchange: e => e.target.files[0] && dropZone(t, e.target.files[0]) }))));
  box.addEventListener('dragover', e => { e.preventDefault(); box.dataset.drop = '1'; });
  box.addEventListener('dragleave', () => { delete box.dataset.drop; });
  box.addEventListener('drop', e => { e.preventDefault(); delete box.dataset.drop; const f = e.dataTransfer.files[0]; if (f) dropZone(t, f); });
  return box;
}
async function dropZone(t, f) {
  const r = await run(() => upload('sampler:drop-wav', 'wav', f, f.name.replace(/\.[^.]+$/, '')));
  if (r) await run(() => act('sampler:drop-wav', 'zone.add', { track: t.id, asset: r.result.asset.id, root: 60 }));
}
function zoneRow(t, z) {
  const a = (S.p.assets || []).find(x => x.id === z.asset);
  const edit = (k, v) => run(() => act('sampler:zone-edit', 'zone.set', { track: t.id, zone: z.id, [k]: v }));
  const n = (k, v, step = 'any', lbl = k) => h('label.nm-zf', null, lbl, h('input.ui-input', { type: k === 'root' || k === 'low' || k === 'high' ? 'text' : 'number', step, value: (k === 'root' || k === 'low' || k === 'high') ? noteName(v) : v, size: 4, onchange: e => edit(k, e.target.value) }));
  return h('div.nm-zone', null,
    h('strong', null, a ? a.name : z.asset),
    n('root', z.root, 1, 'root'), n('low', z.low, 1, 'low'), n('high', z.high, 1, 'high'),
    n('start', z.start, 0.001, 'start s'), n('end', z.end, 0.001, 'end s'),
    n('loopStart', z.loopStart, 0.001, 'loop from'), n('loopEnd', z.loopEnd, 0.001, 'loop to'), n('gain', z.gain, 0.5, 'gain dB'),
    h('details', null, h('summary', null, 'Layers and envelope'),
      n('velLow', z.velLow ?? 0, 0.01, 'velocity min'),
      n('velHigh', z.velHigh ?? 0, 0.01, 'velocity max (0 = full)'),
      n('randLow', z.randLow ?? 0, 0.01, 'random min'),
      n('randHigh', z.randHigh ?? 0, 0.01, 'random max (0 = full)'),
      n('seqLen', z.seqLen ?? 0, 1, 'cycle length'),
      n('seq', z.seq ?? 0, 1, 'cycle position'),
      n('choke', z.choke ?? 0, 1, 'choke group'),
      n('tune', z.tune ?? 0, 0.01, 'tune cents'),
      n('keyTrack', z.keyTrack ?? 100, 0.01, 'cents per key'),
      n('pan', z.pan ?? 0, 0.01, 'pan'),
      n('crossfade', z.crossfade ?? 0, 0.01, 'loop fade s'),
      n('attack', z.env?.attack ?? '', 0.01, 'attack s'),
      n('decay', z.env?.decay ?? '', 0.01, 'decay s'),
      n('sustain', z.env?.sustain ?? '', 0.01, 'sustain'),
      n('release', z.env?.release ?? '', 0.01, 'release s'),
      h('label', null, h('input', { type: 'checkbox', checked: !!z.oneShot, onchange: e => edit('oneShot', e.target.checked) }), 'One shot'),
      h('label', null, h('input', { type: 'checkbox', checked: z.trigger === 'release', onchange: e => edit('trigger', e.target.checked ? 'release' : 'attack') }), 'On release'),
      h('button.ui-button', { onclick: () => edit('resetEnv', true) }, 'Use instrument envelope')),
    h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', 'aria-label': 'Remove zone', onclick: () => run(() => act('sampler:zone-remove', 'zone.remove', { track: t.id, zone: z.id })) }, '×'));
}

function effectsPanel(t, focusFx) {
  const sec = h('section.nm-isec', { 'aria-label': 'Effects' }, h('h3', null, t.kind === 'master' ? 'Master effects' : 'Effects'));
  if (t.kind === 'audio') {
    const choice = h('select.ui-select', { 'aria-label': 'Vocal chain' },
      enumOf('vocal.chain', 'name').map(name => h('option', { value: name }, name)));
    sec.append(choice, h('button.ui-button', { onclick: () => run(() => act('vocal:chain', 'vocal.chain', { track: t.id, name: choice.value })) }, 'Append vocal chain'));
  }
  const list = t.inserts || [];
  list.forEach((fx, i) => {
    const def = S.catalog.effects.find(e => e.type === fx.type);
    const presetSel = h('select.ui-select', { 'aria-label': 'Effect preset', onchange: e => { if (e.target.value) run(() => act('fx:preset', 'fx.param', { effect: fx.id, preset: e.target.value })); } }, h('option', { value: '' }, 'Preset…'));
    const d = h('details.nm-fx', { open: focusFx ? fx.id === focusFx : list.length <= 2, dataset: { id: fx.id, bypass: String(fx.bypass) } },
      h('summary', null,
        h('span.nm-fxname', null, `${i + 1}. ${def ? def.label : fx.type}`),
        h('button.nm-tb', { 'aria-pressed': String(!fx.bypass), title: fx.bypass ? 'Bypassed' : 'On', 'aria-label': `${fx.type} on/off`, onclick: e => { e.preventDefault(); run(() => act('fx:bypass', 'fx.set', { effect: fx.id, bypass: !fx.bypass })); } }, '⏻')),
      h('div.nm-row', null,
        h('label.nm-inline', null, 'Dry/wet ', h('input.ui-range', { type: 'range', min: 0, max: 1, step: 0.01, value: fx.mix, 'aria-label': 'Dry/wet', onchange: e => run(() => act('fx:mix', 'fx.set', { effect: fx.id, mix: parseFloat(e.target.value) })) })),
        searchPresets(fx.type, presetSel), presetSel),
      responsePlot(fx),
      def ? paramGroup(def.params, fx.params || {}, (name, value) => run(() => act('fx:knob', 'fx.param', { effect: fx.id, param: name, value })), 'f' + fx.id, t.id, 'fx/' + fx.id + '/') : null,
      h('div.nm-row', null,
        h('button.ui-button', { 'data-size': 'sm', disabled: i === 0, 'aria-label': 'Move effect earlier', onclick: () => run(() => act('fx:drag-reorder', 'fx.move', { effect: fx.id, index: i - 1 })) }, '↑'),
        h('button.ui-button', { 'data-size': 'sm', disabled: i === list.length - 1, 'aria-label': 'Move effect later', onclick: () => run(() => act('fx:drag-reorder', 'fx.move', { effect: fx.id, index: i + 1 })) }, '↓'),
        h('button.ui-button', { 'data-size': 'sm', title: 'Render a loudness-matched A/B of this effect on and off', onclick: () => ab(fx) }, 'A/B'),
        h('button.ui-button', { 'data-size': 'sm', onclick: () => { const n = prompt('Save this effect as a preset named (lowercase letters, digits and -)'); if (n) run(async () => { const r = await act('fx:save-preset', 'preset.save', { effect: fx.id, name: n }); await presets(fx.type, true); return r; }); } }, 'Save preset'),
        h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', 'data-tone': 'danger', onclick: () => run(() => act('fx:remove', 'fx.remove', { effect: fx.id })) }, 'Remove')));
    for (const slot of def?.assets || []) {
      d.append(h('label.nm-inline', null, slot, h('select.ui-select', { 'aria-label': 'Effect asset ' + slot,
        onchange: e => run(() => act('fx:slot', 'fx.asset', { effect: fx.id, slot, asset: e.target.value || undefined })) },
      h('option', { value: '' }, 'Built in'), (S.p.assets || []).filter(a => slot === 'ir' ? a.kind !== 'blob' : a.kind === 'blob')
        .map(a => h('option', { value: a.id, selected: fx.assets?.[slot] === a.id }, a.name)))));
    }
    if (def?.sidechain) d.append(h('label.nm-inline', null, 'Key input', h('select.ui-select', { 'aria-label': 'Key input for ' + fx.type,
      onchange: e => run(() => act('fx:key-input', 'fx.sidechain', { effect: fx.id, source: e.target.value || undefined })) },
    h('option', { value: '' }, 'Internal'), S.p.tracks.filter(x => x.id !== t.id && x.kind !== 'master')
      .map(x => h('option', { value: x.id, selected: fx.sidechain === x.id }, x.name)))));
    sec.append(d);
  });
  sec.append(h('select.ui-select', { 'aria-label': 'Add effect', onchange: e => { const v = e.target.value; e.target.value = ''; if (v) run(() => act('fx:add', 'fx.add', { track: t.id, type: v })); } },
    h('option', { value: '' }, '+ Add effect…'), S.catalog.effects.map(e => h('option', { value: e.type }, `${e.label}: ${e.desc}`))));
  return sec;
}

let abFiles = null;
async function ab(fx) {
  await unlockAudio();
  const r = await run(() => act('fx:ab', 'render.ab', { fx: fx.id, start: S.p.loop.enabled ? S.p.loop.start : S.cursor, end: S.p.loop.enabled ? S.p.loop.end : S.cursor + barBeats() * 4 }));
  if (!r) return;
  abFiles = r.result;
  const res = r.result;
  toast(`A/B ready: A is ${fx.type} on, B is bypassed and gain-matched by ${res.b.gainDb} dB. Playing A, then B.`, 'info', 7000);
  await audio.playFile({ file: res.a.path, startSec: 0 });
  setTimeout(() => audio.playFile({ file: res.b.path, startSec: 0 }), res.durationSec * 1000 + 400);
}

function automationPanel(t) {
  const params = autoParams(t);
  const lanes = (t.automation || []).filter(l => l.points.length);
  const at = h('input.ui-input', { value: fmtPos(S.cursor), size: 7, 'aria-label': 'Automation point position (bar:beat)' });
  const val = h('input.ui-input', { type: 'number', step: 'any', 'aria-label': 'Automation point value' });
  const curve = h('select.ui-select', { 'aria-label': 'Automation curve' }, enumOf('automation.add-point', 'curve').map(value => h('option', { value }, value)));
  const sel = h('select.ui-select', { 'aria-label': 'Parameter to automate' }, params.map(([v, l]) => h('option', { value: v, selected: v === S.autoLane[t.id] }, l)));
  return h('section.nm-isec', { 'aria-label': 'Automation' },
    h('h3', null, 'Automation'),
    lanes.length ? h('ul.nm-lanes', null, lanes.map(l => h('li', null,
      h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', onclick: () => { S.autoLane[t.id] = l.param; setView('arrange'); } }, `${(params.find(p => p[0] === l.param) || [0, l.param])[1]} · ${l.points.length} points`),
      h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', 'aria-label': 'Clear lane', onclick: () => run(() => act('automation:clear', 'automation.clear', { track: t.id, param: l.param })) }, '×')))) : h('p.ui-hint', null, 'No automation yet.'),
    h('div.nm-row', null, sel, h('button.ui-button', { 'data-size': 'sm', onclick: () => { S.autoLane[t.id] = sel.value; setView('arrange'); } }, 'Draw lane')),
    h('div.nm-row', null,
      h('label.nm-inline', null, 'Point at ', at),
      h('label.nm-inline', null, 'value ', val), curve,
      h('button.ui-button', { 'data-size': 'sm', onclick: () => run(() => act('automation:point-form', 'automation.add-point', { track: t.id, param: sel.value, beat: at.value, value: num(val), curve: curve.value === 'linear' ? undefined : curve.value })) }, 'Add point')));
}

// ---------- clip ----------
function hitPanel(c) {
  const input = value => h('input.ui-input', { type: 'number', step: 1, value });
  const from = input(c.hitMove?.fromMs ?? '');
  const to = input(c.hitMove?.toMs ?? '');
  const shift = input(c.hitMove?.shiftMs ?? '');
  return h('details', { open: !!c.hitMove },
    h('summary', null, 'Move isolated hit'),
    h('p.ui-hint', null, 'Use original clip times. Leave 2 ms of quiet at both cuts and room for the move. Negative shifts play earlier.'),
    field('Hit start (ms)', from), field('Hit end (ms)', to), field('Shift (ms)', shift),
    h('button.ui-button', { onclick: () => {
      if ([from, to, shift].some(el => !el.value || !el.validity.valid) || !num(shift)) {
        toast('Enter start, end and a nonzero shift in whole milliseconds');
        return;
      }
      run(() => act('clip:move-hit', 'clip.move-hit', { clip: c.id, fromMs: num(from), toMs: num(to), shiftMs: num(shift) }));
    } }, 'Move hit'),
    c.hitMove ? h('button.ui-button', { onclick: () => run(() => act('clip:clear-hit', 'clip.move-hit', { clip: c.id, shiftMs: 0 })) }, 'Clear move') : null);
}

function clipPanel(c, t) {
  const clipSet = (ui, k, v) => run(() => act(ui, 'clip.set', { clip: c.id, [k]: v }));
  const bb = barBeats();
  const takes = c.takeGroup ? t.clips.filter(x => x.takeGroup === c.takeGroup) : [];
  return h('div.nm-insp',
    null,
    h('h2', null, c.name || (c.kind === 'midi' ? 'MIDI clip' : 'Audio clip')),
    h('p.ui-muted', null, `${t.name} · starts ${fmtPos(c.start)} · ${r3(c.length / bb)} bars`),
    c.kind === 'audio' ? hitPanel(c) : null,
    c.kind === "audio" ? vocalPanel(c) : null,
    field('Name', h('input.ui-input', { value: c.name || '', onchange: e => clipSet('clip:rename', 'name', e.target.value) })),
    h('div.nm-grid2', null,
      field('Start beat', h('input.ui-input', { type: 'number', min: 0, step: 'any', value: c.start, onchange: e => run(() => act('clip:align', 'clip.move', { ids: c.id, start: num(e.target) })) })),
      c.kind === 'audio' ? field('Slip to source (s)', h('input.ui-input', { type: 'number', min: 0, step: 'any', value: c.offset || 0, onchange: e => clipSet('clip:slip', 'offset', num(e.target)) })) : null,
      field('Length (beats)', h('input.ui-input', { type: 'number', step: 0.25, min: 0.25, value: r3(c.length), onchange: e => clipSet('clip:length-drag', 'length', num(e.target)) })),
      field('Loop every (beats)', h('input.ui-input', { type: 'number', step: 0.25, min: 0, value: r3(c.loopLength || 0), onchange: e => clipSet('clip:loop', 'loopLength', num(e.target) || 0) }), '0 = play once'),
      c.kind === 'midi' ? field('Transpose', h('input.ui-input', { type: 'number', step: 1, value: c.transpose, onchange: e => clipSet('clip:transpose', 'transpose', parseInt(e.target.value, 10) || 0) })) : null,
      c.kind === 'midi' ? field('Swing', h('input.ui-input', { type: 'number', step: 0.05, min: -1, max: 0.75, value: c.swing, onchange: e => clipSet('clip:swing', 'swing', num(e.target)) }), '−1 = song swing') : null,
      c.kind === 'audio' ? field('Trim start (beat)', h('input.ui-input', { type: 'number', min: 0, step: 'any', value: c.start, onchange: e => { if (e.target.value !== '' && e.target.validity.valid) run(() => act('clip:trim-start', 'clip.trim', { clip: c.id, start: num(e.target) })); } })) : null,
      c.kind === 'audio' ? field('Trim end (beat)', h('input.ui-input', { type: 'number', min: 0, step: 'any', value: Math.round((c.start + c.length) * 1e6) / 1e6, onchange: e => { if (e.target.value !== '' && e.target.validity.valid) run(() => act('clip:trim-end', 'clip.trim', { clip: c.id, end: num(e.target) })); } })) : null,
      c.kind === 'audio' ? field('Gain dB', h('input.ui-input', { type: 'number', step: 0.5, value: c.gain, onchange: e => clipSet('clip:gain', 'gain', num(e.target) || 0) })) : null,
      c.kind === 'audio' ? field('Varispeed (semitones)', h('input.ui-input', { type: 'number', step: 1, value: c.pitch, onchange: e => clipSet('clip:pitch', 'pitch', num(e.target) || 0) }), 'varispeed') : null,
      c.kind === 'audio' ? field('Duration ratio', h('input.ui-input', { type: 'number', step: 'any', min: 0.1, max: 10, value: c.stretch || 1, onchange: e => clipSet('clip:stretch', 'stretch', num(e.target)) })) : null,
      c.kind === 'audio' ? field('Pitch only (semitones)', h('input.ui-input', { type: 'number', step: 'any', min: -36, max: 36, value: c.semitones || 0, onchange: e => clipSet('clip:semitones', 'semitones', num(e.target)) })) : null,
      c.kind === 'audio' ? field('Formant (semitones)', h('input.ui-input', { type: 'number', step: 'any', min: -24, max: 24, value: c.formant || 0, onchange: e => clipSet('clip:formant', 'formant', num(e.target)) })) : null,
      c.kind === 'audio' ? field('Stretch mode', h('select.ui-select', { onchange: e => clipSet('clip:stretch-mode', 'stretchMode', e.target.value) },
        ['auto', 'vocal', 'drums', 'music'].map(mode => h('option', { value: mode, selected: (c.stretchMode || 'auto') === mode }, mode)))) : null,
      c.kind === 'audio' ? field('Warp markers', h('input.ui-input', {
        value: (c.warps || []).map(w => w.src + '=' + w.at).join(', '), placeholder: '0.5=1.25',
        onchange: e => {
          const text = e.target.value.trim();
          const markers = text ? text.split(',').map(pair => {
            const [src, at, extra] = pair.split('=');
            return { src: Number(src), at: extra == null ? Number(at) : NaN };
          }) : [];
          if (markers.some(m => !(m.src > 0 && m.at > 0 && Number.isFinite(m.src + m.at)))) return toast('Enter source seconds = clip beat, separated by commas.', 'warn');
          run(() => act('clip:warp', 'warp.set', { clip: c.id, markers }));
        },
      }), 'Seconds into source = beat from clip start. Clear to reset.') : null,
      c.kind === 'audio' ? field('Tune mode', h('select.ui-select', { onchange: e => clipSet('clip:pitch-mode', 'pitchMode', e.target.value) },
        h('option', { value: 'note', selected: !['scale', 'markers'].includes(c.pitchMode) }, 'Single note'),
        h('option', { value: 'scale', selected: c.pitchMode === 'scale' }, 'Scale'),
        h('option', { value: 'markers', selected: c.pitchMode === 'markers' }, 'Marked notes only'))) : null,
      c.kind === 'audio' && c.pitchMode === 'scale' ? field('Clip scale', h('select.ui-select', {
        onchange: e => clipSet('clip:pitch-scale', 'pitchScale', e.target.value),
      }, ...enumOf('clip.set', 'pitchScale').map(value => h('option', {
        value, selected: value === (c.pitchScale || 'project'),
      }, value === 'project' ? 'Project scale' : value))), 'Uses the project key root') : null,
      c.kind === 'audio' && c.pitchMode === 'markers' ? field('Pitch markers', h('input.ui-input', {
        value: (c.pitchMarkers || []).map(m => m.at + '=' + m.target).join(', '),
        placeholder: '0.5=69, 2.2=73',
        onchange: e => {
          if (!e.target.reportValidity()) return;
          const text = e.target.value.trim();
          const markers = text ? text.split(',').map(pair => {
            const [at, target] = pair.split('=');
            return { at: Number(at), target: Number(target) };
          }) : [];
          clipSet('clip:pitch-markers', 'pitchMarkers', markers);
        },
        pattern: String.raw`\s*([0-9]+([.][0-9]+)?\s*=\s*[0-9]+\s*(,\s*[0-9]+([.][0-9]+)?\s*=\s*[0-9]+\s*)*)?`,
      }), 'Seconds from clip start = MIDI. Use one point inside each note, in time order.') : null,
      c.kind === 'audio' ? field('Tune target (MIDI)', h('input.ui-input', { type: 'number', min: 36, max: 84, step: 1, placeholder: '69 = A4', value: c.pitchTarget || '', disabled: ['scale', 'markers'].includes(c.pitchMode), onchange: e => { if (e.target.value !== '' && e.target.validity.valid) clipSet('clip:pitch-target', 'pitchTarget', num(e.target)); } })) : null,
      c.kind === 'audio' ? field('Tune strength', h('input.ui-input', { type: 'number', min: 0, max: 1, step: 0.05, value: c.pitchAmount || 0, disabled: !c.pitchTarget && !['scale', 'markers'].includes(c.pitchMode), onchange: e => { if (e.target.value !== '' && e.target.validity.valid) clipSet('clip:pitch-amount', 'pitchAmount', num(e.target)); } }), '0 = off; sustained solo notes within one semitone') : null,
      c.kind === 'audio' ? field('Tune from (s)', h('input.ui-input', { type: 'number', min: 0, step: 'any', value: c.tuneStart || 0, onchange: e => { if (e.target.value !== '' && e.target.validity.valid) clipSet('clip:tune-start', 'tuneStart', num(e.target)); } }), 'Relative to clip start') : null,
      c.kind === 'audio' ? field('Tune to (s)', h('input.ui-input', { type: 'number', min: 0, step: 'any', value: c.tuneEnd || 0, onchange: e => { if (e.target.value !== '' && e.target.validity.valid) clipSet('clip:tune-end', 'tuneEnd', num(e.target)); } }), '0 = clip end') : null,
      c.kind === 'audio' ? field('Fade in s', h('input.ui-input', { type: 'number', step: 0.01, min: 0, value: c.fadeIn, onchange: e => clipSet('clip:fade-handles', 'fadeIn', num(e.target) || 0) })) : null,
      c.kind === 'audio' ? field('Fade out s', h('input.ui-input', { type: 'number', step: 0.01, min: 0, value: c.fadeOut, onchange: e => clipSet('clip:fade-handles', 'fadeOut', num(e.target) || 0) })) : null,
    ),
    c.kind === 'audio' ? clipLevels(c, clipSet) : null,
    h('div.nm-row', null,
      h('label.nm-inline', null, h('input', { type: 'checkbox', checked: c.muted, onchange: e => clipSet('clip:mute', 'muted', e.target.checked) }), ' Muted'),
      c.kind === 'audio' ? h('label.nm-inline', null, h('input', { type: 'checkbox', checked: c.reverse, onchange: e => clipSet('clip:reverse', 'reverse', e.target.checked) }), ' Reverse') : null,
      h('input.nm-color', { type: 'color', value: c.color || t.color || '#888888', 'aria-label': 'Clip colour', onchange: e => clipSet('clip:color', 'color', e.target.value) })),
    c.kind === 'midi' ? h('button.ui-button', { 'data-variant': 'primary', onclick: () => { S.editClip = c.id; setView('editor'); } }, 'Edit notes') : null,
    c.source ? h('p.ui-hint', null, `Transcribed from ${(S.p.assets.find(a => a.id === c.source.asset) || {}).name || c.source.asset} (${c.source.method}).`) : null,
    takes.length > 1 ? h('section.nm-isec', null, h('h3', null, 'Takes'),
      c.kind === 'audio' ? field('Comp sections', h('input.ui-input', {
        placeholder: 'c1 1-2, c3 3-4',
        value: (c.comp || []).map(p => p.clip + ' ' + p.from + '-' + p.to).join(', '),
        onchange: e => {
          const text = e.target.value.trim();
          const parts = text ? text.split(',').map(section => {
            const m = section.trim().match(/^(\S+)\s+([0-9.]+)\s*-\s*([0-9.]+)$/);
            return m && { clip: m[1], from: Number(m[2]), to: Number(m[3]) };
          }) : [];
          if (parts.some(p => !p || !Number.isFinite(p.from + p.to))) return toast('Enter a take ID and song beat range, e.g. c1 1-2.', 'warn');
          run(() => act('clip:comp', 'clip.comp', { clip: c.id, parts }));
        },
      }), 'Take ID and song beats. Clear to reset.') : null,
      takes.map(x => h('div.nm-row', null, h('span', null, `${x.id} · ${x.name}${x.muted ? '' : ' (playing)'}`),
        x.muted ? h('button.ui-button', { 'data-size': 'sm', onclick: () => run(() => act('timeline:take-select', 'take.select', { clip: x.id })) }, 'Use this take') : null))) : null,
    c.kind === 'audio' ? h('p.ui-hint', null, `Source file is never modified. ${c.latencyMs ? `Latency compensation ${c.latencyMs} ms.` : ''}`) : null,
  );
}

function sectionPanel(sec) {
  const bb = barBeats();
  const secSet = (k, v) => run(() => act('arrange:edit-section', 'section.set', { section: sec.id, [k]: v }));
  const to = h('input.ui-input', { type: 'number', step: 1, min: 1, value: (sec.start + sec.length) / bb + 1, 'aria-label': 'Copy to bar' });
  return h('div.nm-insp', null,
    h('h2', null, 'Section ' + sec.name),
    field('Name', h('input.ui-input', { value: sec.name, onchange: e => secSet('name', e.target.value) })),
    h('div.nm-grid2', null,
      field('Start bar', h('input.ui-input', { type: 'number', step: 1, min: 1, value: sec.start / bb + 1, onchange: e => secSet('start', (num(e.target) - 1) * bb) })),
      field('Length (bars)', h('input.ui-input', { type: 'number', step: 1, min: 1, value: sec.length / bb, onchange: e => secSet('length', num(e.target) * bb) }))),
    h('input.nm-color', { type: 'color', value: sec.color || '#7a3a8c', 'aria-label': 'Section colour', onchange: e => secSet('color', e.target.value) }),
    h('section.nm-isec', null, h('h3', null, 'Duplicate'),
      h('p.ui-hint', null, 'Copies every clip inside the section. With “insert”, later material moves right to make room.'),
      h('div.nm-row', null, h('label.nm-inline', null, 'to bar ', to),
        h('button.ui-button', { onclick: () => run(() => act('arrange:duplicate-section', 'section.duplicate', { section: sec.id, to: (num(to) - 1) * bb })) }, 'Copy'),
        h('button.ui-button', { onclick: () => run(() => act('arrange:duplicate-section', 'section.duplicate', { section: sec.id, to: (num(to) - 1) * bb, insert: true })) }, 'Insert copy'))),
    h('button.ui-button', { 'data-variant': 'quiet', 'data-tone': 'danger', onclick: () => { select(null, null); run(() => act('arrange:remove-section', 'section.remove', { section: sec.id })); } }, 'Remove section (clips stay)'));
}

function markerPanel(m) {
  const bb = barBeats();
  return h('div.nm-insp', null,
    h('h2', null, 'Marker'),
    field('Name', h('input.ui-input', { value: m.name, onchange: e => run(() => act('timeline:edit-marker', 'marker.set', { marker: m.id, name: e.target.value })) })),
    field('Position (bar:beat)', h('input.ui-input', { value: fmtPos(m.beat), onchange: e => run(() => act('timeline:edit-marker', 'marker.set', { marker: m.id, beat: e.target.value })) })),
    h('button.ui-button', { 'data-variant': 'quiet', 'data-tone': 'danger', onclick: () => { select(null, null); run(() => act('timeline:remove-marker', 'marker.remove', { marker: m.id })); } }, 'Remove marker'));
}

// ---------- song ----------
function songPanel() {
  const p = S.p;
  const tp = (p.tempoPoints || []).slice().sort((a, b) => a.beat - b.beat);
  const at = h('input.ui-input', { value: fmtPos(S.cursor), size: 7, 'aria-label': 'Tempo change position' });
  const bpm = h('input.ui-input', { type: 'number', value: p.tempo, step: 0.1, 'aria-label': 'New tempo' });
  const hist = h('ol.nm-hist', { reversed: true });
  query('edit:history', 'history.list').then(r => {
    for (const x of (r.result.undo || []).slice(0, 12)) hist.append(h('li', null, x));
  }).catch(() => {});
  return h('div.nm-insp', null,
    h('h2', null, 'Song'),
    h('p.ui-hint', null, 'Select a track, clip, section or marker to edit it here.'),
    h('section.nm-isec', null, h('h3', null, 'Tempo changes'),
      tp.length ? h('ul.nm-lanes', null, tp.map(x => h('li', null, `${fmtPos(x.beat)} → ${x.bpm} BPM `,
        h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', 'aria-label': 'Remove tempo change', onclick: () => run(() => act('timeline:tempo-point-remove', 'tempo.remove-point', { id: x.id })) }, '×')))) : h('p.ui-hint', null, `Constant ${p.tempo} BPM.`),
      h('div.nm-row', null, at, bpm, h('button.ui-button', { 'data-size': 'sm', onclick: () => run(() => act('timeline:tempo-point', 'tempo.set-point', { beat: at.value, bpm: num(bpm) })) }, 'Add'))),
    h('section.nm-isec', null, h('h3', null, 'Metronome and recording'),
      h('div.nm-grid2', null,
        field('Click level', h('input.ui-range', { type: 'range', min: 0, max: 1, step: 0.05, value: p.metronome.level, onchange: e => run(() => act('transport:metronome', 'metronome.set', { level: parseFloat(e.target.value) })) })),
        field('Latency offset ms', h('input.ui-input', { type: 'number', step: 0.1, value: p.recordOffsetMs, onchange: e => run(() => act('settings:latency', 'project.set', { recordOffsetMs: num(e.target) || 0 })) })))),
    h('section.nm-isec', null, h('h3', null, 'Recent changes'), hist,
      h('p.ui-hint', null, 'Every change is undoable from here, the CLI (`noisemachine undo`) or another window.')),
  );
}
// The pitch curve and note positions use source seconds. Keep one note
// selected across renders without putting selection into project history.
const selectedNotes = new Map();
const openVocals = new Set();
function vocalPanel(c) {
  const notes = c.pitchEdits || [];
  const n = notes.find(v => v.id === selectedNotes.get(c.id)) || notes[0];
  const button = (title, fn) => h('button.ui-button', { 'data-size': 'sm', onclick: fn }, title);
  const args = { clip: c.id, note: n?.id };
  const edit = (k, value) => run(() => act('vocal:edit', 'vocal.edit', { ...args, [k]: value }));
  const curve = h('canvas', { width: 280, height: 80, hidden: true, 'aria-label': 'Source pitch over time' });
  async function draw() {
    const { result } = await query('vocal:curve', 'vocal.curve', { clip: c.id });
    const g = curve.getContext('2d');
    curve.hidden = false;
    g.clearRect(0, 0, 280, 80);
    g.fillStyle = getComputedStyle(curve).color;
    result.midi.forEach((v, i) => { if (v) g.fillRect(i * 279 / result.midi.length, 78 - v * 0.6, 1, 2); });
  }
  const guides = S.p.tracks.flatMap(t => t.clips.filter(x => x.id !== c.id && x.pitchEdits?.length).map(x => ({ id: x.id, label: t.name + ' · ' + x.id })));
  const guide = h('select.ui-select', { 'aria-label': 'Align to vocal' }, guides.map(g => h('option', { value: g.id }, g.label)));
  const at = h('input.ui-input', { type: 'number', step: 'any', value: n ? r3((n.start + n.end) / 2) : 0 });
  return h('details.nm-isec', { open: openVocals.has(c.id), ontoggle: e => {
    if (e.target.open) openVocals.add(c.id); else openVocals.delete(c.id);
  } }, h('summary', null, 'Vocal notes'),
  h('p.ui-hint', null, 'Detect replaces note edits. Times are seconds into the source file.'),
  button('Add double', () => run(() => act('vocal:double', 'vocal.double', { clip: c.id }))),
  button('Detect notes', () => run(() => act('vocal:detect', 'vocal.detect', { clip: c.id }))),
  button('Show source pitch', () => draw().catch(e => toast(e.message, 'warn'))), curve,
  n ? h('div', null,
    field('Detected note', h('select.ui-select', { onchange: e => { selectedNotes.set(c.id, e.target.value); e.target.closest('details').replaceWith(vocalPanel(c)); } },
      notes.map(v => h('option', { value: v.id, selected: v.id === n.id }, `${r3(v.start)} s · ${v.pitch.toFixed(2)} MIDI`)))),
    button('Add harmony', () => run(() => act('vocal:harmony', 'vocal.harmony', { clip: c.id, steps: 2 }))),
    guides.length ? h('div', null, guide, button('Align onsets', () => run(() => act('vocal:align', 'vocal.align', { clip: c.id, guide: guide.value })))) : null,
    button('Snap all to key', () => run(() => act('vocal:snap', 'vocal.snap', { clip: c.id }))),
    h('div.nm-grid2', null, [['Target MIDI','target',0,127], ['Gain dB','gain',-70,24], ['Drift removal','drift',0,1], ['Vibrato ×','vibrato',0,4], ['Formant shift','formant',-24,24], ['Glide (s)','glide',0,5], ['Shift (s)','shift',-60,60]].map(([label,k,min,max]) =>
      field(label, h('input.ui-input', { type: 'number', step: 'any', min, max, value: r3(n[k] || 0), onchange: e => edit(k, num(e.target)) })))),
    button(n.mute ? 'Unmute note' : 'Mute note', () => edit('mute', !n.mute)),
    field('Split at (s)', at),
    button('Split note', () => run(() => act('vocal:split', 'vocal.split', { ...args, at: num(at) }))),
    button('Merge next', () => run(() => act('vocal:merge', 'vocal.merge', args))),
    button('Clear vocal edits', () => run(() => act('vocal:reset', 'vocal.reset', { clip: c.id })))) : null);
}

function clipLevels(c, clipSet) {
  const menu = (label, key, change) => field(label, h('select.ui-select', { 'aria-label': label, onchange: e => change(e.target.value) },
    enumOf('clip.set', key).map(value => h('option', { value, selected: c[key] === value }, value))));
  const mode = h('select.ui-select', { 'aria-label': 'Measure clip by', onchange: () => { target.value = { peak: -1, rms: -18, lufs: -16 }[mode.value]; } },
    ['peak', 'rms', 'lufs'].map(value => h('option', { value }, value)));
  const target = h('input.ui-input', { type: 'number', min: -60, max: 0, value: -1, step: .1, 'aria-label': 'Clip target level' });
  const envelope = h('textarea.ui-input', { rows: 3, 'aria-label': 'Gain points', placeholder: '0 0\n1 -6', value: (c.gainPoints || []).map(p => p.at + ' ' + p.db).join('\n') });
  function savePoints() {
    const points = [];
    for (const line of envelope.value.split('\n')) {
      if (!line.trim()) continue;
      const values = line.trim().split(/\s+/).map(Number);
      if (values.length !== 2 || !values.every(Number.isFinite)) return toast('Enter seconds and dB on each line.', 'warn');
      points.push({ at: values[0], db: values[1] });
    }
    clipSet('clip:envelope', 'gainPoints', points);
  }
  return h('details#clip-levels', null, h('summary', null, 'Levels, channels and crossfade'),
    h('details', null, h('summary', null, 'Repair audio'),
      h('p.ui-hint', null, 'Analyze the whole source. Declip changes this clip. Noise and automatic repairs add inserts to the entire track.'),
      h('button.ui-button', { onclick: async () => { const r = await run(() => act('repair:run', 'repair.run', { clip: c.id })); if (r) toast('Peaks repaired: ' + r.result.repaired); } }, 'Declip source'),
      h('button.ui-button', { onclick: () => run(() => act('repair:learn', 'repair.learn', { clip: c.id })) }, 'Learn noise'),
      h('button.ui-button', { onclick: async () => { const r = await run(() => act('repair:auto', 'repair.auto', { clip: c.id })); if (r) toast('Repair inserts added: ' + (r.result.inserts || []).length); } }, 'Auto repair')),
    menu('Input channels', 'channelMode', value => clipSet('clip:channels', 'channelMode', value)),
    menu('Fade in curve', 'fadeInShape', value => clipSet('clip:shape-in', 'fadeInShape', value)), menu('Fade out curve', 'fadeOutShape', value => clipSet('clip:shape-out', 'fadeOutShape', value)),
    h('label.nm-inline', null, h('input', { type: 'checkbox', checked: c.invertPhase, onchange: e => clipSet('clip:invert', 'invertPhase', e.target.checked) }), 'Invert polarity'),
    h('label.nm-inline', null, h('input', { type: 'checkbox', checked: c.removeDc, onchange: e => clipSet('clip:dc', 'removeDc', e.target.checked) }), 'Remove DC'),
    h('button.ui-button', { onclick: () => run(() => act('clip:crossfade', 'clip.crossfade', { clip: c.id, shape: c.fadeOutShape || 'equal-power' })) }, 'Crossfade next overlap'),
    field('Gain points · seconds and dB per line', envelope),
    h('button.ui-button', { onclick: savePoints }, 'Set gain points'),
    field('Measure by', mode), field('Target', target),
    h('button.ui-button', { onclick: () => run(() => act('clip:normalize', 'clip.normalize', { clip: c.id, mode: mode.value, target: Number(target.value) })) }, 'Normalize clip'));
}

function generator(t) {
  const number = (label, value) => h('input.ui-input', { type: 'number', step: 'any', 'aria-label': label, value });
  const kind = h('select.ui-select', { 'aria-label': 'Signal' }, enumOf('clip.generate', 'type').map(value => h('option', { value }, value)));
  const start = number('Signal start', 0), length = number('Signal length', 4), hz = number('Frequency', 440);
  const endHz = number('Sweep end', 1760), level = number('Peak level', -12);
  const digits = h('input.ui-input', { value: '123' });
  return h('details#generator', null, h('summary', null, 'Generate sound'),
    field('Signal', kind), field('Start beat', start), field('Beats', length), field('Peak dBFS', level),
    field('Frequency (Hz)', hz), field('Sweep end (Hz)', endHz), field('DTMF keys', digits),
    h('button.ui-button', { onclick: () => run(() => act('track:generate', 'clip.generate', {
      track: t.id, type: kind.value, start: num(start), length: num(length), hz: num(hz), endHz: num(endHz), level: num(level), digits: digits.value,
    })) }, 'Generate clip'));
}

function scoreControls(t) {
  async function preview() {
    const res = await run(() => act('score:view', 'score.view', { track: t.id }));
    if (!res) return;
    const s = res.result;
    const page = h('div.nm-card');
    const draw = (tag, attrs, text) => {
      const el = document.createElementNS('http://www.w3.org/2000/svg', tag);
      for (const [key, value] of Object.entries(attrs)) el.setAttribute(key, String(value));
      if (text) el.textContent = text;
      return el;
    };
    const barWidth = 270;
    const svg = draw('svg', { width: 860, height: 170 * Math.ceil(Math.min(s.Bars, 64) / 3), role: 'img', 'aria-label': t.name + ' treble staff' });
    const line = (x1, y1, x2, y2) => svg.append(draw('line', { x1, y1, x2, y2, stroke: 'currentColor' }));
    const label = (x, y, text) => svg.append(draw('text', { x, y, fill: 'currentColor', 'font-size': 13 }, text));
    for (let i = 0; i < Math.min(s.Bars, 64); i++) {
      const x = 25 + i % 3 * barWidth, y = 62 + Math.floor(i / 3) * 170;
      for (let j = 0; j < 5; j++) line(x, y + j * 10, x + barWidth, y + j * 10);
      line(x, y, x, y + 40);
      line(x + barWidth, y, x + barWidth, y + 40);
      label(x + 2, y - 42, String(i + 1));
    }
    for (const n of s.Notes) {
      const bar = Math.floor(n.Start / s.Bar);
      if (bar >= 64) break;
      const x = 42 + bar % 3 * barWidth + n.Start % s.Bar / s.Bar * (barWidth - 22);
      const base = 102 + Math.floor(bar / 3) * 170;
      const pitch = n.Pitch % 12;
      const step = (Math.floor(n.Pitch / 12) - 5) * 7 + [0,0,1,1,2,3,3,4,4,5,5,6][pitch] - 2;
      const y = base - step * 5;
      for (let i = -2; i >= step; i -= 2) line(x - 8, base - i * 5, x + 8, base - i * 5);
      for (let i = 10; i <= step; i += 2) line(x - 8, base - i * 5, x + 8, base - i * 5);
      if ([1,3,6,8,10].includes(pitch)) label(x - 15, y + 4, '♯');
      svg.append(draw('ellipse', { cx: x, cy: y, rx: 5, ry: 4, fill: 'currentColor' }));
      line(x + 5, y, x + 5, y - 22);
      if (n.Lyric) label(x, base + 54, n.Lyric);
    }
    page.append(svg);
    const dialog = h('dialog#score.ui-dialog', { 'aria-label': 'Score preview' },
      h('button.ui-button', { onclick: () => dialog.close() }, 'Close'),
      h('h2', null, s.Title + ' · ' + s.Num + '/' + s.Den),
      h('p.ui-hint', null, 'Treble staff · pitch and onset preview, first 64 bars. Export for exact durations and ties.'), page);
    dialog.onclose = () => dialog.remove();
    document.body.append(dialog);
    dialog.showModal();
  }
  const name = h('input.ui-input', { value: t.id, 'aria-label': 'Score file name' });
  return h('details#score-tools', null, h('summary', null, 'Score'),
    h('button.ui-button', { onclick: preview }, 'View score'), name,
    ['musicxml', 'ly'].map(format => h('button.ui-button', { onclick: () =>
      run(() => act('score:export', 'score.export', { track: t.id, name: name.value, format }), 'Wrote score to renders/') },
    format === 'ly' ? 'LilyPond' : 'MusicXML')));
}

// A static wet curve, computed from the same coefficients as the renderer.
function responsePlot(fx) {
  if (!['eq','filter','parameq','graphiceq','matcheq','tilteq','passiveeq','dyneq','compressor'].includes(fx.type)) return null;
  const comp = fx.type === 'compressor';
  const canvas = h('canvas', { width:290, height:114, 'aria-label':comp?'Compressor transfer':'EQ frequency response', style:{ maxWidth:'100%' } });
  const readout = h('output.ui-hint');
  const channel = h('select.ui-select', { 'aria-label':'EQ channel', onchange:draw },
    ['Mid','Side','Left','Right'].map(label=>h('option',null,label)));
  const point = h('input.ui-range', { 'aria-label':'Inspect curve', type:'range', min:0, max:comp?60:180, value:comp?48:102, oninput:draw });
  const box = h('div', null, h('p.ui-hint',null,comp?'Steady input → output, including makeup':'Static wet response · 20 Hz to 20 kHz'),
    canvas, h('div.nm-row', null, !comp && channel, point), readout);
  let result;
  function draw() {
    if (!result) return;
    const g = canvas.getContext('2d');
    const i = Number(point.value);
    const curve = result.db[comp?'Output':channel.value];
    const x = j => 1 + 288*j/(curve.length-1);
    const y = db => 112 - 110*(comp?(db+60)/90:(db+30)/60);
    g.clearRect(0,0,290,114);
    g.strokeStyle = getComputedStyle(box).color;
    g.globalAlpha = .4;
    g.beginPath();
    g.moveTo(1,y(comp?-60:0));g.lineTo(289,y(0));
    g.moveTo(x(i),0);g.lineTo(x(i),114);g.stroke();
    g.globalAlpha = 1;
    g.strokeStyle = getComputedStyle(box).getPropertyValue('--ui-accent');
    g.beginPath();
    curve.forEach((value,j)=>g.lineTo(x(j),y(value)));
    g.stroke();
    readout.value = Math.round(result.x[i])+' '+result.axis+' → '+curve[i].toFixed(2)+' dB'+(comp?'FS':'');
  }
  query('fx:response','fx.response',{effect:fx.id}).then(r=>{ result=r.result; draw(); }).catch(e=>{readout.value=e.message;});
  return box;
}
