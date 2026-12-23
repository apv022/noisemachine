// A person leaves Arrange open while a CLI client adds backing via the project server.
import fs from 'node:fs';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { recordUI, browser, nm, serve, step, state, view } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-open-') + '/song';
const fixture = fs.readFileSync(new URL('../../testdata/hum-hook.wav', import.meta.url));
const hash = p => createHash('sha256').update(fs.readFileSync(p)).digest('hex');
console.log(dir);
await nm(['init', dir]);
await nm(['-C',dir,'record','--stdin','--name','Window','--transcribe','--align-start'], { input: fixture });
const srv = await serve(dir, 8900 + Math.floor(Math.random()*100));
const {b,page,errors} = await browser();
const cmd = async (...args) => JSON.parse(await nm(['--json','-C',dir,...args])).result;
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page,'arrange');
  const before = await state(page);
  const file = dir + '/' + before.assets[0].file;
  const dry = hash(file);
  assert.equal(before.tracks.length,2);
  assert.equal((await cmd('audio','status')).open,false); // only available on a project server
  const track = await cmd('track','add','--instrument','bass','--name','Evening bass');
  const notes = [38,45,41,36].map((pitch,start) => ({ pitch,start,length:.8,velocity:.6 }));
  const clip = await cmd('clip','add','--track',track.id,'--length','4','--notes',JSON.stringify(notes));
  await page.waitForSelector('.nm-trow[data-track="'+track.id+'"] .nm-clip[data-id="'+clip.id+'"]', {visible:true});
  const backed = await state(page);
  assert.deepEqual(backed.tracks.at(-1).clips[0].notes.map(n=>n.pitch), notes.map(n=>n.pitch));
  const render = async name => {
    const result = await cmd('render','export','--name',name,'--formats','wav');
    const wav = dir + '/' + result.files.find(f=>f.kind==='mix').path;
    const info = JSON.parse(execFileSync('ffprobe',['-v','error','-of','json','-show_streams',wav])).streams[0];
    assert.ok(info.duration > 1 && info.channels === 2 && info.codec_name.startsWith('pcm_'));
    return hash(wav);
  };
  const mix = await render('backed');
  await step(page,'undo backing clip',()=>page.click('#btn-undo'));
  assert.equal((await cmd('state','get')).tracks.at(-1).clips.length,0);
  assert.notEqual(await render('without'),mix);
  await step(page,'undo backing track',()=>page.click('#btn-undo'));
  assert.deepEqual((await cmd('state','get')).tracks,before.tracks);
  assert.equal(hash(file),dry);
  assert.deepEqual(errors,[]);
  await recordUI(page);
  console.log('Server CLI → visible bass clip → stereo WAV → browser undo twice. SHA-256', {dry,mix});
} finally { await b.close(); await srv.stop(); }
