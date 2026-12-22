# Vocals, clean-up and stems

| Feature | Reference | Status | Notes |
|---|---|---|---|
| Live pitch correction: key, notes, speed, bias, offset | x42-autotune | branch | wip/vocal; as an effect, needs wip/live to hear it while singing |
| MIDI-controlled pitch correction | x42-autotune | branch | wip/vocal; follows the notes of a key-input track |
| Formant shift | x42-autotune, Audacity | branch | wip/vocal; inside autotune, not for clips |
| Graphical note editing: pitch, drift, vibrato, timing, gain | (Melodyne; none open) | partial | markers and one-semitone limit |
| No length limit on tuning | x42-autotune | left | 10 s per clip |
| Generated harmonies in key | LSP, Guitarix | branch | wip/vocal; as an effect, no harmony tracks |
| Doubler and thickener | Calf, x42 | left |  |
| Vocoder | Surge XT, Calf | left |  |
| One-click vocal chains | (all) | left |  |
| De-esser | Calf, LSP | branch | wip/dyn |
| Breath control | LSP gate | branch | wip/vocal |
| Noise reduction from a profile | Audacity | left | on wip/vocal, its test fails |
| Voice denoise with a trained network (RNNoise) | noise-repellent, RNNoise | left | on wip/vocal, its test fails: noise falls 1 dB |
| Hum removal | Audacity notch | left | on wip/vocal, notches are too wide |
| Click and crackle removal, repair | Audacity | branch | wip/vocal |
| De-clip | Audacity ClipFix | branch | wip/vocal; function only, no command |
| De-reverb | (iZotope; none standard) | left | on wip/vocal, takes 8 dB off the voice too |
| Vocal isolate and reduce by centre extraction | Audacity | left |  |
| Stem split: vocals, drums, bass, other | Demucs, Open-Unmix | left |  |
| Karaoke or instrumental export | Audacity, Demucs | left |  |
| Vocal comping | Ardour | partial | whole takes only |
| Lyrics beside the recorder | (Noise Machine) | have |  |
