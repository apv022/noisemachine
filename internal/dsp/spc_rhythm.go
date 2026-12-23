package dsp

import "math"

type rhythmFX struct {
	spcClock
	kind                             string
	fs, rate, ph, gate, drive, steps float64
	sync, count, hold, tick, index   int
	last                             [2]float32
	line                             [2]spcLine
	filters                          [2][2]SVF
	coef                             [4]SVFCoef
}

func init() {
	for _, typ := range []string{"beatrepeat", "stutter", "reverser", "tapestop", "trancegate", "stepfilter", "lofi", "radio"} {
		RegisterEffect(typ, func(fs float64, _ uint64) Effect {
			e := &rhythmFX{kind: typ, fs: fs}
			switch typ {
			case "stutter", "beatrepeat", "reverser", "tapestop":
				for j := range e.line {
					e.line[j] = spcMakeLine(int(fs*4) + 8)
				}
			}
			return e
		})
	}
}
func (e *rhythmFX) Tail() float64 {
	switch e.kind {
	case "reverser", "stutter", "tapestop":
		return 2
	case "beatrepeat":
		return math.Min(32, e.secs(e.sync, 1/e.rate)*float64(e.count))
	}
	return .04
}
func (e *rhythmFX) SetParams(p Params, tempo float64) {
	e.tempo = tempo
	e.rate = p.Get("rate", 4)
	e.sync = int(p.Get("sync", 6))
	e.count = int(p.Get("count", 4))
	e.gate = p.Get("gate", .65)
	switch e.kind {
	case "stepfilter":
		for j, v := range [...]float64{.5, 2, 5, 1} {
			e.coef[j] = NewSVFCoef(v*p.Get("cutoff", 700), .9*p.Get("resonance", .45), e.fs)
		}
	case "lofi":
		e.hold = int(p.Get("hold", 6))
		e.steps = math.Exp2(p.Get("bits", 8) - 1)
	case "radio":
		e.drive = DBToGain(p.Get("drive", 9))
		e.coef[0] = NewSVFCoef(p.Get("low", 320), .3, e.fs)
		e.coef[1] = NewSVFCoef(p.Get("high", 3400), .3, e.fs)
	}
}

func (e *rhythmFX) Process(l, r []float32) {
	if e.kind == "radio" {
		for ch, x := range [2][]float32{l, r} {
			for i, v := range x {
				hi := e.filters[ch][0].Process(float64(v), e.coef[0], 2)
				x[i] = float32(e.filters[ch][1].Process(spcTanh(hi*e.drive), e.coef[1], 1))
			}
		}
		return
	}
	if e.kind == "lofi" {
		for i := range l {
			if e.tick == 0 {
				e.last[0] = float32(math.Round(float64(l[i])*e.steps) / e.steps)
				e.last[1] = float32(math.Round(float64(r[i])*e.steps) / e.steps)
			}
			e.tick = (e.tick + 1) % e.hold
			l[i], r[i] = e.last[0], e.last[1]
		}
		return
	}
	inc := math.Max(e.phase(&e.ph, e.sync, e.rate, e.fs), .5/e.fs)
	if e.playing && e.sync > 0 && inc > .5/e.fs {
		e.index = int(math.Floor(e.beat / spcBeats[e.sync]))
	}
	n := int(math.Round(1 / inc))
	for i := range l {
		pos := min(n-1, int(math.Round(e.ph/inc)))
		// Short fades at discontinuities keep retriggering from adding a click.
		edge := func(end float64) float64 { return clamp(math.Min(e.ph, end-e.ph)/(inc*.002*e.fs), 0, 1) }
		for ch, x := range [2][]float32{l, r} {
			v := x[i]
			d := &e.line[ch]
			switch e.kind {
			case "trancegate":
				x[i] = v * float32(edge(e.gate))
			case "stepfilter":
				x[i] = float32(spcTanh(e.filters[ch][0].Process(float64(v), e.coef[e.index&3], 1)))
			case "reverser":
				x[i] = d.at(1+2*pos) * float32(edge(1))
				d.write(v)
			case "tapestop":
				x[i] = float32(d.cubic(3+.5*e.ph*float64(pos)) * edge(1))
				d.write(v)
			case "beatrepeat", "stutter":
				if e.kind == "stutter" {
					// Four equal subdivisions of the previous beat.
					sub := max(1, n/4)
					phase := float64(pos%sub) / float64(sub)
					gate := clamp(math.Min(phase, e.gate-phase)*float64(sub)/(.002*e.fs), 0, 1)
					x[i] = d.at(n+pos-pos%sub) * float32(gate)
					d.write(v)
				} else {
					// Keep only the captured slice. The read head advances independently.
					if e.index%e.count == 0 {
						d.write(v)
					} else {
						v = d.at(n - pos)
					}
					x[i] = v * float32(edge(1))
				}
			}
		}
		e.ph += inc
		if e.ph >= 1-1e-10 {
			e.index++
			e.ph = math.Max(0, e.ph-1)
		}
	}
}
