package dsp

import "math"

const vocHarmonies = 4

// Harmoniser sings along with a voice: up to four extra parts in key.
type Harmoniser struct {
	fs     float64
	key    [40]float64
	set    bool
	trk    *vocTracker
	voc    [vocHarmonies]*vocVoice
	on     [vocHarmonies]bool
	steps  [vocHarmonies]int
	cents  [vocHarmonies]float64
	note   [vocHarmonies]float64
	glide  [vocHarmonies]float64
	wander [vocHarmonies]float64
	rng    *Rand
	loose  float64
	tight  float64
	degree bool
	src    int
	custom uint16
	proj   uint16
	dry    float32
	level  float64
	dL, dR []float32
	pitch  float64
}

// NewHarmoniser builds the effect.
func NewHarmoniser(fs float64, seed uint64) *Harmoniser {
	return &Harmoniser{fs: fs, proj: 0xfff, rng: NewRand(seed)}
}

var vocHarmNames = [vocHarmonies][3]string{{"v1.step", "v1.level", "v1.pan"}, {"v2.step", "v2.level", "v2.pan"}, {"v3.step", "v3.level", "v3.pan"}, {"v4.step", "v4.level", "v4.pan"}}

func (h *Harmoniser) SetParams(p Params, _ float64) {
	k := [40]float64{p.Get("key", 0), p.Get("root", 0), p.Get("scale", 1), p.Get("steps", 0), p.Get("dry", 0), p.Get("level", -6), p.Get("tune", 0.5), p.Get("humanise", 0.3),
		p.Get("formant", 0), p.Get("range", 0)}
	for i, n := range vocHarmNames {
		k[10+3*i], k[11+3*i], k[12+3*i] = p.Get(n[0], 0), p.Get(n[1], 0), p.Get(n[2], 0)
	}
	if h.set && k == h.key {
		return
	}
	if !h.set || k[9] != h.key[9] {
		lo, hi := vocRange(k[9], false)
		h.trk = newVocTracker(h.fs, lo, hi, false)
		for i := range h.voc {
			i := i
			h.voc[i] = newVocVoice(h.trk)
			h.voc[i].wetOnly = true
			h.voc[i].want = func(rd vocReading, dt float64) float64 { return h.part(i, rd, dt) }
		}
	}
	h.key, h.set = k, true
	h.src, h.degree = int(k[0]), k[3] < 0.5
	h.custom = scaleMask(int(k[1]), vocScales[int(clamp(k[2], 0, float64(len(vocScales)-1)))])
	h.dry, h.level = float32(DBToGain(k[4])), DBToGain(k[5])
	h.tight, h.loose = k[6], k[7]
	for i := range h.voc {
		h.steps[i] = int(k[10+3*i])
		h.on[i] = h.steps[i] != 0 && k[11+3*i] > -69.5
		g := h.level * DBToGain(k[11+3*i])
		l, r := PanGains(k[12+3*i])
		h.voc[i].gainL, h.voc[i].gainR = float32(g*l), float32(g*r)
		h.voc[i].formant = math.Exp2(k[8] / 12)
	}
}

func (h *Harmoniser) mask() uint16 {
	if h.src == 1 {
		return h.custom
	}
	return h.proj
}

func (h *Harmoniser) SetContext(c *Context) { h.proj = scaleMask(((c.KeyRoot%12)+12)%12, c.Scale) }

// HarmonyNote moves a note by steps of the scale in mask. A chromatic scale
// has no thirds, so it falls back to the major scale on root.
func harmonyNote(n, steps int, mask uint16) int {
	in := func(x int) bool { return mask&(1<<uint(((x%12)+12)%12)) != 0 }
	if mask == 0 {
		return n + steps
	}
	d := 1
	if steps < 0 {
		d, steps = -1, -steps
	}
	for steps > 0 {
		n += d
		if in(n) {
			steps--
		}
	}
	return n
}

func (h *Harmoniser) part(i int, rd vocReading, dt float64) float64 {
	if rd.hz <= 0 {
		h.note[i] = 0
		return 1
	}
	m := 69 + 12*math.Log2(rd.hz/440)
	h.pitch = m
	mask := h.mask()
	lead := math.Round(m)
	if mask != 0 {
		best := math.Inf(1)
		for n := int(math.Round(m)) - 6; n <= int(math.Round(m))+6; n++ {
			if d := math.Abs(float64(n) - m); mask&(1<<uint(((n%12)+12)%12)) != 0 && d < best {
				best, lead = d, float64(n)
			}
		}
	}
	steps := h.steps[i]
	target := lead + float64(steps)
	if h.degree {
		if mask == 0xfff {
			mask = scaleMask(int(h.key[1]), vocScales[1])
		}
		target = float64(harmonyNote(int(lead), steps, mask))
	}
	shift := target - lead + (lead-m)*h.tight
	if h.note[i] == 0 {
		h.glide[i] = shift
	}
	h.note[i] = target
	h.glide[i] += (shift - h.glide[i]) * (1 - math.Exp(-dt/0.018))
	h.wander[i] += (h.rng.Bipolar()*0.5 - h.wander[i]) * (1 - math.Exp(-dt/0.12))
	return math.Exp2((h.glide[i] + h.wander[i]*h.loose) / 12)
}

func (h *Harmoniser) Process(l, r []float32) {
	if h.trk == nil {
		h.SetParams(Params{}, 120)
	}
	t := h.trk
	n0 := t.n
	for i := range l {
		t.push(l[i], r[i])
	}
	p0 := n0 - int64(t.delay)
	for i := range l {
		var x, y float32
		if q := p0 + int64(i); q >= 0 {
			x, y = t.l[q&t.mask]*h.dry, t.r[q&t.mask]*h.dry
		}
		l[i], r[i] = x, y
	}
	for v, vo := range h.voc {
		// each part sits a little behind the lead, as singers do
		late := int64(h.loose * h.fs * 0.004 * float64(v+1))
		late = min(late, int64(h.fs*0.01))
		if h.on[v] {
			vo.advance(float64(p0-late) + float64(len(l)))
		} else {
			vo.o = float64(p0-late) + float64(len(l))
			vo.a, vo.voiced = vo.o, false
		}
		for i := range l {
			x, y := vo.read(p0 - late + int64(i))
			if h.on[v] {
				l[i] += x
				r[i] += y
			}
		}
	}
}

func (h *Harmoniser) Latency() int {
	if h.trk == nil {
		h.SetParams(Params{}, 120)
	}
	return h.trk.delay
}
func (h *Harmoniser) Tail() float64              { return 0.1 }
func (h *Harmoniser) Report() map[string]float64 { return map[string]float64{"pitch": h.pitch} }

func init() {
	RegisterEffect("harmoniser", func(fs float64, seed uint64) Effect { return NewHarmoniser(fs, seed) })
}
