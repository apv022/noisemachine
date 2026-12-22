package dsp

import (
	"errors"
	"math"
	"strconv"

	"github.com/apv022/noisemachine/internal/audio"
)

// fmAlgo lists, for operators 1-6, which operators modulate it (bit 0 = op 1),
// plus the carriers and the operator with feedback.
type fmAlgo struct {
	mod    [6]uint8
	out    uint8
	fbFrom int // operator whose output feeds back
	fbInto int
}

func alg(out string, fbFrom, fbInto int, links ...string) fmAlgo {
	a := fmAlgo{fbFrom: fbFrom - 1, fbInto: fbInto - 1}
	for _, c := range out {
		a.out |= 1 << (c - '1')
	}
	for _, l := range links { // "21" = operator 2 modulates operator 1
		a.mod[l[1]-'1'] |= 1 << (l[0] - '1')
	}
	return a
}

var fmAlgos = [32]fmAlgo{
	alg("13", 6, 6, "21", "65", "54", "43"),
	alg("13", 2, 2, "21", "65", "54", "43"),
	alg("14", 6, 6, "32", "21", "65", "54"),
	alg("14", 4, 6, "32", "21", "65", "54"),
	alg("135", 6, 6, "21", "43", "65"),
	alg("135", 5, 6, "21", "43", "65"),
	alg("13", 6, 6, "21", "43", "65", "53"),
	alg("13", 4, 4, "21", "43", "65", "53"),
	alg("13", 2, 2, "21", "43", "65", "53"),
	alg("14", 3, 3, "32", "21", "54", "64"),
	alg("14", 6, 6, "32", "21", "54", "64"),
	alg("13", 2, 2, "21", "43", "53", "63"),
	alg("13", 6, 6, "21", "43", "53", "63"),
	alg("13", 6, 6, "21", "43", "54", "64"),
	alg("13", 2, 2, "21", "43", "54", "64"),
	alg("1", 6, 6, "21", "31", "43", "51", "65"),
	alg("1", 2, 2, "21", "31", "43", "51", "65"),
	alg("1", 3, 3, "21", "31", "41", "54", "65"),
	alg("145", 6, 6, "32", "21", "64", "65"),
	alg("124", 3, 3, "31", "32", "54", "64"),
	alg("1245", 3, 3, "31", "32", "64", "65"),
	alg("1345", 6, 6, "21", "63", "64", "65"),
	alg("1245", 6, 6, "32", "64", "65"),
	alg("12345", 6, 6, "63", "64", "65"),
	alg("12345", 6, 6, "64", "65"),
	alg("124", 6, 6, "32", "54", "64"),
	alg("124", 3, 3, "32", "54", "64"),
	alg("136", 5, 5, "21", "43", "54"),
	alg("1235", 6, 6, "43", "65"),
	alg("1236", 5, 5, "43", "54"),
	alg("12345", 6, 6, "65"),
	alg("123456", 6, 6),
}

type fmOpSlots struct {
	level, on, fixed, coarse, fine, detune, velocity, ampmod, ratescale, brk, ldepth, rdepth, lcurve, rcurve int
	rate, lev                                                                                                [4]int
}

type fmSlots struct {
	op                                                                            [6]fmOpSlots
	algorithm, feedback, program, brightness, attack, release, keysync, transpose int
	lwave, lspeed, ldelay, lpitch, lamp, lsens, lsync, wheel                      int
	prate, plev                                                                   [4]int
	mode, glide, poly, velocity, tune, fine, level                                int
}

// FM6 is a six-operator FM synth.
type FM6 struct {
	polyBase
	p     *instParams
	sl    fmSlots
	v     []float64 // the settings in use: the panel or a bank voice
	bank  [][]float64
	pool  []fmVoice
	lfoPh float64
	lfoN  int64
	lfo   float64
	begun bool
}

type fmOp struct {
	ph, inc float64
	eg      fmEnv
	amp, dA float64
	base    float64 // output level in 0.7526 dB steps, 127 = full
	rateAdd float64
}

type fmVoice struct {
	voiceBase
	s      *FM6
	op     [6]fmOp
	peg    fmEnv
	fb     [2]float64
	lfoPh  float64
	lfoDly float64
	quiet  int
}

// fmEnv is a four-rate, four-level envelope. The level is in the same 0.75 dB
// steps as the operator level (0-127).
type fmEnv struct {
	stage int
	x     float64
}

func newFM6(fs float64, seed uint64) *FM6 {
	s := &FM6{p: bindParams("fm6"), pool: make([]fmVoice, 32)}
	at := s.p.at
	for i := range s.sl.op {
		p, o := "op"+strconv.Itoa(i+1)+".", &s.sl.op[i]
		*o = fmOpSlots{level: at(p + "level"), on: at(p + "on"), fixed: at(p + "fixed"), coarse: at(p + "coarse"), fine: at(p + "fine"), detune: at(p + "detune"),
			velocity: at(p + "velocity"), ampmod: at(p + "ampmod"), ratescale: at(p + "ratescale"), brk: at(p + "break"), ldepth: at(p + "leftdepth"), rdepth: at(p + "rightdepth"),
			lcurve: at(p + "leftcurve"), rcurve: at(p + "rightcurve")}
		for j := 0; j < 4; j++ {
			o.rate[j], o.lev[j] = at(p+"rate"+strconv.Itoa(j+1)), at(p+"level"+strconv.Itoa(j+1))
		}
	}
	l := &s.sl
	l.algorithm, l.feedback, l.program, l.brightness, l.attack, l.release, l.keysync, l.transpose = at("algorithm"), at("feedback"), at("program"), at("brightness"), at("attack"), at("release"), at("keysync"), at("transpose")
	l.lwave, l.lspeed, l.ldelay, l.lpitch, l.lamp, l.lsens, l.lsync, l.wheel = at("lfo.wave"), at("lfo.speed"), at("lfo.delay"), at("lfo.pitch"), at("lfo.amp"), at("lfo.pitchSens"), at("lfo.sync"), at("wheel")
	for j := 0; j < 4; j++ {
		l.prate[j], l.plev[j] = at("pitch.rate"+strconv.Itoa(j+1)), at("pitch.level"+strconv.Itoa(j+1))
	}
	l.mode, l.glide, l.poly, l.velocity, l.tune, l.fine, l.level = at("mode"), at("glide"), at("polyphony"), at("velocity"), at("tune"), at("fine"), at("level")
	s.v = make([]float64, len(s.p.v))
	vs := make([]voiceImpl, len(s.pool))
	for i := range s.pool {
		s.pool[i].s = s
		vs[i] = &s.pool[i]
	}
	s.init(fs, seed, vs)
	s.pre = s.tick
	s.SetParams(Params{})
	return s
}

// SetAssets implements AssetUser: "bank" is a DX7 .syx file.
func (s *FM6) SetAssets(_ map[string]*audio.Buffer, blobs map[string][]byte) error {
	s.bank = nil
	b := blobs["bank"]
	if b == nil {
		return errors.New("the bank must be a .syx file")
	}
	voices, err := ParseFMBank(b)
	if err != nil {
		return err
	}
	for _, v := range voices {
		x := make([]float64, len(s.p.v))
		for i, q := range s.p.kind.Params {
			x[i] = q.Default
			if y, ok := v.Params[q.Name]; ok {
				x[i] = y
			}
		}
		s.bank = append(s.bank, x)
	}
	return nil
}

// SetParams implements Instrument.
func (s *FM6) SetParams(p Params) {
	if !s.p.load(p) && s.begun {
		return
	}
	s.begun = true
	l, v := &s.sl, s.p.v
	s.setVoicing(v[l.mode], v[l.poly], v[l.glide], v[l.level])
	copy(s.v, v)
	if n := int(v[l.program]); n > 0 && n <= len(s.bank) {
		copy(s.v, s.bank[n-1])
		for _, k := range []int{l.brightness, l.attack, l.release, l.wheel, l.mode, l.poly, l.glide, l.velocity, l.tune, l.fine, l.level} {
			s.v[k] = v[k]
		}
	}
}

// fmLevel maps a 0-99 setting to 0.75 dB steps, steeper at the bottom.
func fmLevel(x float64) float64 {
	if x >= 20 {
		return x + 28
	}
	return 5.2 * math.Pow(x, 0.735)
}

// fmRate is the envelope speed in level steps per second for a 0-99 rate.
func fmRate(r float64) float64 {
	return 0.28 * math.Exp2(0.1602*clamp(r, 0, 120)) / 0.7526
}

func (e *fmEnv) next(rate, lev func(i int) float64, dt float64) float64 {
	if e.stage < 4 && e.stage != 3 {
		t := lev(e.stage)
		if e.move(t, rate(e.stage), dt) {
			e.stage++ // stage 3 waits for the key to go up
		}
	} else if e.stage == 4 {
		e.move(lev(3), rate(3), dt)
	}
	return e.x
}

// move heads for level t. Rising is quick and rounds off near the top, as an
// exponential in level; falling is a straight line in dB.
func (e *fmEnv) move(t, rate, dt float64) bool {
	if t > e.x {
		if e.x < 54 {
			e.x = 54 // the inaudible part of an attack is skipped
		}
		e.x += (136 - e.x) * math.Min(1, rate*dt/8.5)
		if e.x >= t {
			e.x = t
			return true
		}
		return false
	}
	e.x -= rate * dt
	if e.x <= t {
		e.x = t
		return true
	}
	return false
}

func fmScaleCurve(groups, depth float64, curve int) float64 {
	var x float64
	if curve == 0 || curve == 3 {
		x = groups * depth * 0.0803
	} else {
		e := groups
		if groups > 4 {
			e = 2 * math.Exp2(math.Min(groups, 20)/4)
			if groups > 20 {
				e += 15.5 * (groups - 20)
			}
		}
		x = math.Min(e, 250) * depth * 0.01004
	}
	if curve < 2 {
		return -x
	}
	return x
}

func (s *FM6) lfoRate() float64 {
	x := s.v[s.sl.lspeed]
	if x <= 65 {
		return 0.0625 + 0.17*x
	}
	return 11.1 * math.Pow(1.045, x-65)
}

func fmLFO(wave int, p float64, n int64, seed uint64) float64 {
	switch wave {
	case 0:
		return 1 - 4*math.Abs(p-0.5)
	case 1:
		return 1 - 2*p
	case 2:
		return 2*p - 1
	case 3:
		if p < 0.5 {
			return 1
		}
		return -1
	case 4:
		return fsin(p)
	}
	return hashBi(seed, n)
}

func (s *FM6) tick() {
	s.lfoPh += s.lfoRate() * tickN / s.fs
	if s.lfoPh >= 1 {
		s.lfoPh -= math.Floor(s.lfoPh)
		s.lfoN++
	}
	s.lfo = fmLFO(int(s.v[s.sl.lwave]), s.lfoPh, s.lfoN, s.seed)
}

func (v *fmVoice) start(legato bool) {
	s := v.s
	p, l := s.v, &s.sl
	if legato {
		for i := range v.op {
			if v.op[i].eg.stage == 4 {
				v.op[i].eg.stage = 1
			}
		}
		return
	}
	v.quiet, v.lfoPh, v.lfoDly = 0, 0, 0
	v.fb = [2]float64{}
	v.peg = fmEnv{x: p[l.plev[3]]}
	key := float64(v.key)
	vel := 1 - math.Exp(-v.vel*127/38.5)
	for i := range v.op {
		o, q := &v.op[i], &l.op[i]
		if p[l.keysync] >= 0.5 {
			o.ph = 0
		} else {
			o.ph = v.rng.Float()
		}
		// output level: setting, keyboard scaling, velocity
		off := key - (p[q.brk] + 9) // break point 39 is C3 here (MIDI 48)
		lv := fmLevel(p[q.level])
		if off >= 0 {
			lv += fmScaleCurve(math.Floor((off+1)/3), p[q.rdepth], int(p[q.rcurve]))
		} else {
			lv += fmScaleCurve(math.Floor((1-off)/3), p[q.ldepth], int(p[q.lcurve]))
		}
		lv = clamp(lv, 0, 127)
		lv += p[q.velocity] / 8 * 2 * (254*vel/0.963 - 239) / 32 * 2 / 2
		o.base = lv
		o.rateAdd = math.Floor(p[q.ratescale]*clamp(math.Floor(key/3)-7, 0, 31)/8) * 64 / 41
		o.eg = fmEnv{x: math.Min(fmLevel(p[q.lev[3]]), 127)}
		o.amp = -1
	}
}

func (v *fmVoice) release() {
	for i := range v.op {
		v.op[i].eg.stage = 4
	}
	v.peg.stage = 4
}

// pitch envelope level in octaves: 50 is the note, 0 and 99 four octaves away.
func fmPitchLevel(x float64) float64 {
	d := x - 50
	a := math.Abs(d)
	if a > 33 {
		a = 33 + (a-33)*(1+0.29*(a-33))
	}
	return math.Copysign(math.Min(a, 128), d) / 32
}

func (v *fmVoice) control(n int) {
	s := v.s
	p, l := s.v, &s.sl
	dt := float64(n) / s.fs
	// LFO with its onset delay
	lfo := s.lfo
	if p[l.lsync] >= 0.5 {
		v.lfoPh += dt * s.lfoRate()
		lfo = fmLFO(int(p[l.lwave]), frac(v.lfoPh), int64(v.lfoPh), v.order)
	}
	if d := p[l.ldelay]; d > 0 {
		wait := 0.02 * math.Exp2(d/14.5)
		age := float64(v.age) / s.fs
		lfo *= clamp((age-wait*0.6)/(wait*0.4+0.001), 0, 1)
	}
	sens := [8]float64{0, 10, 20, 33, 55, 92, 153, 255}[int(p[l.lsens])] / 255
	depth := p[l.lpitch] / 99 * sens
	pm := lfo * (depth + s.wheel*p[l.wheel]/99*0.06)
	// pitch envelope, linear in its own steps
	pe := &v.peg
	target := p[l.plev[min(pe.stage, 3)]]
	step := 0.35 * math.Exp2(p[l.prate[min(pe.stage, 3)]]/9.5) * dt
	if d := target - pe.x; math.Abs(d) <= step {
		pe.x = target
		if pe.stage < 2 {
			pe.stage++
		}
	} else {
		pe.x += math.Copysign(step, d)
	}
	oct := pm + fmPitchLevel(pe.x)
	note := v.pitch + s.bend + p[l.tune] + p[l.fine]/100 + p[l.transpose]
	hz := noteHz(note) * fexp2(oct)
	a := &fmAlgos[int(p[l.algorithm])-1]
	am := 0.0
	if p[l.lamp] > 0 {
		am = p[l.lamp] / 99 * (0.5 - 0.5*lfo)
	}
	bright := p[l.brightness] * 24
	speedA, speedR := -30*p[l.attack], -30*p[l.release]
	for i := range v.op {
		o, q := &v.op[i], &l.op[i]
		var f float64
		if p[q.fixed] >= 0.5 {
			f = math.Pow(10, float64(int(p[q.coarse])&3)+p[q.fine]/100) * (1 + p[q.detune]*0.0016)
		} else {
			c := p[q.coarse]
			if c == 0 {
				c = 0.5
			}
			// the hardware detunes by a nearly constant number of beats
			f = hz*c*(1+p[q.fine]/100) + p[q.detune]*0.026*math.Sqrt(hz/16)
		}
		o.inc = clamp(f/s.fs, 0, 0.5)
		carrier := a.out>>i&1 == 1
		eg := o.eg.next(func(st int) float64 {
			r := p[q.rate[st]] + o.rateAdd
			if st == 0 {
				r += speedA
			} else {
				r += speedR
			}
			return fmRate(r)
		}, func(st int) float64 { return fmLevel(p[q.lev[st]]) }, dt)
		db := eg - 127 + o.base - 127
		if !carrier {
			db += bright
			db = math.Min(db, 0)
		}
		if m := int(p[q.ampmod]); m > 0 && am > 0 {
			db -= am * [4]float64{0, 32, 54, 127}[m]
		}
		amp := 0.0
		if p[q.on] >= 0.5 && db > -120 && eg > 0 {
			amp = fexp2(db * 0.125)
		}
		if o.amp < 0 {
			o.amp = 0
		}
		o.dA = (amp - o.amp) / float64(n)
	}
}

func (v *fmVoice) render(l, r []float64, tick bool) bool {
	s := v.s
	if tick {
		v.control(len(l))
	}
	p, sl := s.v, &s.sl
	a := &fmAlgos[int(p[sl.algorithm])-1]
	const index = 13.119 / (2 * math.Pi)
	fb := 0.0
	if f := p[sl.feedback]; f > 0 {
		fb = index * math.Exp2(f-8)
	}
	carriers := 0
	for i := 0; i < 6; i++ {
		carriers += int(a.out >> i & 1)
	}
	gain := velGain(1, 0) * 0.42 / math.Sqrt(float64(carriers))
	if g := p[sl.velocity]; g != 0.7 {
		gain *= velGain(v.vel, g) / velGain(v.vel, 0.7)
	}
	gain *= velGain(v.vel, 0.3)
	var o [6]float64
	any := 0.0
	for k := range l {
		sum := 0.0
		for i := 5; i >= 0; i-- {
			op := &v.op[i]
			op.amp += op.dA
			op.ph += op.inc
			if op.ph >= 1 {
				op.ph--
			}
			if op.amp < 1e-7 {
				o[i] = 0
				if i == a.fbFrom {
					v.fb[1], v.fb[0] = v.fb[0], 0
				}
				continue
			}
			x := op.ph
			for m := a.mod[i]; m != 0; m &= m - 1 {
				switch m & -m {
				case 1 << 1:
					x += index * o[1]
				case 1 << 2:
					x += index * o[2]
				case 1 << 3:
					x += index * o[3]
				case 1 << 4:
					x += index * o[4]
				case 1 << 5:
					x += index * o[5]
				}
			}
			if i == a.fbInto && fb > 0 {
				x += fb * (v.fb[0] + v.fb[1]) * 0.5
			}
			y := fsin(x) * op.amp
			o[i] = y
			if i == a.fbFrom {
				v.fb[1], v.fb[0] = v.fb[0], y
			}
			if a.out>>i&1 == 1 {
				sum += y
			}
		}
		sum *= gain
		l[k], r[k] = sum, sum
	}
	// done when every carrier has faded after release
	for i := range v.op {
		if a.out>>i&1 == 1 {
			any = math.Max(any, v.op[i].amp)
		}
	}
	if any < 1e-5 && (!v.gate && !v.pedal || v.age > int(s.fs) && any < 1e-7) {
		v.quiet++
	} else {
		v.quiet = 0
	}
	return v.quiet < 60
}

func init() {
	RegisterInstrument("fm6", func(fs float64, seed uint64, _ []SampleZone) Instrument { return newFM6(fs, seed) })
}
