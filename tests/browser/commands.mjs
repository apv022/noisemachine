import assert from 'node:assert/strict';
import fs from 'node:fs';
import { recordUI, nm, nmJSON, serve, browser, step, view, state, click } from './lib.mjs';
const dir = fs.mkdtempSync('/tmp/nm-commands-') + '/song';
await nm(['init', dir]);
const srv = await serve(dir, 8700 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'library');
  await click(page, 'summary', 'Advanced commands');
  const picker = '[aria-label="Advanced command"]';
  await page.select(picker, 'chord.add');
  await page.type('[aria-label="Argument name"]', 'Am7');
  await page.type('[aria-label="Argument start"]', '0');
  await step(page, 'chord', () => click(page, 'button', 'Run chord.add'));
  await page.select(picker, 'chord.list');
  await click(page, 'button', 'Run chord.list');
  await page.waitForFunction(() => [...document.querySelectorAll('pre')].some(x => x.textContent.includes('Am7')));
  assert.deepEqual(errors, []);
  await recordUI(page);
} finally {
  await b.close();
  await srv.stop();
}
assert.ok(JSON.stringify((await nmJSON(dir, 'chord', 'list')).result).includes('Am7'));
console.log('Library command form, readback and CLI passed.');
