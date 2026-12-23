// All positions in this view use source seconds. Comp selections use song beats.
import { act, query } from './api.js';
import { S, h, clear, noteName, r3 } from './state.js';
import { run, toast, select } from './app.js';

let selected;
export function renderVocal(pane) {
  clear(pane);
  const clips = S.p.tracks.flatMap(t => t.clips.filter(c => c.kind === 'audio').map(c => ({ t, c })));
  const src = clips.find(x => x.c.id === S.sel.id) || clips[0];
  const area = h('div.nm-scroll.nm-voc');
  pane.append(area);
  if (!src) return area.append(h('p', null, 'Record a take in Capture or add an audio clip in Arrange.'));
  const { c, t } = src;
  const choose = id => { select('clip', id); renderVocal(pane); };
  const button = (label, fn) => h('button.ui-button', { onclick: fn }, label);
  const notes = c.pitchEdits || [];
  const picker = h('select.ui-select', { 'aria-label': 'Vocal clip', onchange: e => choose(e.target.value) },
    clips.map(x => h('option', { value: x.c.id, selected: x === src }, x.t.name + ' · ' + x.c.id + ' ' + (x.c.name || ''))));
  area.append(h('div.nm-row', null, picker,
    button('Detect notes', () => run(() => act('vocal:detect', 'vocal.detect', { clip: c.id }))),
    notes.length > 0 && button('Snap to key', () => run(() => act('vocal:snap', 'vocal.snap', { clip: c.id }))),
    button('Inspect clip', () => select('clip', c.id))),
    h('p.ui-hint', null, 'Detect replaces note edits. Drag a note vertically or use ↑ and ↓ to retune by semitones. Times refer to the original recording.'));
  const plot = h('div.nm-pitchplot');
  const controls = h('div.nm-row');
  area.append(h('div.nm-pitchscroll', null, plot), controls);
  query('vocal:curve', 'vocal.curve', {clip: c.id}).then(({result}) => {
    if (plot.isConnected) draw(plot, controls, c, notes, result);
  }).catch(e => toast(e.message, 'warn'));
  const takes = t.clips.filter(x => c.takeGroup && x.takeGroup === c.takeGroup);
  if (takes.length < 2) return;
  area.append(h('h3', null, 'Takes · song beats'));
  for (const take of takes) {
    const beat = value => h('input.ui-input', { type: 'number', step: 'any', value: r3(value) });
    const from = beat(Math.max(c.start, take.start)), to = beat(Math.min(c.start+c.length, take.start+take.length));
    area.append(h('div.nm-row.nm-takelane', null, h('strong', null, take.id + (take.muted ? '' : ' · playing')),
      take.muted ? button('Use take', async () => {
        if (await run(() => act('timeline:take-select', 'take.select', { clip: take.id }))) choose(take.id);
      }) : null,
      take !== c ? [h('label', null, 'From ', from), h('label', null, 'To ', to),
        button('Add section', () => run(() => act('clip:comp', 'clip.comp', { clip: c.id, parts: [...(c.comp || []),
          { clip: take.id, from: Number(from.value), to: Number(to.value) }].sort((a,b) => a.from-b.from) })))] : null));
  }
  for (const part of c.comp || []) area.append(button('Remove ' + part.clip + ' · ' + part.from + '–' + part.to,
    () => run(() => act('clip:comp', 'clip.comp', { clip: c.id, parts: c.comp.filter(x => x !== part) }))));
}

function draw(plot, controls, c, notes, data) {
  const { duration, start, peaks, midi, hop } = data;
  const width = Math.min(12000, Math.max(760, Math.round(duration * 115)));
  const canvas = h('canvas', { width, height: 340, 'aria-label': 'Vocal waveform and original pitch' });
  plot.style.width = width + 'px';
  plot.append(canvas);
  let lo = 127, hi = 0;
  for (const y of midi) if (y > 0) { lo = Math.min(y, lo); hi = Math.max(y, hi); }
  for (const n of notes) { lo = Math.min(n.target, lo); hi = Math.max(n.target, hi); }
  if (lo > hi) {lo = 48; hi = 72;}
  const mid = (lo+hi)/2, scale = 280 / Math.max(14, hi-lo+4);
  const y = pitch => 150 - (pitch-mid)*scale;
  const g = canvas.getContext('2d');
  g.fillStyle = getComputedStyle(plot).color;
  g.globalAlpha = .18;
  peaks.forEach((p,i) => g.fillRect(i*width/peaks.length,150-p*145,Math.ceil(width/peaks.length),p*290));
  g.globalAlpha = .5;
  for (let i=0; i<128; i++) if (i%2===0 && y(i)>0 && y(i)<305) {
    g.fillRect(0,y(i),width,1);
    if (scale>6 || i%12===0) g.fillText(noteName(i),3,y(i)-2);
  }
  for (let i=0; i<duration; i+=Math.max(1, Math.ceil(duration/width*75))) g.fillText(r3(start+i)+' s',i*width/duration,328);
  g.globalAlpha = 1;
  midi.forEach((p,i) => { if (p) g.fillRect(i*hop*width/duration,y(p),2,2); });
  function edit(n, args) {
    return run(() => act('vocal:edit', 'vocal.edit', {clip:c.id, note:n.id, ...args}));
  }
  function focus(n) {
    selected = n.id;
    for (const el of plot.querySelectorAll('button')) el.setAttribute('aria-pressed', String(el.dataset.note === n.id));
    clear(controls);
    controls.append(h('strong', null, noteName(Math.round(n.target)) + ' · ' + r3(n.start) + ' s'));
    for (const [key, label, max] of [['drift','Drift removal',1], ['vibrato','Vibrato ×',4]]) {
      const out = h('output', null, n[key]);
      controls.append(h('label.nm-inline', null, label, h('input.ui-range', { type:'range', min:0, max, step:.01, value:n[key],
        oninput:e => {out.value=e.target.value;}, onchange:e => edit(n, {[key]:Number(e.target.value)}) }), out));
    }
  }
  for (const n of notes) {
    let anchor;
    const target = delta => Math.min(127,Math.max(0,n.target+delta));
    const el = h('button.nm-blob', {dataset:{note:n.id}, 'aria-label':'Pitch at '+r3(n.start)+' seconds',
      style:{left: (n.start-start)*width/duration+'px', top:y(n.target)+'px', width:Math.max(9,(n.end-n.start)*width/duration)+'px'},
      onfocus:()=>focus(n), onpointerdown:e=>{anchor=e.clientY; el.setPointerCapture(e.pointerId); focus(n);},
      onpointermove:e=>{if(anchor!==undefined) el.style.top=y(target(Math.round((anchor-e.clientY)/scale)))+'px';},
      onpointercancel:()=>{anchor=undefined;el.style.top=y(n.target)+'px';},
      onpointerup:e=>{if(anchor===undefined)return; const v=target(Math.round((anchor-e.clientY)/scale)); anchor=undefined;
        if(v!==n.target) edit(n,{target:v});},
      onkeydown:e=>{if(['ArrowUp','ArrowDown'].includes(e.key)){e.preventDefault();edit(n,{target:target(e.key==='ArrowUp'?1:-1)});}}
    },noteName(Math.round(n.target)));
    plot.append(el);
  }
  if (notes.length) focus(notes.find(n=>n.id===selected)||notes[0]);
}
