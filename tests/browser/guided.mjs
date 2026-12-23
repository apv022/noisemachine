// End-to-end Guided mode from a blank project, using only synthetic takes.
import fs from 'node:fs';
import path from 'node:path';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { nm, serve, browser, padWav, view, sleep, state, click, step, slide } from './lib.mjs';

const root = fs.mkdtempSync('/tmp/songwriting-');
console.log(root);
const song = root + '/song';
await nm(['init', song, '--name', 'First song']);
const fixture = padWav(new URL('../../testdata/hum-hook.wav', import.meta.url), root + '/hum.wav', .65);
const srv = await serve(song, 8400 + Math.floor(Math.random()*100));
let br, page;
const acts = [];
async function collect() {
  acts.push(...await page.evaluate(()=>window.__nmActs));
}
async function open(fakeAudio) {
  br = await browser({ fakeAudio, width: 1440, height: 950 });
  page = br.page;
  page.on('pageerror', console.error);
  page.on('console', m => {if (m.type()==='error') console.log(m.text());});
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'guided');
}
async function hit(label) {
  console.log(label);
  await click(page, '#v-guided button', label);
  await sleep(140);
}
const wait = text => page.waitForFunction(t => document.querySelector('#v-guided').innerText.includes(t), {timeout:15000}, text);
const shot = name => page.screenshot({path:root+'/'+name+'.png'});
async function hear(label) {
  const old = await page.evaluate(() => window.nm.audio.startedAt);
  await hit(label);
  await page.waitForFunction(prev => window.nm.audio.playing && window.nm.audio.startedAt !== prev, {}, old);
}
const file = name => fs.readFileSync(path.join(song,'renders',name));
async function take(label, ms, next) {
  await hit(label);
  await wait('Keep take');
  await sleep(ms);
  await hit('Keep take');
  await wait(next);
  await sleep(200);
}
try {
  await open(fixture);
  await shot('start');
  await hit('Quick tour');
  await hit('Close tour');
  await take('Record hook',6000,'Play original');
  let p = await state(page);
  const midi = p.tracks[1].clips[0];
  assert.ok(midi.notes.length >= 5);
  assert.ok(p.tracks[0].mute);
  const original = fs.readFileSync(path.join(song,p.assets[0].file));
  await shot('compare');
  await hear('Play original');
  await hear('Play notes only');
  const raw = file('before-c1.wav'), keys = file('listen-c2.wav');
  assert.ok(!raw.equals(keys));
  await hit('Gap');
  await step(page,'repair',()=>hit('Add note'));
  assert.equal((await state(page)).tracks[1].clips[0].notes.length,midi.notes.length+1);
  await step(page,'undo',()=> page.click('#btn-undo'));
  await hit('3 Sound');
  await hear('Round bass');
  await hear('Electric keys');
  await hear('Guitar-like pluck');
  assert.ok(!keys.equals(file('listen-c2.wav')));
  const rev = (await state(page)).revision;
  const time = await page.evaluate(()=>window.nm.audio.startedAt);
  await hit('Full editor');
  await view(page,'guided');
  assert.equal((await state(page)).revision, rev);
  assert.ok(await page.evaluate(t=>window.nm.audio.playing && window.nm.audio.startedAt===t,time));
  await hit('4 Beat');
  await hear('Add tight drums');
  assert.equal((await state(page)).tracks[2].instrument.type,'drums');
  await hit('5 Voice');
  await page.type('[aria-label="Lyrics"]','I sing the first line\nYou sing the next');
  await step(page,'save words',()=>hit('Save lyrics'));
  assert.deepEqual(br.errors,[]);
  await collect();
  await br.b.close();
  // Deliberately flat synthetic voice for the correction check.
  execFileSync('python3',['-c',`
import math,wave,struct
with wave.open('${root}/voice.wav','wb') as f:
 f.setparams((1,2,48000,0,'NONE',''))
 f.writeframes(b''.join(struct.pack('<h',int(5000*math.sin(2*math.pi*430*i/48000)) if 48000<i<144000 else 0) for i in range(200000)))
`]);
  await open(root+'/voice.wav');
  await hit('5 Voice');
  await shot('lyrics');
  await take('Record vocal',3500,'Before');
  await hear('Before');
  await step(page,'soft',()=>hit('Soft'));
  await step(page,'off',()=>hit('Off'));
  await step(page,'strong',()=>hit('Strong'));
  await hear('After');
  await shot('tune');
  await hit('7 Mix');
  await step(page,'level',async()=>slide(await page.$('.g-level:last-child input'),-5));
  await shot('mix');
  await page.setViewport({width:390,height:844});
  await shot('phone');
  assert.ok(await page.evaluate(()=>document.querySelector('#v-guided').scrollWidth<=390));
  await page.setViewport({width:1440,height:950});
  await hit('Settings');
  await page.waitForSelector('#inspector',{visible:true});
  await view(page,'guided');
  await hit('8 Finish');
  await collect();
  await Promise.all([page.waitForNavigation(),click(page,'#v-guided button','Reload saved song')]);
  await wait('Export song WAV');
  p=await state(page);
  assert.equal(p.tracks.length,4);
  assert.equal(p.tracks[3].gain,-5);
  assert.equal(p.tracks[3].clips[0].pitchAmount,1);
  assert.equal(p.lyrics,'I sing the first line\nYou sing the next');
  assert.deepEqual(original,fs.readFileSync(path.join(song,p.assets[0].file)));
  await hit('Export song WAV');
  await wait('Download WAV');
  await hear('Play export');
  await hit('Master for streaming');
  await wait('Last master');
  await page.type('#v-guided [aria-label="Artist"]', 'Test singer');
  await hit('Save credits');
  await wait('Saved credits · First song / Test singer');
  await hit('Export WAV, FLAC and MP3');
  await wait('Download MP3');
  await wait('Download FLAC');
  assert.equal((await state(page)).tags.artist, 'Test singer');
  assert.deepEqual(original,fs.readFileSync(path.join(song,p.assets[0].file)));
  await shot('finish');
  assert.deepEqual(br.errors,[]);
  console.log(execFileSync('python3',['-c',`
import wave,glob,array,math
def read(p):
 w=wave.open(p)
 assert w.getsampwidth()==2
 data=array.array('h',w.readframes(w.getnframes()))[::w.getnchannels()]
 assert max(data)>500
 return data,w.getframerate()
for p in ['before-c1.wav','listen-c2.wav','listen-c3.wav']: read(p)
for p,target in [('before-c4.wav',430),('listen-c4.wav',440)]:
 a,s=read(p)
 i=next(i for i,v in enumerate(a) if v>500)+int(.2*s)
 edges=[j for j in range(i,i+int(.7*s)) if a[j-1]<=0<a[j]]
 hz=s*(len(edges)-1)/(edges[-1]-edges[0])
 print(p,hz)
 assert abs(hz-target)<2
w=wave.open(glob.glob('song-*/mix.wav')[0])
print(w.getparams())
assert w.getnframes()>200000 and w.getnchannels()==2 and max(w.readframes(w.getnframes()))>0
`],{cwd:song+'/renders',encoding:'utf8'}));
  await hit('1 Hook');
  const chooser = page.waitForFileChooser();
  await hit('Import WAV');
  await (await chooser).accept([fixture]);
  await wait('Play notes only');
  assert.equal((await state(page)).tracks.length,6);
  await collect();
  assert.deepEqual(br.errors,[]);
  fs.writeFileSync(root+'/guided-report.json',JSON.stringify({ok:true,uiActs:acts},null,2));
} catch (e) {
  await shot('failure').catch(()=>{});
  console.error(await page.evaluate(()=>document.body.innerText.slice(-900)).catch(()=>'')); throw e;
} finally {
  await br?.b.close();
  await srv.stop();
}
