// export.js: mixdown/stems/MIDI export and the project library.
import { commandsPanel } from './commands.js';
import { act, query, upload, fileURL, api } from './api.js';
import { S, h, clear, fmtPos, r3, bus } from './state.js';
import { run, toast, audio, unlockAudio, select } from './app.js';

let lastExport = null;
let renders = null;
let job = null;

bus.addEventListener('job', e => {
  if (e.detail.command === 'render.export') {
    job = e.detail.status === 'running' ? e.detail : null;
    const bar = document.getElementById('exp-progress');
    if (bar) { bar.value = e.detail.progress || 0; bar.hidden = !job; }
  }
});

async function loadRenders() {
  const r = await query('export:list', 'render.list');
  renders = r.result || [];
}

const dbs = v => v === null || v === undefined || !Number.isFinite(v) ? '−∞' : v.toFixed(2);

export function renderExport(pane) {
  clear(pane);
  const p = S.p;
  const formats = h('div.nm-row', { 'aria-label': 'Audio formats' });
  const preset = h('select.ui-select', { name: 'preset', 'aria-label': 'Apply export preset' },
    h('option', { value: '' }, 'Apply preset…'));
  Promise.all([query('export:formats', 'render.formats'), query('export:presets', 'render.presets')]).then(([r, presets]) => {
    for (const x of presets.result) preset.append(h('option', { value: x.name }, x.name));
    preset.onchange = () => {
      const x = presets.result.find(v => v.name === preset.value);
      if (!x) return;
      for (const box of formats.querySelectorAll('input')) box.checked = x.formats.split(',').includes(box.value);
      for (const key of ['rate', 'bits', 'lufs', 'ceiling']) f.elements[key].value = x[key] ?? (key === 'ceiling' ? -1 : '');
      preset.value = '';
    };
    for (const fmt of r.result) formats.append(h('label.nm-inline', { title: fmt.encoder },
      h('input', { type: 'checkbox', name: 'formats', value: fmt.name, checked: fmt.name === 'wav' }), fmt.label));
  }).catch(e => toast(e.message, 'warn'));
  const f = h('form.nm-card', { onsubmit: e => { e.preventDefault(); doExport(f); }, 'aria-labelledby': 'exp-h' },
    h('h2#exp-h', null, 'Export'), preset, formats,
    h('div.nm-row', null,
      h('label.nm-inline', null, 'Mix LUFS ', h('input.ui-input', { type: 'number', name: 'lufs', min: -48, max: -5, step: 'any', placeholder: 'Off' })),
      h('label.nm-inline', null, 'Ceiling dBTP ', h('input.ui-input', { type: 'number', name: 'ceiling', min: -12, max: 0, step: 'any', value: -1 })),
      h('label.nm-inline', null, 'Dither ', h('select.ui-select', { name: 'dither' }, ['tpdf', 'none', 'highpass', 'shaped', 'shaped-strong'].map(x => h('option', { value: x }, x))))),
    h('div.nm-grid2', null,
      h('label.nm-field', null, h('span.nm-field-label', null, 'Name (folder under renders/)'), h('input.ui-input', { name: 'name', value: (p.name || 'song').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'song', required: true, pattern: '[A-Za-z0-9._\\-]+' })),
      h('label.nm-field', null, h('span.nm-field-label', null, 'Sample rate'), h('select.ui-select', { name: 'rate' }, [44100, 48000, 88200, 96000].map(r => h('option', { value: r, selected: r === p.sampleRate }, r + ' Hz')))),
      h('label.nm-field', null, h('span.nm-field-label', null, 'Bit depth'), h('select.ui-select', { name: 'bits' }, [[16, '16-bit (dithered)'], [24, '24-bit (dithered)'], [32, '32-bit float']].map(([v, l]) => h('option', { value: v, selected: v === 24 }, l)))),
      h('label.nm-field', null, h('span.nm-field-label', null, 'Stems'), h('select.ui-select', { name: 'stems' }, [['none', 'Mix only'], ['processed', 'Processed stems'], ['dry', 'Dry stems'], ['both', 'Processed and dry']].map(([v, l]) => h('option', { value: v, selected: v === 'both' }, l)))),
      h('label.nm-field', null, h('span.nm-field-label', null, 'Range'), h('select.ui-select', { name: 'range' }, h('option', { value: 'song' }, 'Whole song'), p.loop.end > p.loop.start ? h('option', { value: 'loop' }, `Loop region ${fmtPos(p.loop.start)}–${fmtPos(p.loop.end)}`) : null,
        (p.sections || []).map(s => h('option', { value: 'section:' + s.id }, 'Section · ' + s.name)),
        (p.markers || []).map(m => h('option', { value: 'marker:' + m.id }, 'From marker · ' + m.name)))),
      h('label.nm-field', null, h('span.nm-field-label', null, 'Effect tails'), h('select.ui-select', { name: 'tail' }, [['auto', 'Until silent (auto)'], ['fixed', 'Fixed seconds'], ['none', 'Cut at the end']].map(([v, l]) => h('option', { value: v }, l))))),
    h('div.nm-row', null,
      h('label.nm-inline', null, h('input', { type: 'checkbox', name: 'midi', checked: true }), ' Also write whole-song MIDI'),
      h('label.nm-inline', null, h('input', { type: 'checkbox', name: 'overwrite' }), ' Replace an existing export with this name'),
      h('label.nm-inline', null, 'Tail seconds ', h('input.ui-input', { name: 'tailSeconds', type: 'number', min: 0, max: 60, step: 0.5, value: 4, size: 4 }))),
    h('details', null, h('summary', null, 'Trim, fades and checksums'),
      h('div.nm-grid2', null, [['trimDb', 'Trim below (dBFS)'], ['fadeIn', 'Fade in (s)'], ['fadeOut', 'Fade out (s)'], ['padStart', 'Leading silence (s)'], ['padEnd', 'Trailing silence (s)']].map(([name, label]) =>
        h('label.nm-field', null, label, h('input.ui-input', { name, type: 'number', step: 'any', min: name === 'trimDb' ? -120 : 0, max: name === 'trimDb' ? -1 : 60 })))),
      h('label.nm-inline', null, h('input', { type: 'checkbox', name: 'checksums' }), ' Write SHA256SUMS')),
    h('div.nm-row', null,
      h('button.ui-button', { 'data-variant': 'primary', type: 'submit' }, 'Render'),
      h('button.ui-button', { type: 'button', onclick: () => run(() => act('export:midi', 'midi.export', { name: f.elements.name.value + '.mid', overwrite: f.elements.overwrite.checked }), 'MIDI written') }, 'MIDI only'),
      h('progress#exp-progress.nm-progress', { max: 1, value: job ? job.progress : 0, hidden: !job })),
    h('p.ui-hint', null, 'Renders run in the Go engine, the same one the CLI uses: `noisemachine render export NAME --stems both`. Nothing is overwritten unless you tick the box.'));

  pane.append(h('div.nm-scroll.nm-export', null, f, mastering(p), tagEditor(p.tags || {}), timedLyrics(p), resultCard(), filesCard()));
  if (!renders) loadRenders().then(() => { if (S.view === 'export') renderExport(pane); });
}

async function doExport(f) {
  const el = f.elements;
  const args = { name: el.name.value, rate: parseInt(el.rate.value, 10), bits: parseInt(el.bits.value, 10), stems: el.stems.value, midi: el.midi.checked, overwrite: el.overwrite.checked, tail: el.tail.value };
  const [kind, id] = el.range.value.split(':');
  if (id) args[kind] = id;
  if (el.checksums.checked) args.checksums = true;
  for (const k of ['trimDb', 'fadeIn', 'fadeOut', 'padStart', 'padEnd']) if (el[k].value !== '') args[k] = Number(el[k].value);
  const formats = new FormData(f).getAll('formats');
  if (!formats.length) return toast('Choose at least one audio format.', 'warn');
  if (formats.join(',') !== 'wav') args.formats = formats.join(',');
  if (el.dither.value !== 'tpdf') args.dither = el.dither.value;
  if (el.lufs.value !== '') { args.lufs = Number(el.lufs.value); args.ceiling = Number(el.ceiling.value); }
  if (el.tail.value === 'fixed') args.tailSeconds = parseFloat(el.tailSeconds.value);
  if (el.range.value === 'loop') { args.start = S.p.loop.start; args.end = S.p.loop.end; }
  const t0 = performance.now();
  const r = await run(() => act('export:render', 'render.export', args));
  if (!r) return;
  lastExport = { ...r.result, wallMs: Math.round(performance.now() - t0) };
  S.lastExport = lastExport;
  await loadRenders();
  const pane = document.getElementById('v-export');
  if (pane && !pane.hidden) renderExport(pane);
  toast(`Exported ${lastExport.files.length} files to ${lastExport.folder} in ${(lastExport.renderSec).toFixed(2)} s.`, 'info', 6000);
}

function resultCard() {
  const x = lastExport;
  if (!x) return null;
  return h('section.nm-card', { 'aria-labelledby': 'res-h' },
    h('h2#res-h', null, `Rendered ${x.folder}`),
    h('p', null, `${x.durationSec.toFixed(2)} s at ${x.sampleRate} Hz, ${x.bits}-bit · music ${x.musicSec.toFixed(2)} s + tail ${x.tailSec.toFixed(2)} s · render ${x.renderSec.toFixed(2)} s.`),
    h('p', null, x.alignment.sameLength ? 'All stems are the same length as the mix.' : 'Warning: stem lengths differ from the mix.', ' ', x.alignment.note || ''),
    h('div.ui-table-wrap', null, h('table.ui-table.nm-files', null,
      h('thead', null, h('tr', null, ['File', 'Peak dBFS', 'True peak', 'LUFS', 'Clipped', ''].map(c => h('th', { scope: 'col' }, c)))),
      h('tbody', null, x.files.map(fl => h('tr', { dataset: { clip: String(fl.stats.clippedFrames > 0) } },
        h('td', null, fl.path.replace(x.folder + '/', '')),
        h('td.ui-num', null, dbs(fl.stats.peakDbfs)), h('td.ui-num', null, dbs(fl.stats.truePeakDbfs)), h('td.ui-num', null, dbs(fl.stats.lufsIntegrated)),
        h('td.ui-num', null, String(fl.stats.clippedFrames)),
        h('td', null, h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', onclick: () => playFile(fl.path) }, '▶'), h('a.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', href: fileURL(fl.path, true) }, '⤓'))))))),
    x.midi ? h('p', null, `MIDI: ${x.midi.notes} notes in `, h('a', { href: fileURL(x.midi.path, true) }, x.midi.path)) : null);
}

function filesCard() {
  if (!renders) return h('p.ui-muted', null, 'Loading renders…');
  const groups = {};
  for (const f of renders) { const k = f.split('/').slice(0, 2).join('/'); (groups[k] = groups[k] || []).push(f); }
  return h('section.nm-card', { 'aria-labelledby': 'files-h' },
    h('h2#files-h', null, 'Files in renders/'),
    renders.length ? Object.entries(groups).map(([g, fs]) => h('details.ui-disclosure', { open: Object.keys(groups).length < 3 }, h('summary', null, `${g} (${fs.length})`),
      h('ul.nm-filelist', null, fs.map(f => h('li', null, f.endsWith('.wav') ? h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', 'aria-label': 'Play ' + f, onclick: () => playFile(f) }, '▶') : null,
        h('a', { href: fileURL(f, true) }, f.replace(g + '/', '') || f)))))) : h('p.ui-muted', null, 'Nothing rendered yet.'));
}

async function playFile(path) {
  await unlockAudio();
  try { await audio.playFile({ file: path, startSec: 0 }); } catch (e) { toast(e.message, 'error'); }
}

// ---------- library ----------
let analysis = {};
const assetInfo = { rev: -1, byId: {} };
export function renderLibrary(pane) {
  clear(pane);
  const p = S.p;
  const used = new Set();
  for (const t of p.tracks) {
    if (t.frozen) used.add(t.frozen);
    for (const c of t.clips || []) { if (c.asset) used.add(c.asset); if (c.source) used.add(c.source.asset); }
    for (const z of (t.instrument && t.instrument.zones) || []) used.add(z.asset);
  }
  const key = p.revision;
  if (assetInfo.rev !== key) {
    assetInfo.rev = key;
    query('library:assets', 'asset.list').then(r => {
      assetInfo.byId = Object.fromEntries(r.result.map(x => [x.asset.id, x]));
      if (pane.isConnected) renderLibrary(pane);
    }).catch(() => {});
  }
  const audioAssets = (p.assets || []).filter(a => a.kind !== 'blob');
  pane.append(h('div.nm-scroll.nm-library', null,
    !p.tracks.length ? h('section.nm-card', { id: 'starters' },
      h('h2', null, 'Start with four bars'),
      h('p.ui-hint', null, 'Pick a starter and press Play. Undo removes the tracks and restores the tempo.'),
      h('div.nm-row', null, ['beat', 'vocal', 'band', 'lo-fi'].map(style =>
        h('button.ui-button', { onclick: () => run(() => act('library:template', 'project.template', { style })) }, style)))) : null,
    projectCopies(p),
    commandsPanel(),
    h('section.nm-card', { 'aria-labelledby': 'lib-h' },
      h('h2#lib-h', null, 'Audio in this project'),
      h('div.nm-row', null,
        h('label.ui-button', null, 'Import audio…', h('input.ui-visually-hidden', { type: 'file', accept: '.wav,.wave,.bwf,.rf64,.aif,.aiff,.aifc,.mp3,.mp2,.flac,.ogg,.oga,.opus,audio/wav', multiple: true, onchange: async e => { for (const f of e.target.files) await run(() => upload('capture:import-wav', 'wav', f, f.name.replace(/\.[^.]+$/, ''))); } })),
        h('label.ui-button', null, 'Import MIDI…', h('input.ui-visually-hidden', { type: 'file', accept: '.mid,.midi,audio/midi', onchange: e => e.target.files[0] && run(() => upload('library:import-midi', 'midi', e.target.files[0], e.target.files[0].name), 'MIDI imported') }))),
      audioAssets.length ? h('div.ui-table-wrap', null, h('table.ui-table', null,
        h('thead', null, h('tr', null, ['Name', 'Origin', 'Length', 'Format', 'Levels', ''].map(c => h('th', { scope: 'col' }, c)))),
        h('tbody', null, audioAssets.map(a => {
          const st = analysis[a.id];
          return h('tr', null,
            h('td', null, a.name, assetInfo.byId[a.id] && assetInfo.byId[a.id].missing ? h('span.ui-badge', { 'data-tone': 'danger' }, ' file missing') : null, h('div.ui-muted.ui-text-sm', null, a.license || '')),
            h('td', null, a.origin), h('td.ui-num', null, a.duration.toFixed(2) + ' s'), h('td', null, `${a.sampleRate} Hz · ${a.channels} ch`),
            h('td', null, st ? `peak ${dbs(st.peakDbfs)} · ${dbs(st.lufsIntegrated)} LUFS` : h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', onclick: async () => { const r = await run(() => query('library:analyze', 'asset.analyze', { asset: a.id })); if (r) { analysis[a.id] = r.result.stats; renderLibrary(pane); } } }, 'Analyze')),
            h('td', null,
              h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', 'aria-label': 'Play ' + a.name, onclick: () => playFile(a.file) }, '▶'),
              h('button.ui-button', { 'data-size': 'sm', onclick: () => {
                const count = prompt('Equal slices from C2', '16');
                if (count) run(() => act('library:slice', 'sampler.slice', { asset: a.id, count: Number(count) }));
              } }, 'Slice'),
              h('button.ui-button', { 'data-size': 'sm', title: 'Measure a sustained note in the first three seconds', onclick: async e => {
                const button = e.currentTarget;
                const r = await run(() => query('library:tuner', 'asset.tuner', { asset: a.id }));
                if (r) button.textContent = r.result.note + ' · ' + r.result.hz.toFixed(2) + ' Hz · ' + r.result.cents.toFixed(1) + ' cents';
              } }, 'Tune meter'),
              h('details', null, h('summary', null, 'Separate'),
                h('p.ui-hint', null, 'Add muted tracks at beat zero. Center extraction also affects centered instruments.'),
                h('button.ui-button', { onclick: () => run(() => act('library:split', 'stems.split', { asset: a.id }), 'Added four muted tracks') }, 'Split stems'),
                h('button.ui-button', { onclick: () => run(() => act('library:karaoke', 'stems.karaoke', { asset: a.id }), 'Added muted backing track') }, 'Karaoke')),
              h('details', null, h('summary', null, 'Musical analysis'),
                h('p.ui-hint', null, 'Estimate from the first two minutes. Beatbox works best on isolated hits.'),
                h('button.ui-button', { onclick: async e => {
                  const button = e.currentTarget;
                  const r = await run(() => query('library:music', 'asset.music', { asset: a.id }));
                  if (r) button.textContent = [r.result.bpm ? r.result.bpm + ' BPM' : 'No tempo', r.result.key, r.result.chord, r.result.hits.length + ' attacks'].filter(Boolean).join(' · ');
                } }, 'Estimate music'),
                h('button.ui-button', { onclick: () => run(() => act('library:beatbox', 'asset.beatbox', { asset: a.id }), 'Added drum notes') }, 'Beatbox to drums')),
              used.has(a.id) ? h('span.ui-muted', { title: 'Used by a clip, a transcription or a sampler zone' }, ' in use') :
                h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', title: 'Remove from the project list; the file stays on disk', onclick: () => run(() => act('library:remove', 'asset.remove', { asset: a.id })) }, 'Remove')));
        })))) : h('p.ui-muted', null, 'No audio yet. Record or import an audio file.'),
      h('p.ui-hint', null, 'Every file is kept as imported in assets/ and never modified. Removing an asset only takes it off this list.')),
    h('section.nm-card', null, h('h2', null, 'Project tuning'),
      h('p.ui-hint', null, p.tuning ? p.tuning.name + ' · ' + p.tuning.cents.length + ' steps' : 'Equal temperament · A4 440 Hz'),
      h('label.ui-button', null, 'Import Scala scale…', h('input.ui-visually-hidden', { type: 'file', accept: '.scl', onchange: e => {
        const file = e.target.files[0];
        if (file) run(async () => {
          if (file.size > 65536) throw new Error('Scale exceeds 64 KiB');
          return act('library:scale', 'tuning.set', { scl: await file.text() });
        });
      } })),
      h('button.ui-button', { onclick: () => run(() => act('library:equal', 'tuning.set', { reset: true })) }, 'Reset tuning')),
    h('section.nm-card', null, h('h2', null, 'Presets you saved'),
      h('label.ui-button', null, 'Import amp model…', h('input.ui-visually-hidden', { type: 'file', accept: '.nam', onchange: e => e.target.files[0] && run(() => upload('library:nam', 'nam', e.target.files[0], e.target.files[0].name), 'Stored model. Select it in an Amp model insert.') })),
      h('label.ui-button', null, 'Import sample bank…', h('input.ui-visually-hidden', { type: 'file', accept: '.zip,.h2drumkit,.sf2', onchange: e => e.target.files[0] && run(() => upload('library:bank', 'bank', e.target.files[0], e.target.files[0].name), 'Imported sampler regions') })),
      h('p.ui-hint', null, 'ZIP with one SFZ and samples, Hydrogen kit, or first SF2 instrument. Effects and modulation are omitted. Keep original licences.'),
      h('label.ui-button', null, 'Import FM bank…', h('input.ui-visually-hidden', { type: 'file', accept: '.syx', onchange: e => e.target.files[0] && run(() => upload('library:fm', 'fm', e.target.files[0], e.target.files[0].name), 'Imported FM presets') })),
      (p.userPresets || []).length ? h('ul.nm-filelist', null, p.userPresets.map(u => h('li', null, `${u.name} (${u.kind}) `,
        h('button.ui-button', { 'data-size': 'sm', 'data-variant': 'quiet', onclick: () => run(() => act('instrument:delete-preset', 'preset.delete', { name: u.name })) }, 'Delete')))) : h('p.ui-muted', null, 'Save one from any instrument or effect in the inspector.')),
  ));
}

function tagEditor(tags) {
  const fields = [['title', 'Title'], ['artist', 'Artist'], ['album', 'Album'], ['albumArtist', 'Album artist'], ['track', 'Track number'], ['disc', 'Disc number'], ['genre', 'Genre'], ['date', 'Date'], ['composer', 'Composer'], ['isrc', 'ISRC'], ['copyright', 'Copyright'], ['comment', 'Comment']];
  const form = h('form.nm-card', { onsubmit: async e => {
    e.preventDefault();
    const data = Object.fromEntries(new FormData(form));
    for (const k of ['track', 'disc']) data[k] = Number(data[k]);
    await run(() => act('tags:set', 'tags.set', data), 'Saved project tags');
  } },
  h('div.nm-grid2', null, fields.map(([name, label]) => h('label.nm-field', null,
    h('span.nm-field-label', null, label),
    h('input.ui-input', { name, value: tags[name] || '', type: ['track', 'disc'].includes(name) ? 'number' : 'text', min: 0, max: 99999 })))),
  h('div.nm-row', null,
    h('button.ui-button', { type: 'submit' }, 'Save tags'),
    h('button.ui-button', { type: 'button', onclick: () => run(() => act('tags:clear', 'tags.clear', {})) }, 'Clear tags'),
    h('button.ui-button', { type: 'button', onclick: async () => {
      try {
        const { result } = await query('tags:get', 'tags.get', {});
        for (const [k] of fields) form.elements[k].value = result[k] || '';
      } catch (e) { toast(e.message, 'warn'); }
    } }, 'Revert unsaved fields')),
  h('p.ui-hint', null, 'Save fields before attaching a PNG or JPEG cover (4 MiB maximum).'),
  h('label.ui-button', null, tags.cover ? 'Replace cover' : 'Attach cover',
    h('input.ui-visually-hidden', { type: 'file', accept: 'image/jpeg,image/png', onchange: e => {
      const file = e.target.files[0];
      if (file) run(() => upload('tags:cover', 'cover', file, file.name), 'Cover saved');
    } })),
  tags.cover ? h('button.ui-button', { type: 'button', onclick: () => run(() => act('tags:uncover', 'tags.cover', {})) }, 'Remove cover') : null);
  return h('details.nm-card', null, h('summary', null, 'Release tags'), form);
}

const reports = new Map();

export function renderMaster(pane) {
  clear(pane);
  pane.append(h('div.nm-scroll.nm-export', null, mastering(S.p, true),
    h('button.ui-button', { onclick: () => select('track', 'master') }, 'Inspect master inserts')));
}

function mastering(p, standalone = false) {
  const lastMaster = reports.get(standalone);
  const target = h('select.ui-select', { 'aria-label': 'Loudness target' },
    Object.entries({ streaming: -14, podcast: -16, club: -8, loud: -9, cd: -10 }).map(([value, level]) =>
      h('option', { value }, value + ' · ' + level + ' LUFS')));
  const style = h('select.ui-select', { 'aria-label': 'Master style' },
    ['warm', 'open', 'punch'].map(value => h('option', { value }, value)));
  const refs = (p.assets || []).filter(x => x.kind !== 'blob');
  const ref = h('select.ui-select', { 'aria-label': 'Reference audio' },
    refs.map(a => h('option', { value: a.id }, a.name || a.id)));
  const button = (label, fn) => h('button.ui-button', { type: 'button', onclick: async () => {
    const r = await run(fn);
    if (!r) return;
    reports.set(standalone, { report: r.result.after || r.result, revision: S.p.revision, label });
    if (standalone) renderMaster(document.getElementById('v-master'));
    else renderExport(document.getElementById('v-export'));
  } }, label);
  const result = lastMaster?.revision === p.revision ? lastMaster.report : null;
  const s = result?.stats;
  return h('section.nm-card', { 'aria-label': 'Mastering' },
    h('h2', null, 'Mastering'),
    h('p.ui-hint', null, 'Balance adjusts direct output faders. Style adds three inserts. Auto adds a limiter. Match adds EQ and a limiter. Undo reverses each step.'),
    h('div.nm-row', null, button('Meter history', () => act('master:meters', 'master.meters', {})),
      button('Analyze mix', () => act('master:analyze', 'master.analyze', {})),
      button('Balance faders', () => act('mix:auto', 'mix.auto', {})), style,
      button('Add style', () => act('master:chain', 'master.chain', { style: style.value })), target,
      button('Auto master', () => act('master:auto', 'master.auto', { target: target.value }))),
    refs.length ? h('div.nm-row', null, ref,
      button('Analyze reference', () => act('master:reference', 'master.reference', { asset: ref.value })),
      button('Match reference', () => act('master:match', 'master.match', { asset: ref.value }))) :
      h('p.ui-hint', null, 'Import audio in Library to match a reference.'),
    result?.frames ? meterPanel(result, standalone) : s ? h(standalone ? 'div#studio-master-report' : 'div#master-report', { role: 'status' },
      h('strong', null, lastMaster.label + ' · ' + dbs(s.lufsIntegrated) + ' LUFS · ' + dbs(s.truePeakDbfs) + ' dBTP'),
      h('p', null, 'Momentary max ' + dbs(s.lufsMomentaryMax) + ' LUFS · Short-term max ' + dbs(s.lufsShortTermMax) +
        ' LUFS · Range ' + dbs(s.loudnessRange) + ' LU · Correlation ' + dbs(result.correlation)),
      result.findings.map(x => h('p', null, x))) : result ? h('p', null, 'Style added. Edit the inserts in Mixer.') : null);
}

function meterPanel(data, standalone) {
  if (!data) return null;
  const { frames, rate, summary } = data;
  const plot = (label, width, height) => h('canvas', { width, height, role: 'img', 'aria-label': label, style: { maxWidth: '100%', height: 'auto' } });
  const history = plot('Spectrogram over song time', 640, 160);
  const spectrum = plot('Spectrum of selected instant', 416, 160);
  const scope = plot('Stereo vectorscope', 160, 160);
  const label = h('output');
  const slider = h('input', { type: 'range', 'aria-label': 'Meter time', min: 0, max: frames.length - 1, step: 1, value: 0, style: { width: '100%' } });
  function clearPlot(canvas) {
    const ctx = canvas.getContext('2d');
    ctx.fillStyle = '#101b27';
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    return ctx;
  }
  const ctx = clearPlot(history);
  const level = db => Math.min(1, Math.max(0, (db + 90) / 90));
  frames.forEach((f, i) => f.spectrum.forEach((db, j) => {
    const a = level(db);
    ctx.fillStyle = 'hsl(' + (210 - 170 * a) + ' 85% ' + (7 + 65 * a) + '%)';
    ctx.fillRect(i * 640 / frames.length, 160 - (j + 1) * 2.5, Math.ceil(640 / frames.length), 3);
  }));
  function draw() {
    const f = frames[+slider.value];
    label.textContent = dbs(f.seconds) + ' s · Momentary ' + dbs(f.momentary) + ' LUFS · Short-term ' + dbs(f.shortTerm) +
      ' LUFS · K-14 ' + dbs(f.k14) + ' dB · ' + dbs(f.vu) + ' VU · Correlation ' + dbs(f.correlation);
    const bars = clearPlot(spectrum);
    bars.fillStyle = '#73dec6';
    f.spectrum.forEach((db, i) => bars.fillRect(i * 6.5, 160, 5, -160 * level(db)));
    const xy = clearPlot(scope);
    xy.fillStyle = '#456076';
    xy.fillRect(80, 0, 1, 160);
    xy.fillRect(0, 80, 160, 1);
    xy.fillStyle = '#ffcc73';
    for (const [l, r] of f.scope) xy.fillRect(79 + (l - r) * 40, 79 - (l + r) * 40, 3, 3);
  }
  slider.oninput = draw;
  draw();
  return h(standalone ? 'div#studio-meter-panel' : 'div#meter-panel', null,
    h('p', null, 'Integrated ' + dbs(summary.integrated) + ' LUFS · Range ' + dbs(summary.range) + ' LU · True peak ' + dbs(summary.truePeak) + ' dBTP'),
    h('p.ui-hint', null, 'Spectrogram · time runs left to right, bass at the bottom. Move the slider to inspect an instant.'),
    history, slider, label,
    h('p.ui-hint', null, 'Spectrum · ' + Math.round(rate / 2048) + ' Hz to ' + rate / 2000 + ' kHz, −90 to 0 dBFS. Stereo scope · vertical means mono.'),
    h('div.nm-row', null, spectrum, scope));
}

function projectCopies(p) {
  const name = h('input.ui-input', { 'aria-label': 'Snapshot or copy name', placeholder: 'Name' });
  const archive = h('input.ui-input', { 'aria-label': 'Archive file', placeholder: 'Song.zip' });
  const snapshots = Object.keys(p.snapshots || {});
  const selected = h('select.ui-select', { 'aria-label': 'Snapshot' }, snapshots.map(value => h('option', { value }, value)));
  const action = (label, fn) => h('button.ui-button', { onclick: async () => {
    const r = await run(fn);
    if (r) toast(label + ' · ' + r.result);
  } }, label);
  return h('section.nm-card', { id: 'project-copies' },
    h('h2', null, 'Snapshots and copies'),
    h('p.ui-hint', null, 'Snapshots recall the song and keep the current asset library. Copies and ZIP archives include the project and assets. They go in renders/ and omit exported files and undo history. Use a new name for each copy.'),
    h('div.nm-row', null, name,
      action('Save snapshot', () => act('snapshot:save', 'snapshot.save', { name: name.value })),
      action('Save a copy', () => act('library:save-as', 'project.save-as', { name: name.value })),
      action('Create ZIP', () => act('library:archive', 'project.archive', { name: name.value }))),
    snapshots.length ? h('div.nm-row', null, selected,
      action('Restore snapshot', () => act('snapshot:restore', 'snapshot.restore', { name: selected.value })),
      action('Remove snapshot', () => act('snapshot:remove', 'snapshot.remove', { name: selected.value }))) : null,
    h('div.nm-row', null, archive, action('Unpack into named copy', () =>
      act('library:unpack', 'project.unpack', { archive: archive.value, name: name.value }))));
}

function timedLyrics(p) {
  const lines = h('textarea.ui-input', { rows: 6, 'aria-label': 'Timed lyrics', placeholder: '0 First line\n4 Second line',
    value: (p.lyricLines || []).map(x => x.beat + ' ' + x.text).join('\n') });
  const name = h('input.ui-input', { value: 'lyrics', 'aria-label': 'Lyrics file name' });
  return h('details#timed-lyrics.nm-card', null, h('summary', null, 'Timed lyrics'),
    h('p.ui-hint', null, 'Enter the starting beat and text of each line. Save before exporting.'), lines,
    h('button.ui-button', { onclick: () => run(() => act('lyrics:set', 'lyrics.set', { lines: lines.value })) }, 'Save timing'),
    name, ['lrc', 'srt'].map(format => h('button.ui-button', { onclick: () =>
      run(() => act('lyrics:export', 'lyrics.export', { name: name.value, format }), 'Saved subtitles under renders/') }, format.toUpperCase())));
}
