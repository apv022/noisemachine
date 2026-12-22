package dsp

import "math"

// Oversampler runs a per-sample nonlinearity at 2, 4 or 8 times the rate
// through linear-phase half-band filters (about 90 dB rejection). The delay
// through Up and Down together is a whole number of samples, see Latency.
type Oversampler struct {
	factor int
	up, dn [3]*hbStage
	n      int
	pad    int
	padBuf [8]float64
	padPos int
	lat    int
}

// hbStage is one half-band filter working at the low rate. Every second tap
// is zero, so one phase is a plain delay and the other a short symmetric FIR.
type hbStage struct {
	h      []float64 // the FIR phase, all taps
	k      int
	hist   []float64 // FIR phase history, doubled so a window is contiguous
	pos, n int
	dl     []float64 // delay phase history
	dpos   int
}

// halfbandTaps designs a Kaiser-windowed half-band filter of 4k+3 taps and
// returns its non-zero side coefficients.
func halfbandTaps(k int, beta float64) []float64 {
	c := 2*k + 1
	h := make([]float64, k+1)
	i0 := func(x float64) float64 {
		s, t := 1.0, 1.0
		for i := 1; i < 40; i++ {
			t *= (x / 2 / float64(i)) * (x / 2 / float64(i))
			s += t
		}
		return s
	}
	var sum float64
	for i := range h {
		d := float64(2*i + 1)
		r := d / float64(c+1)
		h[i] = math.Sin(math.Pi*d/2) / (math.Pi * d) * i0(beta*math.Sqrt(1-r*r)) / i0(beta)
		sum += 2 * h[i]
	}
	for i := range h { // exact unity at DC
		h[i] *= 0.5 / sum
	}
	return h
}

func newHB(k int, beta float64) *hbStage {
	side := halfbandTaps(k, beta)
	s := &hbStage{k: k, n: 2 * (k + 1), h: make([]float64, 2*(k+1)), dl: make([]float64, k+1)}
	s.hist = make([]float64, 2*s.n)
	for i, c := range side {
		s.h[k-i], s.h[k+1+i] = c, c
	}
	return s
}

func dot(h, w []float64) float64 {
	w = w[:len(h)]
	var a, b, c, d float64
	i := 0
	for ; i+4 <= len(h); i += 4 {
		x, y := h[i:i+4:i+4], w[i:i+4:i+4]
		a += x[0] * y[0]
		b += x[1] * y[1]
		c += x[2] * y[2]
		d += x[3] * y[3]
	}
	for ; i < len(h); i++ {
		a += h[i] * w[i]
	}
	return a + b + c + d
}

func (s *hbStage) push(x float64) []float64 {
	if s.pos--; s.pos < 0 {
		s.pos = s.n - 1
	}
	s.hist[s.pos], s.hist[s.pos+s.n] = x, x
	return s.hist[s.pos : s.pos+s.n]
}

func (s *hbStage) upsample(x float64) (a, b float64) {
	w := s.push(x)
	return 2 * dot(s.h, w), w[s.k]
}

func (s *hbStage) downsample(a, b float64) float64 {
	// b is the newer sample and sits on the FIR phase; a meets the centre tap
	s.dl[s.dpos] = a
	if s.dpos++; s.dpos == len(s.dl) {
		s.dpos = 0
	}
	d := s.dl[s.dpos]
	return 0.5*d + dot(s.h, s.push(b))
}

// NewOversampler builds one channel. factor is 1, 2, 4 or 8.
func NewOversampler(factor int) *Oversampler {
	o := &Oversampler{factor: factor}
	ks := [3]int{17, 5, 3}
	for f := factor; f > 1; f /= 2 {
		o.up[o.n], o.dn[o.n] = newHB(ks[o.n], 8), newHB(ks[o.n], 8)
		o.n++
	}
	// total delay in top-rate samples
	d := 0
	for i := 0; i < o.n; i++ {
		d += 2 * (2*o.up[i].k + 1) * (factor >> (i + 1))
	}
	// the down stages keep the second sample of each pair, one step later
	for i := 0; i < o.n; i++ {
		d -= factor >> (i + 1)
	}
	o.pad = ((factor - d%factor) % factor)
	o.lat = (d + o.pad) / max(1, factor)
	return o
}

// Latency is the whole delay in samples at the base rate.
func (o *Oversampler) Latency() int { return o.lat }

// Up returns factor samples for one input sample.
func (o *Oversampler) Up(x float64, out *[8]float64) {
	switch o.n {
	case 0:
		out[0] = x
	case 1:
		out[0], out[1] = o.up[0].upsample(x)
	case 2:
		a, b := o.up[0].upsample(x)
		out[0], out[1] = o.up[1].upsample(a)
		out[2], out[3] = o.up[1].upsample(b)
	case 3:
		a, b := o.up[0].upsample(x)
		c, d := o.up[1].upsample(a)
		out[0], out[1] = o.up[2].upsample(c)
		out[2], out[3] = o.up[2].upsample(d)
		c, d = o.up[1].upsample(b)
		out[4], out[5] = o.up[2].upsample(c)
		out[6], out[7] = o.up[2].upsample(d)
	}
}

// Down turns factor samples back into one.
func (o *Oversampler) Down(in *[8]float64) float64 {
	if o.pad > 0 {
		for i := 0; i < o.factor; i++ {
			v := o.padBuf[o.padPos]
			o.padBuf[o.padPos] = in[i]
			if o.padPos++; o.padPos >= o.pad {
				o.padPos = 0
			}
			in[i] = v
		}
	}
	switch o.n {
	case 1:
		return o.dn[0].downsample(in[0], in[1])
	case 2:
		return o.dn[0].downsample(o.dn[1].downsample(in[0], in[1]), o.dn[1].downsample(in[2], in[3]))
	case 3:
		a := o.dn[1].downsample(o.dn[2].downsample(in[0], in[1]), o.dn[2].downsample(in[2], in[3]))
		b := o.dn[1].downsample(o.dn[2].downsample(in[4], in[5]), o.dn[2].downsample(in[6], in[7]))
		return o.dn[0].downsample(a, b)
	}
	return in[0]
}

// tpPhases is a 4x interpolator for true-peak reading, 24 taps a phase.
const (
	tpTaps  = 24
	tpDelay = tpTaps / 2 // samples between input and reading
)

var tpKern = func() (h [4][tpTaps]float64) {
	i0 := func(x float64) float64 {
		s, t := 1.0, 1.0
		for i := 1; i < 40; i++ {
			t *= (x / 2 / float64(i)) * (x / 2 / float64(i))
			s += t
		}
		return s
	}
	for p := 1; p < 4; p++ {
		var sum float64
		for k := range h[p] {
			x := float64(k-tpTaps/2) + float64(p)/4 // distance from the wanted point
			r := x / (tpTaps / 2)
			if r*r >= 1 {
				continue
			}
			h[p][k] = math.Sin(math.Pi*x) / (math.Pi * x) * i0(5*math.Sqrt(1-r*r)) / i0(5)
			sum += h[p][k]
		}
		for k := range h[p] {
			h[p][k] /= sum
		}
	}
	return
}()

// TruePeak reads inter-sample peaks of one channel at four times the rate.
type TruePeak struct {
	hist [2 * tpTaps]float64
	pos  int
}

// Next takes a sample and returns the largest magnitude around the sample
// tpDelay-1 to tpDelay samples back.
func (t *TruePeak) Next(x float64) float64 {
	if t.pos--; t.pos < 0 {
		t.pos = tpTaps - 1
	}
	t.hist[t.pos], t.hist[t.pos+tpTaps] = x, x
	w := (*[tpTaps]float64)(t.hist[t.pos : t.pos+tpTaps])
	h1, h2, h3 := &tpKern[1], &tpKern[2], &tpKern[3]
	var a, b, c, d, e, f float64
	for k := 0; k < tpTaps-1; k += 2 {
		v, u := w[k], w[k+1]
		a += v * h1[k]
		b += v * h2[k]
		c += v * h3[k]
		d += u * h1[k+1]
		e += u * h2[k+1]
		f += u * h3[k+1]
	}
	return max(math.Abs(w[tpTaps/2]), math.Abs(a+d), math.Abs(b+e), math.Abs(c+f))
}
