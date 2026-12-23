package core

import (
	"math"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	clip := req(pID("clip", "Forward audio clip"))
	note := req(pID("note", "Detected note ID"))
	add := func(name, summary, example string, params ...Param) {
		Register(&Command{Name: "vocal." + name, UI: []string{"vocal:" + name}, Summary: summary, Example: "noisemachine vocal " + name + " --clip c1" + example, Mutates: name != "curve", Params: append([]Param{clip}, params...), Run: func(c *Ctx) (any, error) { return vocalCommand(c, name) }})
	}
	add("detect", "Replace note edits with notes detected in the source", "")
	add("curve", "Measure source pitch at five millisecond intervals", "")
	add("snap", "Move detected pitches toward the nearest note in the project key", " --strength 1", def(pNum("strength", "Fraction of correction", 0, 1), 1.0))
	add("reset", "Clear all vocal edits or reset one note", "", pID("note", "Detected note"))
	add("split", "Divide a detected note at a source time", " --note v1 --at 0.5", note, req(pNum("at", "Seconds into the asset", 0, 36000)))
	add("merge", "Join the next note into this one, keeping its edits", " --note v1", note)
	add("edit", "Set note pitch, timbre, timing or level", " --note v1 --target 60", note, pNum("target", "MIDI pitch including fractions", 0, 127), pNum("formant", "Semitones", -24, 24), pNum("gain", "Gain in dB", -70, 24), pNum("shift", "Time shift in seconds", -60, 60), pBool("mute", "Silence this note"), pNum("drift", "Slow pitch drift removal", 0, 1), pNum("vibrato", "Vibrato multiplier", 0, 4), pNum("glide", "Glide from previous note in seconds", 0, 5))
}

func vocalCommand(c *Ctx, name string) (any, error) {
	cl, _, err := clipArg(c, "clip")
	if err != nil {
		return nil, err
	}
	if cl.Kind != "audio" {
		return nil, Errf("invalid", "select an audio clip")
	}
	a := c.Args
	edits := cl.PitchEdits
	switch name {
	case "curve", "detect":
		b, err := c.Store().LoadAsset(c.P, cl.Asset)
		if err != nil {
			return nil, err
		}
		fs := float64(b.SampleRate)
		ratio := cl.Stretch
		if ratio == 0 {
			ratio = 1
		}
		lo := int(math.Round(cl.Offset * fs))
		hi := min(b.Frames(), lo+int(math.Round((c.P.Seconds(cl.End())-c.P.Seconds(cl.Start))*fs/ratio)))
		if hi <= lo {
			return nil, Errf("invalid", "no audio in selected clip")
		}
		if hi-lo > 1<<25 {
			return nil, Errf("invalid", "trim the source to fit the analysis buffer")
		}
		part := &audio.Buffer{SampleRate: b.SampleRate}
		for _, ch := range b.Channels {
			part.Channels = append(part.Channels, ch[lo:hi])
		}
		pt, err := analysis.TrackPitch(c.Context, part, analysis.TrackOptions{})
		if err != nil {
			return nil, err
		}
		if name == "curve" {
			// Bounded waveform for the same source span and time axis as the pitch trace.
			peaks := make([]float64, min(2048, hi-lo))
			for _, ch := range part.Channels {
				for i, x := range ch {
					bin := int(int64(i) * int64(len(peaks)) / int64(hi-lo))
					peaks[bin] = max(peaks[bin], math.Abs(float64(x)))
				}
			}
			return map[string]any{"start": cl.Offset, "duration": float64(hi-lo) / fs, "peaks": peaks, "hop": pt.Hop, "midi": pt.Midi}, nil
		}
		edits = nil
		for _, seg := range pt.Notes(.06) {
			start, end := r6(cl.Offset+seg.Start), r6(cl.Offset+seg.End)
			if end <= start {
				continue
			}
			edits = append(edits, &model.PitchEdit{ID: c.P.NewID("v"), Start: start, End: end, Pitch: seg.Pitch, Target: seg.Pitch, Vibrato: 1})
		}
		if len(edits) == 0 {
			return nil, Errf("invalid", "no sustained notes detected")
		}
		cl.PitchEdits = edits
		return edits, nil
	case "snap":
		if len(edits) == 0 {
			return nil, Errf("invalid", "detect notes first")
		}
		for _, n := range edits {
			target := n.Pitch
			distance := math.Inf(1)
			for midi := 0; midi <= 127; midi++ {
				if nearestTone(midi, c.P.KeyRoot, model.Scales[c.P.Scale]) != midi {
					continue
				}
				if d := math.Abs(float64(midi) - n.Pitch); d < distance {
					distance, target = d, float64(midi)
				}
			}
			n.Target = n.Pitch + (target-n.Pitch)*a.Float("strength")
		}
		return edits, nil
	case "reset":
		if !a.Has("note") {
			cl.PitchEdits = nil
			return cl, nil
		}
	}
	for i, n := range edits {
		if n.ID != a.String("note") {
			continue
		}
		switch name {
		case "reset":
			*n = model.PitchEdit{ID: n.ID, Start: n.Start, End: n.End, Pitch: n.Pitch, Target: n.Pitch, Vibrato: 1}
		case "edit":
			for key, field := range map[string]*float64{"target": &n.Target, "formant": &n.Formant, "gain": &n.Gain, "shift": &n.Shift, "drift": &n.Drift, "vibrato": &n.Vibrato, "glide": &n.Glide} {
				if a.Has(key) {
					*field = a.Float(key)
				}
			}
			if a.Has("mute") {
				n.Mute = a.Bool("mute")
			}
		case "split":
			at := a.Float("at")
			if at < n.Start+.02 || at > n.End-.02 {
				return nil, Errf("invalid", "leave at least 20 ms on each side")
			}
			right := *n
			n.End = at
			right.Start, right.ID = at, c.P.NewID("v")
			edits = append(edits, nil)
			copy(edits[i+2:], edits[i+1:])
			edits[i+1] = &right
			cl.PitchEdits = edits
		case "merge":
			if i+1 == len(edits) {
				return nil, Errf("invalid", "no following note")
			}
			n.End = edits[i+1].End
			cl.PitchEdits = append(edits[:i+1], edits[i+2:]...)
		}
		return cl.PitchEdits, nil
	}
	return nil, Errf("not_found", "no such detected note")
}
