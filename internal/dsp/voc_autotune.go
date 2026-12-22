package dsp

import (
	"math"
)

// Voice ranges: lowest and highest pitch followed. The lowest pitch sets the
// latency. Order matches catalog.VoiceRanges.
var vocRanges = [][2]float64{{70, 1100}, {150, 1400}, {105, 950}, {80, 700}, {60, 450}, {45, 2000}}
var vocFast = [][2]float64{{110, 1100}, {200, 1400}, {150, 950}, {110, 700}, {80, 450}, {80, 2000}}

func vocRange(i float64, fast bool) (lo, hi float64) {
	k := int(clamp(i, 0, float64(len(vocRanges)-1)))
	if fast {
		return vocFast[k][0], vocFast[k][1]
	}
	return vocRanges[k][0], vocRanges[k][1]
}

// vocTuner chooses the note to sing and how fast to get there.
type vocTuner struct {
	mask      uint16 // allowed pitch classes, absolute
	tau       float64
	amount    float64
	humanise  float64
	flex      float64
	bias      float64 // semitones
	hyst      float64
	offset    float64
	transpose float64
	vibDepth  float64
	vibRate   float64
	vibOnset  float64
	follow    func() float64 // key input note, 0 = none

	note   float64 // current target, 0 = none
	held   float64 // seconds on this note
	corr   float64 // semitones
	vib    float64
	silent float64
	Pitch  float64
	Cents  float64
	Conf   float64
}

func (a *vocTuner) allowed(n int) bool { return a.mask&(1<<uint(((n%12)+12)%12)) != 0 }

func (a *vocTuner) nearest(m float64) float64 {
	c := int(math.Round(m))
	best, bd := 0, math.Inf(1)
	for n := c - 7; n <= c+7; n++ {
		if d := math.Abs(float64(n) - m); a.allowed(n) && d < bd {
			best, bd = n, d
		}
	}
	if math.IsInf(bd, 1) {
		return 0
	}
	return float64(best)
}

func (a *vocTuner) step(rd vocReading, dt float64) float64 {
	if rd.hz <= 0 {
		a.silent += dt
		if a.silent > 0.03 {
			a.note, a.held, a.corr, a.vib = 0, 0, 0, 0
			a.Pitch, a.Cents, a.Conf = 0, 0, rd.clarity
		}
		return 1
	}
	a.silent = 0
	m := 69 + 12*math.Log2(rd.hz/440)
	a.Pitch, a.Conf = m, rd.clarity
	target := 0.0
	if a.follow != nil {
		target = a.follow()
	}
	if target > 0 {
		target += 12 * math.Round((m-target)/12) // stay in the singer's octave
	} else {
		target = a.nearest(m + a.bias)
		if target != 0 && a.note != 0 && target != a.note && a.allowed(int(a.note)) &&
			math.Abs(m+a.bias-a.note) < math.Abs(m+a.bias-target)+2*a.hyst {
			target = a.note
		}
	}
	fresh := a.note == 0
	if target != a.note {
		a.note, a.held, a.vib = target, 0, 0
	}
	a.held += dt
	want := 0.0
	if target != 0 {
		err := target - m
		w := 1.0
		if a.flex > 0 {
			lim := 0.55 - 0.45*a.flex
			w = clamp(1-(math.Abs(err)-lim)/0.15, 0, 1)
		}
		want = err * a.amount * w
	}
	tau := a.tau
	if a.humanise > 0 {
		tau += a.humanise * 0.3 * clamp((a.held-0.1)/0.25, 0, 1)
	}
	if tau < 0.0008 || fresh && a.tau < 0.01 {
		a.corr = want
	} else {
		a.corr += (want - a.corr) * (1 - math.Exp(-dt/tau))
	}
	out := a.corr + a.offset + a.transpose
	if a.vibDepth > 0 {
		a.vib += dt * a.vibRate
		if a.vib >= 1 {
			a.vib--
		}
		out += a.vibDepth * math.Sin(2*math.Pi*a.vib) * clamp((a.held-a.vibOnset)/0.25, 0, 1)
	}
	a.Cents = a.corr * 100
	if math.Abs(out) < 1e-4 {
		return 1
	}
	return math.Exp2(out / 12)
}

// Autotune is real-time pitch correction for one voice.
type Autotune struct {
	fs     float64
	key    [36]float64
	set    bool
	trk    *vocTracker
	voc    *vocVoice
	side   *vocTracker
	tune   vocTuner
	src    int // 0 project, 1 custom
	notes  uint16
	custom uint16
	proj   uint16
	useKey bool
	sideL  []float32
	sideR  []float32
	last   float64
	lastAt float64
}

// NewAutotune builds the effect.
func NewAutotune(fs float64) *Autotune {
	a := &Autotune{fs: fs, proj: 0xfff}
	a.tune.follow = a.followNote
	return a
}

func scaleMask(root int, set []int) uint16 {
	var m uint16
	for _, s := range set {
		m |= 1 << uint((s+root)%12)
	}
	if m == 0 {
		m = 0xfff
	}
	return m
}

var vocNoteParams = [12]string{"note.c", "note.cs", "note.d", "note.ds", "note.e", "note.f", "note.fs", "note.g", "note.gs", "note.a", "note.as", "note.b"}

func (a *Autotune) SetParams(p Params, _ float64) {
	k := [36]float64{p.Get("key", 0), p.Get("root", 0), p.Get("scale", 0), p.Get("speed", 20), p.Get("amount", 1), p.Get("humanise", 0),
		p.Get("flex", 0), p.Get("bias", 0), p.Get("offset", 0), p.Get("transpose", 0), p.Get("formant", 0), p.Get("range", 0), p.Get("fast", 0),
		p.Get("vibDepth", 0), p.Get("vibRate", 5.5), p.Get("vibOnset", 0.3), p.Get("hysteresis", 10), p.Get("follow", 0)}
	for i, n := range vocNoteParams {
		k[20+i] = p.Get(n, 1)
	}
	if a.set && k == a.key {
		return
	}
	if !a.set || k[11] != a.key[11] || k[12] != a.key[12] {
		lo, hi := vocRange(k[11], k[12] > 0.5)
		a.trk = newVocTracker(a.fs, lo, hi, k[12] > 0.5)
		a.voc = newVocVoice(a.trk)
		a.voc.want = a.tune.step
	}
	a.key, a.set = k, true
	a.src = int(k[0])
	set := vocScales[int(clamp(k[2], 0, float64(len(vocScales)-1)))]
	a.custom = scaleMask(int(k[1]), set)
	a.notes = 0
	for i := 0; i < 12; i++ {
		if k[20+i] > 0.5 {
			a.notes |= 1 << uint(i)
		}
	}
	t := &a.tune
	t.tau = k[3] / 1000 / 1.6
	t.amount, t.humanise, t.flex = k[4], k[5], k[6]
	t.bias, t.offset, t.transpose = k[7]/100, k[8]/100, k[9]
	t.vibDepth, t.vibRate, t.vibOnset, t.hyst = k[13]/100, k[14], k[15], k[16]/100
	a.voc.formant = math.Exp2(k[10] / 12)
	a.useKey = k[17] > 0.5
	if a.useKey && a.side == nil {
		a.side = newVocTracker(a.fs, 60, 1500, false)
	}
	a.masks()
}

func (a *Autotune) masks() {
	m := a.proj
	if a.src == 1 {
		m = a.custom
	}
	a.tune.mask = m & a.notes
}

// SetContext receives the project key and the notes to follow.
func (a *Autotune) SetContext(c *Context) {
	if m := scaleMask(((c.KeyRoot%12)+12)%12, c.Scale); m != a.proj {
		a.proj = m
		a.masks()
	}
	a.sideL, a.sideR = c.SideL, c.SideR
}

// followNote is the note heard on the key input around the current grain.
func (a *Autotune) followNote() float64 {
	if !a.useKey || a.side == nil {
		return 0
	}
	if rd := a.side.at(a.voc.o); rd.hz > 0 {
		a.last, a.lastAt = math.Round(69+12*math.Log2(rd.hz/440)), a.voc.o
	} else if a.voc.o-a.lastAt > 0.5*a.fs {
		a.last = 0
	}
	return a.last
}

func (a *Autotune) Process(l, r []float32) {
	if a.trk == nil {
		a.SetParams(Params{}, 120)
	}
	n0 := a.trk.n
	for i := range l {
		a.trk.push(l[i], r[i])
	}
	if a.side != nil {
		for i := range l {
			var x, y float32
			if i < len(a.sideL) && i < len(a.sideR) {
				x, y = a.sideL[i], a.sideR[i]
			}
			a.side.push(x, y)
		}
	}
	p0 := n0 - int64(a.trk.delay)
	a.voc.advance(float64(p0) + float64(len(l)))
	for i := range l {
		l[i], r[i] = a.voc.read(p0 + int64(i))
	}
}

// Latency in frames.
func (a *Autotune) Latency() int {
	if a.trk == nil {
		a.SetParams(Params{}, 120)
	}
	return a.trk.delay
}

func (a *Autotune) Tail() float64 { return 0.1 }

// Report gives the sung pitch, the target, the correction and the confidence.
func (a *Autotune) Report() map[string]float64 {
	return map[string]float64{"pitch": a.tune.Pitch, "target": a.tune.note, "cents": a.tune.Cents, "confidence": a.tune.Conf}
}

func init() {
	RegisterEffect("autotune", func(fs float64, _ uint64) Effect { return NewAutotune(fs) })
}
