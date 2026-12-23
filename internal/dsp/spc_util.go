package dsp

import "math"

// Shared building blocks for the space, modulation, creative and guitar effects.

// spcTiny keeps recirculating states out of the denormal range.
const spcTiny = 1e-20

// spcBeats are the lengths behind the catalog's sync choices (0 = off).
var spcBeats = []float64{0, 0.125, 1.0 / 6, 0.25, 0.375, 1.0 / 3, 0.5, 0.75, 2.0 / 3, 1, 1.5, 2, 4, 8, 16}

// spcSin is sin(2*pi*p), accurate to about 4e-6.
func spcSin(p float64) float64 {
	p -= math.Floor(p + 0.5)
	if p > 0.25 {
		p = 0.5 - p
	} else if p < -0.25 {
		p = -0.5 - p
	}
	x := p * 2 * math.Pi
	x2 := x * x
	return x * (1 + x2*(-1.0/6+x2*(1.0/120+x2*(-1.0/5040+x2*(1.0/362880)))))
}

func spcCos(p float64) float64 { return spcSin(p + 0.25) }

func spcFrac(x float64) float64 { return x - math.Floor(x) }

// spcTanh is a rational tanh, within 1e-4 everywhere.
func spcTanh(x float64) float64 {
	if x > 4.9 {
		return 1
	}
	if x < -4.9 {
		return -1
	}
	x2 := x * x
	return x * (135135 + x2*(17325+x2*(378+x2))) / (135135 + x2*(62370+x2*(3150+x2*28)))
}

// spcPole is the feedback coefficient of a one-pole low-pass at hz.
func spcPole(hz, fs float64) float64 { return math.Exp(-2 * math.Pi * hz / fs) }

// spcTC is the per-sample smoothing coefficient for a time constant in ms.
func spcTC(ms, fs float64) float64 {
	if ms <= 0 {
		return 1
	}
	return 1 - math.Exp(-1000/(ms*fs))
}

func spcOn(p Params, name string) bool { return p.Get(name, 0) >= 0.5 }

// spcRamp follows a target with a one-pole; the first set snaps.
type spcRamp struct {
	v, t, k float64
	set     bool
}

func (s *spcRamp) to(t, ms, fs float64) {
	s.t = t
	if !s.set {
		s.v, s.set = t, true
		s.k = spcTC(ms, fs)
	}
}

func (s *spcRamp) next() float64 {
	s.v += (s.t - s.v) * s.k
	return s.v
}

// skip advances n samples at once.
func (s *spcRamp) skip(n int) float64 {
	d := s.t - s.v
	if d < 1e-9 && d > -1e-9 {
		s.v = s.t
		return s.v
	}
	s.v = s.t - d*math.Pow(1-s.k, float64(n))
	return s.v
}

// spcLine is a power-of-two ring. Read before writing: at(1) is the newest sample.
type spcLine struct {
	b []float32
	w int
}

func newSpcLine(n int) *spcLine {
	l := spcMakeLine(n)
	return &l
}

func spcMakeLine(n int) spcLine {
	size := 16
	for size < n+4 {
		size *= 2
	}
	return spcLine{b: make([]float32, size)}
}

func (l *spcLine) write(x float32) {
	l.b[l.w&(len(l.b)-1)] = x
	l.w = (l.w + 1) & (len(l.b) - 1)
}

func (l *spcLine) at(n int) float32 { return l.b[(l.w-n)&(len(l.b)-1)] }

// lin reads with linear interpolation, t >= 1.
func (l *spcLine) lin(t float32) float32 {
	i := int(t)
	f := t - float32(i)
	m := len(l.b) - 1
	a, b := l.b[(l.w-i)&m], l.b[(l.w-i-1)&m]
	return a + (b-a)*f
}

// cubic reads with four-point Hermite interpolation, t >= 2.
func (l *spcLine) cubic(t float64) float64 {
	i := int(t)
	f := t - float64(i)
	m := len(l.b) - 1
	ym := float64(l.b[(l.w-i+1)&m])
	y0 := float64(l.b[(l.w-i)&m])
	y1 := float64(l.b[(l.w-i-1)&m])
	y2 := float64(l.b[(l.w-i-2)&m])
	c1 := 0.5 * (y1 - ym)
	c2 := ym - 2.5*y0 + 2*y1 - 0.5*y2
	c3 := 0.5*(y2-ym) + 1.5*(y0-y1)
	return ((c3*f+c2)*f+c1)*f + y0
}

// read copies the run that starts n samples ago; n must cover len(dst).
func (l *spcLine) read(dst []float32, n int) {
	p := (l.w - n) & (len(l.b) - 1)
	k := copy(dst, l.b[p:])
	copy(dst[k:], l.b)
}

// push writes a run of samples.
func (l *spcLine) push(x []float32) {
	k := copy(l.b[l.w:], x)
	copy(l.b, x[k:])
	l.w = (l.w + len(x)) & (len(l.b) - 1)
}

func (l *spcLine) clear() { clear(l.b) }

// allpass runs a Schroeder all-pass of n samples over the line.
func (l *spcLine) allpass(x, g float32, n int) float32 {
	d := l.at(n)
	v := x - g*d
	l.write(v)
	return d + g*v
}

// spcOnePole is a float32 one-pole low-pass state.
type spcOnePole struct{ z float32 }

func (o *spcOnePole) lp(x, c float32) float32 {
	o.z = x + (o.z-x)*c
	return o.z
}

// spcClock stores the musical context for tempo-synced effects.
type spcClock struct {
	tempo, beat  float64
	playing      bool
	root         int
	scale        uint16 // bit per semitone above C
	sideL, sideR []float32
}

func (c *spcClock) SetContext(x *Context) {
	c.tempo, c.beat, c.playing, c.root = x.Tempo, x.Beat, x.Playing, x.KeyRoot
	c.sideL, c.sideR = x.SideL, x.SideR
	m := uint16(0)
	for _, s := range x.Scale {
		m |= 1 << uint(((s%12)+12)%12)
	}
	c.scale = m
}

func (c *spcClock) bpm() float64 {
	if c.tempo <= 0 {
		return 120
	}
	return c.tempo
}

// secs is the length of a sync choice, or free seconds when sync is off.
func (c *spcClock) secs(sync int, free float64) float64 {
	if sync > 0 && sync < len(spcBeats) {
		return spcBeats[sync] * 60 / c.bpm()
	}
	return free
}

// phase locks ph to the song position when synced and playing and returns the
// per-sample increment.
func (c *spcClock) phase(ph *float64, sync int, hz, fs float64) float64 {
	if sync > 0 && sync < len(spcBeats) {
		b := spcBeats[sync]
		if c.playing {
			*ph = spcFrac(c.beat / b)
		}
		return c.bpm() / 60 / b / fs
	}
	return hz / fs
}

// spcLFO shapes, matching catalog.spcShapes.
const (
	spcShapeSine = iota
	spcShapeTri
	spcShapeSawUp
	spcShapeSawDown
	spcShapeSquare
	spcShapeRandom
	spcShapeSmooth
)

func spcWave(shape int, ph float64, cycle int64) float64 {
	switch shape {
	case spcShapeSine:
		return spcSin(ph)
	case spcShapeTri:
		return 1 - 4*math.Abs(spcFrac(ph+0.25)-0.5)
	case spcShapeSawUp:
		return 2*spcFrac(ph) - 1
	case spcShapeSawDown:
		return 1 - 2*spcFrac(ph)
	case spcShapeSquare:
		if spcFrac(ph) < 0.5 {
			return 1
		}
		return -1
	}
	n := cycle + int64(math.Floor(ph))
	a := spcNoiseAt(n)
	if shape == spcShapeRandom {
		return a
	}
	f := spcFrac(ph)
	return a + (spcNoiseAt(n+1)-a)*f*f*(3-2*f)
}

// spcNoiseAt is a repeatable random value in [-1,1) for an integer position.
func spcNoiseAt(n int64) float64 {
	h := Hash(uint64(n), 0x5bd1e995)
	h ^= h >> 29
	return float64(h>>11)/(1<<52) - 1
}

// spcMS turns left/right into mid/side width.
func spcWidth(l, r, w float32) (float32, float32) {
	m, s := (l+r)*0.5, (l-r)*0.5*w
	return m + s, m - s
}
