# Handoff: finish the studio build

Written 22 December 2026, when the build moved from Claude to Codex. Everything needed to continue is in this repo. Read this page, then the part of [handoff/lanes.md](handoff/lanes.md) for whatever you work on next.

## Start here

Run [Set up](#set-up) on a fresh clone. For a quick agent check use [Headless song acceptance](#headless-song-acceptance). For the two complete songs use [Final song checks](#final-song-checks). All seven saved branches have been integrated. The branch table and merge order below are historical.

**Next work.** Follow the [lane limits](handoff/lanes.md) and [feature rows](features/README.md) for the remaining analysis and screen work. Test microphone, sound card and keyboard on APV's laptop only. Do not deploy Pages or publish binaries as part of verification.

### Studio status

Merged into master in order: `wip/seq`, `wip/inst`, `wip/export`, `wip/dyn`. The live branch is integrated too. Mixer → Use live output drives the native player. See [Live playback](../README.md#live-playback-on-linux). Item 3 now has [armed audio recording](../README.md#record-through-the-live-player), input monitoring, count-in, punch, loop takes and recovery. Armed instruments capture Web MIDI notes alongside audio or with output alone. Space and vocal effects are integrated. The synthetic live input test covers monitoring through autotune. Check with a real microphone and headphones when available.

Item 5 meets its synthetic tuning checks. Guided and clip tuning use overlapping windows without the old 10 and 60 second limits. Clip Inspector and clip.set now support independent duration, pitch and formants. Run tests/browser/transform.mjs for CLI and UI parity. Warp markers and comp sections are in the Inspector, warp.set and clip.comp. Run the transform test again with --comp. Vocal notes now covers detection, the source pitch curve, note edits, snap, split, merge and reset. Run tests/browser/vocal.mjs for the two entry points. The vocal test also exercises harmony, doubles, ordered onset alignment and editable insert chains.

Item 6 meets the six-format demo checks. Native import and multi-format export are connected. tests/browser/formats.mjs checks six mixes, twelve stems, reimport, reload and CLI analysis. Project metadata and cover art are wired through Export and tags.get/set/clear/cover/check. Named ranges, four editable starting presets, fades, padding, silence trim and checksums are available. Browser section and CLI marker WAVs matched byte for byte.

Item 7 has mix.auto, master.analyze/chain/auto/reference/match under Export → Mastering. Mixer → Effect chains saves, applies and removes project chains. Export → Mastering → Meter history shows rendered loudness and stereo snapshots. The live mixer still uses native peak and RMS readings.

Item 8 now has commands across the listed areas. See the matrix for the remaining limits. Run tests/browser/transform.mjs --levels for clip envelopes, channel modes, normalization, crossfades, freeze, bounce and join. Arrange → Ripple inserts or cuts time across the song. Track Inspector → Generate sound adds signal clips. Test both via tests/browser/ripple.mjs. Mixer → Groups and scenes, channel input controls and automation curves are connected. Run tests/browser/groups.mjs. Arrange → Launcher saves clip rows, loops them on live output and writes copies to the timeline. Test with tests/browser/launcher.mjs using the native null backend. Library → Snapshots and copies supports named undoable recalls, save as, archive and extraction into fresh folders. tests/browser/copies.mjs verifies the restored renders. Library has four playable templates, instrument Inspector has a score preview and MusicXML/LilyPond export, Export has timed lyrics. Run tests/browser/score.mjs. Notation is single-staff and constant-meter. The LilyPond executable was unavailable for engraving checks.

Item 9 starts with 32 FM algorithm tests, twelve patches and .syx import via Library and fm.import. Run tests/browser/instruments.mjs. The FM triad test measured 2.31 dB RMS spread. Ten additional instruments offer 200 presets. TestStudioLevels measures the same triad over 1.2 seconds. RMS spread was 0.10 dB and peak below 0.80. Those numbers do not guarantee equal perceived loudness on other material. Studio drum kit has seven styles and separate outputs, tested with a muted kick bus. Sampler zones now handle layers and release samples. Library → Import Scala scale or tuning.set --scl "$(cat scale.scl)" sets the project tuning. Pass --reset to return to equal temperament. Library → Import sample bank and Slice call sampler.import and sampler.slice. Run tests/browser/banks.mjs with Python 3 to compare generated banks and slices against CLI. See the [instrument lane](handoff/lanes.md) for format limits. Inspector → Match preset levels or instrument.set / track.add --match-level loads measured pre-insert trim. TestLibraryLevels measured 239 factory patches at −27 LUFS with a worst peak of −2.94 dBTP (48 kHz, 1.2 s, velocity .85, C major triad, C2 bass, eight drum hits, fixed sampler fixture). Real songs, separate kit outputs and user samples will vary. Reload reverse sampler presets to enable the corrected end position. Existing saves retain legacy playback. See [lanes](handoff/lanes.md) for workflow extensions.

Item 10. Pitch and voice includes delay-head shifting, an eight-band vocoder with optional carrier input, a vowel filter and resonators. Grain hold captures delay history. Try talkbox with speech and a guitar key, spectralfreeze or spectralblur. Search Inspector presets by name or tag, or use preset list --search ambient. TestFactoryEffects checks 86 effect presets for parameter bounds and audible output. Run tests/browser/creative.mjs and the shared TestSpace tests.

Item 10. Rhythmic inserts and lo-fi effects use the standard fx.add path. TestRhythmFX checks exact gate, repeat, stutter, reverse and bit reduction behavior.

Item 10. Amp and pedals includes four amp and cabinet chains, oversampled drive, manual and envelope wah. Inspector supports impulse and key inputs. Library Tune meter (asset.tuner) reads a recorded sustained note, not live hardware.

Library imports .nam files. Use an Amp model insert and select its model slot. Mono Linear, LSTM, classic WaveNet and ConvNet run at matching rates. Run tests/browser/creative.mjs and TestAmpModels. See the [reference check](handoff/lanes.md#amp-reference).

Item 11. Audio Inspector → Levels → Repair audio scans the entire source. Declip applies to this clip. Learn noise and Auto repair add track inserts. See tests/browser/repair.mjs.

Library → Separate adds four muted tracks or a karaoke track. Estimates use spectral masks. Centered instruments can leak into vocals. TestReconstruction measured a maximum absolute error of 7.45e-9 for the sum of all four estimates on synthetic stereo.

Library → Musical analysis covers the first two minutes. Synthetic A minor and six 120 BPM hits passed at both sample rates. Expect half-time ambiguity and imperfect separation of real beatbox sounds.

Item 12. Library → Advanced commands adds manifest-driven forms for 52 operations. tests/browser/commands.mjs adds and reads a chord. The matrix checks static bindings, not runtime equivalence for every command. Guided, Vocal, Master, transport, meter, native preview and device changes are described under [screens](#the-screens).

Item 13. See the [README](../README.md) for desktop, install and doctor. Chromium on Xvfb opened a disposable song, accepted CLI project.info, then Ctrl-W closed the window and server. Tested install only under a temporary XDG_DATA_HOME. No GTK/WebKit host, physical desktop or default menu verification.

The binary links the vendored LAME encoder. Review [distribution requirements](DISTRIBUTION.md) before any distribution.

### Final song checks

On December 23 the Debian run passed vet, formatting, Go tests, virtual capture, layout, projects, move-hit, 17 smoke checks and 80 browser/CLI comparisons. All 12 baseline demo B WAVs matched. The current [matrix](coverage.md) has bindings for 222 commands, runtime browser evidence for 143 and operation-by-operation equality checks for 50 distinct commands. The 19 successful feature reports include 3 transform variants, finish, open-song and the native browser test. Generate them using [the browser test instructions](../tests/browser/README.md#include-feature-checks-in-the-coverage-matrix).

The UI kit update initially made the Swing slider 28 px high. Touch ranges now have a 36 px minimum. The unchanged smoke threshold passed on rerun. The 1280 px test now also checks that the five-track mixer and master fit side by side.

The initial fake microphone run during the Ubuntu build and multiple exports measured an incorrect Guided input and 78.8 ms worst hook onset error. Rerunning separately without changing thresholds measured 429.99 Hz before correction, 439.81 Hz after, and 29.7 ms worst relative hook error (40 ms limit).

After browser setup run from the repository root with fresh output folders. The finishing step requires FFmpeg and FFprobe.

```sh
export NM=/tmp/nm
go build -o "$NM" ./cmd/noisemachine
base="$(mktemp -d)"
scripts/demo-b.sh "$base/b"
cd tests/browser
node demo-a.mjs "$base/a"
node compare.mjs "$base/a" "$base/b"
node finish.mjs "$base/a" "$base/b"
```

The last test prints the root containing ui and cli project copies. It switches the lead to Wave synth, writes Dm and Am7, detects and snaps the overdub, adds harmony and a pop chain, masters to streaming, sets title, artist and PNG art, and exports mixes plus dry and processed stems. All six decoded mixes were finite and below full scale. FFprobe found the tags and cover. Reopening and re-exporting gave identical mix bytes within each path. The latest Debian comparison found 118 MIDI notes per song and a worst relative onset difference of 26.3 ms. The two finished WAVs differed by 0.001 LU.

| Path | Format | LUFS | dBTP |
|---|---|---:|---:|
| Browser | WAV, FLAC | −14.007 | −1.83 |
| CLI | WAV, FLAC | −14.008 | −1.72 |
| Browser | MP3 | −14.195 | −1.96 |
| CLI | MP3 | −14.195 | −2.27 |

The browser uses a synthetic microphone. The final 60-second native audio stress check used a separate 20-track fixture. At 256 frames, 300 edits added no underruns after warmup. In repeated tests with four PulseAudio device periods we saw intermittent offsets above 1 ms and a missing click. After pairing fresh input/output clocks, using a median mapping over the capture window and requesting six PulseAudio device periods for small-block duplex streams, all 50 virtual clicks in ten consecutive TestPulseClick runs passed. The largest absolute offset was 20 frames (0.417 ms at 48 kHz). The device period stayed at 256 frames. More buffering can increase monitoring latency. Neither test demonstrates real-world monitoring latency or sound quality.

### Headless song acceptance

From the repository root with Python 3.8+, FFmpeg and FFprobe installed, run

```sh
go build -o /tmp/nm ./cmd/noisemachine
/tmp/nm --json capabilities
/tmp/nm --json schema vocal.snap
NM=/tmp/nm python3 scripts/agent-check.py
```

The script prints the new project path first. It uses the command manifest and checks required and allowed argument names against the public schemas. It uses the CLI's stdin adapter for the CC0 hum, reads IDs from state.get, raises one note two semitones, detects and snaps the vocal, adds delay, duplicates a section, mixes, pans and masters. It verifies a tag change and undo before exporting. No project file edits or browser interaction. On Debian 13 the latest run discovered 222 commands and exercised 15 schemas. FFprobe read Night tram by Lantern from all three mixes and FFmpeg measured −14.0 LUFS and −6.4 dBTP for WAV, FLAC and MP3.

Browser microphone permission, Web MIDI device selection, view navigation and local browser monitoring depend on the browser. Headless callers can supply WAV on stdin, use record.capture or the native transport and send live.note. Native monitoring uses the server machine. See [coverage](coverage.md) for CLI/API-only routes and tested equivalences. An empty evidence cell means the generator has no corresponding run, even when a separate feature test exists.

### Open studio and CLI acceptance

With a test Chromium and ffprobe, run `NM=/tmp/nm node tests/browser/open-song.mjs`. The test imports the CC0 hum, opens Arrange, checks server-only audio status, adds a bass track and notes through the CLI without --local, waits for the clip to appear without refreshing and exports stereo PCM. Undo in the browser removes the clip and changes the rendered WAV, then removes the track and restores both original tracks. The dry SHA-256 stayed 62bdc400d8449c2fd2e60de1f8c358bc33a959ecf6287c530413bc46bd1a97a8. Backed WAV SHA-256 was 41e36a3c94135b09f8a7290ca3794b11d8cc5b234ebb9853211b0b9f0015c966. The isolated environment has no installed Raygent or scoped Coder route. Verify that separate integration on the user's machine.

### Ubuntu 24.04 container

A fresh ubuntu:24.04 image with Go 1.27.5 mounted read-only and gcc, g++, libc6-dev installed built the CLI with GOPROXY=off, GOSUMDB=off and GOFLAGS=-buildvcs=false. The CLI transcribed the hum, mastered the song, set tags and exported WAV, FLAC and MP3 before Python or FFmpeg was installed. The first concurrent suite run during exports measured 9.6% CPU for convolution against the 6% test limit. A fresh container with `go test -p 1 ./...` passed the suite with unchanged limits. Python 3 was installed afterwards for demo B. All 12 generated WAVs matched the baseline hashes.

With the test tools installed and only loopback networking enabled, the Ubuntu rerun at 887fab9 passed vet, the serial Go suite, both agent checks above and Guided through three-format download. Both agent checks reproduced the Debian tags, levels and open-song hashes. The songs matched on 118 MIDI notes with a worst relative onset difference of 16.3 ms. FFmpeg measured −14.004 LUFS and −1.76 dBTP for browser WAV and FLAC, −14.008 LUFS and −1.72 dBTP for CLI WAV and FLAC. MP3 measured −14.189 LUFS and −1.96 dBTP in the browser path and −14.195 LUFS and −2.27 dBTP via CLI. All six passed decoding, clipping, metadata, art and byte-identical re-export checks.

During exports and the Go suite the 20-track virtual PulseAudio test failed with two underruns and 770 silent frames. The isolated 60-second rerun at 256 frames passed all 300 edits with zero underruns. Five loopback clicks landed within one frame at 48 kHz. Browser recording, count-in, reload, meters, live edits, reconnect and return to browser playback passed. Avoid heavy background work while recording. Xvfb desktop verification ran on Debian only.

### Latest verification

On disposable copies of both demo songs, `master auto` followed by an ordinary WAV export measured −14.0 LUFS and −4.6 dB true peak independently with FFmpeg ebur128. The browser test in tests/browser/master.mjs matches a −16 LUFS generated reference, then reaches −14 LUFS and verifies the result via CLI. The effects are editable and undoable. A reference match uses two broad shelves and a limiter. It does not match detailed spectra or dynamics.

The seven saved lanes are integrated. Space was squashed to leave out an old executable. The browser and CLI tests cover the new editing paths on Linux with generated signals. Per-note snap took a 430 Hz tone to 439.78 Hz. A separate full-clip correction test at 61 seconds measured 439.80 Hz. The 14 vocal chains rendered the synthetic singer without clipping. These are signal checks. Listen on a real system before judging the sound. A clean Ubuntu container and Xvfb were tested separately. Physical devices and a real Ubuntu desktop remain unverified.

### Integration checks

Go 1.27.5 on Debian 13, with the repository's pinned headless Chromium and PulseAudio. After each of the first four merges, I ran vet, gofmt, Go tests, capture-check, the five setup browser scripts, UI/CLI equivalence and both demos with compare. Each time, all 12 WAV files under the CLI demo's renders directory matched the a396eb1 build byte for byte. Run the timing-sensitive tests away from other heavy jobs. During setup, concurrent runs exceeded the large-song edit and fake microphone tolerances. The same checks passed with less contention and unchanged thresholds.

Additional CLI checks used an Am7 chord converted to an arpeggio, both new synths and a comp2/truepeak chain. Undoing both inserts restored the exact original mix. See the Ubuntu results above for browser and CLI checks with virtual devices.

### Acceptance on APV’s laptop

Build locally and open a disposable demo from the repo root after setup.

```sh
go build -o /tmp/nm ./cmd/noisemachine
song="$(mktemp -d)/song"
NM=/tmp/nm scripts/demo-b.sh "$song"
/tmp/nm desktop -C "$song"
```

Check desktop launch, close and menu integration. Test Guided with the browser microphone, then Mixer with headphones, a real input and a MIDI keyboard. Listen for dropouts and measure monitoring delay. For the separate Raygent check, keep the disposable song open and scope the agent to that project. Have it use the server-backed CLI with `-C "$song"` and no `--local` to add backing and render a WAV. Check the visible clip, browser undo and unchanged dry source as in open-song.mjs.

### Where audio runs

Opening Mixer asks audio.devices for optional PulseAudio inputs. With no daemon the picker reports that input is unavailable, and browser playback stays usable. Explicit discovery retains its errors unless you pass --optional. A clean Ubuntu Guided run initially got HTTP 400 while opening Settings without a daemon. The rerun after this fix completed through three-format download, measuring 429.99 Hz before correction and 439.80 Hz after.

Guided hum capture uses the microphone permission and audio input of the browser running the page. Mixer → Use live output opens the audio device on the machine running the project server. Selecting a Mixer capture device also selects an input on that server. Opening a remote server in a laptop browser does not route native monitoring to the laptop. For physical tests, build and serve locally on APV’s laptop, use headphones and start at low volume. Do not test physical monitoring on Homelab.

### Native transport checks

The combined player passed the offline build, Go tests and CLI demo with only loopback up. All 12 offline demo WAVs were byte-identical to a396eb1. Native playback adds a vendored Go WebSocket dependency and a local miniaudio PulseAudio buffering patch. See THIRD_PARTY.md.

The PulseAudio null sink at 48 kHz and 256 frames passed the 20-track test with 300 edits in 60 seconds and no added underruns. The test starts counting after three seconds of warmup. The playback queue is 12 periods, five with capture. The first shorter queues dropped samples under load here. The loopback test uses a clock reading after the returned click reaches the capture ring. See the repeated loopback measurements above. This measures residual timing after compensation on the virtual monitor path. A separate CLI recording captured four metronome peaks within 21 frames of the grid after skipping the count-in. A browser recording survived reload. Killing a disposable server after 2.5 s left a recoverable WAV with about two seconds of audio. Recovery uses raw time, not the punch map. No physical listening test was performed. See [the test commands](../tests/browser/README.md#native-playback).

## What the owner wants

APV wants one app that covers the whole path: hum something, turn it into notes, build a beat, arrange, record vocals, tune and treat them, mix, master, and export a tagged file. Two moments matter most to them: humming a rough idea and having every sound and effect at hand, and recording a vocal, treating it with autotune and effects, and dropping it into the track.

Decisions they made:

- Take the features of the best open-source studio apps, as many apps as the path needs, and build them into this one. Skip anything that relies on a cloud.
- Study how those apps do it, including the system settings they use.
- Linux only, and it must run on Ubuntu. No Windows, macOS or mobile work.
- It should look good, based on their UI kit, [apv022/ui-kit](https://github.com/apv022/ui-kit). A browser front end is not required; Qt or anything else is allowed.
- Few dependencies. Vendor them where possible.
- Effects are built in, not plugins.
- Test your own work, and install trustworthy software on your own machine to do it.
- Commit under their identity with no AI co-author lines. No releases or tags unless they ask.

APV chose [GPL-3.0-only](../LICENSE) for APV-owned Noise Machine code. Preserve the vendored licences and CC0 fixtures. The site still describes the former unlicensed state. Update it only with separate authorization for a Pages deployment.

## Why it is built this way

- **Go core and web UI kept.** The app was already a tested single binary with one command layer behind the UI, the CLI and agents. The UI kit is HTML and CSS, so a web UI is the direct way to match it. The plan is to show it in its own desktop window through WebKitGTK rather than rewrite it in Qt.
- **One engine.** `internal/render.Stream` makes audio block by block. Export and live playback both use it, so what you hear is what you export.
- **cgo only for vendored audio libraries.** Device access, MP3, Opus, Vorbis and RNNoise are C. Everything else is Go. Building needs `gcc` and `g++` and nothing else.
- **Everything is a command.** Each operation is a `core.Command`. The CLI, the HTTP API and the UI get it from the same manifest.

## What changed

On `master` at handoff:

| Commit | Change |
|---|---|
| `f836385` | The feature matrix: 229 features of the reference apps, with status |
| `a396eb1` | The renderer became a block engine. Edits hand over running voices and effect state, tracks run in dependency order so sidechains work, every path is latency compensated, live notes and live audio input exist. The project format gained the fields the studio features need. New commands: `file.import`, `fx.asset`, `fx.data`, `fx.sidechain`, `instrument.asset`, `instrument.data`, `mod.add/set/remove` |

Old songs render bit-identical to the version before the build. That was checked with `scripts/demo-b.sh` on `master` and on `master` plus all seven branches.

At handoff, seven areas were being built side by side, each on its own branch, when the work was stopped. All of it was saved. Nothing was lost.

| Branch | Area | State when saved |
|---|---|---|
| `wip/seq` | Note tools, note effects, grooves, chords, patterns, fast edits | Builds, all tests pass. 38 new commands. About half the area is done |
| `wip/inst` | Wave synth, FM synth | Builds, all tests pass. The wave synth is finished; `fm6` has no tests of its own |
| `wip/export` | File formats, dither, loudness meter | Builds, all tests pass. Not connected to import or export yet |
| `wip/dyn` | 24 dynamics, EQ, colour and mastering effects | Builds, all tests pass. Mastering commands and meters not started |
| `wip/space` | 24 reverb, delay and modulation effects | Builds. One test fails: `TestWideningEffects` |
| `wip/vocal` | Autotune, harmoniser, repair effects | Builds. Five repair tests fail. Autotune and harmoniser pass |
| `wip/live` | Sound devices, live player, recording | Does not build: `meterTap` is used in `internal/live/live_player.go` but was never written. The device layer in `internal/native` builds and passes |

[handoff/lanes.md](handoff/lanes.md) says for each branch what exists, what was being edited, what is missing, and the full specification.

## Merging

All seven branches were test-merged together on `a396eb1` with no text conflicts. In the merged tree the app builds except `internal/live`, 68 effects, 8 instruments, 15 note effects and 134 commands show up, and the demo song is unchanged. Merge in this order:

1. `wip/seq`
2. `wip/inst`
3. `wip/export`
4. `wip/dyn`
5. `wip/space`, once its failing test is fixed. Use `git merge --squash`: a 5 MB test binary was committed and removed in its history.
6. `wip/vocal`, once its five tests are fixed. Its `rmsDB` test helper clashes with the one in `internal/dsp/dyn_test.go`. Rename it in `voc_repair_test.go`.
7. `wip/live`, once it builds.

Overlaps to tidy while merging:

- `wip/space` (`spc_fft.go`) and `wip/vocal` (`internal/vfft`) each have an FFT. Keep one.
- `wip/dyn` and `wip/export` each have true-peak detection. `internal/audio` on `wip/export` was checked against ffmpeg, so build the meters on that one.
- `internal/catalog/chains.go` is on `wip/dyn` only. Vocal and guitar chains need it, so `wip/dyn` goes in before anyone writes chains.
- `THIRD_PARTY.md` was not updated on any branch. Fill it in from [Vendored libraries](#vendored-libraries).
- `wip/live` and `wip/inst` both touch `internal/render`. They merge cleanly, but listen to a slide and a held note across an edit.

## What is left

Ranked. Each item says when it is done. The feature matrix has every single feature; these are the pieces of work that close it. Keep the matrix current in the same commit.

1. **Merge the finished branches.** `wip/seq`, `wip/inst`, `wip/export`, `wip/dyn`. *Done when* all checks pass on `master` after each merge and the demo song is unchanged.
2. **Make `wip/live` play.** Write `meterTap`, then the engine loop that joins `internal/native` to the player, then commands and the live WebSocket. *Done when* `noisemachine` plays a song through a PulseAudio null sink at 256 frames, edits land while it plays without clicks, and a click played out and recorded back lands within 1 ms of where it should.
3. **Record vocals live.** Armed tracks, monitoring through effects, count-in, punch, loop takes, MIDI keyboard. *Done when* you can sing through autotune with monitoring and keep the take in time, and a recording survives a killed process.
4. **Fix and merge `wip/space` and `wip/vocal`.** The failing tests are listed in lanes.md. Fix the sound, not the test limits, unless a limit is plainly wrong. *Done when* both suites pass.
5. **Vocal editing.** `internal/clipfx`: time stretch, pitch shift, formants, warps, comps and per-note tuning, then `vocal.detect/edit/snap/curve`, harmonies, doubles, alignment and vocal chains. *Done when* a synthetic off-key take tunes to within 5 cents, the 10 second limit on tuning is gone, and existing tuning tests still pass.
6. **Export and tagging.** Connect the codecs to `render.export` and `asset.import`; write `internal/tag`, the `tags.*` commands, loudness-normalised export, ranges, several formats in one pass, presets, cover art. *Done when* ffprobe reads the right tags from every format and a -14 LUFS export measures -14 ±0.3 with true peak at or under -1 dBTP.
7. **Mastering and mixing help.** Meters, `master.analyze/chain/auto/match`, `mix.auto`, effect chains and `chain.*`. *Done when* `master.auto` hits its loudness target on the demo songs.
8. **Arranging and mixer commands.** The rest of the seq area: ripple, join, comp, freeze, crossfades, clip gain, normalise, generators, groups, scenes, launcher, templates, snapshots, archive, score. Many fields already render and only need a command. *Done when* each has a command, a test and an undo step.
9. **Remaining instruments.** Tests and presets for `fm6`, then organ, electric piano, plucks, bells, strings, brass, choir, chip, 808, a bigger drum machine, sampler layers, SFZ, SF2 and Hydrogen import, tunings, about 250 presets. *Done when* every preset sounds, none clips, and they sit within 3 dB of each other.
10. **Remaining effects.** Pitch shifter, octaver, vocoder, formant filter, resonators, granular, glitch, lo-fi, wah, guitar amps, cabinets, pedals, amp model files, tuner. *Done when* each passes the shared fuzz, allocation and CPU tests.
11. **Repair, stems and audio analysis.** Commands for repair, a stem splitter, tempo, key, chord and beatbox detection. *Done when* the stems add up to the original and the detectors pass on synthetic material.
12. **The screens.** See [The screens](#the-screens). Start this as soon as item 2 is done and grow it with the rest. *Done when* every command has a control or a stated reason not to, and `go test ./web` agrees.
13. **The desktop app.** Own window, menu entry, icon, `noisemachine doctor`. *Done when* it opens and closes cleanly under Xvfb and on a real Ubuntu desktop.
14. **The whole path, end to end.** See [The end-to-end test](#the-end-to-end-test). *Done when* it passes from a clean Ubuntu install.
15. **Real hardware.** A real microphone, sound card and MIDI keyboard on APV's laptop. *Done when* APV has made a song with it. Nothing so far has been tried on real hardware.

Older open items are in [TASKS.md](../TASKS.md).

## The screens

1. Embedded ui-kit 1.1 at 268b87a with unchanged MIT license, local icons and range module.
2. Transport shows beat, tempo, key, peak and a smoothed DSP load (elapsed render time divided by period, including scheduling delays). tests/browser/layout.mjs verifies a single header row from 1280 px and checks 390 px touch layout.
3. Live output uses WebSocket live.control previews for gain, pan and continuous instrument and insert parameters. Use gain, pan, inst/<name> or fx/<id>/<name> for --target. Release returns to the stored value. Each completed drag commits once. Browser playback remains available. tests/browser/live.mjs checks preview and revision changes against a private null sink.
4. Catalog device panels separate common and advanced controls. Inspector and fx.response show static wet curves for eight EQ/filter types (Mid, Side, Left, Right) and input/output for the RMS compressor. Use tests/browser/creative.mjs and TestResponse. Curves use stored parameters without automation, dynamic modulation, bypass or dry blend. A live gain-reduction plot, drawing surfaces, dedicated modulation matrix, wavetable, drum pads and amp face remain future screen work. The relevant commands are available in the Inspector or Library where implemented.
5. Vocal shows a source waveform and pitch trace from vocal.curve. Detect notes, drag one vertically or use arrow keys, edit drift and vibrato, or select take sections by song beat. tests/browser/vocal.mjs verifies drag and undo. tests/browser/transform.mjs --comp adds and removes a take section in Vocal, then checks the Inspector edit against a CLI export. The curve uses source time before stretching and comping.
6. Mixer has effect slots, sends, groups and meters. Master offers loudness, spectrum history, reference compare and style presets. Export retains the same mastering controls alongside formats, tags, cover and checks. tests/browser/master.mjs covers both views.
7. Guided → Finish now calls master.auto, tags.set and render.export. Save title and artist before downloading WAV, FLAC and MP3. Quick WAV is still available. tests/browser/guided.mjs covers both paths including dry audio integrity.

Rules: every control calls `act('<ui-id>', '<command>', …)`, and the command lists that id in `UI`. `go test ./web` checks both directions.

## The end-to-end test

Extend `tests/browser/demo-a.mjs` and `scripts/demo-b.sh` into one song made twice, once through the screens and once from the command line:

hum a hook, get notes, fix one, choose a wave synth, add a drum pattern and bass, write a chord track, arrange two sections, record a vocal through the fake microphone, tune it, add a harmony and a vocal chain, set levels and sends, automate one move, master to -14 LUFS, set tags and cover, export WAV, FLAC, MP3 and stems, close, reopen, export again.

Check: the two songs match within 0.2 LU, the reopened export is identical, tags read back with ffprobe, loudness and true peak are on target, no sample is clipped or not a number, and playback at 256 frames for 60 seconds has no dropouts while edits run. Then repeat it on a clean Ubuntu 24.04 container with only Go, gcc and g++ installed.

## Set up

Ubuntu 24.04, Go (go.mod asks for 1.22, only 1.27 was used here), `gcc` and `g++`.

```sh
go build -o /tmp/nm ./cmd/noisemachine
/tmp/nm init /tmp/mysong
/tmp/nm serve -C /tmp/mysong          # opens http://127.0.0.1:7788
```

Checks, all passing on `master`:

```sh
go vet ./... && gofmt -l . && go test ./...
NM=/tmp/nm scripts/demo-b.sh /tmp/demo-b
cd tests/browser && npm install
node -e "import('@sparticuz/chromium').then(async m => console.log(await m.default.executablePath()))"
for t in smoke layout projects guided move-hit; do NM=/tmp/nm node $t.mjs || echo "FAILED $t"; done
```

For the branches, also install test tools: `sudo apt install pulseaudio pulseaudio-utils flac lame opus-tools vorbis-tools sox ffmpeg xvfb xdotool`. Tests that need a missing tool skip themselves. The codec tests take about a minute.

To check that old songs still sound the same, build `a396eb1` as well, run `scripts/demo-b.sh` with both binaries, and compare the WAV files. They must be identical.

`.github/workflows/pages.yml` publishes the website when `site/` changes on `master`. Nothing releases or deploys on any other push.

## Reference apps and licence limits

The apps and the reason for each are in [features/README.md](features/README.md). Ardour, LMMS, Hydrogen, Audacity, Surge XT, Zrythm, x42, Dragonfly, Guitarix, Picard and MuseScore are GPL or AGPL, LSP is LGPL. Use them for behaviour, ranges and settings. Do not copy or translate their code: it would decide the licence for APV. Safe to vendor: Signalsmith Stretch (MIT), NeuralAmpModelerCore (MIT), miniaudio, RNNoise, sfizz (BSD).

The trained Demucs and Open-Unmix models could not be downloaded in the build environment. The plan is a built-in signal-processing splitter, and an installed `demucs` program as an optional better one.

### Vendored libraries

| Library | Version | Licence | Branch and path |
|---|---|---|---|
| miniaudio | 0.11.26 | public domain or MIT-0 | `wip/live` `internal/native/miniaudio` |
| LAME (libmp3lame) | 3.100 | LGPL | `wip/export` `internal/codec/lame` |
| libopus | 1.4 | BSD | `wip/export` `internal/codec/opus` |
| libvorbis 1.3.7 and libogg | see `vorbis.go` | BSD | `wip/export` `internal/codec/vorbis` |
| dr_mp3 | see its LICENSE | public domain or MIT-0 | `wip/export` `internal/codec/mp3dec` |
| RNNoise | 0.1.1 (`6cbfd53`) | BSD | `wip/vocal` `internal/rnnoise` |

Before any binary distribution, follow the [packaging, source and LAME relinking checklist](DISTRIBUTION.md). Binary distribution has not been verified.

## Known problems

- Browser playback still renders the song before sound starts, about 1 second. The Mixer offers native playback as an option.
- `mix < 1` on a latent effect used to comb. It is fixed in the engine and tested.
- The basic limiter is sample-peak. Use the integrated `truepeak` effect for intersample peak control and check the encoded files after lossy export.
- Sidechain signals are not latency compensated against the track they key.
- Large NAM networks can exceed a real-time period. Use offline export when playback drops out. The reference comparisons cover seven fixtures.
