package dsp

import (
	"math"
	"sync"
)

// Wavetables are stored as band-limited copies, two per octave, so an
// oscillator can always pick one whose harmonics stay below Nyquist.
const (
	wtHarm   = 512
	wtMips   = 19
	wtFrames = 32
	wtSize   = 2048
)

type waveTable struct {
	frames int
	mip    [wtMips][]float32 // per frame: one guard sample, size samples, two guards
	size   [wtMips]int
	harm   [wtMips]int
}

func mipShape(k int) (harm, size int) {
	harm = max(1, int(math.Round(wtHarm*math.Pow(2, -float64(k)/2))))
	size = 32
	for size < 8*harm && size < wtSize/2 || size < 4*harm && size < wtSize {
		size <<= 1
	}
	return
}

// spectrum holds the harmonics of one cycle: index = harmonic number.
type spectrum struct{ re, im [wtHarm + 1]float64 }

func buildTable(frames []*spectrum) *waveTable {
	t := &waveTable{frames: len(frames)}
	for k := range t.mip {
		t.harm[k], t.size[k] = mipShape(k)
		t.mip[k] = make([]float32, len(frames)*(t.size[k]+3))
	}
	re, im := make([]float64, wtSize), make([]float64, wtSize)
	for f, s := range frames {
		gain := 0.0
		for k := 0; k < wtMips; k++ {
			n, h := t.size[k], t.harm[k]
			r, m := re[:n], im[:n]
			clear(r)
			clear(m)
			for i := 1; i <= h && i < n/2; i++ {
				r[i], m[i] = s.re[i], s.im[i]
				r[n-i], m[n-i] = s.re[i], -s.im[i]
			}
			instFFT(r, m, true)
			if k == 0 {
				peak, sum := 0.0, 0.0
				for _, x := range r {
					peak = math.Max(peak, math.Abs(x))
					sum += x * x
				}
				rms := math.Sqrt(sum / float64(n))
				if peak > 1e-9 {
					gain = math.Min(1/peak, 0.6/rms)
				}
			}
			out := t.mip[k][f*(n+3):]
			for i := 0; i < n+3; i++ {
				out[i] = float32(gain * r[(i-1+n)%n])
			}
		}
	}
	return t
}

// analyseCycle turns one cycle of any length into a spectrum.
func analyseCycle(x []float64) *spectrum {
	n := wtSize * 2
	re, im := make([]float64, n), make([]float64, n)
	if len(x) == n {
		copy(re, x)
	} else {
		for i := range re {
			p := float64(i) * float64(len(x)) / float64(n)
			j := int(p)
			t := p - float64(j)
			at := func(k int) float64 { return x[((j+k)%len(x)+len(x))%len(x)] }
			y0, y1, y2, y3 := at(-1), at(0), at(1), at(2)
			re[i] = y1 + 0.5*t*(y2-y0+t*(2*y0-5*y1+4*y2-y3+t*(3*(y1-y2)+y3-y0)))
		}
	}
	instFFT(re, im, false)
	s := &spectrum{}
	for i := 1; i <= wtHarm; i++ {
		s.re[i], s.im[i] = re[i]/float64(n), im[i]/float64(n)
	}
	return s
}

// harm fills a spectrum from sine amplitudes.
func (s *spectrum) sine(h int, a float64) {
	if h >= 1 && h <= wtHarm {
		s.im[h] -= a / 2
	}
}

func (s *spectrum) phased(h int, a, ph float64) {
	if h >= 1 && h <= wtHarm {
		s.re[h] += a / 2 * math.Sin(ph)
		s.im[h] -= a / 2 * math.Cos(ph)
	}
}

func byWave(f func(pos, p float64) float64) func(float64) *spectrum {
	return func(pos float64) *spectrum {
		x := make([]float64, wtSize*2)
		for i := range x {
			x[i] = f(pos, float64(i)/float64(len(x)))
		}
		return analyseCycle(x)
	}
}

func byHarm(f func(pos float64, h int) float64) func(float64) *spectrum {
	return func(pos float64) *spectrum {
		s := &spectrum{}
		for h := 1; h <= wtHarm; h++ {
			s.sine(h, f(pos, h))
		}
		return s
	}
}

func bump(x, c, w float64) float64 { d := (x - c) / w; return math.Exp(-d * d) }

func formants(pos float64, set [][3]float64, sets [][][3]float64) [][3]float64 {
	x := clamp(pos, 0, 1) * float64(len(sets)-1)
	i := min(int(x), len(sets)-2)
	t := x - float64(i)
	for j := range set {
		for c := 0; c < 3; c++ {
			set[j][c] = lerp(sets[i][j][c], sets[i+1][j][c], t)
		}
	}
	return set
}

// Formant sets: centre harmonic (for a 110 Hz note), width, level.
var vowelSets = [][][3]float64{
	{{6.6, 1, 1}, {10, 1.2, 0.6}, {22, 2, 0.3}, {31, 3, 0.15}},
	{{4.2, 0.8, 1}, {17, 1.5, 0.5}, {23, 2, 0.35}, {32, 3, 0.15}},
	{{2.5, 0.7, 1}, {20.5, 1.6, 0.4}, {27, 2, 0.35}, {34, 3, 0.2}},
	{{4.4, 0.8, 1}, {7.7, 1, 0.55}, {22, 2, 0.12}, {30, 3, 0.08}},
	{{2.9, 0.7, 1}, {6.4, 1, 0.35}, {20, 2, 0.08}, {29, 3, 0.05}},
}

func vocalTable(tilt, floor float64) func(float64) *spectrum {
	return byHarm(func(pos float64, h int) float64 {
		var set [4][3]float64
		a := floor / float64(h)
		for _, f := range formants(pos, set[:], vowelSets) {
			a += f[2] * bump(float64(h), f[0], f[1]*1.3)
		}
		return a * math.Pow(float64(h), -tilt)
	})
}

func sawAt(p float64) float64 { return 1 - 2*frac(p) }

func triAt(p float64) float64 { p = frac(p + 0.25); return 1 - 4*math.Abs(p-0.5) }

func sin1(p float64) float64 { return math.Sin(2 * math.Pi * p) }

// tableGen makes the frame at a position 0-1. Order matches catalog.WaveTables
// after "my file" and "drawn wave".
var tableGen = []func(pos float64) *spectrum{
	// basic shapes: sine, triangle, saw, square
	byWave(func(pos, p float64) float64 {
		w := [4]float64{sin1(p), triAt(p), sawAt(p), 1}
		if p >= 0.5 {
			w[3] = -1
		}
		x := pos * 3
		i := min(int(x), 2)
		return lerp(w[i], w[i+1], x-float64(i))
	}),
	// saw to square
	byHarm(func(pos float64, h int) float64 {
		if h%2 == 0 {
			return (1 - pos) / float64(h)
		}
		return (1 + pos*0.4) / float64(h)
	}),
	// pulse width
	byWave(func(pos, p float64) float64 {
		w := 0.5 - 0.47*pos
		if p < w {
			return 1
		}
		return -1
	}),
	// triangle folder
	byWave(func(pos, p float64) float64 {
		x := triAt(p) * (1 + 6*pos)
		return triAt(x * 0.25)
	}),
	// sine folder
	byWave(func(pos, p float64) float64 { return math.Sin(math.Pi / 2 * (1 + 7*pos) * sin1(p)) }),
	// harmonic sweep
	byHarm(func(pos float64, h int) float64 { return bump(float64(h), 1+31*pos*pos, 0.7) + 0.25*b2f(h == 1) }),
	// odd harmonic sweep
	byHarm(func(pos float64, h int) float64 {
		if h%2 == 0 {
			return 0
		}
		return bump(float64(h), 1+30*pos*pos, 1.6) + 0.3/float64(h*h)
	}),
	// harmonics build up
	byHarm(func(pos float64, h int) float64 {
		n := math.Pow(2, pos*7)
		return clamp(n-float64(h)+1, 0, 1) / float64(h)
	}),
	// octaves
	byHarm(func(pos float64, h int) float64 {
		if h&(h-1) != 0 {
			return 0
		}
		o := math.Log2(float64(h))
		return bump(o, pos*6, 1.2) + 0.2*b2f(h == 1)
	}),
	// drawbars
	byHarm(func(pos float64, h int) float64 {
		bars := [5][9]float64{{8, 8, 8, 0, 0, 0, 0, 0, 0}, {8, 6, 8, 5, 0, 0, 0, 0, 0}, {8, 8, 8, 8, 4, 4, 2, 2, 2}, {8, 0, 8, 0, 0, 4, 0, 6, 8}, {8, 8, 8, 8, 8, 8, 8, 8, 8}}
		pos4 := pos * 4
		i := min(int(pos4), 3)
		for j, m := range [9]int{1, 3, 2, 4, 6, 8, 10, 12, 16} {
			if m == h {
				return lerp(bars[i][j], bars[i+1][j], pos4-float64(i)) / 8
			}
		}
		return 0
	}),
	// bells
	func(pos float64) *spectrum {
		s := &spectrum{}
		for i, r := range []float64{2, 4, 5, 6, 8, 11, 14, 19, 25, 33, 43} {
			s.phased(int(r), math.Exp(-float64(i)*lerp(0.9, 0.18, pos)), float64(i*i))
		}
		return s
	},
	// vowels
	vocalTable(0.1, 0.15),
	// choir
	vocalTable(0.7, 0.6),
	// throat
	byHarm(func(pos float64, h int) float64 {
		c := 2 * math.Pow(12, pos)
		return 0.5/float64(h) + bump(float64(h), c, 0.6+c*0.05) + 0.4*bump(float64(h), c*2.4, 1+c*0.08)
	}),
	// robot voice
	byWave(func(pos, p float64) float64 {
		r := 1.5 + pos*10
		return math.Exp(-p*4)*sin1(p*r) + 0.4*math.Exp(-p*6)*sin1(p*r*2.7)
	}),
	// formant sweep
	byWave(func(pos, p float64) float64 { return (0.5 - 0.5*math.Cos(2*math.Pi*p)) * sin1((p-0.5)*(1+15*pos)) }),
	// synced saw
	byWave(func(pos, p float64) float64 { return sawAt(p*(1+7*pos)) * (1 - math.Pow(p, 6)) }),
	// synced sine
	byWave(func(pos, p float64) float64 { return sin1(p*(1+7*pos)) * (1 - math.Pow(p, 4)) }),
	// FM one to one
	byWave(func(pos, p float64) float64 { return sin1(p + pos*1.2*sin1(p)) }),
	// FM one to two
	byWave(func(pos, p float64) float64 { return sin1(p + pos*1.2*sin1(2*p)) }),
	// FM metal
	byWave(func(pos, p float64) float64 { return sin1(2*p + pos*sin1(7*p) + pos*0.4*sin1(11*p)) }),
	// phase saw
	byWave(func(pos, p float64) float64 {
		k := 0.5 - 0.485*pos
		if p < k {
			p = 0.5 * p / k
		} else {
			p = 0.5 + 0.5*(p-k)/(1-k)
		}
		return -math.Cos(2 * math.Pi * p)
	}),
	// phase resonance
	byWave(func(pos, p float64) float64 { return (1 - p) * (1 - math.Cos(2*math.Pi*p*(1+14*pos))) }),
	// stairs
	byWave(func(pos, p float64) float64 {
		n := math.Pow(2, 1+4*(1-pos))
		return math.Round(sin1(p)*n) / n
	}),
	// sample steps
	byWave(func(pos, p float64) float64 {
		n := math.Round(lerp(48, 4, pos))
		q := math.Floor(p*n) / n
		return 0.7*sin1(q) + 0.4*sin1(3*q+0.1)
	}),
	// glitch
	byWave(func(pos, p float64) float64 {
		n := math.Floor(p * 16)
		r := seedRand(Hash(uint64(n)+7, uint64(pos*15+0.5)))
		a, k := r.Bipolar(), 1+math.Floor(r.Float()*6)
		return lerp(a, sin1(p*k), r.Float()*0.8)
	}),
	// random harmonics
	func(pos float64) *spectrum {
		s := &spectrum{}
		x := pos * 6
		i := min(int(x), 5)
		for h := 1; h <= 64; h++ {
			a, b := seedRand(Hash(uint64(i), uint64(h), 3)), seedRand(Hash(uint64(i+1), uint64(h), 3))
			s.phased(h, lerp(a.Float(), b.Float(), x-float64(i))/math.Pow(float64(h), 0.8), float64(h*h)*0.37)
		}
		return s
	},
	// comb
	byHarm(func(pos float64, h int) float64 {
		return (0.05 + math.Pow(math.Abs(math.Cos(math.Pi*float64(h-1)/(2+14*pos))), 6)) / math.Sqrt(float64(h)) * b2f(h < 256)
	}),
	// moving notch
	byHarm(func(pos float64, h int) float64 {
		c := 2 * math.Pow(24, pos)
		return (1 - 0.97*bump(math.Log2(float64(h)), math.Log2(c), 0.45)) / float64(h)
	}),
	// filtered saw
	byHarm(func(pos float64, h int) float64 {
		c := math.Pow(2, pos*7.5)
		x := float64(h) / c
		return 1 / float64(h) / math.Sqrt(math.Pow(1-x*x, 2)+0.06*x*x+0.0001) * b2f(x < 8)
	}),
	// twin peaks
	byHarm(func(pos float64, h int) float64 {
		return 0.3/float64(h) + bump(float64(h), 3+20*pos, 1.2) + 0.7*bump(float64(h), 26-20*pos, 1.5)
	}),
	// hollow reed
	byHarm(func(pos float64, h int) float64 {
		a := math.Pow(float64(h), -1.2-pos)
		if h%2 == 0 {
			a *= 0.05 + 0.3*pos
		}
		return a * (1 + 2*bump(float64(h), 7, 3))
	}),
	// electric piano
	func(pos float64) *spectrum {
		s := &spectrum{}
		for _, q := range [][2]float64{{1, 1}, {2, 0.35 + 0.4*pos}, {3, 0.12 + 0.3*pos}, {4, 0.1 * pos}, {7, 0.05 + 0.35*pos}, {14, 0.02 + 0.2*pos}, {20, 0.12 * pos}} {
			s.sine(int(q[0]), q[1])
		}
		return s
	},
	// bowed strings
	byHarm(func(pos float64, h int) float64 {
		x := float64(h)
		return math.Pow(x, -1.1) * (0.35 + bump(x, 3+3*pos, 1.5) + 0.8*bump(x, 9+5*pos, 3) + 0.6*bump(x, 22, 6)) * (0.6 + 0.4*math.Cos(math.Pi*x*(0.11+0.1*pos)))
	}),
	// brass
	byHarm(func(pos float64, h int) float64 {
		c := 1.5 + 22*pos
		return math.Exp(-math.Pow(float64(h)/c, 1.3)) * math.Pow(float64(h), -0.25)
	}),
	// twin pulse
	byWave(func(pos, p float64) float64 {
		w := 0.02 + 0.06*pos
		d := 0.08 + 0.42*pos
		return bump(p, 0.1, w) - bump(p, 0.1+d, w)
	}),
	// stacked shaper
	byHarm(func(pos float64, h int) float64 {
		if h > 24 {
			return 0
		}
		return math.Pow(pos, float64(h-1)*0.35) * (1 - 0.3*b2f(h%3 == 0)) / math.Pow(float64(h), 0.3)
	}),
	// binary
	byWave(func(pos, p float64) float64 {
		b := uint64(1+pos*252) * 0x101
		if b>>(uint(p*16)&15)&1 == 1 {
			return 1
		}
		return -1
	}),
	// cloud
	func(pos float64) *spectrum {
		s := &spectrum{}
		r := seedRand(99)
		for h := 1; h <= 200; h++ {
			ph := r.Float() * 2 * math.Pi
			s.phased(h, math.Pow(float64(h), -lerp(1.6, 0.5, pos)), ph+pos*float64(h%7))
		}
		return s
	},
	// supersaw cycle
	byWave(func(pos, p float64) float64 {
		return sawAt(p) + pos*(0.7*sawAt(2*p+0.13)+0.6*sawAt(3*p+0.31)+0.5*sawAt(5*p+0.57))
	}),
}

// classic shapes with a "shape" control, for the classic oscillator
var classicGen = []func(pos float64) *spectrum{
	byWave(func(pos, p float64) float64 { return math.Sin(2*math.Pi*p + 2.5*pos*math.Sin(2*math.Pi*p)) }),
	byWave(func(pos, p float64) float64 { // triangle leaning into a saw
		k := 0.5 * (1 - 0.98*pos)
		p = frac(p + k/2)
		if p < k {
			return 2*p/k - 1
		}
		return 1 - 2*(p-k)/(1-k)
	}),
	byWave(func(pos, p float64) float64 { return sawAt(p) + pos*sawAt(p+0.5) }),
	byHarm(func(pos float64, h int) float64 { return 1 / float64(h) }), // pulse is made from two saws
}

type lazyTable struct {
	once sync.Once
	t    *waveTable
}

var (
	builtTables  = make([]lazyTable, len(tableGen))
	builtClassic = make([]lazyTable, len(classicGen))
	warmTables   sync.Once
)

func genTable(l *lazyTable, gen func(float64) *spectrum, frames int) *waveTable {
	l.once.Do(func() {
		fs := make([]*spectrum, frames)
		for i := range fs {
			fs[i] = gen(float64(i) / math.Max(1, float64(frames-1)))
		}
		l.t = buildTable(fs)
	})
	return l.t
}

func builtinTable(i int) *waveTable {
	i = min(max(i, 0), len(tableGen)-1)
	return genTable(&builtTables[i], tableGen[i], wtFrames)
}

func classicTable(i int) *waveTable {
	n := wtFrames
	if i == 3 {
		n = 1
	}
	return genTable(&builtClassic[i], classicGen[i], n)
}

// startWarmTables builds every table in the background once a wave synth
// exists, so switching tables while playing never waits.
func startWarmTables() {
	warmTables.Do(func() {
		go func() {
			for i := range classicGen {
				classicTable(i)
			}
			for i := range tableGen {
				builtinTable(i)
			}
		}()
	})
}

// wtView is a table at a fixed position and pitch range.
type wtView struct {
	a, b []float32
	t    float32
	n    float64
}

func (t *waveTable) view(pos, dt float64) wtView {
	k := 0
	if dt > 0 {
		k = int(math.Ceil(2 * math.Log2(wtHarm*dt*2)))
		k = min(max(k, 0), wtMips-1)
	}
	x := clamp(pos, 0, 1) * float64(t.frames-1)
	i := int(x)
	j := min(i+1, t.frames-1)
	s := t.size[k] + 3
	return wtView{a: t.mip[k][i*s : i*s+s], b: t.mip[k][j*s : j*s+s], t: float32(x - float64(i)), n: float64(t.size[k])}
}

// at reads the cycle at phase p in [0,1).
func (w *wtView) at(p float64) float64 {
	x := p * w.n
	i := int(x)
	f := x - float64(i)
	a := w.a[i : i+4 : i+4]
	b := w.b[i : i+4 : i+4]
	y0 := float64(a[0] + (b[0]-a[0])*w.t)
	y1 := float64(a[1] + (b[1]-a[1])*w.t)
	y2 := float64(a[2] + (b[2]-a[2])*w.t)
	y3 := float64(a[3] + (b[3]-a[3])*w.t)
	return y1 + 0.5*f*(y2-y0+f*(2*y0-5*y1+4*y2-y3+f*(3*(y1-y2)+y3-y0)))
}
