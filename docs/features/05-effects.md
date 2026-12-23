# Built-in effects

| Feature | Reference | Status | Notes |
|---|---|---|---|
| EQ, five fixed bands | all | have |  |
| Parametric EQ, eight free bands, mid/side, spectrum | LSP, x42 fil4 | partial | Inspector plots static channel curves via fx.response, spectrum history in Master, no real-time analyzer |
| Graphic EQ | LSP, Audacity | have |  |
| Dynamic EQ | LSP | have |  |
| Tilt EQ, Pultec-style EQ, bass enhancer | Calf, LMMS BassBooster | have |  |
| Match EQ | LSP | partial | applies a curve, nothing learns one yet |
| Resonant filter, envelope follower | Calf, LMMS | have |  |
| Auto-wah | Guitarix, Audacity | have | autowah envelope pedal |
| Compressor | all | have |  |
| Sidechain input (duck, pump) | LSP, LMMS | have |  |
| FET, opto, VCA, bus compressor characters | Guitarix, Airwindows | have |  |
| Multiband compressor | LSP, LMMS LOMM | have |  |
| Upward and OTT compression | LMMS LOMM | have |  |
| Gate and expander | LSP, Calf | have |  |
| Transient shaper | Calf | have |  |
| Leveller | Audacity, x42 | have |  |
| Limiter, sample peak | all | have |  |
| True-peak limiter and maximiser | LSP, x42 dpl | have |  |
| Clipper, soft and hard | LSP, Airwindows | have |  |
| Saturation: tanh, tape, fold | Airwindows, Calf | have |  |
| Tube, transformer, console, exciter | Calf, Airwindows | have |  |
| Waveshaper with a drawn curve | LMMS | have |  |
| Tape machine: wow, flutter, hiss, head bump | Airwindows, ChowTape | have |  |
| Vinyl and lo-fi | Calf | partial | sample hold, quantisation and radio filtering |
| Bitcrusher | all | have |  |
| Tape delay, ping-pong, sync | all | have |  |
| Multitap, reverse and ducking delay | LMMS, Guitarix | have |  |
| Algorithmic reverb | all | have |  |
| Hall, room, plate, early reflections as separate models | Dragonfly | have |  |
| Spring, shimmer, gated, reverse, infinite reverb | Guitarix, Surge XT | have |  |
| Convolution reverb with your own impulse | LSP, Surge XT | have |  |
| Chorus, flanger, phaser | all | have |  |
| Ensemble, dimension, uni-vibe | Surge XT, Guitarix | have |  |
| Tremolo, auto-pan, vibrato | Guitarix, Calf | have |  |
| Rotary speaker | Surge XT, Calf | have |  |
| Ring modulator, frequency shifter | Surge XT | have |  |
| Pitch shifter, octaver, harmoniser, detune | Guitarix, LMMS | have | pitchshift, octaver, detune and in-key harmoniser |
| Vocoder, talk box, formant filter | Surge XT, Calf | have | eight-band vocoder, spectral talk box and vowel filter |
| Comb, resonator, modal resonator | Surge XT | have | tunable comb and three damped modes |
| Granular freeze and texture | Surge XT Nimbus | have | grain hold, spectral freeze and spectral blur |
| Beat repeat, stutter, tape stop, reverse | Calf | have | sync divisions or free rate, maximum two seconds |
| Trance gate and step filter | LSP, Calf | have | tempo-synchronised gate and four-step filter |
| Guitar amps: clean, crunch, lead, bass, with tone stacks | Guitarix | have | amp and four built-in chains |
| Cabinet simulation and impulse loading | Guitarix | have | filters or project impulse response |
| Pedals: overdrive, distortion, fuzz, booster, compressor, wah | Guitarix | have | oversampled drives, existing compressor, wah and autowah |
| Neural Amp Modeler files (.nam) | NeuralAmpModeler | partial | Mono Linear, LSTM, classic WaveNet and ConvNet at project rate. Seven reference comparisons. No calibration metadata |
| Stereo width, mono, polarity | all | have |  |
| Haas, mid/side tool, bass mono, stereo enhancer | LSP, LMMS | have |  |
| Crossover and parallel chains | LSP | left |  |
| Tuner and test tone | Guitarix, LSP | partial | asset.tuner reads sustained notes, clip.generate makes tones, no live tuner |
