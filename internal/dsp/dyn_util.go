package dsp

import (
	"math"
	"math/cmplx"

	"github.com/apv022/noisemachine/internal/catalog"
)

// pset holds the parameters of a catalog effect. load reports whether anything
// changed, so automated effects only recompute when they must.
type pset struct {
	kind *catalog.Kind
	vals []float64
	cur  Params
	ok   bool
}

func newPset(typ string) pset {
	k, ok := catalog.Effect(typ)
	if !ok {
		panic("dsp: no catalog entry for " + typ)
	}
	return pset{kind: k, vals: make([]float64, len(k.Params))}
}

func (s *pset) load(p Params) bool {
	ch := !s.ok
	for i := range s.kind.Params {
		q := &s.kind.Params[i]
		v, ok := p[q.Name]
		if !ok || v != v {
			v = q.Default
		}
		if v = clamp(v, q.Min, q.Max); v != s.vals[i] {
			s.vals[i], ch = v, true
		}
	}
	s.cur, s.ok = p, true
	return ch
}

// f reads a value; call it only from SetParams, after load.
func (s *pset) f(name string) float64 {
	q, ok := s.kind.Param(name)
	if !ok {
		panic("dsp: " + s.kind.Type + " has no parameter " + name)
	}
	v, ok := s.cur[name]
	if !ok || v != v {
		v = q.Default
	}
	return clamp(v, q.Min, q.Max)
}

func (s *pset) on(name string) bool { return s.f(name) >= 0.5 }
func (s *pset) i(name string) int   { return int(s.f(name)) }

const lnDB = 8.685889638065037 // 20/ln(10)

// gainOf and powDB run once or more per sample, so they use short series that
// are exact to better than a millionth of a dB.
func gainOf(db float64) float64 {
	x := db * (math.Log2E / lnDB)
	if x < -1000 || x > 1000 {
		return math.Exp2(clamp(x, -1000, 1000))
	}
	n := math.Floor(x + 0.5)
	y := (x - n) * math.Ln2
	p := 1 + y*(1+y*(1.0/2+y*(1.0/6+y*(1.0/24+y*(1.0/120+y*(1.0/720+y/5040))))))
	return p * math.Float64frombits(uint64(1023+int64(n))<<52)
}

// powDB is 10 log10(p), floored at -360.
func powDB(p float64) float64 {
	if !(p > 1e-36) {
		return -360
	}
	b := math.Float64bits(p)
	e := float64(int64(b>>52) - 1023)
	m := math.Float64frombits(b&(1<<52-1) | 1023<<52)
	t := (m - math.Sqrt2) / (m + math.Sqrt2)
	u := t * t
	l := e + 0.5 + 2*math.Log2E*t*(1+u*(1.0/3+u*(1.0/5+u*(1.0/7+u/9))))
	return l * 3.010299956639812
}

func dbOf(x float64) float64 { return max(-180, powDB(x*x)) }

// tanhF is a rational tanh, within 0.002 everywhere and never above 1.
func tanhF(x float64) float64 {
	u := x * x
	if u > 13.29 {
		return math.Copysign(1, x)
	}
	return x * (945 + u*(105+u)) / (945 + u*(420+15*u))
}

// timeCoef is the one-pole coefficient that covers 63% of a step in sec.
func timeCoef(sec, fs float64) float64 {
	if sec <= 0 {
		return 0
	}
	return math.Exp(-1 / (sec * fs))
}

// smooth is a one-pole parameter ramp that lands exactly on its target.
type smooth struct {
	v, to, c float64
	ready    bool
}

func (s *smooth) set(to, sec, fs float64) {
	s.to, s.c = to, timeCoef(sec, fs)
	if !s.ready {
		s.v, s.ready = to, true
	}
}

func (s *smooth) next() float64 {
	if s.v == s.to {
		return s.v
	}
	s.v = s.to + (s.v-s.to)*s.c
	if math.Abs(s.v-s.to) < 1e-6 {
		s.v = s.to
	}
	return s.v
}

func (s *smooth) done() bool { return s.v == s.to }

// flush clears filter states too small to hear, which would run as denormals.
func (q *Biquad) flush() {
	if math.Abs(q.z1) < 1e-20 && math.Abs(q.z2) < 1e-20 {
		q.z1, q.z2 = 0, 0
	}
}

func (q *Biquad) copyCoef(o *Biquad) { q.b0, q.b1, q.b2, q.a1, q.a2 = o.b0, o.b1, o.b2, o.a1, o.a2 }

func (q *Biquad) block(x []float64) {
	b0, b1, b2, a1, a2, z1, z2 := q.b0, q.b1, q.b2, q.a1, q.a2, q.z1, q.z2
	for i, v := range x {
		y := b0*v + z1
		z1 = b1*v - a1*y + z2
		z2 = b2*v - a2*y
		x[i] = y
	}
	q.z1, q.z2 = z1, z2
	q.flush()
}

// response is the complex gain at w = 2 pi f / fs.
func (q *Biquad) response(w float64) complex128 {
	z := cmplx.Exp(complex(0, -w))
	n := complex(q.b0, 0) + complex(q.b1, 0)*z + complex(q.b2, 0)*z*z
	d := 1 + complex(q.a1, 0)*z + complex(q.a2, 0)*z*z
	return n / d
}

// biIdent makes the filter pass audio unchanged.
func (q *Biquad) ident() { q.b0, q.b1, q.b2, q.a1, q.a2 = 1, 0, 0, 0, 0 }

// analog2 is a second-order prototype, s normalised to the filter frequency:
// (n2 s^2 + n1 s + n0) / (d2 s^2 + d1 s + d0). n2 = d2 = 0 makes it first order.
type analog2 struct{ n2, n1, n0, d2, d1, d0 float64 }

func (a analog2) mag2(x float64) float64 { // x = f/f0
	x2 := x * x
	nr, ni := a.n0-a.n2*x2, a.n1*x
	dr, di := a.d0-a.d2*x2, a.d1*x
	return (nr*nr + ni*ni) / (dr*dr + di*di)
}

// matched designs a digital filter whose magnitude follows the analogue
// prototype up to Nyquist instead of being squeezed by the bilinear transform.
// Poles come from impulse invariance and the numerator is solved so the
// response is exact at DC, at a middle frequency and at Nyquist (M. Vicanek,
// "Matched Second Order Digital Filters", 2016).
func (q *Biquad) matched(a analog2, f0, fs float64) {
	f0 = clamp(f0, 5, fs*0.495)
	w0 := 2 * math.Pi * f0 / fs
	gd, gn := a.mag2(0), a.mag2(math.Pi/w0)
	if a.n2 == 0 && a.d2 == 0 {
		q.b2, q.a2 = 0, 0
		// middle point: f0, or lower when f0 sits at the top
		wm := math.Min(w0, 0.7*math.Pi)
		gm := a.mag2(wm / w0)
		p1 := math.Sin(wm/2) * math.Sin(wm/2)
		num, den := p1*(gm-gn), (1-p1)*(gd-gm)
		if math.Abs(gd-gn) < 1e-12 || num/den <= 0 {
			q.ident()
			q.b0 = math.Sqrt(gd)
			return
		}
		r := math.Sqrt(num / den)
		q.a1 = (r - 1) / (r + 1)
		A, B := (1+q.a1)*math.Sqrt(gd), (1-q.a1)*math.Sqrt(gn)
		q.b0, q.b1 = (A+B)/2, (A-B)/2
		return
	}
	if a.mag2(1) < 0.999 && gd > 0 && gn > 0 && a.n2 > 0 && a.n1 > 0 && a.n0 > 0 {
		// a cut is the mirror of a boost, whose poles are easier to place
		q.matched(analog2{a.d2, a.d1, a.d0, a.n2, a.n1, a.n0}, f0, fs)
		if q.b0 > 1e-9 {
			b0 := q.b0
			q.b0, q.b1, q.b2, q.a1, q.a2 = 1/b0, q.a1/b0, q.a2/b0, q.b1/b0, q.b2/b0
			return
		}
	}
	wp := w0 * math.Sqrt(a.d0/a.d2)
	z := a.d1 / (2 * math.Sqrt(a.d0*a.d2))
	if z < 1 { // the ringing frequency has to stay below Nyquist
		wp = math.Min(wp, 3.05/math.Sqrt(1-z*z))
	}
	e := math.Exp(-z * wp)
	if z < 1 {
		q.a1 = -2 * e * math.Cos(math.Sqrt(1-z*z)*wp)
	} else {
		q.a1 = -2 * e * math.Cosh(math.Sqrt(z*z-1)*wp)
	}
	q.a2 = e * e
	A0, A1, A2 := (1+q.a1+q.a2)*(1+q.a1+q.a2), (1-q.a1+q.a2)*(1-q.a1+q.a2), -4*q.a2
	wm := math.Min(w0, 0.8*math.Pi)
	if a.n1 == 0 && a.n0 == 0 { // high-pass: keep the double zero at DC
		p1 := math.Sin(wm/2) * math.Sin(wm/2)
		p0 := 1 - p1
		g := math.Sqrt(a.mag2(wm/w0)*(A0*p0+A1*p1+A2*4*p0*p1)) / (4 * p1)
		q.b0, q.b1, q.b2 = g, -2*g, g
		return
	}
	p1 := math.Sin(wm/2) * math.Sin(wm/2)
	p0 := 1 - p1
	p2 := 4 * p0 * p1
	B0, B1 := A0*gd, A1*gn
	B2 := (a.mag2(wm/w0)*(A0*p0+A1*p1+A2*p2) - B0*p0 - B1*p1) / p2
	s0, s1 := math.Sqrt(math.Max(0, B0)), math.Sqrt(math.Max(0, B1))
	W := (s0 + s1) / 2
	q.b0 = (W + math.Sqrt(math.Max(0, W*W+B2))) / 2
	q.b1 = (s0 - s1) / 2
	if q.b0 > 1e-15 {
		q.b2 = -B2 / (4 * q.b0)
	} else {
		q.b2 = 0
	}
}

func protoBell(db, Q float64) analog2 {
	A := math.Pow(10, db/40)
	return analog2{1, A / Q, 1, 1, 1 / (A * Q), 1}
}

func protoLowShelf(db, Q float64) analog2 {
	A := math.Pow(10, db/40)
	r := math.Sqrt(A) / Q
	return analog2{A, A * r, A * A, A, r, 1}
}

func protoHighShelf(db, Q float64) analog2 {
	A := math.Pow(10, db/40)
	r := math.Sqrt(A) / Q
	return analog2{A * A, A * r, A, 1, r, A}
}

func protoTilt(db float64) analog2 {
	g := math.Pow(10, db/20)
	return analog2{0, g, 1, 0, 1, g}
}

func protoShelf1(db float64, high bool) analog2 { // first-order shelf, half gain at f0
	g := math.Pow(10, db/40)
	if high {
		return analog2{0, g, 1, 0, 1 / g, 1}
	}
	return analog2{0, 1, g, 0, 1, 1 / g}
}

func protoLP(Q float64) analog2    { return analog2{0, 0, 1, 1, 1 / Q, 1} }
func protoHP(Q float64) analog2    { return analog2{1, 0, 0, 1, 1 / Q, 1} }
func protoBP(Q float64) analog2    { return analog2{0, 1 / Q, 0, 1, 1 / Q, 1} }
func protoNotch(Q float64) analog2 { return analog2{1, 0, 1, 1, 1 / Q, 1} }

// butterQ is the Q of section k in a Butterworth filter of even order n.
func butterQ(k, n int) float64 {
	return 1 / (2 * math.Sin(math.Pi*float64(2*k+1)/float64(2*n)))
}

// lr4 splits a signal at one frequency with 24 dB/oct Linkwitz-Riley filters;
// low and high sum to an all-pass.
type lr4 struct{ lp, hp [2]Biquad }

func (x *lr4) set(f, fs float64) {
	for i := range x.lp {
		x.lp[i].SetRBJ("lp", f, math.Sqrt2/2, 0, fs)
		x.hp[i].SetRBJ("hp", f, math.Sqrt2/2, 0, fs)
	}
}

func (x *lr4) split(v float64) (lo, hi float64) {
	return x.lp[1].Process(x.lp[0].Process(v)), x.hp[1].Process(x.hp[0].Process(v))
}

func (x *lr4) flush() {
	for i := range x.lp {
		x.lp[i].flush()
		x.hp[i].flush()
	}
}

// setAllpass matches the phase of an lr4 sum at the same frequency.
func (q *Biquad) setAllpass(f, fs float64) {
	f = clamp(f, 5, fs*0.49)
	w := 2 * math.Pi * f / fs
	al := math.Sin(w) / math.Sqrt2
	a0 := 1 + al
	q.b0, q.b1, q.b2 = (1-al)/a0, -2*math.Cos(w)/a0, 1
	q.a1, q.a2 = q.b1, q.b0
}

// ring is a fixed delay in samples.
type ring struct {
	b   []float64
	pos int
}

func newRing(max int) *ring { return &ring{b: make([]float64, max+1)} }

// push stores x and returns the value from n samples ago.
func (r *ring) push(x float64, n int) float64 {
	r.b[r.pos] = x
	i := r.pos - n
	if i < 0 {
		i += len(r.b)
	}
	if r.pos++; r.pos == len(r.b) {
		r.pos = 0
	}
	return r.b[i]
}

// grMeter keeps the current and deepest gain reduction in dB.
type grMeter struct{ gr, max float64 }

func (g *grMeter) note(gr float64) {
	g.gr = gr
	if gr > g.max {
		g.max = gr
	}
}

func (g *grMeter) Report() map[string]float64 {
	return map[string]float64{"gr": g.gr, "maxGr": g.max}
}

// dcBlock is a 5 Hz high-pass.
type dcBlock struct{ x, y, c float64 }

func (d *dcBlock) next(v float64) float64 {
	d.y = v - d.x + d.c*d.y
	d.x = v
	if math.Abs(d.y) < 1e-20 {
		d.y = 0
	}
	return d.y
}

// rot is a cheap sine: a vector turned by a fixed angle every sample.
type rot struct{ s, c, ds, dc float64 }

func newRot(hz, fs float64) rot {
	a := 2 * math.Pi * hz / fs
	return rot{0, 1, math.Sin(a), math.Cos(a)}
}

func (r *rot) next() float64 {
	r.s, r.c = r.s*r.dc+r.c*r.ds, r.c*r.dc-r.s*r.ds
	return r.s
}

// fix undoes rounding drift; call it once per block.
func (r *rot) fix() {
	g := 1.5 - 0.5*(r.s*r.s+r.c*r.c)
	r.s, r.c = r.s*g, r.c*g
}
