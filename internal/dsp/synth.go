package dsp

import "math"

// Instrument is a sound source driven by note events.
type Instrument interface {
	NoteOn(id int, pitch int, vel float64)
	NoteOff(id int)
	SetParams(p Params)
	// Process adds the next len(l) frames into l and r.
	Process(l, r []float32)
	// Active reports whether any voice is still sounding.
	Active() bool
	// AllOff releases every voice.
	AllOff()
}

const ctrlEvery = 16

type synthVoice struct {
	id       int
	note     int
	vel      float64
	pitch    float64 // current (with glide)
	target   float64
	osc      [7][2]Osc
	sub      Osc
	nz       *Rand
	amp      ADSR
	fenv     ADSR
	fl, fr   SVF
	fl2, fr2 SVF
	lfo      LFO
	age      int
	drift    float64
	driftV   float64
	active   bool
	released bool
	fmEnv    float64
	order    int64
}

// Synth is the subtractive/FM engine used by keys, bass, lead and pad.
type Synth struct {
	fs        float64
	p         Params
	voices    []*synthVoice
	seed      uint64
	counter   int64
	held      []heldNote
	lfo2      LFO
	lastPitch float64
	ctr       int
	// cached control values
	ctrl synthCtrl
}

type heldNote struct {
	id, pitch int
	vel       float64
}

type synthCtrl struct {
	w1, w2                                            int
	l1, l2, sub, nz                                   float64
	pw1, pw2                                          float64
	t1, t2                                            float64 // semitone offsets
	fmRatio, fmIndex, fmDecay                         float64
	uni                                               int
	uniDet, uniSpread                                 float64
	a, d, s, r                                        float64
	fa, fd, fs_, fr                                   float64
	ftype                                             int
	cutoff, res, envAmt, keytrack                     float64
	fdrive, fvel                                      float64
	lfoRate                                           float64
	lfoShape                                          int
	lfoPitch, lfoCut, lfoAmp, lfoPan, lfoPw, lfoDelay float64
	l2Rate, l2Cut, l2Pitch, l2Pan                     float64
	drift, glide                                      float64
	mono                                              bool
	poly                                              int
	velAmt                                            float64
	tune                                              float64
	drive, level                                      float64
}

// NewSynth creates a synth at sample rate fs.
func NewSynth(fs float64, seed uint64) *Synth {
	s := &Synth{fs: fs, seed: seed, p: Params{}}
	s.lfo2.Phase = float64(seed%1000) / 1000
	s.SetParams(Params{})
	return s
}

// SetParams updates the parameters (missing names use catalog defaults).
func (s *Synth) SetParams(p Params) {
	s.p = p
	c := &s.ctrl
	c.w1 = int(p.Get("osc1.wave", 2))
	c.w2 = int(p.Get("osc2.wave", 3))
	c.l1 = p.Get("osc1.level", 0.8)
	c.l2 = p.Get("osc2.level", 0)
	c.sub = p.Get("sub.level", 0)
	c.nz = p.Get("noise.level", 0)
	c.pw1 = p.Get("osc1.pw", 0.5)
	c.pw2 = p.Get("osc2.pw", 0.5)
	c.t1 = 12*p.Get("osc1.octave", 0) + p.Get("osc1.semi", 0) + p.Get("osc1.fine", 0)/100
	c.t2 = 12*p.Get("osc2.octave", 0) + p.Get("osc2.semi", 0) + p.Get("osc2.fine", 7)/100
	c.fmRatio = p.Get("fm.ratio", 2)
	c.fmIndex = p.Get("fm.index", 3)
	c.fmDecay = p.Get("fm.decay", 0.6)
	c.uni = int(p.Get("unison.voices", 1))
	if c.uni < 1 {
		c.uni = 1
	}
	if c.uni > 7 {
		c.uni = 7
	}
	c.uniDet = p.Get("unison.detune", 10)
	c.uniSpread = p.Get("unison.spread", 0.6)
	c.a, c.d, c.s, c.r = p.Get("amp.attack", 0.005), p.Get("amp.decay", 0.3), p.Get("amp.sustain", 0.7), p.Get("amp.release", 0.3)
	c.fa, c.fd, c.fs_, c.fr = p.Get("fenv.attack", 0.005), p.Get("fenv.decay", 0.3), p.Get("fenv.sustain", 0.4), p.Get("fenv.release", 0.3)
	c.ftype = int(p.Get("filter.type", 1))
	c.cutoff = p.Get("filter.cutoff", 4000)
	c.res = p.Get("filter.resonance", 0.2)
	c.envAmt = p.Get("filter.envAmount", 0)
	c.keytrack = p.Get("filter.keytrack", 0.3)
	c.fdrive = p.Get("filter.drive", 0)
	c.fvel = p.Get("filter.velocity", 0)
	c.lfoRate = p.Get("lfo.rate", 5)
	c.lfoShape = int(p.Get("lfo.shape", 0))
	c.lfoPitch = p.Get("lfo.toPitch", 0)
	c.lfoCut = p.Get("lfo.toCutoff", 0)
	c.lfoAmp = p.Get("lfo.toAmp", 0)
	c.lfoPan = p.Get("lfo.toPan", 0)
	c.lfoPw = p.Get("lfo.toPw", 0)
	c.lfoDelay = p.Get("lfo.delay", 0.001)
	c.l2Rate = p.Get("lfo2.rate", 0.07)
	c.l2Cut = p.Get("lfo2.toCutoff", 0)
	c.l2Pitch = p.Get("lfo2.toPitch", 0)
	c.l2Pan = p.Get("lfo2.toPan", 0)
	c.drift = p.Get("drift", 0.1)
	c.glide = p.Get("glide", 0.001)
	c.mono = p.Get("mono", 0) >= 0.5
	c.poly = int(p.Get("polyphony", 16))
	if c.poly < 1 {
		c.poly = 1
	}
	c.velAmt = p.Get("velocity.amount", 0.7)
	c.tune = p.Get("tune", 0) + p.Get("fine", 0)/100
	c.drive = p.Get("drive", 0)
	c.level = p.Get("level", 0.7)
}

// NoteOn starts a note.
func (s *Synth) NoteOn(id, pitch int, vel float64) {
	c := &s.ctrl
	s.counter++
	if c.mono {
		s.held = append(s.held, heldNote{id, pitch, vel})
		var v *synthVoice
		for _, x := range s.voices {
			if x.active && !x.released {
				v = x
				break
			}
		}
		if v != nil && c.glide > 0.0015 {
			// legato: glide to the new pitch without retriggering
			v.id, v.note, v.target = id, pitch, float64(pitch)
			v.vel = vel
			return
		}
		if v == nil {
			v = s.alloc()
			v.pitch = float64(pitch)
			if s.lastPitch > 0 && c.glide > 0.0015 {
				v.pitch = s.lastPitch
			}
		}
		s.start(v, id, pitch, vel, v.pitch)
		return
	}
	v := s.alloc()
	s.start(v, id, pitch, vel, float64(pitch))
}

func (s *Synth) start(v *synthVoice, id, pitch int, vel float64, from float64) {
	c := &s.ctrl
	retrig := v.active
	v.id, v.note, v.vel = id, pitch, vel
	v.target = float64(pitch)
	v.pitch = from
	v.active, v.released = true, false
	v.age = 0
	v.order = s.counter
	rng := NewRand(Hash(s.seed, uint64(s.counter), uint64(pitch)))
	v.drift = rng.Bipolar() * c.drift * 0.15
	v.driftV = 0
	v.nz = rng
	if !retrig {
		for u := range v.osc {
			for k := range v.osc[u] {
				v.osc[u][k] = Osc{Phase: rng.Float()}
			}
		}
		v.sub = Osc{}
		v.fl, v.fr, v.fl2, v.fr2 = SVF{}, SVF{}, SVF{}, SVF{}
		v.amp = ADSR{}
		v.fenv = ADSR{}
	}
	v.lfo = LFO{Phase: rng.Float()}
	v.fmEnv = 1
	v.amp.Gate()
	v.fenv.Gate()
}

func (s *Synth) alloc() *synthVoice {
	c := &s.ctrl
	limit := c.poly
	if c.mono {
		limit = 1
	}
	for _, v := range s.voices {
		if !v.active {
			return v
		}
	}
	if len(s.voices) < limit {
		v := &synthVoice{}
		s.voices = append(s.voices, v)
		return v
	}
	// steal: prefer released voices, then the oldest
	var best *synthVoice
	for _, v := range s.voices {
		if best == nil || (v.released && !best.released) || (v.released == best.released && v.order < best.order) {
			best = v
		}
	}
	return best
}

// NoteOff releases a note.
func (s *Synth) NoteOff(id int) {
	c := &s.ctrl
	if c.mono {
		for i, h := range s.held {
			if h.id == id {
				s.held = append(s.held[:i], s.held[i+1:]...)
				break
			}
		}
		for _, v := range s.voices {
			if v.active && !v.released && v.id == id {
				if len(s.held) > 0 && c.glide > 0.0015 {
					h := s.held[len(s.held)-1]
					v.id, v.note, v.target = h.id, h.pitch, float64(h.pitch)
					return
				}
				v.released = true
				v.amp.Release()
				v.fenv.Release()
			}
		}
		return
	}
	for _, v := range s.voices {
		if v.active && !v.released && v.id == id {
			v.released = true
			v.amp.Release()
			v.fenv.Release()
		}
	}
}

// AllOff releases everything.
func (s *Synth) AllOff() {
	s.held = nil
	for _, v := range s.voices {
		if v.active {
			v.released = true
			v.amp.Release()
			v.fenv.Release()
		}
	}
}

// Active reports sounding voices.
func (s *Synth) Active() bool {
	for _, v := range s.voices {
		if v.active {
			return true
		}
	}
	return false
}

// Process renders into l and r (adding).
func (s *Synth) Process(l, r []float32) {
	c := &s.ctrl
	n := len(l)
	fs := s.fs
	// global drift LFO, advanced at block rate
	l2 := s.lfo2.Tick(5, c.l2Rate*float64(n)/fs)
	for _, v := range s.voices {
		if !v.active {
			continue
		}
		s.renderVoice(v, l, r, n, l2)
		if v.amp.Idle() {
			v.active = false
			s.lastPitch = v.pitch
		}
	}
}

func (s *Synth) renderVoice(v *synthVoice, l, r []float32, n int, l2 float64) {
	c := &s.ctrl
	fs := s.fs
	velGain := 1 - c.velAmt + c.velAmt*v.vel
	uni := c.uni
	uniNorm := 1 / math.Sqrt(float64(uni))
	glideCoef := math.Exp(-1 / (math.Max(c.glide, 0.001) * fs / 3))
	var coef SVFCoef
	var pitchMod, ampMod, panMod, pwMod float64
	var dts [7][2]float64
	var pans [7][2]float64
	fmDecayCoef := math.Exp(-1 / (math.Max(c.fmDecay, 0.005) * fs))
	for i := 0; i < n; i++ {
		if i%ctrlEvery == 0 {
			// control-rate updates
			fade := 1.0
			if c.lfoDelay > 0.002 {
				fade = math.Min(1, float64(v.age)/(c.lfoDelay*fs))
			}
			lv := v.lfo.Tick(c.lfoShape, c.lfoRate*ctrlEvery/fs) * fade
			v.driftV += (v.nz.Bipolar()*0.002 - v.driftV*0.001) * c.drift
			pitchMod = lv*c.lfoPitch + l2*c.l2Pitch + v.drift + v.driftV
			ampMod = 1 - c.lfoAmp*(0.5+0.5*lv)
			panMod = lv*c.lfoPan + l2*c.l2Pan
			pwMod = lv * c.lfoPw
			base := v.pitch + c.tune + pitchMod
			for u := 0; u < uni; u++ {
				det := 0.0
				spread := 0.0
				if uni > 1 {
					x := float64(u)/float64(uni-1)*2 - 1
					det = x * c.uniDet / 100
					spread = x * c.uniSpread
				}
				dts[u][0] = MidiHz(base+c.t1+det) / fs
				dts[u][1] = MidiHz(base+c.t2+det*0.9) / fs
				p := clamp(spread+panMod, -1, 1)
				pans[u][0], pans[u][1] = PanGains(p)
			}
			if c.ftype > 0 {
				oct := c.envAmt*v.fenv.Value + lv*c.lfoCut + l2*c.l2Cut + c.fvel*(v.vel-0.5)*2
				fc := c.cutoff * math.Pow(2, oct) * math.Pow(2, c.keytrack*(v.pitch-60)/12)
				coef = NewSVFCoef(fc, c.res, fs)
			}
		}
		v.pitch = v.target + (v.pitch-v.target)*glideCoef
		ae := v.amp.Tick(c.a, c.d, c.s, c.r, fs)
		v.fenv.Tick(c.fa, c.fd, c.fs_, c.fr, fs)
		v.fmEnv *= fmDecayCoef
		fmIdx := c.fmIndex * (0.15 + 0.85*v.fmEnv)
		var sl, sr float64
		pw1 := clamp(c.pw1+pwMod, 0.05, 0.95)
		pw2 := clamp(c.pw2+pwMod, 0.05, 0.95)
		for u := 0; u < uni; u++ {
			x := 0.0
			if c.l1 > 0 {
				x += c.l1 * v.osc[u][0].Tick(c.w1, dts[u][0], pw1, c.fmRatio, fmIdx)
			}
			if c.l2 > 0 {
				x += c.l2 * v.osc[u][1].Tick(c.w2, dts[u][1], pw2, c.fmRatio, fmIdx)
			}
			sl += x * pans[u][0]
			sr += x * pans[u][1]
		}
		sl *= uniNorm
		sr *= uniNorm
		if c.sub > 0 {
			x := c.sub * v.sub.Tick(WaveSquare, dts[0][0]*0.5, 0.5, 1, 0)
			sl += x
			sr += x
		}
		if c.nz > 0 {
			x := c.nz * v.nz.Bipolar() * 0.5
			sl += x
			sr += x
		}
		if c.ftype > 0 {
			if c.fdrive > 0 {
				g := 1 + c.fdrive*4
				sl = SoftClip(sl*g) / math.Sqrt(g)
				sr = SoftClip(sr*g) / math.Sqrt(g)
			}
			sl = v.fl.Process(sl, coef, c.ftype)
			sr = v.fr.Process(sr, coef, c.ftype)
		}
		if c.drive > 0 {
			g := 1 + c.drive*6
			sl = SoftClip(sl*g) / (1 + c.drive)
			sr = SoftClip(sr*g) / (1 + c.drive)
		}
		g := ae * velGain * ampMod * c.level * 0.5
		l[i] += float32(sl * g)
		r[i] += float32(sr * g)
		v.age++
		if v.amp.Idle() {
			break
		}
	}
}
