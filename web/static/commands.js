// Literal bindings keep the command coverage check bidirectional.
import { api, act, query } from './api.js';
import { h, clear } from './state.js';
import { run } from './app.js';

const routes = {
  'audio.test': args => query('commands:audio-test', 'audio.test', args),
  'chord.add': args => act('commands:chord-add', 'chord.add', args),
  'chord.generate': args => act('commands:chord-generate', 'chord.generate', args),
  'chord.list': args => query('commands:chord-list', 'chord.list', args),
  'chord.remove': args => act('commands:chord-remove', 'chord.remove', args),
  'chord.set': args => act('commands:chord-set', 'chord.set', args),
  'chord.stamp': args => act('commands:chord-stamp', 'chord.stamp', args),
  'chord.to-clip': args => act('commands:chord-to-clip', 'chord.to-clip', args),
  'control.add': args => act('commands:control-add', 'control.add', args),
  'control.clear': args => act('commands:control-clear', 'control.clear', args),
  'control.draw': args => act('commands:control-draw', 'control.draw', args),
  'control.remove': args => act('commands:control-remove', 'control.remove', args),
  'control.set': args => act('commands:control-set', 'control.set', args),
  'fx.data': args => act('commands:fx-data', 'fx.data', args),
  'groove.apply': args => act('commands:groove-apply', 'groove.apply', args),
  'groove.extract': args => act('commands:groove-extract', 'groove.extract', args),
  'groove.list': args => query('commands:groove-list', 'groove.list', args),
  'instrument.asset': args => act('commands:instrument-asset', 'instrument.asset', args),
  'instrument.data': args => act('commands:instrument-data', 'instrument.data', args),
  'job.list': args => query('commands:job-list', 'job.list', args),
  'job.status': args => query('commands:job-status', 'job.status', args),
  'live.control': args => query('commands:live-control', 'live.control', args),
  'mod.add': args => act('commands:mod-add', 'mod.add', args),
  'mod.remove': args => act('commands:mod-remove', 'mod.remove', args),
  'mod.set': args => act('commands:mod-set', 'mod.set', args),
  'note.chop': args => act('commands:note-chop', 'note.chop', args),
  'note.duplicate': args => act('commands:note-duplicate', 'note.duplicate', args),
  'note.fill-gaps': args => act('commands:note-fill-gaps', 'note.fill-gaps', args),
  'note.humanize': args => act('commands:note-humanize', 'note.humanize', args),
  'note.invert': args => act('commands:note-invert', 'note.invert', args),
  'note.legato': args => act('commands:note-legato', 'note.legato', args),
  'note.limit-length': args => act('commands:note-limit-length', 'note.limit-length', args),
  'note.quantize': args => act('commands:note-quantize', 'note.quantize', args),
  'note.ramp-velocity': args => act('commands:note-ramp-velocity', 'note.ramp-velocity', args),
  'note.reverse': args => act('commands:note-reverse', 'note.reverse', args),
  'note.scale-velocity': args => act('commands:note-scale-velocity', 'note.scale-velocity', args),
  'note.stretch': args => act('commands:note-stretch', 'note.stretch', args),
  'note.strum': args => act('commands:note-strum', 'note.strum', args),
  'note.to-scale': args => act('commands:note-to-scale', 'note.to-scale', args),
  'note.transpose': args => act('commands:note-transpose', 'note.transpose', args),
  'notefx.add': args => act('commands:notefx-add', 'notefx.add', args),
  'notefx.data': args => act('commands:notefx-data', 'notefx.data', args),
  'notefx.move': args => act('commands:notefx-move', 'notefx.move', args),
  'notefx.param': args => act('commands:notefx-param', 'notefx.param', args),
  'notefx.remove': args => act('commands:notefx-remove', 'notefx.remove', args),
  'notefx.set': args => act('commands:notefx-set', 'notefx.set', args),
  'pattern.row-length': args => act('commands:pattern-row-length', 'pattern.row-length', args),
  'project.info': args => query('commands:project-info', 'project.info', args),
  'punch.set': args => act('commands:punch-set', 'punch.set', args),
  'recording.list': args => query('commands:recording-list', 'recording.list', args),
  'step.set': args => act('commands:step-set', 'step.set', args),
  'tags.check': args => query('commands:tags-check', 'tags.check', args),
};

let selected = '', expanded = false, result = '';
const drafts = new Map();

export function commandsPanel() {
  const commands = api.manifest.commands.filter(c => Object.hasOwn(routes, c.name));
  const form = h('div');
  const picker = h('select.ui-select', { 'aria-label': 'Advanced command', onchange: () => {
    selected = picker.value;
    result = '';
    draw();
  } }, h('option', { value: '' }, 'Choose a command…'),
  commands.map(c => h('option', { value: c.name, selected: c.name === selected }, c.name)));

  function draw() {
    clear(form);
    const cmd = commands.find(c => c.name === selected);
    if (!cmd) return;
    const draft = drafts.get(selected) || {};
    drafts.set(selected, draft);
    form.append(h('p', null, cmd.summary));
    if (cmd.example) form.append(h('code', null, cmd.example));
    const fields = h('div.nm-row', { style: { flexWrap: 'wrap' } });
    for (const p of cmd.params || []) {
      const props = { 'aria-label': 'Argument ' + p.name, oninput: e => { draft[p.name] = e.target.value; } };
      const choices = p.type === 'bool' ? ['true', 'false'] : p.enum;
      const input = choices ? h('select.ui-select', props,
        h('option', { value: '' }, p.default ?? '—'), choices.map(v => h('option', { value: v }, v)))
        : h(p.type === 'json' ? 'textarea.ui-input' : 'input.ui-input', { ...props, placeholder: p.default ?? p.type });
      input.value = draft[p.name] || '';
      fields.append(h('label', { title: p.desc }, p.name + (p.required ? ' * ' : ' '), input,
        h('small.ui-muted', { style: { display: 'block', maxWidth: '30ch' } }, p.desc)));
    }
    const output = h('pre', { style: { maxHeight: '18rem', overflow: 'auto' } }, result);
    const button = h('button.ui-button', { onclick: async () => {
      const args = Object.fromEntries(Object.entries(draft).filter(([, v]) => v !== ''));
      button.disabled = true;
      await run(async () => {
        try {
          const r = await routes[cmd.name](args);
          if (selected === cmd.name) output.textContent = result = JSON.stringify(r.result, null, 2);
          return r;
        } finally { button.disabled = false; }
      });
    } }, 'Run ' + cmd.name);
    form.append(fields, button, output);
  }
  draw();
  return h('details.nm-card', { open: expanded, ontoggle: e => { if (e.target.isConnected) expanded = e.target.open; } },
    h('summary', null, 'Advanced commands'), h('p.ui-hint', null, 'Use project IDs. Separate lists with commas. Blank fields use defaults.'),
    picker, form);
}
