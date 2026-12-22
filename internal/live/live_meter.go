package live

import (
	"math"

	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/render"
)

type trackLevel struct {
	Track string `json:"track"`
	render.Level
}

// Access only on the player goroutine. Readers copy the completed window
// between blocks, so multiple clients see the same meter values.
type meterTap struct {
	interval, frames int
	peak             [2]float32
	power            [2]float64
	output           render.Level
	tracks           [model.MaxTracks]trackLevel
	count            int
}

func (m *meterTap) init(fs int) { m.interval = max(1, fs/20) }

// Stream accumulates post-fader levels across all the spans within a block.
// Read them once, at the same boundary as the final output meter.
func (m *meterTap) tapTracks(p *player) {
	m.count = len(p.s.Project().Tracks)
	for i, t := range p.s.Project().Tracks {
		m.tracks[i] = trackLevel{t.ID, p.s.Level(t.ID)}
	}
}

func (m *meterTap) add(p *player, n int) {
	for c, x := range [2][]float32{p.outL[:n], p.outR[:n]} {
		for _, v := range x {
			m.peak[c] = max(m.peak[c], v, -v)
			m.power[c] += float64(v) * float64(v)
		}
	}
	m.frames += n
	if m.frames < m.interval {
		return
	}
	m.tapTracks(p)
	m.output = render.Level{PeakL: m.peak[0], PeakR: m.peak[1], RMSL: float32(math.Sqrt(m.power[0] / float64(m.frames))), RMSR: float32(math.Sqrt(m.power[1] / float64(m.frames)))}
	m.frames = 0
	m.peak = [2]float32{}
	m.power = [2]float64{}
}
