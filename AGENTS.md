# Working on Noise Machine

Instructions for people and coding agents changing this repo. Remaining work is in TASKS.md, ranked.

## Rules

- Linux only, and it must build and run on a clean Ubuntu. No Windows, macOS or mobile work.
- Go for everything we write. C is allowed for vendored audio libraries only, through cgo, with sources in the repo and listed in THIRD_PARTY.md (permissive or LGPL). System libraries that every desktop has may be opened at run time with a fallback, never required at build time.
- Reference apps (docs/features) are for behaviour and settings. Most are GPL: never copy or translate their code.
- The UI is vanilla HTML/CSS/JS embedded with `go:embed` and built from the vendored `ui-kit`: no Node, npm, bundler, CDN or framework in the app. Node appears only in `tests/browser`, as a test-only harness.
- One engine: `internal/render.Stream`. Offline renders and live playback both drive it block by block, so what you hear is what you export. Never add a second DSP implementation in the browser.
- New sounds register themselves: a `catalog.Kind` from an init in `internal/catalog`, and a constructor from an init in `internal/dsp`, under the same type name. `internal/dsp/registry.go` lists the optional interfaces (sidechain and musical context, files, curves, modulation, tuning, controllers, parts, live readings).
- Audio code: no allocation, locks, maps built per block, or I/O inside `Process`.
- docs/features is the map of what exists. Change a row's status in the same commit as the feature.
- One command layer: every user-facing operation is a command in `internal/core` (`Register(&Command{...})`). The UI, CLI and HTTP API all call `Engine.Exec`. A new UI control must call `act('<ui-id>', '<command>', …)`, and the command must list that id in `UI`. `go test ./web` fails if either side is missing.
- Commands validate their arguments and change a cloned project. The engine then validates the whole project, diffs, saves atomically and records undo. Return real results (ids, paths, measured stats), never just "ok".
- Source audio is immutable. Imported and recorded assets are stored content-addressed under `assets/` and made read-only. Edits are non-destructive: clip offsets, fades, reverse, pitch.
- Randomness that affects sound or patterns takes an explicit seed.
- Security:
  - Loopback by default, a token on every API call, Host/Origin checks and JSON-only mutations.
  - Bounded uploads, paths confined to the project folder, and no shell execution.
  - Capture and playback helpers are a fixed whitelist, started without a shell.
- Commit as the repo owner, with no co-author trailers.

## Layout

| Path | What |
|---|---|
| `cmd/noisemachine` | main |
| `internal/model` | project format (versioned JSON), validation, tempo map |
| `internal/store` | project folder, atomic saves, assets, undo snapshots |
| `internal/core` | command layer, manifest, jobs, batches, undo/redo, diff |
| `internal/catalog` | instrument and effect definitions, built-in presets |
| `internal/render` | the engine (`Stream`), offline renderer, stems, sinks |
| `internal/dsp` | synths, drums, sampler/granular, effects |
| `internal/analysis` | monophonic pitch tracking and note segmentation |
| `internal/midifile` | Standard MIDI File read/write |
| `internal/capture` | local capture/playback through whitelisted helpers |
| `internal/server` | loopback HTTP API, SSE events, playback client registry |
| `internal/cli` | command line |
| `internal/uicov` | scans the UI for command calls (used by tests and covmatrix) |
| `web/` | browser UI (`web/static`) and its coverage test |
| `tools/mkfixture` | regenerates `testdata/` (synthetic CC0 takes) |
| `tools/covmatrix` | generates `docs/coverage.md` |
| `scripts/` | demo B and the capture check |
| `tests/browser/` | test-only headless Chromium: demo A, demo comparison, UI↔CLI equivalence, smoke |

## Checks

Run these before pushing:

```sh
go vet ./... && gofmt -l . && go test ./...
go build -o /tmp/nm ./cmd/noisemachine
NM=/tmp/nm scripts/demo-b.sh /tmp/demo-b
NM=/tmp/nm scripts/capture-check.sh            # needs PulseAudio (pulseaudio, paplay, pactl)
```

Browser checks (see tests/browser/README.md for setup):

```sh
cd tests/browser
NM=/tmp/nm node equivalence.mjs                 # every op through the UI and the CLI, compared
NM=/tmp/nm node smoke.mjs                       # shortcuts, stale revisions, touch layout, medium project
NM=/tmp/nm node demo-a.mjs /tmp/nm-demo-a       # acceptance demo A, browser only
NM=/tmp/nm node compare.mjs /tmp/nm-demo-a /tmp/nm-demo-b
```

Regenerate the coverage matrix after changing commands or UI controls:

```sh
NM_TRACE=/tmp/demo-b-trace.jsonl NM=/tmp/nm scripts/demo-b.sh /tmp/nm-demo-b
go run ./tools/covmatrix -equiv /tmp/nm-equiv/equivalence-report.json \
  -demoa /tmp/nm-demo-a/demo-a-report.json -smoke /tmp/nm-smoke/smoke-report.json \
  -trace /tmp/demo-b-trace.jsonl > docs/coverage.md
```

Offline check: run the build, tests and demo B in a network namespace with only loopback up (for example `unshare -rn` plus `ip link set lo up`).
