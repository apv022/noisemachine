# Noise Machine

An experimental music workstation for beats, psychedelic textures, electronic music and unusual sounds. Hum an idea, get editable notes, swap instruments, record over it, build a beat, arrange a song, mix it and export it, all in one offline app.

**Status:** runnable. One Go binary with vendored audio libraries holds the audio engine, the command layer, the CLI, a loopback HTTP server and the embedded web UI. See the [studio handoff](docs/HANDOFF.md) for current test results and remaining work.

## Screenshots

The website is [apv022.github.io/noisemachine](https://apv022.github.io/noisemachine/), built
from [`site/`](site/) with [muhssg](https://github.com/apv022/muhssg). The screenshots show an
original demo song made for them.

<p><img src="site/assets/screens/arrange.png" alt="The arrange view with tracks, clips and the transport"></p>
<p><img src="site/assets/screens/notes.png" alt="The note editor" width="49%">
<img src="site/assets/screens/mixer.png" alt="The mixer" width="49%"></p>
<p><img src="site/assets/screens/phone-arrange.png" alt="Arrange on a phone" width="24%">
<img src="site/assets/screens/phone-notes.png" alt="Notes on a phone" width="24%">
<img src="site/assets/screens/phone-mixer.png" alt="The mixer on a phone" width="24%"></p>

More: [capture](site/assets/screens/capture.png), [export](site/assets/screens/export.png),
[library](site/assets/screens/library.png).

## Quick start

```sh
go build -o noisemachine ./cmd/noisemachine     # Go 1.22 or newer, gcc and g++ with cgo enabled
./noisemachine init mysong
./noisemachine serve -C mysong                  # opens http://127.0.0.1:7788 in your browser
```

For a separate Chromium window use `./noisemachine desktop -C mysong`, or `./noisemachine desktop --projects` for Projects. It uses a temporary profile, so grant microphone permissions again on the next launch. Closing the last app window stops the server. Without Chromium it falls back to the default browser and Ctrl-C stops the server. Use `./noisemachine doctor --json` for a read-only environment report.

Optional Linux menu entry: put the binary in its permanent location first, then run `./noisemachine install`. It creates a desktop file in `$XDG_DATA_HOME/applications` and an SVG in `$XDG_DATA_HOME/icons/hicolor/scalable/apps` (default base `~/.local/share`). It refuses to replace different files.

The same project from the terminal, with no browser:

```sh
./noisemachine -C mysong record --stdin --name hook --transcribe --align-start < testdata/hum-hook.wav
./noisemachine -C mysong capabilities           # every command, grouped
./noisemachine -C mysong help note set          # parameters, example and UI controls for one command
./noisemachine -C mysong preview                # headless render to renders/preview.wav
./noisemachine -C mysong export --name first --stems both   # mix, dry + processed stems, MIDI
```

Run the [headless song check](docs/HANDOFF.md#headless-song-acceptance) to exercise discovery, editing, tuning, mixing, mastering, export and undo.

While `serve` or `desktop` is running, point the CLI at the same project folder. Commands go through its server and update the open tab. Leave out `--local` when working alongside someone in the studio. Read `state get` before editing, use the returned IDs and undo unwanted edits in either client. The [open studio check](docs/HANDOFF.md#open-studio-and-cli-acceptance) exercises this workflow with a disposable song.

### Live playback on Linux

In **Mixer**, choose **Use live output** to play the project through the
server's sound device. Press Play or Space. Move a fader while playing to
preview the edit. Gain, pan and continuous Inspector sliders commit once on release. The DSP percentage measures time spent rendering relative to each audio period. Choose **Use browser output** to close the device. Browser
preview remains the default. This switch affects all tabs for that project.

For a running project server, these commands use the same player. Replace
the folder with the project you opened.

```sh
./noisemachine -C mysong audio devices --backend pulse
./noisemachine -C mysong audio set --backend pulse --period 256
./noisemachine -C mysong transport play --beat 0 --click
./noisemachine -C mysong audio status
./noisemachine -C mysong transport stop
./noisemachine -C mysong audio close
```

The requested device period is separate from the output queue. At 48 kHz
and 256 frames the player queues 3,072 frames for playback, or 1,280 with
input enabled, plus device latency. PulseAudio sessions with input enabled
and blocks of 256 frames or fewer request six device periods for scheduling
headroom. At 48 kHz and 256 frames this adds 10.7 ms per full device queue
relative to four periods. Actual latency depends on the backend. Use `audio status` to check the negotiated
device settings, queued target, meter readings and dropout counters. For a
dedicated PulseAudio null sink, see [the live tests](tests/browser/README.md#native-playback).

### Record through the live player

1. Add an audio track and arm it in Arrange. In track settings select input
   1, 2 or stereo 1+2. Choose **Monitor** → **off** for a loopback source.
   For a microphone, use headphones. Auto monitoring follows the punch
   range while recording. Monitoring plays through the track's processing,
   while the recorded source stays dry.
2. In Mixer with browser output selected, pick a PulseAudio input, then
   **Use live output**. The device belongs to the project server. If you
   already use live playback, switch back to browser output before selecting
   the input. Set the count-in in Capture.
3. Choose **Record armed tracks**, then **Stop and keep**. The Mixer adds the
   takes in one undoable edit. With a loop, the newest overlapping pass is
   active. Switch back to browser output to release the device.

From the CLI while the server is running, replace the device ID and track ID
with those from your project. The punch range is optional.

```sh
./noisemachine -C mysong audio devices --backend pulse --capture
./noisemachine -C mysong audio set --input pulse:default --period 256
./noisemachine -C mysong track set --track t1 --armed --monitor off --input 1
./noisemachine -C mysong punch set --start 4 --end 8
./noisemachine -C mysong transport record --beat 0 --countIn 1
# After the performance, stop and use the session ID the command prints.
./noisemachine -C mysong transport stop
./noisemachine -C mysong recording keep --session rec-1234
./noisemachine -C mysong audio close
```

The original session files stay under `.nm/recordings/`. If the process was
killed, run `./noisemachine -C mysong recording list`, then
`./noisemachine -C mysong recording keep --session rec-1234 --recover`.
Recovery places the raw WAV at the start beat, including any count-in. Check
the placement. Headers refresh about once per second, so a very short take
or the end of an interrupted one may be missing. A finished take uses the
saved clock compensation and punch boundaries.

### Projects

Run `./noisemachine projects` to open Projects. Plain `serve` does the same outside a project when no folder is selected. Name a song and click **Create project**. Each new folder under `~/Projects/Noise Machine` contains `project.json`, original recordings and imports in `assets/`, exports in `renders/` and private working files in `.nm/`. Nothing is synced by the app.

Select **Projects** in a launched editor to return. **Rename** changes the display name only. **Remove from recent** forgets an entry without touching its files. Songs under the current root still appear under **In this folder**. Cards show the export directory and saved mix paths.

```sh
./noisemachine projects create "First song"
./noisemachine projects list
song="$HOME/Projects/Noise Machine/First song"
./noisemachine projects inspect "$song"
./noisemachine projects rename "$song" "Evening"
./noisemachine projects open "$song"
```

Approve another root with `./noisemachine projects root "/absolute/folder"`, then refresh and switch between approved roots in the dropdown. To add just one existing project to Recent, run `./noisemachine projects add "/absolute/song"`. Neither operation moves or copies any song. Projects rejects symlinks. The root and recents are saved in the user configuration directory under `noisemachine/projects.json`.

Projects only listens on loopback. It opens editors on separate free loopback ports until you stop the launcher. Browser preferences can start fresh after a restart. For a fixed editor address or an existing explicit folder, continue using `./noisemachine serve -C "$song" --addr 127.0.0.1:7788` on a free port.

### A first song in Guided mode

Start the blank project above and select **Guided**. **Quick tour** can be replayed. The numbered steps can be opened in any order, including from the step menu on a phone.

1. **Hook** – click **Record hook**, allow microphone access, hum a short melody one note at a time and click **Keep take**. **Import WAV** also accepts a solo recording. The original is stored separately and its new track is muted when notes are found.
2. **Compare** – play **Play original**, then **Play notes only**. A gap might be a rest or a missed note. Click a gap, choose the pitch and adjust its start and length in beats, then **Add note**. Use **Undo** to reverse the edit. **Edit on piano roll** opens detailed editing.
3. **Sound** – choose **Guitar-like pluck** to change the sound and hear the hook. These are synthesizer presets. Changes apply to the entire instrument track. Try **Full editor** during playback, then select **Guided** to return to the same song.
4. **Beat** – choose **Add tight drums**. The kit plays on its own first. Select **Hear together** for the combined song. Each click adds a new track. Undo before trying another kit.
5. **Voice** – type or paste words and click **Save lyrics** (up to 4096 UTF-8 bytes). Put on headphones and click **Record vocal** to sing with the backing. Press **Keep take**. Each recording makes a new track. Use Mix to mute unwanted takes.
6. **Tune** – check the selected audio clip. Compare **Before** with **Soft** or **Strong** and **After**. **Off** bypasses correction. The engine targets the nearest chromatic pitch within one semitone for sustained solo notes, leaving slides and unvoiced material alone. Guided settings replace existing tuning settings and cover the entire clip. Use Undo to restore earlier settings.
7. **Mix** – lower the vocal level and select **Play song from start** to hear the balance. **Settings** opens the full track controls. Edits are saved automatically, except unsubmitted form fields such as a lyrics draft.
8. **Finish** – optionally choose **Master for streaming** (−14 LUFS), enter title and artist, then **Save credits**. Select **Export WAV, FLAC and MP3** or **Export song WAV**. Use **Play export** to check it and **Download WAV** to keep a copy. The original export is in the project’s `renders/song-…/mix.wav` folder. To reopen after closing the server, run `./noisemachine serve -C mysong` again.

The standalone server defaults to loopback port 7788. If busy, it prints the actual free loopback URL. Explicit `--addr` choices are respected. Browser preferences such as zoom and mic choice belong to the browser origin, so changing port can start with fresh preferences. Project settings, lyrics, audio and edits live in the project folder. There is no account or remote analysis service.

### Acceptance demos

```sh
NM=$PWD/noisemachine scripts/demo-b.sh /tmp/demo-b         # demo B: a whole song, CLI only (~3–5 s)
NM=$PWD/noisemachine scripts/capture-check.sh               # CLI device capture through a PulseAudio null sink
```

Demo B starts from a blank project and a fixture take. It transcribes the take, fixes a note, swaps the instrument, builds drums and bass, records an overdub, arranges two contrasting sections, automates a filter, mixes, renders a preview, reopens the project and exports WAV, dry and processed stems and MIDI. The same song made only through the web UI (demo A), the UI↔CLI equivalence run and the UI smoke tests live in [tests/browser](tests/browser/README.md). They need a test-only headless Chromium that the app itself never uses.

## What you can do

**Capture and hum-to-notes.**
- Browser microphone with device selection, an input meter, permission and error states, count-in, monitoring off by default, and start, stop and cancel.
- WAV import by file picker or drag and drop.
- From the CLI, `record --stdin` takes WAV or raw PCM, and `record --device X --seconds N` records through a whitelisted local helper (`parec`, `pw-record`, `arecord` or `rec`).
- The original take is always kept.
- Monophonic pitch tracking (YIN) with onset and note segmentation. It ignores silence and breath, and flags low-confidence notes instead of inventing them.
- Candidate notes land on a piano roll. There you can audition them against the raw take, fix octaves, split and merge, change timing and velocity, and quantize to a grid or key.
- "Start at first note" (`--align-start`) moves the notes and the take together past leading silence.
- It is monophonic: chords are not transcribed.


**Independent pitch and duration**

Select a forward audio clip. **Duration ratio** stretches it to a multiple of its original length, so 1.5 makes one second last 1.5 seconds. **Pitch only** changes semitones without changing duration. **Stretch mode** uses shorter windows for drums. Vocal mode uses the live pitch processor for transposition. A nonzero **Formant** also selects vocal pitch processing. Auto and music use the same stereo overlap-add method. Extreme ratios and dense mixes can sound uneven.

```sh
noisemachine clip set --clip c1 --stretch 1.5 --semitones 5 --stretchMode vocal --formant 2
noisemachine undo
```

Clear reverse, varispeed and isolated hit edits first. An explicit length passed with stretch overrides automatic resizing. Trim and split positions follow the source rate. Transforms preserve the original WAV and use the render cache. Source, output and resampled intermediate buffers are each limited to roughly 33.5 million frames for these edits.

**Edit a solo vocal**

Select a forward clip, expand **Vocal notes**, then **Detect notes**. Detection replaces previous note edits. It leaves the dry sound unchanged. **Show source pitch** plots the original pitch. Select a note to adjust MIDI pitch, formant, level, vibrato, drift, glide, mute or timing. Times refer to seconds in the source. Shifting a note can overlap other audio or move it outside the clip. **Snap all to key** uses the project key and scale. Turn off any additional clip tuning if you want to hear these changes alone.

```sh
noisemachine vocal detect --clip c1
noisemachine vocal snap --clip c1 --strength 0.8
noisemachine vocal edit --clip c1 --note v1 --target 69 --drift 0.5
noisemachine vocal reset --clip c1
```

Use the note ID returned by detection. Split and merge adjust boundaries without another analysis pass. Merge keeps the first note’s pitch settings. These controls are for solo lines. Very large shifts, breaths, overlapping voices and extreme vibrato can produce artifacts.

**Layer vocals**

**Add harmony** builds a separate track two scale steps above the detected line. Set the project key and scale first. A chromatic scale gives whole tones. **Add double** creates a lower-level copy delayed by 18 ms and detuned by −7 cents. Both use the original asset. For an uncomped take with a matching guide, detect notes on both clips and choose **Align onsets**. It pairs notes in order, requires equal note counts and moves onsets without stretching note endings. Align before warping or stretching.

In an audio track’s **Effects**, choose a vocal chain and click **Append vocal chain**. The inserts are editable and undo together. Listen for clipping with your own recording and adjust levels as needed.

```sh
noisemachine vocal harmony --clip c1 --steps 2
noisemachine vocal double --clip c1 --delay 18 --cents -7
noisemachine vocal align --clip c3 --guide c1 --strength 0.8
noisemachine vocal chain --track t1 --name pop
```

**Warp and combine takes**

In **Warp markers**, enter source seconds and a destination beat measured from the clip start, for example `0.5=1.25, 1.2=2`. The clip edges stay fixed. Both coordinates must increase. Clear the field before trimming or splitting. A small smoothing window at each join can soften sharp transients.

On the playing take, **Comp sections** accepts another take ID and a song beat range, for example `c1 0.5-1, c3 2-3`. Choose ordered, non-overlapping ranges covered by both takes. Comping uses the alternate source with its pitch, stretch and warp processing and applies the destination clip's envelope and tuning. It skips nested comps. Edges blend for up to 5 ms. Clear the field or pass an empty array to reset.

```sh
noisemachine warp set --clip c2 --markers '[{"src":0.5,"at":1.25}]'
noisemachine clip comp --clip c2 --parts '[{"clip":"c1","from":0.5,"to":1}]'
```

**Move one isolated hit**

Select a forward audio clip and expand **Move isolated hit**. Enter the start and end around the original sound in milliseconds from the clip start. Use a negative shift to play earlier or a positive shift to play later. Click **Move hit**. This example moves the selection 75 ms later without moving either clip edge.

```sh
noisemachine clip move-hit --clip c1 --fromMs 480 --toMs 780 --shiftMs 75
noisemachine clip move-hit --clip c1 --shiftMs 0
```

The second command is **Clear move**. A new move replaces the previous one using original times. Undo restores the previous edit. The renderer reads the selected audio at its original rate and fills the vacated space with silence. The waveform source stays unchanged.

Use quiet gaps around isolated sounds. Both cuts need 2 ms of quiet on either side, and the space used for the move must be quiet on every channel (peak at most −60 dBFS). Quieter background noise can disappear. Choose at least 5 ms and shift by up to 2 seconds, staying inside the clip, recording and fades. Clear the move before splitting, trimming the start or changing the source offset. Looping, grouped takes, reverse, varispeed and tuning are incompatible. This edit uses fixed milliseconds, so it does not follow a beat grid or stretch sustained sound. See the [synthetic timing check](tests/browser/README.md#isolated-hit-timing).

**Tune individual notes in a solo audio clip**

Choose **Marked notes only** in the clip inspector. In **Pitch markers**, enter a time inside each note in seconds from the clip start and its target MIDI pitch, for example `0.45=62, 1.05=65`. Raise **Tune strength** above zero. The equivalent CLI edit for clip `c3` is

```sh
noisemachine clip set --clip c3 --pitchMode markers --pitchAmount 1 \
  --pitchMarkers '[{"at":0.45,"target":62},{"at":1.05,"target":65}]'
```

- Use up to 128 markers in increasing time order. The first marker inside a detected note and the tuning range wins. Clear the field or pass `--pitchMarkers '[]'` to remove them. Trimming the start changes where the times fall on the source.
- Only confident sustained notes within one semitone of the target (MIDI 36–84) are eligible. Unmarked notes, slides and unvoiced audio stay dry. Timing and the source WAV stay intact.
- For automatic tuning, choose **Scale** and set **Clip scale**. The project key root still applies. Use `--pitchMode scale --pitchScale chromatic` or reset with `--pitchScale project`.
- Use a forward clip without looping or varispeed. Long takes are analysed in overlapping windows. A render can retain up to 512 MiB of tuned audio. Set Tune from and Tune to for a smaller region.

**Write and play.**
- Piano roll, and a drum step sequencer with Euclidean and typed rows.
- Tempo map, time signature, metronome, swing, velocity, loop and transpose.
- The instrument collection includes Wave synth, six-operator FM, organ, electric piano, drums and a layered sampler. Try **Library** for sample banks, FM banks and Scala scales.
- Search 239 instrument presets and 86 effect presets by name or tag in the Inspector or use `preset list --search ambient`. Enable **Match preset levels** before selecting a factory instrument to apply a measured starting trim. The reference test uses fixed notes and samples. Check levels with your own music.
- Seeded pattern generation and variation (humanize, thin, fill, ratchet, reverse, invert).
- MIDI file import and export, and Web MIDI step input. For live notes, arm an instrument in Arrange, select **Use live output** and **MIDI in** in Mixer, then **Record armed tracks**. Stop and keep saves new clips alongside existing music. No microphone is required. MIDI is saved on stop and cannot be recovered after a crash.

**Record and arrange.**
- Multitrack timeline with audio and MIDI clips: loop, duplicate, move, trim, split, fades, snapping, markers, sections and section duplicate.
- Overdubs land in take groups, so you can pick a take without deleting the others. **Vocal** shows the waveform and pitch trace. Detect notes, drag a note vertically and adjust drift or vibrato. Use song beats to comp take sections.
- Edits never touch source audio. Assets are stored by content hash and made read-only.
- Recording latency is explicit. Measure it with a click loopback (`record measure-latency`) or set it by hand; it is applied to each new take.

**Mix and finish.**
- Gain, pan, mute, solo, meters, insert reorder and bypass, dry/wet, sends to buses and a master bus.
- Automation of any instrument or effect parameter.
- **Master** offers style chains, meter history, reference comparison and automatic leveling. Export retains these controls.
- Inspector shows static EQ and compressor curves. Explore the talk box, spectral freeze and blur, or load a compatible mono .nam model into Amp model. See [model limits and reference checks](docs/handoff/lanes.md#amp-reference).
- Gain-matched A/B of any insert (`render ab`).
- Export renders the mix, dry and processed stems and MIDI at an explicit sample rate. It includes effect tails and reports peak, loudness and clipped-sample counts.

**Polish.**
- Responsive layout down to a 390 px phone width, with touch targets of at least 36 px.
- Keyboard shortcuts (`?` lists them) and labelled controls.
- Visible save, capture and render state, and recovery after a reload.
- Common controls come first; advanced ones sit behind disclosure.

### Import and export audio

Library and Capture accept WAV, AIFF, FLAC, MP3, Ogg Opus and Ogg Vorbis. The project keeps the original file bytes. The in-process decoders handle imports and reopened projects without launching an external converter.

Choose one or more formats on Export. Leave **Mix LUFS** blank to retain the mix level. When enabled, the loudness target applies only to the mix. The stems retain their original level. **Ceiling dBTP** controls the limiter before encoding. Check the per-file result because resampling and lossy compression can raise peaks. Overshoots produce a warning. For a delivery ceiling, lower the limiter ceiling and measure again if needed.

```sh
noisemachine render formats
noisemachine render export --name deliver --formats wav,flac,aiff,mp3,opus,ogg --bits 24 --lufs -14 --ceiling -1 --stems both
noisemachine asset import --path renders/deliver/mix.flac
```

FLAC supports 16 and 24 bits. Opus uses 48 kHz. MP3 uses a supported rate up to 48 kHz. Set MP3 CBR with `--mp3Kbps 192` or VBR with `--mp3Quality 2`. Opus uses `--opusKbps` and Vorbis uses `--vorbisQuality`. The default remains WAV. Multiple formats share one float render and use more temporary disk space. Prefer fresh export folders. Replacing an export may leave older files of other formats.

### Tag a new export

Open **Release tags** in Export, save the fields, then attach a PNG or JPEG up to 4 MiB and 8192 pixels per side. Each subsequent export, including stems, gets those project tags. The project tempo, major or minor key and plain lyrics are included when tags are enabled. Clear tags to return to untagged output. Imported files stay untouched.

```sh
noisemachine tags set --title Violet --artist Studio --album Demos --track 3 --genre Ambient
noisemachine tags cover --path cover.png
noisemachine tags check
noisemachine tags get
noisemachine render export --name tagged --formats wav,aiff,flac,mp3,opus,ogg
```

Use `tags cover` without arguments to remove artwork or `tags clear` to clear all metadata. The cover is retained as a project asset for undo. The CLI supports additional text fields with `--extra '{"LABEL":"Example"}'`. Field support varies across players. Existing-file tag editing and synchronized lyrics are still pending.

## One command layer for the UI, CLI and agents

Every user-facing operation is a command in `internal/core`: 86 commands, 82 of them with UI controls. The UI, the CLI and the HTTP API all call the same `Engine.Exec`. Each call validates its arguments, applies them to a copy of the project, validates the whole project, diffs it, records undo and saves atomically.

- **Discovery:** `capabilities --json` prints the manifest. `schema <command>` prints its JSON Schema. `help <command>` lists parameters, an example and the UI controls that call it. The manifest is also served at `GET /api/v1/capabilities`.
- **Safety:**
  - `--dry-run` shows the diff without saving.
  - `--expect-revision N` refuses a stale write (exit code 3).
  - `batch` applies several commands atomically as one undo step, with `$N.field` references between them.
  - `undo` and `redo` step through history; `history list` shows the steps.
- **Long work:** exports, previews and analysis run as jobs with progress and cancel (`--async`, `job status`, `job cancel`).
- **Results:** responses carry real outputs: ids, absolute paths, durations, peak, loudness and clipped-sample counts. Errors name the parameter and say how to fix it.
- **Playback:**
  - `playback play`, `stop` and `seek` control attached browser tabs.
  - `playback clients` reports whether each tab's audio is unlocked; a browser needs one click first.
  - With no tab attached, `play` plays the render through a local helper (`paplay`, `pw-play`, `aplay`, `afplay` or `play`). If none is available, it says so.
  - `preview` renders an audible WAV headlessly either way.

Raygent or any other agent can drive it from the CLI or the HTTP API. There is no built-in chatbot, and nothing is sent to a model.

The [UI ↔ CLI coverage matrix](docs/coverage.md) is generated from the manifest and the test reports (see [AGENTS.md](AGENTS.md)). `go test ./web` fails if a UI control calls a command that doesn't exist, or if a command names a UI control that isn't there.

## Security

- The server binds to loopback by default.
- Every API call needs the per-run token, which is stored in `.nm/server.json`.
- Host and Origin headers are checked, mutations must be JSON, and the content security policy is `default-src 'self'`.
- Listening beyond loopback needs an explicit `--allow-remote`, and the token is still required.
- Uploads and decoding are size-bounded, paths are confined to the project folder, and imported projects are validated.
- No shell is ever run. Capture and playback helpers come from a fixed list and are started directly.
- Saves are atomic. Temp files left by an interrupted save are cleaned up when the project opens.

## Project format

A project is a portable folder:

```
mysong/
  project.json   versioned JSON (format version 1): tracks, clips, notes, instruments, effects,
                 sends, automation, tempo map, sections, markers, takes and presets, with stable ids
  assets/        imported and recorded audio: content-addressed, read-only, referenced by relative path
  renders/       preview.wav and exports (renders/<name>/mix.wav, song.mid, stems/, stems-dry/, report.json)
  .nm/           undo history, upload staging and the server lock
```

All randomness that affects sound or patterns takes a seed, so renders are reproducible. Sol is not required; the folder is meant to sync as is.

## Measured on this build

Hardware: a 4-core Intel Xeon at 2.1 GHz with 15 GB of RAM (cloud container, no sound card), Go 1.27.5 and headless Chromium 158.

| What | Result |
|---|---|
| Hum to editable notes in the browser (stop to notes on the piano roll) | 214 ms (analysis: 93 ms); 214–245 ms over three runs |
| Play click to sound in the browser | 0.89–0.99 s (the whole song is rendered first) |
| Playback drift over 3 s in the browser | −14 to −34 ms |
| Export click to result in the browser (mix, 10 stems, MIDI) | 1.5–1.9 s |
| Demo B, a whole song from blank, CLI | ~3 s; 4.9 s from a clean checkout with the network disabled |
| Render speed, 20 tracks / 480 clips / 7,680 notes | 96 s of music in 14–19 s (5–7× realtime) |
| That project in the UI: load / one edit round trip (median) | 0.32–0.52 s / 0.35–0.50 s |
| Clean build | 3.6 s |
| Demo A (browser) vs demo B (CLI) | Drums and bass stems bit-identical; mix within 0.12 LU; 118 = 118 MIDI notes; worst hook onset 8.8 ms (28 ms in an earlier run; tolerance 40 ms) |
| UI ↔ CLI equivalence | 64 operations with no state differences; MIDI and mix byte-identical |
| Exported mix peaks | −1.00 dBFS sample peak, 0 clipped samples; true peak +0.02 dBTP (the limiter is sample-peak, see TASKS.md) |
| CLI device capture vs the same file | the same 7 notes, onsets within 0.1 ms (virtual PulseAudio device) |

The reports behind these numbers, from the final run on this build, are in [docs/evidence](docs/evidence).

**Not verified:** a real microphone, MIDI hardware, Firefox, Safari and phones were not available here.
- Browser capture ran through Chromium's file-backed fake capture device.
- MIDI input was tested with a simulated Web MIDI device.
- CLI capture was tested through a PulseAudio null sink.

## Licenses

- **Code** — APV licenses the APV-owned Noise Machine code under the [GNU General Public License, version 3 only](LICENSE) (`GPL-3.0-only`), without warranty. Third-party code retains its own terms. See the [binary distribution checklist](docs/DISTRIBUTION.md).
- **Dependencies** are [vendored with their licenses](THIRD_PARTY.md). Native playback opens the installed Linux audio backend at run time.
- **Test-only tools:** the browser tests use puppeteer-core (Apache-2.0) and @sparticuz/chromium (MIT, bundling Chromium under BSD-3-Clause and other licenses). They are installed only for tests and never shipped.
- **Sounds and presets:** all instruments are synthesized in code. The presets are original. No samples are bundled.
- **Test audio:** `testdata/*.wav` are synthetic takes generated by `tools/mkfixture` and dedicated to the public domain (CC0).
- **Models:** none. Pitch tracking is classic signal processing, so there is nothing to download.

## Direction

Local-first, offline, private and free. A beginner should get a playable beat in minutes, then be able to open up every parameter. The sound leans experimental: evolving pads, granular textures, resonant filters, tape delay, reverse samples, polyrhythms and seeded variation. Genres are starting points, not rules. AI is optional and external: agents use the same commands as people, and the app stays fully useful without them.

Non-goals for now: a plugin host, a big sample library, cloud accounts and polyphonic transcription.

### Export a range

In Export, apply a preset, choose a range and open **Trim, fades and checksums**. Or use the CLI with IDs from your project.

```sh
noisemachine -C "$song" render presets
noisemachine -C "$song" render export --name verse --preset streaming --section sec1 --trimDb -65 --fadeOut .2 --padEnd .5 --checksums
(cd "$song/renders/verse" && sha256sum -c SHA256SUMS)
```

Use `--marker m1` to end at the next marker or the song end. Effect tails still apply unless you choose `--tail none`. The mix determines trim points. Fades run inside those edges, followed by padding. Stems keep the same timing. Optional MIDI always covers the full song. Choose a fresh folder name for each delivery to avoid retaining earlier formats.

### Master a mix

Open **Export → Mastering**. Analyze first. Optionally balance the direct output faders or append a warm, open or punch chain. Auto master adds an editable true-peak limiter and measures the entire mix again until it reaches the target. Undo before trying another setting to avoid stacking processors. Leave export normalization off to hear the master as measured.

```sh
noisemachine -C "$song" master analyze
noisemachine -C "$song" master auto --target streaming
noisemachine -C "$song" render export --name mastered
```

The streaming target is −14 LUFS, podcast −16, CD −10, loud −9 and club −8. The CLI accepts custom `--lufs` and `--ceiling`. A failed target leaves the project unchanged. To match another recording, import it in Library and select it under Mastering. Match uses bass and treble shelves bounded to ±4 dB and targets the reference loudness. Balance uses RMS and peak readings for audible channels routed directly to master. It skips locked, grouped or gain-automated channels. Check the result by ear.

**Mixer → Effect chains** appends editable inserts, including built-in drum, bass, bus, vocal and master chains. Save takes a project-local copy of all inserts on the selected channel. Removing a saved chain keeps applied copies. Faders and automation are separate. The CLI commands are `chain list`, `chain apply --track t1 --name drum-punch`, `chain save --track t1 --name Custom` and `chain remove --name Custom`.

**Meter history** in Export → Mastering analyzes the full render. Move the time slider to inspect a spectrum and stereo scope. The plots sample up to about 500 instants. Loudness and true peak use all frames. K-14 and VU are digital approximations with 0 VU calibrated to a −18 dBFS sine wave. Run `master meters --json` to get the same snapshots in the CLI.

### Edit and print audio

Select an audio clip and expand **Levels, channels and crossfade**. Enter one pair of seconds and dB per line to set a gain curve. Crossfade uses the overlap with the next clip on the track. Normalize measures the clip before track effects. RMS and LUFS targets can push peaks above full scale.

Select the track name for **Render track**. Freeze renders clips and inserts and keeps the originals for unfreezing. Bounce creates an audio track and mutes the source. Join replaces every clip on an audio track with one clip before inserts. These actions support undo. Use an unlocked, ungrouped track with one output and no sidechained inserts.

**Arrange → Ripple** inserts or cuts beats across all tracks. Clips crossing the boundaries split, and held notes restart after the edit. Move tempo changes out of cuts and print complex clips first. Enter a clip’s start beat to align it or change its source offset to slip audio. **Audio track Inspector → Generate sound** adds a tone, noise, chirp, DTMF sequence, silence, beat clicks or a riser, up to two minutes per clip.

**Mixer → Groups and scenes** links tracks to a VCA fader, mute and solo. Mixer scenes save channel levels, pan, mute, solo, trim, polarity, width, inserts and sends. Recall affects surviving channels and leaves clips, instrument settings, automation and groups alone. Track Inspector offers input trim, stereo width and polarity. When adding an automation point, choose the curve to the next point.

**Arrange → Launcher** saves one clip per participating track. With Mixer live output enabled, launch immediately, on the next beat or on the next bar. Each clip loops at the tempo when prepared. Other tracks follow the arrangement. Stop clears live overrides. Write clips adds copies starting at the chosen beat. Remove the row before deleting its source clips.

### Save and restore a song

Library → Snapshots and copies saves named snapshots in the project. Recall preserves the current asset library and supports undo. Save a copy and Create ZIP use fresh names under `renders/`. Each includes the current project and its assets, including snapshots. Undo history and previous exports stay in the original folder. Unpack reads a ZIP from `renders/`, checks asset hashes and writes to a new folder there. Extraction is limited to 8 GiB overall and 1 GiB per asset.

```sh
noisemachine -C "$song" snapshot save --name First
noisemachine -C "$song" project archive --name session
noisemachine -C "$song" project unpack --archive session.zip --name reopened
noisemachine -C "$song/renders/reopened" snapshot restore --name First
```

### Start a song and export notation

In an empty project open Library and pick a four-bar starter. Select an instrument track in Arrange and expand **Score** in Inspector. The treble staff previews pitch and onset for the first 64 bars. MusicXML and LilyPond files use the expanded MIDI events, one instrument and a constant time signature. MusicXML includes note lyrics. Files are written to `renders/` with a fresh name. In **Export → Timed lyrics**, enter a starting beat and text per line, save and export LRC or SRT.

**Library → Import FM bank** reads single DX7 voices and banks from .syx files. The CLI accepts `fm import --path voice.syx`. Choose the FM synth and a preset in the track Inspector. Imported settings are saved with the project.

The instrument selector includes organ, electric piano, pluck, modal bell, mallet, strings, brass, choir, chip and 808 bass. Each offers five tone variants with natural, short, swell and trail envelopes. The level tests use the same three-note chord for every setting. Check the mix after changing pitch, density or effects.

**Studio drum kit** adds kick sub, stick attack and pitch variation to the synthesized drums. Select a kit preset, create an effect bus, then open Piece outputs in Inspector to route individual pieces. Run `drum output --track t1 --part kick --bus t2` or omit the bus to return the kick to the kit.
