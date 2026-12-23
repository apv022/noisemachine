# App and workflow

| Feature | Reference | Status | Notes |
|---|---|---|---|
| Undo and redo of everything, saved history | all | have |  |
| Projects list, recent, rename | all | have |  |
| Song templates (beat, vocal, band, lo-fi and others) | Ardour, LMMS | have | four playable starters in Library |
| Snapshots and save as | Ardour | have | Library, snapshot.save/restore/remove and project.save-as |
| Archive a project to one file | Ardour | have | project.archive and project.unpack, ZIP with asset hashes |
| Clean up unused audio | Ardour | left |  |
| Own desktop window, menu entry, icon | all | partial | Chromium app mode, menu installer and icon. GTK fallback and real desktop checks pending |
| Guided path from hum to finished file | (Noise Machine) | have | Guided Finish offers streaming master, title, artist and WAV, FLAC and MP3 |
| Command palette, shortcuts list | Ardour | partial | shortcuts and 52 manifest-driven forms under Library → Advanced commands |
| Every action from the command line | (Noise Machine) | have | Project operations via manifest. open-song.mjs checks server-backed CLI edits and browser undo. Browser capture and local display interactions are client-specific |
| Playback starts at once on long songs | all | partial | native stream available, long-song startup benchmark pending |
| Edits stay fast on large songs | all | have | 480-clip engine regression test and browser smoke test |
| MIDI learn for knobs | LMMS, Ardour | left |  |
| Themes, light and dark, zoom | LMMS, Ardour | partial | dark |
| Autosave and crash recovery | all | have |  |
| Builds and runs on a clean Ubuntu | all | have | Ubuntu 24.04 container, Go 1.27.5, gcc, g++ and libc6-dev, offline browser and CLI song checks, three formats, virtual PulseAudio and open-studio undo. Physical desktop pending |
