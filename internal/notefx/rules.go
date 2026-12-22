package notefx

import (
	"math"

	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

// Pitch, level and step rules shared by the offline and live sides. Nothing
// here allocates.

const (
	maxHeld  = 64
	maxChord = 10
)

type held struct {
	id    int
	pitch int
	vel   float64
	cents float64
	down  bool
}

type pick struct {
	id    int
	pitch int
	vel   float64
	cents float64
}

type arp struct {
	mode, octaves, repeat int
	rate, gate            float64
	swing, accent         float64
	latch, grid           bool
	vels, trans           []float64
	seed                  uint64

	order [maxHeld]held // as played
	asc   [maxHeld]held // by pitch
	n     int
	down  int
	pos   int
}

func newArp(f *effect) *arp {
	a := &arp{}
	a.configure(f)
	return a
}

func (a *arp) configure(f *effect) {
	a.mode, a.octaves, a.repeat = f.int("mode"), max(1, f.int("octaves")), max(1, f.int("repeat"))
	a.rate, a.gate, a.swing, a.accent = f.rate("rate"), f.num("gate"), f.num("swing"), f.num("accent")
	a.latch, a.grid = f.on("latch"), f.int("sync") == 1
	a.vels, a.trans = f.e.Data["velocity"], f.e.Data["transpose"]
	a.seed = f.seed
}

// stepAt is the beat of step k from the start; odd steps swing late.
func (a *arp) stepAt(k int) float64 {
	b := float64(k) * a.rate
	if k&1 == 1 {
		b += a.rate * a.swing
	}
	return b
}

func (a *arp) restart()    { a.pos = 0 }
func (a *arp) empty() bool { return a.n == 0 }
func (a *arp) clear()      { a.n, a.down, a.pos = 0, 0, 0 }

// press adds a held note. It reports true when a latched chord was replaced.
func (a *arp) press(id, pitch int, vel, cents float64) (fresh bool) {
	if a.latch && a.down == 0 && a.n > 0 {
		a.n = 0
		fresh = true
	}
	if a.n == maxHeld {
		return
	}
	h := held{id, pitch, vel, cents, true}
	a.order[a.n] = h
	i := a.n
	for i > 0 && a.asc[i-1].pitch > pitch {
		a.asc[i] = a.asc[i-1]
		i--
	}
	a.asc[i] = h
	a.n++
	a.down++
	return
}

func (a *arp) release(id int) {
	drop := func(xs *[maxHeld]held) bool {
		for i := 0; i < a.n; i++ {
			if xs[i].id != id || !xs[i].down {
				continue
			}
			if a.latch {
				xs[i].down = false
			} else {
				copy(xs[i:a.n-1], xs[i+1:a.n])
			}
			return true
		}
		return false
	}
	if drop(&a.order) {
		drop(&a.asc)
		a.down--
		if !a.latch {
			a.n--
		}
	}
}

// step fills out with the notes of step k, which falls on the given song beat.
func (a *arp) step(k int, beat float64, out *[maxHeld]pick) int {
	total := a.n * a.octaves
	if total == 0 {
		return 0
	}
	vel := 1.0
	if len(a.vels) > 0 {
		vel = a.vels[k%len(a.vels)]
	}
	if a.accent > 0 && math.Abs(beat-math.Round(beat)) > 0.01 {
		vel *= 1 - 0.7*a.accent
	}
	shift := 0
	if len(a.trans) > 0 {
		shift = int(math.Round(a.trans[k%len(a.trans)]))
	}
	pos := a.pos / a.repeat
	a.pos++
	if vel <= 0 {
		return 0
	}
	get := func(xs *[maxHeld]held, i int) pick {
		h := xs[i%a.n]
		return pick{h.id, h.pitch + 12*(i/a.n) + shift, math.Min(1, h.vel*vel), h.cents}
	}
	if a.mode == 6 { // chord
		o := pos % a.octaves
		for i := 0; i < a.n; i++ {
			out[i] = get(&a.asc, o*a.n+i)
		}
		return a.n
	}
	i := pos % total
	src := &a.asc
	switch a.mode {
	case 1:
		i = total - 1 - i
	case 2, 3:
		if total > 1 {
			i = pos % (2*total - 2)
			if i >= total {
				i = 2*total - 2 - i
			}
			if a.mode == 3 {
				i = total - 1 - i
			}
		}
	case 4:
		src = &a.order
	case 5:
		i = int(dsp.Hash(a.seed, uint64(pos)) % uint64(total))
	case 7, 8: // outside in, inside out
		if a.mode == 8 {
			i = total - 1 - i
		}
		if i%2 == 0 {
			i /= 2
		} else {
			i = total - 1 - i/2
		}
	}
	out[0] = get(src, i)
	return 1
}

func mod(a, n int) int { return ((a % n) + n) % n }

func inSet(set []int, pc int) bool {
	for _, s := range set {
		if mod(s, 12) == pc {
			return true
		}
	}
	return false
}

// ScaleStep moves a pitch by scale steps. Pitches outside the scale snap first.
func ScaleStep(pitch, root int, scale string, steps int) int {
	set := model.Scales[scale]
	if len(set) == 0 {
		return pitch + steps
	}
	pitch = model.SnapToScale(pitch, root, scale)
	rel := pitch - root
	oct, pc := int(math.Floor(float64(rel)/12)), mod(rel, 12)
	deg := 0
	for i, s := range set {
		if s == pc {
			deg = i
		}
	}
	deg += steps
	oct += int(math.Floor(float64(deg) / float64(len(set))))
	return root + oct*12 + set[mod(deg, len(set))]
}

// Voice arranges chord intervals: inversion first, then the voicing. It works
// in place and returns the note count.
func Voice(iv *[maxChord]int, n, inversion, voicing int) int {
	sortInts(iv, n)
	for i := 0; i < inversion && n > 0; i++ {
		iv[0] += 12
		sortInts(iv, n)
	}
	switch catalog.Voicings[min(max(0, voicing), len(catalog.Voicings)-1)] {
	case "open":
		for i := 1; i < n; i += 2 {
			iv[i] += 12
		}
	case "drop 2":
		if n > 2 {
			iv[n-2] -= 12
		}
	case "drop 3":
		if n > 3 {
			iv[n-3] -= 12
		}
	case "shell":
		k := 0
		for i := 0; i < n; i++ {
			if mod(iv[i], 12) != 7 || n < 4 {
				iv[k] = iv[i]
				k++
			}
		}
		n = k
	case "wide":
		for i := 1; i < n; i += 2 {
			iv[i] += 12
		}
		if n > 0 {
			iv[0] -= 12
		}
	}
	sortInts(iv, n)
	return n
}

func sortInts(xs *[maxChord]int, n int) {
	for i := 1; i < n; i++ {
		for j := i; j > 0 && xs[j-1] > xs[j]; j-- {
			xs[j-1], xs[j] = xs[j], xs[j-1]
		}
	}
}

// ChordIntervals fills iv with a chord's semitones above the root. Type 0 and 1
// build a triad or seventh from the project scale at the given pitch.
func chordIntervals(typ int, p *model.Project, pitch int, iv *[maxChord]int) int {
	if typ < 2 {
		scale := p.Scale
		if len(model.Scales[scale]) == 12 || len(model.Scales[scale]) == 0 {
			scale = "major"
		}
		base := model.SnapToScale(pitch, p.KeyRoot, scale)
		n := 3 + typ
		for i := 0; i < n; i++ {
			iv[i] = ScaleStep(base, p.KeyRoot, scale, 2*i) - base
		}
		return n
	}
	return copy(iv[:], model.ChordTypes[catalog.ChordNames[min(typ-2, len(catalog.ChordNames)-1)]])
}

// ChordPitches returns the notes of a named chord on a root pitch.
func ChordPitches(root int, typ string, inversion, voicing int) []int {
	var iv [maxChord]int
	n := Voice(&iv, copy(iv[:], model.ChordTypes[typ]), inversion, voicing)
	out := make([]int, n)
	for i := range out {
		out[i] = root + iv[i]
	}
	return out
}

func chordFor(f *effect, p *model.Project, pitch int, out *[maxChord]int) int {
	n := chordIntervals(f.int("type"), p, pitch, out)
	n = Voice(out, n, f.int("inversion"), f.int("voicing"))
	if f.on("bass") && n < maxChord {
		out[n] = -12
		n++
		sortInts(out, n)
	}
	k := 0
	for i := 0; i < n; i++ {
		if x := pitch + out[i]; x >= 0 && x <= 127 {
			out[k] = x
			k++
		}
	}
	return k
}

func scalePitch(f *effect, p *model.Project, pitch int) (int, bool) {
	root, scale := p.KeyRoot, p.Scale
	if f.int("source") == 1 {
		root, scale = f.int("root"), catalog.ScaleNames[f.int("scale")]
	}
	set := model.Scales[scale]
	ok := inSet(set, mod(pitch-root, 12))
	if ok || len(set) == 0 {
		return pitch, true
	}
	switch f.int("snap") {
	case 1, 2:
		d := 3 - 2*f.int("snap")
		for i := 0; i < 12 && !inSet(set, mod(pitch-root, 12)); i++ {
			pitch += d
		}
		return pitch, true
	case 3:
		return pitch, false
	}
	return model.SnapToScale(pitch, root, scale), true
}

func transposed(f *effect, p *model.Project, pitch int) int {
	if s := f.int("steps"); s != 0 {
		pitch = ScaleStep(pitch, p.KeyRoot, p.Scale, s)
	}
	return pitch + f.int("semitones") + 12*f.int("octaves")
}

func echoed(f *effect, p *model.Project, pitch int, vel float64, r int) (int, float64) {
	pitch += r * f.int("pitch")
	if f.on("snap") {
		pitch = model.SnapToScale(pitch, p.KeyRoot, p.Scale)
	}
	return pitch, vel * math.Pow(f.num("decay"), float64(r))
}

func shapeVelocity(f *effect, v float64, r *dsp.Rand) float64 {
	if f.on("fixed") {
		v = f.num("target")
	} else {
		v = math.Pow(v, math.Pow(3, -f.num("curve")))
		v += (f.num("target") - v) * f.num("compress")
	}
	v += r.Bipolar() * f.num("random") * 0.5
	lo, hi := f.num("min"), f.num("max")
	return math.Max(0.01, math.Max(math.Min(lo, hi), math.Min(math.Max(lo, hi), v)))
}

func randomPitch(f *effect, p *model.Project, pitch int, r *dsp.Rand) int {
	a, b, up := r.Bipolar(), r.Float(), r.Float()
	if n := f.num("pitch"); n > 0 {
		pitch += int(math.Round(a * n))
		if f.on("snap") {
			pitch = model.SnapToScale(pitch, p.KeyRoot, p.Scale)
		}
	}
	if b < f.num("octave") {
		if up < 0.5 {
			return pitch - 12
		}
		return pitch + 12
	}
	return pitch
}

type feel struct{ ms, vel, length float64 }

func human(f *effect, r *dsp.Rand, walk *float64) feel {
	d := f.num("drift")
	x := r.Bipolar()
	*walk = 0.85**walk + 0.5*x
	return feel{ms: f.num("timing") * math.Max(-1, math.Min(1, d**walk+(1-d)*x)),
		vel: r.Bipolar() * f.num("velocity"), length: r.Bipolar() * f.num("length")}
}

func strumLevel(f *effect, v float64, k, n int) float64 {
	if n < 2 {
		return v
	}
	x := float64(k)/float64(n-1) - 0.5
	return math.Max(0.02, math.Min(1, v*(1+f.num("tilt")*x)))
}

func noteLength(f *effect, l float64) float64 {
	switch f.int("mode") {
	case 0:
		return f.rate("rate")
	case 1:
		l *= f.num("factor")
	}
	return math.Max(f.num("min"), math.Min(math.Max(f.num("min"), f.num("max")), l))
}

// follow fits a pitch to the chord at a beat.
func follow(f *effect, p *model.Project, pitch int, beat float64) (int, bool) {
	ch := p.ChordAt(beat)
	if ch == nil {
		return pitch, f.int("outside") == 0
	}
	switch f.int("mode") {
	case 1:
		d := mod(ch.Root-p.KeyRoot+5, 12) - 5
		return model.SnapToScale(pitch+d, p.KeyRoot, p.Scale), true
	case 2:
		pc := ch.Root
		if ch.Bass != nil && f.on("inversion") {
			pc = *ch.Bass
		}
		return nearest(pitch, pc, bassOnly[:]), true
	}
	return nearest(pitch, ch.Root, model.ChordTypes[ch.Type]), true
}

var bassOnly = [1]int{0}

func nearest(pitch, root int, set []int) int {
	for d := 0; d <= 6; d++ {
		if inSet(set, mod(pitch-d-root, 12)) {
			return pitch - d
		}
		if inSet(set, mod(pitch+d-root, 12)) {
			return pitch + d
		}
	}
	return pitch
}

func rampLevel(ramp, v float64, k, n int) float64 {
	x := float64(k) / float64(max(1, n-1))
	if ramp >= 0 {
		return v * (1 - ramp*(1-x))
	}
	return v * (1 + ramp*x)
}

// EuclidHit reports whether step i of an evenly spread pattern sounds.
func EuclidHit(i, hits, steps, rotate int) bool {
	i = mod(i-rotate, steps)
	return hits >= steps || (i*hits)%steps < hits
}

func euclidLevel(f *effect, k int) float64 {
	if EuclidHit(k, f.int("hits"), f.int("steps"), f.int("rotate")) {
		return 1
	}
	return f.num("ghost")
}
