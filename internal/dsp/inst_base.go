package dsp

import (
	"math"

	"github.com/apv022/noisemachine/internal/catalog"
)

// instParams binds a catalog kind's parameters to slots of a flat array.
type instParams struct {
	kind *catalog.Kind
	idx  map[string]int
	v    []float64
}

func bindParams(typ string) *instParams {
	k, ok := catalog.Instrument(typ)
	if !ok {
		panic("dsp: no catalog entry for " + typ)
	}
	b := &instParams{kind: k, idx: make(map[string]int, len(k.Params)), v: make([]float64, len(k.Params))}
	for i, p := range k.Params {
		b.idx[p.Name] = i
		b.v[i] = p.Default
	}
	return b
}

// at returns the slot of a parameter.
func (b *instParams) at(name string) int {
	i, ok := b.idx[name]
	if !ok {
		panic("dsp: " + b.kind.Type + " has no parameter " + name)
	}
	return i
}

// load reads p and reports whether anything changed.
func (b *instParams) load(p Params) bool {
	changed := false
	for i := range b.kind.Params {
		q := &b.kind.Params[i]
		x, ok := p[q.Name]
		if !ok {
			x = q.Default
		}
		if x != b.v[i] {
			b.v[i] = x
			changed = true
		}
	}
	return changed
}

func (b *instParams) get(name string) float64 { return b.v[b.at(name)] }

// tickN is the control interval in frames.
const tickN = 16

const (
	modePoly = iota
	modeMono
	modeLegato
)

// voiceBase is the part of a voice that note handling needs.
type voiceBase struct {
	id, key int
	on      bool // sounding
	gate    bool // key down
	pedal   bool // held by the sustain pedal only
	fresh   bool // nothing rendered yet
	vel     float64
	relVel  float64
	press   float64
	pitch   float64 // 12-tone note number now, before bend
	target  float64
	glide   float64 // semitones per tick
	order   uint64
	length  int // frames, 0 = unknown
	age     int // frames
	alt     float64
	rng     Rand
	lastL   float64
	lastR   float64
	resL    float64
	resR    float64
}

func (v *voiceBase) base() *voiceBase { return v }

type voiceImpl interface {
	base() *voiceBase
	// start begins the note described by the base. legato keeps the sound
	// going and only follows the new pitch and velocity.
	start(legato bool)
	release()
	// render overwrites l and r (at most tickN frames) and reports whether the
	// voice is still sounding. tick is true at the start of a control interval.
	render(l, r []float64, tick bool) bool
}

// polyBase does note handling, controllers, tuning, glide and voice mixing for
// every instrument built on it.
type polyBase struct {
	fs     float64
	seed   uint64
	count  uint64
	voices []voiceImpl
	hz     func(float64) float64

	mode    int
	limit   int
	glide   float64 // seconds
	gain    float64
	curGain float64

	bend, bendT   float64
	wheel, wheelT float64
	press, pressT float64
	timbre        float64
	expr, exprT   float64
	keyPress      [128]float64
	cc            [128]float64
	pedalDown     bool
	held          []heldNote
	last          float64
	hasLast       bool
	alt           float64

	tempo   float64
	beat    float64
	playing bool
	clock   int64

	pre  func()               // runs once per control interval before the voices
	post func(l, r []float64) // processes the voice mix, may be nil
	tail int                  // frames post keeps sounding after the last voice
	ring int

	sumL, sumR, vl, vr [tickN]float64
}

func (b *polyBase) init(fs float64, seed uint64, voices []voiceImpl) {
	b.fs, b.seed, b.voices = fs, seed, voices
	b.held = make([]heldNote, 0, 128)
	b.limit, b.tempo, b.gain, b.curGain, b.expr, b.exprT = len(voices), 120, 1, -1, 1, 1
	b.alt = 1
}

// setVoicing applies the shared voice parameters.
func (b *polyBase) setVoicing(mode, limit, glide, levelDB float64) {
	b.mode, b.glide = int(mode), glide
	b.limit = min(max(int(limit), 1), len(b.voices))
	b.gain = math.Pow(10, levelDB/20)
	if levelDB <= -59.9 {
		b.gain = 0
	}
}

// SetTuning implements TuningUser.
func (b *polyBase) SetTuning(hz func(float64) float64) { b.hz = hz }

// SetContext implements ContextUser.
func (b *polyBase) SetContext(c *Context) {
	b.tempo, b.playing = c.Tempo, c.Playing
	if c.Playing {
		b.beat = c.Beat
	}
}

// tune maps a key to a 12-tone note number under the project tuning.
func (b *polyBase) tune(note float64) float64 {
	if b.hz == nil {
		return note
	}
	h := b.hz(note)
	if !(h > 1) {
		return 0
	}
	return hzNote(h)
}

// NoteOn implements Instrument.
func (b *polyBase) NoteOn(id, pitch int, vel float64) { b.NoteOnExpr(id, pitch, vel, Expr{}) }

// NoteOnExpr implements ExprInstrument.
func (b *polyBase) NoteOnExpr(id, pitch int, vel float64, e Expr) {
	b.count++
	target := b.tune(float64(pitch)) + e.Cents/100
	from := target
	glide := b.glide
	if e.Slide {
		glide = math.Max(glide, 0.06)
	}
	if b.hasLast && glide > 0.0015 {
		from = b.last
	}
	b.last, b.hasLast = target, true
	b.alt = -b.alt
	if b.mode != modePoly {
		if len(b.held) == cap(b.held) {
			b.held = append(b.held[:0], b.held[1:]...)
		}
		b.held = append(b.held, heldNote{id, pitch, vel})
	}
	var v voiceImpl
	legato := false
	if b.mode != modePoly || e.Slide {
		if v = b.newest(); v != nil {
			h := v.base()
			if b.mode == modeLegato && (h.gate || h.pedal) || e.Slide {
				legato = true
			}
			if legato {
				from = h.pitch
			}
		}
		if !legato && b.mode == modePoly {
			v = nil
		}
	}
	if v == nil {
		v = b.alloc()
	}
	h := v.base()
	if !legato {
		if h.on {
			h.resL, h.resR = h.lastL, h.lastR // fade the stolen sound out
		}
		h.rng = seedRand(Hash(b.seed, b.count, uint64(pitch)))
		h.age, h.fresh = 0, true
	}
	h.id, h.key, h.vel, h.press, h.order, h.length, h.alt = id, pitch, vel, 0, b.count, e.Len, b.alt
	h.on, h.gate, h.pedal = true, true, false
	h.setGlide(from, target, glide, b.fs)
	v.start(legato)
}

func (h *voiceBase) setGlide(from, target, sec, fs float64) {
	h.pitch, h.target = from, target
	ticks := math.Max(1, sec*fs/tickN)
	h.glide = math.Abs(target-from) / ticks
}

func (b *polyBase) newest() voiceImpl {
	var best voiceImpl
	for _, v := range b.voices {
		if h := v.base(); h.on && (best == nil || h.order > best.base().order) {
			best = v
		}
	}
	return best
}

// alloc finds a free voice, or steals: released first, then the oldest.
func (b *polyBase) alloc() voiceImpl {
	n := b.limit
	if b.mode != modePoly {
		n = 1
	}
	var best voiceImpl
	score := func(h *voiceBase) int {
		switch {
		case !h.on:
			return 0
		case !h.gate:
			return 1
		}
		return 2
	}
	for _, v := range b.voices[:n] {
		h := v.base()
		if best == nil {
			best = v
			continue
		}
		o := best.base()
		if s, t := score(h), score(o); s < t || s == t && s > 0 && h.order < o.order {
			best = v
		}
	}
	return best
}

// NoteOff implements Instrument.
func (b *polyBase) NoteOff(id int) { b.noteOff(id, 0.5) }

func (b *polyBase) noteOff(id int, vel float64) {
	if b.mode != modePoly {
		for i, h := range b.held {
			if h.id == id {
				b.held = append(b.held[:i], b.held[i+1:]...)
				break
			}
		}
	}
	for _, v := range b.voices {
		h := v.base()
		if !h.on || !h.gate || h.id != id {
			continue
		}
		if b.mode != modePoly && len(b.held) > 0 {
			n := b.held[len(b.held)-1]
			h.id, h.key = n.id, n.pitch
			t := b.tune(float64(n.pitch))
			b.last = t
			h.setGlide(h.pitch, t, b.glide, b.fs)
			v.start(true)
			return
		}
		h.gate, h.relVel = false, vel
		if b.pedalDown {
			h.pedal = true
			continue
		}
		v.release()
	}
}

// AllOff implements Instrument.
func (b *polyBase) AllOff() {
	b.held = b.held[:0]
	b.pedalDown = false
	for _, v := range b.voices {
		if h := v.base(); h.on && (h.gate || h.pedal) {
			h.gate, h.pedal = false, false
			v.release()
		}
	}
}

// Control implements Controller.
func (b *polyBase) Control(kind, num int, x float64) {
	switch kind {
	case CtlBend:
		b.bendT = clamp(x, -48, 48)
	case CtlPressure:
		b.pressT = clamp(x, 0, 1)
	case CtlPolyPressure:
		if num >= 0 && num < 128 {
			for _, v := range b.voices {
				if h := v.base(); h.on && h.key == num {
					h.press = clamp(x, 0, 1)
				}
			}
		}
	case CtlCC:
		if num < 0 || num > 127 {
			return
		}
		x = clamp(x, 0, 1)
		b.cc[num] = x
		switch num {
		case 1:
			b.wheelT = x
		case 11:
			b.exprT = x
		case 74:
			b.timbre = x
		case 64:
			down := x >= 0.5
			if b.pedalDown && !down {
				for _, v := range b.voices {
					if h := v.base(); h.on && h.pedal {
						h.pedal = false
						v.release()
					}
				}
			}
			b.pedalDown = down
		case 120, 123:
			b.AllOff()
		}
	}
}

// Active implements Instrument.
func (b *polyBase) Active() bool {
	for _, v := range b.voices {
		if v.base().on {
			return true
		}
	}
	return b.ring > 0
}

// pressure of a voice, from the channel or its own key.
func (b *polyBase) pressure(h *voiceBase) float64 { return math.Max(b.press, h.press) }

// Process implements Instrument.
func (b *polyBase) Process(l, r []float32) {
	for len(l) > 0 {
		pos := int(b.clock % tickN)
		n := min(tickN-pos, len(l))
		tick := pos == 0
		if b.curGain < 0 {
			b.curGain, tick = b.gain, true
			b.bend, b.wheel, b.press, b.expr = b.bendT, b.wheelT, b.pressT, b.exprT
			if b.pre != nil && pos != 0 {
				b.pre()
			}
		}
		if pos == 0 {
			b.bend += (b.bendT - b.bend) * 0.25
			b.wheel += (b.wheelT - b.wheel) * 0.1
			b.press += (b.pressT - b.press) * 0.1
			b.expr += (b.exprT - b.expr) * 0.1
			if b.pre != nil {
				b.pre()
			}
		}
		any := false
		sl, sr := b.sumL[:n], b.sumR[:n]
		clear(sl)
		clear(sr)
		for _, v := range b.voices {
			h := v.base()
			if !h.on {
				continue
			}
			any = true
			b.renderVoice(v, h, sl, sr, tick)
		}
		if any {
			b.ring = b.tail
		}
		if b.post != nil && (any || b.ring > 0) {
			b.post(sl, sr)
		}
		if !any && b.ring > 0 {
			b.ring -= n
		}
		if any || b.ring > 0 {
			g0 := b.curGain
			g1 := g0 + (b.gain*b.expr-g0)*0.25
			d := (g1 - g0) / float64(n)
			for i := range sl {
				g0 += d
				l[i] += float32(sl[i] * g0)
				r[i] += float32(sr[i] * g0)
			}
			b.curGain = g1
		}
		b.clock += int64(n)
		if b.playing {
			b.beat += float64(n) / b.fs * b.tempo / 60
		}
		l, r = l[n:], r[n:]
	}
}

func (b *polyBase) renderVoice(v voiceImpl, h *voiceBase, sl, sr []float64, tick bool) {
	n := len(sl)
	if tick || h.fresh {
		if h.pitch != h.target {
			if d := h.target - h.pitch; math.Abs(d) <= h.glide || h.glide == 0 {
				h.pitch = h.target
			} else {
				h.pitch += math.Copysign(h.glide, d)
			}
		}
	}
	vl, vr := b.vl[:n], b.vr[:n]
	alive := v.render(vl, vr, tick || h.fresh)
	h.fresh = false
	h.age += n
	if h.resL != 0 || h.resR != 0 {
		const c = 0.97
		for i := range vl {
			vl[i] += h.resL
			vr[i] += h.resR
			h.resL *= c
			h.resR *= c
		}
		if math.Abs(h.resL)+math.Abs(h.resR) < 1e-6 {
			h.resL, h.resR = 0, 0
		}
	}
	for i := range vl {
		sl[i] += vl[i]
		sr[i] += vr[i]
	}
	h.lastL, h.lastR = vl[n-1], vr[n-1]
	if !alive {
		h.on, h.gate, h.pedal = false, false, false
		h.lastL, h.lastR = 0, 0
	}
}

// velGain is the level for a velocity with the given sensitivity.
func velGain(vel, amount float64) float64 { return 1 - amount + amount*vel*math.Sqrt(vel) }

// envDef is a delay-attack-hold-decay-sustain-release envelope. Curves run
// from -1 (slow start) through 0 (linear) to 1 (fast start).
type envDef struct{ delay, attack, hold, decay, sustain, release, ca, cd, cr float64 }

type envGen struct {
	stage     int // 0 idle, 1 delay, 2 attack, 3 hold, 4 decay, 5 sustain, 6 release
	t         float64
	val, from float64
}

func (e *envGen) gate()      { e.stage, e.t, e.from = 1, 0, e.val }
func (e *envGen) reset()     { *e = envGen{} }
func (e *envGen) idle() bool { return e.stage == 0 }

// regate resumes a held note without starting over.
func (e *envGen) regate() {
	if e.stage == 0 || e.stage == 6 {
		e.stage, e.t, e.from = 2, 0, e.val
	}
}

func (e *envGen) release() {
	if e.stage != 0 && e.stage != 6 {
		e.stage, e.t, e.from = 6, 0, e.val
	}
}

func curveShape(x, c float64) float64 {
	if c > -0.01 && c < 0.01 {
		return x
	}
	k := -7 * c
	return (math.Exp(k*x) - 1) / (math.Exp(k) - 1)
}

// next advances by dt seconds.
func (e *envGen) next(d *envDef, dt float64) float64 {
	e.t += dt
	for {
		switch e.stage {
		case 0:
			e.val = 0
			return 0
		case 1:
			if e.t < d.delay {
				return e.val
			}
			e.t -= d.delay
			e.stage = 2
		case 2:
			if e.t < d.attack {
				e.val = e.from + (1-e.from)*curveShape(e.t/d.attack, d.ca)
				return e.val
			}
			e.t -= d.attack
			e.val, e.stage = 1, 3
		case 3:
			if e.t < d.hold {
				return e.val
			}
			e.t -= d.hold
			e.stage = 4
		case 4:
			if e.t < d.decay {
				e.val = 1 + (d.sustain-1)*curveShape(e.t/d.decay, d.cd)
				return e.val
			}
			e.val, e.stage = d.sustain, 5
			return e.val
		case 5:
			e.val += (d.sustain - e.val) * math.Min(1, dt*60)
			return e.val
		case 6:
			if e.t < d.release {
				e.val = e.from * (1 - curveShape(e.t/d.release, d.cr))
				return e.val
			}
			e.stage, e.val = 0, 0
			return 0
		}
	}
}

// ramp fills buf with a line from a (exclusive) to b.
func ramp(buf []float64, a, b float64) {
	d := (b - a) / float64(len(buf))
	for i := range buf {
		a += d
		buf[i] = a
	}
}

// instSync are the note lengths of the "sync" choices after "off".
var instSync = []float64{0, 0.125, 1.0 / 6, 0.25, 0.375, 1.0 / 3, 0.5, 0.75, 2.0 / 3, 1, 1.5, 2, 4, 8, 16, 32}

// syncRate returns cycles per second for a rate or a synced note length.
func (b *polyBase) syncRate(sync int, hz float64) float64 {
	if sync > 0 && sync < len(instSync) {
		return b.tempo / 60 / instSync[sync]
	}
	return hz
}

// syncPhase is the position in a synced cycle on the song timeline, or on the
// free-running clock when not synced.
func (b *polyBase) syncPhase(sync int, hz float64) float64 {
	if sync > 0 && sync < len(instSync) && b.playing {
		return b.beat / instSync[sync]
	}
	return float64(b.clock) / b.fs * b.syncRate(sync, hz)
}
