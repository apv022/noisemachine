package dsp

import (
	"fmt"
	"math"
)

// Effect processes stereo audio in place.
type Effect interface {
	SetParams(p Params, tempo float64)
	Process(l, r []float32)
	// Tail is how long (seconds) the effect may ring after its input stops.
	Tail() float64
}

// Latent effects delay their output; the renderer compensates.
type Latent interface{ Latency() int }

// NewEffect builds an effect by catalog type.
func NewEffect(typ string, fs float64, seed uint64) (Effect, error) {
	if f, ok := fxCtors[typ]; ok {
		return f(fs, seed), nil
	}
	switch typ {
	case "eq":
		return &EQ{fs: fs}, nil
	case "filter":
		return &FilterFX{fs: fs, lfo: [2]LFO{{Phase: 0}, {Phase: 0.25}}}, nil
	case "compressor":
		return &Compressor{fs: fs}, nil
	case "limiter":
		return NewLimiter(fs), nil
	case "saturation":
		return &Saturation{fs: fs}, nil
	case "delay":
		return NewDelay(fs, seed), nil
	case "reverb":
		return NewReverb(fs, seed), nil
	case "chorus":
		return NewChorus(fs), nil
	case "phaser":
		return &Phaser{fs: fs}, nil
	case "bitcrush":
		return &Bitcrush{}, nil
	case "utility":
		return &Utility{}, nil
	}
	return nil, fmt.Errorf("unknown effect %q", typ)
}

// ---- EQ ----

// EQ is a five-band equaliser.
type EQ struct {
	fs    float64
	key   [10]float64
	bands [2][5]Biquad
	out   float64
	set   bool
}

func (e *EQ) SetParams(p Params, _ float64) {
	k := [10]float64{p.Get("lowcut", 10), p.Get("highcut", 22000), p.Get("lowGain", 0), p.Get("lowFreq", 120),
		p.Get("midGain", 0), p.Get("midFreq", 1000), p.Get("midQ", 0.8), p.Get("highGain", 0), p.Get("highFreq", 8000), p.Get("output", 0)}
	if e.set && k == e.key {
		return
	}
	e.key, e.set = k, true
	for c := 0; c < 2; c++ {
		b := &e.bands[c]
		b[0].SetRBJ("hp", k[0], 0.7071, 0, e.fs)
		b[1].SetRBJ("lp", math.Min(k[1], e.fs*0.49), 0.7071, 0, e.fs)
		b[2].SetRBJ("lowshelf", k[3], 0.7071, k[2], e.fs)
		b[3].SetRBJ("peak", k[5], k[6], k[4], e.fs)
		b[4].SetRBJ("highshelf", k[8], 0.7071, k[7], e.fs)
	}
	e.out = DBToGain(k[9])
}

func (e *EQ) Process(l, r []float32) {
	lowcutOn := e.key[0] > 10.5
	highcutOn := e.key[1] < math.Min(21999, e.fs*0.45)
	for c, ch := range [2][]float32{l, r} {
		b := &e.bands[c]
		for i, x := range ch {
			y := float64(x)
			if lowcutOn {
				y = b[0].Process(y)
			}
			if highcutOn {
				y = b[1].Process(y)
			}
			if e.key[2] != 0 {
				y = b[2].Process(y)
			}
			if e.key[4] != 0 {
				y = b[3].Process(y)
			}
			if e.key[7] != 0 {
				y = b[4].Process(y)
			}
			ch[i] = float32(y * e.out)
		}
	}
}

func (e *EQ) Tail() float64 { return 0.05 }

// ---- Resonant filter ----

// FilterFX is a modulated state-variable filter.
type FilterFX struct {
	fs                                   float64
	mode                                 int
	cutoff, res, drive                   float64
	lfoRate, lfoDepth, lfoStereo, follow float64
	lfoShape                             int
	lfo                                  [2]LFO
	svf                                  [2]SVF
	envF                                 float64
}

func (f *FilterFX) SetParams(p Params, _ float64) {
	f.mode = int(p.Get("type", 0)) + 1 // 0 lowpass, 1 highpass, 2 bandpass, 3 notch
	f.cutoff = p.Get("cutoff", 1200)
	f.res = p.Get("resonance", 0.5)
	f.drive = p.Get("drive", 0)
	f.lfoRate = p.Get("lfoRate", 0.25)
	f.lfoDepth = p.Get("lfoDepth", 0)
	f.lfoShape = int(p.Get("lfoShape", 0))
	f.lfoStereo = p.Get("lfoStereo", 0.25)
	f.follow = p.Get("follow", 0)
}

func (f *FilterFX) Process(l, r []float32) {
	n := len(l)
	var coef [2]SVFCoef
	attack := math.Exp(-1 / (0.005 * f.fs))
	release := math.Exp(-1 / (0.15 * f.fs))
	f.lfo[1].Phase = math.Mod(f.lfo[0].Phase+f.lfoStereo, 1)
	for i := 0; i < n; i++ {
		lv := math.Abs(float64(l[i])) + math.Abs(float64(r[i]))
		if lv > f.envF {
			f.envF = lv + (f.envF-lv)*attack
		} else {
			f.envF = lv + (f.envF-lv)*release
		}
		if i%ctrlEvery == 0 {
			for c := 0; c < 2; c++ {
				m := f.lfo[c].Tick(f.lfoShape, f.lfoRate*ctrlEvery/f.fs)
				oct := m*f.lfoDepth + f.follow*math.Min(f.envF, 2)
				coef[c] = NewSVFCoef(f.cutoff*math.Pow(2, oct), f.res, f.fs)
			}
			f.lfo[1].Phase = math.Mod(f.lfo[0].Phase+f.lfoStereo, 1)
		}
		xl, xr := float64(l[i]), float64(r[i])
		if f.drive > 0 {
			g := 1 + 6*f.drive
			xl, xr = SoftClip(xl*g)/math.Sqrt(g), SoftClip(xr*g)/math.Sqrt(g)
		}
		l[i] = float32(f.svf[0].Process(xl, coef[0], f.mode))
		r[i] = float32(f.svf[1].Process(xr, coef[1], f.mode))
	}
}

func (f *FilterFX) Tail() float64 { return 0.1 + f.res*0.4 }

// ---- Compressor ----

// Compressor is a stereo-linked RMS compressor.
type Compressor struct {
	fs                                 float64
	thr, ratio, att, rel, knee, makeup float64
	rms, gr                            float64
	// GainReduction holds the deepest reduction (dB, positive) since the last read.
	MaxReduction float64
}

func (c *Compressor) SetParams(p Params, _ float64) {
	c.thr = p.Get("threshold", -18)
	c.ratio = p.Get("ratio", 3)
	c.att = math.Exp(-1 / (p.Get("attack", 10) / 1000 * c.fs))
	c.rel = math.Exp(-1 / (p.Get("release", 120) / 1000 * c.fs))
	c.knee = p.Get("knee", 6)
	c.makeup = p.Get("makeup", 0)
}

func (c *Compressor) gainComputer(x float64) float64 {
	over := x - c.thr
	if 2*over < -c.knee {
		return 0
	}
	if c.knee > 0 && 2*math.Abs(over) <= c.knee {
		t := over + c.knee/2
		return (1/c.ratio - 1) * t * t / (2 * c.knee)
	}
	return over * (1/c.ratio - 1)
}

func (c *Compressor) Process(l, r []float32) {
	rmsCoef := math.Exp(-1 / (0.005 * c.fs))
	mk := c.makeup
	for i := range l {
		x := math.Max(float64(l[i])*float64(l[i]), float64(r[i])*float64(r[i]))
		c.rms = x + (c.rms-x)*rmsCoef
		lvl := 10 * math.Log10(c.rms+1e-12)
		target := -c.gainComputer(lvl) // positive dB reduction
		if target > c.gr {
			c.gr = target + (c.gr-target)*c.att
		} else {
			c.gr = target + (c.gr-target)*c.rel
		}
		if c.gr > c.MaxReduction {
			c.MaxReduction = c.gr
		}
		g := math.Pow(10, (mk-c.gr)/20)
		l[i] = float32(float64(l[i]) * g)
		r[i] = float32(float64(r[i]) * g)
	}
}

func (c *Compressor) Tail() float64 { return 0.05 }

// ---- Limiter ----

// Limiter is a look-ahead peak limiter that guarantees |out| <= ceiling
// (sample peak) by min-holding the required gain over the look-ahead window
// and box-averaging it.
type Limiter struct {
	fs                   float64
	ceil, input, relCoef float64
	L                    int
	dl, dr               []float64 // delay rings
	req                  []float64 // ring of required gains for min-hold
	box                  []float64 // ring for box filter
	pos                  int
	boxSum               float64
	dqIdx                []int
	dqVal                []float64
	t                    int
	g                    float64
	MaxReduction         float64
}

// NewLimiter allocates for up to 10 ms look-ahead.
func NewLimiter(fs float64) *Limiter {
	return &Limiter{fs: fs, g: 1, ceil: DBToGain(-1)}
}

func (lm *Limiter) SetParams(p Params, _ float64) {
	lm.ceil = DBToGain(p.Get("ceiling", -1))
	lm.input = DBToGain(p.Get("input", 0))
	lm.relCoef = math.Exp(-1 / (p.Get("release", 80) / 1000 * lm.fs))
	L := int(p.Get("lookahead", 5) / 1000 * lm.fs)
	if L < 4 {
		L = 4
	}
	if L != lm.L {
		lm.L = L
		lm.dl = make([]float64, L)
		lm.dr = make([]float64, L)
		lm.box = make([]float64, L)
		for i := range lm.box {
			lm.box[i] = 1
		}
		lm.boxSum = float64(L)
		lm.dqIdx, lm.dqVal = nil, nil
		lm.pos = 0
	}
}

func (lm *Limiter) Process(l, r []float32) {
	L := lm.L
	for i := range l {
		xl, xr := float64(l[i])*lm.input, float64(r[i])*lm.input
		pk := math.Max(math.Abs(xl), math.Abs(xr))
		req := 1.0
		if pk > lm.ceil {
			req = lm.ceil / pk
		}
		// sliding minimum of req over the last L samples
		for len(lm.dqVal) > 0 && lm.dqVal[len(lm.dqVal)-1] >= req {
			lm.dqVal = lm.dqVal[:len(lm.dqVal)-1]
			lm.dqIdx = lm.dqIdx[:len(lm.dqIdx)-1]
		}
		lm.dqVal = append(lm.dqVal, req)
		lm.dqIdx = append(lm.dqIdx, lm.t)
		for lm.dqIdx[0] <= lm.t-L {
			lm.dqVal = lm.dqVal[1:]
			lm.dqIdx = lm.dqIdx[1:]
		}
		minHold := lm.dqVal[0]
		// box filter over L samples
		lm.boxSum += minHold - lm.box[lm.pos]
		lm.box[lm.pos] = minHold
		avg := lm.boxSum / float64(L)
		if avg < lm.g {
			lm.g = avg
		} else {
			lm.g = avg + (lm.g-avg)*lm.relCoef
		}
		// delay audio by L-1 samples
		outL, outR := lm.dl[lm.pos], lm.dr[lm.pos]
		lm.dl[lm.pos], lm.dr[lm.pos] = xl, xr
		lm.pos++
		if lm.pos >= L {
			lm.pos = 0
		}
		lm.t++
		yl, yr := outL*lm.g, outR*lm.g
		// numerical safety
		yl = math.Max(-lm.ceil, math.Min(lm.ceil, yl))
		yr = math.Max(-lm.ceil, math.Min(lm.ceil, yr))
		red := -20 * math.Log10(math.Max(lm.g, 1e-6))
		if red > lm.MaxReduction {
			lm.MaxReduction = red
		}
		l[i], r[i] = float32(yl), float32(yr)
	}
}

// Latency is the look-ahead delay in samples (L-1... aligned to L here).
func (lm *Limiter) Latency() int { return lm.L }

func (lm *Limiter) Tail() float64 { return float64(lm.L)/lm.fs + 0.01 }

// ---- Saturation ----

var halfband = []float64{-0.00135, 0, 0.00845, 0, -0.03306, 0, 0.12366, 0.5, 0.12366, 0, -0.03306, 0, 0.00845, 0, -0.00135}

// Saturation is a 2x oversampled waveshaper.
type Saturation struct {
	fs               float64
	drive, tone, out float64
	mode             int
	upHist, dnHist   [2][]float64
	lpState          [2]float64
}

func (s *Saturation) SetParams(p Params, _ float64) {
	s.drive = DBToGain(p.Get("drive", 6))
	s.mode = int(p.Get("mode", 0))
	s.tone = p.Get("tone", 0)
	s.out = DBToGain(p.Get("output", 0))
	if s.upHist[0] == nil {
		for c := 0; c < 2; c++ {
			s.upHist[c] = make([]float64, len(halfband))
			s.dnHist[c] = make([]float64, len(halfband))
		}
	}
}

func (s *Saturation) shape(x float64) float64 {
	switch s.mode {
	case 1: // tape: asymmetric soft saturation
		b := 0.15
		return (math.Tanh(x+b) - math.Tanh(b)) / (1 - math.Tanh(b)*math.Tanh(b))
	case 2: // wavefold
		return math.Sin(x * math.Pi / 2)
	}
	return math.Tanh(x)
}

func fir(h []float64, hist []float64, x float64) float64 {
	copy(hist[1:], hist[:len(hist)-1])
	hist[0] = x
	var y float64
	for i, c := range h {
		y += c * hist[i]
	}
	return y
}

func (s *Saturation) Process(l, r []float32) {
	norm := 1 / math.Tanh(math.Min(s.drive, 4))
	if s.mode == 2 {
		norm = 1
	}
	lpc := math.Exp(-2 * math.Pi * 1200 / s.fs)
	for c, ch := range [2][]float32{l, r} {
		for i, x := range ch {
			in := float64(x) * s.drive
			// zero-stuffed 2x upsample through the half-band filter (gain 2)
			a := s.shape(2 * fir(halfband, s.upHist[c], in))
			b := s.shape(2 * fir(halfband, s.upHist[c], 0))
			fir(halfband, s.dnHist[c], a)
			y := fir(halfband, s.dnHist[c], b)
			y *= norm
			// tilt tone: split at 1.2 kHz
			s.lpState[c] = y + (s.lpState[c]-y)*lpc
			low := s.lpState[c]
			high := y - low
			y = low*(1-0.6*s.tone) + high*(1+0.6*s.tone)
			ch[i] = float32(y * s.out)
		}
	}
}

func (s *Saturation) Tail() float64 { return 0.01 }

// Latency of the two half-band filters, in base-rate samples.
func (s *Saturation) Latency() int { return 7 }

// ---- Tape delay ----

// Delay is a tape-style delay.
type Delay struct {
	fs                          float64
	lines                       [2]*DelayLine
	time, fb, wow, flutter, sat float64
	tone, lowcut                float64
	ping                        bool
	cur                         float64
	wowPh, flPh                 float64
	lp, hp                      [2]float64
	rng                         *Rand
	flTarget, flVal             float64
	tempo                       float64
}

var syncBeats = []float64{0, 0.125, 1.0 / 6, 0.25, 0.375, 1.0 / 3, 0.5, 0.75, 2.0 / 3, 1, 1.5, 2, 4}

// NewDelay allocates a 4 second delay.
func NewDelay(fs float64, seed uint64) *Delay {
	return &Delay{fs: fs, lines: [2]*DelayLine{NewDelayLine(int(fs * 4.2)), NewDelayLine(int(fs * 4.2))}, rng: NewRand(seed + 5)}
}

func (d *Delay) SetParams(p Params, tempo float64) {
	sync := int(p.Get("sync", 7))
	if sync > 0 && sync < len(syncBeats) {
		d.time = syncBeats[sync] * 60 / tempo
	} else {
		d.time = p.Get("time", 350) / 1000
	}
	if d.time > 4 {
		d.time = 4
	}
	d.fb = p.Get("feedback", 0.45)
	d.tone = p.Get("tone", 5000)
	d.lowcut = p.Get("lowcut", 80)
	d.wow = p.Get("wow", 0.15)
	d.flutter = p.Get("flutter", 0.1)
	d.sat = p.Get("saturate", 0.3)
	d.ping = p.Get("pingpong", 0) >= 0.5
	d.tempo = tempo
	if d.cur == 0 {
		d.cur = d.time * d.fs
	}
}

func (d *Delay) Process(l, r []float32) {
	fs := d.fs
	target := d.time * fs
	smooth := math.Exp(-1 / (0.08 * fs))
	lpc := math.Exp(-2 * math.Pi * d.tone / fs)
	hpc := math.Exp(-2 * math.Pi * d.lowcut / fs)
	for i := range l {
		d.cur = target + (d.cur-target)*smooth
		d.wowPh += 0.55 / fs
		d.flPh += 1
		if d.flPh > fs/40 {
			d.flPh = 0
			d.flTarget = d.rng.Bipolar()
		}
		d.flVal += (d.flTarget - d.flVal) * 0.002
		mod := d.wow*0.003*fs*math.Sin(2*math.Pi*d.wowPh) + d.flutter*0.0004*fs*d.flVal
		t := d.cur + mod
		yl := d.lines[0].Read(t)
		yr := d.lines[1].Read(t)
		var fbl, fbr float64
		for c, y := range [2]float64{yl, yr} {
			d.lp[c] = y + (d.lp[c]-y)*lpc
			v := d.lp[c]
			d.hp[c] = v + (d.hp[c]-v)*hpc
			v -= d.hp[c]
			if d.sat > 0 {
				g := 1 + 3*d.sat
				v = SoftClip(v*g) / g
			}
			if c == 0 {
				fbl = v
			} else {
				fbr = v
			}
		}
		xl, xr := float64(l[i]), float64(r[i])
		if d.ping {
			d.lines[0].Write((xl+xr)*0.5 + fbr*d.fb)
			d.lines[1].Write(fbl * d.fb)
		} else {
			d.lines[0].Write(xl + fbl*d.fb)
			d.lines[1].Write(xr + fbr*d.fb)
		}
		l[i] = float32(yl)
		r[i] = float32(yr)
	}
}

func (d *Delay) Tail() float64 {
	if d.fb <= 0.001 {
		return d.time + 0.05
	}
	t := d.time * math.Log(0.0005) / math.Log(d.fb)
	return math.Min(30, t+d.time)
}

// WetOnly marks effects whose Process output is wet signal only (the mix
// wrapper adds the dry path). Delay and reverb are wet-only.
type WetOnly interface{ WetOnly() }

func (d *Delay) WetOnly() {}

// ---- Reverb ----

var fdnBase = [8]float64{1031, 1327, 1523, 1801, 2063, 2311, 2591, 2833}
var apBase = [4]float64{142, 379, 107, 277}

// Reverb is an 8-line FDN with input diffusion.
type Reverb struct {
	fs                                 float64
	lines                              [8]*DelayLine
	lens                               [8]float64
	gains                              [8]float64
	damp                               [8]float64
	ap                                 [4]*DelayLine
	apLen                              [4]float64
	pre                                *DelayLine
	preLen                             float64
	size, decay, damping, width, modul float64
	lowcut                             float64
	hpState                            float64
	modPh                              float64
}

// NewReverb allocates buffers sized for the largest room.
func NewReverb(fs float64, seed uint64) *Reverb {
	rv := &Reverb{fs: fs, pre: NewDelayLine(int(fs * 0.32))}
	scale := fs / 48000
	for i := range rv.lines {
		rv.lines[i] = NewDelayLine(int(fdnBase[i]*2.2*scale) + 64)
	}
	for i := range rv.ap {
		rv.ap[i] = NewDelayLine(int(apBase[i]*2*scale) + 8)
	}
	_ = seed
	return rv
}

func (rv *Reverb) SetParams(p Params, _ float64) {
	rv.size = p.Get("size", 0.6)
	rv.decay = p.Get("decay", 2.5)
	rv.damping = p.Get("damping", 0.4)
	rv.width = p.Get("width", 1)
	rv.modul = p.Get("modulation", 0.3)
	rv.lowcut = p.Get("lowcut", 80)
	rv.preLen = p.Get("predelay", 12) / 1000 * rv.fs
	scale := rv.fs / 48000 * (0.35 + 1.75*rv.size)
	for i := range rv.lens {
		rv.lens[i] = fdnBase[i] * scale
		rv.gains[i] = math.Pow(10, -3*rv.lens[i]/(rv.decay*rv.fs))
	}
	for i := range rv.apLen {
		rv.apLen[i] = apBase[i] * rv.fs / 48000 * (0.6 + 0.8*rv.size)
	}
}

func (rv *Reverb) Process(l, r []float32) {
	dc := 0.05 + 0.9*rv.damping
	hpc := math.Exp(-2 * math.Pi * rv.lowcut / rv.fs)
	var x [8]float64
	for i := range l {
		in := (float64(l[i]) + float64(r[i])) * 0.5
		rv.hpState = in + (rv.hpState-in)*hpc
		in -= rv.hpState
		pd := rv.pre.Read(math.Max(1, rv.preLen))
		rv.pre.Write(in)
		// input diffusion
		s := pd
		for k := 0; k < 4; k++ {
			d := rv.ap[k].Read(rv.apLen[k])
			v := s + 0.6*d
			rv.ap[k].Write(v)
			s = d - 0.6*v
		}
		rv.modPh += 0.7 / rv.fs
		m := math.Sin(2*math.Pi*rv.modPh) * rv.modul * 8
		for k := 0; k < 8; k++ {
			t := rv.lens[k]
			if k == 1 {
				t += m
			} else if k == 6 {
				t -= m
			}
			y := rv.lines[k].Read(t)
			rv.damp[k] = y + (rv.damp[k]-y)*dc
			x[k] = rv.damp[k] * rv.gains[k]
		}
		// Householder mixing
		var sum float64
		for k := 0; k < 8; k++ {
			sum += x[k]
		}
		sum *= 0.25
		for k := 0; k < 8; k++ {
			rv.lines[k].Write(x[k] - sum + s*0.35)
		}
		ol := (x[0] + x[2] + x[4] + x[6]) * 0.7
		or := (x[1] + x[3] + x[5] + x[7]) * 0.7
		mid := (ol + or) * 0.5
		side := (ol - or) * 0.5 * rv.width
		l[i] = float32(mid + side)
		r[i] = float32(mid - side)
	}
}

func (rv *Reverb) Tail() float64 { return math.Min(40, rv.decay*1.5+rv.preLen/rv.fs+0.1) }

func (rv *Reverb) WetOnly() {}

// ---- Chorus / flanger ----

// Chorus is a quadrature-modulated stereo delay.
type Chorus struct {
	fs                     float64
	lines                  [2]*DelayLine
	rate, depth, delay, fb float64
	ph                     float64
	lastL, lastR           float64
}

// NewChorus allocates 60 ms of delay.
func NewChorus(fs float64) *Chorus {
	return &Chorus{fs: fs, lines: [2]*DelayLine{NewDelayLine(int(fs * 0.06)), NewDelayLine(int(fs * 0.06))}}
}

func (c *Chorus) SetParams(p Params, _ float64) {
	c.rate = p.Get("rate", 0.6)
	c.depth = p.Get("depth", 3)
	c.delay = p.Get("delay", 12)
	c.fb = p.Get("feedback", 0)
}

func (c *Chorus) Process(l, r []float32) {
	for i := range l {
		c.ph += c.rate / c.fs
		if c.ph >= 1 {
			c.ph--
		}
		ml := (c.delay + c.depth*0.5*(1+math.Sin(2*math.Pi*c.ph))) / 1000 * c.fs
		mr := (c.delay + c.depth*0.5*(1+math.Cos(2*math.Pi*c.ph))) / 1000 * c.fs
		yl := c.lines[0].Read(ml)
		yr := c.lines[1].Read(mr)
		c.lines[0].Write(float64(l[i]) + yl*c.fb)
		c.lines[1].Write(float64(r[i]) + yr*c.fb)
		l[i] = float32(yl)
		r[i] = float32(yr)
	}
}

func (c *Chorus) Tail() float64 { return 0.1 + math.Abs(c.fb)*0.5 }

func (c *Chorus) WetOnly() {}

// ---- Phaser ----

// Phaser is a chain of modulated first-order all-passes.
type Phaser struct {
	fs                      float64
	rate, depth, fb, center float64
	stages                  int
	ph                      float64
	z                       [2][12]float64
	last                    [2]float64
}

func (ph *Phaser) SetParams(p Params, _ float64) {
	ph.rate = p.Get("rate", 0.3)
	ph.depth = p.Get("depth", 0.7)
	ph.stages = int(p.Get("stages", 6))
	ph.fb = p.Get("feedback", 0.4)
	ph.center = p.Get("center", 800)
}

func (ph *Phaser) Process(l, r []float32) {
	for i := range l {
		ph.ph += ph.rate / ph.fs
		if ph.ph >= 1 {
			ph.ph--
		}
		for c, ch := range [2][]float32{l, r} {
			off := 0.0
			if c == 1 {
				off = 0.25
			}
			m := math.Sin(2 * math.Pi * (ph.ph + off))
			f := ph.center * math.Pow(2, m*ph.depth*2.5)
			t := math.Tan(math.Pi * math.Min(f, ph.fs*0.45) / ph.fs)
			a := (t - 1) / (t + 1)
			x := float64(ch[i]) + ph.last[c]*ph.fb
			for s := 0; s < ph.stages; s++ {
				y := a*x + ph.z[c][s]
				ph.z[c][s] = x - a*y
				x = y
			}
			ph.last[c] = x
			ch[i] = float32((float64(ch[i]) + x) * 0.5)
		}
	}
}

func (ph *Phaser) Tail() float64 { return 0.05 }

// ---- Bitcrusher ----

// Bitcrush reduces resolution and rate.
type Bitcrush struct {
	bits   float64
	down   int
	cnt    int
	hl, hr float32
}

func (b *Bitcrush) SetParams(p Params, _ float64) {
	b.bits = p.Get("bits", 8)
	b.down = int(p.Get("downsample", 4))
	if b.down < 1 {
		b.down = 1
	}
}

func (b *Bitcrush) Process(l, r []float32) {
	q := math.Pow(2, b.bits-1)
	for i := range l {
		if b.cnt == 0 {
			b.hl = float32(math.Round(float64(l[i])*q) / q)
			b.hr = float32(math.Round(float64(r[i])*q) / q)
		}
		b.cnt++
		if b.cnt >= b.down {
			b.cnt = 0
		}
		l[i], r[i] = b.hl, b.hr
	}
}

func (b *Bitcrush) Tail() float64 { return 0 }

// ---- Utility ----

// Utility handles gain, width, polarity and mono.
type Utility struct {
	gain, width  float64
	invert, mono bool
}

func (u *Utility) SetParams(p Params, _ float64) {
	u.gain = DBToGain(p.Get("gain", 0))
	u.width = p.Get("width", 1)
	u.invert = p.Get("invert", 0) >= 0.5
	u.mono = p.Get("mono", 0) >= 0.5
}

func (u *Utility) Process(l, r []float32) {
	g := u.gain
	if u.invert {
		g = -g
	}
	w := u.width
	if u.mono {
		w = 0
	}
	for i := range l {
		m := (float64(l[i]) + float64(r[i])) * 0.5
		s := (float64(l[i]) - float64(r[i])) * 0.5 * w
		l[i] = float32((m + s) * g)
		r[i] = float32((m - s) * g)
	}
}

func (u *Utility) Tail() float64 { return 0 }

// StaticOutput returns the settled output in dB for a steady RMS level in dB.
func (c *Compressor) StaticOutput(input float64) float64 {
	return input + c.gainComputer(input) + c.makeup
}
