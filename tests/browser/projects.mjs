// Real loopback launcher and a disposable home. No user settings or recordings.
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import fs from 'node:fs';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { NM, nm, browser, view, click, state } from './lib.mjs';

const home = fs.mkdtempSync('/tmp/nm-projects-');
console.log(home);
const opts = {cwd:home,env:{...process.env,HOME:home,XDG_CONFIG_HOME:home+'/config',NOISEMACHINE_PROJECT:''}};
const cli = async (...args) => JSON.parse(await nm(['projects',...args],opts));
const dir = home+'/Projects/Noise Machine/Solo';
const ext = home+'/Existing';
const {b,page,errors} = await browser({width:1440,height:900});
let proc;
async function start(){
  proc = spawn(NM,['serve','--addr','127.0.0.1:0','--no-open'],opts);
  proc.stderr.pipe(process.stderr);
  const [data] = await once(proc.stdout,'data');
  await page.goto(data.toString().match(/http:\S+/)[0]);
  await page.waitForSelector('#root option');
}
async function stop(){
  const done = once(proc,'close');
  proc.kill('SIGINT');
  await done;
  proc = null;
}
async function enter(sel){
  await Promise.all([page.waitForNavigation(),page.click(sel)]);
  await page.waitForFunction(()=>window.nm?.S.p);
}
async function back(){
  await Promise.all([page.waitForNavigation(),page.click('.nm-tabs a')]);
  await page.waitForSelector('article');
}
const text = t => page.waitForFunction(s=>document.body.innerText.includes(s),{},t);
try {
  await start();
  await text(home+'/Projects/Noise Machine');
  await page.type('#name','Solo');
  await enter('#create button');
  await view(page,'guided');
  const pick = page.waitForFileChooser();
  await click(page,'#v-guided button','Import WAV');
  await (await pick).accept([fileURLToPath(new URL('../../testdata/hum-hook.wav',import.meta.url))]);
  await text('Play notes only');
  const asset = dir+'/'+(await state(page)).assets[0].file;
  const original = fs.readFileSync(asset);
  await back();
  page._nextPrompt='First song';
  await click(page,'article button','Rename');
  await text('First song');
  await stop();
  await start();
  await enter('article button');
  assert.equal((await state(page)).name,'First song');
  await view(page,'guided');
  await click(page,'#v-guided button','8 Finish');
  await click(page,'#v-guided button','Export song WAV');
  await text('Download WAV');
  await back();
  await text('/mix.wav');
  const mix = (await cli('inspect',dir)).Mixes[0];
  await text(mix);
  assert.ok(fs.statSync(mix).size>100000);
  console.log(mix);
  await page.screenshot({path:home+'/projects.png'});
  await click(page,'article button','Remove from recent');
  await text('In this folder');
  assert.deepEqual(fs.readFileSync(asset),original);
  await nm(['init',ext],opts);
  const external = fs.readFileSync(ext+'/project.json');
  await cli('add',ext);
  await page.setViewport({width:390,height:844,isMobile:true,hasTouch:true});
  await page.reload();
  await text(ext);
  await page.screenshot({path:home+'/phone.png',fullPage:true});
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=390));
  await enter('article button');
  assert.equal((await state(page)).name,'Existing');
  await back();
  await click(page,'article button','Remove from recent');
  await text('In this folder');
  assert.deepEqual(external,fs.readFileSync(ext+'/project.json'));
  await cli('root',home+'/Other');
  await cli('create','Second');
  await page.reload();
  await text('Second');
  await page.select('#root',home+'/Projects/Noise Machine');
  await text('First song');
  await stop();
  await cli('rename',dir,'Final');
  assert.equal((await cli('list')).projects.find(p=>p.Folder===dir).Name,'Final');
  assert.deepEqual(original,fs.readFileSync(asset));
  assert.deepEqual(errors,[]);
  console.log('Projects passed');
} catch(e) {
  console.log(await page.evaluate(()=>document.body.innerText.slice(0,600)));
  throw e;
} finally { if(proc) await stop(); await b.close(); }
