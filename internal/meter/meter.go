// Package meter analyzes bounded stereo renders with fixed working storage.
// Write runs without allocating. Summary computes gated statistics off-line.
package meter

import (
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/vfft"
	"math"
)

const size = 2048
const bands = 64

type Frame struct {
	Seconds     float64        `json:"seconds"`
	Momentary   float64        `json:"momentary"`
	ShortTerm   float64        `json:"shortTerm"`
	K14         float64        `json:"k14"`
	VU          float64        `json:"vu"`
	Correlation float64        `json:"correlation"`
	Spectrum    [bands]int     `json:"spectrum"`
	Scope       [64][2]float32 `json:"scope"`
}

type Meter struct {
	rate, at, filled int
	loud             *audio.LoudnessMeter
	fft              *vfft.Real
	window           []float64
	ring             [2][size]float64
	input            [size]float64
	bins             [size/2 + 1]complex128
	vu, rms, smooth  float64
}

func New(rate, frames int) *Meter {
	m := &Meter{rate: rate, fft: vfft.New(size), window: vfft.Hann(size), loud: audio.NewLoudnessMeter(rate, 2), smooth: 1 - math.Exp(-1/(.065*float64(rate)))}
	m.loud.ReserveFrames(frames)
	return m
}

func (m *Meter) Write(l, r []float32) {
	m.loud.Write([][]float32{l, r})
	for i, s := range l {
		a, b := float64(s), float64(r[i])
		m.ring[0][m.at], m.ring[1][m.at] = a, b
		m.at = (m.at + 1) % size
		m.filled = min(size, m.filled+1)
		m.vu += m.smooth * ((math.Abs(a)+math.Abs(b))*.5 - m.vu)
		m.rms += m.smooth * ((a*a+b*b)*.5 - m.rms)
	}
}

// K-14 and VU use sine-wave calibration, 0 VU at -18 dBFS.
func (m *Meter) Read() Frame {
	var f Frame
	f.Seconds = float64(m.loud.Frames()) / float64(m.rate)
	f.Momentary, f.ShortTerm = m.loud.Recent()
	f.K14 = 14 + audio.DB(math.Sqrt(2*m.rms))
	f.VU = 18 + audio.DB(m.vu*math.Pi/2)
	var ll, rr, lr float64
	for i, x := range m.ring[0] {
		y := m.ring[1][i]
		ll += x * x
		rr += y * y
		lr += x * y
	}
	if ll*rr > 0 {
		f.Correlation = lr / math.Sqrt(ll*rr)
	}
	for i := range f.Scope {
		j := (m.at + size - m.filled + i*m.filled/len(f.Scope)) % size
		f.Scope[i] = [2]float32{float32(m.ring[0][j]), float32(m.ring[1][j])}
	}
	var powers [bands]float64
	for c := range m.ring {
		for i, w := range m.window {
			m.input[i] = m.ring[c][(m.at+i)%size] * w
		}
		m.fft.Forward(m.input[:], m.bins[:])
		for i := 1; i < len(m.bins); i++ {
			idx := min(bands-1, int(math.Log2(float64(i))*bands/10))
			powers[idx] = max(powers[idx], vfft.Pow2(m.bins[i]))
		}
	}
	for i, p := range powers {
		f.Spectrum[i] = int(math.Round(audio.DB(4 * math.Sqrt(p) / size)))
	}
	return f
}

type Summary struct {
	Integrated float64 `json:"integrated"`
	Range      float64 `json:"range"`
	TruePeak   float64 `json:"truePeak"`
}

func (m *Meter) Summary() Summary {
	return Summary{m.loud.Integrated(), m.loud.Range(), audio.DB(m.loud.TruePeak())}
}
