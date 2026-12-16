# Noise Machine

An experimental, open-source music-making environment for creating beats, psychedelic textures, electronic music and unusual sounds with or without AI.

**Status:** Work in progress. The Go engine, command layer, CLI and headless renderer run today; the web UI is being built. See [What runs today](#what-runs-today) and [TASKS.md](TASKS.md).

## What runs today

One Go binary (stdlib only, no cgo) holds the audio engine, a versioned command layer, the CLI and a loopback HTTP server. The Go renderer is the only render path: exports, stems, previews and the browser's playback buffers all come from it.

```sh
go build -o noisemachine ./cmd/noisemachine      # Go 1.22+
./noisemachine init mysong
cd mysong
../noisemachine record --stdin --name hook --transcribe < ../testdata/hum-hook.wav   # hum -> editable notes
../noisemachine capabilities                      # every command, grouped
../noisemachine help note set                     # parameters for one command
../noisemachine export --name first --stems both  # mix + stems + MIDI under renders/first/
../noisemachine serve                             # web UI on http://127.0.0.1:7777 (in progress)
```

`scripts/demo-b.sh` builds a whole song from a blank project with the CLI only (hum, transcribe, fix a note, swap the instrument, drums, bass, overdub, two sections, automation, mix, preview, reopen, export).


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

## Agent-first capability contract

Every meaningful music-production operation available in the UI must also be available to an external agent through a documented, machine-readable interface. Treat the UI and agents as equal clients of the same application core, not as separate implementations.

- Define a versioned command/query API and capability manifest from day one. Commands cover project creation, track/instrument management, sequencing, effects, automation, arrangement, transport, sample import, saving, exporting and undo/redo. Queries expose project state, available instruments and effects, parameter ranges, playback status and render results.
- Use a small local HTTP/JSON API (with a CLI or optional MCP adapter over the same API). Raygent and other agents should be able to discover and invoke capabilities without browser automation, a particular LLM provider or a built-in chat UI.
- UI actions must use the same validation, state transitions and undo history as agent commands. No hidden UI-only editing functionality. Keep presentation-only details such as panel layout separate.
- Support typed inputs, structured errors, stable IDs, bounded batch operations, revision checks, previews/diffs and explicit undo. Return actual results rather than claiming success before execution.
- Expose audio preview and export to agents. Browser-only playback may require a connected playback client and an initial human gesture due to browser autoplay rules; report that constraint explicitly. Provide a headless rendering path if needed for unattended audio export, without pretending that a browser-local audio graph is remotely controllable when it is not.
- Default to loopback-only access for the local server. Require explicit authentication and authorization for remote access; constrain sample imports to authorized files and never expose arbitrary shell execution or unrestricted filesystem access.
- Test capability parity: for each user-facing musical action, demonstrate an equivalent agent call and compare the resulting state. An agent should be able to create a complete track from an empty project, render it, inspect the result, and revise it without touching the UI.

## Web-first UI and dependency policy

- Ship a lightweight web app that runs in modern browsers on Linux, Windows, macOS, Android and iOS, subject to device/browser audio support. Prefer a portable Go binary serving embedded static assets; no separate frontend build pipeline. Keep the web client usable on another device with explicitly authorized access.
- Reuse the existing [UI kit](https://github.com/apv022/ui-kit) as the design reference; verify its current interface before implementation. Prefer vanilla JavaScript and CSS. A small, pinned, locally vendored Alpine.js build is acceptable only if it materially simplifies the interface. No npm install, CDN dependency, Node runtime, Electron or mandatory framework.
- Keep the initial UI deliberately simple: transport, tracks, step grid, instrument/effect controls, save and export. Use progressive disclosure for advanced sound design. Ensure responsive layouts, touch scrolling and accessible controls; do not clone a traditional DAW's complexity.
- Keep the dependency tree shallow and document every exception, version, license and justification. Do not create a separate dependency-heavy agent stack.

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
8. Public command/query API with full UI capability parity; optional external agent integration for natural-language generation of editable patterns and parameters, with preview and undo.

Example prompt: "Create a hypnotic 105 BPM beat with a rolling bassline, syncopated percussion, washed-out pads and slowly evolving stereo delay."

## Tentative architecture

- Go: optional local HTTP server, project management, provider adapters and CLI; aim for a self-contained binary with embedded UI assets.
- Browser: sequencer, arrangement interface, Web Audio scheduling, synthesis and effects. Use AudioWorklet where needed for custom processing; keep heavy work off the UI thread.
- Project schema: tracks, patterns, instruments, automation, effects, tempo and sample references. Validate changes, use stable IDs, version the schema and support reproducible playback.
- AI: provider-neutral structured commands, validated against the project schema. Start with symbolic music generation (notes, steps, parameters) rather than expensive waveform generation. Support a local model endpoint and optional remote providers. No automatic upload of projects or samples.
- Export: offline rendering where supported; check WAV output, timing and gain staging. Avoid clipping and provide a master gain control.

## Roadmap

- Phase 0: Research existing FOSS tools (LMMS, Ardour, Hydrogen, Surge XT, SuperCollider, Strudel and the Web Audio ecosystem). Compare licenses, architectures and workflows before adopting code.
- Phase 1: Build the shared command/query core, web sequencer and sound engine together; ship a usable local prototype with agent parity.
- Phase 2: Add external agent integration, pattern generation, variation, editing, undo and reproducible seeds.
- Phase 3: Add timeline/arrangement, automation, sample manipulation and richer psychedelic effects.
- Phase 4: Explore optional local open-weight music/audio models, MIDI, native audio and collaboration if justified by user needs.

## Acceptance criteria

- Create, play, edit, save, reopen and export a short original beat without an internet connection.
- Playback remains stable under normal UI activity; test timing, CPU usage and browser compatibility.
- AI outputs are editable, validated, reversible and never required for manual workflows.
- Every musical UI operation has an equivalent discoverable agent operation, tested against the same state and validation rules.
- Include clear setup instructions, tests for project serialization and generated commands, and an audio smoke test.
- Track third-party code, model, and sample licenses separately. Use original or appropriately licensed bundled sounds. Choose a project license before claiming an open-source release.

## Non-goals for the first release

A full DAW replacement, training a foundation model, plugin marketplace, cloud accounts, automatic mastering or mobile-native audio infrastructure.

Architecture and licensing choices are provisional until the research and prototype phases are complete.
