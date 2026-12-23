package dsp

import (
	"math"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/repair"
	"github.com/apv022/noisemachine/internal/rnnoise"
	"github.com/apv022/noisemachine/internal/vfft"
)

// Denoise lowers steady noise under a learned profile or a running estimate.
type Denoise struct {
	fs      float64
	s       *vocSTFT
	key     [6]float64
	set     bool
	profile []float64
	noise   []float64 // per bin power, learned
	est     []float64 // per bin power, adaptive
	pw      []float64
	smooth  []float64
	mins    [8][]float64
	minPos  int
	minCnt  int
	frames  int
	prevA   []float64
	gain    []float64
	last    []float64
	floor   float64
	over    float64
	rel     float64
	width   int
	adapt   bool
	listen  bool
	gr      float64
}

// NewDenoise builds the effect.
func NewDenoise(fs float64) *Denoise {
	d := &Denoise{fs: fs}
	d.s = newVocSTFT(vocFrameSize(fs), d.frame)
	n := d.s.fft.Bins()
	for _, p := range []*[]float64{&d.noise, &d.est, &d.pw, &d.smooth, &d.prevA, &d.gain, &d.last} {
		*p = make([]float64, n)
	}
	for i := range d.mins {
		d.mins[i] = make([]float64, n)
		for k := range d.mins[i] {
			d.mins[i][k] = math.Inf(1)
		}
	}
	for i := range d.last {
		d.last[i] = 1
	}
	return d
}

// SetData receives the learned noise profile.
func (d *Denoise) SetData(m map[string][]float64) {
	p := m["profile"]
	if len(p) < 2 {
		d.profile = nil
		return
	}
	d.profile = p
	scale := d.fs * 0.375 * float64(d.s.n) / 2
	for k := range d.noise {
		hz := float64(k) * d.fs / float64(d.s.n)
		x := math.Min(hz/repair.ProfileMaxHz*float64(len(p)-1), float64(len(p)-1))
		i := min(int(x), len(p)-2)
		f := x - float64(i)
		d.noise[k] = math.Pow(10, (p[i]*(1-f)+p[i+1]*f)/10) * scale
	}
}

func (d *Denoise) SetParams(p Params, _ float64) {
	k := [6]float64{p.Get("reduction", 12), p.Get("sensitivity", 0), p.Get("smooth", 0.5), p.Get("release", 80), p.Get("mode", 0), p.Get("listen", 0)}
	if d.set && k == d.key {
		return
	}
	d.key, d.set = k, true
	d.floor = math.Pow(10, -k[0]/20)
	// Slight oversubtraction reduces residual peaks between notes.
	d.over = 1.35 * math.Pow(10, k[1]/10)
	d.width = int(math.Round(k[2] * 6))
	d.rel = math.Exp(-float64(d.s.hop) / d.fs / (k[3] / 1000))
	d.adapt = k[4] > 0.5
	d.listen = k[5] > 0.5
}

func (d *Denoise) frame(l, r []complex128) {
	n := len(l)
	d.frames++
	for k := 0; k < n; k++ {
		p := (vfft.Pow2(l[k]) + vfft.Pow2(r[k])) * 0.5
		d.pw[k] = p + 1e-20
	}
	noise := d.noise
	if d.adapt || d.profile == nil {
		// minimum statistics over about a second and a half
		sub := max(4, int(0.2*d.fs/float64(d.s.hop)))
		cur := d.mins[d.minPos]
		for k, p := range d.pw {
			d.smooth[k] += 0.2 * (p - d.smooth[k])
			if d.frames > 8 && d.smooth[k] < cur[k] {
				cur[k] = d.smooth[k]
			}
		}
		if d.minCnt++; d.minCnt >= sub {
			d.minCnt = 0
			d.minPos = (d.minPos + 1) % len(d.mins)
			for k := range d.mins[d.minPos] {
				d.mins[d.minPos][k] = math.Inf(1)
			}
		}
		for k := range d.est {
			m := math.Inf(1)
			for i := range d.mins {
				m = math.Min(m, d.mins[i][k])
			}
			if math.IsInf(m, 1) {
				m = 0
			}
			d.est[k] = m * 2.6 // a minimum sits below the mean
		}
		noise = d.est
	}
	for k, p := range d.pw {
		nz := noise[k]*d.over + 1e-20
		post := p / nz
		prio := 0.94*d.prevA[k]/nz + 0.06*math.Max(post-1, 0)
		g := prio / (1 + prio)
		// a clearly louder bin is signal at once, so attacks stay sharp
		if post > 8 {
			g = math.Max(g, 1-1.5/post)
		}
		d.gain[k] = g
		d.prevA[k] = g * g * p
	}
	w := d.width
	if w > 0 {
		// smooth across frequency only where little is left, against warble
		var acc float64
		for k := 0; k < min(w, n); k++ {
			acc += d.gain[k]
		}
		for k := 0; k < n; k++ {
			if k+w < n {
				acc += d.gain[k+w]
			}
			if k-w-1 >= 0 {
				acc -= d.gain[k-w-1]
			}
			m := acc / float64(2*w+1)
			d.smooth2(k, m)
		}
	} else {
		for k := range d.gain {
			d.smooth2(k, d.gain[k])
		}
	}
	var pre, post float64
	for k := 0; k < n; k++ {
		g := d.floor + (1-d.floor)*d.last[k]
		pre += d.pw[k]
		post += d.pw[k] * g * g
		if d.listen {
			g = 1 - g
		}
		l[k] *= complex(g, 0)
		r[k] *= complex(g, 0)
	}
	d.gr = 10 * math.Log10((post+1e-20)/(pre+1e-20))
}

func (d *Denoise) smooth2(k int, mean float64) {
	g := d.gain[k]
	if g < 0.6 {
		g = math.Min(g+0.1, mean)*(1-g/0.6) + g*(g/0.6)
	}
	if prev := d.last[k] * d.rel; g < prev {
		g = prev
	}
	d.last[k] = g
}

func (d *Denoise) Process(l, r []float32)     { d.s.process(l, r) }
func (d *Denoise) Latency() int               { return d.s.n }
func (d *Denoise) Tail() float64              { return 0.1 }
func (d *Denoise) Report() map[string]float64 { return map[string]float64{"gr": d.gr} }

// Dereverb turns down the late reverberation of a room (Lebart's method: what
// the energy of a moment ago would have decayed to is reverberation).
type Dereverb struct {
	fs    float64
	s     *vocSTFT
	key   [4]float64
	set   bool
	hist  [][]float64
	pos   int
	psd   []float64
	late  []float64
	g     []float64
	decay float64
	drop  float64
	floor float64
	over  float64
	gr    float64
}

// NewDereverb builds the effect.
func NewDereverb(fs float64) *Dereverb {
	d := &Dereverb{fs: fs}
	d.s = newVocSTFT(vocFrameSize(fs)/2, d.frame)
	n := d.s.fft.Bins()
	d.hist = make([][]float64, max(2, int(0.045*fs/float64(d.s.hop))))
	for i := range d.hist {
		d.hist[i] = make([]float64, n)
	}
	d.psd, d.late, d.g = make([]float64, n), make([]float64, n), make([]float64, n)
	return d
}

func (d *Dereverb) SetParams(p Params, _ float64) {
	k := [4]float64{p.Get("amount", 0.6), p.Get("decay", 0.6), p.Get("reduction", 18), 0}
	if d.set && k == d.key {
		return
	}
	d.key, d.set = k, true
	hop := float64(d.s.hop) / d.fs
	d.decay = math.Exp(-13.8 * hop * float64(len(d.hist)) / k[1])
	d.drop = math.Exp(-13.8 * hop / k[1])
	d.floor = math.Pow(10, -k[2]/20)
	// Subtract the estimated late power, leaving headroom for sustained vowels.
	d.over = 0.75 * k[0]
}

func (d *Dereverb) frame(l, r []complex128) {
	old := d.hist[d.pos]
	var pre, post float64
	for k := range l {
		p := (vfft.Pow2(l[k]) + vfft.Pow2(r[k])) * 0.5
		d.psd[k] += 0.45 * (p - d.psd[k])
		// the tail follows the louder of the delayed energy and its own decay
		d.late[k] = math.Max(d.late[k]*d.drop, old[k]*d.decay)
		old[k] = d.psd[k]
		g := 1 - d.over*d.late[k]/(d.psd[k]+1e-20)
		g = math.Max(d.floor, g)
		c := 0.35
		if g > d.g[k] {
			c = 0.7
		}
		d.g[k] += c * (g - d.g[k])
	}
	d.pos = (d.pos + 1) % len(d.hist)
	n := len(l)
	for k := range l {
		a, b := max(0, k-1), min(n-1, k+1)
		g := (d.g[a] + 2*d.g[k] + d.g[b]) * 0.25
		p := vfft.Pow2(l[k]) + vfft.Pow2(r[k])
		pre += p
		post += p * g * g
		l[k] *= complex(g, 0)
		r[k] *= complex(g, 0)
	}
	d.gr = 10 * math.Log10((post+1e-20)/(pre+1e-20))
}

func (d *Dereverb) Process(l, r []float32)     { d.s.process(l, r) }
func (d *Dereverb) Latency() int               { return d.s.n }
func (d *Dereverb) Tail() float64              { return 0.1 }
func (d *Dereverb) Report() map[string]float64 { return map[string]float64{"gr": d.gr} }

// Dehum cuts mains hum and its harmonics with narrow notches.
type Dehum struct {
	fs  float64
	key [6]float64
	set bool
	q   [2][32]Biquad
	n   int
}

func (d *Dehum) SetParams(p Params, _ float64) {
	k := [6]float64{p.Get("mains", 0), p.Get("freq", 50), p.Get("harmonics", 8), p.Get("depth", 40), p.Get("width", 3), p.Get("rumble", 0)}
	if d.set && k == d.key {
		return
	}
	d.key, d.set = k, true
	f := []float64{50, 60, k[1]}[int(clamp(k[0], 0, 2))]
	d.n = 0
	for h := 1; h <= int(k[2]) && f*float64(h) < d.fs*0.45; h++ {
		for c := range d.q {
			hz := f * float64(h)
			// a cut's bandwidth is measured at half its depth, so ask for the width at -3 dB
			d.q[c][d.n].SetRBJ("peak", hz, hz*math.Pow(10, k[3]/40)/k[4], -k[3], d.fs)
		}
		d.n++
	}
}

func (d *Dehum) Process(l, r []float32) {
	for c, ch := range [2][]float32{l, r} {
		for i, x := range ch {
			y := float64(x) + 1e-18
			for k := 0; k < d.n; k++ {
				y = d.q[c][k].Process(y)
			}
			ch[i] = float32(y)
		}
	}
}
func (d *Dehum) Tail() float64 { return 0.5 }

// Declick mends clicks, crackle or mouth noise.
type Declick struct {
	fs   float64
	n    int
	hop  int
	pos  int
	ar   *repair.AR
	buf  [2][]float64
	out  [2][]float32
	opt  repair.ClickOptions
	key  [3]float64
	set  bool
	done int
}

// NewDeclick builds the effect.
func NewDeclick(fs float64) *Declick {
	n := 2048
	if fs > 64000 {
		n = 4096
	}
	d := &Declick{fs: fs, n: n, hop: n / 2, ar: repair.NewAR(n, 260)}
	for c := range d.buf {
		d.buf[c], d.out[c] = make([]float64, n), make([]float32, d.hop)
	}
	return d
}

func (d *Declick) SetParams(p Params, _ float64) {
	k := [3]float64{p.Get("mode", 0), p.Get("sensitivity", 0.5), p.Get("length", 1.5)}
	if d.set && k == d.key {
		return
	}
	d.key, d.set = k, true
	s := k[1]
	d.opt = repair.ClickOptions{MaxLen: min(250, max(2, int(k[2]/1000*d.fs)))}
	switch int(k[0]) {
	case 1: // crackle: many small ones
		d.opt.Threshold, d.opt.Passes = 9*math.Pow(0.3, s), 3
		d.opt.MaxLen = min(d.opt.MaxLen, int(0.0006*d.fs))
	case 2: // mouth
		d.opt.Threshold, d.opt.Passes, d.opt.HighOnly = 10*math.Pow(0.3, s), 2, true
	default:
		d.opt.Threshold, d.opt.Passes = 16*math.Pow(0.2, s), 2
	}
}

func (d *Declick) Process(l, r []float32) {
	for i := range l {
		k := d.n - d.hop + d.pos
		d.buf[0][k], d.buf[1][k] = float64(l[i]), float64(r[i])
		l[i], r[i] = d.out[0][d.pos], d.out[1][d.pos]
		d.pos++
		if d.pos == d.hop {
			d.pos = 0
			d.block()
		}
	}
}

func (d *Declick) block() {
	q := d.n / 4
	same := true
	for i, v := range d.buf[0] {
		if v != d.buf[1][i] {
			same = false
			break
		}
	}
	for c, b := range d.buf {
		if c == 1 && same {
			copy(b, d.buf[0])
		} else {
			d.done += d.ar.Clicks(b, q, q+d.hop, d.opt)
		}
	}
	for c, b := range d.buf {
		for i := range d.out[c] {
			d.out[c][i] = float32(b[q+i])
		}
		copy(b, b[d.hop:])
	}
}

// Latency in frames.
func (d *Declick) Latency() int  { return d.n * 3 / 4 }
func (d *Declick) Tail() float64 { return 0.1 }

// Report counts the mended clicks.
func (d *Declick) Report() map[string]float64 { return map[string]float64{"count": float64(d.done)} }

// Debreath turns down breaths between phrases.
type Debreath struct {
	fs     float64
	det    *analysis.Detector
	key    [4]float64
	set    bool
	hop    int
	cnt    int
	acc    [2]float64 // energy: all, above 5 kHz
	hp     Biquad
	fr     [128]breathFrame
	n      int64 // frames so far
	delay  *delay2
	gain   float64
	target float64
	coef   float64
	ref    float64
	amount float64
	under  float64
	gr     float64
}

type breathFrame struct {
	db, hf float64
	voiced bool
}

// delay2 is a whole-sample stereo delay.
type delay2 struct {
	l, r []float32
	pos  int
}

func newDelay2(n int) *delay2 { return &delay2{l: make([]float32, n), r: make([]float32, n)} }

func (d *delay2) tick(l, r float32) (float32, float32) {
	x, y := d.l[d.pos], d.r[d.pos]
	d.l[d.pos], d.r[d.pos] = l, r
	if d.pos++; d.pos == len(d.l) {
		d.pos = 0
	}
	return x, y
}

const breathLook = 22 // frames of 5 ms seen ahead

// NewDebreath builds the effect.
func NewDebreath(fs float64) *Debreath {
	d := &Debreath{fs: fs, det: analysis.NewDetector(fs, 70, 1100), hop: int(fs * 0.005), gain: 1, target: 1, ref: -30}
	d.delay = newDelay2(d.hop * breathLook)
	d.hp.SetRBJ("hp", 5000, 0.7071, 0, fs)
	return d
}

func (d *Debreath) SetParams(p Params, _ float64) {
	k := [4]float64{p.Get("reduction", 15), p.Get("sensitivity", 0.5), p.Get("fade", 20), 0}
	if d.set && k == d.key {
		return
	}
	d.key, d.set = k, true
	d.amount = DBToGain(-k[0])
	if k[0] >= 60 {
		d.amount = 0
	}
	d.under = 26 - 20*k[1]
	d.coef = 1 - math.Exp(-1/(k[2]/1000*d.fs/2.5))
}

func (d *Debreath) at(k int64) *breathFrame { return &d.fr[((k%128)+128)%128] }

func (d *Debreath) decide() {
	// the frame now leaving the delay
	c := d.n - breathLook - 1
	if c < 0 {
		return
	}
	noisy := func(k int64) bool {
		if k < 0 || k < d.n-127 || k >= d.n {
			return false
		}
		f := d.at(k)
		return !f.voiced && f.db > d.ref-55 && f.db > -72
	}
	d.target = 1
	if !noisy(c) || d.at(c).db > d.ref-d.under {
		return
	}
	a, b := c, c
	for a > c-60 && noisy(a-1) {
		a--
	}
	for b < d.n-1 && noisy(b+1) {
		b++
	}
	if b-a < 15 { // under 80 ms it is a consonant
		return
	}
	var hf, w float64
	for k := a; k <= b; k++ {
		e := math.Pow(10, d.at(k).db/10)
		hf += e * d.at(k).hf
		w += e
	}
	if hf/w > 0.72 {
		return // a long "s"
	}
	d.target = d.amount
}

func (d *Debreath) Process(l, r []float32) {
	for i := range l {
		x := float64(l[i]+r[i]) * 0.5
		d.det.Push(x)
		h := d.hp.Process(x + 1e-18)
		d.acc[0] += x * x
		d.acc[1] += h * h
		if d.cnt++; d.cnt == d.hop {
			d.cnt = 0
			e := d.acc[0]/float64(d.hop) + 1e-12
			*d.at(d.n) = breathFrame{db: 10 * math.Log10(e), hf: math.Min(1, d.acc[1]/float64(d.hop)/e)}
			// the detector's reading belongs to an earlier frame
			if k := d.n - int64(d.det.Centre/d.hop); k >= 0 {
				d.at(k).voiced = d.det.Hz > 0
				if f := d.at(k); f.voiced {
					if f.db > d.ref {
						d.ref += 0.2 * (f.db - d.ref)
					} else {
						d.ref += 0.002 * (f.db - d.ref)
					}
				}
			}
			d.n++
			d.acc = [2]float64{}
			d.decide()
		}
		d.gain += d.coef * (d.target - d.gain)
		y, z := d.delay.tick(l[i], r[i])
		if g := float32(d.gain); d.gain < 0.99999 {
			y, z = y*g, z*g
		}
		l[i], r[i] = y, z
	}
	d.gr = 20 * math.Log10(d.gain+1e-6)
}

func (d *Debreath) Latency() int               { return len(d.delay.l) }
func (d *Debreath) Tail() float64              { return 0.1 }
func (d *Debreath) Report() map[string]float64 { return map[string]float64{"gr": d.gr} }

// Deplosive takes the thump out of p and b sounds.
type Deplosive struct {
	fs     float64
	key    [3]float64
	set    bool
	hp     [2]Biquad
	low    Biquad
	low2   Biquad
	mid    Biquad
	fast   float64
	slow   float64
	body   float64
	hold   int
	amt    float64
	want   float64
	ratio  float64
	delay  *delay2
	gr     float64
	aFast  float64
	aSlow  float64
	upCoef float64
	dnCoef float64
}

// NewDeplosive builds the effect.
func NewDeplosive(fs float64) *Deplosive {
	c := func(ms float64) float64 { return 1 - math.Exp(-1/(ms/1000*fs)) }
	return &Deplosive{fs: fs, delay: newDelay2(int(fs * 0.012)), aFast: c(4), aSlow: c(250), upCoef: c(3), dnCoef: c(28)}
}

func (d *Deplosive) SetParams(p Params, _ float64) {
	k := [3]float64{p.Get("sensitivity", 0.5), p.Get("amount", 0.9), p.Get("freq", 160)}
	if d.set && k == d.key {
		return
	}
	d.key, d.set = k, true
	d.ratio = math.Pow(10, (12-14*k[0])/10)
	for c := range d.hp {
		d.hp[c].SetRBJ("hp", k[2], 0.7071, 0, d.fs)
	}
	d.low.SetRBJ("lp", 110, 0.7071, 0, d.fs)
	d.low2.SetRBJ("lp", 110, 0.7071, 0, d.fs)
	d.mid.SetRBJ("hp", 250, 0.7071, 0, d.fs)
}

func (d *Deplosive) Process(l, r []float32) {
	for i := range l {
		x := float64(l[i]+r[i])*0.5 + 1e-18
		lo, mi := d.low2.Process(d.low.Process(x)), d.mid.Process(x)
		d.fast += d.aFast * (lo*lo - d.fast)
		d.body += d.aFast * (mi*mi - d.body)
		if d.fast > 2e-5 && d.fast > d.ratio*d.body && d.fast > d.ratio*d.slow {
			d.hold = int(0.05 * d.fs)
		}
		d.slow += d.aSlow * (lo*lo - d.slow)
		if d.hold > 0 {
			d.hold--
			d.amt += d.upCoef * (d.key[1] - d.amt)
		} else {
			d.amt += d.dnCoef * (0 - d.amt)
			if d.amt < 1e-5 {
				d.amt = 0
			}
		}
		y, z := d.delay.tick(l[i], r[i])
		a, b := d.hp[0].Process(float64(y)+1e-18), d.hp[1].Process(float64(z)+1e-18)
		if d.amt > 0 {
			y, z = float32(float64(y)*(1-d.amt)+d.amt*a), float32(float64(z)*(1-d.amt)+d.amt*b)
		}
		l[i], r[i] = y, z
	}
	d.gr = 20 * math.Log10(1-math.Min(0.999, d.amt))
}

func (d *Deplosive) Latency() int               { return len(d.delay.l) }
func (d *Deplosive) Tail() float64              { return 0.1 }
func (d *Deplosive) Report() map[string]float64 { return map[string]float64{"gr": d.gr} }

// VoiceDenoise runs the RNNoise network on each channel.
type VoiceDenoise struct {
	fs         float64
	key        [2]float64
	st         [2]*rnnoise.State
	up         [2]*vocSRC
	down       [2]*vocSRC
	fifo       [2][]float32 // 48 kHz frame being filled
	fill       int
	out        [2]*ring32
	dry        *delay2
	lat        int
	amount     float32
	gate       float64
	g          float32
	voice      float64
	floorPower float64
	tmp        [2][]float32
}

type ring32 struct {
	b    []float32
	r, n int
}

func (q *ring32) put(x float32) {
	if q.n < len(q.b) {
		q.b[(q.r+q.n)%len(q.b)] = x
		q.n++
	}
}

func (q *ring32) get() float32 {
	if q.n == 0 {
		return 0
	}
	x := q.b[q.r]
	q.r = (q.r + 1) % len(q.b)
	q.n--
	return x
}

// vocSRC is a streaming windowed-sinc resampler.
type vocSRC struct {
	step float64 // input samples per output sample
	half int
	tab  []float32
	hist []float32
	pos  int
	t    float64 // position of the next output, relative to the newest input
}

const srcRes = 256

func newVocSRC(from, to float64) *vocSRC {
	cut := math.Min(1, to/from) * 0.96
	half := int(math.Ceil(20 / cut))
	s := &vocSRC{step: from / to, half: half, tab: make([]float32, half*srcRes+2), hist: make([]float32, 4*half)}
	for i := range s.tab {
		x := float64(i) / srcRes
		v := cut
		if x > 0 {
			v = math.Sin(math.Pi*x*cut) / (math.Pi * x)
		}
		if x < float64(half) {
			w := x / float64(half)
			s.tab[i] = float32(v * (0.42 + 0.5*math.Cos(math.Pi*w) + 0.08*math.Cos(2*math.Pi*w)))
		}
	}
	return s
}

// push adds a sample and calls emit for every output that is now complete.
func (s *vocSRC) push(x float32, emit func(float32)) {
	s.hist[s.pos] = x
	s.pos = (s.pos + 1) % len(s.hist)
	s.t--
	// output at age a = -t samples behind the newest needs a >= half
	for -s.t >= float64(s.half) {
		age := -s.t
		var acc float32
		k0 := int(math.Ceil(age - float64(s.half)))
		for k := k0; k < int(math.Floor(age))+s.half; k++ {
			d := math.Abs(float64(k)-age) * srcRes
			i := int(d)
			if i+1 >= len(s.tab) {
				continue
			}
			f := float32(d - float64(i))
			j := s.pos - 1 - k
			if j < 0 {
				j += len(s.hist)
			}
			acc += s.hist[j] * (s.tab[i]*(1-f) + s.tab[i+1]*f)
		}
		emit(acc)
		s.t += s.step
	}
}

// NewVoiceDenoise builds the effect.
func NewVoiceDenoise(fs float64) *VoiceDenoise {
	d := &VoiceDenoise{fs: fs, g: 1}
	src := fs != rnnoise.Rate
	d.lat = int(math.Ceil(2 * rnnoise.Frame * fs / rnnoise.Rate))
	for c := range d.st {
		d.st[c] = rnnoise.New()
		d.fifo[c] = make([]float32, rnnoise.Frame)
		d.tmp[c] = make([]float32, rnnoise.Frame)
		d.out[c] = &ring32{b: make([]float32, 8192)}
		if src {
			d.up[c], d.down[c] = newVocSRC(fs, rnnoise.Rate), newVocSRC(rnnoise.Rate, fs)
		}
	}
	pre := rnnoise.Frame
	if src {
		// both filters look half a kernel ahead
		d.lat += d.up[0].half + int(math.Ceil(float64(d.down[0].half)*fs/rnnoise.Rate)) + 8
		pre = d.lat - int(math.Round(rnnoise.Frame*fs/rnnoise.Rate))
	}
	for c := range d.out {
		for i := 0; i < pre; i++ {
			d.out[c].put(0)
		}
	}
	d.dry = newDelay2(d.lat)
	return d
}

func (d *VoiceDenoise) SetParams(p Params, _ float64) {
	d.key = [2]float64{p.Get("amount", 1), p.Get("gate", 0.2)}
	d.amount, d.gate = float32(d.key[0]), d.key[1]
}

func (d *VoiceDenoise) feed(a, b float32) {
	d.fifo[0][d.fill], d.fifo[1][d.fill] = a, b
	if d.fill++; d.fill < rnnoise.Frame {
		return
	}
	d.fill = 0
	same := true
	for i, v := range d.fifo[0] {
		if v != d.fifo[1][i] {
			same = false
			break
		}
	}
	copy(d.tmp[0], d.fifo[0])
	copy(d.tmp[1], d.fifo[1])
	d.voice = d.st[0].Process(d.tmp[0])
	if same {
		copy(d.tmp[1], d.tmp[0])
	} else {
		d.voice = math.Max(d.voice, d.st[1].Process(d.tmp[1]))
	}
	want := float32(1)
	// RNNoise can classify steady coloured hiss as speech. Track the
	// background power with a fast fall and a slow rise. Only gate quiet
	// frames close to that floor, so louder onsets reopen immediately.
	var power, roughness float64
	for i, l := range d.fifo[0] {
		r := d.fifo[1][i]
		power += float64(l*l + r*r)
		if i > 0 {
			dl, dr := l-d.fifo[0][i-1], r-d.fifo[1][i-1]
			roughness += float64(dl*dl + dr*dr)
		}
	}
	// A quiet sustained vowel has little high-frequency energy.
	hiss := roughness > 0.25*power
	power /= 2 * rnnoise.Frame
	if d.floorPower == 0 || power < d.floorPower {
		d.floorPower = power
	} else {
		d.floorPower += 0.002 * (power - d.floorPower)
	}
	quiet := hiss && power < d.gate*d.gate*0.01 && power < 2*d.floorPower
	if d.gate > 0 && (d.voice < d.gate || quiet) {
		want = 0
	}
	step := (want - d.g) / rnnoise.Frame
	if want < d.g {
		step /= 6 // close over 60 ms
	}
	g := d.g
	for i := range d.tmp[0] {
		g += step
		d.tmp[0][i] *= g
		d.tmp[1][i] *= g
	}
	d.g = g
	for c := range d.tmp {
		out := d.out[c]
		if d.down[c] == nil {
			for _, v := range d.tmp[c] {
				out.put(v)
			}
			continue
		}
		for _, v := range d.tmp[c] {
			d.down[c].push(v, out.put)
		}
	}
}

func (d *VoiceDenoise) Process(l, r []float32) {
	for i := range l {
		if d.up[0] == nil {
			d.feed(l[i], r[i])
		} else {
			// both channels resample in step, so pair them up again
			var a [8]float32
			n := 0
			d.up[0].push(l[i], func(x float32) {
				if n < len(a) {
					a[n] = x
					n++
				}
			})
			m := 0
			d.up[1].push(r[i], func(x float32) {
				if m < n {
					d.feed(a[m], x)
					m++
				}
			})
		}
		x, y := d.dry.tick(l[i], r[i])
		wl, wr := d.out[0].get(), d.out[1].get()
		l[i], r[i] = x+(wl-x)*d.amount, y+(wr-y)*d.amount
	}
}

func (d *VoiceDenoise) Latency() int               { return d.lat }
func (d *VoiceDenoise) Tail() float64              { return 0.1 }
func (d *VoiceDenoise) Report() map[string]float64 { return map[string]float64{"voice": d.voice} }

func init() {
	RegisterEffect("denoise", func(fs float64, _ uint64) Effect { return NewDenoise(fs) })
	RegisterEffect("voicedenoise", func(fs float64, _ uint64) Effect { return NewVoiceDenoise(fs) })
	RegisterEffect("dereverb", func(fs float64, _ uint64) Effect { return NewDereverb(fs) })
	RegisterEffect("dehum", func(fs float64, _ uint64) Effect { return &Dehum{fs: fs} })
	RegisterEffect("declick", func(fs float64, _ uint64) Effect { return NewDeclick(fs) })
	RegisterEffect("debreath", func(fs float64, _ uint64) Effect { return NewDebreath(fs) })
	RegisterEffect("deplosive", func(fs float64, _ uint64) Effect { return NewDeplosive(fs) })
}
