package dsp

import (
	"fmt"
	"math"
	"math/cmplx"

	"github.com/apv022/noisemachine/internal/catalog"
)

func init() {
	RegisterEffect("parameq", func(fs float64, _ uint64) Effect { return newParamEQ(fs) })
	RegisterEffect("graphiceq", func(fs float64, _ uint64) Effect { return newGraphicEQ(fs) })
	RegisterEffect("matcheq", func(fs float64, _ uint64) Effect { return newMatchEQ(fs) })
	RegisterEffect("tilteq", func(fs float64, _ uint64) Effect { return newTiltEQ(fs) })
	RegisterEffect("passiveeq", func(fs float64, _ uint64) Effect { return newPassiveEQ(fs) })
	RegisterEffect("dyneq", func(fs float64, _ uint64) Effect { return newDynEQ(fs) })
	RegisterEffect("bassenhance", func(fs float64, _ uint64) Effect { return newBassEnhance(fs) })
}

// EQPoint is the gain in dB of an EQ at one frequency on each channel view.
type EQPoint struct{ Mid, Side, Left, Right float64 }

func allSides(db float64) EQPoint { return EQPoint{db, db, db, db} }

// Responder effects can tell their magnitude response after SetParams.
type Responder interface{ Response(hz float64) EQPoint }

// BandResponder also gives the curve of each band.
type BandResponder interface {
	Bands() int
	BandResponse(band int, hz float64) float64
}

// EQResponse returns the response of an EQ-like effect at the given frequencies.
func EQResponse(typ string, p Params, data map[string][]float64, fs float64, freqs []float64) ([]EQPoint, error) {
	r, err := eqInstance(typ, p, data, fs)
	if err != nil {
		return nil, err
	}
	out := make([]EQPoint, len(freqs))
	for i, f := range freqs {
		out[i] = r.Response(math.Min(f, fs*0.4999))
	}
	return out, nil
}

// EQBandResponse returns one curve per band, nil when the effect has no bands.
func EQBandResponse(typ string, p Params, data map[string][]float64, fs float64, freqs []float64) ([][]float64, error) {
	r, err := eqInstance(typ, p, data, fs)
	if err != nil {
		return nil, err
	}
	b, ok := r.(BandResponder)
	if !ok {
		return nil, nil
	}
	out := make([][]float64, b.Bands())
	for k := range out {
		out[k] = make([]float64, len(freqs))
		for i, f := range freqs {
			out[k][i] = b.BandResponse(k, math.Min(f, fs*0.4999))
		}
	}
	return out, nil
}

func eqInstance(typ string, p Params, data map[string][]float64, fs float64) (Responder, error) {
	e, err := NewEffect(typ, fs, 1)
	if err != nil {
		return nil, err
	}
	r, ok := e.(Responder)
	if !ok {
		return nil, fmt.Errorf("%s has no frequency curve", typ)
	}
	if d, ok := e.(DataUser); ok {
		d.SetData(data)
	}
	e.SetParams(p, 120)
	return r, nil
}

func dbAbs(h complex128) float64 { return math.Max(-120, dbOf(cmplx.Abs(h))) }

// Response of the five-band EQ.
func (e *EQ) Response(hz float64) EQPoint {
	w := 2 * math.Pi * hz / e.fs
	b := &e.bands[0]
	h := complex(e.out, 0)
	for i, on := range [5]bool{e.key[0] > 10.5, e.key[1] < math.Min(21999, e.fs*0.45), e.key[2] != 0, e.key[4] != 0, e.key[7] != 0} {
		if on {
			h *= b[i].response(w)
		}
	}
	return allSides(dbAbs(h))
}

// Response of the resonant filter with its modulation at rest.
func (f *FilterFX) Response(hz float64) EQPoint {
	c := NewSVFCoef(f.cutoff, f.res, f.fs)
	g := math.Tan(math.Pi * math.Min(math.Max(f.cutoff, 10), f.fs*0.49) / f.fs)
	s := complex(0, math.Tan(math.Pi*hz/f.fs)/g)
	d := s*s + complex(c.k, 0)*s + 1
	var h complex128
	switch f.mode {
	case 1:
		h = 1 / d
	case 2:
		h = s * s / d
	case 3:
		h = s / d
	case 4:
		h = (s*s + 1) / d
	}
	return allSides(dbAbs(h))
}

// ---- Parametric EQ ----

const (
	eqBell = iota
	eqLowShelf
	eqHighShelf
	eqLowCut
	eqHighCut
	eqNotch
	eqBand
	eqTilt
)

const eqStep = 32 // frames between coefficient updates

// eqDesign fills up to four sections and returns how many are used.
func eqDesign(typ, slope int, f, g, q, fs float64, c *[4]Biquad) int {
	switch typ {
	case eqBell:
		c[0].matched(protoBell(g, q), f, fs)
	case eqLowShelf:
		c[0].matched(protoLowShelf(g, q), f, fs)
	case eqHighShelf:
		c[0].matched(protoHighShelf(g, q), f, fs)
	case eqNotch:
		c[0].matched(protoNotch(q), f, fs)
	case eqBand:
		c[0].matched(protoBP(q), f, fs)
	case eqTilt:
		c[0].matched(protoTilt(g/2), f, fs)
	case eqLowCut, eqHighCut:
		order := [6]int{1, 2, 3, 4, 6, 8}[slope]
		second, first := protoLP, analog2{0, 0, 1, 0, 1, 1}
		if typ == eqLowCut {
			second, first = protoHP, analog2{0, 1, 0, 0, 1, 1}
		}
		n := 0
		if order%2 == 1 {
			c[0].matched(first, f, fs)
			n = 1
		}
		for k := 0; k < order/2; k++ {
			Q := butterQ(k, order)
			if order == 3 {
				Q = 1
			}
			if k == 0 { // the most resonant section carries the Q control
				Q *= q / 0.70710678
			}
			c[n].matched(second(Q), f, fs)
			n++
		}
		return n
	}
	return 1
}

type eqShape struct {
	on             bool
	typ, slope, ch int
}

type eqSlot struct {
	want, cur eqShape
	f, g, q   smooth // f in octaves above 1 Hz
	wet       float64
	n         int
	c         [4]Biquad
	st        [2][4]Biquad
	dirty     bool
	rest      bool // nothing to do
}

// ParamEQ is the eight-band parametric EQ.
type ParamEQ struct {
	fs    float64
	ps    pset
	b     [8]eqSlot
	out   smooth
	names [8][7]string
	x     [2][eqStep]float64
	y     [2][eqStep]float64
}

func newParamEQ(fs float64) *ParamEQ {
	e := &ParamEQ{fs: fs, ps: newPset("parameq")}
	for i := range e.names {
		for k, s := range [7]string{"on", "type", "freq", "gain", "q", "slope", "ch"} {
			e.names[i][k] = fmt.Sprintf("b%d.%s", i+1, s)
		}
	}
	return e
}

func (e *ParamEQ) SetParams(p Params, _ float64) {
	first := !e.ps.ok
	if !e.ps.load(p) {
		return
	}
	step := e.fs / eqStep
	for i := range e.b {
		b, n := &e.b[i], &e.names[i]
		b.want = eqShape{e.ps.on(n[0]), e.ps.i(n[1]), e.ps.i(n[5]), e.ps.i(n[6])}
		b.f.set(math.Log2(e.ps.f(n[2])), 0.01, step)
		b.g.set(e.ps.f(n[3]), 0.01, step)
		b.q.set(e.ps.f(n[4]), 0.01, step)
		if first {
			b.cur = b.want
			if b.cur.on {
				b.wet = 1
			}
		}
		b.dirty, b.rest = true, false
	}
	e.out.set(DBToGain(e.ps.f("output")), 0.01, e.fs)
}

func (b *eqSlot) hasGain() bool { return b.cur.typ <= eqHighShelf || b.cur.typ == eqTilt }

// prepare advances the band by one step. It reports false when idle.
func (b *eqSlot) prepare(fs float64) bool {
	if b.want != b.cur && b.wet == 0 {
		b.cur = b.want
		b.f.v, b.g.v, b.q.v = b.f.to, b.g.to, b.q.to
		b.st, b.dirty, b.rest = [2][4]Biquad{}, true, false
	}
	if b.wet == 0 && !b.cur.on || b.rest {
		return false
	}
	if b.dirty || !b.f.done() || !b.g.done() || !b.q.done() {
		b.dirty = false
		b.f.next()
		b.g.next()
		b.q.next()
		b.n = eqDesign(b.cur.typ, b.cur.slope, math.Exp2(b.f.v), b.g.v, b.q.v, fs, &b.c)
		for c := range b.st {
			for k := 0; k < b.n; k++ {
				b.st[c][k].copyCoef(&b.c[k])
			}
		}
		if b.g.v == 0 && b.g.done() && b.hasGain() && b.want == b.cur {
			b.rest, b.st = true, [2][4]Biquad{}
			return false
		}
	}
	return true
}

func (e *ParamEQ) Process(l, r []float32) {
	for len(l) > 0 {
		n := min(len(l), eqStep)
		e.step(l[:n], r[:n])
		l, r = l[n:], r[n:]
	}
}

func (e *ParamEQ) step(l, r []float32) {
	n := len(l)
	x0, x1 := e.x[0][:n], e.x[1][:n]
	for i := range l {
		x0[i], x1[i] = float64(l[i]), float64(r[i])
	}
	ms := false
	toggle := func() {
		for i := range x0 {
			a, b := x0[i], x1[i]
			if ms {
				x0[i], x1[i] = a+b, a-b
			} else {
				x0[i], x1[i] = (a+b)*0.5, (a-b)*0.5
			}
		}
		ms = !ms
	}
	for i := range e.b {
		b := &e.b[i]
		if !b.prepare(e.fs) {
			continue
		}
		if m := b.cur.ch == 1 || b.cur.ch == 2; b.cur.ch != 0 && m != ms {
			toggle()
		}
		target := 0.0
		if b.want == b.cur && b.cur.on {
			target = 1
		}
		w0, w1 := b.wet, clamp(target, b.wet-float64(n)/(0.004*e.fs), b.wet+float64(n)/(0.004*e.fs))
		for c, x := range [2][]float64{x0, x1} {
			if b.cur.ch != 0 && (b.cur.ch-1)%2 != c {
				continue
			}
			if w0 == 1 && w1 == 1 {
				for k := 0; k < b.n; k++ {
					b.st[c][k].block(x)
				}
				continue
			}
			y := e.y[c][:n]
			copy(y, x)
			for k := 0; k < b.n; k++ {
				b.st[c][k].block(y)
			}
			d := (w1 - w0) / float64(n)
			for i := range x {
				x[i] += (w0 + d*float64(i+1)) * (y[i] - x[i])
			}
		}
		b.wet = w1
	}
	if ms {
		toggle()
	}
	for i := range l {
		g := e.out.next()
		l[i], r[i] = float32(x0[i]*g), float32(x1[i]*g)
	}
}

func (e *ParamEQ) Tail() float64 { return 0.1 }

// Bands implements BandResponder.
func (e *ParamEQ) Bands() int { return len(e.b) }

func (e *ParamEQ) bandGain(i int, hz float64) complex128 {
	b := &e.b[i]
	if !b.want.on {
		return 1
	}
	var c [4]Biquad
	n := eqDesign(b.want.typ, b.want.slope, math.Exp2(b.f.to), b.g.to, b.q.to, e.fs, &c)
	h := complex(1, 0)
	for k := 0; k < n; k++ {
		h *= c[k].response(2 * math.Pi * hz / e.fs)
	}
	return h
}

func (e *ParamEQ) BandResponse(i int, hz float64) float64 { return dbAbs(e.bandGain(i, hz)) }

func (e *ParamEQ) Response(hz float64) EQPoint {
	h := [4]complex128{1, 1, 1, 1}
	for i := range e.b {
		g := e.bandGain(i, hz)
		for c := range h {
			if ch := e.b[i].want.ch; ch == 0 || ch == c+1 {
				h[c] *= g
			}
		}
	}
	o := dbOf(e.out.to)
	return EQPoint{dbAbs(h[0]) + o, dbAbs(h[1]) + o, dbAbs(h[2]) + o, dbAbs(h[3]) + o}
}

// ---- Banks of bells: graphic and match EQ ----

const maxBank = 31

// bellBank is a row of bells whose combined curve passes through the wanted
// gains: neighbouring bells overlap, so their gains are solved together.
type bellBank struct {
	fs        float64
	n         int
	f         [maxBank]float64
	q         float64
	c1, c2    [maxBank]float64 // cos w, cos 2w at the centres
	inv       [maxBank][maxBank]float64
	want, cur [maxBank]float64 // solved gains
	bq        [2][maxBank]Biquad
	moving    bool
}

func (b *bellBank) mag2(q *Biquad, i int) float64 {
	n := q.b0*q.b0 + q.b1*q.b1 + q.b2*q.b2 + 2*(q.b0*q.b1+q.b1*q.b2)*b.c1[i] + 2*q.b0*q.b2*b.c2[i]
	d := 1 + q.a1*q.a1 + q.a2*q.a2 + 2*(q.a1+q.a1*q.a2)*b.c1[i] + 2*q.a2*b.c2[i]
	return n / d
}

func (b *bellBank) setup(fs float64, freqs []float64, q float64) {
	b.fs, b.n, b.q = fs, len(freqs), q
	for i, f := range freqs {
		b.f[i] = math.Min(f, fs*0.45)
		w := 2 * math.Pi * b.f[i] / fs
		b.c1[i], b.c2[i] = math.Cos(w), math.Cos(2*w)
	}
	var m [maxBank][2 * maxBank]float64
	for j := 0; j < b.n; j++ {
		var t Biquad
		t.matched(protoBell(6, q), b.f[j], fs)
		for i := 0; i < b.n; i++ {
			m[i][j] = 10 * math.Log10(b.mag2(&t, i)) / 6
		}
		m[j][b.n+j] = 1
	}
	for c := 0; c < b.n; c++ { // Gauss-Jordan
		p := c
		for r := c; r < b.n; r++ {
			if math.Abs(m[r][c]) > math.Abs(m[p][c]) {
				p = r
			}
		}
		m[c], m[p] = m[p], m[c]
		if math.Abs(m[c][c]) < 1e-9 {
			m[c][c] = 1e-9
		}
		d := 1 / m[c][c]
		for k := range m[c] {
			m[c][k] *= d
		}
		for r := 0; r < b.n; r++ {
			if f := m[r][c]; r != c && f != 0 {
				for k := range m[r] {
					m[r][k] -= f * m[c][k]
				}
			}
		}
	}
	for i := 0; i < b.n; i++ {
		copy(b.inv[i][:b.n], m[i][b.n:2*b.n])
	}
}

// target solves for a curve in dB at the centres.
func (b *bellBank) target(db []float64, now bool) {
	flat := true
	var g, e [maxBank]float64
	for i := 0; i < b.n; i++ {
		e[i] = db[i]
		flat = flat && math.Abs(db[i]) < 1e-6
	}
	for it := 0; it < 4 && !flat; it++ {
		for i := 0; i < b.n; i++ {
			for j := 0; j < b.n; j++ {
				g[i] += b.inv[i][j] * e[j]
			}
			g[i] = clamp(g[i], -30, 30)
		}
		var m [maxBank]float64
		for i := range m {
			m[i] = 1
		}
		for j := 0; j < b.n; j++ {
			var t Biquad
			t.matched(protoBell(g[j], b.q), b.f[j], b.fs)
			for i := 0; i < b.n; i++ {
				m[i] *= b.mag2(&t, i)
			}
		}
		for i := 0; i < b.n; i++ {
			e[i] = db[i] - 10*math.Log10(m[i])
		}
	}
	b.want = g
	b.moving = true
	if now {
		b.cur = g
	}
	b.advance()
}

// advance moves the filters towards the target once per step of 32 frames.
func (b *bellBank) advance() {
	if !b.moving {
		return
	}
	b.moving = false
	for j := 0; j < b.n; j++ {
		if d := b.want[j] - b.cur[j]; math.Abs(d) > 0.01 {
			b.cur[j] += d * 0.12
			b.moving = true
		} else {
			b.cur[j] = b.want[j]
		}
		var t Biquad
		t.matched(protoBell(b.cur[j], b.q), b.f[j], b.fs)
		b.bq[0][j].copyCoef(&t)
		b.bq[1][j].copyCoef(&t)
	}
}

func (b *bellBank) process(x0, x1 []float64) {
	b.advance()
	for j := 0; j < b.n; j++ {
		if b.cur[j] == 0 {
			b.bq[0][j].z1, b.bq[0][j].z2, b.bq[1][j].z1, b.bq[1][j].z2 = 0, 0, 0, 0
			continue
		}
		b.bq[0][j].block(x0)
		b.bq[1][j].block(x1)
	}
}

func (b *bellBank) bandDB(j int, hz float64) float64 {
	var t Biquad
	t.matched(protoBell(b.want[j], b.q), b.f[j], b.fs)
	return dbAbs(t.response(2 * math.Pi * hz / b.fs))
}

func (b *bellBank) db(hz float64) float64 {
	var s float64
	for j := 0; j < b.n; j++ {
		if b.want[j] != 0 {
			s += b.bandDB(j, hz)
		}
	}
	return s
}

type bankEQ struct {
	fs   float64
	ps   pset
	bank bellBank
	out  smooth
	x    [2][eqStep]float64
}

func (e *bankEQ) Process(l, r []float32) {
	for len(l) > 0 {
		n := min(len(l), eqStep)
		x0, x1 := e.x[0][:n], e.x[1][:n]
		for i := range x0 {
			x0[i], x1[i] = float64(l[i]), float64(r[i])
		}
		e.bank.process(x0, x1)
		for i := range x0 {
			g := e.out.next()
			l[i], r[i] = float32(x0[i]*g), float32(x1[i]*g)
		}
		l, r = l[n:], r[n:]
	}
}

func (e *bankEQ) Tail() float64               { return 0.1 }
func (e *bankEQ) Response(hz float64) EQPoint { return allSides(e.bank.db(hz) + dbOf(e.out.to)) }

// GraphicEQ is the 10/15-band graphic EQ.
type GraphicEQ struct {
	bankEQ
	names [15]string
	mode  int
}

func newGraphicEQ(fs float64) *GraphicEQ {
	e := &GraphicEQ{bankEQ: bankEQ{fs: fs, ps: newPset("graphiceq")}, mode: -1}
	for i := range e.names {
		e.names[i] = fmt.Sprintf("g%d", i+1)
	}
	return e
}

func (e *GraphicEQ) SetParams(p Params, _ float64) {
	first := !e.ps.ok
	if !e.ps.load(p) {
		return
	}
	if m := e.ps.i("bands"); m != e.mode {
		e.mode = m
		if m == 0 {
			e.bank.setup(e.fs, catalog.GraphicBands10, 1.5)
		} else {
			e.bank.setup(e.fs, catalog.GraphicBands15, 2.3)
		}
		e.bank.want, e.bank.cur = [maxBank]float64{}, [maxBank]float64{}
	}
	var g [maxBank]float64
	for i := range e.names {
		g[i] = e.ps.f(e.names[i])
	}
	e.bank.target(g[:], first)
	e.out.set(DBToGain(e.ps.f("output")), 0.01, e.fs)
}

func (e *GraphicEQ) Bands() int                             { return e.bank.n }
func (e *GraphicEQ) BandResponse(i int, hz float64) float64 { return e.bank.bandDB(i, hz) }

// MatchEQ applies a stored curve with third-octave resolution. The curve holds
// dB values spaced evenly in pitch from 20 Hz to 20 kHz.
type MatchEQ struct {
	bankEQ
	curve [maxBank]float64
	dirty bool
}

func newMatchEQ(fs float64) *MatchEQ {
	e := &MatchEQ{bankEQ: bankEQ{fs: fs, ps: newPset("matcheq")}}
	e.bank.setup(fs, catalog.MatchBands, 3.9)
	return e
}

func (e *MatchEQ) SetData(d map[string][]float64) {
	c := d["curve"]
	e.curve, e.dirty = [maxBank]float64{}, true
	if len(c) == 0 {
		return
	}
	for i := range e.curve {
		x := float64(i) / (maxBank - 1) * float64(len(c)-1)
		k := min(int(x), len(c)-1)
		k2 := min(k+1, len(c)-1)
		e.curve[i] = c[k] + (c[k2]-c[k])*(x-float64(k))
	}
}

func (e *MatchEQ) SetParams(p Params, _ float64) {
	first := !e.ps.ok
	if !e.ps.load(p) && !e.dirty {
		return
	}
	e.dirty = false
	am, sm, lim, lo, hi := e.ps.f("amount"), e.ps.f("smoothing")*4, e.ps.f("limit"), e.ps.f("low"), e.ps.f("high")
	var g [maxBank]float64
	for i := range g {
		v := e.curve[i]
		if sm > 0 {
			var s, w float64
			for j, c := range e.curve {
				d := float64(i-j) / sm
				k := math.Exp(-d * d / 2)
				s, w = s+k*c, w+k
			}
			v = s / w
		}
		// fade out over an octave beyond the chosen range
		f := catalog.MatchBands[i]
		v *= clamp(1-math.Log2(lo/f), 0, 1) * clamp(1-math.Log2(f/hi), 0, 1)
		g[i] = clamp(v*am, -lim, lim)
	}
	e.bank.target(g[:], first)
	e.out.set(DBToGain(e.ps.f("output")), 0.01, e.fs)
}

// ---- Tilt and passive EQ: a few fixed sections ----

type sectionEQ struct {
	fs  float64
	ps  pset
	n   int
	to  [5]Biquad
	st  [2][5]Biquad
	out smooth
	x   [2][eqStep]float64
}

// glide moves coefficients part of the way each step so knob moves do not
// click. Mixing two stable second-order denominators stays stable, because
// the region of stable (a1, a2) is convex.
func (e *sectionEQ) glide() {
	for k := 0; k < e.n; k++ {
		t := &e.to[k]
		for c := range e.st {
			s := &e.st[c][k]
			if s.b0 == t.b0 && s.b1 == t.b1 && s.a1 == t.a1 && s.a2 == t.a2 && s.b2 == t.b2 {
				continue
			}
			d := math.Abs(s.b0-t.b0) + math.Abs(s.b1-t.b1) + math.Abs(s.b2-t.b2) + math.Abs(s.a1-t.a1) + math.Abs(s.a2-t.a2)
			if d < 1e-9 {
				s.copyCoef(t)
				continue
			}
			const m = 0.15
			s.b0 += (t.b0 - s.b0) * m
			s.b1 += (t.b1 - s.b1) * m
			s.b2 += (t.b2 - s.b2) * m
			s.a1 += (t.a1 - s.a1) * m
			s.a2 += (t.a2 - s.a2) * m
		}
	}
}

func (e *sectionEQ) commit(first bool) {
	if first {
		for k := 0; k < e.n; k++ {
			e.st[0][k].copyCoef(&e.to[k])
			e.st[1][k].copyCoef(&e.to[k])
		}
	}
}

func (e *sectionEQ) Process(l, r []float32) {
	for len(l) > 0 {
		n := min(len(l), eqStep)
		x0, x1 := e.x[0][:n], e.x[1][:n]
		for i := range x0 {
			x0[i], x1[i] = float64(l[i]), float64(r[i])
		}
		e.glide()
		for k := 0; k < e.n; k++ {
			e.st[0][k].block(x0)
			e.st[1][k].block(x1)
		}
		for i := range x0 {
			g := e.out.next()
			l[i], r[i] = float32(x0[i]*g), float32(x1[i]*g)
		}
		l, r = l[n:], r[n:]
	}
}

func (e *sectionEQ) Tail() float64 { return 0.1 }

func (e *sectionEQ) Response(hz float64) EQPoint {
	h := complex(e.out.to, 0)
	for k := 0; k < e.n; k++ {
		h *= e.to[k].response(2 * math.Pi * hz / e.fs)
	}
	return allSides(dbAbs(h))
}

// TiltEQ balances lows against highs.
type TiltEQ struct{ sectionEQ }

func newTiltEQ(fs float64) *TiltEQ {
	return &TiltEQ{sectionEQ{fs: fs, ps: newPset("tilteq"), n: 3}}
}

func (e *TiltEQ) SetParams(p Params, _ float64) {
	first := !e.ps.ok
	if !e.ps.load(p) {
		return
	}
	e.to[0].matched(protoTilt(e.ps.f("tilt")), e.ps.f("pivot"), e.fs)
	e.to[1].ident()
	if f := e.ps.f("lowcut"); f > 10.5 {
		e.to[1].matched(protoHP(0.7071), f, e.fs)
	}
	e.to[2].ident()
	if f := e.ps.f("highcut"); f < 21900 {
		e.to[2].matched(protoLP(0.7071), f, e.fs)
	}
	e.out.set(DBToGain(e.ps.f("output")), 0.01, e.fs)
	e.commit(first)
}

// PassiveEQ has the broad, overlapping curves of a passive programme EQ. The
// low cut sits higher and reaches further than the low boost, so using both
// leaves a lift at the bottom and a dip above it.
type PassiveEQ struct{ sectionEQ }

func newPassiveEQ(fs float64) *PassiveEQ {
	return &PassiveEQ{sectionEQ{fs: fs, ps: newPset("passiveeq"), n: 4}}
}

func (e *PassiveEQ) SetParams(p Params, _ float64) {
	first := !e.ps.ok
	if !e.ps.load(p) {
		return
	}
	lf := [4]float64{20, 30, 60, 100}[e.ps.i("lowFreq")]
	hf := [7]float64{3000, 4000, 5000, 8000, 10000, 12000, 16000}[e.ps.i("highFreq")]
	cf := [3]float64{5000, 10000, 20000}[e.ps.i("highCutFreq")]
	e.to[0].matched(protoShelf1(1.35*e.ps.f("lowBoost"), false), lf*2.2, e.fs)
	e.to[1].matched(protoShelf1(-1.75*e.ps.f("lowCut"), false), lf*4.4, e.fs)
	bw := e.ps.f("bandwidth") / 10
	e.to[2].matched(protoBell((1.8-0.7*bw)*e.ps.f("highBoost"), 1.6-1.2*bw), hf, e.fs)
	e.to[3].matched(protoShelf1(-1.6*e.ps.f("highCut"), true), cf*0.8, e.fs)
	e.out.set(DBToGain(e.ps.f("output")), 0.01, e.fs)
	e.commit(first)
}

// ---- Dynamic EQ ----

type dynBand struct {
	on                        bool
	typ                       int
	thr, slope, rng, stat     float64
	att, rel                  float64
	det                       [2]Biquad
	bp                        [2]Biquad
	lp                        [2]float64
	lpc                       float64
	env, g                    float64
	freq, q                   float64
	name                      [10]string
	gainNow, gainDB, gainWant float64
}

// DynEQ is a four-band EQ whose bands move with the level in their range.
type DynEQ struct {
	fs     float64
	ps     pset
	b      [4]dynBand
	out    smooth
	listen bool
	ctx    *Context
	gr     grMeter
	rep    map[string]float64
}

func newDynEQ(fs float64) *DynEQ {
	e := &DynEQ{fs: fs, ps: newPset("dyneq"), rep: map[string]float64{}}
	for i := range e.b {
		for k, s := range [10]string{"on", "type", "freq", "q", "gain", "threshold", "ratio", "range", "attack", "release"} {
			e.b[i].name[k] = fmt.Sprintf("b%d.%s", i+1, s)
		}
		e.b[i].g = 1
	}
	return e
}

func (e *DynEQ) SetContext(c *Context) { e.ctx = c }

func (e *DynEQ) SetParams(p Params, _ float64) {
	first := !e.ps.ok
	if !e.ps.load(p) {
		return
	}
	for i := range e.b {
		b := &e.b[i]
		f := func(k int) float64 { return e.ps.f(b.name[k]) }
		b.on, b.typ, b.freq, b.q, b.stat, b.thr = f(0) >= 0.5, int(f(1)), f(2), f(3), f(4), f(5)
		b.slope, b.rng = 1-1/f(6), f(7)
		b.att, b.rel = timeCoef(f(8)/1000, e.fs), timeCoef(f(9)/1000, e.fs)
		for c := range b.det {
			switch b.typ {
			case 0:
				b.det[c].matched(protoBP(b.q), b.freq, e.fs)
			case 1:
				b.det[c].matched(protoLP(0.7071), b.freq, e.fs)
			case 2:
				b.det[c].matched(protoHP(0.7071), b.freq, e.fs)
			}
			b.bp[c].matched(protoBP(b.q), b.freq, e.fs)
		}
		g := math.Tan(math.Pi * math.Min(b.freq, e.fs*0.45) / e.fs)
		b.lpc = g / (1 + g)
		if first {
			b.gainWant = gainOf(b.stat)
			b.g = b.gainWant
		}
	}
	e.out.set(DBToGain(e.ps.f("output")), 0.01, e.fs)
	e.listen = e.ps.on("listen")
}

func (e *DynEQ) Process(l, r []float32) {
	var kl, kr []float32
	if e.ctx != nil {
		kl, kr = e.ctx.SideL, e.ctx.SideR
	}
	gc := timeCoef(0.0003, e.fs)
	for i := range l {
		x := [2]float64{float64(l[i]), float64(r[i])}
		key := x
		if len(kl) > i {
			key = [2]float64{float64(kl[i]), float64(kr[i])}
		}
		var heard [2]float64
		var deepest float64
		for k := range e.b {
			b := &e.b[k]
			if !b.on {
				continue
			}
			d0, d1 := b.det[0].Process(key[0]), b.det[1].Process(key[1])
			heard[0], heard[1] = heard[0]+d0, heard[1]+d1
			lv := math.Max(math.Abs(d0), math.Abs(d1))
			if lv > b.env {
				b.env = lv + (b.env-lv)*b.att
			} else {
				b.env = lv + (b.env-lv)*b.rel
			}
			if i&15 == 0 {
				move := math.Min(math.Max(0, dbOf(b.env)-b.thr)*b.slope, math.Abs(b.rng))
				if b.rng < 0 {
					move = -move
				}
				b.gainDB = move
				b.gainWant = gainOf(b.stat + move)
			}
			b.g = b.gainWant + (b.g-b.gainWant)*gc
			deepest = math.Max(deepest, -b.gainDB)
			for c := range x {
				var part float64
				switch b.typ {
				case 0:
					part = b.bp[c].Process(x[c])
				default:
					v := (x[c] - b.lp[c]) * b.lpc
					lp := b.lp[c] + v
					b.lp[c] = lp + v
					part = lp
					if b.typ == 2 {
						part = x[c] - lp
					}
				}
				x[c] += (b.g - 1) * part
			}
		}
		e.gr.note(deepest)
		o := e.out.next()
		if e.listen {
			x = heard
		}
		l[i], r[i] = float32(x[0]*o), float32(x[1]*o)
	}
	for k := range e.b {
		b := &e.b[k]
		for c := range b.det {
			b.det[c].flush()
			b.bp[c].flush()
			if math.Abs(b.lp[c]) < 1e-20 {
				b.lp[c] = 0
			}
		}
		if b.env < 1e-20 {
			b.env = 0
		}
	}
}

func (e *DynEQ) Tail() float64 { return 0.1 }

func (e *DynEQ) Report() map[string]float64 {
	return map[string]float64{"gr": e.gr.gr, "maxGr": e.gr.max, "g1": e.b[0].gainDB, "g2": e.b[1].gainDB, "g3": e.b[2].gainDB, "g4": e.b[3].gainDB}
}

func (e *DynEQ) curve(hz float64, moved bool) float64 {
	s := complex(0, math.Tan(math.Pi*hz/e.fs))
	h := complex(1, 0)
	for k := range e.b {
		b := &e.b[k]
		if !b.on {
			continue
		}
		g := b.stat
		if moved {
			g += b.rng
		}
		var part complex128
		t := s / complex(math.Tan(math.Pi*math.Min(b.freq, e.fs*0.45)/e.fs), 0)
		switch b.typ {
		case 0:
			part = b.bp[0].response(2 * math.Pi * hz / e.fs)
		case 1:
			part = 1 / (1 + t)
		case 2:
			part = t / (1 + t)
		}
		h *= 1 + complex(gainOf(g)-1, 0)*part
	}
	return dbAbs(h) + dbOf(e.out.to)
}

// Response is the curve at rest.
func (e *DynEQ) Response(hz float64) EQPoint { return allSides(e.curve(hz, false)) }

// FullResponse is the curve with every band moved all the way.
func (e *DynEQ) FullResponse(hz float64) float64 { return e.curve(hz, true) }

// ---- Bass enhancer ----

// BassEnhance rebuilds bass as harmonics small speakers can play and can add
// the octave below.
type BassEnhance struct {
	fs                          float64
	ps                          pset
	lp, hp, up, subLP           [2]Biquad
	mono                        [2]Biquad
	harm, sub, color, orig, out smooth
	env                         float64
	envA, envR                  float64
	flip, last                  float64
	dc                          dcBlock
}

func newBassEnhance(fs float64) *BassEnhance {
	b := &BassEnhance{fs: fs, ps: newPset("bassenhance"), flip: 1}
	b.dc.c = 1 - 2*math.Pi*10/fs
	return b
}

func (b *BassEnhance) SetParams(p Params, _ float64) {
	if !b.ps.load(p) {
		return
	}
	f := b.ps.f("freq")
	for k := range b.mono {
		b.mono[k].SetRBJ("lp", f, butterQ(k, 4), 0, b.fs)
		b.subLP[k].SetRBJ("lp", f*0.55, butterQ(k, 4), 0, b.fs)
		b.hp[k].SetRBJ("hp", f*1.1, butterQ(k, 4), 0, b.fs)
		b.up[k].SetRBJ("lp", b.ps.f("ceiling"), butterQ(k, 4), 0, b.fs)
		b.lp[k].SetRBJ("lowshelf", f, 0.7071, -24, b.fs)
	}
	b.envA, b.envR = timeCoef(0.004, b.fs), timeCoef(0.12, b.fs)
	const t = 0.01
	b.harm.set(b.ps.f("harmonics"), t, b.fs)
	b.sub.set(b.ps.f("sub"), t, b.fs)
	b.color.set(b.ps.f("color"), t, b.fs)
	b.orig.set(b.ps.f("original"), t, b.fs)
	b.out.set(DBToGain(b.ps.f("output")), t, b.fs)
}

func (b *BassEnhance) Process(l, r []float32) {
	for i := range l {
		xl, xr := float64(l[i]), float64(r[i])
		m := b.mono[1].Process(b.mono[0].Process((xl + xr) * 0.5))
		a := math.Abs(m)
		if a > b.env {
			b.env = a + (b.env-a)*b.envA
		} else {
			b.env = a + (b.env-a)*b.envR
		}
		// shape the level-normalised wave so the harmonics follow the bass evenly
		u := clamp(m/(b.env+1e-6), -1.6, 1.6)
		odd := b.color.next()
		h := (1-odd)*(u*u-0.5+0.5*u*u*u*u-0.19) + odd*(u*u*u*1.6-u*0.9)
		h = b.dc.next(h) * b.env
		h = b.hp[1].Process(b.hp[0].Process(h))
		h = b.up[1].Process(b.up[0].Process(h))
		// divide by two: flip at every upward zero crossing
		if b.last <= 0 && m > 0 {
			b.flip = -b.flip
		}
		b.last = m
		s := b.subLP[1].Process(b.subLP[0].Process(a * b.flip))
		add := h*b.harm.next()*1.8 + s*b.sub.next()*2.2
		if o := b.orig.next(); o < 1 {
			yl, yr := b.lp[0].Process(xl), b.lp[1].Process(xr)
			xl, xr = yl+(xl-yl)*o, yr+(xr-yr)*o
		}
		g := b.out.next()
		l[i], r[i] = float32((xl+add)*g), float32((xr+add)*g)
	}
	for k := range b.mono {
		b.mono[k].flush()
		b.hp[k].flush()
		b.up[k].flush()
		b.subLP[k].flush()
		b.lp[k].flush()
	}
	if b.env < 1e-20 {
		b.env = 0
	}
}

func (b *BassEnhance) Tail() float64 { return 0.2 }
