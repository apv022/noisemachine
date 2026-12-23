# Mix and master

| Feature | Reference | Status | Notes |
|---|---|---|---|
| Gain, pan, mute, solo, meters, sends, buses, master | Ardour | have |  |
| Insert order, bypass, wet/dry, A/B | Ardour | have |  |
| Delay compensation | Ardour | have |  |
| Real-time fader and knob moves while playing | Ardour | have | live.control previews faders, pan and continuous instrument and effect sliders on native output. One undoable change on release |
| VCA groups and mixer groups | Ardour | have | Mixer → Groups and scenes, VCA gain, mute and solo |
| Polarity, input trim, stereo pan modes per channel | Ardour | partial | trim, width and polarity in track Inspector, no pan modes |
| Pre-fader and post-fader sends | Ardour | have |  |
| Mixer scenes and snapshots | Ardour | have | scene.save/recall/remove |
| Channel strip presets and effect chain presets | Ardour | partial | Mixer saves and applies effect chains, no full channel strip recall |
| Automation of any parameter, linear and step | Ardour, LMMS | have |  |
| Curved automation, tempo-synced LFO automation | LMMS, Zrythm | partial | smooth, exp, log and step in Add point, no LFO shapes |
| Automation touch, latch, write | Ardour | left | internal recorder logic, no public write modes |
| Peak and RMS meters with hold | x42, Ardour | partial | native peak and RMS readings at 20 Hz, Mixer displays peaks with hold |
| K-meter and VU | x42 | partial | rendered K-14 and VU approximations |
| EBU R128: momentary, short-term, integrated, range, true peak | x42, ebumeter | partial | rendered history, integrated, range and true peak, live history pending |
| Correlation and vectorscope | x42, LSP | have | Meter history, rendered stereo snapshots |
| Spectrum analyser and spectrogram | LSP, Audacity | have | rendered FFT snapshots in Meter history |
| Mix assistant: gain staging and balance | (none open) | partial | processed direct output RMS faders |
| Mastering chain with style presets | LSP | have | warm, open and punch |
| Automatic mastering to a loudness target | (Matchering) | have | master.auto |
| Match a reference track | Matchering, LSP | partial | broad shelves and integrated loudness |
| A/B against a reference at equal loudness | LSP A/B tester | left |  |
| Loudness targets for streaming, club and CD | Ardour export | have | master.auto --target |
| Dither with noise shaping | Ardour, x42 | have | render.export --dither shaped or shaped-strong |
| Pre-flight check (clipping, phase, DC, silence, loudness) | Ardour export report | have | master.analyze includes polarity, silence and DC checks |
