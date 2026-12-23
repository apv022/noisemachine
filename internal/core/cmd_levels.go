package core

import (
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/render"
)

var fadeShapes = []string{"linear", "equal-power", "exp", "log", "s-curve"}

func init() {
	clip := req(pID("clip", "Audio clip"))
	Register(&Command{Name: "clip.crossfade", Summary: "Fade the overlap with the next audio clip on this track", Mutates: true, UI: []string{"clip:crossfade"}, Params: []Param{clip, def(pEnum("shape", "Fade shape", fadeShapes...), "equal-power")}, Run: func(c *Ctx) (any, error) {
		cl, t, err := clipArg(c, "clip")
		if err != nil {
			return nil, err
		}
		if cl.Kind != "audio" {
			return nil, Errf("invalid", "choose an audio clip")
		}
		var next *model.Clip
		for _, b := range t.Clips {
			if b.Kind == "audio" && b.Start > cl.Start && b.Start < cl.End() && (next == nil || b.Start < next.Start) {
				next = b
			}
		}
		if next == nil || next.End() < cl.End() {
			return nil, Errf("invalid", "overlap the end with a later audio clip first")
		}
		seconds := c.P.Seconds(cl.End()) - c.P.Seconds(next.Start)
		if seconds > 600 {
			return nil, Errf("invalid", "overlap exceeds 600 seconds")
		}
		cl.FadeOut, next.FadeIn = seconds, seconds
		cl.FadeOutShape, next.FadeInShape = c.Args.String("shape"), c.Args.String("shape")
		return map[string]any{"seconds": seconds, "next": next.ID}, nil
	}})
	Register(&Command{Name: "clip.normalize", Summary: "Set clip gain from isolated audio after clip edits and before track effects", Mutates: true, Long: true, UI: []string{"clip:normalize"}, Params: []Param{clip, def(pEnum("mode", "Level measurement", "peak", "rms", "lufs"), "peak"), req(pNum("target", "Target dBFS or LUFS", -60, 0))}, Run: normalizeClip})
}

func normalizeClip(c *Ctx) (any, error) {
	cl, _, err := clipArg(c, "clip")
	if err != nil {
		return nil, err
	}
	if cl.Kind != "audio" {
		return nil, Errf("invalid", "choose an audio clip")
	}
	p := c.P.Clone()
	b, t := p.FindClip(cl.ID)
	b.Muted = false
	b.Gain = 0
	p.Tracks = []*model.Track{{ID: t.ID, Kind: "audio", Output: "master", Clips: []*model.Clip{b}}}
	p.Master = &model.Track{ID: "master", Kind: "master"}
	opt := render.Options{StartBeat: b.Start, EndBeat: b.End(), SampleRate: p.SampleRate, TailMode: "none"}
	s := render.NewMemorySink(p.SampleRate)
	s.MaxFrames = MaxPreviewSeconds * p.SampleRate
	if _, err := render.Render(c.Context, p, c.loader(), opt, s); err != nil {
		return nil, renderErr(err)
	}
	stats := audio.Analyze(s.Mix)
	level := stats.PeakDBFS
	switch c.Args.String("mode") {
	case "rms":
		level = stats.RMSDBFS
	case "lufs":
		level = stats.LUFS
		if level <= -70 || stats.DurationSec < .4 {
			return nil, Errf("invalid", "need at least 400 ms of audible material")
		}
	}
	gain := c.Args.Float("target") - level
	if gain < -48 || gain > 24 {
		return nil, Errf("invalid", "required gain %.2f dB is outside -48 to +24", gain)
	}
	if stats.TruePeakDBFS+gain > 0 {
		c.Warn("This gain may clip. Check the mix and reduce the track fader.")
	}
	cl.Gain = gain
	return gain, nil
}

// Move the origin of the envelope and interpolate a new boundary when
// trimming across a ramp. Keep points past the end for later extensions.
func shiftEnvelope(points []model.GainPoint, delta float64) []model.GainPoint {
	if len(points) == 0 || delta == 0 {
		return points
	}
	var out []model.GainPoint
	if points[0].At < delta {
		out = append(out, model.GainPoint{DB: render.EnvelopeDB(points, delta)})
	}
	for _, p := range points {
		if p.At < delta || (p.At == delta && len(out) != 0) {
			continue
		}
		p.At -= delta
		out = append(out, p)
	}
	return out
}
