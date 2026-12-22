# Beat and instruments

| Feature | Reference | Status | Notes |
|---|---|---|---|
| Step sequencer with velocity | Hydrogen, LMMS | have |  |
| Euclidean and typed rows, seeded variation | (Noise Machine) | have |  |
| Pattern length per row (polymeter) | Hydrogen | branch | wip/seq |
| Per-step chance, ratchet, micro-timing | Hydrogen | branch | wip/seq |
| Pattern chaining into a song | Hydrogen, LMMS | partial | clips and sections |
| Clip launcher (cue grid, scenes, follow actions) | Ardour | left |  |
| Looper with overdub | SooperLooper, Guitarix | left |  |
| Synthesised drum kit, choke groups | Hydrogen, LMMS Kicker | have |  |
| 808/909/acoustic-style kits | Hydrogen | partial | one synth kit, few presets |
| Sample drum kit with pads, layers, round robin | Hydrogen | left |  |
| Hydrogen drumkit import (.h2drumkit) | Hydrogen | left |  |
| Per-piece outputs to the mixer | Hydrogen, LMMS | left |  |
| Subtractive synth: 2 osc, sub, noise, unison, 2 LFO, 2 env | Surge XT, LMMS TripleOscillator | have |  |
| Wavetable synth with morph and warp | Surge XT | branch | wip/inst |
| User wavetables from audio | Surge XT | branch | wip/inst; the instrument reads them, no command makes one |
| Modulation matrix: any source to any parameter | Surge XT | branch | wip/inst; routes can be edited on master with mod.add |
| Drawable envelopes (MSEG) and step LFO | Surge XT | branch | wip/inst |
| Filter set: ladder, comb, formant, diode, K35 | Surge XT | branch | wip/inst |
| Dual filters, serial or parallel | Surge XT | branch | wip/inst |
| FM synth, six operators, 32 algorithms | LMMS OpulenZ, Dexed | branch | wip/inst; no tests or presets yet |
| DX7 patch import (.syx) | Dexed | branch | wip/inst; the parser only, untested, no command |
| Additive synth and tonewheel organ | LMMS Organic, setBfree | left |  |
| Plucked string and modal physical models | LMMS Vibed, Stk; Surge XT String | left |  |
| Chip sounds (pulse, triangle, noise) | LMMS FreeBoy, Nes | left |  |
| Electric piano, bell, brass, string-machine voices | LMMS, ZynAddSubFX | left |  |
| Vocoder and formant voice | Surge XT | left |  |
| Sampler: zones, loop, reverse, granular | LMMS AudioFileProcessor | have |  |
| Velocity layers, round robin, choke, crossfade loop | sfizz | left |  |
| SFZ import | sfizz | left |  |
| SoundFont 2 import | LMMS Sf2Player | left |  |
| Slice a loop to pads | LMMS SlicerT | left |  |
| Arpeggiator | LMMS, Surge XT | branch | wip/seq |
| Chord, scale, note echo, velocity and randomise MIDI effects | LMMS, Ardour | branch | wip/seq |
| Microtuning (Scala .scl/.kbm) | Surge XT, LMMS | partial | the engine and project format support it, no import and the old synths ignore it |
| Preset browser with tags and search | Surge XT | partial | 25 presets |
| MPE | Surge XT | out | needs an MPE controller to test |
| LV2, VST or CLAP plugin hosting | Ardour, LMMS, Carla | out | the effects are built in by choice |
