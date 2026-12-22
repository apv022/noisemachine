package dsp

import "math"

func init() {
	RegisterEffect("truepeak", func(fs float64, _ uint64) Effect { return newTPLimiter(fs) })
	RegisterEffect("maximizer", func(fs float64, _ uint64) Effect { return newMaximizer(fs) })
	RegisterEffect("clipper", func(fs float64, _ uint64) Effect { return newClipper(fs) })
}

// slideMin is the minimum of the last n values, using fixed storage.
type slideMin struct {
	val        []float64
	idx        []int
	head, size int
	t          int
}

func newSlideMin(max int) slideMin {
	return slideMin{val: make([]float64, max+2), idx: make([]int, max+2)}
}

func (s *slideMin) next(v float64, n int) float64 {
	c := len(s.val)
	for s.size > 0 {
		k := (s.head + s.size - 1) % c
		if s.val[k] < v {
			break
		}
		s.size--
	}
	k := (s.head + s.size) % c
	s.val[k], s.idx[k] = v, s.t
	s.size++
	for s.idx[s.head] <= s.t-n {
		s.head = (s.head + 1) % c
		s.size--
	}
	s.t++
	return s.val[s.head]
}

// box is a running mean of n values.
type box struct {
	b   []float64
	pos int
	sum float64
}

func (b *box) reset(n int, v float64) {
	b.b, b.pos, b.sum = b.b[:n], 0, v*float64(n)
	for i := range b.b {
		b.b[i] = v
	}
}

func (b *box) next(v float64) float64 {
	b.sum += v - b.b[b.pos]
	b.b[b.pos] = v
	if b.pos++; b.pos == len(b.b) {
		b.pos = 0
	}
	return b.sum / float64(len(b.b))
}

// peakLane computes the gain of one channel of the limiter: hold the lowest
// gain needed inside the look-ahead, release it, and average it into a ramp
// that arrives exactly when the peak does.
type peakLane struct {
	tp   TruePeak
	hold slideMin
	a, b box
	db   float64 // reduction in dB
	slow float64
	dly  *ring
}

// tpCore is the limiter shared by the true-peak limiter and the maximiser.
type tpCore struct {
	fs           float64
	ln           [2]peakLane
	ceil         float64
	look, n1, n2 int
	rel          float64
	auto         bool
	slowA, slowR float64
	link         float64
	met          grMeter
}

func newTPCore(fs float64) *tpCore {
	c := &tpCore{fs: fs, ceil: 1, link: 1, slowA: timeCoef(0.25, fs), slowR: timeCoef(0.6, fs)}
	m := int(0.0101*fs) + 4
	for k := range c.ln {
		c.ln[k] = peakLane{hold: newSlideMin(m + 2), a: box{b: make([]float64, m)}, b: box{b: make([]float64, m)}, dly: newRing(m + tpTaps)}
	}
	return c
}

func (c *tpCore) set(ceilDB, relMs, lookMs, link float64, auto bool) {
	c.ceil = gainOf(ceilDB - 0.03) // room for ripple between detection points
	c.rel, c.auto, c.link = timeCoef(relMs/1000, c.fs), auto, link
	n := max(8, int(lookMs/1000*c.fs))
	n1 := n / 2
	if n1 != c.n1 || n-n1 != c.n2 {
		c.n1, c.n2 = n1, n-n1
		for k := range c.ln {
			c.ln[k].a.reset(c.n1, 1)
			c.ln[k].b.reset(c.n2, 1)
			c.ln[k].hold.head, c.ln[k].hold.size = 0, 0
		}
	}
	c.look = c.n1 + c.n2 - 2
}

// latency is the whole delay in samples.
func (c *tpCore) latency() int { return c.look + tpDelay }

func (c *tpCore) lane(k int, pk float64) float64 {
	ln := &c.ln[k]
	req := 0.0
	if pk > c.ceil {
		req = dbOf(c.ceil / pk)
	}
	// one sample more than the ramp, so both ends of an inter-sample peak are covered
	need := -ln.hold.next(req, c.look+2)
	if need >= ln.db {
		ln.db = need
	} else {
		ln.db = need + (ln.db-need)*c.rel
		if ln.db < 1e-5 {
			ln.db = 0
		}
	}
	red := ln.db
	if c.auto {
		// steady limiting settles on a slow release, which keeps bass clean
		t := need * 0.8
		if t > ln.slow {
			ln.slow = t + (ln.slow-t)*c.slowA
		} else {
			ln.slow = t + (ln.slow-t)*c.slowR
		}
		if ln.slow < 1e-5 {
			ln.slow = 0
		}
		red = math.Max(red, ln.slow)
	}
	g := 1.0
	if red > 0 {
		g = gainOf(-red)
	}
	return ln.b.next(ln.a.next(g))
}

func (c *tpCore) next(xl, xr float64) (float64, float64) {
	p0, p1 := c.ln[0].tp.Next(xl), c.ln[1].tp.Next(xr)
	m := math.Max(p0, p1)
	d := c.look + tpDelay
	yl, yr := c.ln[0].dly.push(xl, d), c.ln[1].dly.push(xr, d)
	g0 := c.lane(0, p0+(m-p0)*c.link)
	g1 := g0
	if c.link < 1 {
		g1 = c.lane(1, p1+(m-p1)*c.link)
	}
	if g := math.Min(g0, g1); g < 1 {
		c.met.note(-dbOf(g))
	} else {
		c.met.gr = 0
	}
	return yl * g0, yr * g1
}

// TPLimiter is the true-peak limiter.
type TPLimiter struct {
	ps   pset
	fs   float64
	gain smooth
	c    *tpCore
}

func newTPLimiter(fs float64) *TPLimiter {
	return &TPLimiter{fs: fs, ps: newPset("truepeak"), c: newTPCore(fs)}
}

func (t *TPLimiter) SetParams(p Params, _ float64) {
	if !t.ps.load(p) {
		return
	}
	t.gain.set(gainOf(t.ps.f("gain")), 0.01, t.fs)
	t.c.set(t.ps.f("ceiling"), t.ps.f("release"), t.ps.f("lookahead"), t.ps.f("link"), t.ps.on("autoRelease"))
}

func (t *TPLimiter) Process(l, r []float32) {
	for i := range l {
		g := t.gain.next()
		a, b := t.c.next(float64(l[i])*g, float64(r[i])*g)
		l[i], r[i] = float32(a), float32(b)
	}
}

func (t *TPLimiter) Latency() int               { return t.c.latency() }
func (t *TPLimiter) Tail() float64              { return 0.02 }
func (t *TPLimiter) Report() map[string]float64 { return t.c.met.Report() }

// Maximizer is gain, a soft clipper and the true-peak limiter in one.
type Maximizer struct {
	ps    pset
	fs    float64
	gain  smooth
	os    [2]*Oversampler
	dly   [2]*ring
	top   float64 // level the clipper bends towards
	soft  bool
	mix   float64 // fades the clipper in and out
	c     *tpCore
	clipD float64
}

func newMaximizer(fs float64) *Maximizer {
	m := &Maximizer{fs: fs, ps: newPset("maximizer"), c: newTPCore(fs), top: 1}
	for k := range m.os {
		m.os[k] = NewOversampler(4)
		m.dly[k] = newRing(m.os[k].Latency())
	}
	return m
}

func (m *Maximizer) SetParams(p Params, _ float64) {
	first := !m.ps.ok
	if !m.ps.load(p) {
		return
	}
	m.gain.set(gainOf(m.ps.f("gain")), 0.01, m.fs)
	s := m.ps.f("soft")
	m.soft = s > 0
	if m.soft {
		m.top = gainOf(m.ps.f("ceiling") + (1-s)*8)
	}
	if first && m.soft {
		m.mix = 1
	}
	m.c.set(m.ps.f("ceiling"), m.ps.f("release"), m.ps.f("lookahead"), 1, m.ps.on("autoRelease"))
}

func (m *Maximizer) Process(l, r []float32) {
	step := 1 / (0.005 * m.fs)
	var worst float64
	for i := range l {
		g := m.gain.next()
		x := [2]float64{float64(l[i]) * g, float64(r[i]) * g}
		if m.soft {
			m.mix = math.Min(1, m.mix+step)
		} else {
			m.mix = math.Max(0, m.mix-step)
		}
		for c := range x {
			d := m.dly[c].push(x[c], m.os[c].Latency())
			var b [8]float64
			m.os[c].Up(x[c], &b)
			if m.mix > 0 {
				for k := 0; k < 4; k++ {
					if a := math.Abs(b[k]) / m.top; a > 0.75 {
						worst = math.Max(worst, a)
						b[k] = kneeClip(b[k]/m.top, 0.75) * m.top
					}
				}
			}
			y := m.os[c].Down(&b)
			x[c] = d + (y-d)*m.mix
		}
		a, b := m.c.next(x[0], x[1])
		l[i], r[i] = float32(a), float32(b)
	}
	m.clipD = 0
	if worst > 0.75 {
		m.clipD = dbOf(worst / kneeClip(worst, 0.75))
	}
}

func (m *Maximizer) Latency() int  { return m.c.latency() + m.os[0].Latency() }
func (m *Maximizer) Tail() float64 { return 0.02 }

func (m *Maximizer) Report() map[string]float64 {
	r := m.c.met.Report()
	r["clip"] = m.clipD
	return r
}

// Clipper shaves peaks with a choice of curves at 4x.
type Clipper struct {
	ps    pset
	fs    float64
	drive smooth
	out   smooth
	top   float64
	mode  int
	t     float64
	os    [2]*Oversampler
	met   grMeter
}

func newClipper(fs float64) *Clipper {
	return &Clipper{fs: fs, ps: newPset("clipper"), os: [2]*Oversampler{NewOversampler(4), NewOversampler(4)}}
}

func (c *Clipper) SetParams(p Params, _ float64) {
	if !c.ps.load(p) {
		return
	}
	c.drive.set(gainOf(c.ps.f("drive")), 0.01, c.fs)
	c.out.set(gainOf(c.ps.f("output")), 0.01, c.fs)
	c.top, c.mode, c.t = gainOf(c.ps.f("ceiling")), c.ps.i("mode"), 1-0.95*c.ps.f("knee")
}

func (c *Clipper) shape(x float64) float64 {
	switch c.mode {
	case 1:
		return clamp(x, -1, 1)
	case 2:
		x = clamp(x, -1.5, 1.5)
		return x - 4.0/27*x*x*x
	}
	if c.t >= 1 {
		return clamp(x, -1, 1)
	}
	return kneeClip(x, c.t)
}

func (c *Clipper) Process(l, r []float32) {
	var hi float64
	for i := range l {
		g, o := c.drive.next()/c.top, c.out.next()*c.top
		for k, p := range [2]*float32{&l[i], &r[i]} {
			var b [8]float64
			c.os[k].Up(float64(*p)*g, &b)
			for j := 0; j < 4; j++ {
				hi = math.Max(hi, math.Abs(b[j]))
				b[j] = c.shape(b[j])
			}
			*p = float32(c.os[k].Down(&b) * o)
		}
	}
	red := 0.0
	if hi > 1e-6 {
		red = math.Max(0, dbOf(hi/math.Abs(c.shape(hi))))
	}
	c.met.note(red)
}

func (c *Clipper) Latency() int               { return c.os[0].Latency() }
func (c *Clipper) Tail() float64              { return 0.01 }
func (c *Clipper) Report() map[string]float64 { return c.met.Report() }
