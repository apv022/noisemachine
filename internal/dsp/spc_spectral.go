package dsp

import (
	"github.com/apv022/noisemachine/internal/vfft"
	"math"
)

const specN = 512

type spectrumChannel struct {
	in, carrier, out [specN]float64
	power            [specN/2 + 1]float64
}
type spectral struct {
	kind                                   string
	fs, phase, hz, threshold, retain, diff float64
	width, pos                             int
	hold, held                             bool
	side                                   [2][]float32
	channels                               [2]spectrumChannel
	fft                                    *vfft.Real
	window                                 []float64
	temp                                   [specN]float64
	bins, key                              [specN/2 + 1]complex128
	rng                                    *Rand
}

func init() {
	for _, typ := range []string{"spectralfreeze", "spectralblur", "talkbox"} {
		RegisterEffect(typ, func(fs float64, seed uint64) Effect {
			return &spectral{kind: typ, fs: fs, fft: vfft.New(specN), window: vfft.SqrtHann(specN), rng: NewRand(seed)}
		})
	}
}
func (e *spectral) SetContext(c *Context) { e.side = [2][]float32{c.SideL, c.SideR} }
func (e *spectral) Tail() float64         { return 4 }
func (e *spectral) SetParams(p Params, _ float64) {
	e.hz = p.Get("frequency", 110)
	e.width = int(p.Get("width", 4))
	e.hold = spcOn(p, "hold")
	if !e.hold {
		e.held = false
	}
	e.threshold = DBToGain(p.Get("threshold", -45))
	e.retain = math.Exp(-.5 * specN * 1000 / (e.fs * p.Get("time", 300)))
	e.diff = p.Get("diffusion", .7)
}
func (e *spectral) Process(l, r []float32) {
	for i := range l {
		for ch, x := range [2][]float32{l, r} {
			c := &e.channels[ch]
			c.in[e.pos] = float64(x[i])
			if e.kind == "talkbox" {
				c.carrier[e.pos] = 2*e.phase - 1
				if i < len(e.side[ch]) {
					c.carrier[e.pos] = float64(e.side[ch][i])
				}
			}
			x[i] = float32(c.out[e.pos])
			c.out[e.pos] = 0
		}
		e.phase = spcFrac(e.phase + e.hz/e.fs)
		e.pos = (e.pos + 1) % specN
		if e.pos%(specN/2) == 0 {
			e.frame()
		}
	}
	e.side = [2][]float32{}
}
func (e *spectral) frame() {
	// A stereo trigger captures both spectra on the same hop.
	capture := false
	if e.hold && !e.held {
		var sum float64
		for j := range e.channels {
			for _, v := range e.channels[j].in {
				sum += v * v
			}
		}
		capture = sum > 2*specN*e.threshold*e.threshold
	}
	for j := range e.channels {
		c := &e.channels[j]
		for i, w := range e.window {
			e.temp[i] = w * c.in[(i+e.pos)%specN]
		}
		e.fft.Forward(e.temp[:], e.bins[:])
		if e.kind == "talkbox" {
			for i, w := range e.window {
				e.temp[i] = w * c.carrier[(i+e.pos)%specN]
			}
			e.fft.Forward(e.temp[:], e.key[:])
			for i, v := range e.bins {
				c.power[i] = vfft.Pow2(v)
			}
			var a, b float64
			for i := -e.width; i < len(e.bins); i++ {
				if k := i + e.width; k < len(e.bins) {
					a += c.power[k]
					b += vfft.Pow2(e.key[k])
				}
				if k := i - e.width - 1; k >= 0 {
					a -= c.power[k]
					b -= vfft.Pow2(e.key[k])
				}
				if i >= 0 {
					e.bins[i] = e.key[i] * complex(math.Sqrt(max(0, a)/(1+max(0, b))), 0)
				}
			}
		} else if e.kind == "spectralblur" || e.held || capture {
			for i, v := range e.bins {
				wet := 1.
				if capture {
					c.power[i] = vfft.Pow2(v)
				} else if e.kind == "spectralblur" {
					c.power[i] = e.retain*c.power[i] + (1-e.retain)*vfft.Pow2(v)
					wet = e.diff
				}
				phase := e.rng.Float()
				mag := math.Sqrt(c.power[i]) * wet
				e.bins[i] = complex(1-wet, 0)*v + complex(mag*spcCos(phase), mag*spcCos(phase-.25))
			}
		}
		e.fft.Inverse(e.bins[:], e.temp[:])
		for i, w := range e.window {
			c.out[(i+e.pos)%specN] += w * e.temp[i]
		}
	}
	e.held = e.held || capture
}
