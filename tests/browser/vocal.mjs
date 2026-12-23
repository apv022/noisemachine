// Synthetic solo note through the Inspector and the CLI.
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { execFileSync } from 'node:child_process';
import { nm, nmJSON, serve, browser, step, stepType, field, selectInspector, click, view, state } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-vocal-');
const cli = dir + '/cli', ui = dir + '/ui', src = dir + '/voice.wav';
execFileSync('python3', ['-c', `
import wave, math, struct, sys
with wave.open(sys.argv[1],'wb') as f:
    f.setparams((1,2,48000,0,'NONE',''))
    f.writeframes(b''.join(struct.pack('<h', round(8000*math.sin(2*math.pi*430*i/48000))) for i in range(96000)))
`, src]);
await nm(['init', cli]);
const cmd = (...args) => nmJSON(cli, ...args);
await cmd('track', 'add', '--kind', 'audio');
await cmd('asset', 'import', '--path', src);
await cmd('clip', 'add', '--track', 't1', '--asset', 'a1');
fs.cpSync(cli, ui, { recursive: true });
const mix = (root, name) => fs.readFileSync(root + '/renders/' + name + '/mix.wav');
const render = name => cmd('render', 'export', '--name', name);
await render('dry');
await cmd('vocal', 'detect', '--clip', 'c1');
await render('detected');
assert.ok(mix(cli, 'dry').equals(mix(cli, 'detected')));
await cmd('vocal', 'snap', '--clip', 'c1');
await render('snap');
assert.ok(!mix(cli, 'dry').equals(mix(cli, 'snap')));
const srv = await serve(ui, 8500 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForSelector('.nm-clip[data-id="c1"]');
  await selectInspector(page, 'clip', 'c1');
  await click(page, '#inspector summary', 'Vocal notes');
  const action = label => step(page, label, () => click(page, '#inspector button', label));
  await action('Detect notes');
  await click(page, '#inspector button', 'Show source pitch');
  await page.waitForSelector('canvas[aria-label="Source pitch over time"]', { visible: true });
  await action('Split note');
  await action('Merge next');
  await stepType(page, 'Target MIDI', await field(page, 'Target MIDI'), 67);
  await action('Snap all to key');
  await page.reload();
  await page.waitForSelector('.nm-clip[data-id="c1"]');
  assert.equal((await state(page)).tracks[0].clips[0].pitchEdits[0].target, 69);
  await view(page, 'export');
  await page.evaluate(() => { document.querySelector('#v-export form').elements.name.value = 'snap'; });
  await click(page, '#v-export button', 'Render');
  await page.waitForFunction(() => window.nm.S.lastExport?.absFolder.endsWith('/snap'));
  assert.ok(mix(cli, 'snap').equals(mix(ui, 'snap')));
  await view(page, 'arrange');
  await selectInspector(page, 'clip', 'c1');
  await click(page, '#inspector summary', 'Vocal notes');
  await action('Clear vocal edits');
  assert.ok(!(await state(page)).tracks[0].clips[0].pitchEdits?.length);
  assert.deepEqual(errors, []);
} finally {
  await b.close();
  await srv.stop();
}
console.log('Vocal detection, curve, split, merge, edit, snap, reload, export and reset passed.');
