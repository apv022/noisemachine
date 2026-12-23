package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/codec"
	"github.com/apv022/noisemachine/internal/midifile"
	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/render"
	"github.com/apv022/noisemachine/internal/store"
)

// MaxPreviewSeconds bounds an in-memory preview render.
const MaxPreviewSeconds = 20 * 60

// resolveInput turns a user path into a readable regular file. Absolute paths
// are allowed (CLI and agents pass their own files); relative paths are
// resolved inside the project folder.
func resolveInput(c *Ctx, p string, maxBytes int64, exts ...string) (string, error) {
	if p == "" {
		return "", Errf("invalid", "a file path is required").WithParam("path")
	}
	var full string
	if filepath.IsAbs(p) {
		full = filepath.Clean(p)
	} else {
		var err error
		full, err = c.Store().Path(p)
		if err != nil {
			return "", Errf("invalid_path", "%v", err).WithParam("path").WithHint("pass an absolute path, or a path inside the project folder")
		}
	}
	st, err := os.Stat(full)
	if err != nil {
		return "", Errf("not_found", "cannot read %s: %v", p, err).WithParam("path")
	}
	if !st.Mode().IsRegular() {
		return "", Errf("invalid_path", "%s is not a regular file", p).WithParam("path")
	}
	if st.Size() > maxBytes {
		return "", Errf("too_large", "%s is %d bytes; the limit is %d", p, st.Size(), maxBytes).WithParam("path")
	}
	if len(exts) > 0 {
		ext := strings.ToLower(filepath.Ext(full))
		ok := false
		for _, e := range exts {
			ok = ok || ext == e
		}
		if !ok {
			return "", Errf("unsupported", "%s: expected a %s file", p, strings.Join(exts, " or ")).WithParam("path")
		}
	}
	return full, nil
}

var safeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func fileSlug(s string) string {
	s = strings.Trim(safeName.ReplaceAllString(s, "-"), "-.")
	if s == "" {
		s = "x"
	}
	if len(s) > 48 {
		s = s[:48]
	}
	return s
}

func (c *Ctx) loader() render.AssetLoader {
	return func(id string) (*audio.Buffer, error) { return c.Store().LoadAsset(c.P, id) }
}

func (c *Ctx) blobs() func(string) ([]byte, error) {
	return func(id string) ([]byte, error) { return c.Store().LoadBlob(c.P, id) }
}

func rel(c *Ctx, full string) string {
	r, err := filepath.Rel(c.Store().Dir, full)
	if err != nil {
		return full
	}
	return filepath.ToSlash(r)
}

func init() {
	// ---------- assets ----------
	Register(&Command{Name: "asset.import", Group: "asset", Summary: "Import WAV, AIFF, FLAC, MP3, Opus or Vorbis into the project (original bytes kept, read-only)", Mutates: true,
		UI:     []string{"capture:import-wav", "capture:drop-wav", "capture:upload-take", "timeline:drop-asset", "sampler:drop-wav"},
		Params: []Param{req(pPath("path", "Audio file to import (absolute, or relative to the project)")), pStr("name", "Asset name"), pStr("license", "License of the audio (e.g. CC0-1.0, own recording)"), def(pEnum("origin", "How the audio was made", "imported", "recorded"), "imported")},
		Run: func(c *Ctx) (any, error) {
			full, err := resolveInput(c, c.Args.String("path"), store.MaxImportBytes, audio.FileExts()...)
			if err != nil {
				return nil, err
			}
			data, err := os.ReadFile(full)
			if err != nil {
				return nil, Errf("io", "%v", err)
			}
			name := c.Args.String("name")
			if name == "" {
				name = strings.TrimSuffix(filepath.Base(full), filepath.Ext(full))
			}
			res, err := c.Store().ImportAudio(c.P, data, name, c.Args.String("origin"), c.Args.String("license"))
			if err != nil {
				return nil, Errf("invalid_audio", "%v", err).WithParam("path")
			}
			if res.Existed {
				c.Warn("this audio is already in the project as %s", res.Asset.ID)
			}
			c.Label("Import " + name)
			return map[string]any{"asset": res.Asset, "existed": res.Existed, "file": res.Asset.File}, nil
		}})

	Register(&Command{Name: "asset.list", Group: "asset", Summary: "List audio assets and whether their files are present", UI: []string{"library:assets"},
		Run: func(c *Ctx) (any, error) {
			missing := map[string]bool{}
			for _, id := range c.Store().MissingAssets(c.P) {
				missing[id] = true
			}
			out := []map[string]any{}
			for _, a := range c.P.Assets {
				out = append(out, map[string]any{"asset": a, "missing": missing[a.ID], "usedBy": assetUsers(c.P, a.ID)})
			}
			return out, nil
		}})

	Register(&Command{Name: "asset.analyze", Group: "asset", Summary: "Measure an asset: peak, true peak, RMS, loudness, clipping", UI: []string{"library:analyze"},
		Params: []Param{req(pID("asset", "Asset id"))},
		Run: func(c *Ctx) (any, error) {
			a := c.P.Asset(c.Args.String("asset"))
			if a == nil {
				return nil, Errf("not_found", "no asset %q", c.Args.String("asset")).WithParam("asset")
			}
			buf, err := c.Store().LoadAsset(c.P, a.ID)
			if err != nil {
				return nil, Errf("missing_asset", "%v", err)
			}
			return map[string]any{"asset": a.ID, "stats": audio.Analyze(buf)}, nil
		}})

	Register(&Command{Name: "asset.remove", Group: "asset", Summary: "Remove an unused asset from the project list (the file is kept on disk)", Mutates: true, UI: []string{"library:remove"},
		Params: []Param{req(pID("asset", "Asset id"))},
		Run: func(c *Ctx) (any, error) {
			id := c.Args.String("asset")
			for i, a := range c.P.Assets {
				if a.ID == id {
					for name, sid := range c.P.Snapshots {
						if sid == id {
							return nil, Errf("invalid", "used by snapshot %s", name)
						}
						b, err := c.Store().LoadBlob(c.P, sid)
						if err != nil {
							return nil, err
						}
						saved, err := decodeArchiveProject(b)
						if err != nil {
							return nil, err
						}
						if saved.Asset(id) != nil {
							return nil, Errf("invalid", "used by snapshot %s", name)
						}
					}
					if u := assetUsers(c.P, id); len(u) > 0 {
						return nil, Errf("in_use", "asset %s is used by %s", id, strings.Join(u, ", ")).WithHint("remove those clips or zones first")
					}
					c.P.Assets = append(c.P.Assets[:i], c.P.Assets[i+1:]...)
					return map[string]any{"removed": id, "fileKept": a.File}, nil
				}
			}
			return nil, Errf("not_found", "no asset %q", id).WithParam("asset")
		}})

	// ---------- recording ----------
	Register(&Command{Name: "record.add-take", Group: "record", Summary: "Place a recorded or imported take on an audio track with latency compensation", Mutates: true,
		UI: []string{"capture:keep-take"},
		Params: []Param{req(pID("asset", "Asset holding the take")), pID("track", "Audio track (a new one is made if omitted)"),
			def(pBeats("start", "Song position where the take's musical time zero sits"), 0.0),
			def(pNum("preSeconds", "Seconds of audio before 'start' (count-in) to skip", 0, 600), 0.0),
			pNum("latencyMs", "Round-trip latency to compensate; default is the project's recordOffsetMs", -1000, 2000),
			pStr("takeGroup", "Join an existing take group (new takes become active, older ones are muted)"),
			pStr("name", "Clip name")},
		Run: func(c *Ctx) (any, error) {
			a := c.P.Asset(c.Args.String("asset"))
			if a == nil {
				return nil, Errf("not_found", "no asset %q", c.Args.String("asset")).WithParam("asset")
			}
			lat := c.P.RecordOffsetMs
			if c.Args.Has("latencyMs") {
				lat = c.Args.Float("latencyMs")
			}
			return addTake(c, a, c.Args.String("track"), c.Args.Float("start"), c.Args.Float("preSeconds"), lat, c.Args.String("takeGroup"), c.Args.String("name"))
		}})

	Register(&Command{Name: "record.capture", Group: "record", Summary: "Record from a local capture device (or stdin via the CLI) and add the take", Mutates: true, Long: true,
		UI: []string{"capture:record"},
		Params: []Param{def(pStr("device", "Capture device id from device.list, or 'default'"), "default"),
			req(pNum("seconds", "How long to record", 0.1, 1800)), def(pInt("rate", "Sample rate", 8000, 192000), 48000.0), def(pInt("channels", "1 or 2", 1, 2), 1.0),
			pID("track", "Audio track (new if omitted)"), def(pBeats("start", "Song position of the take"), 0.0),
			pNum("latencyMs", "Latency to compensate (default: project recordOffsetMs)", -1000, 2000), pStr("takeGroup", "Take group to join"),
			def(pBool("transcribe", "Also transcribe the take into a MIDI clip"), false),
			def(pBool("alignStart", "With transcribe: start the take and its notes at the first note"), false)},
		Run: func(c *Ctx) (any, error) {
			if c.E.Devices == nil {
				return nil, Errf("unsupported", "no capture backend is available in this process")
			}
			t0 := time.Now()
			buf, err := c.E.Devices.Capture(c.Context, c.Args.String("device"), c.Args.Float("seconds"), c.Args.Int("rate"), c.Args.Int("channels"), func(f float64) { c.Progress(f*0.95, "recording") })
			if err != nil {
				return nil, Errf("capture_failed", "%v", err).WithHint("run `noisemachine device list`; pipe WAV/PCM with `noisemachine record --stdin`")
			}
			if c.Err() != nil {
				c.Warn("recording was stopped early; kept %.2f s", buf.Duration())
			}
			res, err := c.Store().ImportBuffer(c.P, buf, "capture "+time.Now().Format("15:04:05"), "recorded", "own recording")
			if err != nil {
				return nil, Errf("io", "%v", err)
			}
			lat := c.P.RecordOffsetMs
			if c.Args.Has("latencyMs") {
				lat = c.Args.Float("latencyMs")
			}
			take, err := addTake(c, res.Asset, c.Args.String("track"), c.Args.Float("start"), 0, lat, c.Args.String("takeGroup"), "")
			if err != nil {
				return nil, err
			}
			out := take.(map[string]any)
			out["captureSec"] = r6(time.Since(t0).Seconds())
			out["stats"] = audio.Analyze(buf)
			if c.Args.Bool("transcribe") {
				o := transcribeOpts{start: c.Args.Float("start"), instrument: "lead", alignStart: c.Args.Bool("alignStart")}
				if o.alignStart {
					if tc, ok := out["clip"].(*model.Clip); ok {
						o.alignClip = tc.ID
					}
				}
				tr, err := transcribeInto(c, res.Asset, o)
				if err != nil {
					return nil, err
				}
				out["transcription"] = tr
			}
			return out, nil
		}})

	Register(&Command{Name: "record.set-latency", Group: "record", Summary: "Set the recording latency compensation (ms) used for new takes", Mutates: true, UI: []string{"capture:latency"},
		Params: []Param{req(pNum("ms", "Round-trip latency in milliseconds", -1000, 2000))},
		Run: func(c *Ctx) (any, error) {
			c.P.RecordOffsetMs = r6(c.Args.Float("ms"))
			return map[string]any{"recordOffsetMs": c.P.RecordOffsetMs}, nil
		}})

	Register(&Command{Name: "record.measure-latency", Group: "record", Summary: "Measure round-trip latency from a loopback recording of the click test signal",
		UI:     []string{"capture:measure-latency"},
		Params: []Param{req(pID("asset", "Asset recorded while the latency click (1 s spacing, starting at 1.0 s) played")), def(pNum("expectedSec", "Where the first click was emitted", 0, 60), 1.0)},
		Run: func(c *Ctx) (any, error) {
			a := c.P.Asset(c.Args.String("asset"))
			if a == nil {
				return nil, Errf("not_found", "no asset %q", c.Args.String("asset")).WithParam("asset")
			}
			buf, err := c.Store().LoadAsset(c.P, a.ID)
			if err != nil {
				return nil, Errf("missing_asset", "%v", err)
			}
			at := analysis.DetectClick(buf, 0.2)
			if at < 0 {
				return nil, Errf("not_detected", "no click found in %s", a.ID).WithHint("record the latency test with the speaker audible to the mic, or set the latency by hand with record.set-latency")
			}
			ms := (at - c.Args.Float("expectedSec")) * 1000
			return map[string]any{"clickAtSec": r6(at), "latencyMs": math.Round(ms*10) / 10, "apply": fmt.Sprintf("noisemachine record set-latency --ms %.1f", ms)}, nil
		}})

	// ---------- hum to notes ----------
	Register(&Command{Name: "transcribe.run", Group: "transcribe", Summary: "Turn a monophonic take (hum, voice, single-note instrument) into an editable MIDI clip", Mutates: true, Long: true,
		Help: "Monophonic only: chords are not transcribed. Silence is ignored, and notes the tracker is unsure about are flagged low-confidence instead of guessed.",
		UI:   []string{"capture:transcribe", "pianoroll:retranscribe"},
		Params: []Param{req(pID("asset", "Asset to transcribe")), pID("track", "Instrument track for the clip (a new lead track is made if omitted)"),
			pID("clip", "Existing MIDI clip whose notes are replaced (keeps its position)"),
			def(pEnum("instrument", "Instrument for a new track", instTypes...), "lead"), pStr("preset", "Preset for a new track"),
			def(pBeats("start", "Song position for the clip"), 0.0), def(pNum("offsetSec", "Skip this much audio (e.g. a count-in)", 0, 3600), 0.0),
			pNum("durationSec", "Only transcribe this much audio", 0.05, 3600),
			def(pNum("quantize", "Grid in beats (0 = keep timing as sung; 0.25 = 16ths)", 0, 4), 0.0),
			def(pNum("strength", "Quantize strength 0..1", 0, 1), 1.0),
			def(pBool("keySnap", "Snap pitches to the project key/scale"), false),
			def(pBool("dropLow", "Drop low-confidence notes instead of flagging them"), false),
			def(pBool("alignStart", "Start the clip at the first note, skipping silence before it"), false),
			pID("alignClip", "Audio clip of the same take to shift with the notes, so audio and notes stay together"),
			def(pNum("minConfidence", "Flag notes below this confidence", 0, 1), 0.6),
			def(pNum("minNoteMs", "Shortest note kept", 20, 1000), 70.0),
			def(pNum("gateDb", "How far above the noise floor sound must be", 0, 60), 12.0),
			def(pNum("minHz", "Lowest pitch tracked", 30, 1000), 65.0), def(pNum("maxHz", "Highest pitch tracked", 100, 4000), 1500.0),
			def(pNum("tolerance", "Semitones of wobble (vibrato) allowed inside one note", 0.3, 3), 1.0)},
		Run: func(c *Ctx) (any, error) {
			a := c.P.Asset(c.Args.String("asset"))
			if a == nil {
				return nil, Errf("not_found", "no asset %q", c.Args.String("asset")).WithParam("asset")
			}
			o := transcribeOpts{track: c.Args.String("track"), clip: c.Args.String("clip"), instrument: c.Args.String("instrument"), preset: c.Args.String("preset"),
				start: c.Args.Float("start"), offset: c.Args.Float("offsetSec"), duration: c.Args.Float("durationSec"), quantize: c.Args.Float("quantize"),
				strength: c.Args.Float("strength"), keySnap: c.Args.Bool("keySnap"), dropLow: c.Args.Bool("dropLow"),
				alignStart: c.Args.Bool("alignStart"), alignClip: c.Args.String("alignClip"),
				an: analysis.Options{MinConfidence: c.Args.Float("minConfidence"), MinNoteSec: c.Args.Float("minNoteMs") / 1000, GateDB: c.Args.Float("gateDb"),
					MinHz: c.Args.Float("minHz"), MaxHz: c.Args.Float("maxHz"), Tolerance: c.Args.Float("tolerance")}}
			return transcribeInto(c, a, o)
		}})

	// ---------- rendering ----------
	renderParams := []Param{pBeats("start", "First beat (default 0, or the loop start with --loop)"), pBeats("end", "Last beat (default: end of song)"),
		def(pBool("loop", "Render the loop region"), false),
		def(pEnum("tail", "Effect tail handling", "auto", "none", "fixed"), "auto"), def(pNum("tailSeconds", "Tail length cap (auto) or exact length (fixed)", 0, 60), 10.0),
		def(pInt("rate", "Sample rate", 8000, 192000), 0.0), pIDs("solo", "Only these tracks (and the buses they feed)"), pIDs("mute", "Also mute these tracks"),
		def(pBool("metronome", "Include metronome clicks"), false), def(pBool("bypassFx", "Bypass every insert"), false)}

	Register(&Command{Name: "render.preview", Group: "render", Summary: "Render an audible preview to renders/preview.wav (headless, no browser needed)", Long: true,
		UI: []string{"transport:play", "pianoroll:audition", "capture:audition", "guide:listen"},
		Params: append(append([]Param{}, renderParams...),
			pID("onlyClip", "Preview just this clip, independent of track mute and solo"), pBool("untuned", "Bypass pitch correction in the isolated preview"), pID("withSource", "MIDI clip whose source take is mixed in for audition against the raw audio"),
			def(pNum("sourceGain", "Gain (dB) for the audition take", -60, 12), -3.0),
			def(pBool("play", "Also play it: on the attached browser client(s), else on a local playback helper"), false),
			pStr("client", "Playback client id (default: all)"), def(pStr("name", "Output file name under renders/"), "preview.wav")),
		Returns: "path, duration, stats, meters, playback result",
		Run: func(c *Ctx) (any, error) {
			opt, err := renderOptions(c)
			if err != nil {
				return nil, err
			}
			preview := c.P
			if id := c.Args.String("onlyClip"); id != "" {
				if c.Args.Has("withSource") || len(opt.Solo)+len(opt.Mute) > 0 {
					return nil, Errf("invalid", "isolated preview cannot mix other tracks")
				}
				preview = c.P.Clone()
				cl, t := preview.FindClip(id)
				if cl == nil {
					return nil, Errf("not_found", "no clip %q", id)
				}
				if c.Args.Bool("untuned") {
					cl.PitchAmount = 0
				}
				cl.Muted = false
				t.Mute, t.Solo = false, false
				t.Output = "master"
				t.Clips = []*model.Clip{cl}
				t.Sends = nil
				preview.Tracks = []*model.Track{t}
				opt.StartBeat, opt.EndBeat = cl.Start, cl.End()
			} else if c.Args.Bool("untuned") {
				return nil, Errf("invalid", "untuned requires onlyClip")
			}
			if id := c.Args.String("withSource"); id != "" {
				cl, _ := c.P.FindClip(id)
				if cl == nil || cl.Source == nil {
					return nil, Errf("invalid", "clip %q has no source take to audition", id).WithParam("withSource")
				}
				opt.Extra = append(opt.Extra, render.Extra{Asset: cl.Source.Asset, StartBeat: cl.Start, OffsetSec: cl.Source.StartSec, GainDB: c.Args.Float("sourceGain")})
			}
			name := c.Args.String("name")
			if !strings.HasSuffix(strings.ToLower(name), ".wav") {
				name += ".wav"
			}
			path, err := c.Store().RenderPath(name)
			if err != nil {
				return nil, Errf("invalid_path", "%v", err).WithParam("name")
			}
			os.MkdirAll(filepath.Dir(path), 0o755)
			opt.MeterBlock = opt.SampleRate / 20
			w, err := render.CreateWAV(path, opt.SampleRate, 16, true)
			if err != nil {
				return nil, Errf("unwritable", "cannot write %s: %v", rel(c, path), err)
			}
			sink := render.NewFileSink(w, nil)
			res, err := render.Render(c.Context, preview, c.loader(), opt, sink)
			if err != nil {
				sink.Abort()
				return nil, renderErr(err)
			}
			if err := sink.Close(); err != nil {
				return nil, Errf("io", "%v", err)
			}
			for _, wmsg := range res.Warnings {
				c.Warn("%s", wmsg)
			}
			out := map[string]any{"path": rel(c, path), "absPath": path, "sampleRate": opt.SampleRate, "durationSec": r6(float64(res.Frames) / float64(opt.SampleRate)),
				"startSec": res.StartSec, "renderSec": res.RenderSec, "tailSec": r6(float64(res.TailFrames) / float64(opt.SampleRate)),
				"peakDbfs": math.Round(audio.DB(w.Peak())*100) / 100, "clippedSamples": w.Clipped(), "meterBlock": res.MeterBlock, "meters": res.Meters, "revision": c.P.Revision}
			if c.Args.Bool("play") {
				out["playback"] = playRendered(c, path, rel(c, path), res.StartSec, c.Args.String("client"))
			}
			return out, nil
		}})

	Register(&Command{Name: "render.export", Group: "render", Summary: "Export the mix, optional dry/processed stems and MIDI to renders/<name>/", Long: true,
		UI: []string{"export:render"},
		Params: append(append([]Param{}, renderParams...),
			req(pStr("name", "Export folder name under renders/")), pInt("bits", "Bit depth (default 24)", 16, 32),
			pStr("formats", "Comma-separated wav,aiff,flac,mp3,opus,ogg (default wav)"), def(pEnum("dither", "Lossless integer dither", codec.Dithers...), "tpdf"),
			pNum("mp3Quality", "MP3 VBR quality, 0 best", 0, 9), pInt("mp3Kbps", "MP3 bitrate", 32, 320), pInt("opusKbps", "Opus bitrate", 32, 510), pNum("vorbisQuality", "Vorbis VBR quality", -1, 10),
			pNum("lufs", "Integrated mix loudness target", -48, -5), pNum("ceiling", "Normalized mix ceiling in dBTP (default -1)", -12, 0),
			pStr("preset", "Starting settings from render presets"), pID("section", "Section ID"), pID("marker", "From marker ID to next marker or song end"),
			pNum("padStart", "Leading silence in seconds", 0, 60), pNum("padEnd", "Trailing silence in seconds", 0, 60), pNum("fadeIn", "Fade-in seconds", 0, 60), pNum("fadeOut", "Fade-out seconds", 0, 60),
			pNum("trimDb", "Trim edge silence below dBFS", -120, -1), pBool("checksums", "Write SHA256SUMS"),
			def(pEnum("stems", "Stems to write", "none", "processed", "dry", "both"), "none"), def(pBool("midi", "Also write song.mid"), true),
			def(pBool("overwrite", "Replace an existing export folder of the same name"), false)),
		Returns: "files with paths and measured stats, stem alignment check",
		Run: func(c *Ctx) (any, error) {
			return exportRender(c)
		}})

	Register(&Command{Name: "render.ab", Group: "render", Summary: "Gain-matched A/B of an insert: renders with and without it and matches loudness", Long: true,
		UI:     []string{"fx:ab"},
		Params: append(append([]Param{}, renderParams...), req(pID("fx", "Insert to compare (B = bypassed)"))),
		Run: func(c *Ctx) (any, error) {
			fx, t, _ := c.P.FindEffect(c.Args.String("fx"))
			if fx == nil {
				return nil, Errf("not_found", "no insert %q", c.Args.String("fx")).WithParam("fx")
			}
			opt, err := renderOptions(c)
			if err != nil {
				return nil, err
			}
			renderTo := func(p *model.Project) (*render.MemorySink, error) {
				s := render.NewMemorySink(opt.SampleRate)
				s.MaxFrames = MaxPreviewSeconds * opt.SampleRate
				_, err := render.Render(c.Context, p, c.loader(), opt, s)
				return s, err
			}
			a, err := renderTo(c.P)
			if err != nil {
				return nil, renderErr(err)
			}
			pb := c.P.Clone()
			fxb, _, _ := pb.FindEffect(fx.ID)
			fxb.Bypass = true
			b, err := renderTo(pb)
			if err != nil {
				return nil, renderErr(err)
			}
			la, lb := audio.Loudness(a.Mix), audio.Loudness(b.Mix)
			match := 0.0
			if !math.IsInf(la, 0) && !math.IsInf(lb, 0) {
				match = la - lb
			}
			g := float32(math.Pow(10, match/20))
			for ch := range b.Mix.Channels {
				for i := range b.Mix.Channels[ch] {
					b.Mix.Channels[ch][i] *= g
				}
			}
			files := map[string]string{}
			for k, buf := range map[string]*audio.Buffer{"a": a.Mix, "b": b.Mix} {
				path, _ := c.Store().RenderPath("ab-" + k + ".wav")
				os.MkdirAll(filepath.Dir(path), 0o755)
				var bb bytes.Buffer
				audio.EncodeWAV(&bb, buf, audio.EncodeOptions{BitDepth: 32})
				if err := store.WriteAtomic(path, bb.Bytes()); err != nil {
					return nil, Errf("unwritable", "%v", err)
				}
				files[k] = rel(c, path)
			}
			return map[string]any{"fx": fx.ID, "track": t.ID, "a": map[string]any{"path": files["a"], "lufs": round2(la), "desc": "with " + fx.Type},
				"b":           map[string]any{"path": files["b"], "lufs": round2(lb + match), "lufsBeforeMatch": round2(lb), "desc": fx.Type + " bypassed, gain-matched", "gainDb": round2(match)},
				"durationSec": r6(a.Mix.Duration())}, nil
		}})

	// ---------- MIDI files ----------
	Register(&Command{Name: "midi.export", Group: "midi", Summary: "Write the song's MIDI (one track per instrument track) to renders/", UI: []string{"export:midi"},
		Params: []Param{def(pStr("name", "File name under renders/"), "song.mid"), pIDs("tracks", "Only these tracks"), def(pBool("overwrite", "Replace an existing file"), false)},
		Run: func(c *Ctx) (any, error) {
			name := c.Args.String("name")
			if !strings.HasSuffix(strings.ToLower(name), ".mid") {
				name += ".mid"
			}
			path, err := c.Store().RenderPath(name)
			if err != nil {
				return nil, Errf("invalid_path", "%v", err).WithParam("name")
			}
			if _, err := os.Stat(path); err == nil && !c.Args.Bool("overwrite") {
				return nil, Errf("exists", "%s already exists", rel(c, path)).WithHint("pass overwrite=true or choose another name")
			}
			n, err := writeMIDI(c.P, path, c.Args.IDs("tracks"))
			if err != nil {
				return nil, Errf("unwritable", "%v", err)
			}
			return map[string]any{"path": rel(c, path), "absPath": path, "notes": n}, nil
		}})

	Register(&Command{Name: "midi.import", Group: "midi", Summary: "Import a Standard MIDI File as new instrument tracks with MIDI clips", Mutates: true, UI: []string{"library:import-midi"},
		Params: []Param{req(pPath("path", ".mid file (absolute, or relative to the project)")), def(pBeats("start", "Song position for the clips"), 0.0),
			def(pBool("tempo", "Also adopt the file's tempo map and time signature"), false), def(pEnum("instrument", "Instrument for non-drum tracks", instTypes...), "keys")},
		Run: func(c *Ctx) (any, error) {
			full, err := resolveInput(c, c.Args.String("path"), midifile.MaxBytes, ".mid", ".midi", ".smf")
			if err != nil {
				return nil, err
			}
			f, err := os.Open(full)
			if err != nil {
				return nil, Errf("io", "%v", err)
			}
			defer f.Close()
			song, err := midifile.Read(f)
			if err != nil {
				return nil, Errf("invalid_midi", "%v", err).WithParam("path")
			}
			return importMIDI(c, song, c.Args.Float("start"), c.Args.Bool("tempo"), c.Args.String("instrument"))
		}})

	// ---------- playback & devices ----------
	Register(&Command{Name: "playback.clients", Group: "playback", Summary: "List attached playback clients (browser tabs) and whether their audio is unlocked", UI: []string{"transport:clients"},
		Run: func(c *Ctx) (any, error) {
			if c.E.Playback == nil {
				return map[string]any{"clients": []any{}, "note": "no server is running; start one with `noisemachine serve`"}, nil
			}
			return map[string]any{"clients": c.E.Playback.Clients()}, nil
		}})

	Register(&Command{Name: "playback.play", Group: "playback", Summary: "Play the song (or a range) on attached clients, or locally if none are attached", Long: true,
		UI: []string{"transport:play-button", "shortcut:space"},
		Params: append(append([]Param{}, renderParams[:3]...), pStr("client", "Client id (default: all)"),
			def(pEnum("target", "Where to play", "auto", "clients", "local"), "auto")),
		Run: func(c *Ctx) (any, error) {
			opt, err := renderOptions(c)
			if err != nil {
				return nil, err
			}
			path, err := c.Store().RenderPath("preview.wav")
			if err != nil {
				return nil, Errf("io", "%v", err)
			}
			os.MkdirAll(filepath.Dir(path), 0o755)
			opt.MeterBlock = opt.SampleRate / 20
			w, err := render.CreateWAV(path, opt.SampleRate, 16, true)
			if err != nil {
				return nil, Errf("unwritable", "%v", err)
			}
			sink := render.NewFileSink(w, nil)
			res, err := render.Render(c.Context, c.P, c.loader(), opt, sink)
			if err != nil {
				sink.Abort()
				return nil, renderErr(err)
			}
			sink.Close()
			// Per-track meter envelopes (20 per second) so a browser client can
			// animate track meters in sync with the mix it plays.
			meterRel := ""
			if mp, err := c.Store().RenderPath("preview.meters.json"); err == nil {
				if b, err := json.Marshal(map[string]any{"meterBlock": res.MeterBlock, "sampleRate": opt.SampleRate, "startSec": res.StartSec, "meters": res.Meters}); err == nil {
					if os.WriteFile(mp, b, 0o644) == nil {
						meterRel = rel(c, mp)
					}
				}
			}
			target := c.Args.String("target")
			out := map[string]any{"path": rel(c, path), "startSec": res.StartSec, "durationSec": r6(float64(res.Frames) / float64(opt.SampleRate)), "renderSec": res.RenderSec, "meters": meterRel,
				"peakDbfs": math.Round(audio.DB(w.Peak())*100) / 100, "clippedSamples": w.Clipped()}
			switch target {
			case "local":
				out["playback"] = playLocal(c, path)
			default:
				pr := playRendered(c, path, rel(c, path), res.StartSec, c.Args.String("client"), map[string]any{"meters": meterRel, "durationSec": out["durationSec"]})
				if target == "clients" {
					if n, _ := pr["clients"].(int); n == 0 {
						return nil, Errf("no_clients", "no browser client is attached").WithHint("open the web UI and click once to unlock audio, or use --target local")
					}
				}
				out["playback"] = pr
			}
			return out, nil
		}})

	Register(&Command{Name: "playback.stop", Group: "playback", Summary: "Stop playback on attached clients", UI: []string{"transport:stop", "shortcut:space"},
		Params: []Param{pStr("client", "Client id (default: all)")},
		Run: func(c *Ctx) (any, error) {
			return sendPlayback(c, c.Args.String("client"), map[string]any{"action": "stop"}), nil
		}})

	Register(&Command{Name: "playback.seek", Group: "playback", Summary: "Move the playhead on attached clients", UI: []string{"timeline:ruler-click"},
		Params: []Param{req(pBeats("beat", "Beat to move to")), pStr("client", "Client id (default: all)")},
		Run: func(c *Ctx) (any, error) {
			b := c.Args.Float("beat")
			return sendPlayback(c, c.Args.String("client"), map[string]any{"action": "seek", "beat": b, "sec": r6(c.P.Seconds(b))}), nil
		}})

	Register(&Command{Name: "device.list", Group: "device", Summary: "List capture devices, playback helpers and what this machine supports", UI: []string{"capture:devices"},
		Run: func(c *Ctx) (any, error) {
			if c.E.Devices == nil {
				return map[string]any{"capture": []any{}, "notes": []string{"no device backend in this process"}}, nil
			}
			return c.E.Devices.Devices(), nil
		}})

	Register(&Command{Name: "render.list", Group: "render", Summary: "List files under renders/", UI: []string{"export:list"},
		Run: func(c *Ctx) (any, error) {
			l, err := c.Store().ListRenders()
			if err != nil {
				return nil, Errf("io", "%v", err)
			}
			if l == nil {
				l = []string{}
			}
			return l, nil
		}})
}

func round2(x float64) float64 {
	if math.IsInf(x, 0) || math.IsNaN(x) {
		return -999
	}
	return math.Round(x*100) / 100
}

func renderErr(err error) error {
	if errors.Is(err, render.ErrCancelled) || errors.Is(err, context.Canceled) {
		return Errf("cancelled", "render cancelled")
	}
	return Errf("render_failed", "%v", err)
}

func assetUsers(p *model.Project, id string) []string {
	var out []string
	for _, t := range p.Tracks {
		if t.Frozen == id {
			out = append(out, t.ID)
		}
		for _, cl := range t.Clips {
			if cl.Asset == id || (cl.Source != nil && cl.Source.Asset == id) {
				out = append(out, cl.ID)
			}
		}
		if t.Instrument != nil {
			for _, z := range t.Instrument.Zones {
				if z.Asset == id {
					out = append(out, z.ID)
				}
			}
			for _, a := range t.Instrument.Assets {
				if a == id {
					out = append(out, t.ID)
				}
			}
		}
		if t.Frozen == id {
			out = append(out, t.ID)
		}
	}
	for _, t := range p.AllTracks() {
		for _, e := range t.Inserts {
			for _, a := range e.Assets {
				if a == id {
					out = append(out, e.ID)
				}
			}
		}
	}
	if p.Reference == id || (p.Tags != nil && p.Tags.Cover == id) {
		out = append(out, "project")
	}
	return out
}

func renderOptions(c *Ctx) (render.Options, error) {
	p, a := c.P, c.Args
	opt := render.Options{SampleRate: a.Int("rate"), TailMode: a.String("tail"), TailSeconds: a.Float("tailSeconds"), Metronome: a.Bool("metronome"),
		Solo: a.IDs("solo"), Mute: a.IDs("mute"), BypassFX: a.Bool("bypassFx"), Blob: c.blobs()}
	if opt.SampleRate == 0 {
		opt.SampleRate = p.SampleRate
	}
	if opt.TailMode == "" {
		opt.TailMode = "auto"
	}
	if !a.Has("tailSeconds") {
		opt.TailSeconds = 10
	}
	opt.StartBeat, opt.EndBeat = a.Float("start"), a.Float("end")
	if a.Bool("loop") {
		if !a.Has("start") {
			opt.StartBeat = p.Loop.Start
		}
		if !a.Has("end") {
			opt.EndBeat = p.Loop.End
		}
	}
	if opt.EndBeat > 0 && opt.EndBeat <= opt.StartBeat {
		return opt, Errf("invalid", "end (%g) must be after start (%g)", opt.EndBeat, opt.StartBeat).WithParam("end")
	}
	end := opt.EndBeat
	if end <= 0 {
		end = p.SongEnd()
	}
	if p.Seconds(end)-p.Seconds(opt.StartBeat) > MaxPreviewSeconds*3 {
		return opt, Errf("too_large", "the range is longer than %d minutes", MaxPreviewSeconds*3/60)
	}
	for _, id := range append(append([]string{}, opt.Solo...), opt.Mute...) {
		if p.Track(id) == nil {
			return opt, Errf("not_found", "no track %q", id)
		}
	}
	opt.Progress = func(f float64) { c.Progress(f, "rendering") }
	return opt, nil
}

// ---------- takes ----------

func addTake(c *Ctx, a *model.Asset, trackID string, start, pre, latMs float64, group, name string) (any, error) {
	p := c.P
	var t *model.Track
	if trackID != "" {
		t = p.Track(trackID)
		if t == nil {
			return nil, Errf("not_found", "no track %q", trackID).WithParam("track")
		}
		if t.Kind != "audio" {
			return nil, Errf("invalid", "track %s is a %s track; takes go on audio tracks", t.ID, t.Kind).WithParam("track")
		}
	} else {
		if len(p.Tracks) >= model.MaxTracks {
			return nil, Errf("invalid", "track limit reached")
		}
		t = &model.Track{ID: p.NewID("t"), Kind: "audio", Name: "Audio " + a.Name, Output: "master", Inserts: []*model.Effect{}, Sends: []*model.Send{}, Clips: []*model.Clip{}, Automation: []*model.Lane{}, Color: nextColor(p)}
		if len(t.Name) > model.MaxNameLen {
			t.Name = t.Name[:model.MaxNameLen]
		}
		p.Tracks = append(p.Tracks, t)
	}
	offset := pre + latMs/1000
	if offset < 0 {
		// negative latency: the take is early, so it starts later in the song
		start = p.Beat(p.Seconds(start) - offset)
		offset = 0
	}
	if offset >= a.Duration {
		return nil, Errf("invalid", "the take is %.2f s long but %.2f s would be skipped (count-in + latency)", a.Duration, offset)
	}
	startSec := p.Seconds(start)
	length := p.Beat(startSec+a.Duration-offset) - start
	if name == "" {
		name = a.Name
	}
	cl := &model.Clip{ID: p.NewID("c"), Name: name, Kind: "audio", Start: r6(start), Length: r6(length), Asset: a.ID, Offset: r6(offset), Swing: -1, LatencyMs: r6(latMs)}
	// take groups: overlapping takes on this track share a group; the newest is active
	if group == "" {
		for _, x := range t.Clips {
			if x.Kind == "audio" && overlaps(x, cl) {
				if x.TakeGroup == "" {
					x.TakeGroup = p.NewID("tk")
				}
				group = x.TakeGroup
				break
			}
		}
	}
	if group != "" {
		cl.TakeGroup = group
		for _, x := range t.Clips {
			if x.TakeGroup == group && overlaps(x, cl) {
				x.Muted = true
			}
		}
	}
	t.Clips = append(t.Clips, cl)
	sortClips(t)
	c.Label("Add take " + name)
	return map[string]any{"clip": cl, "track": t.ID, "takeGroup": cl.TakeGroup, "latencyCompensatedMs": latMs,
		"note": "latency is compensated by skipping the first latency of the file; the source asset is untouched"}, nil
}

// ---------- transcription ----------

type transcribeOpts struct {
	track, clip, instrument, preset   string
	start, offset, duration, quantize float64
	strength                          float64
	keySnap, dropLow, alignStart      bool
	alignClip                         string
	an                                analysis.Options
}

func transcribeInto(c *Ctx, a *model.Asset, o transcribeOpts) (any, error) {
	p := c.P
	buf, err := c.Store().LoadAsset(p, a.ID)
	if err != nil {
		return nil, Errf("missing_asset", "%v", err)
	}
	// trim to the requested window
	if o.offset > 0 || o.duration > 0 {
		s := int(o.offset * float64(buf.SampleRate))
		e := buf.Frames()
		if o.duration > 0 && s+int(o.duration*float64(buf.SampleRate)) < e {
			e = s + int(o.duration*float64(buf.SampleRate))
		}
		if s >= e {
			return nil, Errf("invalid", "offsetSec is past the end of the take (%.2f s)", a.Duration).WithParam("offsetSec")
		}
		nb := audio.NewBuffer(buf.SampleRate, len(buf.Channels), 0)
		for ch := range buf.Channels {
			nb.Channels[ch] = buf.Channels[ch][s:e]
		}
		buf = nb
	}
	t0 := time.Now()
	c.Progress(0.05, "tracking pitch")
	res, err := analysis.Transcribe(c.Context, buf, o.an)
	if err != nil {
		if c.Err() != nil {
			return nil, Errf("cancelled", "transcription cancelled")
		}
		return nil, Errf("analysis_failed", "%v", err)
	}
	analysisMs := float64(time.Since(t0).Microseconds()) / 1000
	for _, w := range res.Warnings {
		c.Warn("%s", w)
	}
	// optional: start at the first note (people often pause before humming)
	var alignClip *model.Clip
	if o.alignClip != "" {
		alignClip, _ = p.FindClip(o.alignClip)
		if alignClip == nil || alignClip.Kind != "audio" || alignClip.Asset != a.ID {
			return nil, Errf("invalid", "alignClip %q is not an audio clip of this take", o.alignClip).WithParam("alignClip")
		}
	}
	shift := 0.0
	if o.alignStart {
		for _, n := range res.Notes {
			if n.Low && o.dropLow {
				continue
			}
			shift = n.Start
			break
		}
		for i := range res.Notes {
			res.Notes[i].Start -= shift
			res.Notes[i].End -= shift
		}
		res.Duration -= shift
		o.offset += shift
		if alignClip != nil {
			alignClip.Offset = r6(alignClip.Offset + shift)
			if alignClip.Length > 0 {
				alignClip.Length = r6(math.Max(0.01, alignClip.Length-p.Beat(p.Seconds(alignClip.Start)+shift)+alignClip.Start))
			}
		}
	}
	// destination clip
	var cl *model.Clip
	var t *model.Track
	if o.clip != "" {
		cl, t = p.FindClip(o.clip)
		if cl == nil || cl.Kind != "midi" {
			return nil, Errf("not_found", "no MIDI clip %q", o.clip).WithParam("clip")
		}
		o.start = cl.Start
	} else {
		if o.track != "" {
			t = p.Track(o.track)
			if t == nil || t.Kind != "instrument" {
				return nil, Errf("invalid", "track %q is not an instrument track", o.track).WithParam("track")
			}
		} else {
			if len(p.Tracks) >= model.MaxTracks {
				return nil, Errf("invalid", "track limit reached")
			}
			typ := o.instrument
			if typ == "" {
				typ = "lead"
			}
			params, preset, err := applyPresetParams(typ, o.preset, p.UserPresets)
			if err != nil {
				return nil, err
			}
			t = &model.Track{ID: p.NewID("t"), Kind: "instrument", Name: "Hum " + a.Name, Output: "master", Instrument: &model.Instrument{Type: typ, Preset: preset, Params: params},
				Inserts: []*model.Effect{}, Sends: []*model.Send{}, Clips: []*model.Clip{}, Automation: []*model.Lane{}, Color: nextColor(p)}
			if len(t.Name) > model.MaxNameLen {
				t.Name = t.Name[:model.MaxNameLen]
			}
			p.Tracks = append(p.Tracks, t)
		}
		cl = &model.Clip{ID: p.NewID("c"), Name: "Hum " + a.Name, Kind: "midi", Start: r6(o.start), Swing: -1}
		if len(cl.Name) > model.MaxNameLen {
			cl.Name = cl.Name[:model.MaxNameLen]
		}
		t.Clips = append(t.Clips, cl)
	}
	cl.Notes = nil
	startSec := p.Seconds(o.start)
	toBeat := func(sec float64) float64 { return p.Beat(startSec+sec) - o.start }
	dropped, flagged, snapped := 0, 0, 0
	var lastEnd float64
	for _, n := range res.Notes {
		if n.Low && o.dropLow {
			dropped++
			continue
		}
		b0, b1 := toBeat(n.Start), toBeat(n.End)
		if o.quantize > 0 {
			q := math.Round(b0/o.quantize) * o.quantize
			qe := math.Round(b1/o.quantize) * o.quantize
			if qe <= q {
				qe = q + o.quantize
			}
			b0 = b0 + (q-b0)*o.strength
			b1 = b1 + (qe-b1)*o.strength
		}
		if b0 < 0 {
			b0 = 0
		}
		if b1-b0 < 0.01 {
			b1 = b0 + 0.01
		}
		pitch := n.Pitch
		if o.keySnap && p.Scale != "" && p.Scale != "chromatic" {
			sp := model.SnapToScale(pitch, p.KeyRoot, p.Scale)
			if sp != pitch {
				snapped++
			}
			pitch = sp
		}
		conf := n.Confidence
		nn := &model.Note{ID: p.NewID("n"), Pitch: pitch, Start: r6(b0), Length: r6(b1 - b0), Velocity: clampF(n.Velocity, 0.05, 1), Confidence: &conf}
		if n.Low {
			nn.Flag = "low-confidence"
			flagged++
		}
		cl.Notes = append(cl.Notes, nn)
		lastEnd = math.Max(lastEnd, b1)
	}
	// clip length: whole bars covering the take (or the existing length if longer)
	takeBeats := toBeat(res.Duration)
	bpb := p.BeatsPerBar()
	l := math.Ceil(math.Max(takeBeats, lastEnd)/bpb-1e-6) * bpb
	if l < bpb {
		l = bpb
	}
	if o.clip == "" || cl.Length < l {
		cl.Length = r6(l)
	}
	cl.Source = &model.Transcription{Asset: a.ID, Method: res.Method, StartSec: r6(o.offset), Params: map[string]float64{
		"quantize": o.quantize, "strength": o.strength, "keySnap": b2f(o.keySnap), "minConfidence": o.an.MinConfidence, "noiseDb": round2(res.NoiseDB), "gateDb": round2(res.GateDB)}}
	cl.SortNotes()
	sortClips(t)
	c.Label("Transcribe " + a.Name)
	notes := make([]map[string]any, 0, len(cl.Notes))
	for _, n := range cl.Notes {
		notes = append(notes, noteSummary(n))
	}
	return map[string]any{"clip": cl.ID, "track": t.ID, "notes": notes, "count": len(cl.Notes), "flaggedLowConfidence": flagged, "dropped": dropped,
		"snappedToKey": snapped, "polyphonic": false, "method": res.Method, "analysisMs": analysisMs, "takeSec": r6(res.Duration),
		"noiseFloorDb": round2(res.NoiseDB), "warnings": res.Warnings, "alignedSec": r6(shift), "skippedSec": r6(o.offset)}, nil
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// ---------- export ----------

type fileStat struct {
	Rate  int         `json:"sampleRate,omitempty"`
	Kind  string      `json:"kind"`
	Track string      `json:"track,omitempty"`
	Path  string      `json:"path"`
	Stats audio.Stats `json:"stats"`
}

func exportRender(c *Ctx) (any, error) {
	p := c.P
	if err := exportSettings(c.Args, p); err != nil {
		return nil, err
	}
	opt, err := renderOptions(c)
	if err != nil {
		return nil, err
	}
	name := c.Args.String("name")
	final, err := c.Store().RenderPath(name)
	if err != nil {
		return nil, Errf("invalid_path", "%v", err).WithParam("name")
	}
	existed := false
	if _, err := os.Stat(final); err == nil {
		if !c.Args.Bool("overwrite") {
			return nil, Errf("exists", "renders/%s already exists", name).WithHint("pass overwrite=true to replace it, or choose another name").WithParam("name")
		}
		existed = true
	}
	// Everything is written into a hidden staging folder first, so a failed or
	// cancelled export leaves no partial files and keeps any earlier export intact.
	dir := filepath.Join(filepath.Dir(final), "."+filepath.Base(final)+".partial")
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, Errf("unwritable", "cannot create %s: %v", rel(c, final), err).WithHint("check that the project folder is writable")
	}
	committed := false
	defer func() {
		if !committed {
			os.RemoveAll(dir)
		}
	}()
	relF := func(path string) string {
		if strings.HasPrefix(path, dir) {
			path = final + strings.TrimPrefix(path, dir)
		}
		return rel(c, path)
	}
	bits := c.Args.Int("bits")
	if bits != 16 && bits != 24 && bits != 32 {
		return nil, Errf("invalid", "bits must be 16, 24 or 32").WithParam("bits")
	}
	opt.Stems = c.Args.String("stems")
	if opt.Stems == "none" {
		opt.Stems = ""
	}
	opts, err := encoders(c, bits)
	if err != nil {
		return nil, err
	}
	versions := c.Args.Has("trimDb") || c.Args.Float("padStart")+c.Args.Float("padEnd")+c.Args.Float("fadeIn")+c.Args.Float("fadeOut") > 0 || c.P.Tags != nil || len(opts) != 1 || opts[0].Format != "wav" || c.Args.Has("lufs") || c.Args.String("dither") != "tpdf"
	stageBits := bits
	if versions {
		stageBits = 32
	}
	mixPath := filepath.Join(dir, "mix.wav")
	w, err := render.CreateWAV(mixPath, opt.SampleRate, stageBits, stageBits < 32)
	if err != nil {
		return nil, Errf("unwritable", "cannot write %s: %v", relF(mixPath), err)
	}
	names := map[string]string{}
	for i, t := range p.Tracks {
		names[t.ID] = fmt.Sprintf("%02d-%s-%s", i+1, fileSlug(t.Name), t.ID)
	}
	stemPaths := map[string]string{}
	sink := render.NewFileSink(w, func(kind, id string) (*render.WAVWriter, error) {
		sub := "stems"
		if kind == "dry" {
			sub = "stems-dry"
		}
		os.MkdirAll(filepath.Join(dir, sub), 0o755)
		nm := names[id]
		if nm == "" {
			nm = fileSlug(id)
		}
		path := filepath.Join(dir, sub, nm+".wav")
		stemPaths[kind+"/"+id] = path
		return render.CreateWAV(path, opt.SampleRate, stageBits, stageBits < 32)
	})
	res, err := render.Render(c.Context, p, c.loader(), opt, sink)
	if err != nil {
		sink.Abort()
		return nil, renderErr(err)
	}
	if err := sink.Pad(res.Frames); err != nil {
		sink.Abort()
		return nil, Errf("io", "%v", err)
	}
	if err := sink.Close(); err != nil {
		return nil, Errf("unwritable", "%v", err)
	}
	for _, wm := range res.Warnings {
		c.Warn("%s", wm)
	}
	c.Progress(0.95, "measuring")
	files := []fileStat{}
	mixBuf, err := readWAV(mixPath)
	if err != nil {
		return nil, Errf("io", "%v", err)
	}
	window, err := exportBounds(mixBuf, c.Args)
	if err != nil {
		return nil, err
	}
	mixBuf = window.apply(mixBuf)
	if c.Args.Has("lufs") {
		mixBuf, err = normalizeMix(c.Context, mixBuf, c.Args.Float("lufs"), c.Args.Float("ceiling"))
		if err != nil {
			return nil, Errf("invalid", "%v", err)
		}
	}
	mixStats := audio.Analyze(mixBuf)
	if versions {
		files, err = exportVersions(c, opts, mixPath, mixBuf, "mix", "", relF)
		if err != nil {
			return nil, Errf("encode", "%v", err)
		}
	} else {
		files = append(files, fileStat{Kind: "mix", Path: relF(mixPath), Stats: mixStats})
	}
	keys := make([]string, 0, len(stemPaths))
	for k := range stemPaths {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sum *audio.Buffer
	stemFrames := map[string]int{}
	for _, k := range keys {
		b, err := readWAV(stemPaths[k])
		if err != nil {
			return nil, Errf("io", "%v", err)
		}
		if b.Frames() != res.Frames {
			return nil, Errf("io", "unaligned stem %s", k)
		}
		b = window.apply(b)
		kind, id, _ := strings.Cut(k, "/")
		if versions {
			variants, err := exportVersions(c, opts, stemPaths[k], b, kind, id, relF)
			if err != nil {
				return nil, Errf("encode", "%v", err)
			}
			files = append(files, variants...)
		} else {
			files = append(files, fileStat{Kind: kind, Track: id, Path: relF(stemPaths[k]), Stats: audio.Analyze(b)})
		}
		stemFrames[k] = b.Frames()
		if kind == "stem" {
			if sum == nil {
				sum = audio.NewBuffer(b.SampleRate, 2, b.Frames())
			}
			for ch := 0; ch < 2 && ch < len(b.Channels); ch++ {
				for i := 0; i < b.Frames() && i < sum.Frames(); i++ {
					sum.Channels[ch][i] += b.Channels[ch][i]
				}
			}
		}
	}
	out := map[string]any{"folder": relF(dir), "absFolder": final, "sampleRate": opt.SampleRate, "bits": bits, "files": files,
		"durationSec": r6(float64(mixBuf.Frames()) / float64(opt.SampleRate)), "musicSec": r6(float64(res.MusicFrames) / float64(opt.SampleRate)),
		"tailSec": r6(float64(res.TailFrames) / float64(opt.SampleRate)), "renderSec": res.RenderSec, "latencyFrames": res.LatencyFrames,
		"gainReductionDb": res.GainReduction}
	if len(res.SkippedStems) > 0 {
		out["skippedStems"] = res.SkippedStems
		c.Warn("no stem written for %d muted or solo-silenced track(s): %s", len(res.SkippedStems), strings.Join(res.SkippedStems, ", "))
	}
	// alignment: every stem has the mix length; processed stems sum to the mix when the master has no inserts
	align := map[string]any{"mixFrames": mixBuf.Frames()}
	ok := true
	for k, n := range stemFrames {
		if n != mixBuf.Frames() {
			ok = false
			align["mismatch:"+k] = n
		}
	}
	align["sameLength"] = ok
	if sum != nil {
		activeMaster := false
		for _, fx := range p.Master.Inserts {
			activeMaster = activeMaster || !fx.Bypass
		}
		if !c.Args.Has("lufs") && !activeMaster && p.Master.Gain == 0 && len(p.Master.Automation) == 0 {
			var errPow, sigPow float64
			for ch := 0; ch < 2; ch++ {
				for i := 0; i < mixBuf.Frames(); i++ {
					d := float64(mixBuf.Channels[ch][i] - sum.Channels[ch][i])
					errPow += d * d
					sigPow += float64(mixBuf.Channels[ch][i]) * float64(mixBuf.Channels[ch][i])
				}
			}
			resid := -200.0
			if errPow > 0 && sigPow > 0 {
				resid = 10 * math.Log10(errPow/sigPow)
			}
			align["stemSumResidualDb"] = round2(resid)
			align["stemSumMatchesMix"] = resid < -60 || (bits == 16 && resid < -40)
		} else {
			align["stemSumResidualDb"] = nil
			align["note"] = "the mix has processing, so stems are pre-master and do not sum exactly to the mix"
		}
	}
	out["alignment"] = align
	if mixStats.ClippedFrames > 0 {
		c.Warn("the mix has %d clipped frames; lower the master gain or add a limiter", mixStats.ClippedFrames)
	}
	if len(mixStats.SilentChannel) > 0 {
		c.Warn("silent channel(s) in the mix: %v", mixStats.SilentChannel)
	}
	if c.Args.Bool("midi") {
		mp := filepath.Join(dir, "song.mid")
		n, err := writeMIDI(p, mp, nil)
		if err != nil {
			return nil, Errf("unwritable", "%v", err)
		}
		out["midi"] = map[string]any{"path": relF(mp), "notes": n}
	}
	// report.json for reproducibility
	rep, _ := json.MarshalIndent(map[string]any{"project": p.Name, "revision": p.Revision, "exported": time.Now().UTC().Format(time.RFC3339), "result": out}, "", "  ")
	if err := store.WriteAtomic(filepath.Join(dir, "report.json"), rep); err != nil {
		return nil, Errf("io", "%v", err)
	}
	if c.Args.Bool("checksums") {
		if err := checksums(dir); err != nil {
			return nil, Errf("io", "%v", err)
		}
		out["checksums"] = relF(filepath.Join(dir, "SHA256SUMS"))
	}
	out["report"] = relF(filepath.Join(dir, "report.json"))
	if err := c.Err(); err != nil {
		return nil, Errf("cancelled", "export cancelled; nothing was written")
	}
	if existed {
		if err := clearExport(final); err != nil {
			return nil, Errf("io", "%v", err)
		}
		if err := mergeInto(dir, final); err != nil {
			return nil, Errf("unwritable", "could not move the export into %s: %v", rel(c, final), err)
		}
		os.RemoveAll(dir)
	} else if err := os.Rename(dir, final); err != nil {
		return nil, Errf("unwritable", "could not move the export into %s: %v", rel(c, final), err)
	}
	committed = true
	return out, nil
}

// mergeInto moves every file under src into the same place under dst, replacing files of the same name.
func mergeInto(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		r, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, r)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return os.Rename(path, target)
	})
}

func clearExport(dir string) error {
	// only remove files that a previous export wrote
	for _, sub := range []string{"stems", "stems-dry"} {
		ents, _ := os.ReadDir(filepath.Join(dir, sub))
		for _, e := range ents {
			if strings.HasSuffix(e.Name(), ".wav") {
				os.Remove(filepath.Join(dir, sub, e.Name()))
			}
		}
	}
	return nil
}

func readWAV(path string) (*audio.Buffer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	lim := audio.DefaultLimits
	lim.MaxFrames = 192000 * 60 * 120
	b, _, err := audio.DecodeWAV(f, lim)
	return b, err
}

// ---------- MIDI ----------

const ppq = 480

func writeMIDI(p *model.Project, path string, only []string) (int, error) {
	want := map[string]bool{}
	for _, id := range only {
		want[id] = true
	}
	tick := func(b float64) int64 { return int64(math.Round(b * ppq)) }
	s := &midifile.Song{PPQ: ppq, TimeNum: p.TimeSigNum, TimeDen: p.TimeSigDen, Tempos: []midifile.Tempo{{Tick: 0, BPM: p.Tempo}}}
	for _, tp := range p.TempoPoints {
		s.Tempos = append(s.Tempos, midifile.Tempo{Tick: tick(tp.Beat), BPM: tp.BPM})
	}
	total := 0
	for _, t := range p.Tracks {
		if t.Kind != "instrument" || (len(want) > 0 && !want[t.ID]) {
			continue
		}
		ch := 0
		if t.Instrument != nil && (t.Instrument.Type == "drums" || t.Instrument.Type == "drumkit2") {
			ch = 9
		}
		tr := midifile.Track{Name: t.Name}
		for _, ne := range render.TrackNotes(p, t) {
			v := int(math.Round(ne.Velocity * 127))
			tr.Notes = append(tr.Notes, midifile.Note{Tick: tick(ne.StartBeat), Dur: tick(ne.EndBeat) - tick(ne.StartBeat), Pitch: ne.Pitch, Velocity: v, Channel: ch})
		}
		total += len(tr.Notes)
		s.Tracks = append(s.Tracks, tr)
	}
	var b bytes.Buffer
	if err := midifile.Write(&b, s); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	return total, store.WriteAtomic(path, b.Bytes())
}

func importMIDI(c *Ctx, s *midifile.Song, start float64, tempo bool, inst string) (any, error) {
	p := c.P
	for _, w := range s.Warnings {
		c.Warn("%s", w)
	}
	if tempo {
		if len(s.Tempos) > 0 {
			p.Tempo = clampF(s.Tempos[0].BPM, 20, 400)
		}
		p.TempoPoints = nil
		for _, tp := range s.Tempos {
			if tp.Tick > 0 {
				p.TempoPoints = append(p.TempoPoints, model.TempoPoint{ID: p.NewID("tp"), Beat: r6(start + float64(tp.Tick)/float64(s.PPQ)), BPM: clampF(tp.BPM, 20, 400)})
			}
		}
		if s.TimeNum > 0 && s.TimeNum <= 32 && (s.TimeDen == 2 || s.TimeDen == 4 || s.TimeDen == 8 || s.TimeDen == 16) {
			p.TimeSigNum, p.TimeSigDen = s.TimeNum, s.TimeDen
		}
	}
	var made []map[string]any
	for _, tr := range s.Tracks {
		if len(tr.Notes) == 0 {
			continue
		}
		if len(p.Tracks) >= model.MaxTracks {
			c.Warn("track limit reached; remaining MIDI tracks were skipped")
			break
		}
		typ := inst
		if tr.Notes[0].Channel == 9 {
			typ = "drums"
		}
		params, preset, err := applyPresetParams(typ, "", p.UserPresets)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(tr.Name)
		if name == "" {
			name = "MIDI " + typ
		}
		if len(name) > model.MaxNameLen {
			name = name[:model.MaxNameLen]
		}
		t := &model.Track{ID: p.NewID("t"), Kind: "instrument", Name: name, Output: "master", Instrument: &model.Instrument{Type: typ, Preset: preset, Params: params},
			Inserts: []*model.Effect{}, Sends: []*model.Send{}, Clips: []*model.Clip{}, Automation: []*model.Lane{}, Color: nextColor(p)}
		cl := &model.Clip{ID: p.NewID("c"), Name: name, Kind: "midi", Start: r6(start), Swing: -1}
		var end float64
		for _, n := range tr.Notes {
			if len(cl.Notes) >= model.MaxNotesPerClip {
				c.Warn("track %q has more than %d notes; the rest were skipped", name, model.MaxNotesPerClip)
				break
			}
			b0 := float64(n.Tick) / float64(s.PPQ)
			l := math.Max(float64(n.Dur)/float64(s.PPQ), 0.01)
			cl.Notes = append(cl.Notes, &model.Note{ID: p.NewID("n"), Pitch: n.Pitch, Start: r6(b0), Length: r6(l), Velocity: clampF(float64(n.Velocity)/127, 0.01, 1)})
			end = math.Max(end, b0+l)
		}
		bpb := p.BeatsPerBar()
		cl.Length = r6(math.Max(bpb, math.Ceil(end/bpb-1e-9)*bpb))
		t.Clips = append(t.Clips, cl)
		p.Tracks = append(p.Tracks, t)
		made = append(made, map[string]any{"track": t.ID, "clip": cl.ID, "name": name, "instrument": typ, "notes": len(cl.Notes)})
	}
	if len(made) == 0 {
		return nil, Errf("empty", "the MIDI file has no notes")
	}
	c.Label("Import MIDI")
	return map[string]any{"tracks": made, "ppq": s.PPQ}, nil
}

// ---------- playback ----------

func sendPlayback(c *Ctx, client string, msg map[string]any) map[string]any {
	if c.E.Playback == nil {
		return map[string]any{"clients": 0, "note": "no server is running, so no browser client can be attached"}
	}
	n, err := c.E.Playback.Send(client, msg)
	out := map[string]any{"clients": n}
	if err != nil {
		out["error"] = err.Error()
	}
	return out
}

func playRendered(c *Ctx, abs, relPath string, startSec float64, client string, extra ...map[string]any) map[string]any {
	if c.E.Playback != nil {
		clients := c.E.Playback.Clients()
		unlocked := 0
		for _, cl := range clients {
			if u, _ := cl["audioUnlocked"].(bool); u && (client == "" || cl["id"] == client) {
				unlocked++
			}
		}
		if unlocked > 0 {
			msg := map[string]any{"action": "play", "file": relPath, "startSec": startSec, "revision": c.P.Revision}
			for _, x := range extra {
				for k, v := range x {
					msg[k] = v
				}
			}
			r := sendPlayback(c, client, msg)
			r["target"] = "clients"
			return r
		}
		if len(clients) > 0 {
			c.Warn("%d browser client(s) are attached but none has unlocked audio; click anywhere in the UI once to allow sound", len(clients))
		}
	}
	return playLocal(c, abs)
}

func playLocal(c *Ctx, abs string) map[string]any {
	if c.E.Devices == nil {
		return map[string]any{"target": "none", "played": false, "note": "no playback backend in this process; the WAV was rendered"}
	}
	helper, err := c.E.Devices.PlayFile(c.Context, abs)
	if err != nil {
		return map[string]any{"target": "local", "played": false, "helper": helper, "note": err.Error()}
	}
	return map[string]any{"target": "local", "played": true, "helper": helper}
}
