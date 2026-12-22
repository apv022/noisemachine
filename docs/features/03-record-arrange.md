# Record and arrange

| Feature | Reference | Status | Notes |
|---|---|---|---|
| Native audio output and input (PipeWire, PulseAudio, JACK, ALSA) | Ardour | branch | wip/live; device layer works, player does not build yet |
| Real-time priority, locked memory, denormals off | Ardour | branch | wip/live |
| Buffer size and sample rate choice, xrun count, DSP load | Ardour | left |  |
| Low-latency input monitoring through effects | Ardour, Guitarix | left | half written on wip/live |
| Record several armed tracks at once | Ardour | left | half written on wip/live |
| Count-in, pre-roll, metronome | Ardour | partial | no pre-roll |
| Punch in and out | Ardour | left | half written on wip/live |
| Loop recording into takes | Ardour | left | half written on wip/live |
| Latency measurement and compensation | Ardour, Audacity | have |  |
| Take lanes and comping | Ardour | partial | whole takes only |
| Edit while playing | all | left | engine ready on master (Stream.Next and Adopt), needs wip/live |
| Trim, split, fades, duplicate, loop, reverse | all | have |  |
| Fade shapes and crossfades | Ardour, Audacity | partial | shapes and clip gain curves render, no command and no crossfade |
| Slip contents, nudge, align | Ardour | left |  |
| Ripple edit | Ardour, Audacity | left |  |
| Join or consolidate, bounce in place, freeze | Ardour | left |  |
| Strip silence, truncate silence | Ardour, Audacity | left |  |
| Normalise by peak, RMS or loudness; clip gain envelope | Ardour, Audacity | partial | clip gain; the gain envelope renders but has no command |
| Remove DC offset, invert, swap channels, mono/stereo | Audacity | partial | renders on master, no command |
| Time stretch keeping pitch | Ardour, Audacity | partial | varispeed only |
| Pitch shift keeping time, with formants | Audacity, Ardour | partial | one semitone, sustained notes |
| Transient detection and split at transients | Ardour | left |  |
| Warp markers and quantise audio | Ardour (stretch) | partial | one hit can be moved |
| Tempo map, ramps, time-signature changes | Ardour | partial | ramps and time-signature changes work in the engine, no command or screen |
| Markers, sections, section duplicate | Ardour | have |  |
| Insert or cut time across the song | Ardour, Audacity | left |  |
| Track groups, folders, colours, reorder | Ardour | partial | no groups |
| Lock and hide tracks | Ardour | left |  |
| Generators: tone, noise, chirp, DTMF, silence, rhythm | Audacity | left |  |
| Import WAV, FLAC, MP3, Ogg, AIFF | all | branch | wip/export; decoders done, not connected to asset.import |
| Labels and label export | Audacity | partial | markers |
| Video timeline, timecode chase, surround | Ardour | out | not part of making a song |
