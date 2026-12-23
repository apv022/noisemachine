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

## Isolated hit timing

Run `NM=/tmp/nm node move-hit.mjs` from this directory with the browser setup above. The equivalence suite also runs this check. It synthesizes a two-second stereo WAV and prints a new temporary directory containing the source, the UI and CLI projects, and `measurements.json`. Each measurement is the zero-based peak frame and the frequency in Hz estimated from positive zero crossings over 200 ms. Listen to `cli/renders/{before,early,late}/mix.wav` and `ui/renders/late/mix.wav`.

| Edit at 48 kHz | Peak frame | Time in ms | Tail in Hz |
|---|---:|---:|---:|
| Original | 24000 | 500 | 439.996 |
| −100 ms | 19200 | 400 | 439.996 |
| +75 ms | 27600 | 575 | 439.996 |

The 480–780 ms selection overlaps its destination in both moves. Both channels outside the affected span must match exactly. Inside it, the shifted samples and vacated silence may differ by up to two 24-bit steps because dither follows output time. The later move must survive reopening and produce byte-identical UI and CLI mix and stem WAVs. Moving through either surrounding tone or past an edge must fail without a revision change.

`go test ./internal/render -run TestHitMove` also checks a nonzero source offset, tempo change and disjoint moves. At 44.1 kHz a 101 ms shift rounds to 4454 frames (0.0023 ms short). These tests measure isolated events with quiet cuts. They do not assess clicks on continuous recordings, phase coherence of overlapping sources or general time stretching.


### Guided mode and screen sizes

Run `NM=/tmp/nm node guided.mjs` here. The test prints its temporary folder and saves screenshots, the local project, render files and the UI command log. The first microphone uses the generated hum fixture. A second browser uses a 430 Hz synthetic tone to measure pitch correction in exported preview PCM. It also checks a WAV import, note repair and undo, uninterrupted playback across modes, lyrics, mix, reload and playback of a 24-bit stereo WAV, streaming master, saved credits and the WAV, FLAC and MP3 downloads. See the [walkthrough](../../README.md#a-first-song-in-guided-mode).

Run `NM=/tmp/nm node layout.mjs` for 1440, 1920 and 390 pixel viewports, touch access to track settings and pointer and keyboard piano roll focus and scroll regression tests. On a disposable host with ports 7777 and 7788 initially free, run `NM=/tmp/nm python3 ../../scripts/port-check.py` to test coexistence, fallback, explicit addresses and unchanged saved settings.

Pass `-guided /tmp/songwriting-…/guided-report.json` from the successful run to `go run ./tools/covmatrix` along with the usual reports.

Run `NM=/path/to/noisemachine node projects.mjs` for Projects. It sets a disposable home and config directory, creates a project through the launcher, imports the synthetic hook, renames it, restarts, exports and checks the displayed mix path. It checks an existing external project, removal from Recent, root changes and the equivalent CLI operations. The printed temporary folder holds desktop and phone screenshots.

### Native playback

Use a private PulseAudio session with a dedicated null sink. The test opens
the Mixer, switches to native playback, checks the meter, changes gain,
reloads while playing, stops and switches back to browser playback.

```sh
module=$(pactl load-module module-null-sink sink_name=nm_live rate=48000 channels=2)
NM=/tmp/nm NM_TEST_SINK=nm_live node live.mjs
(cd ../.. && NM_TEST_SINK=nm_live go test -count=1 -run TestPulse -v ./internal/live)
pactl unload-module "$module"
```

Run `NM=/tmp/nm node transform.mjs` from this directory to compare Inspector and CLI pitch, duration and formant edits. This test creates its own tone and checks trim, split, undo, redo, reload and matching exports.
Pass `--comp` to that test to compare Inspector and CLI warp and take-section edits.
Run `NM=/tmp/nm node vocal.mjs` for source pitch, detection, split and merge, note editing, snap, reload, matching renders and reset.
The vocal test also adds a harmony, a double, onset alignment and the pop insert chain.
Run `NM=/tmp/nm node formats.mjs` to export six formats with both types of stem, check measured levels, reimport every mix and verify original bytes after reload.
The formats test sets title and artist and attaches a small screenshot of the test project as cover art before rendering.

Run `NM=/tmp/nm node tests/browser/master.mjs` from the repository root to check mix analysis, balance, style, reference matching and automatic mastering with a project reload in the CLI.

Run `NM=/tmp/nm node tests/browser/transform.mjs --levels` to compare clip level edits, then freeze, reload, unfreeze, join and bounce.

Run `NM=/tmp/nm node tests/browser/ripple.mjs` for sound generation, insert, cut and undo.

Run `NM=/tmp/nm node tests/browser/groups.mjs` for VCA membership, gain and mixer scene recall.

Run `NM=/tmp/nm node tests/browser/launcher.mjs` to exercise launcher rows, native null playback, arrangement return and undo.

Run `NM=/tmp/nm node tests/browser/copies.mjs` for named snapshots, a project copy, a ZIP round trip and render parity.

Run `NM=/tmp/nm node tests/browser/score.mjs` to start a band song, preview the staff, compare MusicXML, export LilyPond and check LRC and SRT timings.

Run `NM=/tmp/nm node tests/browser/instruments.mjs` for synthetic FM voice import, preset selection and audio analysis.

### Finish the two songs

After demo A, demo B and compare have passed, use these same two project folders in that order. The runner works on fresh copies. It requires FFmpeg and FFprobe alongside the browser harness.

```sh
export NM=/tmp/nm
node tests/browser/finish.mjs /tmp/demo-a /tmp/demo-b
```

The browser uses the Inspector and Library forms to change the lead to Wave synth and add D minor and A minor seventh chords. It detects and tunes the overdub, adds a harmony, applies the pop chain and runs Auto master. The CLI performs the same edits. Both paths set a title, artist and PNG cover before rendering WAV, FLAC, MP3 and dry and processed stems. The script reopens each song from the CLI, compares mix bytes, decodes the six mixes to check each sample and checks tags, cover presence, integrated loudness and true peaks. This is an extension of the original demos. Keep heavy builds and other audio tests away from microphone capture and CPU benchmarks.

### Shared song and device checks

With NM set to the test binary, run from the repository root.

```sh
node tests/browser/open-song.mjs
node tests/browser/instruments.mjs
node tests/browser/creative.mjs
node tests/browser/vocal.mjs
node tests/browser/master.mjs
```

The first uses ffprobe and a running project server. It adds bass through the CLI with Arrange open, checks the new clip, exports with and without the part, undoes both changes from the browser and verifies the dry source hash. The other checks exercise level matching, effect response, preset search, pitch dragging and mastering. No external agent account is involved.

### Include feature checks in the coverage matrix

Use a fresh directory for each run. A successful process records the actions still present in the browser log at the end of its UI checks. Reloading the tab can discard earlier actions. A missing entry means these reports supply no evidence. Only the equivalence runner can mark an operation as compared against the CLI.

```sh
export NM_UI_REPORTS="$(mktemp -d)"
for test in transform vocal formats master ripple groups launcher copies score instruments creative banks repair commands open-song; do
  node "tests/browser/$test.mjs" || exit 1
done
node tests/browser/transform.mjs --comp
node tests/browser/transform.mjs --levels
```

Keep the variable set for finish.mjs and, in a dedicated null-sink test environment, live.mjs. Add `-features "$NM_UI_REPORTS"` to the existing covmatrix invocation after all tests finish. The live test requires NM_TEST_SINK and uses its monitor. Never point it at speakers.
