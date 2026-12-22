package dsp

import "math"

// Synth filter types, matching catalog.SynthFilters.
const (
	fltOff = iota
	fltLow12
	fltLow24
	fltHigh12
	fltHigh24
	fltBand12
	fltBand24
	fltNotch
	fltLadder24
	fltLadder12
	fltLadderBand
	fltLadderHigh
	fltDiode
	fltK35Low
	fltK35High
	fltCombPlus
	fltCombMinus
	fltVowel
	fltPhaser
)

const fltLine = 8192

// fltSet is the control-rate state of one filter: coefficients glide linearly
// from the previous interval so fast modulation stays smooth.
type fltSet struct {
	typ     int
	g, dg   float64
	k, dk   float64
	drive   float64
	morph   float64
	vow     [4]SVFCoef
	vowGain [4]float64
	dly     float64
	dDly    float64
	fs      float64
	started bool
}

// fltState is one channel.
type fltState struct {
	s    [12]float64
	line []float32 // comb only
	pos  int
}

func (f *fltState) reset() {
	f.s = [12]float64{}
	clear(f.line)
	f.pos = 0
}

func fastTan(x float64) float64 { // x in 0..1.55
	return math.Tan(x)
}

// vowel formants (Hz) for a, e, i, o, u.
var vowelF = [5][4]float64{{730, 1090, 2440, 3400}, {460, 1880, 2500, 3500}, {280, 2250, 2950, 3700}, {480, 850, 2450, 3250}, {320, 700, 2250, 3200}}
var vowelG = [5][4]float64{{1, 0.7, 0.35, 0.15}, {1, 0.55, 0.4, 0.2}, {1, 0.35, 0.3, 0.2}, {1, 0.6, 0.15, 0.08}, {1, 0.4, 0.1, 0.05}}

// set prepares the next n frames. cutoff in Hz, res 0-1.
func (c *fltSet) set(typ int, cutoff, res, drive, fs float64, n int) {
	if typ != c.typ {
		c.typ, c.started = typ, false
	}
	c.fs = fs
	cutoff = clamp(cutoff, 16, math.Min(20000, fs*0.45))
	res = clamp(res, 0, 1)
	c.drive = drive
	var g, k float64
	switch typ {
	case fltOff:
		return
	case fltCombPlus, fltCombMinus:
		g = clamp(fs/cutoff, 2, fltLine-4)
		k = res * 0.995
	case fltVowel:
		m := clamp(math.Log2(cutoff/100)/7, 0, 1) * 4 // 100 Hz .. 12.8 kHz sweeps a e i o u
		i := min(int(m), 3)
		t := m - float64(i)
		bw := lerp(0.35, 0.04, res)
		for j := range c.vow {
			f := vowelF[i][j] * math.Pow(vowelF[i+1][j]/vowelF[i][j], t)
			w := math.Tan(math.Pi * f / fs)
			q := bw * (1 + 0.3*float64(j))
			a1 := 1 / (1 + w*(w+q))
			c.vow[j] = SVFCoef{a1: a1, a2: w * a1, a3: w * w * a1, k: q}
			c.vowGain[j] = lerp(vowelG[i][j], vowelG[i+1][j], t) * q * (1.6 + 1.2*res)
		}
		return
	default:
		g = fastTan(math.Pi * cutoff / fs)
		switch typ {
		case fltLow12, fltHigh12, fltBand12, fltNotch:
			k = 1.4142 * math.Pow(0.0125, res)
		case fltLow24, fltHigh24, fltBand24:
			k = 0.7654 * math.Pow(0.02, res)
		case fltLadder24, fltLadder12, fltLadderBand, fltLadderHigh:
			k = 4.15 * res
		case fltDiode:
			g *= 0.747 // the ladder resonates above its stage frequency
			k = 17.5 * res
		case fltK35Low, fltK35High:
			k = 0.05 + 1.97*res
		case fltPhaser:
			k = 0.92 * res
		}
	}
	if !c.started {
		c.g, c.k, c.started = g, k, true
	}
	c.dg, c.dk = (g-c.g)/float64(n), (k-c.k)/float64(n)
}

// advance moves the coefficients past a block of n frames.
func (c *fltSet) advance(n int) {
	c.g += c.dg * float64(n)
	c.k += c.dk * float64(n)
}

func satur(x float64) float64 {
	if x > 3 {
		return 1
	}
	if x < -3 {
		return -1
	}
	x2 := x * x
	return x * (27 + x2) / (27 + 9*x2)
}

// run filters x in place.
func (f *fltState) run(c *fltSet, x []float64) {
	const dc = 1e-18
	g, k := c.g, c.k
	s := &f.s
	if c.typ != fltOff && c.drive > 0 {
		d := 1 + c.drive*7
		o := 1 / math.Pow(d, 0.6)
		for i := range x {
			x[i] = satur(x[i]*d) * o
		}
	}
	switch c.typ {
	case fltLow12, fltHigh12, fltBand12, fltNotch:
		for i := range x {
			g += c.dg
			k += c.dk
			a1 := 1 / (1 + g*(g+k))
			v3 := x[i] + dc - s[1]
			v1 := a1 * (s[0] + g*v3)
			v2 := s[1] + g*v1
			s[0] = 2*v1 - s[0]
			s[1] = 2*v2 - s[1]
			switch c.typ {
			case fltLow12:
				x[i] = v2
			case fltHigh12:
				x[i] -= k*v1 + v2
			case fltBand12:
				x[i] = v1 * math.Min(1, k+0.35)
			default:
				x[i] -= k * v1
			}
		}
	case fltLow24, fltHigh24, fltBand24:
		const k1 = 1.8478
		for i := range x {
			g += c.dg
			k += c.dk
			a1 := 1 / (1 + g*(g+k1))
			in := x[i] + dc
			v3 := in - s[1]
			v1 := a1 * (s[0] + g*v3)
			v2 := s[1] + g*v1
			s[0] = 2*v1 - s[0]
			s[1] = 2*v2 - s[1]
			y := v2
			if c.typ == fltHigh24 {
				y = in - k1*v1 - v2
			} else if c.typ == fltBand24 {
				y = v1 * k1
			}
			a1 = 1 / (1 + g*(g+k))
			v3 = y - s[3]
			v1 = a1 * (s[2] + g*v3)
			v2 = s[3] + g*v1
			s[2] = 2*v1 - s[2]
			s[3] = 2*v2 - s[3]
			switch c.typ {
			case fltLow24:
				x[i] = v2
			case fltHigh24:
				x[i] = y - k*v1 - v2
			default:
				x[i] = v1 * math.Min(1, k+0.35)
			}
		}
	case fltLadder24, fltLadder12, fltLadderBand, fltLadderHigh:
		for i := range x {
			g += c.dg
			k += c.dk
			h := 1 / (1 + g)
			G := g * h
			// feedback solved without a unit delay
			sg := h * (s[3] + G*(s[2]+G*(s[1]+G*s[0])))
			G2 := G * G
			u := (x[i]*(1+0.6*k) + dc - k*sg) / (1 + k*G2*G2)
			u = 1.5 * satur(u/1.5)
			v := (u - s[0]) * G
			y1 := v + s[0]
			s[0] = y1 + v
			v = (y1 - s[1]) * G
			y2 := v + s[1]
			s[1] = y2 + v
			v = (y2 - s[2]) * G
			y3 := v + s[2]
			s[2] = y3 + v
			v = (y3 - s[3]) * G
			y4 := v + s[3]
			s[3] = y4 + v
			switch c.typ {
			case fltLadder24:
				x[i] = y4
			case fltLadder12:
				x[i] = y2
			case fltLadderBand:
				x[i] = 3 * (y2 - 2*y3 + y4)
			default:
				x[i] = u - 4*y1 + 6*y2 - 4*y3 + y4
			}
		}
	case fltDiode:
		for i := range x {
			g += c.dg
			k += c.dk
			// tridiagonal ladder, solved from the last stage back
			g2 := 2 * g
			d4 := 1 / (1 + g2)
			a4, b4 := g2*d4, s[3]*d4
			d3 := 1 / (1 + g2 - g*a4)
			a3, b3 := g*d3, (s[2]+g*b4)*d3
			d2 := 1 / (1 + g2 - g*a3)
			a2, b2 := g*d2, (s[1]+g*b3)*d2
			d1 := 1 / (1 + g2 - g*a2)
			a1, b1 := g*d1, (s[0]+g*b2)*d1
			A := a4 * a3 * a2 * a1
			B := a4*(a3*(a2*b1+b2)+b3) + b4
			u := (x[i]*(1+0.25*k) + dc - k*B) / (1 + k*A)
			u = 1.2 * satur(u/1.2)
			y1 := a1*u + b1
			y2 := a2*y1 + b2
			y3 := a3*y2 + b3
			y4 := a4*y3 + b4
			s[0] = 2*y1 - s[0]
			s[1] = 2*y2 - s[1]
			s[2] = 2*y3 - s[2]
			s[3] = 2*y4 - s[3]
			x[i] = y4
		}
	case fltK35Low:
		for i := range x {
			g += c.dg
			k += c.dk
			h := 1 / (1 + g)
			G := g * h
			v := (x[i] + dc - s[0]) * G
			y1 := v + s[0]
			s[0] = y1 + v
			fb := (s[1]*(k-k*G) - s[2]) * h
			u := satur((y1 + fb) / (1 - k*G + k*G*G))
			v = (u - s[1]) * G
			y := v + s[1]
			s[1] = y + v
			ky := k * y
			v = (ky - s[2]) * G
			s[2] += 2 * v
			x[i] = y * (1 + k) * 0.75
		}
	case fltK35High:
		for i := range x {
			g += c.dg
			k += c.dk
			h := 1 / (1 + g)
			G := g * h
			in := x[i] + dc
			v := (in - s[0]) * G
			lp := v + s[0]
			s[0] = lp + v
			y1 := in - lp
			fb := (s[2] - G*s[1]) * h
			u := (y1 + fb) / (1 - k*G + k*G*G)
			y := satur(k * u)
			v = (y - s[1]) * G
			hp := y - (v + s[1])
			s[1] += 2 * v
			v = (hp - s[2]) * G
			s[2] += 2 * v
			x[i] = y / k * math.Min(1, 0.5+k*0.5)
		}
	case fltCombPlus, fltCombMinus:
		if len(f.line) == 0 {
			return
		}
		sign := 1.0
		if c.typ == fltCombMinus {
			sign = -1
		}
		p := f.pos
		for i := range x {
			g += c.dg
			k += c.dk
			d := g
			j := int(d)
			t := d - float64(j)
			at := func(n int) float64 { return float64(f.line[(p-n)&(fltLine-1)]) }
			y0, y1, y2, y3 := at(j-1), at(j), at(j+1), at(j+2)
			if j < 2 {
				y0 = y1
			}
			c1, c2, c3 := 0.5*(y2-y0), y0-2.5*y1+2*y2-0.5*y3, 0.5*(y3-y0)+1.5*(y1-y2)
			y := y1 + t*(c1+t*(c2+t*c3))
			s[0] += (y - s[0]) * 0.75 // a little loss at the top per round trip
			w := x[i] + dc + sign*k*s[0]
			w = 2 * satur(w/2)
			f.line[p] = float32(w)
			p = (p + 1) & (fltLine - 1)
			x[i] = (w + sign*y*(1-k*0.5)) * 0.6
		}
		f.pos = p
	case fltVowel:
		for i := range x {
			in := x[i] + dc
			y := 0.0
			for j := range c.vow {
				a := &c.vow[j]
				v3 := in - s[2*j+1]
				v1 := a.a1*s[2*j] + a.a2*v3
				v2 := s[2*j+1] + a.a2*s[2*j] + a.a3*v3
				s[2*j] = 2*v1 - s[2*j]
				s[2*j+1] = 2*v2 - s[2*j+1]
				y += v1 * c.vowGain[j]
			}
			x[i] = y
		}
	case fltPhaser:
		for i := range x {
			g += c.dg
			k += c.dk
			a := (g - 1) / (g + 1)
			y := x[i] + dc - k*s[8]
			for j := 0; j < 6; j++ {
				z := a*y + s[j]
				s[j] = y - a*z
				y = z
			}
			s[8] = satur(y)
			x[i] = 0.7 * (x[i] + y)
		}
	}
}
