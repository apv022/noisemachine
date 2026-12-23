package analysis

import (
	"math"

	"github.com/apv022/noisemachine/internal/vfft"
)

// Detector is a streaming monophonic pitch detector for live use. Feed it
// samples with Push; it never allocates after NewDetector. It measures the
// normalised square difference (McLeod and Wyvill) over a window of a little
// more than two periods of the lowest pitch.
type Detector struct {
	fs     float64
	dec    int     // decimation factor
	dfs    float64 // rate after decimation
	lp     [3]biq
	ring   []float64
	pos    int
	phase  int
	cnt    int
	hop    int
	win    int
	minTau int
	maxTau int
	fft    *vfft.Real
	x      []float64
	spec   []complex128
	acf    []float64
	nsdf   []float64
	prev   float64 // last accepted lag
	hold   int
	voiced bool
	floor  float64

	// Latest reading. Centre is how many input samples before the newest one
	// the reading applies to.
	Hz      float64
	Clarity float64
	DB      float64
	Centre  int
}

type biq struct{ b0, b1, b2, a1, a2, z1, z2 float64 }

func (q *biq) run(x float64) float64 {
	y := q.b0*x + q.z1
	q.z1 = q.b1*x - q.a1*y + q.z2
	q.z2 = q.b2*x - q.a2*y
	return y
}

func lowpass(f, Q, fs float64) biq {
	w := 2 * math.Pi * f / fs
	c, a := math.Cos(w), math.Sin(w)/(2*Q)
	n := 1 / (1 + a)
	return biq{b0: (1 - c) / 2 * n, b1: (1 - c) * n, b2: (1 - c) / 2 * n, a1: -2 * c * n, a2: (1 - a) * n}
}

func highpass(f, Q, fs float64) biq {
	w := 2 * math.Pi * f / fs
	c, a := math.Cos(w), math.Sin(w)/(2*Q)
	n := 1 / (1 + a)
	return biq{b0: (1 + c) / 2 * n, b1: -(1 + c) * n, b2: (1 + c) / 2 * n, a1: -2 * c * n, a2: (1 - a) * n}
}

// NewDetector covers minHz to maxHz.
func NewDetector(fs, minHz, maxHz float64) *Detector {
	d := &Detector{fs: fs, floor: -90}
	d.dec = max(1, int(fs/12000))
	d.dfs = fs / float64(d.dec)
	cut := math.Min(math.Max(2.2*maxHz, 2000), d.dfs*0.4)
	d.lp[0], d.lp[1], d.lp[2] = lowpass(cut, 0.5412, fs), lowpass(cut, 1.3066, fs), highpass(minHz*0.6, 0.7071, fs)
	d.maxTau = int(math.Ceil(d.dfs/minHz)) + 2
	d.minTau = max(2, int(d.dfs/maxHz))
	d.win = int(2.2 * float64(d.maxTau))
	d.hop = max(1, int(math.Round(d.dfs*0.005)))
	d.fft = vfft.New(d.win + d.maxTau + 2)
	d.ring = make([]float64, d.win)
	d.x = make([]float64, d.fft.N)
	d.acf = make([]float64, d.fft.N)
	d.spec = make([]complex128, d.fft.Bins())
	d.nsdf = make([]float64, d.maxTau+2)
	d.Centre = d.win * d.dec / 2
	return d
}

// Reset forgets all history.
func (d *Detector) Reset() {
	clear(d.ring)
	for i := range d.lp {
		d.lp[i].z1, d.lp[i].z2 = 0, 0
	}
	d.pos, d.phase, d.cnt, d.prev, d.hold, d.voiced = 0, 0, 0, 0, 0, false
	d.Hz, d.Clarity, d.DB, d.floor = 0, 0, -120, -90
}

// Push adds one sample and reports whether a new reading is ready.
func (d *Detector) Push(x float64) bool {
	y := d.lp[2].run(d.lp[1].run(d.lp[0].run(x + 1e-18)))
	d.phase++
	if d.phase < d.dec {
		return false
	}
	d.phase = 0
	d.ring[d.pos] = y
	d.pos++
	if d.pos == len(d.ring) {
		d.pos = 0
	}
	d.cnt++
	if d.cnt < d.hop {
		return false
	}
	d.cnt = 0
	d.analyse()
	return true
}

func (d *Detector) analyse() {
	w := d.win
	n := copy(d.x, d.ring[d.pos:])
	copy(d.x[n:], d.ring[:d.pos])
	clear(d.x[w:])
	var e float64
	for _, v := range d.x[:w] {
		e += v * v
	}
	d.DB = 10 * math.Log10(e/float64(w)+1e-12)
	// slow noise floor: falls quickly, rises 3 dB per second
	if d.DB < d.floor {
		d.floor += 0.3 * (d.DB - d.floor)
	} else {
		d.floor += 0.012
	}
	if e < 1e-9*float64(w) {
		d.Hz, d.Clarity, d.voiced, d.prev = 0, 0, false, 0
		return
	}
	d.fft.Forward(d.x, d.spec)
	for i, c := range d.spec {
		d.spec[i] = complex(vfft.Pow2(c), 0)
	}
	d.fft.Inverse(d.spec, d.acf)
	m := 2 * e
	d.nsdf[0] = 1
	for t := 1; t < len(d.nsdf); t++ {
		a, b := d.x[t-1], d.x[w-t]
		m -= a*a + b*b
		if m > 1e-15 {
			d.nsdf[t] = 2 * d.acf[t] / m
		} else {
			d.nsdf[t] = 0
		}
	}
	tau, val := d.pick()
	if d.prev > 0 && tau > 0 && math.Abs(math.Log2(tau/d.prev)) > 0.7 && d.hold < 2 {
		// an octave or twelfth jump must win twice in a row
		if ot, ov := d.near(d.prev); ov > 0.45 {
			tau, val = ot, ov
		}
		d.hold++
	} else {
		d.hold = 0
	}
	d.Clarity = math.Max(0, math.Min(1, val))
	on := 0.8
	if d.voiced {
		on = 0.6
	}
	d.voiced = tau > 0 && val > on && d.DB > math.Max(-70, d.floor+6)
	if !d.voiced {
		d.Hz, d.prev, d.hold = 0, 0, 0
		return
	}
	d.prev = tau
	d.Hz = d.dfs / tau
}

func (d *Detector) parabola(t int) (float64, float64) {
	a, b, c := d.nsdf[t-1], d.nsdf[t], d.nsdf[t+1]
	den := a - 2*b + c
	if den >= 0 {
		return float64(t), b
	}
	x := 0.5 * (a - c) / den
	return float64(t) + x, b - 0.25*(a-c)*x
}

// pick returns the best peak after the main lobe. Short lags and lags near
// the last pitch get a small head start, which settles octave ties.
func (d *Detector) pick() (float64, float64) {
	t := 1
	for t < d.maxTau && d.nsdf[t] > 0 {
		t++
	}
	bt, bs := 0, 0.0
	for t = max(t, d.minTau); t <= d.maxTau; t++ {
		v := d.nsdf[t]
		if v < 0.3 || v < d.nsdf[t-1] || v < d.nsdf[t+1] {
			continue
		}
		s := v - 0.008*math.Log2(float64(t)/float64(d.maxTau)) + 1
		if d.prev > 0 {
			s -= math.Min(0.025, 0.05*math.Abs(math.Log2(float64(t)/d.prev)))
		}
		if s > bs {
			bt, bs = t, s
		}
	}
	if bt == 0 {
		return 0, 0
	}
	return d.parabola(bt)
}

// near returns the peak closest to lag.
func (d *Detector) near(lag float64) (float64, float64) {
	c := int(math.Round(lag))
	w := max(1, c/10)
	bt, bv := 0, 0.0
	for t := max(2, c-w); t <= min(d.maxTau, c+w); t++ {
		if d.nsdf[t] > bv {
			bt, bv = t, d.nsdf[t]
		}
	}
	if bt == 0 {
		return 0, 0
	}
	return d.parabola(bt)
}

// HopSamples is the number of input samples between readings.
func (d *Detector) HopSamples() int { return d.hop * d.dec }
