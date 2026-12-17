# Remaining work (ranked)

1. **Choose a license.** The repo has none, so the code is not yet open source in the legal sense. This is the owner's call.
2. **Test on real hardware and other browsers.** A real microphone (browser and `record --device`), a MIDI keyboard, Firefox, Safari, and Android and iOS phones were not available. Record what works and fix what doesn't.
3. **Faster start of playback.** Play renders the whole song before sound starts (~0.9 s on the test machine, more for long songs). Render the first seconds first, or stream the render to the browser.
4. **Faster edits on big projects.** One edit on a 20-track, 480-clip song takes 0.35–0.5 s in the UI: a full state refresh (~0.6 MB) and a full redraw. Send diffs to the UI and redraw only the changed tracks.
5. **Long jobs hold the engine.** An export or analysis blocks other edits until it ends. Run renders on a snapshot so editing can go on.
6. **Live MIDI.** MIDI keyboard input is step input only: no live monitoring sound, no recording in real time, and no MIDI device input from the CLI (MIDI files only).
7. **True-peak limiting.** The limiter and the export clip check are sample-peak, so the demo mix peaks at −1.00 dBFS but +0.02 dBTP. Add oversampled true-peak limiting.
8. **Drive the rest of the UI controls in browser tests.** These have CLI coverage, but no browser test presses their control yet: asset analyze and remove, automation drawing (`automation.set`), the device list, job cancel, the playback client list, the device record button, measure latency, A/B, the audition preview and take select. See docs/coverage.md.
9. **Comping and better stretch.** Take selection works, but there is no comping of parts of takes. Time stretch and pitch shift are basic (resampling and granular); add a phase-vocoder or WSOLA quality mode.
10. **Deeper sound design.** More sampler zone options (velocity layers, round robin), a modulation matrix, and more presets in the psychedelic direction.
11. **Small UI fixes.** Capture form values reset when the view redraws (Start at first note is kept). The header wraps below about 1400 px width.
12. **Import of absolute paths.** `asset import` accepts an absolute WAV path from anyone holding the token. That is fine for a loopback CLI user; restrict it to a chosen folder when `--allow-remote` is on.
13. **Virtual capture timing.** Through a PulseAudio null sink, `record --device --seconds N` takes longer than N seconds of wall time (1 s took 1.95 s). The audio is correct; check this on a real device.
14. **Turn on the website.** `site/` is the project website (muhssg; screenshots in `site/assets/screens/`, also used by README.md) and `.github/workflows/pages.yml` deploys it to https://apv022.github.io/noisemachine/. The owner turns on Settings > Pages > Source: GitHub Actions, then re-runs the Pages workflow. Retake the screenshots when the UI changes.
