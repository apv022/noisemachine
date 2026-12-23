# Beat and instruments

| Feature | Reference | Status | Notes |
|---|---|---|---|
| Step sequencer with velocity | Hydrogen, LMMS | have |  |
| Euclidean and typed rows, seeded variation | (Noise Machine) | have |  |
| Pattern length per row (polymeter) | Hydrogen | have |  |
| Per-step chance, ratchet, micro-timing | Hydrogen | have |  |
| Pattern chaining into a song | Hydrogen, LMMS | partial | clips and sections |
| Clip launcher (cue grid, scenes, follow actions) | Ardour | partial | named rows, quantized native launch and arrangement write, no follow actions |
| Looper with overdub | SooperLooper, Guitarix | left |  |
| Synthesised drum kit, choke groups | Hydrogen, LMMS Kicker | have |  |
| 808/909/acoustic-style kits | Hydrogen | have | studio kit with seven synthesized presets and individual bus outputs |
| Sample drum kit with pads, layers, round robin | Hydrogen | partial | sampler zones support layers and cycles, no pad layout |
| Hydrogen drumkit import (.h2drumkit) | Hydrogen | partial | filename and layer maps |
| Per-piece outputs to the mixer | Hydrogen, LMMS | partial | drum.output on drumkit2 |
| Subtractive synth: 2 osc, sub, noise, unison, 2 LFO, 2 env | Surge XT, LMMS TripleOscillator | have |  |
| Wavetable synth with morph and warp | Surge XT | have |  |
| User wavetables from audio | Surge XT | partial | the instrument reads them, no command makes one |
| Modulation matrix: any source to any parameter | Surge XT | have | routes can be edited on master with mod.add |
| Drawable envelopes (MSEG) and step LFO | Surge XT | have |  |
| Filter set: ladder, comb, formant, diode, K35 | Surge XT | have |  |
| Dual filters, serial or parallel | Surge XT | have |  |
| FM synth, six operators, 32 algorithms | LMMS OpulenZ, Dexed | have | 32 algorithm tests, 12 original presets and DX7 .syx import |
| DX7 patch import (.syx) | Dexed | partial | parser tested on single and packed voices, no command |
| Additive synth and tonewheel organ | LMMS Organic, setBfree | have | nine drawbars and rotary modulation |
| Plucked string and modal physical models | LMMS Vibed, Stk; Surge XT String | have | pluck, bell and mallet |
| Chip sounds (pulse, triangle, noise) | LMMS FreeBoy, Nes | have | chip |
| Electric piano, bell, brass, string-machine voices | LMMS, ZynAddSubFX | have | epiano, bell, brass and strings |
| Vocoder and formant voice | Surge XT | partial | choir with two moving formants |
| Sampler: zones, loop, reverse, granular | LMMS AudioFileProcessor | have |  |
| Velocity layers, round robin, choke, crossfade loop | sfizz | have | zone.set, first matching layer and forward loop fade |
| SFZ import | sfizz | partial | ZIP with one simple SFZ and referenced samples |
| SoundFont 2 import | LMMS Sf2Player | partial | first playable instrument, mono PCM16 |
| Slice a loop to pads | LMMS SlicerT | partial | sampler.slice maps equal lengths to keys, no pad screen |
| Arpeggiator | LMMS, Surge XT | have |  |
| Chord, scale, note echo, velocity and randomise MIDI effects | LMMS, Ardour | have |  |
| Microtuning (Scala .scl/.kbm) | Surge XT, LMMS | partial | Library and tuning.set import ascending .scl with a reference note and Hz. No .kbm. Only TuningUser instruments respond |
| Preset browser with tags and search | Surge XT | have | Inspector and preset.list --search filter names and tags. 239 factory patches with optional level matching |
| MPE | Surge XT | out | needs an MPE controller to test |
| LV2, VST or CLAP plugin hosting | Ardour, LMMS, Carla | out | the effects are built in by choice |
