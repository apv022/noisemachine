# Feature matrix

What the open-source studio apps do, stage by stage, and where Noise Machine stands. Each stage has its own file so work on different areas stays separate.

Status: **have** = in the app and covered by a test. **partial** = usable, with the gap named. **branch** = written and tested on the `wip/` branch named in the notes, not on master yet; the notes say what is missing around it. **left** = not built. **out** = deliberately not planned, with the reason.
`go run ./tools/featcount` prints the totals. When a branch is merged, move its rows to `have` or `partial`. The plan is in [HANDOFF.md](../HANDOFF.md).

| File | Stage |
|---|---|
| [01-idea.md](01-idea.md) | Hum or play an idea, notes, piano roll, notation |
| [02-beat-instruments.md](02-beat-instruments.md) | Drums, sequencing, synths, samplers |
| [03-record-arrange.md](03-record-arrange.md) | Audio devices, recording, editing, arranging |
| [04-vocals-repair.md](04-vocals-repair.md) | Pitch correction, vocal chains, clean-up, stems |
| [05-effects.md](05-effects.md) | Every built-in effect |
| [06-mix-master.md](06-mix-master.md) | Mixer, automation, metering, mastering |
| [07-export-tag.md](07-export-tag.md) | Formats, metadata, delivery |
| [08-app.md](08-app.md) | Desktop shell, workflow, performance |

## Reference set and why

One app per stage of the path from a hum to a tagged file, choosing the one other open-source projects are measured against. Twelve cover the whole path.

| Stage | Reference | Why this one |
|---|---|---|
| Record, edit, mix, automate, export | **Ardour** | The most complete open-source DAW and the Linux standard for recording and mixing |
| Beat and song building | **LMMS** | Closest to FL Studio: patterns, piano roll, built-in synths, automation |
| Drum machine | **Hydrogen** | Pattern editor, kits, humanise, per-instrument layers |
| Synthesis | **Surge XT** | Deepest open synth: many oscillators, modulation of everything, large effect list |
| Sample instruments | **sfizz** | The reference SFZ player; SoundFont 2 covers the rest of the free libraries |
| Audio editing and repair | **Audacity / Tenacity** | Selection editing, noise reduction, labels, analysis |
| Mixing and mastering effects | **LSP Plugins**, **x42**, **Airwindows** | Full dynamics, EQ, meter and mastering set |
| Space | **Dragonfly Reverb** | Hall, room, plate and early reflections |
| Vocal tuning | **x42-autotune (fat1)** | The standard live pitch corrector on Linux |
| Guitar and bass | **Guitarix**, **Neural Amp Modeler** | Amp, cabinet and pedal chain; neural amp files |
| Stem splitting | **Demucs**, **Open-Unmix** | Reference separation models |
| Score, tags | **MuseScore**, **MusicBrainz Picard** | Notation export; metadata on every format |

Not used as references: trackers, modular patchers (VCV Rack, Pure Data), live coding (Sonic Pi, TidalCycles) and DJ mixing (Mixxx). They are other ways to work, not steps between a hum and a finished file.

These apps are references for behaviour, workflow and system settings. Most are GPL, so none of their code is copied here; algorithms are written from published descriptions. Vendored libraries are permissive or LGPL and listed in [THIRD_PARTY.md](../../THIRD_PARTY.md).
