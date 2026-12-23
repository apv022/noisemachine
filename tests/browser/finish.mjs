// Extend two completed, compared demo songs on fresh copies. Requires FFmpeg/FFprobe.
import { recordUI, nmJSON, serve, browser, view, click, selectInspector, state, step } from './lib.mjs';
import fs from 'node:fs';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';

const root = fs.mkdtempSync('/tmp/nm-finish-');
console.log(root);
const ui = root + '/ui', cli = root + '/cli';
const copy = (src, dst) => {
  assert.ok(src && fs.existsSync(src + '/project.json'));
  fs.cpSync(src, dst, { recursive: true, filter: f => !f.endsWith('/renders') });
};
copy(process.argv[2], ui);
copy(process.argv[3], cli);
const cmd = (...args) => nmJSON(cli, ...args);
const overdub = p => p.tracks.filter(t => t.kind === 'audio').at(-1);
const track = overdub((await cmd('state', 'get')).result);
const id = track.clips[0].id;
const srv = await serve(ui, 8750 + Math.floor(Math.random() * 80));
const { b, page, errors } = await browser();
const cover = root + '/art.png';
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'arrange');
  const hook = (await state(page)).tracks.find(t => t.name === 'Hook');
  await selectInspector(page, 'track', hook.id);
  await step(page, 'wave synth', () => page.select('[aria-label="Instrument type"]','wavesynth'));
  await view(page, 'library');
  await click(page, 'summary', 'Advanced commands');
  const picker = '[aria-label="Advanced command"]';
  for (const [start, name] of [[0,'Dm'],[8,'Am7']]) {
    if (!start) await page.select(picker, 'chord.add');
    for (const [param,value] of Object.entries({start,name,length:8})) {
      const input = await page.$('[aria-label="Argument ' + param + '"]');
      await input.evaluate((field, v) => {
        field.value = String(v);
        field.dispatchEvent(new Event('input', { bubbles:true }));
      }, value);
    }
    await step(page, 'chord', () => click(page, 'button', 'Run chord.add'));
    await page.waitForFunction(n => window.nm.S.p.chords.length === n && !![...document.querySelectorAll('button')].find(b => b.textContent === 'Run chord.add' && !b.disabled), {}, start ? 2 : 1);
  }
  await view(page,'arrange');
  const t = overdub(await state(page));
  await selectInspector(page, 'clip', t.clips[0].id);
  await click(page, '#inspector summary', 'Vocal notes');
  for (const label of ['Detect notes','Snap all to key','Add harmony']) {
    await step(page, label, () => click(page, '#inspector button', label));
  }
  await selectInspector(page, 'track', t.id);
  await page.select('[aria-label="Vocal chain"]', 'pop');
  await step(page, 'chain', () => click(page, '#inspector button', 'Append vocal chain'));
  await view(page, 'export');
  await click(page, '#v-export button', 'Auto master');
  await page.waitForFunction(() => document.querySelector('#master-report')?.textContent.startsWith('Auto master'));
  await click(page, '#v-export summary', 'Release tags');
  await page.type('#v-export input[name="title"]', 'Passing lights');
  await page.type('#v-export input[name="artist"]', 'Lantern');
  await click(page, '#v-export button', 'Save tags');
  await page.waitForFunction(() => window.nm.S.p.tags?.title === 'Passing lights');
  await page.screenshot({path: cover, clip: {x:0,y:0,width:64,height:64}});
  await (await page.waitForSelector('#v-export input[accept*="image/png"]')).uploadFile(cover);
  await page.waitForFunction(() => !!window.nm.S.p.tags?.cover);
  await page.waitForSelector('#v-export input[value="opus"]');
  await page.evaluate(() => {
    const f = document.querySelector('#v-export form');
    for (const box of f.querySelectorAll('input[name="formats"]')) box.checked = ['wav','flac','mp3'].includes(box.value);
    f.elements.name.value = 'delivery';
    f.elements.stems.value = 'both';
  });
  await click(page, '#v-export button', 'Render');
  await page.waitForFunction(() => window.nm.S.lastExport?.absFolder.endsWith('/delivery'), {timeout:300000});
  assert.deepEqual(errors, []);
  await recordUI(page);
} catch (e) { console.error(errors); throw e; } finally {
  await b.close();
  await srv.stop();
}
const hook = (await cmd('state','get')).result.tracks.find(t => t.name === 'Hook');
await cmd('instrument','set','--track',hook.id,'--type','wavesynth');
for (const [start,name] of [['0','Dm'],['8','Am7']]) await cmd('chord','add','--name',name,'--start',start,'--length','8');
for (const op of ['detect','snap','harmony']) await cmd('vocal', op, '--clip', id, ...(op === 'harmony' ? ['--steps','2'] : []));
await cmd('vocal','chain','--track',track.id,'--name','pop');
await cmd('master','auto','--target','streaming');
await cmd('tags','set','--title','Passing lights','--artist','Lantern');
await cmd('tags','cover','--path',cover);
await cmd('render','export','--name','delivery','--formats','wav,flac,mp3','--stems','both');
const loudness = [];
for (const dir of [ui,cli]) {
  const path = dir + '/renders/delivery/mix.';
  for (const sub of ['stems','stems-dry']) assert.ok(fs.readdirSync(dir + '/renders/delivery/' + sub).length > 0);
  await nmJSON(dir,'render','export','--name','again','--formats','wav,flac,mp3','--stems','both');
  for (const format of ['wav','flac','mp3']) {
    const file = path + format;
    assert.ok(fs.readFileSync(file).equals(fs.readFileSync(file.replace('/delivery/','/again/'))), 'reopen ' + file);
    const pcm = execFileSync('ffmpeg', ['-nostdin','-loglevel','error','-i',file,'-map','0:a','-f','f32le','-'], {maxBuffer: 64 << 20});
    assert.ok(pcm.length > 0);
    for (let offset = 0; offset < pcm.length; offset += 4) {
      if (!(Math.abs(pcm.readFloatLE(offset)) < 1)) throw new Error('Invalid or clipped audio in ' + file);
    }
    const info = execFileSync('ffprobe',['-v','error','-show_entries','stream=codec_name:format_tags=title,artist','-of','compact',file]).toString();
    for (const tag of ['Passing lights','Lantern','png']) assert.ok(info.includes(tag), info);
    const report = execFileSync('ffmpeg',['-nostdin','-loglevel','error','-i',file,'-map','0:a','-af','ebur128=peak=true:metadata=1,ametadata=print:file=-','-f','null','-']).toString();
    const lu = Number([...report.matchAll(/lavfi.r128.I=([-\d.]+)/g)].at(-1)[1]);
    const peak = 20*Math.log10(Math.max(...[...report.matchAll(/lavfi.r128.true_peak=([\d.]+)/g)].map(m=>Number(m[1]))));
    console.log(dir,format,lu,peak);
    assert.ok(Math.abs(lu+14)<=.3 && peak<=-1 && Number.isFinite(peak));
    if (format==='wav') loudness.push(lu);
  }
}
assert.ok(Math.abs(loudness[0]-loudness[1]) <= .2);
