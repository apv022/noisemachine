# Vocals, clean-up and stems

| Feature | Reference | Status | Notes |
|---|---|---|---|
| Live pitch correction: key, notes, speed, bias, offset | x42-autotune | have | tested with synthetic monitored input |
| MIDI-controlled pitch correction | x42-autotune | have | follows a key-input track |
| Formant shift | x42-autotune, Audacity | have | clip inspector and autotune insert |
| Graphical note editing: pitch, drift, vibrato, timing, gain | (Melodyne; none open) | have | Vocal waveform and pitch trace, drag to retune, drift and vibrato sliders, timing and gain in Inspector |
| No length limit on tuning | x42-autotune | have | overlapping windows, 512 MiB of corrected buffers per render |
| Generated harmonies in key | LSP, Guitarix | have | harmoniser insert and scale-step tracks |
| Doubler and thickener | Calf, x42 | have | delayed, detuned double |
| Align vocal onsets | Noise Machine | partial | ordered one-to-one note matching |
| Vocoder | Surge XT, Calf | have | eight bands, optional key input |
| One-click vocal chains | (all) | have | 14 editable chains |
| De-esser | Calf, LSP | have |  |
| Breath control | LSP gate | have |  |
| Noise reduction from a profile | Audacity | have | repair.learn estimates noise from the quietest source audio |
| Voice denoise with a trained network (RNNoise) | noise-repellent, RNNoise | have |  |
| Hum removal | Audacity notch | have |  |
| Click and crackle removal, repair | Audacity | have |  |
| De-clip | Audacity ClipFix | have | repair.run swaps in a repaired source for the selected clip |
| De-reverb | (iZotope; none standard) | have |  |
| Plosive reduction | Audacity | have | deplosive insert |
| Vocal isolate and reduce by centre extraction | Audacity | have | spectral centre estimate and subtraction |
| Stem split: vocals, drums, bass, other | Demucs, Open-Unmix | partial | complementary spectral masks, not trained source separation |
| Karaoke or instrumental export | Audacity, Demucs | partial | unmute and solo new backing track for export |
| Vocal comping | Ardour | have | clip.comp sections with short crossfades |
| Lyrics beside the recorder | (Noise Machine) | have |  |
