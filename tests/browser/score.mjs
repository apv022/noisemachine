import assert from 'node:assert/strict';
import fs from 'node:fs';
import { recordUI, nm, nmJSON, serve, browser, click, step, view, state, sleep, selectInspector } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-score-') + '/song';
await nm(['init', dir]);
const srv = await serve(dir, 8650 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'library');
  await step(page, 'starter', () => click(page, '#starters button', 'band'));
  assert.equal((await state(page)).tracks.length, 4);
  await view(page, 'arrange');
  await selectInspector(page, 'track', 't3');
  await page.click('#score-tools summary');
  await click(page, '#score-tools button', 'View score');
  await page.waitForSelector('#score svg ellipse');
  await click(page, '#score button', 'Close');
  for (const [label, ext] of [['MusicXML', 'musicxml'], ['LilyPond', 'ly']]) {
    await page.$eval('#score-tools', el => { el.open = true; });
    await click(page, '#score-tools button', label);
    const path = dir + '/renders/t3.' + ext;
    for (let i = 0; i < 100 && !fs.existsSync(path); i++) await sleep(40);
    assert.ok(fs.statSync(path).size > 80);
    await sleep(100);
  }
  await view(page, 'export');
  await page.click('#timed-lyrics summary');
  await page.type('#timed-lyrics textarea', '0 First line\n4 Second line');
  await step(page, 'timing', () => click(page, '#timed-lyrics button', 'Save timing'));
  for (const ext of ['lrc', 'srt']) {
    await page.$eval('#timed-lyrics', el => { el.open = true; });
    await click(page, '#timed-lyrics button', ext.toUpperCase());
    const path = dir + '/renders/lyrics.' + ext;
    for (let i = 0; i < 100 && !fs.existsSync(path); i++) await sleep(40);
    assert.ok(fs.readFileSync(path, 'utf8').includes(ext === 'lrc' ? '[00:01.88]Second line' : '00:00:01,875'));
  }
  assert.deepEqual(errors, []);
  await recordUI(page);
} finally {
  await b.close();
  await srv.stop();
}
await nmJSON(dir, 'score', 'export', '--track', 't3', '--format', 'musicxml', '--name', 'keys');
assert.ok(fs.readFileSync(dir + '/renders/keys.musicxml').equals(fs.readFileSync(dir + '/renders/t3.musicxml')));
console.log('Starter, SVG score, MusicXML and LilyPond passed.');
