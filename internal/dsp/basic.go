// Package dsp contains the oscillators, envelopes, filters, instruments and
// effects used by the offline renderer. Everything is deterministic: random
// sources are seeded so a project renders identically every time.
package dsp

import "math"

// Params is a parameter set read by name.
type Params map[string]float64

// Get returns a parameter or a default.
func (p Params) Get(name string, def float64) float64 {
	if v, ok := p[name]; ok {
		return v
	}
	return def
}

// Rand is a small deterministic xorshift generator.
type Rand struct{ s uint64 }

// NewRand seeds a generator (seed 0 is remapped).
func NewRand(seed uint64) *Rand {
	if seed == 0 {
		seed = 0x9E3779B97F4A7C15
	}
	r := &Rand{s: seed}
	r.Next()
	r.Next()
	return r
}

// Next returns the next 64-bit value.
func (r *Rand) Next() uint64 {
	r.s ^= r.s << 13
	r.s ^= r.s >> 7
	r.s ^= r.s << 17
	return r.s
}

// Float returns a value in [0,1).
func (r *Rand) Float() float64 { return float64(r.Next()>>11) / (1 << 53) }

// Bipolar returns a value in [-1,1).
func (r *Rand) Bipolar() float64 { return r.Float()*2 - 1 }

// Hash mixes integers into a seed.
func Hash(xs ...uint64) uint64 {
	h := uint64(1469598103934665603)
	for _, x := range xs {
		h ^= x + 0x9E3779B97F4A7C15 + (h << 6) + (h >> 2)
		h *= 1099511628211
	}
	return h
}

// DBToGain converts decibels to linear gain.
func DBToGain(db float64) float64 {
	if db <= -70 {
		return 0
	}
	return math.Pow(10, db/20)
}

// MidiHz converts a (fractional) MIDI note to Hz.
func MidiHz(n float64) float64 { return 440 * math.Pow(2, (n-69)/12) }

func polyBLEP(t, dt float64) float64 {
	if t < dt {
		t /= dt
		return t + t - t*t - 1
	}
	if t > 1-dt {
		t = (t - 1) / dt
		return t*t + t + t + 1
	}
	return 0
}

// Osc is a band-limited (polyBLEP) oscillator.
type Osc struct {
	Phase  float64
	tri    float64
	modPh  float64
	rng    *Rand
	lastNz float64
}

// Wave indexes, matching catalog.Waves.
const (
	WaveSine = iota
	WaveTriangle
	WaveSaw
	WaveSquare
	WavePulse
	WaveNoise
	WaveFM
)

// Tick advances the oscillator one sample. dt = freq/fs.
// fmIndex/fmRatio are only used by the FM wave.
func (o *Osc) Tick(wave int, dt, pw, fmRatio, fmIndex float64) float64 {
	if dt > 0.49 {
		dt = 0.49
	}
	t := o.Phase
	var y float64
	switch wave {
	case WaveSine:
		y = math.Sin(2 * math.Pi * t)
	case WaveTriangle:
		// integrate a band-limited square (leaky) for a clean triangle
		sq := 1.0
		if t >= 0.5 {
			sq = -1
		}
		sq += polyBLEP(t, dt)
		sq -= polyBLEP(math.Mod(t+0.5, 1), dt)
		o.tri = dt*4*sq + (1-dt*0.05)*o.tri
		y = o.tri
	case WaveSaw:
		y = 2*t - 1 - polyBLEP(t, dt)
	case WaveSquare, WavePulse:
		if wave == WaveSquare {
			pw = 0.5
		}
		if t < pw {
			y = 1
		} else {
			y = -1
		}
		y += polyBLEP(t, dt)
		y -= polyBLEP(math.Mod(t+1-pw, 1), dt)
	case WaveNoise:
		if o.rng == nil {
			o.rng = NewRand(uint64(o.Phase*1e9) + 77)
		}
		y = o.rng.Bipolar()
	case WaveFM:
		o.modPh += dt * fmRatio
		if o.modPh >= 1 {
			o.modPh -= math.Floor(o.modPh)
		}
		y = math.Sin(2*math.Pi*t + fmIndex*math.Sin(2*math.Pi*o.modPh))
	}
	o.Phase += dt
	if o.Phase >= 1 {
		o.Phase -= math.Floor(o.Phase)
	}
	return y
}

// LFO is a low-frequency modulator. Output in [-1,1].
type LFO struct {
	Phase  float64
	rng    *Rand
	cur    float64
	prev   float64
	target float64
}

// Tick advances by dt (= rate/controlRate) and returns the value.
func (l *LFO) Tick(shape int, dt float64) float64 {
	if l.rng == nil {
		l.rng = NewRand(uint64(l.Phase*1e6) + 991)
		l.target = l.rng.Bipolar()
		l.prev = l.rng.Bipolar()
	}
	t := l.Phase
	var y float64
	switch shape {
	case 0:
		y = math.Sin(2 * math.Pi * t)
	case 1:
		y = 1 - 4*math.Abs(t-0.5)
	case 2:
		y = 2*t - 1
	case 3:
		if t < 0.5 {
			y = 1
		} else {
			y = -1
		}
	case 4:
		y = l.cur
	case 5:
		s := t * t * (3 - 2*t)
		y = l.prev + (l.target-l.prev)*s
	}
	l.Phase += dt
	if l.Phase >= 1 {
		l.Phase -= math.Floor(l.Phase)
		l.cur = l.rng.Bipolar()
		l.prev = l.target
		l.target = l.rng.Bipolar()
	}
	return y
}

// ADSR envelope with linear attack and exponential decay/release.
type ADSR struct {
	stage   int // 0 idle, 1 attack, 2 decay, 3 sustain, 4 release
	Value   float64
	relCoef float64
}

// Gate starts the attack (retriggers from the current value).
func (e *ADSR) Gate() { e.stage = 1 }

// Release starts the release stage.
func (e *ADSR) Release() {
	if e.stage != 0 {
		e.stage = 4
	}
}

// Idle reports whether the envelope has finished.
func (e *ADSR) Idle() bool { return e.stage == 0 }

// Releasing reports whether the envelope is in release.
func (e *ADSR) Releasing() bool { return e.stage == 4 }

// Tick advances one sample.
func (e *ADSR) Tick(a, d, s, r, fs float64) float64 {
	switch e.stage {
	case 1:
		e.Value += 1 / (math.Max(a, 0.0005) * fs)
		if e.Value >= 1 {
			e.Value = 1
			e.stage = 2
		}
	case 2:
		c := math.Exp(-4.6 / (math.Max(d, 0.0005) * fs))
		e.Value = s + (e.Value-s)*c
		if math.Abs(e.Value-s) < 1e-4 {
			e.Value = s
			e.stage = 3
		}
	case 3:
		e.Value = s
	case 4:
		c := math.Exp(-6.9 / (math.Max(r, 0.0005) * fs))
		e.Value *= c
		if e.Value < 1e-4 {
			e.Value = 0
			e.stage = 0
		}
	}
	return e.Value
}

// SVF is a topology-preserving state-variable filter (Simper).
type SVF struct{ ic1, ic2 float64 }

// SVFCoef holds precomputed coefficients.
type SVFCoef struct{ a1, a2, a3, k float64 }

// NewSVFCoef computes coefficients for cutoff (Hz) and resonance 0..1.
func NewSVFCoef(cutoff, res, fs float64) SVFCoef {
	if cutoff < 10 {
		cutoff = 10
	}
	if cutoff > fs*0.49 {
		cutoff = fs * 0.49
	}
	g := math.Tan(math.Pi * cutoff / fs)
	k := 2 - 1.96*clamp(res, 0, 1)
	a1 := 1 / (1 + g*(g+k))
	return SVFCoef{a1: a1, a2: g * a1, a3: g * g * a1, k: k}
}

// Process filters one sample. mode: 1 low, 2 high, 3 band, 4 notch, 0 bypass.
func (f *SVF) Process(x float64, c SVFCoef, mode int) float64 {
	if mode == 0 {
		return x
	}
	v3 := x - f.ic2
	v1 := c.a1*f.ic1 + c.a2*v3
	v2 := f.ic2 + c.a2*f.ic1 + c.a3*v3
	f.ic1 = 2*v1 - f.ic1
	f.ic2 = 2*v2 - f.ic2
	switch mode {
	case 1:
		return v2
	case 2:
		return x - c.k*v1 - v2
	case 3:
		return v1
	case 4:
		return x - c.k*v1
	}
	return x
}

// Biquad is a direct-form-II-transposed biquad.
type Biquad struct {
	b0, b1, b2, a1, a2 float64
	z1, z2             float64
}

// Process one sample.
func (q *Biquad) Process(x float64) float64 {
	y := q.b0*x + q.z1
	q.z1 = q.b1*x - q.a1*y + q.z2
	q.z2 = q.b2*x - q.a2*y
	return y
}

// SetRBJ configures an RBJ cookbook filter: kind lp, hp, peak, lowshelf, highshelf.
func (q *Biquad) SetRBJ(kind string, f, Q, gainDB, fs float64) {
	if f > fs*0.49 {
		f = fs * 0.49
	}
	if f < 5 {
		f = 5
	}
	A := math.Pow(10, gainDB/40)
	w := 2 * math.Pi * f / fs
	cs, sn := math.Cos(w), math.Sin(w)
	alpha := sn / (2 * Q)
	var b0, b1, b2, a0, a1, a2 float64
	switch kind {
	case "lp":
		b0, b1, b2 = (1-cs)/2, 1-cs, (1-cs)/2
		a0, a1, a2 = 1+alpha, -2*cs, 1-alpha
	case "hp":
		b0, b1, b2 = (1+cs)/2, -(1 + cs), (1+cs)/2
		a0, a1, a2 = 1+alpha, -2*cs, 1-alpha
	case "peak":
		b0, b1, b2 = 1+alpha*A, -2*cs, 1-alpha*A
		a0, a1, a2 = 1+alpha/A, -2*cs, 1-alpha/A
	case "lowshelf":
		sq := 2 * math.Sqrt(A) * alpha
		b0 = A * ((A + 1) - (A-1)*cs + sq)
		b1 = 2 * A * ((A - 1) - (A+1)*cs)
		b2 = A * ((A + 1) - (A-1)*cs - sq)
		a0 = (A + 1) + (A-1)*cs + sq
		a1 = -2 * ((A - 1) + (A+1)*cs)
		a2 = (A + 1) + (A-1)*cs - sq
	case "highshelf":
		sq := 2 * math.Sqrt(A) * alpha
		b0 = A * ((A + 1) + (A-1)*cs + sq)
		b1 = -2 * A * ((A - 1) + (A+1)*cs)
		b2 = A * ((A + 1) + (A-1)*cs - sq)
		a0 = (A + 1) - (A-1)*cs + sq
		a1 = 2 * ((A - 1) - (A+1)*cs)
		a2 = (A + 1) - (A-1)*cs - sq
	default:
		b0, a0 = 1, 1
	}
	q.b0, q.b1, q.b2, q.a1, q.a2 = b0/a0, b1/a0, b2/a0, a1/a0, a2/a0
}

func clamp(x, lo, hi float64) float64 {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}

// SoftClip is a smooth saturator with unity small-signal gain.
func SoftClip(x float64) float64 {
	if x > 3 {
		return 1
	}
	if x < -3 {
		return -1
	}
	x2 := x * x
	return x * (27 + x2) / (27 + 9*x2)
}

// PanGains returns constant-power gains for pan in [-1,1].
func PanGains(pan float64) (float64, float64) {
	// Balance law: unity at centre, the far side fades out on a cosine curve
	// and the near side is never boosted, so panning cannot clip.
	pan = clamp(pan, -1, 1)
	l, r := 1.0, 1.0
	if pan > 0 {
		l = math.Cos(pan * math.Pi / 2)
	} else if pan < 0 {
		r = math.Cos(-pan * math.Pi / 2)
	}
	if l < 1e-12 {
		l = 0
	}
	if r < 1e-12 {
		r = 0
	}
	return l, r
}

// DelayLine is a fractional delay buffer.
type DelayLine struct {
	buf []float64
	pos int
}

// NewDelayLine allocates a delay of up to n samples.
func NewDelayLine(n int) *DelayLine { return &DelayLine{buf: make([]float64, n+4)} }

// Write pushes a sample.
func (d *DelayLine) Write(x float64) {
	d.buf[d.pos] = x
	d.pos++
	if d.pos >= len(d.buf) {
		d.pos = 0
	}
}

// Read returns the sample delayed by t samples (linear interpolation, t>=1).
func (d *DelayLine) Read(t float64) float64 {
	n := len(d.buf)
	if t < 1 {
		t = 1
	}
	if t > float64(n-3) {
		t = float64(n - 3)
	}
	i := int(t)
	f := t - float64(i)
	a := d.pos - i
	for a < 0 {
		a += n
	}
	b := a - 1
	if b < 0 {
		b += n
	}
	return d.buf[a]*(1-f) + d.buf[b]*f
}
