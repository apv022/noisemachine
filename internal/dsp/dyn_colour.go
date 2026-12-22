package dsp

import "math"

func init() {
	RegisterEffect("tube", func(fs float64, _ uint64) Effect { return newTube(fs) })
	RegisterEffect("console", func(fs float64, seed uint64) Effect { return newConsole(fs, seed) })
	RegisterEffect("exciter", func(fs float64, _ uint64) Effect { return newExciter(fs) })
	RegisterEffect("tape", func(fs float64, seed uint64) Effect { return newTape(fs, seed) })
	RegisterEffect("waveshaper", func(fs float64, _ uint64) Effect { return newWaveshaper(fs) })
	RegisterEffect("imager", func(fs float64, _ uint64) Effect { return newImager(fs) })
}

func osPair(f int) [2]*Oversampler { return [2]*Oversampler{NewOversampler(f), NewOversampler(f)} }

// ---- Tube ----

// Tube is a class-A or push-pull stage with a bias that moves under load.
type Tube struct {
	fs                   float64
	ps                   pset
	os                   [2]*Oversampler
	drive, back, out, bs smooth
	push                 bool
	sag                  float64
	env                  [2]float64
	envA, envR           float64
	dc                   [2]dcBlock
	tone                 [2]Biquad
	toned                bool
}

func newTube(fs float64) *Tube {
	t := &Tube{fs: fs, ps: newPset("tube"), os: osPair(4), envA: timeCoef(0.01, fs), envR: timeCoef(0.15, fs)}
	for k := range t.dc {
		t.dc[k].c = 1 - 2*math.Pi*5/fs
	}
	return t
}

func (t *Tube) SetParams(p Params, _ float64) {
	if !t.ps.load(p) {
		return
	}
	t.drive.set(gainOf(t.ps.f("drive")), 0.01, t.fs)
	t.back.set(gainOf(-0.75*t.ps.f("drive")), 0.01, t.fs)
	t.out.set(gainOf(t.ps.f("output")), 0.01, t.fs)
	t.bs.set(t.ps.f("bias"), 0.01, t.fs)
	t.push, t.sag = t.ps.i("type") == 1, t.ps.f("sag")
	tone := t.ps.f("tone")
	t.toned = tone != 0
	for k := range t.tone {
		t.tone[k].matched(protoTilt(tone*6), 900, t.fs)
	}
}

// triode bends sooner on one side (grid current) than on the other (cut-off).
func triode(x float64) float64 {
	if x > 0 {
		return x / (1 + 0.55*x) * (1 + 0.1*x/(1+x))
	}
	return 1.35 * tanhF(x/1.35)
}

func (t *Tube) Process(l, r []float32) {
	for i := range l {
		g, bias, o := t.drive.next(), t.bs.next(), t.out.next()*t.back.next()
		for k, p := range [2]*float32{&l[i], &r[i]} {
			x := float64(*p) * g
			track1(&t.env[k], math.Abs(x), t.envA, t.envR)
			b := bias * (0.7 - 0.5*t.sag*math.Min(1.5, t.env[k]))
			var v [8]float64
			t.os[k].Up(x, &v)
			for j := 0; j < 4; j++ {
				if t.push {
					v[j] = 0.5 * (triode(v[j]+b) - triode(b-v[j]))
				} else {
					v[j] = triode(v[j]+b) - triode(b)
				}
			}
			y := t.dc[k].next(t.os[k].Down(&v))
			if t.toned {
				y = t.tone[k].Process(y)
			}
			*p = float32(y * o)
		}
	}
	for k := range t.tone {
		t.tone[k].flush()
		if t.env[k] < 1e-20 {
			t.env[k] = 0
		}
	}
}

func (t *Tube) Latency() int  { return t.os[0].Latency() }
func (t *Tube) Tail() float64 { return 0.1 }

// ---- Console ----

// Console adds transformer and desk colour.
type Console struct {
	fs               float64
	ps               pset
	os               [2]*Oversampler
	drive, out, iron smooth
	desk             int
	lp               [2]float64
	lpc              float64
	xt, noise        float64
	xhp              [2]float64
	xc               float64
	pink             [2][3]float64
	rng              *Rand
	dc               [2]dcBlock
}

func newConsole(fs float64, seed uint64) *Console {
	c := &Console{fs: fs, ps: newPset("console"), os: osPair(2), rng: NewRand(seed + 31), lpc: timeCoef(1/(2*math.Pi*110), fs), xc: timeCoef(1/(2*math.Pi*300), fs)}
	for k := range c.dc {
		c.dc[k].c = 1 - 2*math.Pi*4/fs
	}
	return c
}

func (c *Console) SetParams(p Params, _ float64) {
	if !c.ps.load(p) {
		return
	}
	c.drive.set(gainOf(c.ps.f("drive")), 0.01, c.fs)
	c.out.set(gainOf(c.ps.f("output")), 0.01, c.fs)
	c.iron.set(c.ps.f("iron"), 0.01, c.fs)
	c.desk = c.ps.i("desk")
	c.xt, c.noise = 0, 0
	if v := c.ps.f("crosstalk"); v > -89.9 {
		c.xt = gainOf(v)
	}
	if v := c.ps.f("noise"); v > -119.9 {
		c.noise = gainOf(v)
	}
}

func (c *Console) amp(x float64) float64 {
	switch c.desk {
	case 0: // mostly second harmonic, soft top
		u := clamp(x, -2, 2)
		return 1.6 * tanhF((x+0.035*u*u)/1.6)
	case 1: // third harmonic, harder knee
		if a := math.Abs(x); a > 0.6 {
			return math.Copysign(0.6+0.75*tanhF((a-0.6)/0.75), x) - 0.02*x*x*x/(1+x*x)
		}
		return x - 0.02*x*x*x/(1+x*x)
	}
	return kneeClip(x/1.8, 0.75) * 1.8
}

func (c *Console) noiseOf(k int) float64 {
	w := c.rng.Bipolar()
	n := &c.pink[k]
	n[0] = 0.99765*n[0] + w*0.0990460
	n[1] = 0.96300*n[1] + w*0.2965164
	n[2] = 0.57000*n[2] + w*1.0526913
	return (n[0] + n[1] + n[2] + w*0.1848) * 0.35
}

func (c *Console) Process(l, r []float32) {
	for i := range l {
		g, o, iron := c.drive.next(), c.out.next(), c.iron.next()
		o /= g
		x := [2]float64{float64(l[i]) * g, float64(r[i]) * g}
		if c.xt > 0 { // desk crosstalk grows with frequency
			for k := range x {
				c.xhp[k] = x[k] + (c.xhp[k]-x[k])*c.xc
			}
			a, b := x[0]-c.xhp[0], x[1]-c.xhp[1]
			x[0], x[1] = x[0]+b*c.xt, x[1]+a*c.xt
		}
		for k := range x {
			v := x[k]
			// the core saturates with flux, which is largest in the lows
			c.lp[k] = v + (c.lp[k]-v)*c.lpc
			if iron > 0 {
				lo := c.lp[k]
				d := 1 + 1.2*iron
				v += iron * (SoftClip(lo*d+0.03)/d - 0.03/d - lo + 0.05*lo)
			}
			var b [8]float64
			c.os[k].Up(v, &b)
			b[0], b[1] = c.amp(b[0]), c.amp(b[1])
			v = c.dc[k].next(c.os[k].Down(&b))
			if c.noise > 0 {
				v += c.noiseOf(k) * c.noise * g
			}
			x[k] = v * o
		}
		l[i], r[i] = float32(x[0]), float32(x[1])
	}
	for k := range c.lp {
		if math.Abs(c.lp[k]) < 1e-20 {
			c.lp[k] = 0
		}
		if math.Abs(c.xhp[k]) < 1e-20 {
			c.xhp[k] = 0
		}
	}
}

func (c *Console) Latency() int  { return c.os[0].Latency() }
func (c *Console) Tail() float64 { return 0.1 }

// ---- Exciter ----

// Exciter distorts only the top and adds the new harmonics to the dry sound.
type Exciter struct {
	fs                 float64
	ps                 pset
	os                 [2]*Oversampler
	dly                [2]*ring
	hp, post           [2][2]Biquad
	shelf              [2]Biquad
	air                bool
	env                [2]float64
	envA, envR         float64
	amount, color, out smooth
	listen             bool
}

func newExciter(fs float64) *Exciter {
	e := &Exciter{fs: fs, ps: newPset("exciter"), os: osPair(4), envA: timeCoef(0.001, fs), envR: timeCoef(0.03, fs)}
	for k := range e.dly {
		e.dly[k] = newRing(e.os[k].Latency())
	}
	return e
}

func (e *Exciter) SetParams(p Params, _ float64) {
	if !e.ps.load(p) {
		return
	}
	f := math.Min(e.ps.f("freq"), e.fs*0.3)
	air := e.ps.f("air")
	e.air = air > 0
	for k := range e.hp {
		for j := range e.hp[k] {
			e.hp[k][j].SetRBJ("hp", f, butterQ(j, 4), 0, e.fs)
			e.post[k][j].SetRBJ("hp", f, butterQ(j, 4), 0, e.fs)
		}
		e.shelf[k].matched(protoHighShelf(air, 0.6), 13000, e.fs)
	}
	e.amount.set(e.ps.f("amount"), 0.01, e.fs)
	e.color.set(e.ps.f("color"), 0.01, e.fs)
	e.out.set(gainOf(e.ps.f("output")), 0.01, e.fs)
	e.listen = e.ps.on("listen")
}

func (e *Exciter) Process(l, r []float32) {
	for i := range l {
		am, odd, o := e.amount.next(), e.color.next(), e.out.next()
		for k, p := range [2]*float32{&l[i], &r[i]} {
			x := float64(*p)
			h := e.hp[k][1].Process(e.hp[k][0].Process(x))
			track1(&e.env[k], math.Abs(h), e.envA, e.envR)
			lv := e.env[k] + 1e-6
			var b [8]float64
			e.os[k].Up(h/lv, &b)
			for j := 0; j < 4; j++ {
				u := clamp(b[j], -1.6, 1.6)
				b[j] = (1-odd)*(u*u-0.5) + odd*(u*u*u*1.33-u)
			}
			add := e.post[k][1].Process(e.post[k][0].Process(e.os[k].Down(&b) * lv))
			y := e.dly[k].push(x, e.os[k].Latency())
			if e.listen {
				y = add * am * 1.5
			} else {
				y += add * am * 1.5
			}
			if e.air {
				y = e.shelf[k].Process(y)
			}
			*p = float32(y * o)
		}
	}
	for k := range e.hp {
		for j := range e.hp[k] {
			e.hp[k][j].flush()
			e.post[k][j].flush()
		}
		e.shelf[k].flush()
		if e.env[k] < 1e-20 {
			e.env[k] = 0
		}
	}
}

func (e *Exciter) Latency() int  { return e.os[0].Latency() }
func (e *Exciter) Tail() float64 { return 0.05 }

// ---- Tape machine ----

// Tape records onto a magnetic layer (pre-emphasis, saturation, de-emphasis),
// loses highs and lifts lows at the head, and wavers in speed.
type Tape struct {
	fs              float64
	ps              pset
	os              [2]*Oversampler
	pre, de         [2]Biquad
	loss            [2][2]Biquad
	bump, dip       [2]Biquad
	drive, out      smooth
	bias            smooth
	back            smooth
	wow, flut, hiss smooth
	wear            float64
	mag             [2]float64
	line            [2][]float64
	mask, pos       int
	base            float64
	osW, osF        rot
	lossOn, bumpOn  bool
	rng             *Rand
	nW, nF, nD      slowNoise
	hs              [2]Biquad
}

// slowNoise is a smooth random curve made of eased steps.
type slowNoise struct{ a, b, t float64 }

func (n *slowNoise) next(step float64, r *Rand) float64 {
	if n.t += step; n.t >= 1 {
		n.t -= math.Floor(n.t)
		n.a, n.b = n.b, r.Bipolar()
	}
	s := n.t * n.t * (3 - 2*n.t)
	return n.a + (n.b-n.a)*s
}

func newTape(fs float64, seed uint64) *Tape {
	t := &Tape{fs: fs, ps: newPset("tape"), os: osPair(4), rng: NewRand(seed + 97), osW: newRot(0.7, fs), osF: newRot(9.3, fs)}
	t.base = math.Round(0.0045 * fs)
	n := 1
	for n < int(t.base*2)+16 {
		n *= 2
	}
	t.mask = n - 1
	t.line = [2][]float64{make([]float64, n), make([]float64, n)}
	for k := range t.hs {
		t.hs[k].SetRBJ("highshelf", 3000, 0.7, 6, fs)
	}
	return t
}

func (t *Tape) SetParams(p Params, _ float64) {
	if !t.ps.load(p) {
		return
	}
	s := t.ps.i("speed")
	bias := t.ps.f("bias")
	t.wear = t.ps.f("wear")
	emph := [3]float64{10, 7, 4}[s] // more treble boost before slow tape
	corner := [3]float64{13000, 19000, 26000}[s] * math.Exp2(0.5-0.9*bias-1.3*t.wear)
	bump := [3]float64{42, 68, 115}[s]
	b := t.ps.f("bump")
	t.lossOn, t.bumpOn = corner < t.fs*0.6 || t.wear > 0, b > 0
	for k := range t.pre {
		t.pre[k].matched(protoShelf1(emph, true), 4000, t.fs)
		t.de[k].matched(protoShelf1(-emph, true), 4000, t.fs)
		for j := range t.loss[k] {
			t.loss[k][j].ident()
		}
		if corner < t.fs*0.6 {
			t.loss[k][0].matched(analog2{0, 0, 1, 0, 1, 1}, math.Min(corner*1.2, t.fs*0.49), t.fs)
		}
		if t.wear > 0 {
			t.loss[k][1].matched(protoShelf1(-10*t.wear, true), 6000, t.fs)
		}
		t.bump[k].matched(protoBell(5*b, 0.9), bump, t.fs)
		t.dip[k].matched(protoBell(-1.5*b, 1.1), bump*2.3, t.fs)
	}
	t.drive.set(gainOf(t.ps.f("drive")), 0.01, t.fs)
	t.back.set(gainOf(-0.8*t.ps.f("drive")), 0.01, t.fs) // keeps the loudness close
	t.out.set(gainOf(t.ps.f("output")), 0.01, t.fs)
	t.bias.set(bias, 0.01, t.fs)
	t.wow.set(t.ps.f("wow"), 0.05, t.fs)
	t.flut.set(t.ps.f("flutter"), 0.05, t.fs)
	h := t.ps.f("hiss")
	if h > 0 {
		h = gainOf(-78+38*h) * [3]float64{1.4, 1, 0.75}[s]
	}
	t.hiss.set(h, 0.05, t.fs)
}

func (t *Tape) Process(l, r []float32) {
	fs := t.fs
	for i := range l {
		g, o, bias := t.drive.next(), t.out.next()*t.back.next(), t.bias.next()
		// speed: slow capstan wow, faster flutter, both a little irregular
		w, f := t.wow.next(), t.flut.next()
		sw, sf := t.osW.next(), t.osF.next()
		d := t.base
		nw, nf, nd := t.nW.next(1.7/fs, t.rng), t.nF.next(38/fs, t.rng), t.nD.next(3.1/fs, t.rng)
		if w > 0 {
			d += w * 0.0021 * fs * (0.7*sw + 0.5*nw)
		}
		if f > 0 {
			d += f * 0.00006 * fs * (sf + 0.8*nf)
		}
		hiss := t.hiss.next()
		drop := 1.0
		if t.wear > 0 {
			drop = 1 - t.wear*0.35*math.Max(0, nd-0.4)
		}
		di := int(d)
		fr := d - float64(di)
		for k, p := range [2]*float32{&l[i], &r[i]} {
			x := t.pre[k].Process(float64(*p) * g)
			var b [8]float64
			t.os[k].Up(x, &b)
			for j := 0; j < 4; j++ {
				u := b[j]
				// remanence: part of the last magnetisation stays, less with bias
				m := tanhF(u*0.9 + (0.10-0.08*bias)*t.mag[k])
				t.mag[k] = m
				y := m / 0.9
				if bias < 0.5 { // under-biased tape is uneven around zero
					q := (0.5 - bias) * 0.12
					y -= q * u / (1 + 40*u*u)
				}
				b[j] = y
			}
			y := t.de[k].Process(t.os[k].Down(&b))
			if t.lossOn {
				y = t.loss[k][1].Process(t.loss[k][0].Process(y))
			}
			if t.bumpOn {
				y = t.dip[k].Process(t.bump[k].Process(y))
			}
			y *= drop
			ln := t.line[k]
			ln[t.pos] = y
			y0, y1 := ln[(t.pos-di+1)&t.mask], ln[(t.pos-di)&t.mask]
			y2, y3 := ln[(t.pos-di-1)&t.mask], ln[(t.pos-di-2)&t.mask]
			y = y1 + 0.5*fr*(y2-y0+fr*(2*y0-5*y1+4*y2-y3+fr*(3*(y1-y2)+y3-y0)))
			y *= o
			if hiss > 0 {
				y += t.hs[k].Process(t.rng.Bipolar()) * hiss
			}
			*p = float32(y)
		}
		t.pos = (t.pos + 1) & t.mask
	}
	t.osW.fix()
	t.osF.fix()
	for k := range t.pre {
		t.pre[k].flush()
		t.de[k].flush()
		t.loss[k][0].flush()
		t.loss[k][1].flush()
		t.bump[k].flush()
		t.dip[k].flush()
		if math.Abs(t.mag[k]) < 1e-15 {
			t.mag[k] = 0
		}
	}
}

func (t *Tape) Latency() int  { return t.os[0].Latency() + int(t.base) }
func (t *Tape) Tail() float64 { return 0.15 }

// ---- Waveshaper ----

// Waveshaper maps input level to output level along a drawn curve. The curve
// holds outputs for inputs evenly spaced from -1 to 1.
type Waveshaper struct {
	fs                float64
	ps                pset
	os                [2]*Oversampler
	soft, hard        [2049]float64
	drive, off, sm, o smooth
	dc                [2]dcBlock
	dcOn              bool
}

func newWaveshaper(fs float64) *Waveshaper {
	w := &Waveshaper{fs: fs, ps: newPset("waveshaper"), os: osPair(4)}
	for k := range w.dc {
		w.dc[k].c = 1 - 2*math.Pi*5/fs
	}
	w.SetData(nil)
	return w
}

func (w *Waveshaper) SetData(d map[string][]float64) {
	c := d["curve"]
	if len(c) < 2 {
		c = make([]float64, 33)
		for i := range c {
			c[i] = math.Tanh(2*(float64(i)/16-1)) / math.Tanh(2)
		}
	}
	at := func(i int) float64 { return clamp(c[min(max(i, 0), len(c)-1)], -2, 2) }
	for i := range w.soft {
		p := float64(i) / float64(len(w.soft)-1) * float64(len(c)-1)
		k := min(int(p), len(c)-2)
		f := p - float64(k)
		y0, y1, y2, y3 := at(k-1), at(k), at(k+1), at(k+2)
		w.hard[i] = y1 + (y2-y1)*f
		w.soft[i] = y1 + 0.5*f*(y2-y0+f*(2*y0-5*y1+4*y2-y3+f*(3*(y1-y2)+y3-y0)))
	}
}

func (w *Waveshaper) SetParams(p Params, _ float64) {
	if !w.ps.load(p) {
		return
	}
	w.drive.set(gainOf(w.ps.f("drive")), 0.01, w.fs)
	w.off.set(w.ps.f("offset"), 0.01, w.fs)
	w.sm.set(w.ps.f("smooth"), 0.01, w.fs)
	w.o.set(gainOf(w.ps.f("output")), 0.01, w.fs)
	w.dcOn = w.ps.on("dc")
}

func (w *Waveshaper) Process(l, r []float32) {
	for i := range l {
		g, off, sm, o := w.drive.next(), w.off.next(), w.sm.next(), w.o.next()
		for k, p := range [2]*float32{&l[i], &r[i]} {
			var b [8]float64
			w.os[k].Up(float64(*p)*g+off, &b)
			for j := 0; j < 4; j++ {
				x := clamp((b[j]+1)*1024, 0, 2047.999)
				n := int(x)
				f := x - float64(n)
				h := w.hard[n] + (w.hard[n+1]-w.hard[n])*f
				b[j] = h + (w.soft[n]+(w.soft[n+1]-w.soft[n])*f-h)*sm
			}
			y := w.os[k].Down(&b)
			if w.dcOn {
				y = w.dc[k].next(y)
			}
			*p = float32(y * o)
		}
	}
}

func (w *Waveshaper) Latency() int  { return w.os[0].Latency() }
func (w *Waveshaper) Tail() float64 { return 0.05 }

// ---- Stereo imager ----

// Imager shapes the side signal in three bands. With every width at 1 the
// filters cancel and the sound passes untouched.
type Imager struct {
	fs               float64
	ps               pset
	low, mid, high   smooth
	mg, sg, out      smooth
	lpA, lpB         float64
	c1, c2           float64
	hp               [2]Biquad
	mono             bool
	monoMix          float64
	line             [2]*DelayLine
	haas             smooth
	ll, rr, lr, corC float64
}

func newImager(fs float64) *Imager {
	n := int(0.031*fs) + 2
	return &Imager{fs: fs, ps: newPset("imager"), line: [2]*DelayLine{NewDelayLine(n), NewDelayLine(n)}, corC: timeCoef(0.3, fs)}
}

func (m *Imager) SetParams(p Params, _ float64) {
	first := !m.ps.ok
	if !m.ps.load(p) {
		return
	}
	s := &m.ps
	m.low.set(s.f("low"), 0.02, m.fs)
	m.mid.set(s.f("mid"), 0.02, m.fs)
	m.high.set(s.f("high"), 0.02, m.fs)
	m.mg.set(gainOf(s.f("midGain")), 0.02, m.fs)
	m.sg.set(gainOf(s.f("sideGain")), 0.02, m.fs)
	m.out.set(gainOf(s.f("output")), 0.02, m.fs)
	m.haas.set(s.f("haas")/1000*m.fs, 0.05, m.fs)
	m.c1 = 1 - math.Exp(-2*math.Pi*s.f("f1")/m.fs)
	m.c2 = 1 - math.Exp(-2*math.Pi*math.Min(s.f("f2"), m.fs*0.4)/m.fs)
	f := s.f("bassMono")
	m.mono = f > 10.5
	for j := range m.hp {
		m.hp[j].SetRBJ("hp", math.Max(f, 20), butterQ(j, 4), 0, m.fs)
	}
	if first && m.mono {
		m.monoMix = 1
	}
}

func (m *Imager) Process(l, r []float32) {
	fade := 1 / (0.01 * m.fs)
	for i := range l {
		a, b := float64(l[i]), float64(r[i])
		mi, sd := (a+b)*0.5, (a-b)*0.5
		if m.mono {
			m.monoMix = math.Min(1, m.monoMix+fade)
		} else {
			m.monoMix = math.Max(0, m.monoMix-fade)
		}
		if h := m.hp[1].Process(m.hp[0].Process(sd)); m.monoMix > 0 {
			sd += (h - sd) * m.monoMix
		}
		wl, wm, wh := m.low.next(), m.mid.next(), m.high.next()
		m.lpA += (sd - m.lpA) * m.c1
		m.lpB += (sd - m.lpB) * m.c2
		sd = sd*wm + (wl-wm)*m.lpA + (wh-wm)*(sd-m.lpB)
		mi *= m.mg.next()
		sd *= m.sg.next()
		o := m.out.next()
		a, b = (mi+sd)*o, (mi-sd)*o
		m.line[0].Write(a)
		m.line[1].Write(b)
		if h := m.haas.next(); h != 0 {
			// shorter than one sample blends towards the straight path
			d := math.Abs(h)
			k := 0
			if h > 0 {
				k = 1
			}
			v := m.line[k].Read(d + 1)
			if k == 0 {
				a = v
			} else {
				b = v
			}
		}
		m.ll = a*a + (m.ll-a*a)*m.corC
		m.rr = b*b + (m.rr-b*b)*m.corC
		m.lr = a*b + (m.lr-a*b)*m.corC
		l[i], r[i] = float32(a), float32(b)
	}
	m.hp[0].flush()
	m.hp[1].flush()
	for _, v := range []*float64{&m.lpA, &m.lpB, &m.ll, &m.rr, &m.lr} {
		if math.Abs(*v) < 1e-20 {
			*v = 0
		}
	}
}

func (m *Imager) Tail() float64 { return 0.05 }

func (m *Imager) Report() map[string]float64 {
	c := 1.0
	if d := math.Sqrt(m.ll * m.rr); d > 1e-12 {
		c = m.lr / d
	}
	return map[string]float64{"correlation": c}
}
