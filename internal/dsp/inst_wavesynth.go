package dsp

import (
	"math"
	"strconv"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/catalog"
)

const (
	oscClassic = iota
	oscTable
	oscFM
	oscString
	oscNoise
	oscHold
)

const wsMaxUnison = 16

type wsOscSlots struct {
	typ, wave, shape, table, position, warp, warpAmount, sync, octave, semi, fine, level, pan, keytrack, phase, random, unison, detune, spread, blend,
	ratio, index, ratio2, index2, feedback, ring, pluck, route int
}

type wsFilterSlots struct{ typ, cutoff, res, keytrack, env, drive int }
type wsEnvSlots [9]int
type wsLFOSlots struct{ shape, rate, sync, mode, phase, skew, delay, fade, positive int }
type wsCurveSlots struct{ rate, sync, mode, smooth int }

type wsSlots struct {
	osc                                                          [3]wsOscSlots
	flt                                                          [2]wsFilterSlots
	env                                                          [3]wsEnvSlots
	lfo                                                          [4]wsLFOSlots
	mseg, step                                                   [2]wsCurveSlots
	macro                                                        [8]int
	fm21, fm31, fm32, ring12, ring23                             int
	subLevel, subWave, subOct, nzLevel, nzColor                  int
	routing, balance, vibrato, drift, pan, width, drive, quality int
	mode, glide, poly, velocity, tune, fine, level               int
}

// WaveSynth is the flagship synth: three oscillators, two filters and a full
// modulation matrix, all evaluated per voice.
type WaveSynth struct {
	polyBase
	p       *instParams
	sl      wsSlots
	pv      []float64
	matrix  modMatrix
	src     [srcCount]float64
	user    *waveTable
	drawn   *waveTable
	mseg    [2][]float64
	step    [2][]float64
	free    [8]float64 // free-running phases: 4 LFOs, 2 drawn envelopes, 2 step patterns
	macro   [8]float64
	vibPh   float64
	pool    []wsVoice
	started bool
	width   float64
	drive   float64

	m   [3][2 * tickN]float64 // oscillator signals for FM and ring modulation
	bus [3][2][2 * tickN]float64
	out [3][2][tickN]float64
	pm  [2 * tickN]float64
}

type wsOscState struct {
	ph, m1, m2     [wsMaxUnison]float64
	fb             [wsMaxUnison]float64
	prev           [wsMaxUnison]float64 // one-sample delay for step correction
	mir            [wsMaxUnison]float64
	str            [2]ksString
	lp, hold, step float64
	gl, gr         [wsMaxUnison]float64
	det            [wsMaxUnison]float64
	jit            [wsMaxUnison]float64
	view           wtView
	typ, uni       int
	warp           int
	amt, ratio     float64 // warp amount, sync ratio
	dt             float64 // cycles per oversampled frame
	lvl, dl        float64
	route          int
	idx1, idx2     float64
	r1, r2, fbAmt  float64
	pulse          float64 // pulse width, 0 = not a pulse
	pulseGain      float64
	period, loss   float64
	damp           float64
	color          float64
}

type wsVoice struct {
	voiceBase
	s       *WaveSynth
	osc     [3]wsOscState
	env     [3]envGen
	flt     [2]fltSet
	fs      [2][2]fltState
	lfoPh   [4]float64
	mph     [2]float64
	sph     [2]float64
	seed    uint64
	rnd     float64
	drift   float64
	driftT  float64
	amp     float64
	panL    float64
	panR    float64
	dec     [3][2]halfband2
	over    bool
	stereo  bool
	busOn   [3]bool
	subPh   float64
	nzLP    [2]float64
	sub     wtView
	subDt   float64
	subLvl  float64
	nzLvl   float64
	nzCol   float64
	fmA     [3]float64 // osc2>1, osc3>1, osc3>2
	ring    [2]float64
	subWave int
	routing int
	ampT    float64
	bal     float64
}

func newWaveSynth(fs float64, seed uint64) *WaveSynth {
	s := &WaveSynth{p: bindParams("wavesynth")}
	at := s.p.at
	for i := range s.sl.osc {
		p := "osc" + strconv.Itoa(i+1) + "."
		s.sl.osc[i] = wsOscSlots{at(p + "type"), at(p + "wave"), at(p + "shape"), at(p + "table"), at(p + "position"), at(p + "warp"), at(p + "warpAmount"),
			at(p + "sync"), at(p + "octave"), at(p + "semi"), at(p + "fine"), at(p + "level"), at(p + "pan"), at(p + "keytrack"), at(p + "phase"), at(p + "random"),
			at(p + "unison"), at(p + "detune"), at(p + "spread"), at(p + "blend"), at(p + "ratio"), at(p + "index"), at(p + "ratio2"), at(p + "index2"),
			at(p + "feedback"), at(p + "ring"), at(p + "pluck"), at(p + "route")}
	}
	for i := range s.sl.flt {
		p := "filter" + strconv.Itoa(i+1) + "."
		s.sl.flt[i] = wsFilterSlots{at(p + "type"), at(p + "cutoff"), at(p + "resonance"), at(p + "keytrack"), at(p + "env"), at(p + "drive")}
	}
	for i := range s.sl.env {
		p := "env" + strconv.Itoa(i+1) + "."
		for j, n := range []string{"delay", "attack", "hold", "decay", "sustain", "release", "attackCurve", "decayCurve", "releaseCurve"} {
			s.sl.env[i][j] = at(p + n)
		}
	}
	for i := range s.sl.lfo {
		p := "lfo" + strconv.Itoa(i+1) + "."
		s.sl.lfo[i] = wsLFOSlots{at(p + "shape"), at(p + "rate"), at(p + "sync"), at(p + "mode"), at(p + "phase"), at(p + "skew"), at(p + "delay"), at(p + "fade"), at(p + "positive")}
	}
	for i := range s.sl.mseg {
		n := strconv.Itoa(i + 1)
		s.sl.mseg[i] = wsCurveSlots{rate: at("mseg" + n + ".time"), sync: at("mseg" + n + ".sync"), mode: at("mseg" + n + ".mode")}
		s.sl.step[i] = wsCurveSlots{at("step" + n + ".rate"), at("step" + n + ".sync"), at("step" + n + ".mode"), at("step" + n + ".smooth")}
	}
	for i := range s.sl.macro {
		s.sl.macro[i] = at("macro" + strconv.Itoa(i+1))
	}
	l := &s.sl
	l.fm21, l.fm31, l.fm32, l.ring12, l.ring23 = at("fm21"), at("fm31"), at("fm32"), at("ring12"), at("ring23")
	l.subLevel, l.subWave, l.subOct, l.nzLevel, l.nzColor = at("sub.level"), at("sub.wave"), at("sub.octave"), at("noise.level"), at("noise.color")
	l.routing, l.balance, l.vibrato, l.drift, l.pan, l.width, l.drive, l.quality = at("routing"), at("balance"), at("vibrato"), at("drift"), at("pan"), at("width"), at("drive"), at("quality")
	l.mode, l.glide, l.poly, l.velocity, l.tune, l.fine, l.level = at("mode"), at("glide"), at("polyphony"), at("velocity"), at("tune"), at("fine"), at("level")
	s.pv = make([]float64, len(s.p.v))
	s.pool = make([]wsVoice, 32)
	vs := make([]voiceImpl, len(s.pool))
	for i := range s.pool {
		s.pool[i].s = s
		vs[i] = &s.pool[i]
	}
	s.init(fs, seed, vs)
	s.pre, s.post = s.tick, s.finish
	startWarmTables()
	s.SetParams(Params{})
	return s
}

// SetParams implements Instrument.
func (s *WaveSynth) SetParams(p Params) {
	if !s.p.load(p) && s.started {
		return
	}
	v, l := s.p.v, &s.sl
	s.setVoicing(v[l.mode], v[l.poly], v[l.glide], v[l.level])
	s.width, s.drive = v[l.width], v[l.drive]
	if !s.started {
		for i := range s.macro {
			s.macro[i] = v[l.macro[i]]
		}
	}
	for i := range l.osc {
		o := &l.osc[i]
		switch int(v[o.typ]) {
		case oscString:
			s.allocString(i)
		case oscClassic:
			classicTable(int(v[o.wave]))
		case oscTable:
			s.table(int(v[o.table]))
		}
	}
	for i := range l.flt {
		if t := int(v[l.flt[i].typ]); t == fltCombPlus || t == fltCombMinus {
			s.allocComb(i)
		}
	}
	s.started = true
}

func (s *WaveSynth) table(i int) *waveTable {
	switch {
	case i == 0:
		if s.user != nil {
			return s.user
		}
		return builtinTable(0)
	case i == 1:
		if s.drawn != nil {
			return s.drawn
		}
		return builtinTable(0)
	}
	return builtinTable(i - 2)
}

func (s *WaveSynth) allocString(osc int) {
	for j := range s.pool {
		s.pool[j].osc[osc].str[0].alloc()
		s.pool[j].osc[osc].str[1].alloc()
	}
}

func (s *WaveSynth) allocComb(i int) {
	for j := range s.pool {
		for c := range s.pool[j].fs[i] {
			if f := &s.pool[j].fs[i][c]; f.line == nil {
				f.line = make([]float32, fltLine)
			}
		}
	}
}

// SetMods implements ModUser.
func (s *WaveSynth) SetMods(m []ModRoute) {
	s.matrix = buildMatrix(s.p, m, catalog.ModSources)
	for _, t := range s.matrix.targets { // a modulated type may need delay lines
		for i := range s.sl.osc {
			if t.slot == s.sl.osc[i].typ {
				s.allocString(i)
			}
		}
		for i := range s.sl.flt {
			if t.slot == s.sl.flt[i].typ {
				s.allocComb(i)
			}
		}
	}
}

// SetData implements DataUser.
func (s *WaveSynth) SetData(d map[string][]float64) {
	s.mseg = [2][]float64{cleanMSEG(d["mseg1"]), cleanMSEG(d["mseg2"])}
	s.step = [2][]float64{cleanSteps(d["step1"]), cleanSteps(d["step2"])}
	s.drawn = nil
	if w := d["wave"]; len(w) >= 2 {
		s.drawn = buildTable([]*spectrum{analyseCycle(w)})
	}
}

// SetAssets implements AssetUser.
func (s *WaveSynth) SetAssets(au map[string]*audio.Buffer, blobs map[string][]byte) error {
	s.user = nil
	if b := blobs["table"]; b != nil {
		cycles, err := ParseWavetable(b)
		if err != nil {
			return err
		}
		s.user = tableFromCycles(cycles)
	} else if b := au["table"]; b != nil {
		s.user = tableFromCycles(CyclesFromAudio(b.Mono(), float64(b.SampleRate), 0, 0))
	}
	return nil
}

func tableFromCycles(c [][]float64) *waveTable {
	if len(c) == 0 {
		return nil
	}
	fs := make([]*spectrum, len(c))
	for i := range c {
		fs[i] = analyseCycle(c[i])
	}
	return buildTable(fs)
}

// tick runs once per control interval for state shared by all voices.
func (s *WaveSynth) tick() {
	v, l := s.p.v, &s.sl
	dt := tickN / s.fs
	for i := range l.lfo {
		s.free[i] += dt * s.syncRate(int(v[l.lfo[i].sync]), v[l.lfo[i].rate])
	}
	for i := range l.mseg {
		s.free[4+i] += dt * s.syncRate(int(v[l.mseg[i].sync]), 1/v[l.mseg[i].rate])
		s.free[6+i] += dt * s.syncRate(int(v[l.step[i].sync]), v[l.step[i].rate])
	}
	for i := range s.macro {
		s.macro[i] += (v[l.macro[i]] - s.macro[i]) * 0.2
	}
	s.vibPh += dt * 5.5
	if s.vibPh >= 1 {
		s.vibPh--
	}
}

func (s *WaveSynth) freePhase(i, sync int) float64 {
	if sync > 0 && s.playing {
		return s.beat / instSync[min(sync, len(instSync)-1)]
	}
	return s.free[i]
}

func (s *WaveSynth) finish(l, r []float64) {
	if s.width != 1 {
		for i := range l {
			m, d := (l[i]+r[i])*0.5, (l[i]-r[i])*0.5*s.width
			l[i], r[i] = m+d, m-d
		}
	}
	if s.drive > 0 {
		g := 1 + 9*s.drive*s.drive
		o := 1 / math.Pow(g, 0.7)
		for i := range l {
			l[i], r[i] = satur(l[i]*g)*o, satur(r[i]*g)*o
		}
	}
}

func (v *wsVoice) start(legato bool) {
	s := v.s
	if legato {
		for i := range v.env {
			v.env[i].regate()
		}
		return
	}
	v.seed = Hash(s.seed, v.order, 0x5EED)
	v.rnd = v.rng.Bipolar()
	v.drift, v.driftT = v.rng.Bipolar(), v.rng.Bipolar()
	for i := range v.env {
		v.env[i].reset()
		v.env[i].gate()
	}
	clear(v.lfoPh[:])
	clear(v.mph[:])
	clear(v.sph[:])
	v.amp = -1
	v.over = false
	v.subPh, v.nzLP = 0, [2]float64{}
	for i := range v.fs {
		v.flt[i].started = false
		for c := range v.fs[i] {
			v.fs[i][c].reset()
		}
	}
	for i := range v.dec {
		v.dec[i] = [2]halfband2{}
	}
	for i := range v.osc {
		o := &v.osc[i]
		a := v.rng.Float()
		for u := range o.ph {
			o.jit[u] = v.rng.Float()
			o.m1[u], o.m2[u], o.fb[u], o.prev[u] = 0, 0, 0, 0
		}
		o.typ = -1
		o.lp, o.step, o.hold = 0, 0, v.rng.Bipolar()
		o.ph[0] = a
	}
}

func (v *wsVoice) release() {
	for i := range v.env {
		v.env[i].release()
	}
}

func envFrom(p []float64, s *wsEnvSlots) envDef {
	return envDef{delay: p[s[0]], attack: p[s[1]], hold: p[s[2]], decay: p[s[3]], sustain: p[s[4]], release: p[s[5]], ca: p[s[6]], cd: p[s[7]], cr: p[s[8]]}
}

// control evaluates modulation and derives everything the next n frames need.
func (v *wsVoice) control(n int) {
	s := v.s
	l := &s.sl
	pv := s.pv
	copy(pv, s.p.v)
	first := v.fresh
	dt := float64(n) / s.fs
	src := &s.src
	base := s.p.v
	age := float64(v.age) / s.fs
	for i := range l.lfo {
		o := &l.lfo[i]
		var x float64
		mode := int(base[o.mode])
		seed := v.seed + uint64(i)
		if mode == 1 {
			x = s.freePhase(i, int(base[o.sync]))
			seed = s.seed + uint64(i)
		} else {
			x = v.lfoPh[i]
			if mode == 2 {
				x = math.Min(x, 0.999999)
			}
		}
		y := lfoAt(int(base[o.shape]), x+base[o.phase], base[o.skew], seed)
		if base[o.positive] >= 0.5 {
			y = 0.5 + 0.5*y
		}
		if d, f := base[o.delay], base[o.fade]; d > 0 || f > 0 {
			if age < d {
				y = 0
			} else if age < d+f {
				y *= (age - d) / f
			}
		}
		src[srcLFO1+i] = y
	}
	for i := range l.env {
		src[srcEnv1+i] = v.env[i].val
	}
	for i := range l.mseg {
		o := &l.mseg[i]
		x := v.mph[i]
		switch int(base[o.mode]) {
		case 0:
			x = math.Min(x, 1)
		case 1:
			x = frac(x)
		case 2:
			x = math.Min(x, 1) // wrapped while the key is down
		case 3:
			x = frac(s.freePhase(4+i, int(base[o.sync])))
		}
		src[srcMSEG1+i] = msegAt(s.mseg[i], x)
		o = &l.step[i]
		x = v.sph[i]
		if int(base[o.mode]) == 1 {
			x = s.freePhase(6+i, int(base[o.sync]))
		}
		src[srcStep1+i] = stepAt(s.step[i], x, base[o.smooth], int(base[o.mode]) == 2)
	}
	src[srcVel], src[srcRel] = v.vel, v.relVel
	src[srcKey] = (v.pitch - 60) / 60
	src[srcWheel], src[srcPress], src[srcTimb] = s.wheel, s.pressure(&v.voiceBase), s.timbre
	src[srcBend] = clamp(s.bend/2, -1, 1)
	src[srcRand], src[srcAlt] = v.rnd, v.alt
	copy(src[srcMacro:], s.macro[:])
	s.matrix.apply(pv, src, &s.cc)

	// move the per-voice clocks (they may be modulated)
	for i := range l.lfo {
		o := &l.lfo[i]
		v.lfoPh[i] += dt * s.syncRate(int(pv[o.sync]), pv[o.rate])
	}
	for i := range l.mseg {
		o := &l.mseg[i]
		v.mph[i] += dt * s.syncRate(int(pv[o.sync]), 1/pv[o.rate])
		if int(pv[o.mode]) == 2 && v.mph[i] >= 1 && (v.gate || v.pedal) {
			v.mph[i] = frac(v.mph[i])
		}
		o = &l.step[i]
		v.sph[i] += dt * s.syncRate(int(pv[o.sync]), pv[o.rate])
	}

	// envelopes: 1 is the amp, 2 and 3 are free
	d := envFrom(pv, &l.env[0])
	a := v.env[0].next(&d, dt)
	d = envFrom(pv, &l.env[1])
	e2 := v.env[1].next(&d, dt)
	d = envFrom(pv, &l.env[2])
	v.env[2].next(&d, dt)

	// pitch
	if math.Abs(v.driftT-v.drift) < 0.02 {
		v.driftT = v.rng.Bipolar()
	}
	v.drift += (v.driftT - v.drift) * 0.004
	note := v.pitch + s.bend + pv[l.tune] + pv[l.fine]/100 + v.drift*pv[l.drift]*0.2
	if s.wheel > 0.001 {
		note += s.wheel * pv[l.vibrato] * fsin(s.vibPh)
	}

	// oversampling
	over := pv[l.quality] == 2
	v.fmA = [3]float64{2 * pv[l.fm21] * pv[l.fm21], 2 * pv[l.fm31] * pv[l.fm31], 2 * pv[l.fm32] * pv[l.fm32]}
	v.ring = [2]float64{pv[l.ring12], pv[l.ring23]}
	if pv[l.quality] == 0 && s.fs < 80000 {
		over = v.fmA != [3]float64{} || v.ring != [2]float64{}
		for i := range l.osc {
			o := &l.osc[i]
			if pv[o.level] == 0 && i == 0 {
				continue
			}
			t := int(pv[o.typ])
			over = over || t == oscFM || t <= oscTable && (pv[o.sync] > 0 || pv[o.warp] > 0 && pv[o.warpAmount] > 0)
		}
	}
	over = over || v.over // never switch back within a note
	if over != v.over && !first {
		v.dec = [3][2]halfband2{}
	}
	v.over = over
	osr := 1.0
	if over {
		osr = 2
	}
	frames := float64(n) * osr

	v.stereo = false
	v.busOn = [3]bool{}
	mark := func(route int) {
		switch route {
		case 0:
			v.busOn[0] = true
		case 1:
			v.busOn[1] = true
		case 2:
			v.busOn[0], v.busOn[1] = true, true
		case 3:
			v.busOn[2] = true
		}
	}
	for i := range v.osc {
		o, q := &v.osc[i], &l.osc[i]
		lvl := pv[q.level]
		feeds := i == 1 && (v.fmA[0] > 0 || v.ring != [2]float64{}) || i == 2 && (v.fmA[1] > 0 || v.fmA[2] > 0 || v.ring[1] > 0) || i == 0 && v.ring[0] > 0
		if lvl == 0 && o.lvl == 0 && !feeds {
			o.uni = 0
			continue
		}
		if lvl > 0 || o.lvl > 0 {
			o.route = int(pv[q.route])
			mark(o.route)
		}
		if first {
			o.lvl = lvl
		}
		o.dl = (lvl - o.lvl) / frames
		typ := int(pv[q.typ])
		nt := 60 + s.bend + pv[l.tune]
		if pv[q.keytrack] >= 0.5 {
			nt = note
		}
		nt += 12*pv[q.octave] + pv[q.semi] + pv[q.fine]/100
		hz := noteHz(nt)
		o.dt = math.Min(hz/s.fs, 0.49) / osr
		uni := max(1, int(pv[q.unison]))
		if typ == oscString {
			uni = min(uni, 2)
		} else if typ >= oscNoise {
			uni = 1
		}
		if uni != o.uni || typ != o.typ {
			from := o.uni
			if typ != o.typ || first {
				from = 0
			}
			rnd := pv[q.random]
			for u := from; u < uni; u++ {
				o.ph[u] = frac(pv[q.phase] + rnd*o.jit[u])
				o.m1[u], o.m2[u] = o.ph[u]*pv[q.ratio], o.ph[u]*pv[q.ratio2]
			}
			o.uni = uni
		}
		newType := typ != o.typ
		o.typ = typ
		// unison: evenly spread with a slight irregularity, quieter at the sides
		pan, spread, blend := pv[q.pan], pv[q.spread], pv[q.blend]
		det := pv[q.detune] * math.Ln2 / 1200
		sum := 0.0
		for u := 0; u < uni; u++ {
			x := 0.0
			if uni > 1 {
				x = 2*float64(u)/float64(uni-1) - 1
			}
			g := 1.0
			if uni > 2 {
				g = lerp(1-math.Abs(x), 1, blend)
			}
			sum += g * g
			side := x * spread
			if u&1 == 1 {
				side = -side
			}
			o.gl[u], o.gr[u] = PanGains(pan + side)
			o.gl[u] *= g
			o.gr[u] *= g
			y := x * det * (1 + 0.06*(o.jit[u]-0.5)*b2f(uni > 2))
			o.det[u] = 1 + y + y*y/2
		}
		norm := 1 / math.Sqrt(math.Max(sum, 0.01))
		for u := 0; u < uni; u++ {
			o.gl[u] *= norm
			o.gr[u] *= norm
		}
		if pan != 0 || uni > 1 && spread > 0 {
			v.stereo = true
		}
		o.amt, o.warp, o.ratio, o.pulse = 0, 0, 1, 0
		switch typ {
		case oscClassic, oscTable:
			o.warp, o.amt = int(pv[q.warp]), pv[q.warpAmount]
			sync := pv[q.sync]
			if o.warp == 7 {
				sync += 48 * o.amt
				o.warp = 0
			}
			if o.amt == 0 {
				o.warp = 0
			}
			o.ratio = fexp2(sync / 12)
			slope := o.ratio
			switch o.warp {
			case 1, 2:
				slope *= 0.5 / (0.5 - 0.475*o.amt)
			case 3:
				slope *= 1 + 7*o.amt
			case 4:
				slope *= 2
			case 5:
				slope *= 1 + 3*o.amt
			}
			pmIn := v.fmA[0]*b2f(i == 0) + v.fmA[1]*b2f(i == 0) + v.fmA[2]*b2f(i == 1)
			slope *= 1 + math.Min(3, 3*pmIn)
			view := math.Min(0.49, o.dt*osr*slope*(1+det))
			if typ == oscTable {
				o.view = s.table(int(pv[q.table])).view(pv[q.position], view)
			} else {
				w := int(pv[q.wave])
				o.view = classicTable(w).view(pv[q.shape], view)
				if w == 3 {
					o.pulse = 0.5 - 0.48*pv[q.shape]
					o.pulseGain = 0.62
				}
			}
		case oscFM:
			o.r1, o.r2 = pv[q.ratio], pv[q.ratio2]
			o.idx1, o.idx2 = 2*pv[q.index]*pv[q.index], 2*pv[q.index2]*pv[q.index2]
			o.fbAmt = 0.6 * pv[q.feedback]
		case oscString:
			sh := pv[q.shape]
			o.damp = clamp(0.75-0.72*sh, 0.02, 1)
			o.period = 1 / o.dt
			o.loss = math.Exp(-6.9 * o.period / (pv[q.ring] * s.fs * osr))
			if newType {
				for u := 0; u < uni; u++ {
					o.str[u].pluck(o.period/o.det[u], 0.25+0.75*sh, pv[q.pluck], 0.6, &v.rng, 0)
				}
			}
		case oscNoise, oscHold:
			o.color = pv[q.shape]
			if typ == oscNoise {
				v.stereo = v.stereo || spread > 0
			}
			o.amt = spread
		}
	}
	// sub and noise go to filter 1
	v.subLvl, v.nzLvl, v.nzCol = pv[l.subLevel], pv[l.nzLevel], pv[l.nzColor]
	if v.subLvl > 0 {
		v.subDt = math.Min(noteHz(note+12*pv[l.subOct])/s.fs, 0.49) / osr
		v.sub = classicTable(int(pv[l.subWave])).view(0, v.subDt*osr)
		v.subWave = int(pv[l.subWave])
	}
	if v.subLvl > 0 || v.nzLvl > 0 || v.ring[0] > 0 || v.ring[1] > 0 {
		v.busOn[0] = true
	}

	// filters
	v.bal = pv[l.balance]
	v.routing = int(pv[l.routing])
	for i := range v.flt {
		q := &l.flt[i]
		oct := pv[q.env]*e2 + pv[q.keytrack]*(v.pitch-60)/12
		v.flt[i].set(int(pv[q.typ]), pv[q.cutoff]*fexp2(oct), pv[q.res], pv[q.drive], s.fs, n)
	}
	pl, pr := PanGains(pv[l.pan])
	if pv[l.pan] != 0 {
		v.stereo = true
	}
	v.panL, v.panR = pl, pr
	amp := a * velGain(v.vel, pv[l.velocity]) * 0.5
	if v.amp < 0 {
		v.amp = 0
	}
	v.ampT = amp
}

func (v *wsVoice) render(l, r []float64, tick bool) bool {
	s := v.s
	n := len(l)
	if tick {
		wasStereo := v.stereo
		v.control(n)
		if v.stereo && !wasStereo && !v.fresh {
			for i := range v.fs {
				copy(v.fs[i][1].line, v.fs[i][0].line)
				v.fs[i][1].s, v.fs[i][1].pos = v.fs[i][0].s, v.fs[i][0].pos
			}
			for i := range v.dec {
				v.dec[i][1] = v.dec[i][0]
			}
		}
	}
	N := n
	if v.over {
		N = 2 * n
	}
	for b := range s.bus {
		if v.busOn[b] {
			clear(s.bus[b][0][:N])
			clear(s.bus[b][1][:N])
		}
	}
	for i := 2; i >= 0; i-- {
		if o := &v.osc[i]; o.uni > 0 {
			v.renderOsc(i, o, N)
		}
	}
	b0l, b0r := s.bus[0][0][:N], s.bus[0][1][:N]
	for k, a := range v.ring {
		if a <= 0 {
			continue
		}
		x, y := s.m[k][:N], s.m[k+1][:N]
		for i := range x {
			z := 1.4 * a * x[i] * y[i]
			b0l[i] += z
			b0r[i] += z
		}
	}
	if v.subLvl > 0 {
		p := v.subPh
		for i := range b0l {
			p += v.subDt
			if p >= 1 {
				p--
			}
			y := 0.0
			switch v.subWave {
			case 0:
				y = fsin(p)
			case 3:
				q := p + 0.5
				if q >= 1 {
					q--
				}
				y = 0.62 * (v.sub.at(p) - v.sub.at(q))
			default:
				y = v.sub.at(p)
			}
			y *= v.subLvl
			b0l[i] += y
			b0r[i] += y
		}
		v.subPh = p
	}
	if v.nzLvl > 0 {
		for i := range b0l {
			y := 0.6 * v.nzLvl * tintNoise(v.rng.Bipolar(), v.nzCol, &v.nzLP[0])
			b0l[i] += y
			b0r[i] += y
		}
	}
	// back to the output rate
	chans := 1
	if v.stereo {
		chans = 2
	}
	for b := range s.bus {
		if !v.busOn[b] {
			continue
		}
		for c := 0; c < chans; c++ {
			if v.over {
				v.dec[b][c].process(s.bus[b][c][:N], s.out[b][c][:n])
			} else {
				copy(s.out[b][c][:n], s.bus[b][c][:N])
			}
		}
	}
	for c := 0; c < chans; c++ {
		out := l
		if c == 1 {
			out = r
		}
		clear(out)
		A, B := s.out[0][c][:n], s.out[1][c][:n]
		if !v.busOn[0] {
			clear(A)
		}
		if !v.busOn[1] {
			clear(B)
		}
		switch v.routing {
		case 0:
			v.fs[0][c].run(&v.flt[0], A)
			dry := math.Max(0, -v.bal)
			if v.flt[1].typ == fltOff || dry >= 1 {
				for i := range out {
					out[i] = A[i] + B[i]
				}
				break
			}
			for i := range B {
				B[i] += A[i]
			}
			v.fs[1][c].run(&v.flt[1], B)
			for i := range out {
				out[i] = B[i]*(1-dry) + A[i]*dry
			}
		case 1:
			v.fs[0][c].run(&v.flt[0], A)
			v.fs[1][c].run(&v.flt[1], B)
			g1, g2 := 1-math.Max(0, v.bal), 1-math.Max(0, -v.bal)
			for i := range out {
				out[i] = A[i]*g1 + B[i]*g2
			}
		case 2:
			for i := range A {
				A[i] += B[i]
			}
			v.fs[c][c].run(&v.flt[c], A)
			copy(out, A)
		}
		if v.busOn[2] {
			for i, x := range s.out[2][c][:n] {
				out[i] += x
			}
		}
	}
	v.flt[0].advance(n)
	v.flt[1].advance(n)
	d := (v.ampT - v.amp) / float64(n)
	if chans == 1 {
		for i := range l {
			v.amp += d
			l[i] *= v.amp
			r[i] = l[i]
		}
	} else {
		for i := range l {
			v.amp += d
			l[i] *= v.amp * v.panL
			r[i] *= v.amp * v.panR
		}
	}
	v.amp = v.ampT
	return !v.env[0].idle()
}

// tintNoise shapes white noise: 0 dark, 0.5 white, 1 bright.
func tintNoise(w, color float64, lp *float64) float64 {
	*lp += 0.06 * (w - *lp)
	if color < 0.5 {
		return lerp(*lp*3.5, w, color*2)
	}
	return w - *lp*(color*2-1)
}

func (v *wsVoice) renderOsc(i int, o *wsOscState, N int) {
	s := v.s
	m := s.m[i][:N]
	clear(m)
	// phase modulation from the oscillators above
	var pm []float64
	if i == 0 && (v.fmA[0] > 0 || v.fmA[1] > 0) {
		pm = s.pm[:N]
		for j := range pm {
			pm[j] = v.fmA[0]*s.m[1][j]*b2f(v.osc[1].uni > 0) + v.fmA[1]*s.m[2][j]*b2f(v.osc[2].uni > 0)
		}
	} else if i == 1 && v.fmA[2] > 0 && v.osc[2].uni > 0 {
		pm = s.pm[:N]
		for j := range pm {
			pm[j] = v.fmA[2] * s.m[2][j]
		}
	}
	var L, R [2 * tickN]float64
	l, r := L[:N], R[:N]
	stereo := v.stereo
	add := func(u int, x []float64) {
		gl, gr := o.gl[u], o.gr[u]
		if !stereo {
			for j, y := range x {
				l[j] += y * gl
				m[j] += y * gl
			}
			return
		}
		h := (gl + gr) * 0.5
		for j, y := range x {
			l[j] += y * gl
			r[j] += y * gr
			m[j] += y * h
		}
	}
	var buf [2 * tickN]float64
	x := buf[:N]
	switch o.typ {
	case oscClassic, oscTable:
		for u := 0; u < o.uni; u++ {
			v.tableVoice(o, u, x, pm)
			add(u, x)
		}
	case oscFM:
		for u := 0; u < o.uni; u++ {
			dt := o.dt * o.det[u]
			p, m1, m2, fb := o.ph[u], o.m1[u], o.m2[u], o.fb[u]
			d1, d2 := dt*o.r1, dt*o.r2
			for j := range x {
				p += dt
				if p >= 1 {
					p -= math.Floor(p)
				}
				m1 += d1
				if m1 >= 1 {
					m1 -= math.Floor(m1)
				}
				m2 += d2
				if m2 >= 1 {
					m2 -= math.Floor(m2)
				}
				a := p + o.idx1*fsin(m1+o.fbAmt*fb)
				fb = 0.5 * (fb + fsin(m1+o.fbAmt*fb))
				if o.idx2 > 0 {
					a += o.idx2 * fsin(m2)
				}
				if pm != nil {
					a += pm[j]
				}
				x[j] = 0.8 * fsin(a)
			}
			o.ph[u], o.m1[u], o.m2[u], o.fb[u] = p, m1, m2, fb
			add(u, x)
		}
	case oscString:
		for u := 0; u < o.uni; u++ {
			per := o.period / o.det[u]
			for j := range x {
				x[j] = 2.2 * o.str[u].next(per, o.loss, o.damp, 0)
			}
			add(u, x)
		}
	case oscNoise:
		w := o.amt
		for j := range x {
			a := 0.7 * tintNoise(v.rng.Bipolar(), o.color, &o.lp)
			if !stereo {
				l[j] += a
				m[j] += a
				continue
			}
			b := lerp(a, 0.7*tintNoise(v.rng.Bipolar(), o.color, &v.nzLP[1]), w)
			l[j] += a * o.gl[0]
			r[j] += b * o.gr[0]
			m[j] += a
		}
	case oscHold:
		p := o.ph[0]
		for j := range x {
			p += o.dt
			prev := o.hold
			if p >= 1 {
				p--
				n := lerp(v.rng.Bipolar(), o.hold*0.9, o.color)
				d := n - o.hold
				a := p / o.dt
				o.hold = n
				x[j] = o.prev[0] + d*stepBefore(a)
				o.prev[0] = n + d*stepAfter(a)
				continue
			}
			x[j] = o.prev[0]
			o.prev[0] = prev
		}
		o.ph[0] = p
		add(0, x)
	}
	if o.lvl == 0 && o.dl == 0 {
		return
	}
	route := func(b int) {
		bl, br := s.bus[b][0][:N], s.bus[b][1][:N]
		g := o.lvl
		for j := range l {
			g += o.dl
			bl[j] += l[j] * g
			br[j] += r[j] * g
		}
	}
	switch o.route {
	case 0:
		route(0)
	case 1:
		route(1)
	case 2:
		route(0)
		route(1)
	case 3:
		route(2)
	}
	o.lvl += o.dl * float64(N)
	if o.lvl < 1e-9 {
		o.lvl = 0
	}
}

func (o *wsOscState) warpPhase(q, p float64) float64 {
	switch o.warp {
	case 1, 2:
		k := 0.5 - 0.475*o.amt
		if o.warp == 2 {
			k = 1 - k
		}
		if q < k {
			return 0.5 * q / k
		}
		return 0.5 + 0.5*(q-k)/(1-k)
	case 3:
		return math.Min(0.9999999, q*(1+7*o.amt))
	case 5:
		q += 0.6 * o.amt * fsin(p)
		return q - math.Floor(q)
	case 6:
		n := fexp2(6 - 5*o.amt)
		return math.Floor(q*n) / n
	}
	return q
}

// tableVoice renders one unison copy of a table oscillator.
func (v *wsVoice) tableVoice(o *wsOscState, u int, x, pm []float64) {
	dt := o.dt * o.det[u]
	p := o.ph[u]
	w := &o.view
	if o.warp == 0 && o.ratio == 1 && pm == nil {
		if o.pulse > 0 {
			for j := range x {
				p += dt
				if p >= 1 {
					p--
				}
				q := p + o.pulse
				if q >= 1 {
					q--
				}
				x[j] = o.pulseGain * (w.at(p) - w.at(q))
			}
		} else {
			for j := range x {
				p += dt
				if p >= 1 {
					p--
				}
				x[j] = w.at(p)
			}
		}
		o.ph[u] = p
		o.prev[u] = x[len(x)-1]
		return
	}
	sync := o.ratio != 1
	read := func(p, off float64) float64 {
		q := p * o.ratio
		q += off
		q -= math.Floor(q)
		k := o.warpPhase(q, p)
		if o.pulse > 0 {
			t := k + o.pulse
			if t >= 1 {
				t--
			}
			return o.pulseGain * (w.at(k) - w.at(t))
		}
		y := w.at(k)
		if o.warp == 4 {
			y += o.amt * (w.at(math.Min(0.9999999, 1-math.Abs(2*k-1))) - y)
		}
		return y
	}
	prev := o.prev[u]
	for j := range x {
		p += dt
		off := 0.0
		if pm != nil {
			off = pm[j]
		}
		wrapped := p >= 1
		if wrapped {
			p--
		}
		cur := read(p, off)
		if sync {
			if wrapped {
				d := read(0, off) - read(0.9999999, off)
				a := math.Min(1, p/dt)
				prev += d * stepBefore(a)
				cur += d * stepAfter(a)
			}
			x[j] = prev
			prev = cur
		} else {
			x[j] = cur
			prev = cur
		}
	}
	o.ph[u], o.prev[u] = p, prev
}

func init() {
	RegisterInstrument("wavesynth", func(fs float64, seed uint64, _ []SampleZone) Instrument { return newWaveSynth(fs, seed) })
}
