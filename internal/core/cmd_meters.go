package core

import (
	"github.com/apv022/noisemachine/internal/meter"
	"github.com/apv022/noisemachine/internal/render"
)

// Keep a bounded number of visual samples. The integrated loudness and peak
// measurements still include the entire song, including the automatic tail.
type meterSink struct {
	m               *meter.Meter
	interval, until int
	frames          []meter.Frame
}

func (s *meterSink) Write(kind, id string, l, r []float32) error {
	if kind != "mix" {
		return nil
	}
	for len(l) > 0 {
		n := min(s.until, len(l))
		s.m.Write(l[:n], r[:n])
		l, r = l[n:], r[n:]
		s.until -= n
		if s.until == 0 {
			s.frames = append(s.frames, s.m.Read())
			s.until = s.interval
		}
	}
	return nil
}

func init() {
	Register(&Command{Name: "master.meters", Summary: "Render loudness, K-14, VU, stereo and spectrum snapshots over time", Long: true, UI: []string{"master:meters"}, Run: func(c *Ctx) (any, error) {
		opt, err := renderOptions(c)
		if err != nil {
			return nil, err
		}
		duration := c.P.Seconds(c.P.SongEnd()) + opt.TailSeconds
		n := int(duration*float64(opt.SampleRate)) + opt.SampleRate
		interval := max(opt.SampleRate/10, n/500)
		sink := &meterSink{m: meter.New(opt.SampleRate, n), interval: interval, until: interval, frames: make([]meter.Frame, 0, 502)}
		if _, err = render.Render(c.Context, c.P, c.loader(), opt, sink); err != nil {
			return nil, renderErr(err)
		}
		if sink.until != sink.interval {
			sink.frames = append(sink.frames, sink.m.Read())
		}
		if len(sink.frames) == 0 {
			return nil, Errf("invalid", "no audio to measure")
		}
		return map[string]any{"frames": sink.frames, "summary": sink.m.Summary(), "rate": opt.SampleRate}, nil
	}})
}
