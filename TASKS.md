# Remaining work

The ranked plan is in [docs/HANDOFF.md](docs/HANDOFF.md#what-is-left). This page keeps the smaller open items from before the studio build. Items 3, 4, 5, 6, 7, 9 and 10 are part of that plan. Phones, Firefox and Safari in item 2 are out of scope now: Linux only.

1. **Review packaging before binary distribution.** APV chose GPL-3.0-only for APV-owned code. Follow the [distribution checklist](docs/DISTRIBUTION.md), including the LAME replacement test.
2. **Test on real hardware and other browsers.** A real microphone (browser and `record --device`), a MIDI keyboard, Firefox, Safari, and Android and iOS phones were not available. Record what works and fix what doesn't.
3. **Faster start of playback.** Play renders the whole song before sound starts (~0.9 s on the test machine, more for long songs). Render the first seconds first, or stream the render to the browser.
4. **Faster edits on big projects.** One edit on a 20-track, 480-clip song takes 0.35–0.5 s in the UI: a full state refresh (~0.6 MB) and a full redraw. Send diffs to the UI and redraw only the changed tracks.
5. **Long jobs hold the engine.** An export or analysis blocks other edits until it ends. Run renders on a snapshot so editing can go on.
6. **Live MIDI.** MIDI keyboard input is step input only: no live monitoring sound, no recording in real time, and no MIDI device input from the CLI (MIDI files only).
7. **True-peak limiting.** The limiter and the export clip check are sample-peak, so the demo mix peaks at −1.00 dBFS but +0.02 dBTP. Add oversampled true-peak limiting.
8. **Drive the rest of the UI controls in browser tests.** These have CLI coverage, but no browser test presses their control yet: asset analyze and remove, automation drawing (`automation.set`), the device list, job cancel, the playback client list, the device record button, measure latency, A/B, the audition preview and take select. See docs/coverage.md.
9. **Comping and better stretch.** Take selection works, but there is no comping of parts of takes. Time stretch and pitch shift are basic (resampling and granular); add a phase-vocoder or WSOLA quality mode.
10. **Deeper sound design.** More sampler zone options (velocity layers, round robin), a modulation matrix, and more presets in the psychedelic direction.
11. **Small UI fixes.** The header wraps below about 1400 px width.
12. **Import of absolute paths.** `asset import` accepts an absolute WAV path from anyone holding the token. That is fine for a loopback CLI user; restrict it to a chosen folder when `--allow-remote` is on.
13. **Virtual capture timing.** Through a PulseAudio null sink, `record --device --seconds N` takes longer than N seconds of wall time (1 s took 1.95 s). The audio is correct; check this on a real device.
14. **Turn on the website.** `site/` is the project website (muhssg; screenshots in `site/assets/screens/`, also used by README.md) and `.github/workflows/pages.yml` deploys it to https://apv022.github.io/noisemachine/. The owner turns on Settings > Pages > Source: GitHub Actions, then re-runs the Pages workflow. Retake the screenshots when the UI changes.

## Local projects

- Added the [Projects launcher](README.md#projects) and CLI for creating, listing, opening, inspecting and renaming songs. The browser accepts approved roots and explicitly added songs. Existing folders stay in place.
- The disposable restart and export check is in `tests/browser/projects.mjs`. Browser preferences remain scoped to each editor origin.

## Guided songwriting

- Implemented the optional Guided workflow from hook capture or WAV import through isolated playback, gap repair, synthesized sounds, drum backing, local lyrics, vocal recording, correction, levels, reopening and WAV export. The full editor uses the same project. See the [walkthrough](README.md#a-first-song-in-guided-mode).
- Track settings are labelled, the mixer expands on wide screens, the arrangement has Fit song, and pointer and keyboard note selection preserve piano roll scroll and focus. Standalone uses port 7788 by default.
- Remaining field checks include microphone permission and device routing, sung-note detection in room noise, backing alignment with wired and wireless headphones, and tuning quality on real voices. Synthetic checks cannot establish these.

## Studio editing milestones

- First slice: exact audio start/end trim controls, using the same edit as the CLI and preserving audio placement for forward, reversed and varispeed clips. Loop phase changes need a separate editing model.
- Sustained tuning first slice: select one MIDI target (36–84) or tune each region to the nearest note in the project key and scale. Strength is off by default. YIN-guided overlap-add corrects confident sustained solo notes within one semitone, leaves the original asset intact, and preserves the clip timeline. Synthetic exported audio measured −39.80 cents before, −20.29 at half strength, −0.77 at full strength. Forward unlooped clips only; no varispeed together with tuning; at most ten seconds per clip and sixty seconds per render. No physical vocal quality claim.
- Tune region: optional start/end seconds relative to the clip start limit rendering changes to one section. 0 at the end means clip end. Trim moves the reference clip start, not the source file.
- Split audio non-destructively at the playhead, including reversed varispeed clips. Cuts through fades, active loops or tuning, and grouped takes are refused rather than silently changing the sound.
- Marked notes only and per-clip scale overrides are available through the inspector and `clip set`. See README.md for marker timing, limits and examples.
- Next: robust pitch marking for drift and transitions, longer takes, and vocal quality evaluation against [Logic Flex Pitch](https://support.apple.com/en-il/guide/logicpro/lgcpc53e6bef/mac). Keep timed edits separate from pitch changes.
- One isolated hit can now move in milliseconds through the inspector and `clip move-hit`. The synthetic timing test checks rendered placement, unchanged surrounding audio, pitch, undo, reopen and the original WAV. Continuous material and tempo-relative warping remain open.
- Then: tempo-aware warp markers for beat alignment, following the user workflow in [Ableton Live’s warping guide](https://www.ableton.com/en/manual/audio-clips-tempo-and-warping/). Test independent timing/pitch, transient quality and identical UI/CLI exports before broadening to comping and live monitoring.
