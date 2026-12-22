package codec

import (
	"fmt"
	"math"
	"math/cmplx"
)

// Dithers lists the dither choices, plainest first.
var Dithers = []string{"none", "tpdf", "highpass", "shaped", "shaped-strong"}

// Quantizer turns float samples into integers with dither and noise shaping.
type Quantizer struct {
	bits    int
	kind    string
	full    float64
	coef    []float64
	ch      []quantCh
	clipped int
}

type quantCh struct {
	rng  uint64
	last float64
	err  [16]float64
	pos  int
}

// NewQuantizer prepares a converter. The same seed gives the same output.
func NewQuantizer(bits int, kind string, rate, channels int, seed uint64) (*Quantizer, error) {
	q := &Quantizer{bits: bits, kind: kind, full: float64(int64(1) << (bits - 1)), ch: make([]quantCh, channels)}
	switch kind {
	case "", "none":
		q.kind = "none"
	case "tpdf", "highpass":
	case "shaped":
		q.coef = shapeFilter(rate, 20, .75, 10)
	case "shaped-strong":
		q.coef = shapeFilter(rate, 28, 1, 12)
	default:
		return nil, fmt.Errorf("unknown dither %q", kind)
	}
	for c := range q.ch {
		q.ch[c].rng = (seed+uint64(c)+1)*0x9e3779b97f4a7c15 | 1
	}
	return q, nil
}

// hearing is the threshold of hearing in dB SPL (Terhardt's formula).
func hearing(hz float64) float64 {
	f := math.Max(hz, 20) / 1000
	return 3.64*math.Pow(f, -.8) - 6.5*math.Exp(-.6*(f-3.3)*(f-3.3)) + 1e-3*f*f*f*f
}

// shapeFilter designs an error-feedback filter whose noise follows the
// threshold of hearing, limited to span dB above its lowest point and scaled
// by amount. The whitening predictor of a process with the inverse spectrum
// is monic and minimum phase, which is what error feedback needs.
func shapeFilter(rate int, span, amount float64, order int) []float64 {
	const n = 1024
	low := math.Inf(1)
	for i := 0; i <= n; i++ {
		low = math.Min(low, hearing(float64(i)*float64(rate)/2/n))
	}
	r := make([]float64, order+1)
	for i := 0; i <= n; i++ {
		db := math.Min(span, hearing(float64(i)*float64(rate)/2/n)-low) * amount
		p := math.Pow(10, -db/10)
		if i == 0 || i == n {
			p /= 2
		}
		for k := range r {
			r[k] += p * math.Cos(math.Pi*float64(i)*float64(k)/n)
		}
	}
	r[0] *= 1 + 1e-9
	a := make([]float64, order+1)
	a[0] = 1
	e := r[0]
	for i := 1; i <= order; i++ {
		acc := r[i]
		for j := 1; j < i; j++ {
			acc += a[j] * r[i-j]
		}
		k := -acc / e
		b := append([]float64{}, a...)
		for j := 1; j < i; j++ {
			a[j] = b[j] + k*b[i-j]
		}
		a[i] = k
		e *= 1 - k*k
	}
	return a[1:]
}

// ShapeGain returns the noise gain in dB of a dither at one frequency.
func (q *Quantizer) ShapeGain(hz float64, rate int) float64 {
	h := complex(1, 0)
	for k, a := range q.coef {
		h += complex(a, 0) * cmplx.Exp(complex(0, -2*math.Pi*hz/float64(rate)*float64(k+1)))
	}
	return 20 * math.Log10(cmplx.Abs(h))
}

func (c *quantCh) rnd() float64 {
	c.rng ^= c.rng << 13
	c.rng ^= c.rng >> 7
	c.rng ^= c.rng << 17
	return float64(c.rng>>11) / (1 << 53)
}

// Quantize converts one channel's block.
func (q *Quantizer) Quantize(channel int, in []float32, out []int32) {
	c := &q.ch[channel]
	lo, hi := -q.full, q.full-1
	for i, s := range in {
		x := float64(s) * q.full
		if x != x {
			x = 0
		}
		over := x > q.full || x < lo
		var y float64
		switch q.kind {
		case "none":
			y = math.RoundToEven(x)
		case "tpdf":
			y = math.Floor(x + c.rnd() + c.rnd() - .5)
		case "highpass":
			r := c.rnd()
			y = math.Floor(x + r - c.last + .5)
			c.last = r
		default:
			for k, a := range q.coef {
				x += a * c.err[(c.pos-1-k)&15]
			}
			y = math.Floor(x + c.rnd() + c.rnd() - .5)
			c.err[c.pos&15] = math.Max(-2, math.Min(2, y-x))
			c.pos = (c.pos + 1) & 15
		}
		if over {
			q.clipped++
		}
		out[i] = int32(math.Max(lo, math.Min(hi, y)))
	}
}

// Clipped counts samples above full scale so far.
func (q *Quantizer) Clipped() int { return q.clipped }
