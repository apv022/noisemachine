package dsp

import (
	"fmt"
	"math"
)

func init() {
	RegisterEffect("comp2", func(fs float64, _ uint64) Effect { return newComp2(fs) })
	RegisterEffect("multicomp", func(fs float64, _ uint64) Effect { return newMultiComp(fs) })
	RegisterEffect("ott", func(fs float64, _ uint64) Effect { return newSquash(fs) })
	RegisterEffect("leveler", func(fs float64, _ uint64) Effect { return newLeveler(fs) })
}

// kneeGain is the static curve of a downward compressor: how many dB to take
// off a level. slope is 1-1/ratio.
func kneeGain(lv, thr, slope, knee float64) float64 {
	over := lv - thr
	if 2*over <= -knee {
		return 0
	}
	if 2*over < knee {
		t := over + knee/2
		return slope * t * t / (2 * knee)
	}
	return slope * over
}

// ---- Studio compressor ----

const (
	compClean = iota
	compFET
	compOpto
	compMu
	compBus
)

// Comp2 is a feed-forward compressor with five characters. Attack and release
// are the times to cover 63% of a change in dB.
type Comp2 struct {
	fs     float64
	ps     pset
	ctx    *Context
	model  int
	thr    float64
	slope  float64
	knee   float64
	rng    float64
	att    float64
	rel    float64
	auto   bool
	rmsC   float64
	rmsOn  bool
	link   float64
	mode   int
	listen bool
	look   int
	color  float64
	keyLo  bool
	keyHi  bool
	hp, lp [2][2]Biquad
	pow    [2]float64
	gr     [2]float64 // current reduction in dB
	slow   [2]float64 // long-term part for auto release and opto
	heat   [2]float64 // how long the opto cell has been lit
	slowA  float64
	slowR  float64
	heatC  float64
	dly    [2]*ring
	mk     smooth
	blend  smooth
	met    grMeter
}

func newComp2(fs float64) *Comp2 {
	n := int(0.02*fs) + 1
	return &Comp2{fs: fs, ps: newPset("comp2"), dly: [2]*ring{newRing(n), newRing(n)}}
}

func (c *Comp2) SetContext(x *Context) { c.ctx = x }
func (c *Comp2) Latency() int          { return c.look }
func (c *Comp2) Tail() float64         { return 0.05 + float64(c.look)/c.fs }

func (c *Comp2) SetParams(p Params, _ float64) {
	if !c.ps.load(p) {
		return
	}
	s := &c.ps
	c.model = s.i("model")
	c.thr, c.knee, c.rng = s.f("threshold"), s.f("knee"), s.f("range")
	att, rel := s.f("attack")/1000, s.f("release")/1000
	c.slope = 1 - 1/s.f("ratio")
	c.auto, c.color = s.on("autoRelease"), s.f("color")
	switch c.model {
	case compFET:
		att = math.Max(att*0.2, 0.00002)
	case compOpto:
		c.knee = math.Max(c.knee, 10)
		att = math.Max(att, 0.004)
	case compMu:
		c.knee = math.Max(c.knee, 18)
		att = math.Max(att, 0.002)
	}
	c.att, c.rel = timeCoef(att, c.fs), timeCoef(rel, c.fs)
	c.slowA, c.slowR = timeCoef(math.Max(0.15, 6*att), c.fs), timeCoef(math.Max(1.2, 6*rel), c.fs)
	c.heatC = timeCoef(2, c.fs)
	c.rmsOn, c.rmsC = s.on("detect"), timeCoef(s.f("rms")/2000, c.fs)
	c.link, c.mode, c.listen = s.f("link"), s.i("channel"), s.on("listen")
	c.look = int(math.Round(s.f("lookahead") / 1000 * c.fs))
	lo, hi := s.f("scLowcut"), s.f("scHighcut")
	c.keyLo, c.keyHi = lo > 10.5, hi < 21900
	for k := 0; k < 2; k++ {
		for j := 0; j < 2; j++ {
			c.hp[k][j].SetRBJ("hp", lo, butterQ(j, 4), 0, c.fs)
			c.lp[k][j].SetRBJ("lp", hi, butterQ(j, 4), 0, c.fs)
		}
	}
	mk := s.f("makeup")
	if s.on("autoMakeup") { // half of the reduction at full level
		mk += kneeGain(0, c.thr, c.slope, c.knee) * 0.5
	}
	c.mk.set(gainOf(mk), 0.01, c.fs)
	c.blend.set(s.f("blend"), 0.01, c.fs)
}

func (c *Comp2) curve(lv float64) float64 {
	g := kneeGain(lv, c.thr, c.slope, c.knee)
	if c.model == compMu { // the ratio rises with the reduction
		g *= 0.55 + 0.45*math.Min(1, g/12)
	}
	return math.Min(g, c.rng)
}

func (c *Comp2) follow(k int, want float64) float64 {
	g := c.gr[k]
	switch c.model {
	case compOpto:
		// a photocell lets go fast at first and slower the longer it was lit
		if want > g {
			g = want + (g-want)*c.att
		} else {
			rel := c.rel
			if g > 1e-4 {
				tail := math.Min(1, want/g)
				rel = 1 - (1-c.rel)/(1+6*c.heat[k]*(1-0.5*tail)+2/(0.5+g))
			}
			g = want + (g-want)*rel
		}
		t := math.Min(1, g/6)
		c.heat[k] = t + (c.heat[k]-t)*c.heatC
	case compMu:
		if want > g {
			g = want + (g-want)*c.att
		} else {
			g = want + (g-want)*(1-(1-c.rel)/(1+0.08*g))
		}
	default:
		if want > g {
			g = want + (g-want)*c.att
		} else {
			g = want + (g-want)*c.rel
		}
	}
	c.gr[k] = g
	if c.auto || c.model == compBus {
		// steady compression charges a slow stage that lets go gently, while
		// single hits recover at the set release
		s := c.slow[k]
		t := want * 0.75
		if t > s {
			s = t + (s-t)*c.slowA
		} else {
			s = t + (s-t)*c.slowR
		}
		c.slow[k] = s
		if s > g {
			return s
		}
	}
	return g
}

// tint adds the low-order harmonics of the character, scaled by reduction.
func (c *Comp2) tint(x, gr float64) float64 {
	if c.model == compClean || c.color == 0 {
		return x
	}
	k := c.color * (0.25 + 0.75*math.Min(1, gr/10))
	u := clamp(x, -1.5, 1.5)
	switch c.model {
	case compFET:
		return x - k*(0.06*u*u*u-0.01*u*u)
	case compOpto:
		return x + k*(0.015*u*u-0.015*u*u*u)
	case compMu:
		return x + k*(0.04*u*u-0.02*u*u*u)
	}
	return x - k*0.025*u*u*u
}

func (c *Comp2) Process(l, r []float32) {
	var kl, kr []float32
	if c.ctx != nil {
		kl, kr = c.ctx.SideL, c.ctx.SideR
	}
	ms := c.mode != 0
	for i := range l {
		x := [2]float64{float64(l[i]), float64(r[i])}
		if ms {
			x[0], x[1] = (x[0]+x[1])*0.5, (x[0]-x[1])*0.5
		}
		key := x
		if len(kl) > i {
			key[0], key[1] = float64(kl[i]), float64(kr[i])
			if ms {
				key[0], key[1] = (key[0]+key[1])*0.5, (key[0]-key[1])*0.5
			}
		}
		var lv [2]float64
		for k := range key {
			v := key[k]
			if c.keyLo {
				v = c.hp[k][1].Process(c.hp[k][0].Process(v))
			}
			if c.keyHi {
				v = c.lp[k][1].Process(c.lp[k][0].Process(v))
			}
			key[k] = v
			v *= v
			if c.rmsOn {
				c.pow[k] = v + (c.pow[k]-v)*c.rmsC + 1e-24
				v = c.pow[k]
			}
			lv[k] = v
		}
		if !ms && c.link > 0 {
			m := math.Max(lv[0], lv[1])
			lv[0] += (m - lv[0]) * c.link
			lv[1] += (m - lv[1]) * c.link
		}
		var g [2]float64
		same := !ms && c.link == 1
		for k := range g {
			if k == 1 && same {
				g[1], c.gr[1], c.slow[1], c.heat[1] = g[0], c.gr[0], c.slow[0], c.heat[0]
				break
			}
			if c.mode == 1 && k == 1 || c.mode == 2 && k == 0 {
				continue
			}
			db := -180.0
			if lv[k] > 1e-18 {
				db = powDB(lv[k])
			}
			g[k] = c.follow(k, c.curve(db))
		}
		mk, wet := c.mk.next(), c.blend.next()
		for k := range x {
			d := c.dly[k].push(x[k], c.look)
			if c.listen {
				x[k] = key[k]
				continue
			}
			y := d
			if !(c.mode == 1 && k == 1 || c.mode == 2 && k == 0) {
				if k == 1 && same {
					y = d * g[1]
				} else {
					lin := gainOf(-g[k])
					if same {
						g[1] = lin
					}
					y = d * lin
				}
				y = c.tint(y, g[0]) * mk
			}
			x[k] = d + (y-d)*wet
		}
		if same {
			c.met.note(g[0])
		} else {
			c.met.note(math.Max(g[0], g[1]))
		}
		if ms {
			x[0], x[1] = x[0]+x[1], x[0]-x[1]
		}
		l[i], r[i] = float32(x[0]), float32(x[1])
	}
	for k := range c.hp {
		for j := range c.hp[k] {
			c.hp[k][j].flush()
			c.lp[k][j].flush()
		}
		for _, v := range []*float64{&c.gr[k], &c.slow[k], &c.heat[k]} {
			if *v < 1e-9 {
				*v = 0
			}
		}
	}
}

func (c *Comp2) Report() map[string]float64 { return c.met.Report() }

// ---- Multiband compressor ----

// ctlDiv is how many samples the band compressors run between readings; the
// gain ramps in between.
const ctlDiv = 4

type bandComp struct {
	thr, slope, att, rel float64
	gain                 smooth
	solo, off            bool
	env, gr              float64
	lin, step            float64 // gain and its ramp between readings
	name                 [7]string
}

// MultiComp has four bands split by 24 dB/oct Linkwitz-Riley crossovers with
// the phase of every branch matched, so the bands add back flat.
type MultiComp struct {
	fs         float64
	ps         pset
	b          [4]bandComp
	x1, x2, x3 [2]lr4
	apLo, apHi [2]Biquad
	knee       float64
	anySolo    bool
	out        smooth
	met        grMeter
	mix        [4]float64 // solo fades
	tick       int
}

func newMultiComp(fs float64) *MultiComp {
	m := &MultiComp{fs: fs, ps: newPset("multicomp"), mix: [4]float64{1, 1, 1, 1}}
	for i := range m.b {
		m.b[i].lin = 1
		for k, s := range [7]string{"threshold", "ratio", "attack", "release", "gain", "solo", "bypass"} {
			m.b[i].name[k] = fmt.Sprintf("b%d.%s", i+1, s)
		}
	}
	return m
}

func (m *MultiComp) SetParams(p Params, _ float64) {
	if !m.ps.load(p) {
		return
	}
	f2 := m.ps.f("f2")
	f1, f3 := math.Min(m.ps.f("f1"), f2*0.7), math.Max(m.ps.f("f3"), f2*1.4)
	for c := 0; c < 2; c++ {
		m.x1[c].set(f1, m.fs)
		m.x2[c].set(f2, m.fs)
		m.x3[c].set(f3, m.fs)
		m.apLo[c].setAllpass(f3, m.fs)
		m.apHi[c].setAllpass(f1, m.fs)
	}
	m.anySolo = false
	for i := range m.b {
		b := &m.b[i]
		b.thr, b.slope = m.ps.f(b.name[0]), 1-1/m.ps.f(b.name[1])
		b.att, b.rel = timeCoef(m.ps.f(b.name[2])/1000, m.fs/ctlDiv), timeCoef(m.ps.f(b.name[3])/1000, m.fs/ctlDiv)
		b.gain.set(gainOf(m.ps.f(b.name[4])), 0.01, m.fs)
		b.solo, b.off = m.ps.on(b.name[5]), m.ps.on(b.name[6])
		m.anySolo = m.anySolo || b.solo
	}
	m.knee = m.ps.f("knee")
	m.out.set(DBToGain(m.ps.f("output")), 0.01, m.fs)
}

func (m *MultiComp) Process(l, r []float32) {
	fade := 1 / (0.005 * m.fs)
	for i := range l {
		var s [4][2]float64
		for c, v := range [2]float64{float64(l[i]), float64(r[i])} {
			lo, hi := m.x2[c].split(v)
			lo, hi = m.apLo[c].Process(lo), m.apHi[c].Process(hi)
			s[0][c], s[1][c] = m.x1[c].split(lo)
			s[2][c], s[3][c] = m.x3[c].split(hi)
		}
		var yl, yr, deep float64
		for k := range m.b {
			b := &m.b[k]
			p := math.Max(s[k][0]*s[k][0], s[k][1]*s[k][1])
			b.env = p + (b.env-p)*m.rmsCoef(k) + 1e-24
			if m.tick == 0 {
				want := 0.0
				if !b.off {
					want = kneeGain(powDB(b.env), b.thr, b.slope, m.knee)
				}
				if want > b.gr {
					b.gr = want + (b.gr-want)*b.att
				} else {
					b.gr = want + (b.gr-want)*b.rel
				}
				if b.gr < 1e-9 {
					b.gr = 0
				}
				b.step = (gainOf(-b.gr) - b.lin) / ctlDiv
			}
			b.lin += b.step
			on := 1.0
			if m.anySolo && !b.solo {
				on = 0
			}
			m.mix[k] = clamp(on, m.mix[k]-fade, m.mix[k]+fade)
			g := b.gain.next() * m.mix[k] * b.lin
			yl += s[k][0] * g
			yr += s[k][1] * g
			deep = math.Max(deep, b.gr)
		}
		m.met.note(deep)
		m.tick = (m.tick + 1) & (ctlDiv - 1)
		g := m.out.next()
		l[i], r[i] = float32(yl*g), float32(yr*g)
	}
	for c := 0; c < 2; c++ {
		m.x1[c].flush()
		m.x2[c].flush()
		m.x3[c].flush()
		m.apLo[c].flush()
		m.apHi[c].flush()
	}
}

// rmsCoef smooths the power of each band over about one of its cycles. The
// four values are constants of the sample rate, close enough at any split.
func (m *MultiComp) rmsCoef(k int) float64 {
	return 1 - [4]float64{100, 250, 800, 1500}[k]/m.fs
}

func (m *MultiComp) Tail() float64 { return 0.1 }

func (m *MultiComp) Report() map[string]float64 {
	return map[string]float64{"gr": m.met.gr, "maxGr": m.met.max, "g1": -m.b[0].gr, "g2": -m.b[1].gr, "g3": -m.b[2].gr, "g4": -m.b[3].gr}
}

// ---- Up and down squash ----

type squashBand struct {
	above, below, att, rel float64
	gain                   smooth
	env, g                 float64 // power and current gain in dB
	lin, step              float64
	name                   [5]string
}

// Squash compresses three bands downwards above one threshold and upwards
// below another.
type Squash struct {
	fs                             float64
	ps                             pset
	b                              [3]squashBand
	x1, x2                         [2]lr4
	ap                             [2]Biquad
	in, out, depth                 smooth
	upS, dnS, upAmt, dnAmt, mx, fl float64
	envC                           [3]float64
	tick                           int
	met                            grMeter
}

func newSquash(fs float64) *Squash {
	s := &Squash{fs: fs, ps: newPset("ott")}
	for i := range s.b {
		for k, n := range [5]string{"above", "below", "gain", "attack", "release"} {
			s.b[i].name[k] = fmt.Sprintf("b%d.%s", i+1, n)
		}
		s.envC[i] = 1 - [3]float64{60, 250, 1000}[i]/fs
	}
	return s
}

func (s *Squash) SetParams(p Params, _ float64) {
	if !s.ps.load(p) {
		return
	}
	f1 := s.ps.f("f1")
	f2 := math.Max(s.ps.f("f2"), f1*2)
	for c := 0; c < 2; c++ {
		s.x1[c].set(f1, s.fs)
		s.x2[c].set(f2, s.fs)
		s.ap[c].setAllpass(f2, s.fs)
	}
	t := s.ps.f("time") / 1000
	for i := range s.b {
		b := &s.b[i]
		b.above, b.below = s.ps.f(b.name[0]), s.ps.f(b.name[1])
		b.below = math.Min(b.below, b.above)
		b.gain.set(s.ps.f(b.name[2]), 0.01, s.fs/ctlDiv)
		b.att, b.rel = timeCoef(s.ps.f(b.name[3])*t, s.fs/ctlDiv), timeCoef(s.ps.f(b.name[4])*t, s.fs/ctlDiv)
	}
	s.dnS, s.upS = 1-1/66.7, 1-1/4.17
	s.upAmt, s.dnAmt = s.ps.f("up"), s.ps.f("down")
	s.mx, s.fl = s.ps.f("maxUp"), s.ps.f("floor")
	s.in.set(gainOf(s.ps.f("input")), 0.01, s.fs)
	s.out.set(gainOf(s.ps.f("output")), 0.01, s.fs)
	s.depth.set(s.ps.f("depth"), 0.01, s.fs)
}

func (s *Squash) Process(l, r []float32) {
	for i := range l {
		gi := s.in.next()
		var x [3][2]float64
		for c, v := range [2]float64{float64(l[i]) * gi, float64(r[i]) * gi} {
			lo, hi := s.x1[c].split(v)
			x[0][c] = s.ap[c].Process(lo)
			x[1][c], x[2][c] = s.x2[c].split(hi)
		}
		d := s.depth.next()
		var yl, yr, deep float64
		for k := range s.b {
			b := &s.b[k]
			p := math.Max(x[k][0]*x[k][0], x[k][1]*x[k][1])
			b.env = p + (b.env-p)*s.envC[k] + 1e-24
			if s.tick == 0 {
				lv := powDB(b.env)
				want := 0.0
				if lv > b.above {
					want = -(lv - b.above) * s.dnS * s.dnAmt
				} else if lv < b.below {
					up := math.Min((b.below-lv)*s.upS*s.upAmt, s.mx)
					want = up * clamp((lv-s.fl)/12, 0, 1) // rests near silence
				}
				if want < b.g {
					b.g = want + (b.g-want)*b.att
				} else {
					b.g = want + (b.g-want)*b.rel
				}
				b.step = (gainOf((b.g+b.gain.next())*d) - b.lin) / ctlDiv
			}
			b.lin += b.step
			g := b.lin
			yl += x[k][0] * g
			yr += x[k][1] * g
			deep = math.Max(deep, -b.g*d)
		}
		s.met.note(deep)
		s.tick = (s.tick + 1) & (ctlDiv - 1)
		g := s.out.next()
		l[i], r[i] = float32(yl*g), float32(yr*g)
	}
	for c := 0; c < 2; c++ {
		s.x1[c].flush()
		s.x2[c].flush()
		s.ap[c].flush()
	}
}

func (s *Squash) Tail() float64 { return 0.1 }

func (s *Squash) Report() map[string]float64 {
	return map[string]float64{"gr": s.met.gr, "maxGr": s.met.max, "g1": s.b[0].g, "g2": s.b[1].g, "g3": s.b[2].g}
}

// ---- Leveller ----

// kWeight is the BS.1770 pre-filter for one channel.
type kWeight struct{ s, h Biquad }

func (k *kWeight) set(fs float64) {
	f0, g, q := 1681.974450955533, 3.999843853973347, 0.7071752369554196
	t := math.Tan(math.Pi * f0 / fs)
	vh := math.Pow(10, g/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + t/q + t*t
	k.s = Biquad{b0: (vh + vb*t/q + t*t) / a0, b1: 2 * (t*t - vh) / a0, b2: (vh - vb*t/q + t*t) / a0,
		a1: 2 * (t*t - 1) / a0, a2: (1 - t/q + t*t) / a0}
	f0, q = 38.13547087602444, 0.5003270373238773
	t = math.Tan(math.Pi * f0 / fs)
	a0 = 1 + t/q + t*t
	k.h = Biquad{b0: 1, b1: -2, b2: 1, a1: 2 * (t*t - 1) / a0, a2: (1 - t/q + t*t) / a0}
}

func (k *kWeight) next(x float64) float64 { return k.h.Process(k.s.Process(x)) }

func (k *kWeight) flush() { k.s.flush(); k.h.flush() }

// Leveler is a slow automatic gain rider.
type Leveler struct {
	fs                              float64
	ps                              pset
	k                               [2]kWeight
	pow, powC                       float64
	fast, fastC                     float64
	target, gate, maxG, maxC, speed float64
	g                               float64
	lin                             smooth
	out                             smooth
	loud                            float64
	n                               int
	met                             grMeter
}

func newLeveler(fs float64) *Leveler {
	v := &Leveler{fs: fs, ps: newPset("leveler"), loud: -120}
	v.k[0].set(fs)
	v.k[1].set(fs)
	v.fastC = timeCoef(0.05, fs)
	return v
}

func (v *Leveler) SetParams(p Params, _ float64) {
	if !v.ps.load(p) {
		return
	}
	v.target, v.gate, v.maxG, v.maxC = v.ps.f("target"), v.ps.f("gate"), v.ps.f("maxGain"), v.ps.f("maxCut")
	v.speed = 1 - timeCoef(v.ps.f("speed"), v.fs/16)
	v.powC = timeCoef(v.ps.f("window"), v.fs)
	v.out.set(gainOf(v.ps.f("output")), 0.01, v.fs)
}

func (v *Leveler) Process(l, r []float32) {
	for i := range l {
		xl, xr := float64(l[i]), float64(r[i])
		a, b := v.k[0].next(xl), v.k[1].next(xr)
		p := a*a + b*b
		v.pow = p + (v.pow-p)*v.powC + 1e-24
		v.fast = p + (v.fast-p)*v.fastC + 1e-24
		if v.n++; v.n >= 16 {
			v.n = 0
			v.loud = -0.691 + powDB(v.pow)
			// hold in pauses: both the average and the moment must be sound
			if v.loud > v.gate && -0.691+powDB(v.fast) > v.gate {
				want := clamp(v.target-v.loud, -v.maxC, v.maxG)
				s := v.speed
				if want < v.g {
					s = math.Min(1, s*2) // down quicker than up
				}
				v.g += (want - v.g) * s
			}
			v.met.note(math.Max(0, -v.g))
			v.lin.set(gainOf(v.g), 0.005, v.fs)
		}
		if !v.lin.ready {
			v.lin.set(1, 0.005, v.fs)
		}
		g := v.lin.next() * v.out.next()
		l[i], r[i] = float32(xl*g), float32(xr*g)
	}
	v.k[0].flush()
	v.k[1].flush()
}

func (v *Leveler) Tail() float64 { return 0.05 }

func (v *Leveler) Report() map[string]float64 {
	return map[string]float64{"gr": v.met.gr, "maxGr": v.met.max, "loudness": v.loud, "gain": v.g}
}
