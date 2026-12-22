package dsp

import (
	"math"
	"sort"
	"sync"

	"github.com/apv022/noisemachine/internal/audio"
)

// spcImpulse is a stereo impulse response with its level and decay time.
type spcImpulse struct {
	l, r []float32
	rt   float64 // seconds to fall 60 dB
	gain float64 // makes noise come out as loud as it went in
}

func newSpcImpulse(l, r []float32, fs float64) *spcImpulse {
	var e float64
	for i := range l {
		e += float64(l[i])*float64(l[i]) + float64(r[i])*float64(r[i])
	}
	im := &spcImpulse{l: l, r: r, gain: 1, rt: 0.05}
	if e > 1e-12 {
		im.gain = 1 / math.Sqrt(e/2)
	}
	// Schroeder integration: time from -5 to -25 dB, times three
	var acc float64
	t5, t25 := 0, 0
	for i := len(l) - 1; i >= 0; i-- {
		acc += float64(l[i])*float64(l[i]) + float64(r[i])*float64(r[i])
		if acc < e*0.00316228 {
			t25 = i
		}
		if acc < e*0.316228 {
			t5 = i
		}
	}
	if d := float64(t25-t5) / fs * 3; d > 0.005 {
		im.rt = d
	}
	return im
}

func spcImpulseFrom(b *audio.Buffer, limit int) *spcImpulse {
	s := b.Stereo()
	n := min(s.Frames(), limit)
	return newSpcImpulse(s.Channels[0][:n], s.Channels[1][:n], float64(b.SampleRate))
}

type spcRoomIR struct {
	name          string
	w, d, h, refl float64    // shoebox in metres, wall reflection
	rt            [5]float64 // decay per band: <125, <500, <2k, <8k, above
	early, late   float64
	onset         float64 // seconds until the tail is dense
	bright        float64 // low-pass of the whole response
	pre           float64
	wide          float64
	special       string
	order         int
}

// spcRooms match the catalog list spcIRNames.
var spcRooms = []spcRoomIR{
	{name: "Small room", w: 3.2, d: 4.1, h: 2.5, refl: 0.72, rt: [5]float64{.5, .42, .36, .28, .16}, early: 1, late: .5, onset: .02, bright: 11000, wide: .8, order: 3},
	{name: "Wood room", w: 5.1, d: 6.8, h: 3, refl: .8, rt: [5]float64{.7, .75, .6, .38, .2}, early: 1, late: .6, onset: .03, bright: 9000, wide: .9, order: 3},
	{name: "Studio live room", w: 7.5, d: 9.2, h: 4, refl: .82, rt: [5]float64{.9, .85, .8, .65, .35}, early: .9, late: .7, onset: .035, bright: 13000, wide: 1, order: 3},
	{name: "Drum room", w: 6.2, d: 7.4, h: 4.6, refl: .9, rt: [5]float64{1.0, 1.15, 1.2, .9, .45}, early: 1, late: .9, onset: .025, bright: 14000, wide: 1, order: 3},
	{name: "Echo chamber", w: 4.4, d: 6.1, h: 2.9, refl: .94, rt: [5]float64{2.4, 2.2, 1.9, 1.2, .5}, early: .7, late: 1, onset: .02, bright: 9500, wide: .9, order: 3},
	{name: "Concert hall", w: 24, d: 42, h: 17, refl: .82, rt: [5]float64{2.7, 2.4, 2.1, 1.45, .7}, early: .8, late: .9, onset: .11, bright: 11000, pre: .012, wide: 1, order: 3},
	{name: "Large hall", w: 36, d: 60, h: 20, refl: .84, rt: [5]float64{3.9, 3.5, 2.9, 1.8, .8}, early: .7, late: 1, onset: .16, bright: 9500, pre: .02, wide: 1, order: 3},
	{name: "Cathedral", w: 28, d: 85, h: 30, refl: .9, rt: [5]float64{8.5, 8, 6.2, 3, 1.1}, early: .45, late: 1, onset: .28, bright: 8000, pre: .03, wide: 1, order: 3},
	{name: "Bright plate", rt: [5]float64{2.2, 2.6, 2.4, 1.7, .9}, late: 1, onset: .003, bright: 17000, wide: 1, special: "plate"},
	{name: "Dark plate", rt: [5]float64{4.2, 3.6, 2.4, 1.1, .45}, late: 1, onset: .003, bright: 7000, wide: 1, special: "plate"},
	{name: "Spring tank", special: "spring", rt: [5]float64{2.2, 2.2, 2, 1.4, .5}, bright: 5200, wide: 1},
	{name: "Car interior", w: 1.4, d: 2.3, h: 1.15, refl: .55, rt: [5]float64{.16, .09, .06, .045, .03}, early: 1, late: .35, onset: .006, bright: 8500, wide: .6, order: 3, special: "car"},
	{name: "Phone speaker", special: "phone"},
	{name: "Small box", special: "box"},
	{name: "Tiled bathroom", w: 2.1, d: 2.9, h: 2.4, refl: .95, rt: [5]float64{.9, 1.3, 1.5, 1.15, .6}, early: 1, late: .8, onset: .015, bright: 15000, wide: .8, order: 4},
	{name: "Stairwell", w: 3.4, d: 5.2, h: 14, refl: .93, rt: [5]float64{2.4, 2.6, 2.3, 1.4, .6}, early: 1, late: .8, onset: .05, bright: 10500, wide: .9, order: 4},
	{name: "Tunnel", w: 5, d: 90, h: 4.2, refl: .93, rt: [5]float64{4.5, 4.2, 3.4, 1.7, .6}, early: 1, late: .8, onset: .06, bright: 7000, wide: .7, order: 4},
	{name: "Canyon", special: "canyon", rt: [5]float64{1.2, 1.1, .9, .5, .2}, late: 1, onset: .02, bright: 5000, wide: 1},
}

type spcIRKey struct {
	i  int
	fs float64
}

var (
	spcIRMu    sync.Mutex
	spcIRCache = map[spcIRKey]*spcImpulse{}
)

// spcBuiltinIR returns a synthesised impulse, building it on first use.
func spcBuiltinIR(i int, fs float64) *spcImpulse {
	i = max(0, min(i, len(spcRooms)-1))
	spcIRMu.Lock()
	defer spcIRMu.Unlock()
	k := spcIRKey{i, fs}
	if im := spcIRCache[k]; im != nil {
		return im
	}
	l, r := spcRooms[i].synth(fs, uint64(i)*7919+11)
	im := newSpcImpulse(l, r, fs)
	spcIRCache[k] = im
	return im
}

// spcImage is one mirrored source: delay in seconds and gain at each ear.
type spcImage struct {
	t     float64
	gain  float64
	pan   float64
	order int
}

// spcImages lists reflections of a shoebox room, nearest first, relative to
// the direct sound. Positions are slightly off centre so no two line up.
func spcImages(w, d, h, refl float64, order int) []spcImage {
	src := [3]float64{w * 0.44, d * 0.27, h * 0.41}
	ear := [3]float64{w * 0.53, d * 0.66, h * 0.37}
	dist := func(p [3]float64) float64 {
		return math.Sqrt((p[0]-ear[0])*(p[0]-ear[0]) + (p[1]-ear[1])*(p[1]-ear[1]) + (p[2]-ear[2])*(p[2]-ear[2]))
	}
	d0 := dist(src)
	dim := [3]float64{w, d, h}
	var out []spcImage
	for a := -order; a <= order; a++ {
		for b := -order; b <= order; b++ {
			for c := -order; c <= order; c++ {
				n := spcAbs(a) + spcAbs(b) + spcAbs(c)
				if n == 0 || n > order {
					continue
				}
				var p [3]float64
				for i, m := range [3]int{a, b, c} {
					if m%2 == 0 {
						p[i] = float64(m)*dim[i] + src[i]
					} else {
						p[i] = float64(m)*dim[i] + dim[i] - src[i]
					}
				}
				q := dist(p)
				out = append(out, spcImage{t: (q - d0) / 343, gain: math.Pow(refl, float64(n)) * d0 / q,
					pan: clamp((p[0]-ear[0])/q, -1, 1), order: n})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].t < out[j].t })
	return out
}

func spcAbs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func (m *spcRoomIR) synth(fs float64, seed uint64) (l, r []float32) {
	rng := NewRand(seed)
	switch m.special {
	case "phone":
		return spcFilteredClick(fs, 0.04, func(b *spcChain) {
			b.add("hp", 420, 0.9, 0).add("hp", 380, 0.7, 0).add("lp", 3600, 0.9, 0).add("lp", 4200, 0.7, 0)
			b.add("peak", 950, 3, 7).add("peak", 2300, 4, 8).add("peak", 1500, 4, -5)
		}, nil)
	case "box":
		return spcFilteredClick(fs, 0.18, func(b *spcChain) {
			b.add("hp", 160, 0.7, 0).add("lp", 5200, 0.7, 0)
			b.add("peak", 285, 14, 17).add("peak", 432, 16, 15).add("peak", 618, 16, 13).add("peak", 905, 12, 9).add("peak", 1330, 8, 5)
		}, []float64{0.0011, 0.0017, 0.0026, 0.0034, 0.0047})
	case "spring":
		return m.springIR(fs)
	}
	longest := 0.0
	for _, t := range m.rt {
		longest = math.Max(longest, t)
	}
	total := m.pre + longest*1.15 + 0.05
	if m.special == "canyon" {
		total += 2.2
	}
	n := int(total * fs)
	out := [2][]float64{make([]float64, n), make([]float64, n)}
	// tail: noise in five bands, each with its own decay
	xo := [4]float64{125, 500, 2000, 8000}
	var pc [4]float64
	for i, f := range xo {
		pc[i] = spcPole(math.Min(f, fs*0.45), fs)
	}
	var dk [5]float64
	for i, t := range m.rt {
		dk[i] = math.Exp(-6.9078 / (t * fs))
	}
	tail := func(start int, amp, wide float64) {
		var common [2][4]float64
		env := [5]float64{1, 1, 1, 1, 1}
		for i := start; i < n; i++ {
			t := float64(i-start) / fs
			// echo density grows with time squared until the tail is solid
			p := 1.0
			if t < m.onset {
				p = 0.004 + 0.996*(t/m.onset)*(t/m.onset)
			}
			rise := 1.0
			if t < m.onset*0.7 {
				rise = 0.15 + 0.85*t/(m.onset*0.7)
			}
			var nz [2]float64
			for c := range nz {
				if rng.Float() < p {
					nz[c] = rng.Bipolar() / math.Sqrt(p)
				}
			}
			mid := (nz[0] + nz[1]) * 0.7071
			nz[0], nz[1] = mid+(nz[0]-mid)*wide, mid+(nz[1]-mid)*wide
			for c := 0; c < 2; c++ {
				x, y := nz[c], 0.0
				for b := 0; b < 4; b++ {
					z := &common[c][b]
					*z = x + (*z-x)*pc[b]
					y += *z * env[b]
					x -= *z
				}
				y += x * env[4]
				out[c][i] += y * amp * rise
			}
			for b := range env {
				env[b] *= dk[b]
			}
		}
	}
	at0 := int(m.pre * fs)
	switch m.special {
	case "canyon":
		for i, t := range []float64{0.29, 0.47, 0.83, 1.31, 1.9} {
			tail(int(t*fs), 0.5*math.Pow(0.62, float64(i)), 1)
		}
	default:
		tail(at0, 0.08*m.late, m.wide)
	}
	if m.special == "plate" {
		// flexural waves: highs arrive first
		k := 4096
		chirp := spcDisperse(k, 90, 1, -0.55)
		for i := 0; i < k && i < n; i++ {
			out[0][i] += chirp[i] * 0.5
			out[1][(i+23)%n] += chirp[i] * 0.5
		}
	}
	if m.order > 0 {
		// reflections lose highs with every wall
		var lp [2][5]float64
		clicks := [5][2][]float64{}
		imgs := spcImages(m.w, m.d, m.h, m.refl, m.order)
		last := 0
		for o := range clicks {
			clicks[o] = [2][]float64{make([]float64, n), make([]float64, n)}
		}
		for _, im := range imgs {
			i := at0 + int(im.t*fs)
			if i >= n {
				continue
			}
			last = max(last, i)
			s := 1.0
			if rng.Float() < 0.5 {
				s = -1
			}
			g := im.gain * m.early * s
			clicks[im.order][0][i] += g * math.Sqrt(0.5*(1-0.8*im.pan))
			j := min(n-1, max(0, i+int(im.pan*0.0004*fs)))
			clicks[im.order][1][j] += g * math.Sqrt(0.5*(1+0.8*im.pan))
		}
		last = min(n, last+int(0.02*fs))
		for o := 1; o < 5; o++ {
			c0 := spcPole(math.Min(12000/float64(o), fs*0.45), fs)
			for c := 0; c < 2; c++ {
				for i := 0; i < last; i++ {
					lp[c][o] = clicks[o][c][i] + (lp[c][o]-clicks[o][c][i])*c0
					out[c][i] += lp[c][o]
				}
			}
		}
	}
	if m.special == "car" {
		var a, b Biquad
		a.SetRBJ("peak", 68, 1.2, 8, fs)
		b.SetRBJ("peak", 68, 1.2, 8, fs)
		for i := range out[0] {
			out[0][i], out[1][i] = a.Process(out[0][i]), b.Process(out[1][i])
		}
	}
	return spcFinishIR(out, m.bright, fs)
}

// spcFinishIR band-limits, removes DC and fades the end.
func spcFinishIR(out [2][]float64, bright, fs float64) (l, r []float32) {
	n := len(out[0])
	res := [2][]float32{make([]float32, n), make([]float32, n)}
	f := int(0.05 * fs)
	f = min(f, n/4+1)
	for c := range out {
		var lp, hp Biquad
		lp.SetRBJ("lp", math.Min(bright, fs*0.45), 0.6, 0, fs)
		hp.SetRBJ("hp", 25, 0.7, 0, fs)
		for i, x := range out[c] {
			y := hp.Process(lp.Process(x))
			if i > n-f {
				y *= float64(n-i) / float64(f)
			}
			res[c][i] = float32(y)
		}
	}
	return res[0], res[1]
}

// spcDisperse is an impulse through m stretched first-order all-passes.
func spcDisperse(n, m, stretch int, a float64) []float64 {
	x := make([]float64, n)
	x[0] = 1
	spcDisperseMore(x, m, stretch, a)
	return x
}

func spcDisperseMore(x []float64, m, stretch int, a float64) {
	for s := 0; s < m; s++ {
		hist := make([]float64, stretch)
		h := 0
		for i := range x {
			z := hist[h]
			y := a*x[i] + z
			hist[h] = x[i] - a*y
			h++
			if h == stretch {
				h = 0
			}
			x[i] = y
		}
	}
}

// springIR builds three detuned springs: each echo disperses further.
func (m *spcRoomIR) springIR(fs float64) (l, r []float32) {
	n := int(2.6 * fs)
	out := [2][]float64{make([]float64, n), make([]float64, n)}
	stretch := max(1, int(fs/(2*4300)))
	for s, sp := range []struct{ delay, pan, amp float64 }{{0.0331, 0.2, 1}, {0.0374, 0.8, 0.95}, {0.0419, 0.5, 0.8}} {
		d := int(sp.delay * fs)
		k := min(n, int(0.25*fs))
		ch := spcDisperse(k, 3*s, stretch, 0.62)
		for e := 0; d/2+d*e < n; e++ {
			// one trip along the spring disperses the echo further
			spcDisperseMore(ch, 8, stretch, 0.62)
			g := sp.amp * math.Pow(10, -3*sp.delay*float64(e)/2)
			if e&1 == 1 {
				g = -g
			}
			at := d/2 + d*e
			for i := 0; i < k && at+i < n; i++ {
				v := ch[i] * g
				out[0][at+i] += v * math.Cos(sp.pan*math.Pi/2)
				out[1][at+i] += v * math.Sin(sp.pan*math.Pi/2)
			}
		}
	}
	a, b := spcFinishIR(out, 4600, fs)
	return a, b
}

// spcChain is a list of biquads used while designing impulses.
type spcChain struct {
	fs float64
	q  []Biquad
}

func (b *spcChain) add(kind string, f, q, g float64) *spcChain {
	var x Biquad
	x.SetRBJ(kind, f, q, g, b.fs)
	b.q = append(b.q, x)
	return b
}

func (b *spcChain) run(x float64) float64 {
	for i := range b.q {
		x = b.q[i].Process(x)
	}
	return x
}

// spcFilteredClick rings a filter chain, with optional extra bounces.
func spcFilteredClick(fs, secs float64, design func(*spcChain), bounces []float64) (l, r []float32) {
	n := int(secs * fs)
	res := [2][]float32{make([]float32, n), make([]float32, n)}
	for c := range res {
		b := &spcChain{fs: fs}
		design(b)
		x := make([]float64, n)
		x[0] = 1
		for i, t := range bounces {
			x[int(t*(1+0.09*float64(c))*fs)] += 0.5 * math.Pow(-0.8, float64(i))
		}
		for i := range x {
			y := b.run(x[i])
			if i > n*3/4 {
				y *= float64(n-i) / float64(n/4)
			}
			res[c][i] = float32(y)
		}
	}
	return res[0], res[1]
}
