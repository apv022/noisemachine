# Export and tag

| Feature | Reference | Status | Notes |
|---|---|---|---|
| WAV 16, 24 and 32-bit float at any rate | all | have |  |
| FLAC | all | have | render.export --formats |
| MP3, CBR and VBR | all | have | render.export --formats |
| Ogg Opus and Ogg Vorbis | all | have | render.export --formats |
| AIFF | Ardour | have | render.export --formats |
| Stems, dry and processed | Ardour | have |  |
| Stems in every format | Ardour | have | tests/browser/formats.mjs |
| MIDI export | all | have |  |
| Export range, section, loop, or by marker | Ardour, Audacity | have | section or marker ID, loop or explicit beats |
| Several formats in one pass | Ardour | have | tests/browser/formats.mjs |
| Export presets | Ardour | have | streaming, review, archive and CD |
| Loudness-normalised export | Ardour | have | tests/browser/formats.mjs |
| Trim silence, add silence, fade on export | Ardour | have | common mix and stem edges |
| Tags on MP3, FLAC, Ogg, WAV and AIFF | Picard | have | new exports, checked with ffprobe |
| Full field set: artist, album, track, year, genre, BPM, key, ISRC, composer, lyrics, copyright, comment | Picard | partial | tags.set and plain lyrics, major and minor keys |
| Cover art embedded | Picard | have | PNG and JPEG via CLI and Export |
| Synced lyrics | Picard | partial | LRC and SRT sidecars only |
| ReplayGain tags | Picard | left |  |
| Edit tags on an existing file, batch | Picard, Kid3 | left |  |
| File naming from tags | Picard | left |  |
| Album export with CUE sheet | Ardour | left |  |
| Online lookup and upload | Picard, Ardour | out | cloud service |
