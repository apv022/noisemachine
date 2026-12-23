package core

import (
	"math"
	"sort"
	"strings"

	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	Register(&Command{Name: "clip.add", Summary: "Add a MIDI clip, or place an audio asset on an audio track", Mutates: true,
		UI: []string{"timeline:new-clip", "timeline:drop-asset"},
		Params: []Param{req(pID("track", "Track id")), def(pBeats("start", "Start beat"), 0.0), pBeats("length", "Length in beats (audio: defaults to the asset length)"),
			pID("asset", "Asset id (audio clips)"), pNum("offset", "Seconds into the asset (audio)", 0, 36000), pStr("name", "Clip name"), pJSON("notes", `Initial notes [{"pitch":60,"start":0,"length":1,"velocity":0.8}]`)},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			if len(t.Clips) >= model.MaxClipsPerTrack {
				return nil, Errf("invalid", "track has %d clips (limit)", len(t.Clips))
			}
			cl := &model.Clip{ID: c.P.NewID("c"), Start: r6(c.Args.Float("start")), Swing: -1, Name: c.Args.String("name"), Notes: []*model.Note{}}
			switch t.Kind {
			case "instrument":
				if c.Args.Has("asset") {
					return nil, Errf("invalid", "instrument tracks take MIDI clips; put audio on an audio track or load it into a sampler").WithParam("asset")
				}
				cl.Kind = "midi"
				cl.Length = 4 * c.P.BeatsPerBar() / 4
				if c.Args.Has("length") {
					cl.Length = r6(c.Args.Float("length"))
				}
				if cl.Name == "" {
					cl.Name = "Pattern"
				}
				if c.Args.Has("notes") {
					if err := addNotes(c, cl, "notes"); err != nil {
						return nil, err
					}
				}
			case "audio":
				a := c.P.Asset(c.Args.String("asset"))
				if a == nil {
					return nil, Errf("invalid", "audio clips need --asset").WithParam("asset").WithHint("import audio with asset.import or record a take")
				}
				cl.Kind, cl.Asset, cl.Offset = "audio", a.ID, r6(c.Args.Float("offset"))
				if c.Args.Has("length") {
					cl.Length = r6(c.Args.Float("length"))
				} else {
					endSec := c.P.Seconds(cl.Start) + a.Duration - cl.Offset
					cl.Length = r6(math.Max(0.01, c.P.Beat(endSec)-cl.Start))
				}
				if cl.Name == "" {
					cl.Name = a.Name
				}
				cl.Notes = nil
			default:
				return nil, Errf("invalid", "%s tracks hold no clips", t.Kind).WithParam("track")
			}
			if cl.Length <= 0 {
				return nil, Errf("invalid", "length must be positive").WithParam("length")
			}
			t.Clips = append(t.Clips, cl)
			sortClips(t)
			return cl, nil
		}})
	Register(&Command{Name: "clip.remove", Summary: "Remove clips (assets stay on disk)", Mutates: true, UI: []string{"timeline:delete-clip", "key:delete"},
		Params: []Param{req(pIDs("ids", "Clip ids"))},
		Run: func(c *Ctx) (any, error) {
			for _, id := range c.Args.IDs("ids") {
				_, t := c.P.FindClip(id)
				if t == nil {
					return nil, Errf("not_found", "no clip %q", id).WithParam("ids")
				}
				for i, cl := range t.Clips {
					if cl.ID == id {
						t.Clips = append(t.Clips[:i], t.Clips[i+1:]...)
						break
					}
				}
			}
			return map[string]any{"removed": c.Args.IDs("ids")}, nil
		}})
	Register(&Command{Name: "clip.move", Summary: "Move clips in time or to another track", Mutates: true, UI: []string{"timeline:drag-clip", "key:arrows", "clip:align"},
		Params: []Param{req(pIDs("ids", "Clip ids")), pBeats("start", "New start of the first clip"), pNum("delta", "Shift by beats", -96000, 96000), pID("track", "Destination track"), pNum("snap", "Snap grid in beats (0 = off)", 0, 64)},
		Run: func(c *Ctx) (any, error) {
			ids := c.Args.IDs("ids")
			first, _ := c.P.FindClip(ids[0])
			if first == nil {
				return nil, Errf("not_found", "no clip %q", ids[0]).WithParam("ids")
			}
			delta := c.Args.Float("delta")
			if c.Args.Has("start") {
				delta = c.Args.Float("start") - first.Start
			}
			if snap := c.Args.Float("snap"); snap > 0 {
				delta = math.Round((first.Start+delta)/snap)*snap - first.Start
			}
			var dst *model.Track
			if c.Args.Has("track") {
				var err error
				if dst, err = track(c, "track"); err != nil {
					return nil, err
				}
			}
			moved := []any{}
			for _, id := range ids {
				cl, t := c.P.FindClip(id)
				if cl == nil {
					return nil, Errf("not_found", "no clip %q", id).WithParam("ids")
				}
				cl.Start = r6(cl.Start + delta)
				if cl.Start < 0 {
					return nil, Errf("invalid", "clip %s would start before the song", id).WithParam("delta")
				}
				if dst != nil && dst != t {
					if (cl.Kind == "midi") != (dst.Kind == "instrument") {
						return nil, Errf("invalid", "a %s clip cannot go on a %s track", cl.Kind, dst.Kind).WithParam("track")
					}
					for i, x := range t.Clips {
						if x.ID == id {
							t.Clips = append(t.Clips[:i], t.Clips[i+1:]...)
							break
						}
					}
					dst.Clips = append(dst.Clips, cl)
					sortClips(dst)
				}
				sortClips(t)
				moved = append(moved, map[string]any{"id": cl.ID, "start": cl.Start})
			}
			return moved, nil
		}})
	Register(&Command{Name: "clip.set", Summary: "Edit clip properties (length, loop, gain, fades, transpose, swing, reverse, pitch)", Mutates: true,
		UI: []string{"clip:rename", "clip:slip", "clip:length-drag", "clip:loop", "clip:gain", "clip:fade-handles", "clip:shape-in", "clip:shape-out", "clip:channels", "clip:invert", "clip:dc", "clip:envelope", "clip:transpose", "clip:swing", "clip:reverse", "clip:pitch", "clip:stretch", "clip:stretch-mode", "clip:semitones", "clip:formant", "clip:pitch-target", "clip:pitch-mode", "clip:pitch-markers", "clip:pitch-scale", "clip:pitch-amount", "clip:tune-start", "clip:tune-end", "guide:tune", "clip:mute", "clip:color"},
		Params: []Param{req(pID("clip", "Clip id")), pStr("name", "Name"), pBeats("length", "Length"), pBeats("loopLength", "Loop the first N beats (0 = off)"),
			pInt("transpose", "Semitones (MIDI)", -48, 48), pNum("swing", "Clip swing (-1 = project)", -1, 0.75), pNum("gain", "Clip gain dB (audio)", -48, 24),
			pEnum("fadeInShape", "Fade in curve", fadeShapes...), pEnum("fadeOutShape", "Fade out curve", fadeShapes...),
			pEnum("channelMode", "Audio channels", "stereo", "left", "right", "swap", "mono"), pBool("invertPhase", "Invert polarity"), pBool("removeDc", "Remove DC offset"), pJSON("gainPoints", "Gain envelope [{at:seconds,db:gain}]"),
			pNum("fadeIn", "Fade in seconds", 0, 600), pNum("fadeOut", "Fade out seconds", 0, 600), pBool("reverse", "Play reversed (audio)"),
			pNum("stretch", "Duration ratio, 1 restores original speed", .1, 10), pNum("semitones", "Pitch shift preserving duration", -36, 36), pNum("formant", "Vocal formant shift in semitones", -24, 24), pEnum("stretchMode", "Processing mode", "auto", "vocal", "drums", "music"),
			pNum("pitch", "Varispeed semitones (audio)", -24, 24), pEnum("pitchMode", "Tune a fixed note, project scale or only marked notes", "note", "scale", "markers"), pEnum("pitchScale", "Scale override using project root", append([]string{"project"}, scaleNames()...)...), pJSON("pitchMarkers", `Replace clip-relative pitch markers [{"at":0.5,"target":69}] (seconds, MIDI); [] clears`), pInt("pitchTarget", "Sustained-note correction target MIDI (36–84)", 36, 84), pNum("pitchAmount", "Pitch correction strength (0 = bypass)", 0, 1), pNum("tuneStart", "Tune region start in seconds from the clip start", 0, 36000), pNum("tuneEnd", "Tune region end in seconds from the clip start (0 = end)", 0, 36000), pNum("offset", "Seconds into the asset (audio)", 0, 36000), pBool("muted", "Mute clip"), pStr("color", "#rrggbb")},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := clipArg(c, "clip")
			if err != nil {
				return nil, err
			}
			a := c.Args
			audioOnly := []string{"fadeInShape", "fadeOutShape", "channelMode", "invertPhase", "removeDc", "gainPoints", "stretch", "stretchMode", "semitones", "formant", "gain", "fadeIn", "fadeOut", "reverse", "pitch", "pitchMode", "pitchScale", "pitchMarkers", "pitchTarget", "pitchAmount", "tuneStart", "tuneEnd", "offset"}
			midiOnly := []string{"transpose", "swing"}
			for _, k := range audioOnly {
				if a.Has(k) && cl.Kind != "audio" {
					return nil, Errf("invalid", "%s applies to audio clips", k).WithParam(k)
				}
			}
			for _, k := range midiOnly {
				if a.Has(k) && cl.Kind != "midi" {
					return nil, Errf("invalid", "%s applies to MIDI clips", k).WithParam(k)
				}
			}
			if a.Has("name") {
				cl.Name = a.String("name")
			}
			if a.Has("length") {
				cl.Length = r6(a.Float("length"))
				if cl.Length <= 0 {
					return nil, Errf("invalid", "length must be positive").WithParam("length")
				}
			}
			if a.Has("loopLength") {
				cl.LoopLength = r6(a.Float("loopLength"))
			}
			if a.Has("transpose") {
				cl.Transpose = a.Int("transpose")
			}
			if a.Has("swing") {
				cl.Swing = a.Float("swing")
			}
			if a.Has("gain") {
				cl.Gain = a.Float("gain")
			}
			if a.Has("fadeInShape") {
				cl.FadeInShape = a.String("fadeInShape")
			}
			if a.Has("fadeOutShape") {
				cl.FadeOutShape = a.String("fadeOutShape")
			}
			if a.Has("channelMode") {
				cl.ChannelMode = a.String("channelMode")
				if cl.ChannelMode == "stereo" {
					cl.ChannelMode = ""
				}
			}
			if a.Has("invertPhase") {
				cl.InvertPhase = a.Bool("invertPhase")
			}
			if a.Has("removeDc") {
				cl.RemoveDC = a.Bool("removeDc")
			}
			if a.Has("gainPoints") {
				var points []model.GainPoint
				if err := a.Decode("gainPoints", &points); err != nil {
					return nil, err
				}
				cl.GainPoints = points
			}
			if a.Has("fadeIn") {
				cl.FadeIn = a.Float("fadeIn")
			}
			if a.Has("fadeOut") {
				cl.FadeOut = a.Float("fadeOut")
			}
			if a.Has("reverse") {
				cl.Reverse = a.Bool("reverse")
			}
			if a.Has("pitch") {
				cl.Pitch = a.Float("pitch")
			}
			if a.Has("stretch") {
				old := cl.Stretch
				if old == 0 {
					old = 1
				}
				cl.Stretch = a.Float("stretch")
				if !a.Has("length") {
					tm := c.P.TempoMap()
					start := tm.Seconds(cl.Start)
					cl.Length = r6(tm.Beat(start+(tm.Seconds(cl.End())-start)*cl.Stretch/old) - cl.Start)
				}
			}
			if a.Has("stretchMode") {
				cl.StretchMode = a.String("stretchMode")
				if cl.StretchMode == "auto" {
					cl.StretchMode = ""
				}
			}
			if a.Has("formant") {
				cl.Formant = a.Float("formant")
			}
			if a.Has("semitones") {
				cl.Semitones = a.Float("semitones")
			}
			if a.Has("pitchMode") {
				cl.PitchMode = a.String("pitchMode")
			}
			if a.Has("pitchScale") {
				cl.PitchScale = a.String("pitchScale")
				if cl.PitchScale == "project" {
					cl.PitchScale = ""
				}
			}
			if a.Has("pitchMarkers") {
				var markers []model.PitchMarker
				if err := a.Decode("pitchMarkers", &markers); err != nil {
					return nil, err
				}
				if markers == nil {
					return nil, Errf("invalid", "give an array of markers")
				}
				cl.PitchMarkers = markers
			}
			if a.Has("pitchTarget") {
				cl.PitchTarget = a.Int("pitchTarget")
			}
			if a.Has("pitchAmount") {
				cl.PitchAmount = a.Float("pitchAmount")
				if cl.PitchAmount > 0 && cl.PitchMode != "markers" && cl.PitchMode != "scale" && cl.PitchTarget == 0 {
					return nil, Errf("invalid", "choose a target note before enabling correction").WithParam("pitchTarget")
				}
			}
			if a.Has("tuneStart") {
				cl.TuneStart = a.Float("tuneStart")
			}
			if a.Has("tuneEnd") {
				cl.TuneEnd = a.Float("tuneEnd")
			}
			if cl.HitMove != nil && a.Has("offset") && a.Float("offset") != cl.Offset {
				return nil, Errf("invalid", "clear the hit move before changing the source offset")
			}
			if a.Has("offset") {
				cl.Offset = r6(a.Float("offset"))
			}
			if a.Has("muted") {
				cl.Muted = a.Bool("muted")
			}
			if a.Has("color") {
				cl.Color = a.String("color")
			}
			return cl, nil
		}})
	Register(&Command{Name: "clip.duplicate", Summary: "Duplicate clips after themselves or at a position", Mutates: true, UI: []string{"timeline:duplicate", "key:ctrl+d"},
		Params: []Param{req(pIDs("ids", "Clip ids")), def(pInt("count", "Copies", 1, 64), 1.0), pBeats("at", "Place the first copy here instead of right after"), pID("track", "Destination track")},
		Run: func(c *Ctx) (any, error) {
			ids := c.Args.IDs("ids")
			var clips []*model.Clip
			var tracks []*model.Track
			minStart, maxEnd := math.Inf(1), math.Inf(-1)
			for _, id := range ids {
				cl, t := c.P.FindClip(id)
				if cl == nil {
					return nil, Errf("not_found", "no clip %q", id).WithParam("ids")
				}
				clips, tracks = append(clips, cl), append(tracks, t)
				minStart, maxEnd = math.Min(minStart, cl.Start), math.Max(maxEnd, cl.End())
			}
			span := maxEnd - minStart
			base := maxEnd
			if c.Args.Has("at") {
				base = c.Args.Float("at")
			}
			var dst *model.Track
			if c.Args.Has("track") {
				var err error
				if dst, err = track(c, "track"); err != nil {
					return nil, err
				}
			}
			var out []*model.Clip
			for k := 0; k < c.Args.Int("count"); k++ {
				for i, cl := range clips {
					t := tracks[i]
					if dst != nil {
						t = dst
						if (cl.Kind == "midi") != (t.Kind == "instrument") {
							return nil, Errf("invalid", "a %s clip cannot go on a %s track", cl.Kind, t.Kind).WithParam("track")
						}
					}
					nc := copyClip(c.P, cl)
					nc.Start = r6(base + float64(k)*span + (cl.Start - minStart))
					t.Clips = append(t.Clips, nc)
					sortClips(t)
					out = append(out, nc)
				}
			}
			return out, nil
		}})
	Register(&Command{Name: "clip.split", Summary: "Split a clip at a beat (non-destructive)", Mutates: true, UI: []string{"timeline:split", "key:s"},
		Params: []Param{req(pIDs("ids", "Clip ids")), req(pBeats("at", "Song beat to split at"))},
		Run: func(c *Ctx) (any, error) {
			at := r6(c.Args.Float("at"))
			var out []any
			for _, id := range c.Args.IDs("ids") {
				cl, t := c.P.FindClip(id)
				if cl == nil {
					return nil, Errf("not_found", "no clip %q", id).WithParam("ids")
				}
				if at <= cl.Start || at >= cl.End() {
					return nil, Errf("invalid", "beat %g is outside clip %s (%g–%g)", at, id, cl.Start, cl.End()).WithParam("at")
				}
				if cl.Kind == "audio" {
					leftSec := c.P.Seconds(at) - c.P.Seconds(cl.Start)
					rightSec := c.P.Seconds(cl.End()) - c.P.Seconds(at)
					switch {
					case cl.LoopLength > 0 && cl.LoopLength < cl.Length:
						return nil, Errf("invalid", "turn off looping before splitting to preserve the source position")
					case len(cl.Warps) > 0:
						return nil, Errf("invalid", "clear warp markers before splitting")
					case cl.HitMove != nil:
						return nil, Errf("invalid", "clear the hit move before splitting")
					case cl.PitchAmount > 0:
						return nil, Errf("invalid", "turn off pitch correction before splitting; tune the pieces afterward")
					case cl.TakeGroup != "":
						return nil, Errf("invalid", "split is not available on grouped takes")
					case leftSec+1e-9 < cl.FadeIn || rightSec+1e-9 < cl.FadeOut:
						return nil, Errf("invalid", "split outside the existing fades, or shorten the fade first").WithParam("at")
					}
				}
				right := splitClip(c.P, cl, at)
				t.Clips = append(t.Clips, right)
				sortClips(t)
				out = append(out, map[string]any{"left": cl.ID, "right": right.ID})
			}
			return out, nil
		}})
	Register(&Command{Name: "clip.trim", Summary: "Trim a clip's start and/or end (content stays put in time)", Mutates: true, UI: []string{"timeline:trim-handles", "clip:trim-start", "clip:trim-end"},
		Params: []Param{req(pID("clip", "Clip id")), pBeats("start", "New start beat"), pBeats("end", "New end beat")},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := clipArg(c, "clip")
			if err != nil {
				return nil, err
			}
			start, end := cl.Start, cl.End()
			if c.Args.Has("start") {
				start = r6(c.Args.Float("start"))
			}
			if c.Args.Has("end") {
				end = r6(c.Args.Float("end"))
			}
			length := r6(end - start)
			if length <= 0 {
				return nil, Errf("invalid", "end must be after start").WithParam("end")
			}
			if cl.Kind == "audio" {
				if len(cl.Warps) > 0 {
					return nil, Errf("invalid", "clear warp markers before trimming")
				}
				if cl.HitMove != nil && start != cl.Start {
					return nil, Errf("invalid", "clear the hit move before trimming the start")
				}
				// Forward clips anchor to their left edge; reversed clips anchor to
				// their right edge. Offsets measure source seconds, not song seconds.
				delta := c.P.Seconds(start) - c.P.Seconds(cl.Start)
				cl.GainPoints = shiftEnvelope(cl.GainPoints, delta)
				if cl.Reverse {
					delta = c.P.Seconds(cl.End()) - c.P.Seconds(end)
				}
				loopsBefore := cl.LoopLength > 0 && cl.LoopLength < cl.Length
				loopsAfter := cl.LoopLength > 0 && cl.LoopLength < length
				if (loopsBefore || loopsAfter) && (start != cl.Start || (cl.Reverse && loopsBefore != loopsAfter)) {
					return nil, Errf("invalid", "turn off looping before trimming this edge to preserve the source position")
				}
				if cl.Reverse && loopsBefore && loopsAfter {
					delta = 0 // the right edge does not anchor an active loop
				}
				cl.Offset = r6(cl.Offset + delta*clipSourceRate(cl))
				if cl.Offset < 0 {
					return nil, Errf("invalid", "cannot extend before the start of the recording")
				}
			} else if start != cl.Start {
				shiftNotes(c.P, cl, cl.Start-start)
			}
			cl.Start, cl.Length = start, length
			return cl, nil
		}})
	Register(&Command{Name: "clip.quantize", Summary: "Quantize note starts (and optionally ends)", Mutates: true, UI: []string{"pianoroll:quantize", "key:q"},
		Params: []Param{req(pID("clip", "MIDI clip")), def(pNum("grid", "Grid in beats (0.25 = 1/16)", 0.0625, 4), 0.25), def(pNum("strength", "0..1", 0, 1), 1.0), pBool("ends", "Quantize ends too"), pIDs("notes", "Only these notes")},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			g, s := c.Args.Float("grid"), c.Args.Float("strength")
			notes := cl.Notes
			if c.Args.Has("notes") {
				if notes, err = notesByIDs(cl, c.Args.IDs("notes")); err != nil {
					return nil, err
				}
			}
			for _, n := range notes {
				q := math.Round(n.Start/g) * g
				end := n.Start + n.Length
				n.Start = r6(n.Start + (q-n.Start)*s)
				if c.Args.Bool("ends") {
					qe := math.Max(math.Round(end/g)*g, q+g)
					end = end + (qe-end)*s
				}
				n.Length = r6(math.Max(0.01, end-n.Start))
			}
			cl.SortNotes()
			return map[string]any{"quantized": len(notes)}, nil
		}})
	Register(&Command{Name: "clip.transpose", Summary: "Transpose notes, optionally snapping to the project key", Mutates: true, UI: []string{"pianoroll:transpose", "pianoroll:snap-key"},
		Params: []Param{req(pID("clip", "MIDI clip")), def(pInt("semitones", "Semitones", -48, 48), 0.0), pBool("snapToKey", "Snap pitches into the project scale"), pIDs("notes", "Only these notes")},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			notes := cl.Notes
			if c.Args.Has("notes") {
				if notes, err = notesByIDs(cl, c.Args.IDs("notes")); err != nil {
					return nil, err
				}
			}
			for _, n := range notes {
				p := n.Pitch + c.Args.Int("semitones")
				if c.Args.Bool("snapToKey") {
					p = model.SnapToScale(p, c.P.KeyRoot, c.P.Scale)
				}
				if p < 0 || p > 127 {
					return nil, Errf("invalid", "note %s would leave the MIDI range", n.ID).WithParam("semitones")
				}
				n.Pitch = p
			}
			return map[string]any{"changed": len(notes)}, nil
		}})
	Register(&Command{Name: "clip.vary", Summary: "Deterministic pattern variation (humanize, thin, fill, ratchet, reverse, invert, shift)", Mutates: true, UI: []string{"pianoroll:vary", "steps:vary"},
		Params: []Param{req(pID("clip", "MIDI clip")), req(pEnum("kind", "Variation", "humanize", "thin", "fill", "ratchet", "reverse", "invert", "shift", "accent")),
			def(pNum("amount", "0..1", 0, 1), 0.5), def(pInt("seed", "Seed (same seed = same result)", 0, 1e9), 1.0)},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			return varyClip(c.P, cl, c.Args.String("kind"), c.Args.Float("amount"), uint64(c.Args.Int("seed")))
		}})

	Register(&Command{Name: "note.add", Summary: "Add notes to a MIDI clip", Mutates: true, UI: []string{"pianoroll:draw-note", "steps:toggle", "midi:step-input"},
		Params: []Param{req(pID("clip", "MIDI clip")), pPitch("pitch", "Pitch"), pBeats("start", "Start beat within the clip"), def(pBeats("length", "Length in beats"), 0.25),
			def(pNum("velocity", "Velocity 0..1", 0, 1), 0.8), pJSON("notes", "Several notes as a list")},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			before := len(cl.Notes)
			if c.Args.Has("notes") {
				if err := addNotes(c, cl, "notes"); err != nil {
					return nil, err
				}
			} else {
				if !c.Args.Has("pitch") || !c.Args.Has("start") {
					return nil, Errf("invalid", "give --pitch and --start, or --notes")
				}
				n := &model.Note{ID: c.P.NewID("n"), Pitch: c.Args.Int("pitch"), Start: r6(c.Args.Float("start")), Length: r6(c.Args.Float("length")), Velocity: c.Args.Float("velocity")}
				if n.Length <= 0 {
					return nil, Errf("invalid", "length must be positive").WithParam("length")
				}
				cl.Notes = append(cl.Notes, n)
			}
			added := cl.Notes[before:]
			cl.SortNotes()
			out := []any{}
			for _, n := range added {
				out = append(out, noteSummary(n))
			}
			if len(out) == 1 {
				return out[0], nil
			}
			return out, nil
		}})
	Register(&Command{Name: "note.remove", Summary: "Delete notes", Mutates: true, UI: []string{"pianoroll:delete", "steps:toggle", "key:delete"},
		Params: []Param{req(pID("clip", "MIDI clip")), req(pIDs("notes", "Note ids"))},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			if _, err := notesByIDs(cl, c.Args.IDs("notes")); err != nil {
				return nil, err
			}
			del := map[string]bool{}
			for _, id := range c.Args.IDs("notes") {
				del[id] = true
			}
			keep := []*model.Note{}
			for _, n := range cl.Notes {
				if !del[n.ID] {
					keep = append(keep, n)
				}
			}
			cl.Notes = keep
			return map[string]any{"removed": c.Args.IDs("notes")}, nil
		}})
	Register(&Command{Name: "note.set", Summary: "Change notes: pitch, timing, length, velocity, or shift them", Mutates: true,
		UI: []string{"pianoroll:drag-note", "pianoroll:resize-note", "pianoroll:velocity", "pianoroll:octave", "key:arrows-notes"},
		Params: []Param{req(pID("clip", "MIDI clip")), req(pIDs("notes", "Note ids")), pPitch("pitch", "Absolute pitch"), pBeats("start", "Absolute start"), pBeats("length", "Length"),
			pNum("velocity", "Velocity", 0, 1), pInt("semitones", "Shift pitch by", -48, 48), pInt("octaves", "Shift by octaves (fix octave errors)", -4, 4),
			pNum("delta", "Shift time by beats", -96000, 96000), pNum("velocityDelta", "Change velocity by", -1, 1),
			pNum("chance", "Chance to play each time, 0 to 1", 0, 1), pNum("micro", "Micro-timing in beats, kept when quantising", -4, 4), pInt("ratchet", "Repeats inside the note (0 = off)", 0, 32),
			pBool("slide", "Glide from the previous note"), pBool("mute", "Silence the note without deleting it"), pNum("cents", "Fine tuning in cents", -1200, 1200), pStr("lyric", "Word or syllable under the note")},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			notes, err := notesByIDs(cl, c.Args.IDs("notes"))
			if err != nil {
				return nil, err
			}
			a := c.Args
			for _, n := range notes {
				if a.Has("pitch") {
					n.Pitch = a.Int("pitch")
				}
				n.Pitch += a.Int("semitones") + 12*a.Int("octaves")
				if n.Pitch < 0 || n.Pitch > 127 {
					return nil, Errf("invalid", "note %s would leave the MIDI range 0–127", n.ID)
				}
				if a.Has("start") {
					n.Start = r6(a.Float("start"))
				}
				n.Start = r6(n.Start + a.Float("delta"))
				if n.Start < 0 {
					return nil, Errf("invalid", "note %s would start before its clip", n.ID).WithParam("delta")
				}
				if a.Has("length") {
					n.Length = r6(a.Float("length"))
					if n.Length <= 0 {
						return nil, Errf("invalid", "length must be positive").WithParam("length")
					}
				}
				if a.Has("velocity") {
					n.Velocity = a.Float("velocity")
				}
				n.Velocity = clampF(n.Velocity+a.Float("velocityDelta"), 0.01, 1)
				if a.Has("pitch") || a.Has("semitones") || a.Has("octaves") {
					n.Flag = "" // a human checked it
				}
				if a.Has("chance") {
					n.Chance = f64(a.Float("chance"))
					if *n.Chance == 1 {
						n.Chance = nil
					}
				}
				if a.Has("micro") {
					n.Micro = r6(a.Float("micro"))
				}
				if a.Has("ratchet") {
					n.Ratchet = a.Int("ratchet")
					if n.Ratchet == 1 {
						n.Ratchet = 0
					}
				}
				if a.Has("slide") {
					n.Slide = a.Bool("slide")
				}
				if a.Has("mute") {
					n.Mute = a.Bool("mute")
				}
				if a.Has("cents") {
					n.Cents = a.Float("cents")
				}
				if a.Has("lyric") {
					n.Lyric = a.String("lyric")
				}
			}
			cl.SortNotes()
			out := []any{}
			for _, n := range notes {
				out = append(out, noteSummary(n))
			}
			return out, nil
		}})
	Register(&Command{Name: "note.split", Summary: "Split a note in two", Mutates: true, UI: []string{"pianoroll:split"},
		Params: []Param{req(pID("clip", "MIDI clip")), req(pID("note", "Note id")), req(pBeats("at", "Clip beat to split at"))},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			n, _ := cl.FindNote(c.Args.String("note"))
			if n == nil {
				return nil, Errf("not_found", "no note %q", c.Args.String("note")).WithParam("note")
			}
			at := r6(c.Args.Float("at"))
			if at <= n.Start || at >= n.Start+n.Length {
				return nil, Errf("invalid", "beat %g is not inside note %s", at, n.ID).WithParam("at")
			}
			right := *n
			right.ID = c.P.NewID("n")
			right.Start = at
			right.Length = r6(n.Start + n.Length - at)
			n.Length = r6(at - n.Start)
			cl.Notes = append(cl.Notes, &right)
			cl.SortNotes()
			return map[string]any{"left": noteSummary(n), "right": noteSummary(&right)}, nil
		}})
	Register(&Command{Name: "note.merge", Summary: "Merge notes into one (first note's pitch, spanning all)", Mutates: true, UI: []string{"pianoroll:merge"},
		Params: []Param{req(pID("clip", "MIDI clip")), req(pIDs("notes", "Two or more note ids"))},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			notes, err := notesByIDs(cl, c.Args.IDs("notes"))
			if err != nil {
				return nil, err
			}
			if len(notes) < 2 {
				return nil, Errf("invalid", "give at least two notes").WithParam("notes")
			}
			sort.Slice(notes, func(i, j int) bool { return notes[i].Start < notes[j].Start })
			first := notes[0]
			end := first.Start + first.Length
			vmax := first.Velocity
			for _, n := range notes[1:] {
				end = math.Max(end, n.Start+n.Length)
				vmax = math.Max(vmax, n.Velocity)
			}
			first.Length = r6(end - first.Start)
			first.Velocity = vmax
			first.Flag = ""
			del := map[string]bool{}
			for _, n := range notes[1:] {
				del[n.ID] = true
			}
			keep := []*model.Note{}
			for _, n := range cl.Notes {
				if !del[n.ID] {
					keep = append(keep, n)
				}
			}
			cl.Notes = keep
			return noteSummary(first), nil
		}})

	Register(&Command{Name: "pattern.steps", Summary: "Write a step-sequencer row (x = hit, X = accent, . = rest)", Mutates: true, UI: []string{"steps:row"},
		Params: []Param{req(pID("clip", "MIDI clip")), req(pPitch("pitch", "Drum note or pitch (36 kick, 38 snare, 42 hat...)")), req(pStr("steps", "e.g. x...x...x...x... ; | separators are ignored")),
			def(pNum("grid", "Step length in beats", 0.0625, 4), 0.25), def(pNum("velocity", "Velocity for x", 0, 1), 0.8), def(pNum("accent", "Velocity for X", 0, 1), 1.0), pBeats("offset", "Start beat within the clip")},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			steps := strings.ReplaceAll(strings.ReplaceAll(c.Args.String("steps"), "|", ""), " ", "")
			g := c.Args.Float("grid")
			off := c.Args.Float("offset")
			pitch := c.Args.Int("pitch")
			span := float64(len(steps)) * g
			keep := []*model.Note{}
			for _, n := range cl.Notes {
				if n.Pitch == pitch && n.Start >= off-1e-9 && n.Start < off+span-1e-9 {
					continue
				}
				keep = append(keep, n)
			}
			cl.Notes = keep
			hits := 0
			for i, ch := range steps {
				var v float64
				switch ch {
				case 'x', 'o', '1':
					v = c.Args.Float("velocity")
				case 'X', 'O':
					v = c.Args.Float("accent")
				case '.', '-', '0', '_':
					continue
				default:
					return nil, Errf("invalid", "unexpected step character %q", ch).WithParam("steps").WithHint("use x, X and .")
				}
				cl.Notes = append(cl.Notes, &model.Note{ID: c.P.NewID("n"), Pitch: pitch, Start: r6(off + float64(i)*g), Length: r6(g * 0.9), Velocity: v})
				hits++
			}
			cl.SortNotes()
			if off+span > cl.Length {
				cl.Length = r6(off + span)
			}
			return map[string]any{"hits": hits, "steps": len(steps)}, nil
		}})
	Register(&Command{Name: "pattern.euclid", Summary: "Write a Euclidean rhythm row", Mutates: true, UI: []string{"steps:euclid"},
		Params: []Param{req(pID("clip", "MIDI clip")), req(pPitch("pitch", "Drum note")), req(pInt("hits", "Hits", 0, 64)), def(pInt("steps", "Steps", 1, 64), 16.0),
			pInt("rotate", "Rotate right", 0, 63), def(pNum("grid", "Step length", 0.0625, 4), 0.25), def(pNum("velocity", "Velocity", 0, 1), 0.8)},
		Run: func(c *Ctx) (any, error) {
			n, k, rot := c.Args.Int("steps"), c.Args.Int("hits"), c.Args.Int("rotate")
			if k > n {
				return nil, Errf("invalid", "more hits than steps").WithParam("hits")
			}
			pat := make([]byte, n)
			for i := 0; i < n; i++ {
				if (i*k)%n < k {
					pat[(i+rot)%n] = 'x'
				} else {
					pat[(i+rot)%n] = '.'
				}
			}
			c.Args["steps"] = string(pat)
			c.Args["accent"] = c.Args.Float("velocity")
			cmd, _ := Lookup("pattern.steps")
			res, err := cmd.Run(c)
			if err != nil {
				return nil, err
			}
			m := res.(map[string]any)
			m["pattern"] = string(pat)
			return m, nil
		}})
	Register(&Command{Name: "pattern.generate", Summary: "Generate drums by genre, a bassline or a melody in key (follows the chord track), seeded", Mutates: true, UI: []string{"steps:generate", "pianoroll:generate"},
		Params: []Param{req(pID("clip", "MIDI clip")), req(pEnum("style", "Pattern style", append([]string{"four-floor", "breakbeat", "halftime", "motorik", "psych-shuffle", "root-pulse", "octave-bounce", "acid-walk", "drone-arp"}, genreStyles()...)...)),
			def(pInt("bars", "Bars", 1, 16), 1.0), def(pInt("seed", "Seed", 0, 1e9), 1.0), def(pPitch("root", "Octave of melodic styles (melodies sit two octaves above a bass root)"), 36.0), pBool("replace", "Clear the clip first")},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			if c.Args.Bool("replace") {
				cl.Notes = []*model.Note{}
			}
			if n, ok := generateGenre(c.P, cl, c.Args.String("style"), c.Args.Int("bars"), uint64(c.Args.Int("seed")), c.Args.Int("root")); ok {
				return map[string]any{"notes": n}, nil
			}
			n := generatePattern(c.P, cl, c.Args.String("style"), c.Args.Int("bars"), uint64(c.Args.Int("seed")), c.Args.Int("root"))
			return map[string]any{"notes": n}, nil
		}})

	Register(&Command{Name: "section.add", Summary: "Mark a song section (intro, verse, chorus...)", Mutates: true, UI: []string{"arrange:add-section"},
		Params: []Param{req(pStr("name", "Section name")), req(pBeats("start", "Start beat")), req(pBeats("length", "Length in beats")), pStr("color", "#rrggbb")},
		Run: func(c *Ctx) (any, error) {
			s := &model.Section{ID: c.P.NewID("sec"), Name: c.Args.String("name"), Start: r6(c.Args.Float("start")), Length: r6(c.Args.Float("length")), Color: c.Args.String("color")}
			if s.Length <= 0 {
				return nil, Errf("invalid", "length must be positive").WithParam("length")
			}
			c.P.Sections = append(c.P.Sections, s)
			sort.Slice(c.P.Sections, func(i, j int) bool { return c.P.Sections[i].Start < c.P.Sections[j].Start })
			return s, nil
		}})
	Register(&Command{Name: "section.set", Summary: "Rename or resize a section", Mutates: true, UI: []string{"arrange:edit-section"},
		Params: []Param{req(pID("section", "Section id")), pStr("name", "Name"), pBeats("start", "Start"), pBeats("length", "Length"), pStr("color", "#rrggbb")},
		Run: func(c *Ctx) (any, error) {
			for _, s := range c.P.Sections {
				if s.ID == c.Args.String("section") {
					if c.Args.Has("name") {
						s.Name = c.Args.String("name")
					}
					if c.Args.Has("start") {
						s.Start = r6(c.Args.Float("start"))
					}
					if c.Args.Has("length") {
						s.Length = r6(c.Args.Float("length"))
					}
					if c.Args.Has("color") {
						s.Color = c.Args.String("color")
					}
					return s, nil
				}
			}
			return nil, Errf("not_found", "no section %q", c.Args.String("section")).WithParam("section")
		}})
	Register(&Command{Name: "section.remove", Summary: "Remove a section marker (clips stay)", Mutates: true, UI: []string{"arrange:remove-section"},
		Params: []Param{req(pID("section", "Section id"))},
		Run: func(c *Ctx) (any, error) {
			for i, s := range c.P.Sections {
				if s.ID == c.Args.String("section") {
					c.P.Sections = append(c.P.Sections[:i], c.P.Sections[i+1:]...)
					return map[string]any{"removed": s.ID}, nil
				}
			}
			return nil, Errf("not_found", "no section %q", c.Args.String("section")).WithParam("section")
		}})
	Register(&Command{Name: "section.duplicate", Summary: "Copy a section's clips and automation to another position", Mutates: true, UI: []string{"arrange:duplicate-section"},
		Params: []Param{req(pID("section", "Section id")), pBeats("to", "Destination beat (default: right after)"), pStr("name", "Name of the new section"), pBool("insert", "Push later material right to make room")},
		Run: func(c *Ctx) (any, error) {
			var src *model.Section
			for _, s := range c.P.Sections {
				if s.ID == c.Args.String("section") {
					src = s
				}
			}
			if src == nil {
				return nil, Errf("not_found", "no section %q", c.Args.String("section")).WithParam("section")
			}
			to := src.Start + src.Length
			if c.Args.Has("to") {
				to = r6(c.Args.Float("to"))
			}
			if c.Args.Bool("insert") {
				shiftAfter(c.P, to, src.Length)
			}
			s0, s1 := src.Start, src.Start+src.Length
			d := to - s0
			copied := 0
			for _, t := range c.P.AllTracks() {
				var add []*model.Clip
				for _, cl := range t.Clips {
					if cl.Start >= s0-1e-9 && cl.Start < s1-1e-9 {
						nc := copyClip(c.P, cl)
						nc.Start = r6(cl.Start + d)
						add = append(add, nc)
					}
				}
				t.Clips = append(t.Clips, add...)
				copied += len(add)
				sortClips(t)
				for _, l := range t.Automation {
					var pts []model.AutoPoint
					for _, p := range l.Points {
						if p.Beat >= s0-1e-9 && p.Beat < s1-1e-9 {
							pts = append(pts, model.AutoPoint{Beat: r6(p.Beat + d), Value: p.Value, Curve: p.Curve})
						}
					}
					if len(pts) > 0 {
						// keep the destination range's own points out of the way
						var keep []model.AutoPoint
						for _, p := range l.Points {
							if p.Beat < to-1e-9 || p.Beat >= to+src.Length-1e-9 {
								keep = append(keep, p)
							}
						}
						l.Points = append(keep, pts...)
						sortPoints(l)
					}
				}
			}
			name := c.Args.String("name")
			if name == "" {
				name = src.Name + " 2"
			}
			ns := &model.Section{ID: c.P.NewID("sec"), Name: name, Start: to, Length: src.Length, Color: src.Color}
			c.P.Sections = append(c.P.Sections, ns)
			sort.Slice(c.P.Sections, func(i, j int) bool { return c.P.Sections[i].Start < c.P.Sections[j].Start })
			return map[string]any{"section": ns, "clipsCopied": copied}, nil
		}})
	Register(&Command{Name: "marker.add", Summary: "Add a marker", Mutates: true, UI: []string{"timeline:add-marker", "key:m"},
		Params: []Param{req(pBeats("beat", "Beat")), def(pStr("name", "Name"), "Marker")},
		Run: func(c *Ctx) (any, error) {
			m := &model.Marker{ID: c.P.NewID("m"), Name: c.Args.String("name"), Beat: r6(c.Args.Float("beat"))}
			c.P.Markers = append(c.P.Markers, m)
			sort.Slice(c.P.Markers, func(i, j int) bool { return c.P.Markers[i].Beat < c.P.Markers[j].Beat })
			return m, nil
		}})
	Register(&Command{Name: "marker.set", Summary: "Move or rename a marker", Mutates: true, UI: []string{"timeline:edit-marker"},
		Params: []Param{req(pID("marker", "Marker id")), pBeats("beat", "Beat"), pStr("name", "Name")},
		Run: func(c *Ctx) (any, error) {
			for _, m := range c.P.Markers {
				if m.ID == c.Args.String("marker") {
					if c.Args.Has("beat") {
						m.Beat = r6(c.Args.Float("beat"))
					}
					if c.Args.Has("name") {
						m.Name = c.Args.String("name")
					}
					return m, nil
				}
			}
			return nil, Errf("not_found", "no marker %q", c.Args.String("marker")).WithParam("marker")
		}})
	Register(&Command{Name: "marker.remove", Summary: "Remove a marker", Mutates: true, UI: []string{"timeline:remove-marker"},
		Params: []Param{req(pID("marker", "Marker id"))},
		Run: func(c *Ctx) (any, error) {
			for i, m := range c.P.Markers {
				if m.ID == c.Args.String("marker") {
					c.P.Markers = append(c.P.Markers[:i], c.P.Markers[i+1:]...)
					return map[string]any{"removed": m.ID}, nil
				}
			}
			return nil, Errf("not_found", "no marker %q", c.Args.String("marker")).WithParam("marker")
		}})
	Register(&Command{Name: "take.select", Summary: "Choose the active take in a take group (others are muted, never deleted)", Mutates: true, UI: []string{"timeline:take-select"},
		Params: []Param{req(pID("clip", "Clip to make active"))},
		Run: func(c *Ctx) (any, error) {
			cl, t, err := clipArg(c, "clip")
			if err != nil {
				return nil, err
			}
			if cl.TakeGroup == "" {
				return nil, Errf("invalid", "clip %s is not part of a take group", cl.ID)
			}
			for _, x := range t.Clips {
				if x.TakeGroup == cl.TakeGroup && overlaps(x, cl) {
					x.Muted = x.ID != cl.ID
				}
			}
			return map[string]any{"active": cl.ID, "group": cl.TakeGroup}, nil
		}})
}

func overlaps(a, b *model.Clip) bool { return a.Start < b.End()-1e-9 && b.Start < a.End()-1e-9 }

func addNotes(c *Ctx, cl *model.Clip, key string) error {
	var in []struct {
		Pitch    any     `json:"pitch"`
		Start    float64 `json:"start"`
		Length   float64 `json:"length"`
		Velocity float64 `json:"velocity"`

		Chance  *float64 `json:"chance"`
		Micro   float64  `json:"micro"`
		Ratchet int      `json:"ratchet"`
		Slide   bool     `json:"slide"`
		Mute    bool     `json:"mute"`
		Cents   float64  `json:"cents"`
		Lyric   string   `json:"lyric"`
	}
	if err := c.Args.Decode(key, &in); err != nil {
		return err
	}
	if len(cl.Notes)+len(in) > model.MaxNotesPerClip {
		return Errf("invalid", "too many notes for one clip (limit %d)", model.MaxNotesPerClip).WithParam(key)
	}
	for i, n := range in {
		var pitch int
		switch p := n.Pitch.(type) {
		case float64:
			pitch = int(p)
		case string:
			v, err := model.ParsePitch(p)
			if err != nil {
				return Errf("invalid", "note %d: %v", i, err).WithParam(key)
			}
			pitch = v
		default:
			return Errf("invalid", "note %d: missing pitch", i).WithParam(key)
		}
		if n.Length <= 0 {
			n.Length = 0.25
		}
		if n.Velocity <= 0 {
			n.Velocity = 0.8
		}
		if pitch < 0 || pitch > 127 || n.Start < 0 || n.Velocity > 1 {
			return Errf("invalid", "note %d is out of range (pitch 0–127, start ≥ 0, velocity ≤ 1)", i).WithParam(key)
		}
		cl.Notes = append(cl.Notes, &model.Note{ID: c.P.NewID("n"), Pitch: pitch, Start: r6(n.Start), Length: r6(n.Length), Velocity: n.Velocity,
			Chance: n.Chance, Micro: n.Micro, Ratchet: n.Ratchet, Slide: n.Slide, Mute: n.Mute, Cents: n.Cents, Lyric: n.Lyric})
	}
	return nil
}

func copyClip(p *model.Project, cl *model.Clip) *model.Clip {
	nc := *cl
	nc.ID = p.NewID("c")
	nc.Notes = nil
	nc.PitchEdits = nil
	for _, e := range cl.PitchEdits {
		v := *e
		v.ID = p.NewID("v")
		nc.PitchEdits = append(nc.PitchEdits, &v)
	}
	nc.Warps = nil
	for _, w := range cl.Warps {
		v := *w
		v.ID = p.NewID("w")
		nc.Warps = append(nc.Warps, &v)
	}
	if cl.Kind == "midi" {
		nc.Notes = []*model.Note{}
		for _, n := range cl.Notes {
			nn := *n
			nn.ID = p.NewID("n")
			nc.Notes = append(nc.Notes, &nn)
		}
	}
	if cl.Source != nil {
		s := *cl.Source
		nc.Source = &s
	}
	return &nc
}

func shiftNotes(p *model.Project, cl *model.Clip, d float64) {
	keep := []*model.Note{}
	for _, n := range cl.Notes {
		n.Start = r6(n.Start + d)
		if n.Start+n.Length <= 0 {
			continue // fully before the new start: hidden (undo restores it)
		}
		if n.Start < 0 {
			n.Length = r6(n.Length + n.Start)
			n.Start = 0
		}
		keep = append(keep, n)
	}
	cl.Notes = keep
}

func splitClip(p *model.Project, cl *model.Clip, at float64) *model.Clip {
	right := copyClip(p, cl)
	d := at - cl.Start
	right.Start = at
	right.Length = r6(cl.End() - at)
	cl.Length = r6(d)
	if cl.Kind == "midi" {
		var left, rnotes []*model.Note
		for _, n := range cl.Notes {
			if n.Start < d-1e-9 {
				if n.Start+n.Length > d {
					n.Length = r6(d - n.Start)
				}
				left = append(left, n)
			}
		}
		for _, n := range right.Notes {
			if n.Start >= d-1e-9 {
				n.Start = r6(n.Start - d)
				rnotes = append(rnotes, n)
			}
		}
		if left == nil {
			left = []*model.Note{}
		}
		if rnotes == nil {
			rnotes = []*model.Note{}
		}
		cl.Notes, right.Notes = left, rnotes
		if cl.LoopLength > 0 {
			cl.LoopLength, right.LoopLength = 0, 0
		}
	} else {
		rate := clipSourceRate(cl)
		if cl.Reverse {
			// The left piece plays the later portion of the source backward.
			cl.Offset = r6(cl.Offset + (p.Seconds(right.End())-p.Seconds(at))*rate)
		} else {
			right.Offset = r6(cl.Offset + (p.Seconds(at)-p.Seconds(cl.Start))*rate)
		}
		right.GainPoints = shiftEnvelope(cl.GainPoints, p.Seconds(at)-p.Seconds(cl.Start))
		right.FadeIn = 0
		cl.FadeOut = 0
	}
	return right
}

func shiftAfter(p *model.Project, at, d float64) {
	for _, t := range p.AllTracks() {
		for _, cl := range t.Clips {
			if cl.Start >= at-1e-9 {
				cl.Start = r6(cl.Start + d)
			}
		}
		for _, l := range t.Automation {
			for i := range l.Points {
				if l.Points[i].Beat >= at-1e-9 {
					l.Points[i].Beat = r6(l.Points[i].Beat + d)
				}
			}
		}
	}
	for _, s := range p.Sections {
		if s.Start >= at-1e-9 {
			s.Start = r6(s.Start + d)
		}
	}
	for _, m := range p.Markers {
		if m.Beat >= at-1e-9 {
			m.Beat = r6(m.Beat + d)
		}
	}
}

func varyClip(p *model.Project, cl *model.Clip, kind string, amt float64, seed uint64) (any, error) {
	rng := dsp.NewRand(dsp.Hash(seed, 0x51ed))
	changed := 0
	switch kind {
	case "humanize":
		for _, n := range cl.Notes {
			n.Start = r6(math.Max(0, n.Start+rng.Bipolar()*0.03*amt))
			n.Velocity = clampF(n.Velocity+rng.Bipolar()*0.2*amt, 0.05, 1)
			changed++
		}
	case "thin":
		keep := []*model.Note{}
		for _, n := range cl.Notes {
			onBeat := math.Abs(n.Start-math.Round(n.Start)) < 1e-6
			if !onBeat && rng.Float() < amt*0.7 {
				changed++
				continue
			}
			keep = append(keep, n)
		}
		cl.Notes = keep
	case "fill":
		// add ghost notes on empty 16ths of the last beat of each bar for pitches used
		pitches := map[int]bool{}
		occupied := map[[2]int]bool{}
		for _, n := range cl.Notes {
			pitches[n.Pitch] = true
			occupied[[2]int{n.Pitch, int(math.Round(n.Start * 4))}] = true
		}
		var ps []int
		for pp := range pitches {
			ps = append(ps, pp)
		}
		sort.Ints(ps)
		if len(ps) == 0 {
			return nil, Errf("invalid", "fill needs at least one note to know which sounds to use")
		}
		bpb := p.BeatsPerBar()
		for bar := 0.0; bar < cl.Length; bar += bpb {
			for s := 0; s < 4; s++ {
				b := bar + bpb - 1 + float64(s)*0.25
				if b >= cl.Length {
					continue
				}
				if rng.Float() < amt {
					pp := ps[int(rng.Float()*float64(len(ps)))%len(ps)]
					if !occupied[[2]int{pp, int(math.Round(b * 4))}] {
						cl.Notes = append(cl.Notes, &model.Note{ID: p.NewID("n"), Pitch: pp, Start: r6(b), Length: 0.2, Velocity: 0.35 + 0.4*rng.Float()})
						changed++
					}
				}
			}
		}
	case "ratchet":
		var add []*model.Note
		for _, n := range cl.Notes {
			if n.Length >= 0.2 && rng.Float() < amt*0.5 {
				half := r6(n.Length / 2)
				n.Length = half
				add = append(add, &model.Note{ID: p.NewID("n"), Pitch: n.Pitch, Start: r6(n.Start + half), Length: half, Velocity: n.Velocity * 0.8})
				changed++
			}
		}
		cl.Notes = append(cl.Notes, add...)
	case "reverse":
		span := cl.Length
		if cl.LoopLength > 0 {
			span = cl.LoopLength
		}
		for _, n := range cl.Notes {
			n.Start = r6(math.Max(0, span-n.Start-n.Length))
			changed++
		}
	case "invert":
		if len(cl.Notes) == 0 {
			break
		}
		lo, hi := 127, 0
		for _, n := range cl.Notes {
			if n.Pitch < lo {
				lo = n.Pitch
			}
			if n.Pitch > hi {
				hi = n.Pitch
			}
		}
		for _, n := range cl.Notes {
			n.Pitch = model.SnapToScale(hi+lo-n.Pitch, p.KeyRoot, p.Scale)
			changed++
		}
	case "shift":
		steps := math.Round(amt * 8)
		span := cl.Length
		if cl.LoopLength > 0 {
			span = cl.LoopLength
		}
		for _, n := range cl.Notes {
			n.Start = r6(math.Mod(n.Start+steps*0.25, span))
			changed++
		}
	case "accent":
		for _, n := range cl.Notes {
			if math.Abs(n.Start-math.Round(n.Start)) < 1e-6 {
				n.Velocity = clampF(n.Velocity+0.25*amt, 0, 1)
			} else {
				n.Velocity = clampF(n.Velocity-0.25*amt, 0.05, 1)
			}
			changed++
		}
	}
	cl.SortNotes()
	return map[string]any{"kind": kind, "changed": changed, "notes": len(cl.Notes)}, nil
}

func generatePattern(p *model.Project, cl *model.Clip, style string, bars int, seed uint64, root int) int {
	rng := dsp.NewRand(dsp.Hash(seed, dsp.Hash(uint64(len(style)), uint64(style[0]))))
	bpb := p.BeatsPerBar()
	add := func(pitch int, start, length, vel float64) {
		if start < 0 || start >= cl.Length && start >= float64(bars)*bpb {
			return
		}
		cl.Notes = append(cl.Notes, &model.Note{ID: p.NewID("n"), Pitch: pitch, Start: r6(start), Length: r6(length), Velocity: clampF(vel, 0.05, 1)})
	}
	before := len(cl.Notes)
	scale := model.Scales[p.Scale]
	if len(scale) == 0 {
		scale = model.Scales["minor"]
	}
	deg := func(d int) int {
		oct := d / len(scale)
		i := d % len(scale)
		if i < 0 {
			i += len(scale)
			oct--
		}
		return root + oct*12 + scale[i]
	}
	if root%12 != p.KeyRoot%12 {
		root = root - root%12 + p.KeyRoot%12
	}
	for b := 0; b < bars; b++ {
		o := float64(b) * bpb
		last := b == bars-1
		switch style {
		case "four-floor":
			for i := 0.0; i < bpb; i++ {
				add(36, o+i, 0.25, 0.95)
				add(42, o+i+0.5, 0.2, 0.6+0.2*rng.Float())
			}
			add(39, o+1, 0.25, 0.85)
			add(39, o+3, 0.25, 0.85)
			if last {
				add(46, o+3.5, 0.4, 0.7)
			}
		case "breakbeat":
			add(36, o, 0.25, 1)
			add(36, o+1.75, 0.25, 0.8)
			add(36, o+2.5, 0.25, 0.9)
			add(38, o+1, 0.25, 0.95)
			add(38, o+3, 0.25, 0.95)
			for s := 0.0; s < bpb; s += 0.5 {
				add(42, o+s, 0.2, 0.5+0.3*rng.Float())
			}
			if rng.Float() < 0.6 {
				add(38, o+3.75, 0.2, 0.4)
			}
		case "halftime":
			add(36, o, 0.25, 1)
			if rng.Float() < 0.5 {
				add(36, o+0.75, 0.25, 0.7)
			}
			add(38, o+2, 0.25, 1)
			for s := 0.0; s < bpb; s += 0.5 {
				add(42, o+s, 0.2, 0.45+0.25*rng.Float())
			}
		case "motorik":
			for i := 0.0; i < bpb; i++ {
				add(36, o+i, 0.25, 0.9)
			}
			add(38, o+1, 0.25, 0.8)
			add(38, o+3, 0.25, 0.8)
			for s := 0.0; s < bpb; s += 0.25 {
				add(42, o+s, 0.15, 0.35+0.3*rng.Float())
			}
		case "psych-shuffle":
			for i := 0.0; i < bpb; i++ {
				add(36, o+i, 0.25, 0.8)
				add(42, o+i+0.666667, 0.2, 0.55)
				if rng.Float() < 0.4 {
					add(56, o+i+0.333333, 0.2, 0.4)
				}
			}
			add(38, o+1, 0.25, 0.9)
			add(38, o+3, 0.25, 0.9)
			if last {
				add(61, o+3.5, 0.5, 0.6)
			}
		case "root-pulse":
			for s := 0.0; s < bpb; s += 0.5 {
				v := 0.7
				if math.Mod(s, 1) == 0 {
					v = 0.9
				}
				add(deg(0), o+s, 0.4, v)
			}
			if last {
				add(deg(4), o+bpb-0.5, 0.4, 0.8)
			}
		case "octave-bounce":
			for s := 0.0; s < bpb; s += 0.5 {
				pitch := deg(0)
				if math.Mod(s, 1) != 0 {
					pitch += 12
				}
				add(pitch, o+s, 0.35, 0.85)
			}
		case "acid-walk":
			d := 0
			for s := 0.0; s < bpb; s += 0.25 {
				if rng.Float() < 0.25 {
					continue
				}
				d += int(rng.Float()*5) - 2
				if d < -3 {
					d = -3
				}
				if d > 7 {
					d = 7
				}
				pitch := deg(d)
				if rng.Float() < 0.2 {
					pitch += 12
				}
				l := 0.2
				if rng.Float() < 0.3 {
					l = 0.3 // slides overlap the next note
				}
				add(pitch, o+s, l, 0.6+0.4*rng.Float())
			}
		case "drone-arp":
			add(deg(0), o, bpb, 0.6)
			for s := 0.0; s < bpb; s += 0.25 {
				add(deg(int(rng.Float()*8))+12, o+s, 0.25, 0.3+0.4*rng.Float())
			}
		}
	}
	if float64(bars)*bpb > cl.Length {
		cl.Length = float64(bars) * bpb
	}
	cl.SortNotes()
	return len(cl.Notes) - before
}

// clipSourceRate is source seconds per song second for trim and split.
func clipSourceRate(c *model.Clip) float64 {
	if c.Stretch > 0 && c.Stretch != 1 {
		return 1 / c.Stretch
	}
	return math.Pow(2, c.Pitch/12)
}
