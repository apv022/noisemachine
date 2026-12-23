package dsp

import (
	"math"

	"github.com/apv022/noisemachine/internal/analysis"
)

// Pitch-synchronous overlap-add for live use. A vocTracker follows one mono
// voice in a stereo signal and marks its glottal periods; any number of
// vocVoices then lay those periods out again at new spacings. The voice's
// resonances stay put because each period keeps its shape. Everything without
// a pitch passes through as an exact, delayed copy.

const (
	vocTaps   = 16
	vocPhases = 512
)

var vocSinc = func() (t [vocPhases + 1][vocTaps]float32) {
	for p := range t {
		f := float64(p) / vocPhases
		var sum float64
		var row [vocTaps]float64
		for k := range row {
			x := float64(k-vocTaps/2+1) - f
			s := 1.0
			if math.Abs(x) > 1e-12 {
				s = math.Sin(math.Pi*x) / (math.Pi * x)
			}
			w := x / (vocTaps / 2)
			if math.Abs(w) < 1 {
				s *= 0.42 + 0.5*math.Cos(math.Pi*w) + 0.08*math.Cos(2*math.Pi*w)
			} else {
				s = 0
			}
			row[k] = s
			sum += s
		}
		for k := range row {
			t[p][k] = float32(row[k] / sum)
		}
	}
	return
}()

type vocReading struct {
	hz, clarity, db float64
}

const vocReadings = 64

type vocTracker struct {
	fs, minHz, maxHz float64
	fast             bool
	det              *analysis.Detector
	mask             int64
	l, r, m          []float32 // input history
	n                int64     // samples received
	tMax             float64   // longest period in samples
	delay            int
	hop              int64 // input samples per detector reading
	rd               [vocReadings]vocReading
	rn               int64 // readings so far; reading k is centred at (k+1)*hop-det.Centre
}

func newVocTracker(fs, minHz, maxHz float64, fast bool) *vocTracker {
	t := &vocTracker{fs: fs, minHz: minHz, maxHz: maxHz, fast: fast, det: analysis.NewDetector(fs, minHz, maxHz)}
	t.tMax = math.Ceil(fs / minHz)
	look := 2.65
	if fast {
		look = 2.15
	}
	t.delay = int(math.Ceil(look*t.tMax)) + vocTaps + int(0.004*fs) + 64
	size := 1
	for size < t.delay+int(4*t.tMax)+4096 {
		size <<= 1
	}
	t.mask = int64(size - 1)
	t.l, t.r, t.m = make([]float32, size), make([]float32, size), make([]float32, size)
	t.hop = int64(t.det.HopSamples())
	return t
}

func (t *vocTracker) push(l, r float32) {
	i := t.n & t.mask
	m := (l + r) * 0.5
	t.l[i], t.r[i], t.m[i] = l, r, m
	t.n++
	if t.det.Push(float64(m)) {
		t.rd[t.rn%vocReadings] = vocReading{t.det.Hz, t.det.Clarity, t.det.DB}
		t.rn++
	}
}

// at returns the reading nearest to an absolute position.
func (t *vocTracker) at(pos float64) vocReading {
	k := int64(math.Round((pos+float64(t.det.Centre))/float64(t.hop))) - 1
	if k >= t.rn {
		k = t.rn - 1
	}
	if k < 0 || k < t.rn-vocReadings {
		return vocReading{}
	}
	return t.rd[k%vocReadings]
}

func (t *vocTracker) mono(i int64) float64 { return float64(t.m[i&t.mask]) }

// refine moves a predicted period mark so that the waveform around it best
// matches the waveform around the last one.
func (t *vocTracker) refine(prev, guess, period float64) float64 {
	h := int64(period * 0.5)
	step := max(1, h/48)
	pi, gi := int64(math.Round(prev)), int64(math.Round(guess))
	span := max(2, int64(period*0.08))
	if last := t.n - 1 - h - 1; gi+span > last {
		span = last - gi
	}
	if span < 1 || pi-h <= t.n-int64(len(t.m)) || pi-h < 0 {
		return guess
	}
	score := func(d int64) float64 {
		var xy, yy float64
		for k := -h; k <= h; k += step {
			a, b := t.mono(pi+k), t.mono(gi+d+k)
			xy += a * b
			yy += b * b
		}
		if yy <= 0 {
			return 0
		}
		return xy / math.Sqrt(yy)
	}
	best, bd := math.Inf(-1), int64(0)
	c := max(1, span/6)
	for d := -span; d <= span; d += c {
		if s := score(d) * (1 - 0.02*math.Abs(float64(d))/float64(span)); s > best {
			best, bd = s, d
		}
	}
	for c > 1 {
		c = max(1, c/2)
		for _, d := range [2]int64{bd - c, bd + c} {
			if d < -span || d > span {
				continue
			}
			if s := score(d); s > best {
				best, bd = s, d
			}
		}
	}
	a, b, e := score(bd-1), score(bd), score(bd+1)
	x := 0.0
	if den := a - 2*b + e; den < 0 {
		x = clamp(0.5*(a-e)/den, -0.5, 0.5)
	}
	return float64(gi+bd) + x + (prev - float64(pi))
}

// peak finds the strongest point near a position, where a period starts.
func (t *vocTracker) peak(pos, period float64) float64 {
	c, h := int64(math.Round(pos)), int64(period*0.5)
	best, at := -1.0, c
	for i := max(0, c-h/2); i <= c+h && i < t.n; i++ {
		if v := math.Abs(t.mono(i)); v > best {
			best, at = v, i
		}
	}
	return float64(at)
}

// vocVoice lays the tracked periods out again.
type vocVoice struct {
	t       *vocTracker
	outL    []float32
	outR    []float32
	o       float64 // last epoch written, absolute input time
	a       float64 // source mark it reads from
	per     float64 // period at that mark
	voiced  bool
	started bool
	wetOnly bool    // skip unpitched material
	formant float64 // read rate
	gainL   float32
	gainR   float32

	// want is called once per period with the reading and the time since the
	// last call; it returns the pitch ratio.
	want func(rd vocReading, dt float64) float64
}

func newVocVoice(t *vocTracker) *vocVoice {
	n := len(t.l)
	return &vocVoice{t: t, outL: make([]float32, n), outR: make([]float32, n), formant: 1, gainL: 1, gainR: 1}
}

// half adds one side of a grain: samples lo..hi-1 (absolute output time),
// read from src = i + shift at unity, or around the mark at the formant rate.
func (v *vocVoice) half(o, a, width float64, rising bool, g, rate float64) {
	t := v.t
	from, to := o, o+width
	if rising {
		from, to = o-width, o
	}
	i0, i1 := int64(math.Ceil(from)), int64(math.Ceil(to))
	if i0 < 0 {
		i0 = 0
	}
	if i1 <= i0 || width <= 0 {
		return
	}
	lo := t.n - int64(len(t.l)) + vocTaps
	// window by recursion on the cosine
	dw := math.Pi / width
	ph := math.Pi * (float64(i0) - o) / width
	c, s := math.Cos(ph), math.Sin(ph)
	cd, sd := math.Cos(dw), math.Sin(dw)
	gl, gr := float32(g)*v.gainL, float32(g)*v.gainR
	shift := a - o
	whole := shift == math.Trunc(shift)
	unity := rate == 1
	var row *[vocTaps]float32
	base := int64(math.Floor(shift))
	if unity && !whole {
		row = &vocSinc[int((shift-float64(base))*vocPhases+0.5)]
	}
	for i := i0; i < i1; i++ {
		w := float32(0.5 + 0.5*c)
		c, s = c*cd-s*sd, s*cd+c*sd
		var xl, xr float32
		k := i + base
		rr := row
		if !unity {
			p := a + (float64(i)-o)*rate
			k = int64(math.Floor(p))
			rr = &vocSinc[int((p-float64(k))*vocPhases+0.5)]
		} else if whole {
			if k >= lo-vocTaps && k < t.n && k >= 0 {
				xl, xr = t.l[k&t.mask], t.r[k&t.mask]
			}
			j := i & t.mask
			v.outL[j] += w * xl * gl
			v.outR[j] += w * xr * gr
			continue
		}
		if k >= lo && k+vocTaps/2 < t.n {
			q := k - vocTaps/2 + 1
			for z := range rr {
				b := rr[z]
				xl += b * t.l[(q+int64(z))&t.mask]
				xr += b * t.r[(q+int64(z))&t.mask]
			}
		}
		j := i & t.mask
		v.outL[j] += w * xl * gl
		v.outR[j] += w * xr * gr
	}
}

// advance schedules grains until everything before pos is final.
func (v *vocVoice) advance(pos float64) {
	t := v.t
	if !v.started {
		v.started = true
		v.o, v.a, v.per = -64, -64, 64
	}
	for guard := 0; guard < 512; guard++ {
		// the next grain reaches back at most one period from its epoch
		if ahead := math.Min(t.tMax, 1.2*v.per); v.voiced && v.o >= pos+ahead || !v.voiced && v.o >= pos+1 {
			return
		}
		rd := t.at(v.o)
		hop := math.Min(256, t.tMax*0.5)
		o0, a0, fr0, was := v.o, v.a, 1.0, v.voiced
		if was {
			fr0 = v.formant
		}
		if rd.hz <= 0 {
			// unpitched: exact copy
			v.want(rd, hop/t.fs)
			o1 := o0 + hop
			if was {
				// leave on a mark so the last period joins the copy in phase
				for o1 = a0 + v.per; o1 < o0+0.6*v.per; {
					o1 += v.per
				}
			} else {
				o1 = math.Ceil(o1)
			}
			o1 = math.Max(o1, o0+16)
			v.o, v.a, v.voiced = o1, o1, false
			v.join(o0, a0, fr0, was, o1, o1, 1, false, o1-o0)
			continue
		}
		per := t.fs / rd.hz
		if !was {
			// enter on the strongest point ahead
			v.want(rd, per/t.fs)
			o1 := t.peak(o0+per, per)
			if o1 < o0+0.4*per {
				o1 += per
			}
			v.o, v.a, v.per, v.voiced = o1, o1, per, true
			v.join(o0, a0, 1, false, o1, o1, v.formant, true, o1-o0)
			continue
		}
		ratio := v.want(rd, per/t.fs)
		same := math.Abs(ratio-1) < 3e-5 && v.formant == 1
		var o1, a1 float64
		if same {
			a1 = t.refine(a0, a0+per, per)
			o1 = o0 + (a1 - a0)
			if d := a1 - o1; d != 0 {
				// drift back to the untouched signal, at most 2% per period
				o1 += clamp(d, -0.02*per, 0.02*per)
			}
		} else {
			o1 = o0 + per/ratio
			a1 = a0
			lim := 0.5
			if t.fast {
				lim = 0.98
			}
			for g := 0; g < 8 && a1+lim*per < o1; g++ {
				a1 = t.refine(a1, a1+per, per)
			}
		}
		v.o, v.a, v.per = o1, a1, per
		v.join(o0, a0, fr0, true, o1, a1, v.formant, true, per)
	}
}

// join writes the falling side of the grain at o0 and the rising side of the
// one at o1. Close to the original spacing the two sides always sum to one.
func (v *vocVoice) join(o0, a0, r0 float64, v0 bool, o1, a1, r1 float64, v1 bool, per float64) {
	gap := o1 - o0
	w, g := gap, 1.0
	if v0 && v1 {
		q := per / gap // over 1 = higher pitch
		if q > 1.12 {
			x := math.Min(1, (q-1.12)/0.2)
			w = gap + (math.Min(per, v.t.tMax)-gap)*x
			g = gap / w
		} else if q < 0.89 {
			x := math.Min(1, (0.89-q)/0.15)
			w = gap + (per-gap)*x
		}
	}
	w0, w1 := w, w
	if r0 > 1 && v0 {
		w0 = math.Min(w, per*1.15/r0)
	}
	if r1 > 1 && v1 {
		w1 = math.Min(w, per*1.15/r1)
	}
	if v0 || !v.wetOnly {
		v.half(o0, a0, w0, false, g, r0)
	}
	if v1 || !v.wetOnly {
		v.half(o1, a1, w1, true, g, r1)
	}
}

// read takes one finished output sample and clears its slot.
func (v *vocVoice) read(pos int64) (float32, float32) {
	if pos < 0 {
		return 0, 0
	}
	j := pos & v.t.mask
	l, r := v.outL[j], v.outR[j]
	v.outL[j], v.outR[j] = 0, 0
	return l, r
}
