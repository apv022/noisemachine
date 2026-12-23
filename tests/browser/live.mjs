// Use a dedicated PulseAudio null sink as the default, never physical speakers.
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { recordUI, browser, nm, serve, view, state } from './lib.mjs';

if (!process.env.NM_TEST_SINK) throw new Error('Set NM_TEST_SINK to a dedicated PulseAudio null sink');
process.env.PULSE_SINK = process.env.NM_TEST_SINK;
const dir = fs.mkdtempSync('/tmp/nm-live-') + '/song';
await nm(['init', dir]);
const cli = async (...args) => JSON.parse(await nm(['--json', '-C', dir, ...args])).result;
await cli('track', 'add', '--instrument', 'keys');
await cli('chord', 'add', '--name', 'Am7', '--start', '0', '--length', '16');
await cli('chord', 'to-clip', '--track', 't1', '--style', 'arpeggio');
await cli('track', 'add', '--kind', 'audio', '--name', 'Loopback');
await cli('track', 'set', '--track', 't2', '--armed', '--monitor', 'off');
await cli('track', 'set', '--track', 't1', '--armed');
await cli('loop', 'set', '--enabled', 'true');
const srv = await serve(dir, 7850 + Math.floor(Math.random() * 100));
try {
  const { b, page, errors } = await browser({});
  try {
    await page.evaluateOnNewDocument(() => {
      window.keyboard = { id: 'keys', name: 'Test keyboard' };
      Object.defineProperty(navigator, 'requestMIDIAccess', { value: async () => ({ inputs: new Map([['keys', window.keyboard]]) }) });
    });
    await page.goto(srv.url);
    await page.waitForFunction(() => window.nm?.S.p);
    await view(page, 'mixer');
    await page.click('#live-output');
    await page.waitForFunction(() => window.nm.S.live?.open);
    const device = (await cli('audio', 'status')).device;
    assert.equal(device.backend, 'pulse');
    assert.equal(device.outPeriod, 256);
    await page.click('#btn-play');
    await page.waitForFunction(() => window.nm.S.live?.playing && window.nm.S.live.beat > 0 &&
      Number(document.querySelector('.nm-meter').getAttribute('aria-valuenow')) > -60);
    const revision = (await state(page)).revision;
    await page.waitForFunction(() => window.nm.S.live.renderLoad > 0 && document.getElementById('render-load').textContent.startsWith('DSP'));
    await page.$eval('.nm-fader', el => {
      el.value = -60;
      el.dispatchEvent(new Event('input'));
    });
    await page.waitForFunction(() => window.__nmActs.some(([ui,cmd,ok]) => ui === 'mixer:preview' && cmd === 'live.control' && ok));
    assert.equal((await cli('state','get')).revision, revision);
    await page.$eval('.nm-fader', el => {
      el.value = window.nm.S.p.tracks[0].gain;
      el.dispatchEvent(new Event('pointercancel'));
    });
    await page.waitForFunction(() => window.__nmActs.filter(([ui,,ok]) => ui === 'mixer:preview' && ok).length >= 2);
    await page.focus('.nm-fader');
    await page.keyboard.press('ArrowDown');
    await page.waitForFunction(r => window.nm.S.live?.revision > r && window.nm.S.live.playing, {}, revision);
    assert.equal((await cli('state','get')).revision, revision + 1);
    await page.reload();
    await page.waitForFunction(() => window.nm?.S.live?.playing);
    await view(page, 'mixer');
    await page.click('#btn-stop');
    await page.waitForFunction(() => !window.nm.S.live.playing);
    await page.click('#live-output');
    await page.waitForFunction(() => !window.nm.S.live);
    assert.equal((await cli('audio', 'status')).open, false);
    const monitor = 'pulse:' + process.env.NM_TEST_SINK + '.monitor';
    await page.waitForFunction(id => Array.from(document.querySelector('#live-input').options).some(o => o.value === id), {}, monitor);
    await page.select('#live-input', monitor);
    await page.click('#live-output');
    await page.waitForFunction(() => window.nm.S.live?.device.hasIn);
    await page.evaluate(() => [...document.querySelectorAll('button')].find(b => b.textContent === 'MIDI in').click());
    await page.waitForFunction(() => !!window.keyboard.onmidimessage);
    await page.click('#live-record');
    await page.waitForFunction(() => window.nm.S.live?.countingIn);
    await page.waitForFunction(() => window.nm.S.live?.recording && !window.nm.S.live.countingIn && window.nm.S.live.beat > 1);
    await page.evaluate(() => window.keyboard.onmidimessage({ data: [144, 79, 100] }));
    await page.waitForFunction(() => window.nm.S.live.beat > 2);
    await page.evaluate(() => window.keyboard.onmidimessage({ data: [128, 79, 0] }));
    await page.waitForFunction(() => window.nm.S.live.beat > 2.5);
    await page.click('#live-record');
    await page.waitForFunction(() => window.nm.S.p.tracks[1].clips.length > 0);
    const take = (await state(page)).tracks[1].clips[0];
    assert.ok(take.offset > 1.9 && take.length > 0);
    await page.click('#live-output');
    await page.waitForFunction(() => !window.nm.S.live);
    await page.reload();
    await page.waitForFunction(() => window.nm?.S.p?.tracks[1].clips.length > 0);
    assert.equal((await state(page)).tracks[1].clips[0].asset, take.asset);
    const midi = (await state(page)).tracks[0].clips.find(c => c.notes.length === 1);
    assert.ok(midi && midi.notes[0].pitch === 79 && midi.notes[0].length > 0 && midi.notes[0].length < 1.5);
    console.log('Armed recording and count-in survived reload', take.id, take.asset);
    assert.deepEqual(errors, []);
    await recordUI(page);
    console.log('Live playback, meter, edit, reconnect, stop and return to browser passed');
  } finally {
    await b.close();
  }
} finally {
  await srv.stop();
}
