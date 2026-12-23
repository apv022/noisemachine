# Record and arrange

| Feature | Reference | Status | Notes |
|---|---|---|---|
| Native audio output and input (PipeWire, PulseAudio, JACK, ALSA) | Ardour | partial | Mixer live output and audio.set, PulseAudio null sink and fallback without a daemon tested, hardware unverified |
| Real-time priority, locked memory, denormals off | Ardour | partial | denormal flushing enabled, priority and memory helpers tested separately |
| Buffer size and sample rate choice, xrun count, DSP load | Ardour | partial | audio.set and audio.status, no DSP load yet |
| Low-latency input monitoring through effects | Ardour, Guitarix | partial | track.set monitor and input through the live mixer, hardware latency unverified |
| Record several armed tracks at once | Ardour | have | two armed mono and stereo tracks with transport.record |
| Count-in, pre-roll, metronome | Ardour | partial | no pre-roll |
| Punch in and out | Ardour | have | punch.set, tested across loop wraps |
| Loop recording into takes | Ardour | have | recording.keep groups passes with the newest active |
| Latency measurement and compensation | Ardour, Audacity | have |  |
| Take lanes and comping | Ardour | partial | clip.comp sections, no lane view |
| Edit while playing | all | partial | native transport adopts edits, browser preview still uses a fixed render |
| Trim, split, fades, duplicate, loop, reverse | all | have |  |
| Fade shapes and crossfades | Ardour, Audacity | have | clip.set curves and clip.crossfade for the next overlap |
| Slip contents, nudge, align | Ardour | have | source offset, keyboard and Start beat |
| Ripple edit | Ardour, Audacity | have | time.ripple across all tracks |
| Join or consolidate, bounce in place, freeze | Ardour | partial | track.freeze/unfreeze, clip.join all audio clips on track, track.bounce to new track |
| Strip silence, truncate silence | Ardour, Audacity | left |  |
| Normalise by peak, RMS or loudness; clip gain envelope | Ardour, Audacity | have | clip.normalize and clip.set gainPoints |
| Remove DC offset, invert, swap channels, mono/stereo | Audacity | have | clip.set and Inspector |
| Time stretch keeping pitch | Ardour, Audacity | have | Duration ratio in Inspector, forward audio |
| Pitch shift keeping time, with formants | Audacity, Ardour | have | Pitch only and Formant, vocal mode for solo voices |
| Transient detection and split at transients | Ardour | partial | asset.music reports attacks, no split |
| Warp markers and quantise audio | Ardour (stretch) | partial | warp.set and isolated hits, no automatic quantise |
| Tempo map, ramps, time-signature changes | Ardour | partial | ramps and time-signature changes work in the engine, no command or screen |
| Markers, sections, section duplicate | Ardour | have |  |
| Insert or cut time across the song | Ardour, Audacity | have | time.ripple and Arrange → Ripple |
| Track groups, folders, colours, reorder | Ardour | partial | no groups |
| Lock and hide tracks | Ardour | left |  |
| Generators: tone, noise, chirp, DTMF, silence, rhythm | Audacity | have | clip.generate, beat clicks and riser |
| Import WAV, FLAC, MP3, Ogg, AIFF | all | have | original bytes retained, in-process decoding |
| Labels and label export | Audacity | partial | markers |
| Video timeline, timecode chase, surround | Ardour | out | not part of making a song |
