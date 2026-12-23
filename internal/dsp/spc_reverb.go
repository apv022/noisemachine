package dsp

import "math"

// Reverbs. Hall, shimmer, gated and freeze share a 16-line feedback delay
// network; room and plate have their own structures.

const spcCtl = 16 // samples between control updates inside a block

// spcTank is a 16-line FDN with three-band decay and slow modulation.
type spcTank struct {
	fs         float64
	line       [16]spcLine
	cur, want  [16]float32 // line lengths in samples
	x          [16][16]float32
	a, b       [16]float32
	lo, hi     [16]float32
	gm, gl, gh [16]float32
	cl, ch     float32
	ph         [4]float64
	spin       float64
	depth      spcRamp // samples
	level      spcRamp
	hold       bool
	gliding    bool
	key        [6]float64
	dif        [2][4]spcLine
	difLen     [2][4]int
	difG       float32
}

var spcTankMs = [16]float64{29.3, 31.9, 34.7, 37.1, 41.3, 43.9, 47.3, 51.1, 54.7, 58.3, 62.9, 67.3, 71.9, 78.1, 85.3, 93.7}
var spcDifMs = [2][4]float64{{4.77, 3.6, 12.73, 9.31}, {4.93, 3.41, 12.31, 9.67}}

func newSpcTank(fs float64) *spcTank {
	t := &spcTank{fs: fs, ph: [4]float64{0, 0.25, 0.5, 0.75}}
	for i := range t.line {
		t.line[i] = spcMakeLine(int(spcTankMs[i]/1000*fs*1.75) + 700)
	}
	for c := range t.dif {
		for i := range t.dif[c] {
			t.dif[c][i] = spcMakeLine(int(spcDifMs[c][i] / 1000 * fs * 1.6))
		}
	}
	return t
}

// set configures the tank. scale stretches the lines, rt is the mid decay in
// seconds, lm and hm multiply it below xl and above xh Hz.
func (t *spcTank) set(scale, rt, lm, hm, xl, xh float64, first bool) {
	k := [6]float64{scale, rt, lm, hm, xl, xh}
	if k == t.key && !first {
		return
	}
	t.key = k
	t.cl, t.ch = float32(spcPole(xl, t.fs)), float32(spcPole(math.Min(xh, t.fs*0.45), t.fs))
	var sum float64
	for i := range t.want {
		n := math.Round(spcTankMs[i] / 1000 * t.fs * scale)
		t.want[i] = float32(n)
		if first {
			t.cur[i] = t.want[i]
		} else if t.cur[i] != t.want[i] {
			t.gliding = true
		}
		g := func(m float64) float64 { return math.Pow(10, -3*n/(rt*m*t.fs)) }
		gm := g(1)
		t.gm[i], t.gl[i], t.gh[i] = float32(gm), float32(g(lm)-gm), float32(g(hm)-gm)
		sum += gm * gm
	}
	// part-way level compensation so long decays are not much louder
	t.level.to(0.95*math.Pow(1-sum/16, 0.32), 30, t.fs)
}

func (t *spcTank) diffusion(d, scale float64) {
	t.difG = float32(0.78 * d)
	for c := range t.dif {
		for i := range t.dif[c] {
			t.difLen[c][i] = max(1, int(spcDifMs[c][i]/1000*t.fs*(0.6+0.4*scale)))
		}
	}
}

// process feeds il, ir into the network and writes the tail to ol, or. The
// buffers may be the same.
func (t *spcTank) process(il, ir, ol, or []float32) {
	for i := 0; i < len(il); i += spcCtl {
		j := min(i+spcCtl, len(il))
		t.chunk(il[i:j], ir[i:j], ol[i:j], or[i:j])
	}
}

func (t *spcTank) chunk(il, ir, ol, or []float32) {
	n := len(il)
	inv := 1 / float32(n)
	depth := t.depth.skip(n)
	var ms, me [4]float64
	for k := range ms {
		a := t.ph[k]
		b := spcFrac(a + t.spin*(1+0.23*float64(k))*float64(n)/t.fs)
		t.ph[k] = b
		ms[k], me[k] = depth*(1+spcSin(a)), depth*(1+spcSin(b))
	}
	var step [16]float32
	if t.gliding {
		any := false
		for k := range t.cur {
			if d := t.want[k] - t.cur[k]; d != 0 {
				any = true
				lim := 0.12 * float32(n)
				d = max(-lim, min(lim, d))
				step[k] = d * inv
			}
		}
		t.gliding = any
	}
	lvl := float32(t.level.skip(n)) * 0.5
	// every line is longer than a chunk, so whole runs are read, then mixed,
	// then written
	x := &t.x
	for k := range x {
		l, v := &t.line[k], x[k][:n]
		switch q := spcModLine[k]; {
		case t.gliding:
			c := t.cur[k]
			for i := range v {
				v[i] = l.lin(c + 1 - float32(i))
				c += step[k]
			}
			t.cur[k] = c
		case q >= 0 && depth > 0.01:
			p, d := float64(t.cur[k])+ms[q], (me[q]-ms[q])*float64(inv)-1
			for i := range v {
				v[i] = float32(l.cubic(p))
				p += d
			}
		default:
			l.read(v, int(t.cur[k]))
		}
		if !t.hold {
			lo, hi, cl, ch, gm, gl, gh := t.lo[k], t.hi[k], t.cl, t.ch, t.gm[k], t.gl[k], t.gh[k]
			for i, y := range v {
				lo = y + (lo-y)*cl
				hi = y + (hi-y)*ch
				v[i] = y*gm + lo*gl + (y-hi)*gh
			}
			t.lo[k], t.hi[k] = lo, hi
		}
	}
	for i := 0; i < n; i++ {
		a, b := il[i]+spcTiny, ir[i]+spcTiny
		if t.difG > 0 {
			for k := 0; k < 4; k++ {
				a = t.dif[0][k].allpass(a, -t.difG, t.difLen[0][k])
				b = t.dif[1][k].allpass(b, -t.difG, t.difLen[1][k])
			}
		}
		if t.hold {
			a, b = 0, 0
		}
		t.a[i], t.b[i] = a, b
	}
	spcFDNOut(x, ol, or, lvl)
	for i := 0; i < 16; i += 4 {
		spcHad4(&x[i], &x[i+1], &x[i+2], &x[i+3], 1)
	}
	for i := 0; i < 4; i++ {
		spcHad4(&x[i], &x[i+4], &x[i+8], &x[i+12], 0.25)
	}
	for k := range x {
		in, g := &t.a, spcFeed[k]
		if (k^k>>3)&1 == 1 {
			in = &t.b
		}
		v := x[k][:n]
		for i := range v {
			v[i] += in[i&15] * g
		}
		t.line[k].push(v)
	}
	if t.gliding {
		for k := range t.cur {
			if d := t.want[k] - t.cur[k]; d < 0.13 && d > -0.13 {
				t.cur[k] = t.want[k]
			}
		}
	}
}

var spcFeed = [16]float32{1, 1, -1, 1, 1, -1, -1, -1, 1, 1, -1, -1, 1, -1, 1, 1}

// lines 2, 7, 11 and 14 are modulated, the rest stay on whole samples
var spcModLine = [16]int{-1, -1, 0, -1, -1, -1, -1, 1, -1, -1, -1, 2, -1, -1, 3, -1}

func spcFDNOut(x *[16][16]float32, ol, or []float32, g float32) {
	or = or[:len(ol)]
	for i := range ol {
		j := i & 15
		ol[i] = (x[0][j] - x[2][j] + x[4][j] - x[6][j] + x[9][j] - x[11][j] + x[13][j] - x[15][j]) * g
		or[i] = (x[1][j] - x[3][j] + x[5][j] - x[7][j] + x[8][j] - x[10][j] + x[12][j] - x[14][j]) * g
	}
}

func spcHad4(p, q, r, s *[16]float32, g float32) {
	for i := range p {
		a, b, c, d := p[i], q[i], r[i], s[i]
		a, b, c, d = a+b, a-b, c+d, c-d
		p[i], q[i], r[i], s[i] = (a+c)*g, (b+d)*g, (a-c)*g, (b-d)*g
	}
}

// spcEarly plays the first reflections of a shoebox room.
type spcEarly struct {
	fs      float64
	in      [2]spcLine
	taps    []spcImage
	cur     [2]spcTapSet // left ear, right ear
	old     [2]spcTapSet
	fade    int
	fadeLen int
	key     [3]float64
	lp      [2]float32
	cd      float32
}

type spcTapSet struct {
	n    int
	at   [24]int32
	gain [24]float32
	side [24]uint8
}

var spcEarlyRooms = [8]struct{ w, d, h, refl float64 }{
	{1, 1.3, 0.75, 0.72},  // small room
	{1.3, 1.6, 0.8, 0.8},  // live room
	{1.5, 2.6, 1.05, 0.8}, // hall
	{2.2, 1.1, 1.2, 0.85}, // stage
	{0.5, 4, 0.55, 0.88},  // corridor
	{0.9, 0.95, 1.6, .9},  // stairwell
	{1.6, 2, 0.7, 0.94},   // garage
	{1.7, 5, 2, 0.92},     // cathedral
}

func newSpcEarly(fs float64) *spcEarly {
	return &spcEarly{fs: fs, in: [2]spcLine{spcMakeLine(int(fs * 0.45)), spcMakeLine(int(fs * 0.45))}, fadeLen: int(fs * 0.03)}
}

// set picks a room shape; size is its width scale in metres.
func (e *spcEarly) set(room int, size, damp float64, first bool) {
	e.cd = float32(spcPole(math.Min(damp, e.fs*0.45), e.fs))
	k := [3]float64{float64(room), size}
	if k == e.key && !first {
		return
	}
	e.key = k
	if !first {
		e.old, e.fade = e.cur, e.fadeLen
	}
	taps := spcEarlyTaps[room] // at 1 m scale; only the delays scale
	e.cur = [2]spcTapSet{}
	for i, im := range taps {
		ear := i & 1
		s := &e.cur[ear]
		if s.n >= len(s.at) {
			continue
		}
		t := im.t * size * e.fs
		if ear == 1 {
			t += 0.00031 * e.fs // ears are not in the same place
		}
		if int(t)+1 >= len(e.in[0].b) {
			continue
		}
		g := im.gain
		if (i/2)%3 == 1 {
			g = -g
		}
		s.at[s.n], s.gain[s.n] = int32(max(1, t)), float32(g)
		if im.pan > 0 {
			s.side[s.n] = 1
		}
		s.n++
	}
	for ear := range e.cur {
		var p float64
		s := &e.cur[ear]
		for i := 0; i < s.n; i++ {
			p += float64(s.gain[i] * s.gain[i])
		}
		for i := 0; i < s.n; i++ {
			s.gain[i] *= float32(1 / math.Sqrt(p+1e-9))
		}
	}
}

var spcEarlyTaps = func() (out [8][]spcImage) {
	for i, r := range spcEarlyRooms {
		t := spcImages(r.w, r.d, r.h, r.refl, 3)
		out[i] = t[:min(48, len(t))]
	}
	return
}()

func (s *spcTapSet) read(in *[2]spcLine) float32 {
	var y float32
	m := len(in[0].b) - 1
	w := in[0].w
	for i := 0; i < s.n && i < len(s.at); i++ {
		y += in[s.side[i]&1].b[(w-int(s.at[i]))&m] * s.gain[i]
	}
	return y
}

func (e *spcEarly) tick(l, r float32) (float32, float32) {
	e.in[0].write(l)
	e.in[1].write(r)
	a, b := e.cur[0].read(&e.in), e.cur[1].read(&e.in)
	if e.fade > 0 {
		g := float32(e.fade) / float32(e.fadeLen)
		e.fade--
		a += (e.old[0].read(&e.in) - a) * g
		b += (e.old[1].read(&e.in) - b) * g
	}
	e.lp[0] = a + (e.lp[0]-a)*e.cd + spcTiny
	e.lp[1] = b + (e.lp[1]-b)*e.cd + spcTiny
	return e.lp[0], e.lp[1]
}

// spcFront is the shared input section: pre-delay, low cut and high cut.
type spcFront struct {
	pre    [2]spcLine
	delay  spcRamp
	hp, lp [2]spcOnePole
	ch, cl float32
}

func newSpcFront(fs float64) spcFront {
	return spcFront{pre: [2]spcLine{spcMakeLine(int(fs * 0.52)), spcMakeLine(int(fs * 0.52))}}
}

func (f *spcFront) set(pre, lowcut, highcut, fs float64) {
	f.delay.to(1+pre/1000*fs, 60, fs)
	f.ch, f.cl = float32(spcPole(lowcut, fs)), float32(spcPole(math.Min(highcut, fs*0.45), fs))
}

func (f *spcFront) tick(l, r float32) (float32, float32) {
	f.pre[0].write(l)
	f.pre[1].write(r)
	t := float32(f.delay.next())
	l, r = f.pre[0].lin(t), f.pre[1].lin(t)
	l = f.lp[0].lp(l, f.cl)
	r = f.lp[1].lp(r, f.cl)
	l -= f.hp[0].lp(l+spcTiny, f.ch)
	r -= f.hp[1].lp(r+spcTiny, f.ch)
	return l, r
}

// ---- Hall ----

type spcHall struct {
	fs            float64
	p             spcHallP
	set           bool
	front         spcFront
	early         *spcEarly
	tank          *spcTank
	el, er        [64]float32
	eLvl, lLvl, w spcRamp
}

type spcHallP struct {
	size, decay, pre, early, late, diff, low, xlow, high, xhigh, lowcut, highcut, width, spin, wander float64
}

func newSpcHall(fs float64) *spcHall {
	return &spcHall{fs: fs, front: newSpcFront(fs), early: newSpcEarly(fs), tank: newSpcTank(fs)}
}

func (h *spcHall) SetParams(p Params, _ float64) {
	np := spcHallP{p.Get("size", 30), p.Get("decay", 2.4), p.Get("predelay", 12), p.Get("early", 0.35), p.Get("late", 0.8), p.Get("diffusion", 0.8),
		p.Get("lowMult", 1.2), p.Get("lowXover", 500), p.Get("highMult", 0.5), p.Get("highXover", 5000), p.Get("lowcut", 20), p.Get("highcut", 12000),
		p.Get("width", 1), p.Get("spin", 1), p.Get("wander", 0.3)}
	if h.set && np == h.p {
		return
	}
	first := !h.set
	h.p, h.set = np, true
	h.front.set(np.pre, np.lowcut, np.highcut, h.fs)
	h.early.set(2, np.size*0.32, 9000, first)
	scale := math.Pow(np.size/30, 0.7)
	h.tank.set(scale, np.decay, np.low, np.high, np.xlow, np.xhigh, first)
	h.tank.diffusion(np.diff, scale)
	h.tank.spin = np.spin
	h.tank.depth.to(np.wander*0.0011*h.fs, 100, h.fs)
	h.eLvl.to(np.early, 20, h.fs)
	h.lLvl.to(np.late, 20, h.fs)
	h.w.to(np.width, 20, h.fs)
}

func (h *spcHall) Process(l, r []float32) {
	for len(l) > 64 {
		h.Process(l[:64], r[:64])
		l, r = l[64:], r[64:]
	}
	n := len(l)
	for i := range l {
		a, b := h.front.tick(l[i], r[i])
		ea, eb := h.early.tick(a, b)
		h.el[i], h.er[i] = ea, eb
		// a little of the reflections feeds the tail so it blooms out of them
		l[i], r[i] = a*0.8+ea*0.35, b*0.8+eb*0.35
	}
	h.tank.process(l, r, l, r)
	eg, lg, w := h.eLvl.v, h.lLvl.v, h.w.v
	de, dl, dw := (h.eLvl.skip(n)-eg)/float64(n), (h.lLvl.skip(n)-lg)/float64(n), (h.w.skip(n)-w)/float64(n)
	for i := range l {
		eg, lg, w = eg+de, lg+dl, w+dw
		a := h.el[i]*float32(eg) + l[i]*float32(lg)
		b := h.er[i]*float32(eg) + r[i]*float32(lg)
		l[i], r[i] = spcWidth(a, b, float32(w))
	}
}

func (h *spcHall) Tail() float64 {
	return math.Min(40, h.p.decay*math.Max(1, math.Max(h.p.low, h.p.high))*1.2+h.p.pre/1000+0.2)
}
func (h *spcHall) WetOnly() {}

// ---- Room ----

// spcRoom sends early reflections into eight short lines that each end in an
// all-pass, which fills the gaps between echoes much faster than a hall.
type spcRoom struct {
	fs         float64
	p          spcRoomP
	set        bool
	front      spcFront
	early      *spcEarly
	line, ap   [8]spcLine
	len        [8]float32
	want       [8]float32
	apLen      [8]int
	g          [8]float32
	damp       [8]spcOnePole
	bst        [2]spcOnePole
	cd, cb     float32
	boost      float32
	ph         float64
	dep        float64
	diff       float32
	eLvl, lLvl spcRamp
	w          spcRamp
	norm       spcRamp
}

type spcRoomP struct{ room, size, decay, pre, early, late, damp, diff, boost, bfreq, lowcut, highcut, width, mod float64 }

var spcRoomMs = [8]float64{0.703, 0.797, 0.891, 1, 1.127, 1.259, 1.433, 1.609}
var spcRoomAp = [8]float64{0.19, 0.227, 0.263, 0.307, 0.151, 0.283, 0.241, 0.173}

func newSpcRoom(fs float64) *spcRoom {
	r := &spcRoom{fs: fs, front: newSpcFront(fs), early: newSpcEarly(fs)}
	for i := range r.line {
		r.line[i] = spcMakeLine(int(spcRoomMs[i]*0.075*fs) + 200)
		r.ap[i] = spcMakeLine(int(spcRoomAp[i]*0.075*fs) + 16)
	}
	return r
}

func (e *spcRoom) SetParams(p Params, _ float64) {
	np := spcRoomP{p.Get("room", 0), p.Get("size", 10), p.Get("decay", 0.6), p.Get("predelay", 4), p.Get("early", 0.6), p.Get("late", 0.6),
		p.Get("damping", 6000), p.Get("diffusion", 0.7), p.Get("lowBoost", 0.2), p.Get("boostFreq", 300), p.Get("lowcut", 30), p.Get("highcut", 14000), p.Get("width", 1), p.Get("wander", 0.2)}
	if e.set && np == e.p {
		return
	}
	first := !e.set
	e.p, e.set = np, true
	e.front.set(np.pre, np.lowcut, np.highcut, e.fs)
	e.early.set(int(np.room), np.size*0.42, 11000, first)
	base := (0.008 + np.size*0.0019) * e.fs // about 21 ms for a 7 m room
	var sum float64
	for i := range e.want {
		e.want[i] = float32(math.Round(base * spcRoomMs[i]))
		e.apLen[i] = max(3, int(base*spcRoomAp[i]))
		if first {
			e.len[i] = e.want[i]
		}
		g := math.Pow(10, -3*(float64(e.want[i])+float64(e.apLen[i]))/(np.decay*e.fs))
		e.g[i] = float32(g)
		sum += g * g / 8
	}
	e.norm.to(0.95*math.Pow(1-sum, 0.32), 30, e.fs)
	e.cd = float32(spcPole(math.Min(np.damp*2.2, e.fs*0.45), e.fs))
	e.cb = float32(spcPole(np.bfreq, e.fs))
	e.boost = float32(np.boost)
	e.diff = float32(0.72 * np.diff)
	e.dep = np.mod * 0.00035 * e.fs
	e.eLvl.to(np.early, 20, e.fs)
	e.lLvl.to(np.late, 20, e.fs)
	e.w.to(np.width, 20, e.fs)
}

func (e *spcRoom) Process(l, r []float32) {
	var x [8]float32
	for i := range l {
		a, b := e.front.tick(l[i], r[i])
		ea, eb := e.early.tick(a, b)
		if i&15 == 0 {
			e.ph = spcFrac(e.ph + 1.1*16/e.fs)
		}
		m := float32(e.dep * (1 + spcSin(e.ph)))
		sum := float32(0)
		for k := range x {
			t := e.len[k]
			if d := e.want[k] - t; d != 0 {
				if d > 0.12 {
					d = 0.12
				} else if d < -0.12 {
					d = -0.12
				}
				e.len[k] += d
			}
			if k == 1 {
				t += m
			} else if k == 6 {
				t += 2*float32(e.dep) - m
			}
			var v float32
			if t == float32(int(t)) {
				v = e.line[k].at(int(t))
			} else {
				v = float32(e.line[k].cubic(math.Max(2, float64(t))))
			}
			v = e.damp[k].lp(v, e.cd) * e.g[k]
			v = e.ap[k].allpass(v, -e.diff, e.apLen[k])
			x[k] = v
			sum += v
		}
		sum *= 0.25
		ia, ib := (a+ea*0.7)*0.5+spcTiny, (b+eb*0.7)*0.5+spcTiny
		for k := 0; k < 8; k += 2 {
			e.line[k].write(x[k] - sum + ia)
			e.line[k+1].write(x[k+1] - sum + ib)
			ia, ib = -ib, ia
		}
		n := float32(e.norm.next())
		ta := (x[0] - x[2] + x[4] - x[7]) * n
		tb := (x[1] - x[3] + x[5] - x[6]) * n
		ta += e.bst[0].lp(ta, e.cb) * e.boost
		tb += e.bst[1].lp(tb, e.cb) * e.boost
		eg, lg := float32(e.eLvl.next()), float32(e.lLvl.next())
		l[i], r[i] = spcWidth(ea*eg+ta*lg, eb*eg+tb*lg, float32(e.w.next()))
	}
}

func (e *spcRoom) Tail() float64 { return math.Min(30, e.p.decay*1.3+e.p.pre/1000+0.2) }
func (e *spcRoom) WetOnly()      {}

// ---- Plate ----

// spcPlate is the figure-of-eight tank from Dattorro's "Effect Design" paper
// (1997), with the decay control in seconds.
type spcPlate struct {
	fs, k  float64
	p      spcPlateP
	set    bool
	front  spcFront
	in     [4]spcLine
	inLen  [4]int
	ap1    [2]spcLine
	ap2    [2]spcLine
	d1, d2 [2]spcLine
	a1     [2]float64
	a2     [2]int
	l1, l2 [2]int
	lp     [2]float32
	lo     [2]float32
	fb     [2]float32
	g, lg  float32
	dd2    float32
	di     float32
	cd, cl float32
	ph     float64
	tapL   [7]int
	tapR   [7]int
	exc    float64
	lvl, w spcRamp
}

type spcPlateP struct{ decay, pre, damp, low, diff, lowcut, highcut, width, mod, size float64 }

func newSpcPlate(fs float64) *spcPlate {
	e := &spcPlate{fs: fs, front: newSpcFront(fs)}
	k := fs / 29761 * 1.6
	mk := func(n float64) spcLine { return spcMakeLine(int(n*k) + 64) }
	for i, n := range []float64{142, 107, 379, 277} {
		e.in[i] = mk(n)
	}
	e.ap1 = [2]spcLine{mk(672 + 40), mk(908 + 40)}
	e.d1 = [2]spcLine{mk(4453), mk(4217)}
	e.ap2 = [2]spcLine{mk(1800), mk(2656)}
	e.d2 = [2]spcLine{mk(3720), mk(3163)}
	return e
}

func (e *spcPlate) SetParams(p Params, _ float64) {
	np := spcPlateP{p.Get("decay", 1.8), p.Get("predelay", 0), p.Get("damping", 7000), p.Get("lowMult", 1), p.Get("diffusion", 0.9),
		p.Get("lowcut", 60), p.Get("highcut", 14000), p.Get("width", 1), p.Get("modulation", 0.4), p.Get("size", 1)}
	if e.set && np == e.p {
		return
	}
	first := !e.set
	resized := first || np.size != e.p.size
	e.p, e.set = np, true
	e.front.set(np.pre, np.lowcut, np.highcut, e.fs)
	k := e.fs / 29761 * np.size
	n := func(x float64) int { return max(2, int(math.Round(x*k))) }
	if resized {
		e.k = k
		e.inLen = [4]int{n(142), n(107), n(379), n(277)}
		e.a1 = [2]float64{672 * k, 908 * k}
		e.l1 = [2]int{n(4453), n(4217)}
		e.a2 = [2]int{n(1800), n(2656)}
		e.l2 = [2]int{n(3720), n(3163)}
		for i, x := range []float64{266, 2974, 1913, 1996, 1990, 187, 1066} {
			e.tapL[i] = n(x)
		}
		for i, x := range []float64{353, 3627, 1228, 2673, 2111, 335, 121} {
			e.tapR[i] = n(x)
		}
	}
	loop := 21589.0 / 29761 * np.size
	gain := func(rt float64) float64 { return math.Pow(10, -3*loop/(4*rt)) }
	g := gain(np.decay)
	e.g = float32(g)
	e.lg = float32(gain(np.decay*np.low) - g)
	e.dd2 = float32(clamp(g+0.15, 0.25, 0.5))
	e.di = float32(np.diff)
	e.cd = float32(spcPole(math.Min(np.damp*1.5, e.fs*0.45), e.fs))
	e.cl = float32(spcPole(350, e.fs))
	e.exc = np.mod * 14 * e.fs / 29761
	e.lvl.to(0.7*math.Pow(1-g*g*g*g, 0.22), 30, e.fs)
	e.w.to(np.width, 20, e.fs)
}

func (e *spcPlate) Process(l, r []float32) {
	for i := range l {
		a, b := e.front.tick(l[i], r[i])
		x := (a+b)*0.5 + spcTiny
		x = e.in[0].allpass(x, -0.75*e.di, e.inLen[0])
		x = e.in[1].allpass(x, -0.75*e.di, e.inLen[1])
		x = e.in[2].allpass(x, -0.625*e.di, e.inLen[2])
		x = e.in[3].allpass(x, -0.625*e.di, e.inLen[3])
		e.ph += 0.9 / e.fs
		if e.ph >= 1 {
			e.ph--
		}
		mod := [2]float64{e.exc * (1 + spcSin(e.ph)), e.exc * (1 + spcCos(e.ph))}
		// a stereo input leans toward its own half of the tank
		side := (a - b) * 0.25
		in := [2]float32{x + side + e.fb[1], x - side + e.fb[0]}
		for c := 0; c < 2; c++ {
			d := float32(e.ap1[c].cubic(e.a1[c] + mod[c]))
			v := in[c] + 0.7*d
			e.ap1[c].write(v)
			y := d - 0.7*v
			t := e.d1[c].at(e.l1[c])
			e.d1[c].write(y)
			e.lp[c] = t + (e.lp[c]-t)*e.cd
			t = e.lp[c]
			e.lo[c] = t + (e.lo[c]-t)*e.cl
			t = t*e.g + e.lo[c]*e.lg
			t = e.ap2[c].allpass(t, -e.dd2, e.a2[c])
			u := e.d2[c].at(e.l2[c])
			e.d2[c].write(t)
			e.fb[c] = u * e.g
		}
		tl, tr := &e.tapL, &e.tapR
		ol := e.d1[1].at(tl[0]) + e.d1[1].at(tl[1]) - e.ap2[1].at(tl[2]) + e.d2[1].at(tl[3]) - e.d1[0].at(tl[4]) - e.ap2[0].at(tl[5]) - e.d2[0].at(tl[6])
		or := e.d1[0].at(tr[0]) + e.d1[0].at(tr[1]) - e.ap2[0].at(tr[2]) + e.d2[0].at(tr[3]) - e.d1[1].at(tr[4]) - e.ap2[1].at(tr[5]) - e.d2[1].at(tr[6])
		g := float32(e.lvl.next())
		l[i], r[i] = spcWidth(ol*g, or*g, float32(e.w.next()))
	}
}

func (e *spcPlate) Tail() float64 {
	return math.Min(40, e.p.decay*math.Max(1, e.p.low)*1.3+e.p.pre/1000+0.2)
}
func (e *spcPlate) WetOnly() {}

// ---- Early reflections ----

type spcEarlyFX struct {
	fs    float64
	p     [7]float64
	set   bool
	front spcFront
	early *spcEarly
	w, g  spcRamp
}

func (e *spcEarlyFX) SetParams(p Params, _ float64) {
	np := [7]float64{p.Get("room", 0), p.Get("size", 8), p.Get("predelay", 0), p.Get("damping", 9000), p.Get("lowcut", 20), p.Get("width", 1), p.Get("level", 0)}
	if e.set && np == e.p {
		return
	}
	first := !e.set
	e.p, e.set = np, true
	e.front.set(np[2], np[4], 18000, e.fs)
	e.early.set(int(np[0]), np[1]*0.45, np[3], first)
	e.w.to(np[5], 20, e.fs)
	e.g.to(DBToGain(np[6]), 20, e.fs)
}

func (e *spcEarlyFX) Process(l, r []float32) {
	for i := range l {
		a, b := e.early.tick(e.front.tick(l[i], r[i]))
		g := float32(e.g.next())
		l[i], r[i] = spcWidth(a*g, b*g, float32(e.w.next()))
	}
}

func (e *spcEarlyFX) Tail() float64 { return 0.5 + e.p[2]/1000 }
func (e *spcEarlyFX) WetOnly()      {}

// ---- Shimmer ----

// spcShift is a two-head crossfading delay-line pitch shifter.
type spcShift struct {
	line spcLine
	ph   float64
	win  float64
}

func newSpcShift(win float64) spcShift { return spcShift{line: spcMakeLine(int(win) + 8), win: win} }

// tick shifts one sample by ratio.
func (s *spcShift) tick(x float32, ratio float64) float32 {
	s.line.write(x)
	s.ph += (1 - ratio) / s.win
	if s.ph >= 1 {
		s.ph--
	} else if s.ph < 0 {
		s.ph++
	}
	q := s.ph + 0.5
	if q >= 1 {
		q--
	}
	w := float32(spcSin(s.ph * 0.5))
	w *= w
	a := s.line.lin(float32(2 + s.ph*(s.win-4)))
	b := s.line.lin(float32(2 + q*(s.win-4)))
	return a*w + b*(1-w)
}

type spcShimmer struct {
	fs     float64
	p      [10]float64
	set    bool
	front  spcFront
	tank   *spcTank
	sh     [2][2]spcShift
	r1, r2 float64
	mix2   float32
	amt    spcRamp
	fb     [2]spcLine
	lp, hp [2]spcOnePole
	cl, ch float32
	w      spcRamp
	env    float32
}

func newSpcShimmer(fs float64) *spcShimmer {
	s := &spcShimmer{fs: fs, front: newSpcFront(fs), tank: newSpcTank(fs)}
	for c := range s.sh {
		s.fb[c] = spcMakeLine(64)
		s.sh[c] = [2]spcShift{newSpcShift(fs * (0.083 + 0.007*float64(c))), newSpcShift(fs * (0.097 - 0.006*float64(c)))}
	}
	return s
}

func (e *spcShimmer) SetParams(p Params, _ float64) {
	np := [10]float64{p.Get("size", 0.7), p.Get("decay", 5), p.Get("shimmer", 0.5), p.Get("pitch", 12), p.Get("second", 0), p.Get("tone", 5000),
		p.Get("predelay", 20), p.Get("modulation", 0.4), p.Get("lowcut", 120), p.Get("width", 1)}
	if e.set && np == e.p {
		return
	}
	first := !e.set
	e.p, e.set = np, true
	scale := 0.6 + np[0]
	e.front.set(np[6], np[8], 15000, e.fs)
	e.tank.set(scale, np[1], 0.9, 0.6, 300, 6000, first)
	e.tank.diffusion(0.9, scale)
	e.tank.spin = 0.7
	e.tank.depth.to(np[7]*0.0012*e.fs, 100, e.fs)
	e.r1 = math.Pow(2, np[3]/12)
	e.r2 = math.Pow(2, []float64{0, 7, 19, 24, -12}[int(np[4])]/12)
	e.mix2 = 0
	if np[4] > 0 {
		e.mix2 = 0.7
	}
	e.amt.to(np[2], 40, e.fs)
	e.cl = float32(spcPole(math.Min(np[5], e.fs*0.45), e.fs))
	e.ch = float32(spcPole(150, e.fs))
	e.w.to(np[9], 20, e.fs)
}

func (e *spcShimmer) Process(l, r []float32) {
	for len(l) > 64 {
		e.Process(l[:64], r[:64])
		l, r = l[64:], r[64:]
	}
	n := len(l)
	amt := float32(e.amt.skip(n))
	for i := range l {
		a, b := e.front.tick(l[i], r[i])
		l[i], r[i] = a+e.fb[0].at(64-i)*amt, b+e.fb[1].at(64-i)*amt
	}
	e.tank.process(l, r, l, r)
	for i := range l {
		in := [2]float32{r[i], l[i]} // swapping sides spreads the octaves
		var out [2]float32
		for c := range in {
			x := e.lp[c].lp(in[c], e.cl)
			x -= e.hp[c].lp(x, e.ch)
			y := e.sh[c][0].tick(x, e.r1)
			if e.mix2 > 0 {
				y = (y + e.mix2*e.sh[c][1].tick(x, e.r2)) * 0.82
			}
			out[c] = y
		}
		// ride the loop level so it can bloom but never run away
		pk := max(max(out[0], -out[0]), max(out[1], -out[1])) * amt
		if pk > e.env {
			e.env += (pk - e.env) * 0.05
		} else {
			e.env += (pk - e.env) * 0.0002
		}
		g := float32(1.1)
		if e.env > 0.22 {
			g = 1.1 * 0.22 / e.env
		}
		// the loop is 64 samples long, so a block can be read before it is written
		e.fb[0].write(out[0] * g)
		e.fb[1].write(out[1] * g)
		l[i], r[i] = spcWidth(l[i], r[i], float32(e.w.next()))
	}
}

func (e *spcShimmer) Tail() float64 { return math.Min(45, e.p[1]*(1.4+2.5*e.p[2])+0.5) }
func (e *spcShimmer) WetOnly()      {}

// ---- Gated reverb ----

type spcGated struct {
	fs             float64
	p              [9]float64
	set            bool
	front          spcFront
	tank           *spcTank
	early          *spcEarly
	thr            float64
	env, gate      float64
	hold, holdLen  int
	att, rel, envK float64
	w              spcRamp
	el, er         [64]float32
	open           [64]float32
	eg             float32
}

func (e *spcGated) SetParams(p Params, _ float64) {
	np := [9]float64{p.Get("size", 0.6), p.Get("hold", 220), p.Get("release", 40), p.Get("threshold", -30), p.Get("predelay", 0), p.Get("tone", 9000), p.Get("lowcut", 80), p.Get("width", 1), p.Get("early", 0.5)}
	if e.set && np == e.p {
		return
	}
	first := !e.set
	e.p, e.set = np, true
	scale := 0.35 + 0.6*np[0]
	e.front.set(np[4], np[6], np[5], e.fs)
	e.early.set(1, 3+6*np[0], 9000, first)
	e.tank.set(scale, 3.2, 0.9, 0.8, 250, 7000, first)
	e.tank.diffusion(1, scale)
	e.tank.depth.to(0, 100, e.fs)
	e.thr = DBToGain(np[3])
	e.holdLen = int(np[1] / 1000 * e.fs)
	e.att, e.rel, e.envK = spcTC(1.5, e.fs), spcTC(np[2]/4, e.fs), spcTC(15, e.fs)
	e.eg = float32(np[8])
	e.w.to(np[7], 20, e.fs)
}

func (e *spcGated) Process(l, r []float32) {
	for len(l) > 64 {
		e.Process(l[:64], r[:64])
		l, r = l[64:], r[64:]
	}
	for i := range l {
		pk := math.Max(math.Abs(float64(l[i])), math.Abs(float64(r[i])))
		if pk > e.env {
			e.env = pk
		} else {
			e.env += (pk - e.env) * e.envK
		}
		if e.env > e.thr {
			e.hold = e.holdLen
		} else if e.hold > 0 {
			e.hold--
		}
		if e.hold > 0 {
			e.gate += (1 - e.gate) * e.att
		} else {
			e.gate += (0 - e.gate) * e.rel
			if e.gate < 1e-6 {
				e.gate = 0
			}
		}
		e.open[i] = float32(e.gate)
		a, b := e.front.tick(l[i], r[i])
		e.el[i], e.er[i] = e.early.tick(a, b)
		l[i], r[i] = (a+e.el[i]*0.5)*0.9, (b+e.er[i]*0.5)*0.9
	}
	e.tank.process(l, r, l, r)
	for i := range l {
		g := e.open[i]
		l[i], r[i] = spcWidth((l[i]+e.el[i]*e.eg)*g, (r[i]+e.er[i]*e.eg)*g, float32(e.w.next()))
	}
}

func (e *spcGated) Tail() float64 { return (e.p[1]+e.p[2]*3+e.p[4])/1000 + 0.2 }
func (e *spcGated) WetOnly()      {}

// ---- Reverse reverb ----

type spcReverseVerb struct {
	fs, bpm float64
	spcClock
	p     [8]float64
	set   bool
	ir    [2][]float32
	conv  spcConvolver
	secs  float64
	dirty bool
	lp    [2]Biquad
	hp    [2]Biquad
	w     spcRamp
}

func newSpcReverseVerb(fs float64, seed uint64) *spcReverseVerb {
	e := &spcReverseVerb{fs: fs}
	rng := NewRand(seed + 3)
	for c := range e.ir {
		e.ir[c] = make([]float32, int(fs*3.05))
		for i := range e.ir[c] {
			e.ir[c][i] = float32(rng.Bipolar())
		}
	}
	return e
}

func (e *spcReverseVerb) SetContext(c *Context) {
	e.spcClock.SetContext(c)
	if e.set && e.p[0] > 0 && math.Abs(c.Tempo-e.bpm) > 0.01 {
		e.dirty = true
	}
}

func (e *spcReverseVerb) SetParams(p Params, tempo float64) {
	np := [8]float64{p.Get("sync", 11), p.Get("time", 600), p.Get("curve", 0.5), p.Get("diffusion", 1), p.Get("tone", 7000), p.Get("lowcut", 120), p.Get("width", 1), p.Get("end", 15)}
	if e.set && np == e.p {
		return
	}
	first := !e.set
	shape := first || np[0] != e.p[0] || np[1] != e.p[1] || np[2] != e.p[2] || np[3] != e.p[3] || np[7] != e.p[7]
	e.p, e.set = np, true
	for c := 0; c < 2; c++ {
		e.lp[c].SetRBJ("lp", np[4], 0.7, 0, e.fs)
		e.hp[c].SetRBJ("hp", np[5], 0.7, 0, e.fs)
	}
	e.w.to(np[6], 20, e.fs)
	if first && e.tempo == 0 {
		e.tempo = tempo
	}
	if first {
		e.rebuild(true)
	} else if shape {
		e.dirty = true
	}
}

func (e *spcReverseVerb) rebuild(now bool) {
	e.dirty = false
	e.bpm = e.tempo
	e.secs = clamp(e.spcClock.secs(int(e.p[0]), e.p[1]/1000), 0.05, 3)
	n := int(e.secs * e.fs)
	rise := (10 + 50*e.p[2]) / 8.686 // dB of build-up
	end := max(1, int(math.Min(e.p[7]/1000*e.fs, float64(n)/4)))
	dens := 0.02 + 0.98*e.p[3]*e.p[3]
	// energy of the rising envelope, for an even level at any length
	norm := 1.7 / math.Sqrt(float64(n)*(1-math.Exp(-2*rise))/(2*rise)/3)
	e.conv.set(n+end, func(ch, from int, dst []float32) {
		for i := range dst {
			k := from + i
			x := float64(e.ir[ch][k%len(e.ir[ch])])
			if dens < 0.99 {
				if spcFrac(math.Abs(x)*977) > dens {
					x = 0
				} else {
					x /= math.Sqrt(dens)
				}
			}
			g := 1.0
			if k < n {
				g = math.Exp(rise * (float64(k)/float64(n) - 1))
				if k < 256 {
					g *= float64(k) / 256
				}
			} else {
				g = 1 - float64(k-n)/float64(end)
			}
			dst[i] = float32(x * g * norm)
		}
	}, now, e.fs)
}

func (e *spcReverseVerb) Process(l, r []float32) {
	if e.dirty && !e.conv.busy() {
		e.rebuild(false)
	}
	for i := range l {
		l[i] = float32(e.hp[0].Process(e.lp[0].Process(float64(l[i]) + spcTiny)))
		r[i] = float32(e.hp[1].Process(e.lp[1].Process(float64(r[i]) + spcTiny)))
	}
	var a, b [64]float32
	for i := 0; i < len(l); i += 64 {
		j := min(i+64, len(l))
		e.conv.process(l[i:j], r[i:j], a[:j-i], b[:j-i])
		for k := i; k < j; k++ {
			l[k], r[k] = spcWidth(a[k-i], b[k-i], float32(e.w.next()))
		}
	}
}

func (e *spcReverseVerb) Tail() float64 { return e.secs + 0.1 }
func (e *spcReverseVerb) WetOnly()      {}

// ---- Infinite reverb ----

type spcFreeze struct {
	fs     float64
	p      [8]float64
	set    bool
	front  spcFront
	tank   *spcTank
	amt    spcRamp
	frozen bool
	in     spcRamp
	tilt   [2]spcOnePole
	ct     float32
	bright spcRamp
	ph     float64
	drift  float64
	w      spcRamp
}

func (e *spcFreeze) SetParams(p Params, _ float64) {
	np := [8]float64{p.Get("freeze", 0), p.Get("size", 0.8), p.Get("decay", 8), p.Get("tone", 0), p.Get("drift", 0.4), p.Get("lowcut", 60), p.Get("width", 1), p.Get("fade", 120)}
	if e.set && np == e.p {
		return
	}
	first := !e.set
	fadeChanged := first || np[7] != e.p[7]
	e.p, e.set = np, true
	scale := 0.6 + np[1]
	e.front.set(0, np[5], 15000, e.fs)
	if !e.frozen { // moving the lines of a held chord would bend it
		e.tank.set(scale, np[2], 1, 0.65, 300, 6500, first)
	}
	e.tank.diffusion(0.95, scale)
	e.tank.spin = 0.6
	e.frozen = np[0] >= 0.5
	target := 1.0
	depth := np[4] * 0.0008 * e.fs
	if e.frozen {
		target, depth = 0, 0
	}
	if fadeChanged {
		e.in.k = spcTC(np[7]/3, e.fs)
		e.in.set = true
		if first {
			e.in.v = target
		}
	}
	e.in.t = target
	e.tank.depth.to(depth, 60, e.fs)
	e.ct = float32(spcPole(900, e.fs))
	e.bright.to(np[3], 40, e.fs)
	e.drift = np[4]
	e.w.to(np[6], 20, e.fs)
}

func (e *spcFreeze) Process(l, r []float32) {
	for i := range l {
		a, b := e.front.tick(l[i], r[i])
		g := float32(e.in.next())
		l[i], r[i] = a*g, b*g
	}
	// hold once the fade is over: from here the loop keeps every bit of energy
	e.tank.hold = e.frozen && e.in.v < 0.001
	e.tank.process(l, r, l, r)
	for i := range l {
		if i&15 == 0 {
			e.ph = spcFrac(e.ph + 0.13*16/e.fs)
		}
		br := float32(e.bright.next())
		x := [2]float32{l[i], r[i]}
		for c := range x {
			lo := e.tilt[c].lp(x[c]+spcTiny, e.ct)
			x[c] = lo*(1-0.7*br) + (x[c]-lo)*(1+0.7*br)
		}
		// a slow stereo turn keeps a held chord alive
		m := float32(e.drift * 0.3 * spcSin(e.ph))
		l[i], r[i] = spcWidth(x[0]*(1-m), x[1]*(1+m), float32(e.w.next()))
	}
}

func (e *spcFreeze) Tail() float64 {
	if e.p[0] >= 0.5 {
		return 45
	}
	return math.Min(45, e.p[2]*1.3+0.3)
}
func (e *spcFreeze) WetOnly() {}

// ---- Spring ----

// spcSpring models three springs at a quarter of the sample rate: a chain of
// all-passes spreads each echo into a chirp, a loop repeats it.
type spcSpring struct {
	fs     float64
	p      [8]float64
	set    bool
	aa     [4]Biquad // decimation and interpolation filters
	bb     [2][4]Biquad
	cnt    int
	hold   [2]float64
	st     [3][64]float32
	loop   [3]spcLine
	del    [3]float32
	g      [3]float32
	a      float32
	stages int
	damp   [3]spcOnePole
	lowz   [3]spcOnePole
	cd     float32
	drive  float64
	rng    *Rand
	wob    [3]float32
	wobT   [3]float32
	hpz    [2]float64
	hpc    float64
	lvl    spcRamp
	w      spcRamp
}

func newSpcSpring(fs float64, seed uint64) *spcSpring {
	e := &spcSpring{fs: fs, rng: NewRand(seed + 17)}
	for i := range e.loop {
		e.loop[i] = spcMakeLine(int(fs / 4 * 0.09))
	}
	return e
}

func (e *spcSpring) SetParams(p Params, _ float64) {
	np := [8]float64{p.Get("decay", 2.2), p.Get("tension", 0.5), p.Get("chirp", 0.7), p.Get("tone", 3800), p.Get("drive", 0.2), p.Get("lowcut", 120), p.Get("width", 0.8), p.Get("wobble", 0.2)}
	if e.set && np == e.p {
		return
	}
	first := !e.set
	e.p, e.set = np, true
	lo := e.fs / 4
	if first {
		for i, q := range [4]float64{0.5098, 0.6013, 0.9, 2.5629} { // 8th order Butterworth
			e.aa[i].SetRBJ("lp", lo*0.40, q, 0, e.fs)
			e.bb[0][i].SetRBJ("lp", lo*0.40, q, 0, e.fs)
			e.bb[1][i].SetRBJ("lp", lo*0.40, q, 0, e.fs)
		}
	}
	e.stages = 8 + int(np[2]*56)
	e.a = float32(0.35 + 0.4*np[2])
	e.cd = float32(spcPole(math.Min(np[3], lo*0.45), lo))
	for i, ms := range [3]float64{33.1, 37.9, 42.7} {
		t := ms * (1.45 - 0.9*np[1])
		e.del[i] = float32(t / 1000 * lo)
		ap := float64(e.stages) * float64((1-e.a)/(1+e.a)) / lo
		e.g[i] = float32(-math.Pow(10, -3*(t/1000+ap)/np[0]))
	}
	e.drive = 1 + 6*np[4]*np[4]
	e.hpc = spcPole(np[5], e.fs)
	e.lvl.to(1.25*math.Pow(np[0]/2.2, -0.2), 30, e.fs)
	e.w.to(np[6], 20, e.fs)
}

func (e *spcSpring) Process(l, r []float32) {
	for i := range l {
		x := (float64(l[i])+float64(r[i]))*0.5 + spcTiny
		x = spcTanh(x*e.drive) / math.Sqrt(e.drive)
		for k := range e.aa {
			x = e.aa[k].Process(x)
		}
		if e.cnt&3 == 0 {
			var out [3]float32
			wob := float32(e.p[7] * 0.0006 * e.fs / 4)
			for s := range e.loop {
				if e.cnt&511 == 0 {
					e.wobT[s] = float32(e.rng.Bipolar())
				}
				e.wob[s] += (e.wobT[s] - e.wob[s]) * 0.004
				y := float32(e.loop[s].cubic(float64(e.del[s] + (1+e.wob[s])*wob + 2)))
				y = e.damp[s].lp(y, e.cd)
				y -= e.lowz[s].lp(y+spcTiny, 0.985)
				out[s] = y
				y = y*e.g[s] + float32(x)
				st := &e.st[s]
				a := e.a
				for k := 0; k < e.stages; k++ {
					v := a*y + st[k]
					st[k] = y - a*v
					y = v
				}
				e.loop[s].write(y + spcTiny)
			}
			e.hold[0] = float64(out[0]+0.75*out[2]) * 4 * 0.7
			e.hold[1] = float64(out[1]-0.75*out[2]) * 4 * 0.7
		} else {
			e.hold[0], e.hold[1] = 0, 0
		}
		e.cnt = (e.cnt + 1) & 0xffff
		y := e.hold
		for c := range y {
			for k := range e.bb[c] {
				y[c] = e.bb[c][k].Process(y[c])
			}
			e.hpz[c] = y[c] + (e.hpz[c]-y[c])*e.hpc
			y[c] -= e.hpz[c]
		}
		g := float32(e.lvl.next())
		l[i], r[i] = spcWidth(float32(y[0])*g, float32(y[1])*g, float32(e.w.next()))
	}
}

func (e *spcSpring) Tail() float64 { return e.p[0]*1.4 + 0.2 }
func (e *spcSpring) WetOnly()      {}

func init() {
	RegisterEffect("hall", func(fs float64, _ uint64) Effect { return newSpcHall(fs) })
	RegisterEffect("room", func(fs float64, _ uint64) Effect { return newSpcRoom(fs) })
	RegisterEffect("plate", func(fs float64, _ uint64) Effect { return newSpcPlate(fs) })
	RegisterEffect("earlyref", func(fs float64, _ uint64) Effect {
		return &spcEarlyFX{fs: fs, front: newSpcFront(fs), early: newSpcEarly(fs)}
	})
	RegisterEffect("spring", func(fs float64, seed uint64) Effect { return newSpcSpring(fs, seed) })
	RegisterEffect("shimmer", func(fs float64, _ uint64) Effect { return newSpcShimmer(fs) })
	RegisterEffect("gatedverb", func(fs float64, _ uint64) Effect {
		return &spcGated{fs: fs, front: newSpcFront(fs), tank: newSpcTank(fs), early: newSpcEarly(fs)}
	})
	RegisterEffect("reverseverb", func(fs float64, seed uint64) Effect { return newSpcReverseVerb(fs, seed) })
	RegisterEffect("freeze", func(fs float64, _ uint64) Effect {
		return &spcFreeze{fs: fs, front: newSpcFront(fs), tank: newSpcTank(fs)}
	})
}
