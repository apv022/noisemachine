// Reproducible timing evidence. No device input or external audio.
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { execFileSync } from 'node:child_process';
import { nm, nmJSON, serve, browser, step, field, typeInto, selectInspector, click, view, state } from './lib.mjs';

export const acts = [];
const dir = fs.mkdtempSync('/tmp/nm-hit-');
console.log(dir);
const src = dir + '/hit.wav', ui = dir + '/ui', cli = dir + '/cli';
const python = script => execFileSync('python3', ['-c', script], { cwd: dir, encoding: 'utf8' });
python(`
import math, struct, wave
with wave.open('hit.wav','wb') as w:
    w.setparams((2,2,48000,0,'NONE',''))
    for i in range(96000):
        x = 0
        if i == 24000:
            x = 26000
        elif 24000 < i < 36000:
            x = round(8000*math.sin(2*math.pi*440*i/48000))
        elif 4800 <= i < 9600 or 57600 <= i < 67200:
            x = round(6000*math.sin(2*math.pi*220*i/48000))
        w.writeframesraw(struct.pack('<hh',x,-x//2))
`);
await nm(['init', cli]);
const cmd = (...args) => nmJSON(cli, ...args);
await cmd('project', 'set', '--tempo', '120');
await cmd('track', 'add', '--kind', 'audio');
await cmd('asset', 'import', '--path', src);
await cmd('clip', 'add', '--track', 't1', '--asset', 'a1', '--start', '0', '--length', '4');
const project = root => JSON.parse(fs.readFileSync(root + '/project.json'));
const original = project(cli).tracks[0].clips[0];
fs.cpSync(cli, ui, { recursive: true });
const render = name => cmd('render', 'export', '--name', name, '--stems', 'both');
await render('before');
const move = ms => cmd('clip', 'move-hit', '--clip', 'c1', '--fromMs', '480', '--toMs', '780', '--shiftMs', String(ms));
for (const ms of [500, -350, -490, 1500]) {
  const before = project(cli);
  await assert.rejects(move(ms), /quiet|within/);
  assert.deepEqual(project(cli), before);
}
await move(-100);
await render('early');
await cmd('undo');
assert.deepEqual(project(cli).tracks[0].clips[0], original);
await move(75);
await render('late'); // Every CLI invocation reopens the project.
const edited = project(cli).tracks[0].clips[0];
assert.deepEqual(edited, { ...original, hitMove: { fromMs: 480, toMs: 780, shiftMs: 75 } });
const srv = await serve(ui, 8100 + Math.floor(Math.random()*100));
const br = await browser();
const page = br.page;
try {
  await page.goto(srv.url);
  await page.waitForSelector('.nm-clip[data-id="c1"]');
  await selectInspector(page, 'clip', 'c1');
  await click(page, '#inspector summary', 'Move isolated hit');
  for (const [label, n] of [['Hit start',480], ['Hit end',780], ['Shift',75]]) {
    await typeInto(page, await field(page, label + ' (ms)'), n);
  }
  await step(page, 'move', () => click(page, '#inspector button', 'Move hit'));
  acts.push(...await page.evaluate(() => window.__nmActs));
  await page.reload();
  await page.waitForSelector('.nm-clip[data-id="c1"]');
  assert.deepEqual((await state(page)).tracks[0].clips[0], edited);
  await view(page, 'export');
  await page.evaluate(() => { document.querySelector('#v-export form').elements.name.value = 'late'; });
  await click(page, '#v-export button', 'Render');
  await page.waitForFunction(() => window.nm.S.lastExport?.absFolder.endsWith('/late'));
  await view(page, 'arrange');
  await selectInspector(page, 'clip', 'c1');
  await step(page, 'clear', () => click(page, '#inspector button', 'Clear move'));
  assert.deepEqual((await state(page)).tracks[0].clips[0], original);
  assert.deepEqual(br.errors, []);
  await cmd('clip', 'move-hit', '--clip', 'c1', '--shiftMs', '0');
  assert.deepEqual(project(cli).tracks[0].clips[0], original);
  acts.push(...await page.evaluate(() => window.__nmActs));
  fs.writeFileSync(dir + '/acts.json', JSON.stringify(acts));
} finally {
  await br.b.close();
  await srv.stop();
}
for (const root of [cli, ui]) {
  assert.deepEqual(fs.readFileSync(root + '/' + project(root).assets[0].file), fs.readFileSync(src));
}
const result = python(`
import json, wave, pathlib
def read(path):
    with wave.open(path,'rb') as f:
        assert (f.getframerate(),f.getnchannels(),f.getsampwidth()) == (48000,2,3)
        data=f.readframes(f.getnframes())
        return [tuple(int.from_bytes(data[i+j:i+j+3],'little',signed=True) for j in (0,3)) for i in range(0,len(data),6)]
for file in pathlib.Path('cli/renders/late').rglob('*.wav'):
    assert file.read_bytes()==(pathlib.Path('ui')/file.relative_to('cli')).read_bytes()
base=read('cli/renders/before/mix.wav')
def measure(samples):
    peak=max(range(len(samples)), key=lambda i:abs(samples[i][0]))
    crossings=[i for i in range(peak+1200,peak+10800) if samples[i-1][0]<0<=samples[i][0]]
    hz=48000*(len(crossings)-1)/(crossings[-1]-crossings[0])
    assert abs(hz-440)<0.1
    return peak,hz
metrics={'before':measure(base)}
assert metrics['before'][0]==24000
for name,delta in [('early',-4800),('late',3600)]:
    audio=read('cli/renders/'+name+'/mix.wav')
    assert len(audio)==len(base)
    metrics[name]=measure(audio)
    assert metrics[name][0]==24000+delta
    lo,hi=23040,37440
    left,right=min(lo,lo+delta),max(hi,hi+delta)
    assert audio[:left]==base[:left] and audio[right:]==base[right:]
    # Dither is tied to output time. Compare both channels within 2 LSB.
    for i in range(left,right):
        expected=base[i-delta] if lo<=i-delta<hi else (0,0)
        assert all(abs(a-b)<=2 for a,b in zip(audio[i],expected)),(i,audio[i],expected)
print(json.dumps(metrics))
`);
fs.writeFileSync(dir + '/measurements.json', result);
console.log(result);
