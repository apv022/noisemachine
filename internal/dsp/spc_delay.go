package dsp

import "math"

// spcTone is a band-limited feedback path: low cut, high cut, soft limit.
type spcTone struct {
	lp, hp [2]spcOnePole
	cl, ch float32
}

func (t *spcTone) set(lo, hi, fs float64) {
	t.ch, t.cl = float32(spcPole(lo, fs)), float32(spcPole(math.Min(hi, fs*0.45), fs))
}

func (t *spcTone) tick(c int, x float32) float32 {
	x = t.lp[c].lp(x, t.cl)
	return x - t.hp[c].lp(x+spcTiny, t.ch)
}

func spcSoft(x float32) float32 {
	if x > 3 {
		return 1
	}
	if x < -3 {
		return -1
	}
	return x * (27 + x*x) / (27 + 9*x*x)
}

// spcDecayTail is how long repeats spaced t seconds apart stay audible.
func spcDecayTail(t, fb float64) float64 {
	fb = math.Abs(fb)
	if fb < 0.001 {
		return t + 0.05
	}
	return math.Min(40, t+t*math.Log(0.0005)/math.Log(math.Min(fb, 0.99)))
}

const spcMaxDelay = 8.2 // seconds

// ---- Multitap ----

type spcMultitap struct {
	spcClock
	fs     float64
	p      [10]float64
	set    bool
	line   [2]spcLine
	at     [16]spcRamp
	gl, gr [16]spcRamp
	n      int
	lvl    []float64 // drawn levels
	pan    []float64
	tone   [2]spcTone
	step   float64
	fb     float32
	lastBP float64
	dark   [2]spcOnePole
}

func (e *spcMultitap) SetData(d map[string][]float64) { e.lvl, e.pan = d["levels"], d["pans"] }

func (e *spcMultitap) SetContext(c *Context) {
	e.spcClock.SetContext(c)
	if e.set && c.Tempo != e.lastBP {
		e.layout()
	}
}

func (e *spcMultitap) SetParams(p Params, tempo float64) {
	np := [10]float64{p.Get("sync", 6), p.Get("time", 200), p.Get("taps", 6), p.Get("shape", 0), p.Get("spread", 0.7), p.Get("swing", 0),
		p.Get("feedback", 0.2), p.Get("tone", 7000), p.Get("lowcut", 80), p.Get("skew", 0)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
	if e.tempo == 0 {
		e.tempo = tempo
	}
	e.fb = float32(np[6])
	for c := range e.tone {
		e.tone[c].set(np[8], np[7], e.fs)
	}
	e.layout()
}

func (e *spcMultitap) layout() {
	e.lastBP = e.tempo
	e.n = int(e.p[2])
	e.step = clamp(e.secs(int(e.p[0]), e.p[1]/1000), 0.001, spcMaxDelay/float64(e.n))
	var pw float64
	lv := [16]float64{}
	for i := 0; i < e.n; i++ {
		x := float64(i) / math.Max(1, float64(e.n-1))
		g := 1.0
		switch int(e.p[3]) {
		case 0: // fade out
			g = math.Pow(10, -x*0.9)
		case 1: // fade in
			g = math.Pow(10, -(1-x)*0.9)
		case 2: // even
		case 3: // swell and fall
			g = 0.12 + 0.88*math.Sin(math.Pi*(x*0.86+0.07))
		case 4: // accent every third
			if i%3 != 2 {
				g = 0.4
			}
		case 5: // drawn
			g = 0
			if i < len(e.lvl) {
				g = clamp(e.lvl[i], 0, 1)
			}
		}
		lv[i] = g
		pw += g * g
	}
	norm := 1 / math.Sqrt(math.Max(pw, 0.5))
	for i := range e.at {
		pos := float64(i + 1)
		if i&1 == 0 && i+1 < e.n { // taps 1, 3, 5 land late with swing
			pos += e.p[5] * 0.33
		}
		pos *= 1 + e.p[9]*0.5*(float64(i)/16-0.5)
		e.at[i].to(clamp(pos*e.step, 0.0005, spcMaxDelay)*e.fs, 90, e.fs)
		pan := e.p[4]
		if i&1 == 1 {
			pan = -pan
		}
		if int(e.p[3]) == 5 && i < len(e.pan) {
			pan = clamp(e.pan[i], -1, 1)
		}
		a := (pan + 1) * math.Pi / 4
		e.gl[i].to(lv[i]*norm*math.Cos(a)*math.Sqrt2, 20, e.fs)
		e.gr[i].to(lv[i]*norm*math.Sin(a)*math.Sqrt2, 20, e.fs)
	}
}

func (e *spcMultitap) Process(l, r []float32) {
	n := float32(len(l))
	type tap struct{ t, dt, a, da, b, db float32 }
	var ts [16]tap
	k := 0
	for i := range e.at {
		x := tap{t: float32(e.at[i].v), a: float32(e.gl[i].v), b: float32(e.gr[i].v)}
		x.dt = (float32(e.at[i].skip(len(l))) - x.t) / n
		x.da = (float32(e.gl[i].skip(len(l))) - x.a) / n
		x.db = (float32(e.gr[i].skip(len(l))) - x.b) / n
		if i < e.n || x.a > 1e-4 || x.b > 1e-4 {
			ts[k] = x
			k++
		}
	}
	last := ts[max(0, e.n-1)]
	for i := range l {
		var a, b float32
		for j := range ts[:k] {
			t := &ts[j]
			// both sides of the input are heard in every tap
			y := (e.line[0].lin(t.t) + e.line[1].lin(t.t)) * 0.5
			a += y * t.a
			b += y * t.b
			t.t += t.dt
			t.a += t.da
			t.b += t.db
		}
		f0 := e.tone[0].tick(0, e.line[0].lin(last.t))
		f1 := e.tone[0].tick(1, e.line[1].lin(last.t))
		last.t += last.dt
		e.line[0].write(l[i] + spcSoft(f0*e.fb))
		e.line[1].write(r[i] + spcSoft(f1*e.fb))
		l[i] = e.tone[1].tick(0, a)
		r[i] = e.tone[1].tick(1, b)
	}
}

func (e *spcMultitap) Tail() float64 {
	return spcDecayTail(e.step*float64(e.n), e.p[6]) + e.step*float64(e.n)
}
func (e *spcMultitap) WetOnly() {}

// ---- Reverse delay ----

// spcRevDelay plays overlapping chunks of the recent past backwards.
type spcRevDelay struct {
	spcClock
	fs        float64
	p         [7]float64
	set       bool
	line      [2]spcLine
	pos       int
	win       int // chunk length now playing
	tone      spcTone
	head      [2]spcRevHead
	fb        spcRamp
	sm, cross float64
}

type spcRevHead struct {
	pos, n int
	on     bool
}

func (e *spcRevDelay) SetParams(p Params, tempo float64) {
	np := [7]float64{p.Get("sync", 9), p.Get("time", 500), p.Get("feedback", 0.3), p.Get("smooth", 0.3), p.Get("tone", 9000), p.Get("lowcut", 60), p.Get("cross", 0)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
	if e.tempo == 0 {
		e.tempo = tempo
	}
	e.fb.to(np[2], 20, e.fs)
	e.tone.set(np[5], np[4], e.fs)
	e.sm = 0.02 + 0.48*np[3]
	e.cross = np[6]
}

func (e *spcRevDelay) length() int {
	return max(64, int(clamp(e.secs(int(e.p[0]), e.p[1]/1000), 0.01, 4)*e.fs))
}

func (h *spcRevHead) tick(lines *[2]spcLine, sm float64) (float32, float32) {
	if !h.on {
		return 0, 0
	}
	x := float64(h.pos) / float64(h.n)
	// newest sound first, running back; the read point falls behind twice as fast
	at := 1 + 2*h.pos
	g := 1.0
	if x < sm {
		g = spcSin(x / sm * 0.25)
	} else if x > 1 {
		y := (x - 1) / sm
		if y >= 1 {
			h.on = false
			return 0, 0
		}
		g = spcCos(y * 0.25)
	}
	h.pos++
	return lines[0].at(at) * float32(g), lines[1].at(at) * float32(g)
}

func (e *spcRevDelay) Process(l, r []float32) {
	if e.playing && e.p[0] > 0 && e.win > 0 {
		// keep chunks on the beat grid
		b := spcBeats[int(e.p[0])]
		e.pos = int(spcFrac(e.beat/b) * float64(e.win))
	}
	for i := range l {
		if e.win == 0 || e.pos >= e.win || (e.pos == 0 && !e.head[0].on && !e.head[1].on) {
			e.win, e.pos = e.length(), 0
			k := 0
			if e.head[0].on && e.head[0].pos < e.head[0].n/2 || (e.head[0].on && !e.head[1].on) {
				k = 1
			}
			e.head[k] = spcRevHead{n: e.win, on: true}
			if o := &e.head[1-k]; o.on {
				o.n = max(1, o.pos) // start its fade-out now
			}
		}
		e.pos++
		a0, b0 := e.head[0].tick(&e.line, e.sm)
		a1, b1 := e.head[1].tick(&e.line, e.sm)
		a, b := e.tone.tick(0, a0+a1), e.tone.tick(1, b0+b1)
		fb := float32(e.fb.next())
		x := float32(e.cross)
		e.line[0].write(l[i] + spcSoft((a*(1-x)+b*x)*fb))
		e.line[1].write(r[i] + spcSoft((b*(1-x)+a*x)*fb))
		l[i], r[i] = a, b
	}
}

func (e *spcRevDelay) Tail() float64 { return spcDecayTail(2*float64(e.length())/e.fs, e.p[2]) }
func (e *spcRevDelay) WetOnly()      {}

// ---- Ducking delay ----

type spcDuckDelay struct {
	spcClock
	fs           float64
	p            [11]float64
	set          bool
	line         [2]spcLine
	tl, tr       spcRamp
	tone         spcTone
	fb           spcRamp
	env, duck    float64
	thr, amt     float64
	att, rel, ek float64
	mode         int
	w            spcRamp
	gr           float64
}

func (e *spcDuckDelay) SetParams(p Params, tempo float64) {
	np := [11]float64{p.Get("sync", 9), p.Get("time", 400), p.Get("syncR", 7), p.Get("feedback", 0.35), p.Get("duck", 0.7), p.Get("threshold", -30),
		p.Get("release", 350), p.Get("tone", 6000), p.Get("lowcut", 150), p.Get("mode", 0), p.Get("width", 1)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
	if e.tempo == 0 {
		e.tempo = tempo
	}
	e.fb.to(np[3], 20, e.fs)
	e.amt = np[4]
	e.thr = DBToGain(np[5])
	e.att, e.rel, e.ek = spcTC(8, e.fs), spcTC(np[6], e.fs), spcTC(60, e.fs)
	e.tone.set(np[8], np[7], e.fs)
	e.mode = int(np[9])
	e.w.to(np[10], 20, e.fs)
	e.times()
}

func (e *spcDuckDelay) times() (float64, float64) {
	a := clamp(e.secs(int(e.p[0]), e.p[1]/1000), 0.001, spcMaxDelay)
	b := a
	if e.mode == 2 {
		b = clamp(e.secs(int(e.p[2]), e.p[1]/1000*0.75), 0.001, spcMaxDelay)
	}
	e.tl.to(a*e.fs, 80, e.fs)
	e.tr.to(b*e.fs, 80, e.fs)
	return a, b
}

func (e *spcDuckDelay) Process(l, r []float32) {
	e.times()
	for i := range l {
		pk := math.Max(math.Abs(float64(l[i])), math.Abs(float64(r[i])))
		if pk > e.env {
			e.env = pk
		} else {
			e.env += (pk - e.env) * e.ek
		}
		// how far the input is above the threshold, up to 12 dB, sets the dip
		t := 0.0
		if e.env > e.thr {
			t = clamp(math.Log2(e.env/e.thr)*0.5+0.35, 0, 1)
		}
		if t > e.duck {
			e.duck += (t - e.duck) * e.att
		} else {
			e.duck += (t - e.duck) * e.rel
		}
		g := float32(1 - e.amt*e.duck)
		a := e.tone.tick(0, e.line[0].lin(float32(e.tl.next())))
		b := e.tone.tick(1, e.line[1].lin(float32(e.tr.next())))
		fb := float32(e.fb.next())
		switch e.mode {
		case 1: // ping-pong
			e.line[0].write((l[i]+r[i])*0.5 + spcSoft(b*fb))
			e.line[1].write(spcSoft(a) + spcTiny)
		default:
			e.line[0].write(l[i] + spcSoft(a*fb))
			e.line[1].write(r[i] + spcSoft(b*fb))
		}
		l[i], r[i] = spcWidth(a*g, b*g, float32(e.w.next()))
	}
	e.gr = -20 * math.Log10(math.Max(1e-4, 1-e.amt*e.duck))
}

func (e *spcDuckDelay) Tail() float64 {
	a, b := e.times()
	return spcDecayTail(math.Max(a, b)*float64(1+e.mode&1), e.p[3])
}
func (e *spcDuckDelay) WetOnly()                   {}
func (e *spcDuckDelay) Report() map[string]float64 { return map[string]float64{"gr": e.gr} }

// ---- Dub delay ----

// spcDub is a delay whose repeats run through a moving resonant filter and
// a saturator. Feedback above one is allowed and held by the saturator.
type spcDub struct {
	spcClock
	fs     float64
	p      [13]float64
	set    bool
	line   [2]spcLine
	time   spcRamp
	svf    [2]SVF
	co     [2]SVFCoef
	ph     float64
	fb, in spcRamp
	hp     [2]spcOnePole
	hc     float32
	g      float32
	wph    float64
	cnt    int
}

func (e *spcDub) SetParams(p Params, tempo float64) {
	np := [13]float64{p.Get("sync", 7), p.Get("time", 375), p.Get("feedback", 0.6), p.Get("type", 0), p.Get("cutoff", 1800), p.Get("resonance", 0.4),
		p.Get("lfoRate", 0.2), p.Get("lfoDepth", 1), p.Get("drive", 0.4), p.Get("wow", 0.2), p.Get("pingpong", 0), p.Get("send", 1), p.Get("lowcut", 90)}
	if e.set && np == e.p {
		return
	}
	e.p, e.set = np, true
	if e.tempo == 0 {
		e.tempo = tempo
	}
	e.fb.to(np[2], 20, e.fs)
	e.in.to(np[11], 10, e.fs)
	e.g = float32(1 + 3*np[8])
	e.hc = float32(spcPole(np[12], e.fs))
	if e.co[0].k == 0 {
		e.filters()
	}
}

func (e *spcDub) filters() {
	for c := range e.co {
		oct := e.p[7] * spcSin(e.ph+0.25*float64(c))
		e.co[c] = NewSVFCoef(clamp(e.p[4]*math.Exp2(oct), 30, 16000), e.p[5]*0.92, e.fs)
	}
}

func (e *spcDub) Process(l, r []float32) {
	e.time.to(clamp(e.secs(int(e.p[0]), e.p[1]/1000), 0.001, spcMaxDelay)*e.fs, 120, e.fs)
	mode := [3]int{1, 3, 2}[int(e.p[3])]
	ping := e.p[10] >= 0.5
	for i := range l {
		if e.cnt&15 == 0 {
			e.ph = spcFrac(e.ph + e.p[6]*16/e.fs)
			e.filters()
		}
		e.cnt++
		e.wph += 0.6 / e.fs
		if e.wph >= 1 {
			e.wph--
		}
		t := e.time.next() + e.p[9]*0.0022*e.fs*(1+spcSin(e.wph)) + 2
		a, b := e.line[0].cubic(t), e.line[1].cubic(t)
		a = e.svf[0].Process(a, e.co[0], mode)
		b = e.svf[1].Process(b, e.co[1], mode)
		if mode == 3 { // even level at the centre
			a, b = a*e.co[0].k, b*e.co[1].k
		}
		x, y := float32(a), float32(b)
		x -= e.hp[0].lp(x+spcTiny, e.hc)
		y -= e.hp[1].lp(y+spcTiny, e.hc)
		x, y = spcSoft(x*e.g)/e.g, spcSoft(y*e.g)/e.g
		s, fb := float32(e.in.next()), float32(e.fb.next())
		if ping {
			e.line[0].write((l[i]+r[i])*0.5*s + y*fb)
			e.line[1].write(x * fb)
		} else {
			e.line[0].write(l[i]*s + x*fb)
			e.line[1].write(r[i]*s + y*fb)
		}
		l[i], r[i] = x, y
	}
}

func (e *spcDub) Tail() float64 {
	return spcDecayTail(clamp(e.secs(int(e.p[0]), e.p[1]/1000), 0.001, spcMaxDelay), e.p[2])
}
func (e *spcDub) WetOnly() {}

func init() {
	two := func(fs float64) [2]spcLine {
		n := int(fs * (spcMaxDelay + 0.1))
		return [2]spcLine{spcMakeLine(n), spcMakeLine(n)}
	}
	RegisterEffect("multitap", func(fs float64, _ uint64) Effect { return &spcMultitap{fs: fs, line: two(fs)} })
	RegisterEffect("revdelay", func(fs float64, _ uint64) Effect { return &spcRevDelay{fs: fs, line: two(fs)} })
	RegisterEffect("duckdelay", func(fs float64, _ uint64) Effect { return &spcDuckDelay{fs: fs, line: two(fs)} })
	RegisterEffect("dubdelay", func(fs float64, _ uint64) Effect { return &spcDub{fs: fs, line: two(fs)} })
}
