package dsp

import "math"

func init() {
	for _, typ := range []string{"pitchshift", "octaver", "detune", "granular", "comb"} {
		RegisterEffect(typ, func(fs float64, seed uint64) Effect {
			e := &texture{kind: typ, fs: fs, rng: NewRand(seed)}
			for i := range e.line {
				e.line[i] = spcMakeLine(int(fs*2) + 8)
			}
			return e
		})
	}
	for _, typ := range []string{"formant", "resonator", "vocoder"} {
		RegisterEffect(typ, func(fs float64, _ uint64) Effect { return &voiceBank{kind: typ, fs: fs} })
	}
}

type texture struct {
	kind                              string
	fs, span, feedback, step, scatter float64
	freeze                            bool
	line                              [2]spcLine
	phase, delta                      [2]float64
	rng                               *Rand
	grains                            [4]textureGrain
}
type textureGrain struct {
	phase, offset float64
	started       bool
}

func (e *texture) Tail() float64 { return 2 }
func (e *texture) SetParams(p Params, _ float64) {
	e.span = .05 * e.fs
	shift := p.Get("semitones", 0) + p.Get("fine", 0)/100
	switch e.kind {
	case "octaver":
		shift = 24*p.Get("octave", 0) - 12
	case "detune":
		shift = p.Get("cents", 9) / 100
	case "comb":
		e.feedback = p.Get("feedback", .65)
		e.span = e.fs / p.Get("frequency", 220)
		return
	case "granular":
		e.span = e.fs * p.Get("size", 70) / 1000
		e.step = math.Exp2(shift / 12)
		e.freeze = spcOn(p, "freeze")
		e.scatter = p.Get("scatter", .5)
		return
	}
	e.delta[0] = (1 - math.Exp2(shift/12)) / e.span
	e.delta[1] = e.delta[0]
	if e.kind == "detune" {
		e.delta[1] = (1 - math.Exp2(-shift/12)) / e.span
	}
}
func (e *texture) Process(l, r []float32) {
	if e.kind == "granular" {
		e.grainBlock(l, r)
		return
	}
	for ch, x := range [2][]float32{l, r} {
		d := &e.line[ch]
		if e.kind == "comb" {
			for i, v := range x {
				echo := d.cubic(e.span)
				d.write(float32(spcTanh(float64(v) + echo*e.feedback)))
				x[i] = float32(.5 * (float64(v) + echo))
			}
			continue
		}
		p := e.phase[ch]
		for i, v := range x {
			w := .5 - .5*spcCos(p)
			a, b := d.cubic(3+p*e.span), d.cubic(3+spcFrac(p+.5)*e.span)
			d.write(v)
			x[i] = float32(a*w + b*(1-w))
			p = spcFrac(p + e.delta[ch])
		}
		e.phase[ch] = p
	}
}
func (e *texture) grainBlock(l, r []float32) {
	for i := range l {
		var a, b float64
		for j := range e.grains {
			g := &e.grains[j]
			if !g.started || g.phase >= 1 {
				if !g.started {
					g.phase = float64(j) / 4
				} else {
					g.phase--
				}
				g.started = true
				g.offset = 4 + e.span*e.step + e.rng.Float()*e.scatter*e.fs*.18
			}
			w := .25 - .25*spcCos(g.phase)
			a += w * e.line[0].cubic(g.offset)
			b += w * e.line[1].cubic(g.offset)
			g.phase += 1 / e.span
			g.offset -= e.step
			if !e.freeze {
				g.offset++
			}
			if g.offset < 3 {
				g.phase = 1
			}
		}
		if !e.freeze {
			e.line[0].write(l[i])
			e.line[1].write(r[i])
		}
		l[i], r[i] = float32(a), float32(b)
	}
}

type voiceBank struct {
	kind                   string
	fs, hz, phase, release float64
	coef                   [8]SVFCoef
	filter                 [2][8]SVF
	env                    [8]float64
	sideL, sideR           []float32
}

func (e *voiceBank) Tail() float64         { return 1 }
func (e *voiceBank) SetContext(c *Context) { e.sideL, e.sideR = c.SideL, c.SideR }
func (e *voiceBank) SetParams(p Params, _ float64) {
	e.hz = p.Get("frequency", 110)
	if e.kind == "vocoder" {
		e.release = 1 - spcTC(p.Get("release", 65), e.fs)
		for j, h := range [...]float64{120, 215, 380, 670, 1180, 2100, 3700, 6500} {
			e.coef[j] = NewSVFCoef(h, .77, e.fs)
		}
		return
	}
	vowels := [5][3]float64{{800, 1150, 2900}, {500, 1750, 2450}, {270, 2290, 3010}, {500, 840, 2410}, {300, 870, 2240}}
	for j := 0; j < 3; j++ {
		hz := e.hz * (1 + float64(j)*p.Get("spread", 1))
		res := .85 + .145*p.Get("decay", .65)
		if e.kind == "formant" {
			hz = vowels[int(p.Get("vowel", 0))][j] * math.Exp2(p.Get("size", 0)/12)
			res = .93
		}
		e.coef[j] = NewSVFCoef(hz, res, e.fs)
	}
}
func (e *voiceBank) Process(l, r []float32) {
	if e.kind != "vocoder" {
		for ch, x := range [2][]float32{l, r} {
			for i, v := range x {
				var y float64
				for j := 0; j < 3; j++ {
					c := e.coef[j]
					y += c.k * e.filter[ch][j].Process(float64(v), c, 3)
				}
				x[i] = float32(spcTanh(y))
			}
		}
		return
	}
	for i := range l {
		x := float64(l[i]+r[i]) * .5
		carrier := e.phase*2 - 1
		if i < len(e.sideL) && i < len(e.sideR) {
			carrier = float64(e.sideL[i]+e.sideR[i]) * .5
		}
		e.phase = spcFrac(e.phase + e.hz/e.fs)
		var y float64
		for j, c := range e.coef {
			m := math.Abs(c.k * e.filter[0][j].Process(x, c, 3))
			e.env[j] = math.Max(m, e.env[j]*e.release)
			y += e.env[j] * c.k * e.filter[1][j].Process(carrier, c, 3)
		}
		l[i] = float32(spcTanh(y * 3))
		r[i] = l[i]
	}
	e.sideL, e.sideR = nil, nil
}
