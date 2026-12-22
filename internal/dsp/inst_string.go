package dsp

import "math"

// ksString is an extended Karplus-Strong string: a delay loop with a loss
// filter, fractional tuning and a plucked noise burst.
type ksString struct {
	line []float32
	pos  int
	z    float64
	dc   float64
	dcIn float64

	burst []float32
}

const ksLen = 8192

func (s *ksString) ready() bool { return len(s.line) == ksLen }

func (s *ksString) alloc() {
	if s.line == nil {
		s.line, s.burst = make([]float32, ksLen), make([]float32, ksLen)
	}
}

// pluck loads the string with a noise burst of rms level*0.35. bright 0-1
// filters the burst, pos is the pluck point as a share of the length, keep is
// how much of the old vibration stays.
func (s *ksString) pluck(period, bright, pos, level float64, r *Rand, keep float64) {
	const mask = ksLen - 1
	n := min(int(period)+1, ksLen-8)
	if keep == 0 {
		clear(s.line)
		s.z, s.dc, s.dcIn = 0, 0, 0
	}
	lp, a := 0.0, 0.03+0.97*bright*bright
	b := s.burst[:n]
	for i := range b {
		lp += a * (r.Bipolar() - lp)
		b[i] = float32(lp)
	}
	comb := max(1, int(pos*float64(n)))
	var sum, mean float64
	for i := n - 1; i >= 0; i-- {
		if i >= comb {
			b[i] -= b[i-comb]
		}
		mean += float64(b[i])
		sum += float64(b[i]) * float64(b[i])
	}
	mean /= float64(n)
	g := level * 0.35 / math.Sqrt(math.Max(1e-9, sum/float64(n)-mean*mean))
	for i, x := range b {
		j := (s.pos - n + i) & mask
		s.line[j] = float32(float64(s.line[j])*keep + (float64(x)-mean)*g)
	}
}

// next runs one sample. period in samples, loss is the loop gain, damp 0-1 the
// high-frequency loss, in is extra excitation.
func (s *ksString) next(period, loss, damp, in float64) float64 {
	const mask = ksLen - 1
	d := period - 0.5*damp - 1
	if d < 2 {
		d = 2
	}
	if d > ksLen-8 {
		d = ksLen - 8
	}
	i := int(d)
	t := d - float64(i)
	p := s.pos
	y0, y1, y2, y3 := float64(s.line[(p-i)&mask]), float64(s.line[(p-i-1)&mask]), float64(s.line[(p-i-2)&mask]), float64(s.line[(p-i-3)&mask])
	// third-order Lagrange between y1 and y2
	c1 := y2 - y0/3 - y1/2 - y3/6
	c2 := (y0+y2)/2 - y1
	c3 := (y3-y0)/6 + (y1-y2)/2
	x := y1 + t*(c1+t*(c2+t*c3))
	h := 0.5 * damp
	y := (1-h)*x + h*s.z
	s.z = x
	y = y*loss + in
	s.line[p] = float32(y) + 1e-20
	s.pos = (p + 1) & mask
	// remove any DC the burst left in the loop
	out := y - s.dcIn + 0.9995*s.dc
	s.dcIn, s.dc = y, out
	return out
}
