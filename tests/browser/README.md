# Browser tests (test-only)

These scripts drive the real web UI in headless Chromium. They are **not part of the app**: Noise Machine itself has no Node dependency and never uses this Chromium. Node and the two npm packages exist only to run these tests.

| Package | Version | License | Why |
|---|---|---|---|
| puppeteer-core | 26.2.0 | Apache-2.0 | drives the browser over the DevTools protocol |
| @sparticuz/chromium | 158.0.1 | MIT (bundles Chromium, BSD-3-Clause and others) | a self-contained headless Chromium where no system browser can be installed |

## Setup

```sh
cd tests/browser
npm install                       # installs the two pinned packages into tests/browser/node_modules (git-ignored)
node -e "import('@sparticuz/chromium').then(async m => console.log(await m.default.executablePath()))"
#   prints the extracted binary, /tmp/chromium; set CHROME=... to use another Chromium
go build -o /tmp/nm ../../cmd/noisemachine
```

The scripts import `puppeteer-core` by package name, so `node_modules` must be next to them, or symlinked there.

## Scripts

All take `NM=/path/to/noisemachine`. Each starts its own `serve` on a random loopback port and writes its report as JSON.

| Script | What it checks | Report |
|---|---|---|
| `demo-a.mjs [DIR]` | Acceptance demo A: the demo B song made only through UI controls. Hum a hook through the browser's microphone path, fix a note by ear, change the instrument, drums and bass, overdub, two sections, automation, mix, save, reload and export with stems. Also measures hum-to-notes, play-to-sound, drift and export time. | `DIR/demo-a-report.json` |
| `compare.mjs [A_DIR] [B_DIR]` | Runs demo B unless `B_DIR` already holds an export, then compares the two songs. | `A_DIR/compare-report.json` |
| `equivalence.mjs` | Editing operations run through the real UI control on one copy of a project and through the CLI on another, with normalized project state compared after each. Compares MIDI, mix PCM, dry and processed stems, and original WAV bytes. A separate render with pitch correction disabled must change the PCM and preserve the frame count. | `/tmp/nm-equiv/equivalence-report.json` |
| `smoke.mjs` | Live updates from a second client, stale revisions, refused edits, keyboard shortcuts, simulated Web MIDI step input, the 390×844 touch layout, and a 20-track, 480-clip project under UI load. | `/tmp/nm-smoke/smoke-report.json` |

## The microphone in demo A

The hummed take and the overdub go through the real browser capture path: getUserMedia → AudioWorklet → WAV upload → transcription. Chromium's `--use-file-for-fake-audio-capture` feeds that path from a fixture WAV padded with leading silence. This tests the capture pipeline end to end, but **it is not a real microphone**; real devices are listed as unverified in the main README.

## Tolerances in compare.mjs

Demo A and demo B make the same song, but the browser take passes through the fake capture device, so its start and length differ slightly.

| Check | Tolerance |
|---|---|
| Clip start positions | 60 ms |
| Transcribed hook: pitches | identical |
| Transcribed hook: onsets relative to the first note | 40 ms |
| Drums and Bass stems, dry and processed (no recorded audio in them) | residual ≤ −60 dB (they come out bit-identical) |
| Stems with recorded audio or the hook (Hook, Space, overdub) | loudness within 1.5 LU |
| Mix loudness | within 1 LU |
| Lengths of the mix and every stem | within 1% |
| Clipped samples in either mix | none |
| MIDI notes in the export | the same count |
