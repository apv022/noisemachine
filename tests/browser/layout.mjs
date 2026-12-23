// Regressions for wide screens, touch sizing and focus across roll redraws.
import fs from 'node:fs';
import assert from 'node:assert/strict';
import { nm, nmJSON, serve, browser, view, sleep, step } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-layout-');
console.log(dir);
const project = dir + '/song';
await nm(['init',project]);
const cmd = (...a) => nmJSON(project,...a);
for (const instrument of ['keys','bass','drums','pad','lead']) {
  const t = (await cmd('track','add','--instrument',instrument)).result;
  await cmd('clip','add','--track',t.id,'--start','0','--length','32','--notes',JSON.stringify([
    {pitch:60,start:12,length:1,velocity:.7},{pitch:62,start:13,length:1,velocity:.7},
  ]));
}
const s = await serve(project,8500+Math.floor(Math.random()*100));
const {b,page,errors} = await browser();
try {
  await page.goto(s.url);
  await page.waitForSelector('.nm-clip');
  for (const width of [1280,1440,1920,390]) {
    await page.setViewport({width,height:width===390?844:950,isMobile:width===390,hasTouch:width===390});
    await page.waitForFunction(()=>window.nm?.S.p);
    for (const v of ['arrange','mixer']) {
      await view(page,v);
      await sleep(200);
      await page.screenshot({path:dir+'/'+v+width+'.png'});
      const metrics = await page.evaluate(v=>{
        const pane=document.querySelector('#v-'+v);
        const box=pane.querySelector(v==='arrange'?'.nm-trow':'.nm-strip');
        return [document.documentElement.scrollWidth,box.offsetWidth,pane.clientWidth];
      },v);
      console.log(width,v,metrics);
      assert.ok(metrics[0]<=width);
      if (width >= 1280) assert.ok(await page.$eval(".nm-top", el => el.offsetHeight < 80 && el.scrollWidth <= el.clientWidth));
      if (v === "mixer" && width >= 1280) assert.ok(await page.$eval(".nm-mixer-scroll", el => el.scrollWidth <= el.clientWidth));
      if (v==='arrange') assert.ok(metrics[1]>=metrics[2]-16);
      if (v==='mixer' && width>1000) assert.ok(metrics[1]>150);
    }
    if (width===390) {
      await page.tap('.nm-stripname');
      await page.waitForSelector('#inspector',{visible:true});
      await page.tap('[data-view="inspector"]');
    }
  }
  await page.setViewport({width:1440,height:900});
  await page.waitForFunction(()=>window.nm?.S.p);
  await view(page,'editor');
  await page.waitForSelector('.nm-note');
  await sleep(300);
  const position=()=>page.evaluate(()=>{
    const s=document.querySelector('.nm-roll-scroll');
    return [s.scrollLeft,s.scrollTop,document.activeElement.dataset.id];
  });
  await page.evaluate(()=>{
    const s=document.querySelector('.nm-roll-scroll');
    s.scrollTop=460;
    s.scrollLeft=800;
  });
  await sleep(150);
  const before=await position();
  assert.ok(before[0]>0 && before[1]>0);
  await page.click('.nm-note[data-id="n1"]');
  await sleep(200);
  assert.deepEqual(await position(),[before[0],before[1],'n1']);
  await page.keyboard.press('Tab');
  await page.keyboard.press('Enter');
  await sleep(180);
  assert.deepEqual(await position(),[before[0],before[1],'n2']);
  assert.ok(await page.$('.nm-note[data-id="n2"][data-picked="true"]'));
  await step(page,'transpose selected note',()=>page.keyboard.press('ArrowUp'));
  assert.deepEqual(await position(),[before[0],before[1],'n2']);
  await page.screenshot({path:dir+'/selection.png'});
  console.log('scroll and focus',await position());
  assert.deepEqual(errors,[]);
} finally {await b.close();await s.stop();}
