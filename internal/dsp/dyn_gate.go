package dsp

import "math"

func init() {
	RegisterEffect("gate", func(fs float64, _ uint64) Effect { return newGate(fs) })
	RegisterEffect("transient", func(fs float64, _ uint64) Effect { return &Transient{fs: fs, ps: newPset("transient")} })
	RegisterEffect("ducker", func(fs float64, _ uint64) Effect { return newDucker(fs) })
	RegisterEffect("deesser", func(fs float64, _ uint64) Effect { return &DeEsser{fs: fs, ps: newPset("deesser")} })
}

// ---- Gate and expander ----

// Gate closes below a threshold with hysteresis and hold, or expands downwards.
type Gate struct {
	fs                   float64
	ps                   pset
	ctx                  *Context
	open, close          float64
	rng, att, rel, slope float64
	hold, held           int
	expand, listen       bool
	isOpen               bool
	keyLo, keyHi         bool
	hp, lp               [2][2]Biquad
	env, envC            float64
	g                    float64 // dB, 0 = open
	look                 int
	dly                  [2]*ring
	met                  grMeter
}

func newGate(fs float64) *Gate {
	n := int(0.01*fs) + 1
	return &Gate{fs: fs, ps: newPset("gate"), dly: [2]*ring{newRing(n), newRing(n)}, envC: timeCoef(0.008, fs)}
}

func (g *Gate) SetContext(c *Context) { g.ctx = c }
func (g *Gate) Latency() int          { return g.look }
func (g *Gate) Tail() float64         { return 0.05 }

func (g *Gate) SetParams(p Params, _ float64) {
	first := !g.ps.ok
	if !g.ps.load(p) {
		return
	}
	s := &g.ps
	g.open = s.f("threshold")
	g.close = g.open - s.f("hysteresis")
	g.rng, g.slope = s.f("range"), s.f("ratio")-1
	g.att, g.rel = timeCoef(s.f("attack")/1000, g.fs), timeCoef(s.f("release")/1000, g.fs)
	g.hold = int(s.f("hold") / 1000 * g.fs)
	g.expand, g.listen = s.i("mode") == 1, s.on("listen")
	g.look = int(math.Round(s.f("lookahead") / 1000 * g.fs))
	lo, hi := s.f("scLowcut"), s.f("scHighcut")
	g.keyLo, g.keyHi = lo > 10.5, hi < 21900
	for k := range g.hp {
		for j := range g.hp[k] {
			g.hp[k][j].SetRBJ("hp", lo, butterQ(j, 4), 0, g.fs)
			g.lp[k][j].SetRBJ("lp", hi, butterQ(j, 4), 0, g.fs)
		}
	}
	if first {
		g.g = -g.rng
	}
}

func (g *Gate) Process(l, r []float32) {
	kl, kr := l, r
	if g.ctx != nil && len(g.ctx.SideL) >= len(l) && len(l) > 0 {
		kl, kr = g.ctx.SideL, g.ctx.SideR
	}
	for i := range l {
		k := [2]float64{float64(kl[i]), float64(kr[i])}
		for c := range k {
			if g.keyLo {
				k[c] = g.hp[c][1].Process(g.hp[c][0].Process(k[c]))
			}
			if g.keyHi {
				k[c] = g.lp[c][1].Process(g.lp[c][0].Process(k[c]))
			}
		}
		// instant attack, about 8 ms decay
		if a := math.Max(math.Abs(k[0]), math.Abs(k[1])); a > g.env {
			g.env = a
		} else {
			g.env = a + (g.env-a)*g.envC + 1e-24
		}
		lv := dbOf(g.env)
		if lv >= g.open {
			g.isOpen, g.held = true, g.hold
		} else if lv < g.close {
			if g.held > 0 {
				g.held--
			} else {
				g.isOpen = false
			}
		}
		want := 0.0
		if g.expand {
			if !g.isOpen {
				want = -math.Min(g.rng, math.Max(0, g.open-lv)*g.slope)
			}
		} else if !g.isOpen {
			want = -g.rng
		}
		if want > g.g {
			g.g = want + (g.g-want)*g.att
		} else {
			g.g = want + (g.g-want)*g.rel
		}
		if g.g > -1e-4 && want == 0 {
			g.g = 0
		}
		xl, xr := g.dly[0].push(float64(l[i]), g.look), g.dly[1].push(float64(r[i]), g.look)
		if g.listen {
			xl, xr = k[0], k[1]
		} else if g.g != 0 {
			a := gainOf(g.g)
			xl, xr = xl*a, xr*a
		}
		g.met.note(-g.g)
		l[i], r[i] = float32(xl), float32(xr)
	}
	for c := range g.hp {
		for j := range g.hp[c] {
			g.hp[c][j].flush()
			g.lp[c][j].flush()
		}
	}
}

func (g *Gate) Report() map[string]float64 {
	m := g.met.Report()
	m["open"] = 0
	if g.isOpen {
		m["open"] = 1
	}
	return m
}

// ---- Transient shaper ----

// Transient compares envelopes of different speeds, so it works the same at
// any level.
type Transient struct {
	fs             float64
	ps             pset
	att, sus       float64
	fA, aA, rA, rS float64
	e1, e2, e3, e4 float64
	g              float64
	gc             float64
	clip           bool
	out            smooth
	met            grMeter
}

func (t *Transient) SetParams(p Params, _ float64) {
	if !t.ps.load(p) {
		return
	}
	t.att, t.sus = t.ps.f("attack"), t.ps.f("sustain")
	n := t.ps.f("length") / 1000
	t.fA, t.aA = timeCoef(0.0007, t.fs), timeCoef(n, t.fs)
	t.rA = timeCoef(math.Max(0.03, n*1.5), t.fs)
	t.rS = timeCoef(t.ps.f("body")/1000, t.fs)
	t.gc = timeCoef(0.0008, t.fs)
	t.clip = t.ps.on("clip")
	t.out.set(gainOf(t.ps.f("output")), 0.01, t.fs)
}

func track1(e *float64, x, up, down float64) {
	if x > *e {
		*e = x + (*e-x)*up
	} else {
		*e = x + (*e-x)*down
	}
}

func (t *Transient) Process(l, r []float32) {
	for i := range l {
		xl, xr := float64(l[i]), float64(r[i])
		x := math.Max(math.Abs(xl), math.Abs(xr)) + 1e-7
		track1(&t.e1, x, t.fA, t.rA) // quick rise
		track1(&t.e2, x, t.aA, t.rA) // rise as long as the attack
		track1(&t.e4, x, t.fA, t.rS) // long fall
		want := 0.0
		if t.att != 0 || t.sus != 0 {
			lift := clamp(dbOf(t.e1/t.e2), 0, 18)
			fall := clamp(dbOf(t.e4/t.e1), 0, 18) * clamp((dbOf(t.e4)+70)/12, 0, 1)
			want = clamp(t.att*lift*1.4+t.sus*fall*1.4, -24, 18)
		}
		t.g = want + (t.g-want)*t.gc
		if want == 0 && math.Abs(t.g) < 1e-4 {
			t.g = 0
		}
		t.met.note(math.Max(0, -t.g))
		a := t.out.next()
		if t.g != 0 {
			a *= gainOf(t.g)
		}
		xl, xr = xl*a, xr*a
		if t.clip {
			xl, xr = kneeClip(xl, 0.7), kneeClip(xr, 0.7)
		}
		l[i], r[i] = float32(xl), float32(xr)
	}
}

// kneeClip is linear up to t and bends smoothly towards 1.
func kneeClip(x, t float64) float64 {
	if a := math.Abs(x); a > t {
		return math.Copysign(t+(1-t)*tanhF((a-t)/(1-t)), x)
	}
	return x
}

func (t *Transient) Tail() float64 { return 0 }

func (t *Transient) Report() map[string]float64 {
	m := t.met.Report()
	m["gain"] = t.g
	return m
}

// ---- Ducker ----

var duckBeats = [13]float64{0.125, 1.0 / 6, 0.25, 0.375, 1.0 / 3, 0.5, 0.75, 2.0 / 3, 1, 1.5, 2, 4, 8}

// Ducker lowers the volume from a key input or along a shape locked to the
// song position. The shape holds volumes from 0 to 1 across one cycle.
type Ducker struct {
	fs                 float64
	ps                 pset
	ctx                *Context
	shape              [257]float64
	tempo, key         bool
	depth, period, off float64
	thr, att, rel, smC float64
	hold, held         int
	env, envC          float64
	g                  float64
	free               float64 // beats, when there is no song position
	split              bool
	x                  [2]lr4
	met                grMeter
}

func newDucker(fs float64) *Ducker {
	d := &Ducker{fs: fs, ps: newPset("ducker"), envC: timeCoef(0.01, fs)}
	d.SetData(nil)
	return d
}

func (d *Ducker) SetData(m map[string][]float64) {
	c := m["shape"]
	for i := range d.shape {
		x := float64(i) / float64(len(d.shape)-1)
		if len(c) < 2 {
			d.shape[i] = math.Min(1, math.Pow(x/0.8, 1.6)) // fast dip, smooth return
			continue
		}
		p := x * float64(len(c)-1)
		k := min(int(p), len(c)-2)
		d.shape[i] = clamp(c[k]+(c[k+1]-c[k])*(p-float64(k)), 0, 1)
	}
}

func (d *Ducker) SetContext(c *Context) { d.ctx = c }

func (d *Ducker) SetParams(p Params, _ float64) {
	if !d.ps.load(p) {
		return
	}
	s := &d.ps
	d.tempo = s.i("mode") == 1
	d.depth, d.period, d.off = s.f("depth"), duckBeats[s.i("rate")], s.f("offset")
	d.thr = s.f("threshold")
	d.att, d.rel = timeCoef(s.f("attack")/1000, d.fs), timeCoef(s.f("release")/1000, d.fs)
	d.hold = int(s.f("hold") / 1000 * d.fs)
	d.smC = timeCoef(s.f("smooth")/1000, d.fs)
	f := s.f("crossover")
	d.split = f < 21000
	d.x[0].set(f, d.fs)
	d.x[1].set(f, d.fs)
}

func (d *Ducker) Process(l, r []float32) {
	var kl, kr []float32
	beat, inc, play := d.free, 120.0/60/d.fs, true
	if d.ctx != nil {
		kl, kr = d.ctx.SideL, d.ctx.SideR
		beat, inc, play = d.ctx.Beat, d.ctx.Tempo/60/d.fs, d.ctx.Playing
	}
	for i := range l {
		want := 0.0
		c := d.smC
		if d.tempo {
			if play {
				ph := (beat+float64(i)*inc)/d.period + d.off
				ph = (ph - math.Floor(ph)) * float64(len(d.shape)-1)
				k := min(int(ph), len(d.shape)-2)
				want = (1 - d.shape[k] - (d.shape[k+1]-d.shape[k])*(ph-float64(k))) * d.depth
			}
		} else if len(kl) > i {
			if a := math.Max(math.Abs(float64(kl[i])), math.Abs(float64(kr[i]))); a > d.env {
				d.env = a
			} else {
				d.env = a + (d.env-a)*d.envC + 1e-24
			}
			// full depth 6 dB above the threshold
			if amt := clamp((dbOf(d.env)-d.thr)/6, 0, 1); amt > 0 {
				want, d.held = amt*d.depth, d.hold
				if want < d.g && amt < 1 {
					want = d.g
				}
			} else if d.held > 0 {
				d.held--
				want = d.g
			}
			if c = d.rel; want > d.g {
				c = d.att
			}
		}
		d.g = want + (d.g-want)*c
		if want == 0 && d.g < 1e-4 {
			d.g = 0
		}
		d.met.note(d.g)
		a := 1.0
		if d.g != 0 {
			a = gainOf(-d.g)
		}
		if d.split {
			lo, hi := d.x[0].split(float64(l[i]))
			l[i] = float32(lo*a + hi)
			lo, hi = d.x[1].split(float64(r[i]))
			r[i] = float32(lo*a + hi)
		} else {
			l[i], r[i] = float32(float64(l[i])*a), float32(float64(r[i])*a)
		}
	}
	d.free = beat + float64(len(l))*inc
	d.x[0].flush()
	d.x[1].flush()
}

func (d *Ducker) Tail() float64              { return 0.02 }
func (d *Ducker) Report() map[string]float64 { return d.met.Report() }

// ---- De-esser ----

// DeEsser lowers the band above a frequency, or everything, while it is loud.
type DeEsser struct {
	fs                        float64
	ps                        pset
	x                         [2]lr4
	thr, slope, rng, att, rel float64
	wide, listen, relative    bool
	env, all, g               float64
	envC, allUp, allDn        float64
	met                       grMeter
}

func (d *DeEsser) SetParams(p Params, _ float64) {
	if !d.ps.load(p) {
		return
	}
	s := &d.ps
	d.x[0].set(s.f("freq"), d.fs)
	d.x[1].set(s.f("freq"), d.fs)
	d.thr, d.slope, d.rng = s.f("threshold"), 1-1/s.f("ratio"), s.f("range")
	d.att, d.rel = timeCoef(s.f("attack")/1000, d.fs), timeCoef(s.f("release")/1000, d.fs)
	d.wide, d.listen, d.relative = s.i("mode") == 1, s.on("listen"), s.on("relative")
	d.envC = timeCoef(0.001, d.fs)
	d.allUp, d.allDn = timeCoef(0.05, d.fs), timeCoef(0.8, d.fs)
}

func (d *DeEsser) Process(l, r []float32) {
	for i := range l {
		xl, xr := float64(l[i]), float64(r[i])
		ll, hl := d.x[0].split(xl)
		lr, hr := d.x[1].split(xr)
		p := math.Max(hl*hl, hr*hr) * 2 // reads like the peak of a tone
		d.env = p + (d.env-p)*d.envC + 1e-24
		lv := powDB(d.env)
		if d.relative {
			track1(&d.all, math.Max(xl*xl, xr*xr)*2+1e-12, d.allUp, d.allDn)
			lv -= powDB(d.all+1e-9) + 18
		}
		want := math.Min(math.Max(0, lv-d.thr)*d.slope, d.rng)
		if want > d.g {
			d.g = want + (d.g-want)*d.att
		} else {
			d.g = want + (d.g-want)*d.rel
		}
		if d.g < 1e-5 {
			d.g = 0
		}
		d.met.note(d.g)
		a := 1.0
		if d.g != 0 {
			a = gainOf(-d.g)
		}
		switch {
		case d.listen:
			xl, xr = hl, hr
		case d.wide:
			xl, xr = xl*a, xr*a
		default:
			xl, xr = ll+hl*a, lr+hr*a
		}
		l[i], r[i] = float32(xl), float32(xr)
	}
	d.x[0].flush()
	d.x[1].flush()
}

func (d *DeEsser) Tail() float64              { return 0.02 }
func (d *DeEsser) Report() map[string]float64 { return d.met.Report() }
