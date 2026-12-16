# Working on Noise Machine

Instructions for people and coding agents changing this repo.

## Rules

- Go standard library only, no cgo. The web UI is vanilla HTML/CSS/JS embedded with `go:embed`: no Node, npm, bundler, CDN or framework.
- One render path: `internal/render` is the authoritative engine. Never add a second DSP implementation in the browser; the UI plays buffers the server renders.
- One command layer: every user-facing operation is a command in `internal/core` (`Register(&Command{...})`). The UI, CLI and HTTP API all call `Engine.Exec`. A new UI control must name its command's `UI` id, and the coverage test fails if a UI control has no command.
- Commands validate their arguments, mutate a cloned project, and the engine validates the whole project, diffs, saves atomically and records undo. Return real results (ids, paths, measured stats), never just "ok".
- Source audio is immutable: imported/recorded assets are stored content-addressed under `assets/` and made read-only. Edits are non-destructive (clip offsets, fades, reverse, pitch).
- Randomness that affects sound or patterns takes an explicit seed.
- Security: loopback by default, token on every API call, Host/Origin checks, JSON-only mutations, bounded uploads, paths confined to the project folder, no shell execution. Capture/playback helpers are a fixed whitelist started without a shell.
- Commit as the repo owner; no co-author trailers.

## Layout

| Path | What |
|---|---|
| `cmd/noisemachine` | main |
| `internal/model` | project format (versioned JSON), validation, tempo map |
| `internal/store` | project folder, atomic saves, assets, undo snapshots |
| `internal/core` | command layer, manifest, jobs, batches, undo/redo |
| `internal/render` | offline renderer, stems, sinks |
| `internal/dsp` | synths, drums, sampler/granular, effects |
| `internal/analysis` | monophonic pitch tracking and note segmentation |
| `internal/midifile` | Standard MIDI File read/write |
| `internal/capture` | local capture/playback through whitelisted helpers |
| `internal/server` | loopback HTTP API, SSE events, playback client registry |
| `internal/cli` | command line |
| `web/` | browser UI |
| `testdata/` | synthetic takes (CC0), regenerate with `go run ./tools/mkfixture testdata` |
| `scripts/` | acceptance demos and test helpers |

## Checks

```sh
go vet ./... && go test ./...
NM=$(pwd)/noisemachine scripts/demo-b.sh /tmp/demo-b
```
