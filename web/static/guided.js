// A second view of the same project. Only transient controls live here.
import { act, upload, fileURL } from './api.js';
import { Recorder } from './audio.js';
import { S, h, clear, findClip, noteName, r3 } from './state.js';
import { audio, trackSettings, run, unlockAudio, setView, toast, play } from './app.js';

const steps = [
  ['Hook', 'Start with a melody', 'Hum one note at a time or import a solo WAV, leaving a little silence at each end.'],
  ['Compare', 'Hear what came through', 'Your recording is separate from the notes, so you can repair a missed note without touching the take.'],
  ['Sound', 'Give the melody a voice', 'Choose a sound to apply it and hear your notes immediately, then use Undo to go back.'],
  ['Beat', 'Give it a pulse', 'A repeating kick, snare and hi-hat pattern adds a steady four-beat backing.'],
  ['Voice', 'Sing over your song', 'Write your words here and use headphones so the backing stays out of the microphone.'],
  ['Tune', 'Steady a solo voice', 'Correction nudges confident sustained notes toward the nearest pitch without changing the timing.'],
  ['Mix', 'Make room for each part', 'A track is one layer of your song. Lower a loud layer to hear the quieter ones.'],
  ['Finish', 'Take your song with you', 'Edits save on this computer. Master for streaming, add credits and download the mix. You can also skip straight to WAV.'],
];
let rec, timer, busy = false, tutorial = false, draft, hookID, voiceID, output;
export const recording = () => !!rec;
const button = (label, fn, primary = false) => h('button.ui-button', {
  'data-variant': primary ? 'primary' : 'secondary',
  onclick: async () => {
    if (busy) return;
    busy = true;
    try { await fn(); } catch (e) { toast(e.message, 'error'); }
    finally { busy = false; }
  },
}, label);
const row = (...kids) => h('div.g-row', null, ...kids);
const hint = text => h('p.g-hint', null, text);
const go = i => {
  if (rec) return toast('Finish or cancel this recording first.');
  S.guideStep = i;
  setView('guided');
  document.getElementById('v-guided').scrollTop = 0;
};
function redraw() {
  if (S.view === 'guided') renderGuided(document.getElementById('v-guided'));
}
async function listen(c, untuned = false) {
  await unlockAudio();
  const name = (untuned ? "before-" : "listen-") + c.id + ".wav";
  const r = await run(() => act('guide:listen', 'render.preview', { onlyClip: c.id, untuned, name }));
  if (r) await audio.playFile({ file: r.result.path, startSec: r.result.startSec });
}
async function keep(blob, voice, imported = false, preSeconds = 0) {
  const name = voice ? 'Voice' : 'Original hook';
  const up = await run(() => upload(imported ? 'capture:import-wav' : 'capture:upload-take',
    'wav', blob, name, imported ? 'imported' : 'recorded'));
  if (!up) return;
  const asset = up.result.asset.id;
  const take = await run(() => act('capture:keep-take', 'record.add-take', {
    asset, name, start: 0, preSeconds, latencyMs: voice ? S.p.recordOffsetMs : 0,
  }));
  if (!take) return;
  if (voice) {
    voiceID = take.result.clip.id;
    return 5;
  }
  const notes = await run(() => act('capture:transcribe', 'transcribe.run', { asset, instrument: 'keys' }));
  if (!notes?.result.clip) return toast('Take saved in Arrange. Try a clearer single melody.');
  hookID = notes.result.clip;
  if (notes.result.count) {
    await run(() => act('mixer:mute', 'track.set', { track: take.result.track, mute: true }));
  }
  return 1;
}
function capture(voice) {
  if (rec) return row(h('strong', { id: 'g-time' }, 'Recording…'),
    button('Keep take', async () => {
      clearInterval(timer);
      audio.stop();
      const current = rec;
      let next;
      try {
        const blob = await current.stop();
        const pre = current.backingAt && current.startCtxTime != null
          ? Math.max(0, current.backingAt - current.startCtxTime) : 0;
        next = await keep(blob, voice, false, pre);
      } finally {
        current.close();
        rec = null;
        redraw();
        if (next) go(next);
      }
    }, true),
    button('Cancel recording', () => { clearInterval(timer); rec.close(); rec = null; audio.stop(); redraw(); }));
  const file = h('input', { type: 'file', accept: '.wav,audio/wav', hidden: true,
    onchange: async () => {
      if (!file.files[0] || busy) return;
      busy = true;
      try { const next = await keep(file.files[0], voice, true); if (next) go(next); } finally { busy = false; }
    } });
  return row(button(voice ? 'Record vocal' : 'Record hook', async () => {
    await unlockAudio();
    audio.stop();
    let backing;
    if (voice && S.p.tracks.length) {
      backing = await run(() => act('transport:play', 'render.preview', { name: 'backing.wav' }));
      if (!backing) return;
    }
    rec = new Recorder(audio);
    try {
      await rec.open(localStorage.getItem('nm-mic') || '');
      rec.start();
      if (backing) rec.backingAt = await audio.playFile({ file: backing.result.path }, 0.3);
      const start = audio.ctx.currentTime;
      timer = setInterval(() => {
        const el = document.getElementById('g-time');
        if (el) el.textContent = 'Recording · ' + (audio.ctx.currentTime - start).toFixed(1) + ' s';
      }, 100);
      redraw();
    } catch (e) {
      rec.close(); rec = null; redraw();
      throw new Error('Microphone unavailable. Check site permission or import a WAV. ' + e.message);
    }
  }, true), file, button('Import WAV', () => file.click()));
}
function pick(clips, selected, change) {
  if (clips.length < 2) return null;
  return h('select.ui-select', { 'aria-label': 'Choose clip', onchange: e => { change(e.target.value); redraw(); } },
    clips.map(c => h('option', { value: c.id, selected: selected.id === c.id }, c.name + ' · ' + c.id)));
}
function compare(c, all) {
  const raw = all.find(x => x.kind === 'audio' && x.asset === c.source.asset && x.start === c.start)
    || all.find(x => x.kind === 'audio' && x.asset === c.source.asset);
  const notes = c.notes || [];
  const list = h('div.g-notes');
  const pitch = h('select.ui-select', { 'aria-label': 'Missing pitch' },
    Array.from({ length: 49 }, (_, i) => h('option', { value: i + 36, selected: i === 24 }, noteName(i + 36))));
  const at = h('input.ui-input', { type: 'number', step: 'any', min: 0, value: 0 });
  const length = h('input.ui-input', { type: 'number', step: 'any', min: 0.01, value: 0.5 });
  let end = 0;
  for (const n of [...notes, { start: c.length }]) {
    if (n.start - end >= 0.2) {
      const start = r3(end), size = r3(n.start - end);
      list.append(button('Gap · ' + start, () => { at.value = start; length.value = size; pitch.focus(); }));
    }
    if (!n.id) break;
    list.append(h('span', { title: 'Beat ' + n.start }, noteName(n.pitch) + (n.flag ? ' ?' : '')));
    end = Math.max(end, n.start + n.length);
  }
  return [row(raw && button('Play original', () => listen(raw, true)), button('Play notes only', () => listen(c), true)),
    hint(notes.length + ' notes. A gap may be a rest. Select one to fill its start and length in beats, counted from zero.'),
    list, row(h('label', null, 'Pitch', pitch), h('label', null, 'Start', at), h('label', null, 'Length', length),
      button('Add note', () => run(() => act('pianoroll:draw-note', 'note.add', {
        clip: c.id, pitch: Number(pitch.value), start: at.valueAsNumber, length: length.valueAsNumber, velocity: .75,
      }))), button('Edit on piano roll', () => { S.editClip = c.id; S.selNotes.clear(); setView('editor'); })),
    raw && hint('The original is ' + (findClip(raw.id).track.mute ? 'muted in the song. Unmute it in Mix to include it.' : 'also in the song. Mute it in Mix to leave just the notes.'))];
}
function sounds(c) {
  const t = findClip(c.id).track;
  return [hint('Synthesized instruments · no sampled recordings'), row(...[
    ['Electric keys', 'keys/tine-piano'], ['Guitar-like pluck', 'keys/guitar-pluck'],
    ['Round bass', 'bass/round-sub'], ['Warm pad', 'pad/warm-pad'], ['Organ', 'keys/drawbar-organ'],
  ].map(([name, preset]) => button(name, async () => {
    const r = await run(() => act('instrument:preset', 'instrument.set', { track: t.id, type: preset.split('/')[0], preset }));
    if (r) await listen(c);
  }, t.instrument.preset === preset))), hint('Changes every clip on ' + t.name + '. Choose Beat for synthesized drums.')];
}
async function beat(preset) {
  const notes = [];
  for (let i = 0; i < 8; i++) {
    notes.push({ start: i / 2, length: .2, pitch: 42, velocity: .4 });
    if (!(i % 2)) notes.push({ start: i / 2, length: .25, pitch: i % 4 ? 38 : 36, velocity: .75 });
  }
  const length = S.p.tracks.reduce((last, t) => t.clips.reduce((end, c) => Math.max(end, c.start + c.length), last), 4);
  const r = await run(() => act('guide:beat', 'batch', { label: 'Add drum backing', ops: [
    { command: 'track.add', args: { instrument: 'drums', name: 'Beat', preset } },
    { command: 'clip.add', args: { track: '$0.id', start: 0, length, notes } },
    { command: 'clip.set', args: { clip: '$1.id', loopLength: 4 } },
    { command: 'track.set', args: { track: '$0.id', gain: -6 } },
  ] }));
  if (r) await listen(findClip(r.result.results[1].id).clip);
}
function tune(c) {
  const unsupported = c.reverse || c.pitch || c.loopLength || c.hitMove;
  return [hint('Only sustained solo notes within one semitone. Uses all twelve notes. Slides and unvoiced sounds stay dry.'),
    unsupported ? hint('Remove looping, reverse, speed or hit edits in Full editor to tune this clip.') :
      row(...[['Off', 0], ['Soft', .45], ['Strong', 1]].map(([label, amount]) =>
        button(label, () => run(() => act('guide:tune', 'clip.set', {
          clip: c.id, pitchAmount: amount, ...(amount ? { pitchMode: 'scale', pitchScale: 'chromatic', tuneStart: 0, tuneEnd: 0 } : {}),
        })), (c.pitchAmount || 0) === amount))),
    row(button('Before', () => listen(c, true)), button('After', () => listen(c))),
    hint('Soft and Strong replace the tuning settings on this clip. Undo restores them.')];
}
function mix() {
  return [button('Play song from start', () => play(0), true), hint('Drag right for louder or left for quieter. Replay after changes to hear the new balance.'),
    ...S.p.tracks.map(t => {
      const value = h('output', null, t.gain + ' dB');
      return h('div.g-level', null, h('strong', null, t.name),
        h('input.ui-range', { type: 'range', min: -70, max: 12, step: .5, value: t.gain, 'aria-label': t.name + ' volume',
          oninput: e => { value.textContent = e.target.value + ' dB'; },
          onchange: e => run(() => act('mixer:gain', 'track.set', { track: t.id, gain: Number(e.target.value) })) }),
        value, button(t.mute ? 'Unmute' : 'Mute', () => run(() => act('mixer:mute', 'track.set', { track: t.id, mute: !t.mute }))),
        button('Settings', () => { setView('mixer'); trackSettings(t.id); }));
    })];
}
let masterResult, credits;
function finish() {
  const tags = S.p.tags || {};
  const entry = (name, label, fallback) => h('label.ui-field', null, label, h('input.ui-input', {
    'aria-label': label, value: credits?.[name] ?? tags[name] ?? fallback,
    oninput: e => { credits = { ...credits, [name]: e.target.value }; },
  }));
  const title = entry('title', 'Song title', S.p.name);
  const artist = entry('artist', 'Artist', '');
  async function render(formats) {
    if (credits) return toast('Save your credits first.');
    const r = await run(() => act('export:render', 'render.export', { name: 'song-' + Date.now(), bits: 24, rate: 48000, formats }));
    if (r) { output = r.result.files.filter(f => f.kind === 'mix'); redraw(); }
  }
  return [hint('Optional · Aim for −14 LUFS. Adds a limiter. Use Undo before trying another master.'),
    row(button('Master for streaming', async () => {
      const r = await run(() => act('master:auto', 'master.auto', { target: 'streaming' }));
      if (r) { masterResult = r.result.after.stats; redraw(); }
    }), masterResult && hint('Last master · ' + masterResult.lufsIntegrated.toFixed(1) + ' LUFS · ' + masterResult.truePeakDbfs.toFixed(1) + ' dBTP')),
    row(title, artist, button('Save credits', async () => {
      const r = await run(() => act('tags:set', 'tags.set', { title: title.lastChild.value, artist: artist.lastChild.value }));
      if (r) { credits = undefined; redraw(); }
    })),
    hint(credits ? 'Save your credits before exporting or reloading.' : 'Saved credits · ' + [tags.title, tags.artist].filter(Boolean).join(' / ')),
    row(button('Export song WAV', () => render('wav')), button('Export WAV, FLAC and MP3', () => render('wav,flac,mp3'), true)),
    output?.length && row(button('Play export', async () => { await unlockAudio(); await audio.playFile({ file: output[0].path }); }),
      output.map(f => h('a.ui-button', { href: fileURL(f.path, true) }, 'Download ' + f.path.split('.').pop().toUpperCase()))),
    row(hint('Saved locally · revision ' + S.p.revision), button('Reload saved song', () => {
      if (credits) return toast('Save the credits before reloading.');
      if (draft !== undefined && draft !== (S.p.lyrics || '')) return toast('Save the words in Voice before reloading.');
      location.reload();
    }))];
}
export function renderGuided(pane) {
  clear(pane);
  const i = steps[S.guideStep] ? S.guideStep : 0;
  const all = S.p.tracks.flatMap(t => t.clips);
  const hooks = all.filter(c => c.source);
  const hook = hooks.find(c => c.id === hookID) || hooks.at(-1);
  const voices = all.filter(c => c.kind === 'audio');
  const voice = voices.find(c => c.id === voiceID) || voices.at(-1);
  let content;
  if (i === 0) content = [capture(false), hint('A new take and editable notes are kept on separate tracks. The original is muted when notes are found.')];
  if (i === 1 || i === 2) content = hook ? [pick(hooks, hook, id => { hookID = id; }),
    ...(i === 1 ? compare(hook, all) : sounds(hook))] : [button('Make a hook first', () => go(0))];
  if (i === 3) content = [row(button('Add tight drums', () => beat('drums/tight-kit')), button('Add deep drums', () => beat('drums/boom-kit'))),
    hint('Adds a new synthesized drum track and previews it. Undo before trying another kit.'), button('Hear together', () => play(0))];
  if (i === 4) {
    const words = h('textarea.ui-input', { rows: 7, placeholder: 'Write or paste lyrics…', 'aria-label': 'Lyrics', oninput: e => { draft = e.target.value; } });
    words.value = draft ?? S.p.lyrics ?? '';
    content = [words, button('Save lyrics', async () => {
      const r = await run(() => act('guide:lyrics', 'project.set', { lyrics: words.value }), 'Lyrics saved');
      if (r && draft === words.value) draft = undefined;
    }), hint('Save your words before reloading. Each recording adds a new vocal track.'), capture(true)];
  }
  if (i === 5) content = voice ? [pick(voices, voice, id => { voiceID = id; }), hint(voice.name), ...tune(voice)] : [button('Record a voice first', () => go(4))];
  if (i === 6) content = S.p.tracks.length ? mix() : [hint('Add a hook or a beat to get a volume control for that part.')];
  if (i === 7) content = finish();
  pane.append(h('div.g-shell', null,
    row(h('strong', null, 'Guided songwriting'), button(tutorial ? 'Close tour' : 'Quick tour', () => { tutorial = !tutorial; redraw(); }),
      button('Full editor', () => setView(S.fullView || 'arrange'))),
    tutorial && h('ol.g-tour', null, steps.map(([name,, text]) => h('li', null, h('strong', null, name + ' · '), text))),
    h('select.ui-select.g-mobile', { 'aria-label': 'Jump to step', onchange: e => go(Number(e.target.value)) },
      steps.map(([name], n) => h('option', { value: n, selected: n === i }, (n + 1) + ' of 8 · ' + name))),
    h('div.g-steps', null, steps.map(([name], n) => button((n + 1) + ' ' + name, () => go(n), n === i))),
    h('div.g-panel', null, h('h1', null, steps[i][1]), h('p', null, steps[i][2]), ...content),
    row(i > 0 && button('Back', () => go(i - 1)), i < 7 && button('Next · ' + steps[i + 1][0], () => go(i + 1), true),
      hint('Jump to any step. Undo is always in the top bar.'))));
}
