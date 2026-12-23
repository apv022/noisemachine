package dsp

import "math"

// Modulation effects.

// ---- String ensemble ----

type spcEnsemble struct {
	fs       float64
	p        [8]float64
	set      bool
	line     [2]spcLine
	slow     float64
	fast     float64
	ds, df   spcRamp
	pre, out [4]spcOnePole
	cl       float32
	w, mix   spcRamp
}

func (e *spcEnsemble) SetParams(p Params, _ float64) {
	np := [8]float64{p.Get("rate", 0.6), p.Get("depth", 0.6), p.Get("vibRate", 6), p.Get("vibDepth", 0.35), p.Get("tone", 9000), p.Get("width", 1), p.Get("voices", 3), p.Get("dry", 0)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
	e.ds.to(np[1]*0.0032*e.fs, 40, e.fs)
	e.df.to(np[3]*0.00035*e.fs, 40, e.fs)
	e.cl = float32(spcPole(math.Min(np[4], e.fs*0.45), e.fs))
	e.w.to(np[5], 20, e.fs)
	e.mix.to(np[7], 20, e.fs)
}

func (e *spcEnsemble) Process(l, r []float32) {
	n := int(e.p[6])
	g := float32(1.45 / math.Sqrt(float64(n)))
	base := 0.0072 * e.fs
	for i := range l {
		e.slow = spcFrac(e.slow + e.p[0]/e.fs)
		e.fast = spcFrac(e.fast + e.p[2]/e.fs)
		ds, df := e.ds.next(), e.df.next()
		// two poles before and after the delay stand in for the chip's filters
		a := e.pre[1].lp(e.pre[0].lp(l[i]+spcTiny, e.cl), e.cl)
		b := e.pre[3].lp(e.pre[2].lp(r[i]+spcTiny, e.cl), e.cl)
		e.line[0].write(a)
		e.line[1].write(b)
		var m, s float32
		for v := 0; v < n; v++ {
			o := float64(v) / float64(n)
			t := base + ds*spcSin(e.slow+o) + df*spcSin(e.fast+o)
			y := float32(e.line[v&1].cubic(t)+e.line[1-v&1].cubic(t)) * 0.5
			m += y
			switch v & 3 {
			case 0:
				s += y
			case 1:
				s -= y
			case 3:
				s -= y * 0.6
			}
		}
		m, s = m*g, s*g*float32(e.w.next())
		x, y := e.out[0].lp(m*0.75+s*0.75, e.cl), e.out[1].lp(m*0.75-s*0.75, e.cl)
		d := float32(e.mix.next())
		l[i], r[i] = x+l[i]*d, y+r[i]*d
	}
}

func (e *spcEnsemble) Tail() float64 { return 0.05 }

// ---- Dimension ----

// spcDimension is two slow anti-phase delays mixed across the stereo image,
// which widens without an audible sweep.
type spcDimension struct {
	fs   float64
	p    [4]float64
	set  bool
	line [2]spcLine
	ph   float64
	dep  spcRamp
	amt  spcRamp
	tone [2]spcOnePole
	hp   [2]spcOnePole
	cl   float32
	ch   float32
}

var spcDimModes = [4][3]float64{{0.25, 0.9, 0.55}, {0.5, 0.9, 0.6}, {0.25, 1.9, 0.75}, {0.5, 2.2, 0.9}}

func (e *spcDimension) SetParams(p Params, _ float64) {
	np := [4]float64{p.Get("mode", 1), p.Get("amount", 0.7), p.Get("tone", 9000), p.Get("lowcut", 200)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
	m := spcDimModes[int(np[0])]
	e.dep.to(m[1]/1000*e.fs, 60, e.fs)
	e.amt.to(m[2]*np[1], 30, e.fs)
	e.cl = float32(spcPole(math.Min(np[2], e.fs*0.45), e.fs))
	e.ch = float32(spcPole(np[3], e.fs))
}

func (e *spcDimension) Process(l, r []float32) {
	rate := spcDimModes[int(e.p[0])][0]
	for i := range l {
		e.ph = spcFrac(e.ph + rate/e.fs)
		tri := spcWave(spcShapeTri, e.ph, 0)
		d := e.dep.next()
		base := 0.0056 * e.fs
		e.line[0].write(l[i])
		e.line[1].write(r[i])
		a := float32(e.line[0].cubic(base + d*tri))
		b := float32(e.line[1].cubic(base - d*tri))
		a = e.tone[0].lp(a+spcTiny, e.cl)
		b = e.tone[1].lp(b+spcTiny, e.cl)
		a -= e.hp[0].lp(a, e.ch)
		b -= e.hp[1].lp(b, e.ch)
		g := float32(e.amt.next())
		n := 1 / (1 + 0.35*g)
		l[i], r[i] = (l[i]+(a-0.6*b)*g)*n, (r[i]+(b-0.6*a)*g)*n
	}
}

func (e *spcDimension) Tail() float64 { return 0.03 }

// ---- Uni-vibe ----

// spcVibe is four staggered all-passes swept by a pulsing lamp.
type spcVibe struct {
	spcClock
	fs     float64
	p      [7]float64
	set    bool
	ph     float64
	z      [2][4]float64
	last   [2]float64
	co     [2][4]float64
	cnt    int
	dep    spcRamp
	mixD   spcRamp
	lampSt [2]float64
}

// stage capacitors of the classic circuit, in farads
var spcVibeCaps = [4]float64{15e-9, 220e-9, 470e-12, 4.7e-9}

func (e *spcVibe) SetParams(p Params, _ float64) {
	np := [7]float64{p.Get("sync", 0), p.Get("rate", 1.6), p.Get("intensity", 0.7), p.Get("mode", 0), p.Get("center", 0.5), p.Get("feedback", 0.1), p.Get("stereo", 0.15)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
	e.dep.to(np[2], 30, e.fs)
	m := 1.0
	if np[3] >= 0.5 {
		m = 0
	}
	e.mixD.to(m, 20, e.fs)
}

func (e *spcVibe) Process(l, r []float32) {
	inc := e.phase(&e.ph, int(e.p[0]), e.p[1], e.fs)
	for i := range l {
		if e.cnt&7 == 0 {
			d := e.dep.skip(8)
			for c := 0; c < 2; c++ {
				// the filament heats faster than it cools and the cell's
				// resistance falls steeply with light
				drive := 0.5 + 0.5*spcSin(e.ph+e.p[6]*float64(c))
				k := 0.012
				if drive < e.lampSt[c] {
					k = 0.005
				}
				e.lampSt[c] += (drive - e.lampSt[c]) * k * 8 * 48000 / e.fs * 0.25
				light := e.lampSt[c]*d + (1-d)*0.45
				res := 4700 + 190000*math.Pow(10, -2.1*(light*0.9+0.1)-(e.p[4]-0.5)*1.4)
				for s, cap := range spcVibeCaps {
					f := 1 / (2 * math.Pi * res * cap)
					t := math.Tan(math.Pi * math.Min(f, e.fs*0.45) / e.fs)
					e.co[c][s] = (t - 1) / (t + 1)
				}
			}
		}
		e.cnt++
		e.ph += inc
		if e.ph >= 1 {
			e.ph--
		}
		m := e.mixD.next()
		in := [2]float32{l[i], r[i]}
		for c, xf := range in {
			dry := float64(xf)
			x := dry + e.last[c]*e.p[5]*0.6 + spcTiny
			for s := range e.z[c] {
				a := e.co[c][s]
				y := a*x + e.z[c][s]
				e.z[c][s] = x - a*y
				x = y
			}
			e.last[c] = x
			in[c] = float32((x + dry*m) * (1 - 0.35*m))
		}
		l[i], r[i] = in[0], in[1]
	}
}

func (e *spcVibe) Tail() float64 { return 0.05 }

// ---- Tremolo ----

type spcTremolo struct {
	spcClock
	fs    float64
	p     [8]float64
	set   bool
	ph    float64
	cyc   int64
	dep   spcRamp
	sm    float64
	g     [2]float64
	lp    [2]spcOnePole
	cx    float32
	ready bool
}

func (e *spcTremolo) SetParams(p Params, _ float64) {
	np := [8]float64{p.Get("sync", 0), p.Get("rate", 5), p.Get("depth", 0.6), p.Get("shape", 0), p.Get("stereo", 0), p.Get("smooth", 0.2), p.Get("mode", 0), p.Get("phase", 0)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
	e.dep.to(np[2], 20, e.fs)
	e.sm = spcTC(0.6+np[5]*np[5]*40, e.fs)
	e.cx = float32(spcPole(700, e.fs))
}

func (e *spcTremolo) Process(l, r []float32) {
	was := e.ph
	inc := e.phase(&e.ph, int(e.p[0]), e.p[1], e.fs)
	if e.ph < was-0.5 {
		e.cyc++
	}
	shape, off := int(e.p[3]), e.p[4]*0.5
	harmonic := e.p[6] >= 0.5
	for i := range l {
		d := e.dep.next()
		a := spcWave(shape, e.ph+e.p[7], e.cyc)
		b := a
		if off > 0 {
			b = spcWave(shape, e.ph+e.p[7]+off, e.cyc)
		}
		e.ph += inc
		if e.ph >= 1 {
			e.ph--
			e.cyc++
		}
		ta, tb := 1-d*(0.5-0.5*a), 1-d*(0.5-0.5*b)
		if !e.ready {
			e.g, e.ready = [2]float64{ta, tb}, true
		}
		e.g[0] += (ta - e.g[0]) * e.sm
		e.g[1] += (tb - e.g[1]) * e.sm
		if harmonic {
			// lows and highs breathe in turn, as in the old brown amps
			lo, hi := e.lp[0].lp(l[i]+spcTiny, e.cx), float32(0)
			hi = l[i] - lo
			l[i] = lo*float32(e.g[0]) + hi*float32(2-d-e.g[0])
			lo = e.lp[1].lp(r[i]+spcTiny, e.cx)
			hi = r[i] - lo
			r[i] = lo*float32(e.g[1]) + hi*float32(2-d-e.g[1])
			continue
		}
		l[i] *= float32(e.g[0])
		r[i] *= float32(e.g[1])
	}
}

func (e *spcTremolo) Tail() float64 { return 0 }

// ---- Auto-pan ----

type spcAutopan struct {
	spcClock
	fs  float64
	p   [6]float64
	set bool
	ph  float64
	cyc int64
	dep spcRamp
	pos float64
	sm  float64
}

func (e *spcAutopan) SetParams(p Params, _ float64) {
	np := [6]float64{p.Get("sync", 11), p.Get("rate", 0.5), p.Get("depth", 0.8), p.Get("shape", 0), p.Get("smooth", 0.2), p.Get("phase", 0)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
	e.dep.to(np[2], 20, e.fs)
	e.sm = spcTC(1+np[4]*np[4]*80, e.fs)
}

func (e *spcAutopan) Process(l, r []float32) {
	was := e.ph
	inc := e.phase(&e.ph, int(e.p[0]), e.p[1], e.fs)
	if e.ph < was-0.5 {
		e.cyc++
	}
	for i := range l {
		t := spcWave(int(e.p[3]), e.ph+e.p[5], e.cyc) * e.dep.next()
		e.ph += inc
		if e.ph >= 1 {
			e.ph--
			e.cyc++
		}
		e.pos += (t - e.pos) * e.sm
		// equal power, unity in the middle
		a := (e.pos + 1) * 0.125
		l[i] *= float32(spcCos(a) * math.Sqrt2)
		r[i] *= float32(spcSin(a) * math.Sqrt2)
	}
}

func (e *spcAutopan) Tail() float64 { return 0 }

// ---- Vibrato ----

type spcVibrato struct {
	spcClock
	fs   float64
	p    [6]float64
	set  bool
	line [2]spcLine
	ph   float64
	cyc  int64
	amp  spcRamp
	fade float64
	env  float64
}

func (e *spcVibrato) SetParams(p Params, _ float64) {
	np := [6]float64{p.Get("sync", 0), p.Get("rate", 5.5), p.Get("depth", 30), p.Get("shape", 0), p.Get("stereo", 0), p.Get("onset", 0)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
}

func (e *spcVibrato) Process(l, r []float32) {
	inc := e.phase(&e.ph, int(e.p[0]), e.p[1], e.fs)
	// peak pitch change of a swept delay is its slope: 2 pi f A for a sine
	slope := math.Exp2(e.p[2]/1200) - 1
	a := slope / (2 * math.Pi * inc)
	if int(e.p[3]) == spcShapeTri {
		a = slope / (4 * inc)
	}
	limit := 0.045 * e.fs
	e.amp.to(math.Min(a, limit), 60, e.fs)
	up := 1.0
	if e.p[5] > 0 {
		up = 1 / (e.p[5] * e.fs)
	}
	for i := range l {
		e.line[0].write(l[i])
		e.line[1].write(r[i])
		pk := math.Max(math.Abs(float64(l[i])), math.Abs(float64(r[i])))
		e.env = math.Max(pk, e.env*0.9999)
		if e.env < 0.003 {
			e.fade = 0
		} else {
			e.fade = math.Min(1, e.fade+up)
		}
		amp := e.amp.next()
		m := amp * e.fade
		x := spcWave(int(e.p[3]), e.ph, e.cyc)
		y := x
		if e.p[4] > 0 {
			y = spcWave(int(e.p[3]), e.ph+0.5*e.p[4], e.cyc)
		}
		e.ph += inc
		if e.ph >= 1 {
			e.ph--
			e.cyc++
		}
		l[i] = float32(e.line[0].cubic(3 + amp + m*x))
		r[i] = float32(e.line[1].cubic(3 + amp + m*y))
	}
}

func (e *spcVibrato) Tail() float64 { return 0.1 }

// ---- Rotary speaker ----

type spcRotary struct {
	fs         float64
	p          [10]float64
	set        bool
	horn, drum spcLine
	ph, pd     float64
	sh, sd     float64 // speeds in Hz
	xl         [4]Biquad
	hp, lp     Biquad
	shade      [2]spcOnePole
	drive, mk  float64
	hl, dl     spcRamp
	started    bool
	body       [2]Biquad
}

func (e *spcRotary) SetParams(p Params, _ float64) {
	np := [10]float64{p.Get("speed", 1), p.Get("drive", 0.2), p.Get("horn", 0.8), p.Get("drum", 0.8), p.Get("distance", 0.4), p.Get("spread", 0.8),
		p.Get("ramp", 1), p.Get("slow", 0.8), p.Get("fast", 6.7), p.Get("crossover", 800)}
	if e.set && np == e.p {
		return
	}
	first := !e.set
	recut := first || np[9] != e.p[9]
	e.p, e.set = np, true
	if recut {
		for i := 0; i < 2; i++ { // fourth-order Linkwitz-Riley split
			e.xl[i].SetRBJ("lp", np[9], 0.7071, 0, e.fs)
			e.xl[2+i].SetRBJ("hp", np[9], 0.7071, 0, e.fs)
		}
	}
	if first {
		e.hp.SetRBJ("lp", 7200, 0.6, 0, e.fs) // the horn driver stops here
		e.lp.SetRBJ("hp", 45, 0.7, 0, e.fs)
		for i := range e.body {
			e.body[i].SetRBJ("peak", 2300, 1.2, 4, e.fs)
		}
	}
	e.drive = 1 + 9*np[1]*np[1]
	e.mk = math.Pow(e.drive, -0.6)
	e.hl.to(np[2], 20, e.fs)
	e.dl.to(np[3], 20, e.fs)
}

func (e *spcRotary) Process(l, r []float32) {
	var th, td float64
	switch int(e.p[0]) {
	case 1:
		th = e.p[7]
	case 2:
		th = e.p[8]
	}
	td = th * 0.86
	if !e.started {
		e.sh, e.sd, e.started = th, td, true
	}
	// the light horn changes speed much faster than the heavy drum
	acc := 1 / math.Max(0.05, e.p[6])
	kh, kd := spcTC(550/acc, e.fs), spcTC(2300/acc, e.fs)
	if th < e.sh {
		kh *= 0.7
	}
	mic := e.p[5] * 0.25 // turns between the two microphones and the front
	near := 1.15 - e.p[4]*0.9
	dop := 0.00052 * e.fs
	for i := range l {
		e.sh += (th - e.sh) * kh
		e.sd += (td - e.sd) * kd
		e.ph += e.sh / e.fs
		if e.ph >= 1 {
			e.ph--
		}
		e.pd -= e.sd / e.fs // the drum turns the other way
		if e.pd < 0 {
			e.pd++
		}
		x := (float64(l[i])+float64(r[i]))*0.5 + spcTiny
		if e.drive > 1.001 { // valve preamp, a little lopsided
			x = (spcTanh(x*e.drive+0.12) - 0.119427) * e.mk * 1.0145
		}
		lo := e.xl[1].Process(e.xl[0].Process(x))
		hi := e.hp.Process(e.xl[3].Process(e.xl[2].Process(x)))
		lo = e.lp.Process(lo)
		e.horn.write(float32(hi))
		e.drum.write(float32(lo))
		hg, dg := e.hl.next(), e.dl.next()
		var out [2]float64
		for c := 0; c < 2; c++ {
			a := mic
			if c == 1 {
				a = -mic
			}
			f := spcCos(e.ph + a) // 1 when the horn faces this microphone
			h := e.horn.cubic(3 + dop*(1.2-f))
			// facing away is quieter and duller
			g := 1 + near*0.42*f
			s := float64(e.shade[c].lp(float32(h), float32(0.62-0.2*f)))
			face := 0.5 + 0.5*f
			h = (h*face + s*(1-face)) * g
			h = e.body[c].Process(h)
			q := spcCos(e.pd + a)
			d := e.drum.cubic(3+dop*0.35*(1.2-q)) * (1 + near*0.22*q)
			out[c] = h*hg*1.05 + d*dg*1.05
		}
		l[i], r[i] = float32(out[0]), float32(out[1])
	}
}

func (e *spcRotary) Tail() float64 { return 0.05 }

// ---- Ring modulator ----

type spcRing struct {
	spcClock
	fs   float64
	p    [8]float64
	set  bool
	ph   [2]float64
	lph  float64
	fr   spcRamp
	tone [2]spcOnePole
	cl   float32
	bias spcRamp
}

func (e *spcRing) SetParams(p Params, _ float64) {
	np := [8]float64{p.Get("freq", 220), p.Get("shape", 0), p.Get("lfoRate", 0.5), p.Get("lfoDepth", 0), p.Get("stereo", 0), p.Get("bias", 0), p.Get("tone", 20000), p.Get("external", 0)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
	e.fr.to(math.Log2(np[0]), 30, e.fs)
	e.bias.to(np[5], 20, e.fs)
	e.cl = float32(spcPole(math.Min(np[6], e.fs*0.47), e.fs))
}

func (e *spcRing) Process(l, r []float32) {
	ext := e.p[7] >= 0.5 && len(e.sideL) >= len(l)
	shape := int(e.p[1])
	for i := range l {
		if i&7 == 0 {
			e.lph = spcFrac(e.lph + e.p[2]*8/e.fs)
		}
		f := math.Exp2(e.fr.next()+e.p[3]*spcSin(e.lph)) / e.fs
		f = math.Min(f, 0.45)
		var c [2]float64
		if ext {
			c = [2]float64{float64(e.sideL[i]) * 1.5, float64(e.sideR[i]) * 1.5}
		} else {
			for k := range c {
				fk := f
				if k == 1 {
					fk *= 1 + 0.06*e.p[4]
				}
				t := e.ph[k]
				switch shape {
				case 0:
					c[k] = spcSin(t)
				case 1:
					c[k] = spcWave(spcShapeTri, t, 0)
				default:
					sq := 1.0
					if t >= 0.5 {
						sq = -1
					}
					c[k] = sq + polyBLEP(t, fk) - polyBLEP(spcFrac(t+0.5), fk)
				}
				if t += fk; t >= 1 {
					t--
				}
				e.ph[k] = t
			}
		}
		// bias turns ring modulation into amplitude modulation
		b := e.bias.next()
		g := 1 / (1 + 0.5*b)
		l[i] = e.tone[0].lp(l[i]*float32((c[0]+b)*g)+spcTiny, e.cl)
		r[i] = e.tone[1].lp(r[i]*float32((c[1]+b)*g)+spcTiny, e.cl)
	}
}

func (e *spcRing) Tail() float64 { return 0.01 }

// ---- Frequency shifter ----

// spcHilbert splits a signal into two copies 90 degrees apart with two chains
// of all-passes (after Niemitalo). Good from 20 Hz to near Nyquist.
type spcHilbert struct {
	x, y [2][4][2]float64
	d    float64
}

var spcHilbertC = func() (c [2][4]float64) {
	c = [2][4]float64{{0.6923878, 0.9360654322959, 0.9882295226860, 0.9987488452737}, {0.4021921162426, 0.8561710882420, 0.9722909545651, 0.9952884791278}}
	for i := range c {
		for j := range c[i] {
			c[i][j] *= c[i][j]
		}
	}
	return
}()

func (h *spcHilbert) tick(in float64) (re, im float64) {
	var out [2]float64
	for p := 0; p < 2; p++ {
		v := in
		for s := 0; s < 4; s++ {
			x, y := &h.x[p][s], &h.y[p][s]
			o := spcHilbertC[p][s]*(v+y[1]) - x[1]
			x[1], x[0] = x[0], v
			y[1], y[0] = y[0], o
			v = o
		}
		out[p] = v
	}
	re, h.d = h.d, out[0]
	return re, out[1]
}

type spcFreqShift struct {
	spcClock
	fs   float64
	p    [8]float64
	set  bool
	h    [2]spcHilbert
	ph   [2]float64
	lph  float64
	f    spcRamp
	line [2]spcLine
	fb   spcRamp
	time spcRamp
	last [2]float64
}

func (e *spcFreqShift) SetParams(p Params, _ float64) {
	np := [8]float64{p.Get("shift", 5), p.Get("range", 1), p.Get("mode", 0), p.Get("feedback", 0), p.Get("delay", 10), p.Get("lfoRate", 0.2), p.Get("lfoDepth", 0), p.Get("sync", 0)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
	e.f.to(np[0]*[3]float64{0.1, 1, 10}[int(np[1])], 40, e.fs)
	e.fb.to(np[3], 20, e.fs)
	e.time.to(np[4]/1000*e.fs, 60, e.fs)
}

func (e *spcFreqShift) Process(l, r []float32) {
	inc := e.phase(&e.lph, int(e.p[7]), e.p[5], e.fs)
	mode := int(e.p[2])
	for i := range l {
		e.lph += inc
		if e.lph >= 1 {
			e.lph--
		}
		f := (e.f.next() * (1 + e.p[6]*spcSin(e.lph))) / e.fs
		fb, t := e.fb.next(), e.time.next()
		in := [2]float32{l[i], r[i]}
		for c := range in {
			fc := f
			if mode == 1 && c == 1 { // opposite directions left and right
				fc = -f
			}
			e.ph[c] = spcFrac(e.ph[c] + fc)
			x := float64(in[c]) + spcTiny
			if fb != 0 {
				x += float64(spcSoft(float32(e.line[c].cubic(t+2) * fb)))
			}
			re, im := e.h[c].tick(x)
			s, k := spcSin(e.ph[c]), spcCos(e.ph[c])
			y := re*k + im*s
			if mode == 2 { // both sidebands
				y = re * k * math.Sqrt2
			}
			e.line[c].write(float32(y))
			in[c] = float32(y)
		}
		l[i], r[i] = in[0], in[1]
	}
}

func (e *spcFreqShift) Tail() float64 { return spcDecayTail(e.p[4]/1000+0.02, e.p[3]) }

// ---- Through-zero flanger ----

type spcFlanger struct {
	spcClock
	fs   float64
	p    [10]float64
	set  bool
	line [2]spcLine
	ph   float64
	cyc  int64
	dep  spcRamp
	man  spcRamp
	fb   spcRamp
	last [2]float32
	lat  int
	dc   [2]spcOnePole
	hc   float32
	dry  [2]spcLine
	wmix spcRamp
}

func (e *spcFlanger) SetParams(p Params, _ float64) {
	np := [10]float64{p.Get("sync", 0), p.Get("rate", 0.15), p.Get("depth", 0.8), p.Get("delay", 3), p.Get("feedback", 0.2), p.Get("zero", 1), p.Get("invert", 0), p.Get("stereo", 0.1), p.Get("blend", 1), p.Get("shape", 0)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
	e.dep.to(np[2], 40, e.fs)
	e.man.to(np[3]/1000*e.fs, 60, e.fs)
	e.fb.to(np[4], 20, e.fs)
	b := np[8]
	if np[6] >= 0.5 {
		b = -b
	}
	e.wmix.to(b, 20, e.fs)
	e.lat = 0
	if np[5] >= 0.5 {
		e.lat = int(spcTZ * e.fs)
	}
	e.hc = float32(spcPole(20, e.fs))
}

const spcTZ = 0.005 // the straight path is this late, so the sweep can pass it

func (e *spcFlanger) Process(l, r []float32) {
	inc := e.phase(&e.ph, int(e.p[0]), e.p[1], e.fs)
	shape := spcShapeSine
	if e.p[9] >= 0.5 {
		shape = spcShapeTri
	}
	off := 0.0
	if e.p[5] >= 0.5 {
		off = math.Floor(spcTZ * e.fs)
	}
	for i := range l {
		d, man := e.dep.next(), e.man.next()
		in := [2]float32{l[i], r[i]}
		fb, w := float32(e.fb.next()), float32(e.wmix.next())
		for c := range in {
			m := spcWave(shape, e.ph+0.5*e.p[7]*float64(c), 0)
			// with through-zero the wet head swings to both sides of the dry one
			t := man*(1+d*m) + 2
			if off > 0 {
				t = off + man*d*m
			}
			x := in[c] + spcSoft(e.last[c]*fb)
			e.line[c].write(x)
			y := float32(e.line[c].cubic(math.Max(2, t)))
			e.last[c] = y - e.dc[c].lp(y+spcTiny, e.hc)
			dry := in[c]
			if off > 0 {
				e.dry[c].write(in[c])
				dry = e.dry[c].at(int(off))
			}
			in[c] = (dry + y*w) * (1 / (1 + 0.6*max(w, -w)))
		}
		l[i], r[i] = in[0], in[1]
		e.ph += inc
		if e.ph >= 1 {
			e.ph--
		}
	}
}

func (e *spcFlanger) Latency() int  { return max(0, e.lat-1) }
func (e *spcFlanger) Tail() float64 { return spcDecayTail(0.012, e.p[4]) }

func init() {
	pair := func(fs, secs float64) [2]spcLine {
		return [2]spcLine{spcMakeLine(int(fs * secs)), spcMakeLine(int(fs * secs))}
	}
	RegisterEffect("ensemble", func(fs float64, _ uint64) Effect { return &spcEnsemble{fs: fs, line: pair(fs, 0.03)} })
	RegisterEffect("dimension", func(fs float64, _ uint64) Effect { return &spcDimension{fs: fs, line: pair(fs, 0.03)} })
	RegisterEffect("univibe", func(fs float64, _ uint64) Effect { return &spcVibe{fs: fs} })
	RegisterEffect("tremolo", func(fs float64, _ uint64) Effect { return &spcTremolo{fs: fs} })
	RegisterEffect("autopan", func(fs float64, _ uint64) Effect { return &spcAutopan{fs: fs} })
	RegisterEffect("vibrato", func(fs float64, _ uint64) Effect { return &spcVibrato{fs: fs, line: pair(fs, 0.12)} })
	RegisterEffect("rotary", func(fs float64, _ uint64) Effect {
		return &spcRotary{fs: fs, horn: spcMakeLine(int(fs * 0.01)), drum: spcMakeLine(int(fs * 0.01))}
	})
	RegisterEffect("ringmod", func(fs float64, _ uint64) Effect { return &spcRing{fs: fs} })
	RegisterEffect("freqshift", func(fs float64, _ uint64) Effect { return &spcFreqShift{fs: fs, line: pair(fs, 0.55)} })
	RegisterEffect("flanger", func(fs float64, _ uint64) Effect {
		return &spcFlanger{fs: fs, line: pair(fs, 0.04), dry: pair(fs, 0.01)}
	})
}
