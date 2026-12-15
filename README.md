# Noise Machine

An experimental, open-source music-making environment for creating beats, psychedelic textures, electronic music and unusual sounds with or without AI.

**Status:** Concept and tentative roadmap. No implementation yet.

## Vision

Make music creation accessible to people without formal production experience while keeping the underlying tools powerful enough for experimentation. AI should help generate and manipulate editable musical ideas, not replace the musician or require a proprietary service.

## Development ethos

- Local-first, offline-capable, privacy-preserving and free/open-source.
- Minimize dependencies. Prefer standard libraries, browser-native APIs and small, audited, vendored dependencies where necessary.
- Prefer Go for a portable backend and tooling, with vanilla HTML, CSS and JavaScript for the interface. No Node.js runtime, npm dependency tree, Electron or mandatory build framework.
- Use the Web Audio API for initial playback, synthesis and effects; evaluate native audio or DSP code only where measurable limitations justify it.
- Keep the audio engine, project format, UI and AI integrations modular. Avoid vendor lock-in.
- The application must remain useful without AI, API keys, accounts or internet access.
- Keep the interface intuitive, responsive and visually restrained. Desktop first, with touch-friendly controls and a path to mobile.
- Never sacrifice audio timing, safety or correctness merely to avoid a small necessary dependency.

## Creative direction

- Drum machines, basslines, synths, sampling, looping and arrangement.
- Psychedelic and experimental sounds: evolving pads, granular textures, resonant filters, tape-style delay, reverb, modulation, reverse samples, polyrhythms and unexpected rhythmic variations.
- A beginner should be able to make a playable beat within minutes, then explore and change every parameter.
- Treat genres and moods as starting points, not constraints.

## MVP

1. Transport controls: play, pause, BPM and loop.
2. A 16-step sequencer with kick, snare, hi-hat and synth/bass tracks.
3. Built-in synthesized sounds and local sample import.
4. Per-track volume, pan, mute and solo; basic filter, delay and reverb.
5. Editable patterns with velocity, swing and deterministic seeded variation.
6. Save and reopen projects locally using a documented, versioned JSON format.
7. Export audio to WAV; investigate MIDI interchange as the next milestone.
8. AI assistant that generates editable patterns and parameter changes from natural language, with preview, undo and explicit application.

Example prompt: "Create a hypnotic 105 BPM beat with a rolling bassline, syncopated percussion, washed-out pads and slowly evolving stereo delay."

## Tentative architecture

- Go: optional local HTTP server, project management, provider adapters and CLI; aim for a self-contained binary with embedded UI assets.
- Browser: sequencer, arrangement interface, Web Audio scheduling, synthesis and effects. Use AudioWorklet where needed for custom processing; keep heavy work off the UI thread.
- Project schema: tracks, patterns, instruments, automation, effects, tempo and sample references. Validate changes, use stable IDs, version the schema and support reproducible playback.
- AI: provider-neutral structured commands, validated against the project schema. Start with symbolic music generation (notes, steps, parameters) rather than expensive waveform generation. Support a local model endpoint and optional remote providers. No automatic upload of projects or samples.
- Export: offline rendering where supported; check WAV output, timing and gain staging. Avoid clipping and provide a master gain control.

## Roadmap

- Phase 0: Research existing FOSS tools (LMMS, Ardour, Hydrogen, Surge XT, SuperCollider, Strudel and the Web Audio ecosystem). Compare licenses, architectures and workflows before adopting code.
- Phase 1: Build a standalone sequencer and sound engine; ship a usable local prototype.
- Phase 2: Add AI pattern generation, variation, editing, undo and reproducible seeds.
- Phase 3: Add timeline/arrangement, automation, sample manipulation and richer psychedelic effects.
- Phase 4: Explore optional local open-weight music/audio models, MIDI, native audio and collaboration if justified by user needs.

## Acceptance criteria

- Create, play, edit, save, reopen and export a short original beat without an internet connection.
- Playback remains stable under normal UI activity; test timing, CPU usage and browser compatibility.
- AI outputs are editable, validated, reversible and never required for manual workflows.
- Include clear setup instructions, tests for project serialization and generated commands, and an audio smoke test.
- Track third-party code, model, and sample licenses separately. Use original or appropriately licensed bundled sounds. Choose a project license before claiming an open-source release.

## Non-goals for the first release

A full DAW replacement, training a foundation model, plugin marketplace, cloud accounts, automatic mastering or mobile-native audio infrastructure.

Architecture and licensing choices are provisional until the research and prototype phases are complete.
