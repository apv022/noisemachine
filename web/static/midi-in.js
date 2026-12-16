// midi-in.js: step input from a MIDI keyboard (Web MIDI). Notes pressed together
// land as a chord at the playhead, one grid step long, and the playhead moves on
// one step. Every note goes through note.add, the same command the CLI uses
// (`noisemachine note add --clip ID --notes '[...]'`). Live monitoring of the
// instrument is not offered here: sound comes from the one render path.
import { act } from './api.js';
import { S, h, findClip, r3 } from './state.js';
import { run, toast } from './app.js';

const M = { access: null, inputId: localStorage.getItem('nm.midiIn') || '', on: false, status: '', pending: [], timer: 0 };
export const midiSupported = () => typeof navigator.requestMIDIAccess === 'function';

function inputs() { return M.access ? [...M.access.inputs.values()] : []; }

function attach() {
  for (const inp of inputs()) inp.onmidimessage = null;
  if (!M.on) return;
  const inp = inputs().find(i => i.id === M.inputId) || inputs()[0];
  if (!inp) { M.status = 'No MIDI input is connected.'; return; }
  M.inputId = inp.id;
  inp.onmidimessage = onMessage;
  M.status = `Listening to ${inp.name || 'MIDI input'}`;
}

function onMessage(ev) {
  const [st, d1, d2] = ev.data;
  if ((st & 0xf0) !== 0x90 || d2 === 0) return; // note-on only; note-off and others are ignored
  M.pending.push({ pitch: d1, velocity: r3(Math.max(1, d2) / 127) });
  clearTimeout(M.timer);
  M.timer = setTimeout(commit, 60); // keys within 60 ms form one chord
}

function commit() {
  const notes = M.pending.splice(0);
  const { clip } = findClip(S.editClip);
  if (!notes.length || !clip || clip.kind !== 'midi') return;
  const start = r3(Math.max(0, S.cursor - clip.start));
  if (start >= clip.length) { toast('The playhead is past the end of this clip; move it back or lengthen the clip.', 'warn'); return; }
  const len = r3(Math.min(S.grid, clip.length - start));
  const list = notes.map(n => ({ pitch: n.pitch, start, length: len, velocity: n.velocity }));
  S.cursor = r3(S.cursor + S.grid);
  run(() => act('midi:step-input', 'note.add', { clip: clip.id, notes: JSON.stringify(list) }));
}

async function enable(rerender) {
  try {
    M.access = M.access || await navigator.requestMIDIAccess({ sysex: false });
    M.access.onstatechange = () => { attach(); rerender(); };
    M.on = true;
    attach();
  } catch (e) {
    M.on = false;
    M.status = `MIDI input is not available: ${e.message || e.name}. The browser may have blocked it, or no MIDI service is running.`;
  }
  rerender();
}

// Toolbar control for the piano roll and step editor.
export function midiControl(rerender) {
  if (!midiSupported()) return h('span.ui-muted', { title: 'This browser has no Web MIDI; use the CLI or draw notes instead.' }, 'MIDI in: not supported here');
  const devs = inputs();
  return h('span.nm-inline', null,
    h('button.ui-button', { 'data-size': 'sm', 'aria-pressed': String(M.on), title: 'Step-enter notes from a MIDI keyboard at the playhead',
      onclick: () => { if (M.on) { M.on = false; M.status = ''; attach(); rerender(); } else enable(rerender); } }, 'MIDI in'),
    M.on && devs.length > 1 ? h('select.ui-select', { 'aria-label': 'MIDI input device', onchange: e => { M.inputId = e.target.value; localStorage.setItem('nm.midiIn', M.inputId); attach(); rerender(); } },
      devs.map(d => h('option', { value: d.id, selected: d.id === M.inputId }, d.name || d.id))) : null,
    M.status ? h('span.ui-muted', { role: 'status' }, M.status) : null);
}
