# The seven areas

For each branch: what exists, where it stopped, what is missing, and what the finished area should contain. New files carry the area's prefix. Shared rules for all of them:

- Effects and instruments register a `catalog.Kind` and a `dsp` constructor under one name. Optional interfaces are in `internal/dsp/registry.go`.
- `Process` gets 1 to 64 frames, and must not allocate, lock or do I/O. Same input and seed, same output.
- Tests measure sound: response, gain, latency, tail, pitch in cents, timing in ms, silence, no clicks, neutral means untouched, and a random-parameter fuzz that must stay finite and bounded.
- An effect should cost under about 1% of a core at 48 kHz stereo. Say so where one can't.
- Commands need a summary, parameter descriptions and an example, because the CLI and UI are generated from them.

## wip/seq: notes, arranging, mixer workflow, projects

Merged into master. The saved state below describes the branch at handoff.

**Exists.** `internal/notefx` with 14 note effects plus live versions (`arp`, `chord`, `echo`, `euclid`, `glide`, `humanize`, `length`, `octave`, `randomize`, `ratchet`, `scale`, `strum`, `transpose`, `velocity`, and following the chord track). Commands: `notefx.*`, 15 new or better `note.*` tools, `groove.*`, `control.*`, `chord.*`, `step.set`, `pattern.row-length`, genre styles in `pattern.generate`. Direct deep copy, struct diff and linked undo snapshots (`internal/model/clone.go`, `internal/core/seq_diff.go`): an edit on a 480-clip song takes about 12 ms.

**Integrated.** Four-bar beat, vocal, band and lo-fi starters, lyrics.set/export to LRC and SRT, internal/score for multi-voice single-track MusicXML and LilyPond with ties, and a pitch and onset preview. snapshot.save/restore/remove, project.save-as/archive/unpack. Copies omit history and delivered renders. ZIP entries are checked against the project and hashes before success. VCA group.add/set/remove, mixer scene.save/recall/remove, track.set polarity/trim/width and automation.add-point curves. time.ripple splits ordinary audio and MIDI clips, restarts held notes and shifts events. It rejects cuts through tempo changes and edits through complex clips. clip.generate creates seven signals, including tempo-following click and a seeded noise generator. Inspector → Levels, channels and crossfade, clip.normalize and clip.crossfade. Track Inspector → Render track for freeze, unfreeze, bounce and join. Join prints the entire audio track before inserts. Bounce prints to a new track and mutes the original. Use ungrouped tracks without sidechains or extra outputs. Edits while frozen require unfreezing to hear them.

**Missing.**
- Arrange: selective join and automatic crossfades, strip and truncate silence, waveform overlays for take sections, copy and paste across tracks, edit groups, bounce in place, tempo ramps, tap tempo, time-signature points, lock, hide, folders.
- Launcher follow actions, recording a sequence of row changes, looper takes. launcher.add/remove/play/write support single rows with quantized playback, return to arrangement and timeline copies.
- Mixer: link clip edits to groups, LFO shapes, recorded automation (`automation.record`, thinned points, used by `wip/live`), strip templates.
- Projects: clean-up that moves unused audio to a trash folder, import tracks from another project.
- `internal/score`: beams, key signatures, changing meters and full engraving. Verify LilyPond output with the external application.

## wip/inst: instruments

Merged into master. The saved state below describes the branch at handoff.

**Exists.** `wavesynth`: three oscillators (classic, wavetable, FM, string, noise and more), unison, about 40 built-in wavetables, user wavetables through the `table` file slot or a drawn wave, two filters from a set with ladder, diode, K35, comb and formant types, envelopes, four LFOs, two drawn envelopes, two step sequencers, macros and the modulation matrix, with tests for aliasing, tuning, modulation, legato and clicks. `fm6`: six operators and 32 algorithms, and a DX7 `.syx` parser (`inst_syx.go`). `catalog.Preset` gained `Mods` and `Data`, but no command applies them yet. `inst_golden_test.go` pins the sound of the original instruments. One voice costs 0.3 to 0.4% of a core.

**Stopped** right after writing `fm6` and the `.syx` parser. The merge adds `fm6` to the shared tests and checks single voices and packed DX7 banks.

**Integrated.** Algorithm tests, 12 original FM presets and fm.import, including browser uploads.

**Integrated.** drumkit2 with added sub, strike, pitch scatter, seven kits, drum.output to a bus or main, and 14 pieces. Instrument engines include organ, epiano, pluck, bell, mallet, strings, brass, choir, chip and sub808. Twenty calibrated settings per type (five tone variants by four envelopes). Built-in preset Mods and Data are copied on instrument creation and selection. Shared random, tuning and allocation tests cover these engines.

Sampler zone.set and Inspector support velocity, per-key cycles, deterministic random selection, choke, one-shot and release triggers, ADSR, pan, tuning and forward loop crossfade. The first matching zone wins. Use disjoint layers. The crossfade is bypassed in reverse and grain playback.

**Imported samples.** Library → Import sample bank or `sampler import --path /absolute/path/to/bank.zip` creates a new sampler. Use one SFZ and its samples in a ZIP (global/group/region, simple paths without whitespace, note and velocity ranges, random, cycle, one-shot, gain, tune and pan). Hydrogen .h2drumkit reads filename/layer maps and MIDI notes. SF2 reads the first playable instrument from uncompressed 16-bit sample data with key and velocity ranges, tuning and simple loops. Additional presets, linked stereo, modulators and effects are omitted. Keep the original bank, licence and attribution separately. Imports are bounded to 128 MiB and 1024 zones. Library Slice or `sampler slice --asset a1 --count 8` maps equal lengths from C2. Scala .scl via tuning.set affects instruments implementing TuningUser.

**Missing.** `wavetable.from-asset`, riser and impact instrument (clip.generate supports risers). Sampler interpolation beyond cubic. Scala .kbm remains open. TestLibraryLevels covers 239 factory presets with optional loudness matching. Existing songs keep the old gain and playback behavior.

## wip/export: formats, export, tags

Merged into master. The saved state below describes the branch at handoff.

**Exists.** `internal/codec`: streaming encoders for WAV with RF64, AIFF, FLAC in pure Go, MP3, Opus and Vorbis; decoders for all of them plus an installed ffmpeg as fallback; plain and noise-shaped dither. `internal/audio`: `Decode`, `DecodeFile`, `DecodePath`, a streaming R128 loudness meter with range and true peak checked against ffmpeg, a true-peak limiter for finished audio, and a new resampler. Files were cross-checked with the `flac`, `lame`, `opusdec`, `oggdec`, `sox` and `ffmpeg` programs, and damaged files don't crash the decoders.

**Integrated.** Import and reload use native decoders and retain the original encoded bytes. Export accepts several formats from a float render, including all stems. Optional mix normalization uses measured integrated loudness and a true-peak limiter. The report measures encoded files after decoding. Lossy overshoots produce warnings. `render.formats` exposes settings. Shipping the linked LAME encoder requires the packaging checks in docs/DISTRIBUTION.md.

**Integrated.** `tags.get/set/clear/cover/check` and the Export tag editor. New exports carry ID3v2.4, RIFF INFO or Vorbis comments as appropriate. A synthetic cover and accented artist name were read back with ffprobe in each format.

**Integrated.** Export by loop, section, marker or beats. Four built-in presets, shared trim, padding and fades for all stems, optional SHA256SUMS. MIDI is always the whole song. Use fresh export folders to avoid leftover files from earlier format selections.

**Missing.** Instrumental and a cappella, naming pattern, CUE sheet, full report, user presets, album and automatic per-section exports. Read-only export already runs on a project snapshot. `album.export`. Extend internal/tag with existing-file reading, ID3v2.3 and 1.1, bext, ReplayGain, timed lyrics and tags.read/write/rename. Preserve unknown data and the encoded audio. `model.Tags` exists. Cover art generator.

## wip/dyn: dynamics, EQ, colour, mastering

Merged into master. The saved state below describes the branch at handoff.

**Exists.** 24 effects: `parameq`, `dyneq`, `graphiceq`, `tilteq`, `passiveeq`, `bassenhance`, `matcheq`, `comp2` (five characters, key input, mid/side), `multicomp`, `ott`, `leveler`, `gate`, `transient`, `ducker`, `deesser`, `truepeak`, `maximizer`, `clipper`, `tube`, `console`, `exciter`, `tape`, `waveshaper`, `imager`. A shared oversampler, filters matched to their analogue shape, and the effect chain registry (`internal/catalog/chains.go`).

**Stopped** while adjusting `dyn_comp.go` and `dyn_colour.go`. The saved edit builds and passes.

**Integrated.** Inspector and fx.response use DSP response functions for eight EQ/filter types and a static compressor transfer. master.meters and Meter history use internal/meter, with preallocated stereo analysis, 2048-point FFT, scope, K-14 and VU estimates, momentary and short-term loudness, R128 range, integrated loudness and true peak. Mixer → Effect chains with chain.apply/list/save/remove, 14 vocal chains and six drum, bass, bus and master chains. Export → Mastering and master.analyze/chain/auto/reference/match, mix.auto. Rendered loudness statistics, correlation, DC and findings, three editable chains, five delivery targets, bounded reference shelves and gain balancing for direct faders. Both demo projects measured −14.0 LUFS and −4.6 dB true peak in FFmpeg after automatic mastering.

**Missing.** Tests of time behaviour: attack, release, hold, gate hysteresis, multiband sum, limiter ceiling on real material. Live spectrum and loudness history. Full channel strip presets remain.

## wip/space: reverb, delay, modulation, creative, guitar

**Exists.** 24 effects: `hall`, `room`, `plate`, `earlyref`, `spring`, `shimmer`, `gatedverb`, `reverseverb`, `freeze`, `convolution` with built-in impulses and an `ir` slot, `multitap`, `revdelay`, `duckdelay`, `dubdelay`, `ensemble`, `dimension`, `univibe`, `tremolo`, `autopan`, `vibrato`, `rotary`, `ringmod`, `freqshift`, `flanger`. All between 0.1 and 1.8% of a core.

**Integrated.** Squashed to omit the old test executable. Ensemble wet gain is 1.45 per square root of the voice count. The original widening and level checks pass.

**Integrated.** pitchshift, octaver, detune, vocoder, formant, comb, resonator, granular. Pitch and voice includes delay-head shifting, an eight-band vocoder with optional carrier input, a vowel filter and resonators. Grain hold captures delay history. Run tests/browser/creative.mjs and the shared TestSpace tests.

**Integrated.** beatrepeat, stutter, tapestop, trancegate, stepfilter, reverser, lofi, radio. Rhythmic inserts and lo-fi effects use the standard fx.add path. TestRhythmFX checks exact gate, repeat, stutter, reverse and bit reduction behavior.

**Integrated.** autowah, wah, cabinet, overdrive, distortion, fuzz, booster, octavefuzz. Amp and pedals includes four amp and cabinet chains, oversampled drive, manual and envelope wah. Inspector supports impulse and key inputs. Library Tune meter (asset.tuner) reads a recorded sustained note, not live hardware.

**Amp files.** Import .nam using file.import or Library, add nam and select the model via fx.asset. Mono Linear up to 4096 taps and LSTM up to four layers of 32 units. One independent state per channel. Native sample rate only. Synthetic fixtures verify coefficients, state and channel independence. Weight layouts follow [Linear](https://github.com/sdatkinson/NeuralAmpModelerCore/blob/main/NAM/linear.cpp) and [LSTM](https://github.com/sdatkinson/NeuralAmpModelerCore/blob/main/NAM/lstm.cpp). Classic ConvNet and WaveNet support Tanh/ReLU, mono conditioning, up to 32 channels, 32768 weights and bounded history. ConvNet folds batch normalization, WaveNet supports gated residual blocks. Unsupported extensions include FiLM, grouped convolutions and custom heads. Calibration metadata is ignored. Large models may require offline rendering. The shared CPU test uses an empty model slot.

### Amp reference

With the standalone [upstream v0.6.2](https://github.com/sdatkinson/NeuralAmpModelerCore/tree/v0.6.2) tools/render executable and example_models directory outside the project, run

```sh
NM_NAM_RENDER=/absolute/path/to/render NM_NAM_EXAMPLES=/absolute/path/to/example_models go test -count=1 -v ./internal/dsp -run TestAmpReference
```

All 4096 samples including startup matched within 4.1e-7 absolute error on four synthetic networks plus lstm.nam, wavenet.nam and my_model.nam. Without those variables the tests run synthetic models and check output and allocations locally.

**Integrated.** 512-sample overlap-add talk box (spectral envelope transfer), freeze and blur. TestSpectralMemory checks hold, release, tails and channel separation. TestSpaceCPU measured 0.59–0.65% on these three. Inspector and preset.list filter names and tags across 86 effect and 239 instrument patches.

## wip/vocal: voice, repair, stretch, stems, analysis

**Exists.** `autotune` (project key or own scale, retune speed, humanise, throat, added vibrato, following a key-input track, low-delay mode) and `harmoniser` (four parts in key), both tested on a synthetic singer (`internal/analysis/sing.go`). A live pitch detector and an offline pitch curve with note segmentation (`internal/analysis/detector.go`, `track.go`). `internal/repair`: declip, click mending, hum finder, noise profile learning. RNNoise. Repair effects: `denoise`, `voicedenoise`, `dehum`, `declick`, `dereverb`, `debreath`, `deplosive`.

**Integrated.** All five original repair checks pass. The adaptive and learned modes use a stronger noise estimate. Voice denoise adds a quiet hiss detector to the RNNoise gate (set gate to zero to bypass gating). Dehum accounts for cut depth when calculating notch bandwidth. Dereverb estimates late power and pop removal crossfades to a high-pass filter. The space and vocal code share internal/vfft, with private scratch buffers per convolution stage. TestMonitorThroughAutotune checks an armed track with synthetic input in low-delay mode.

**Started.** `internal/clipfx.Correct` prepares longer takes with overlapping windows. Guided uses the full clip.

**Integrated.** `render.ClipAudio` caches independent stretch, pitch and formant edits for forward clips. Music and auto use the same stereo waveform matching algorithm. Drums use shorter grains and vocal pitch shifts use the live pitch processor. Trim and split preserve the source rate.

**Integrated.** `warp.set` maps source seconds to clip beats and `clip.comp` pulls sections from takes in the same group with short crossfades. Tests check the rendered audio between edits and undo steps. The Inspector and CLI produce identical WAVs in tests/browser/transform.mjs --comp.

**Integrated.** `vocal.detect/edit/snap/split/merge/reset/curve` and the Vocal notes inspector. A synthetic singer test checks pitch, mute and timing. Detection is dry until edits change the sound. Legacy pitchMode controls remain available.

**Integrated.** `vocal.harmony`, `vocal.double`, `vocal.align` (pairing equal note counts in order). Vocal chains via `vocal.chain` include pop, rap, trap, indie, ballad, radio, whisper, robot, choir, telephone, podcast, metal, lo-fi, hyperpop.

**Integrated.** repair.run declips a source for one clip. repair.learn adds a profiled denoiser. repair.auto scans hum, clicks and noise for track insert suggestions and applies them in one undo step.

**Integrated.** stems.split estimates centered vocals, bass, transients and residual. stems.karaoke subtracts the vocal estimate. Unmute and solo the desired tracks for export. Maximum 24 million channel samples.

**Integrated.** asset.music estimates tempo, key, attacks and one triad over two minutes. asset.beatbox maps brightness to three drums. TestMusicFeatures uses 44.1 and 48 kHz.

**Missing.** Chord changes, polyphonic transcription, `clip.fit-tempo`, `clip.quantize-audio`, `clip.split-transients`, `warp.*`.

## wip/live: sound devices, live engine, MIDI, window

**Exists.** `internal/native`: miniaudio with PulseAudio, ALSA, JACK and a null device, lock-free ring buffers between the C callback and Go, clocks for both directions, real-time priority directly or through RealtimeKit, locked memory, denormals off, garbage collector tuning. It builds and its tests pass on the null device. `internal/render/live_api.go`: parameters moved by hand, clip launching, levels, track taps, click-free edits. `internal/live`: the player with transport, loop, count-in, metronome and edit hand-over, live notes, input monitoring and look-back buffer, crash-safe recorder, launcher, looper, audition, automation passes.

**Merged.** The player builds. Device-free tests cover the 20 Hz track and output meters, a held note across an edit, position, stop and audible metronome. The output now includes the click buffer. Track levels are read once per completed meter window across all spans.

**Integrated.** The server owns a lazy native session. Commands include `audio.devices/set/status/test/close`, `transport.play/seek/stop` and `live.note/control`. The authenticated `/api/v1/live` WebSocket streams transport and meter updates and accepts the two live gestures. Mixer switches playback and updates meters. The engine compares clock readings only after both streams update. audio.test uses a median clock mapping over the capture interval and independently locates the returned peak. PulseAudio capture at periods up to 256 frames requests six device periods. Run the null sink checks in tests/browser/README.md.

**Audio recording.** `transport.record` starts a disk session with clock compensation, count-in, armed channels and punch. `transport.stop` finalizes it. `recording.keep` imports immutable WAVs and places the passes in one undo step. The Mixer combines stop and keep. `recording.list` and `recording.keep --recover` cover interrupted sessions. Monitor and input are on track.set. See README for recovery limits.

**MIDI recording.** Arm an instrument in Arrange and enable MIDI in from the Mixer with native output. Notes are saved at transport stop, including punch and loop boundaries. The live browser test uses simulated Web MIDI alongside PulseAudio loopback. MIDI-only recording needs no capture device. Interrupted-session recovery covers audio only.

**Missing.** MIDI input through ALSA with hot-plug, and MIDI learn. Commands for `midi.*`, `live.capture-last` and `launcher.launch/stop`. The desktop launcher uses a separate Chromium app window with a default browser fallback. Install writes the user menu entry and icon. Doctor reports process limits, governor, tools and PipeWire environment variables. Use audio.status separately for dropouts. GTK/WebKit hosting, PipeWire runtime queries and real desktop checks remain open. Repeat the virtual tests on real hardware.

### Native slider previews

The WebSocket accepts live.control with gain, pan and catalog-checked instrument and effect targets. The server releases held values on disconnect. Continuous sliders preview during dragging. Number boxes and discrete controls commit directly. The transport reports renderLoad through audio.status and the socket. Measure physical monitoring separately on the laptop.
