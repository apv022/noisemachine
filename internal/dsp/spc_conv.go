package dsp

import (
	"math"

	"github.com/apv022/noisemachine/internal/audio"
)

// Zero-latency convolution: the first 64 taps run directly, the rest in
// frequency-domain partitions of 64, 512 and 4096 samples. The two larger
// stages start two blocks late so their work can be spread evenly over time.

const spcHead = 64

type spcStage struct {
	n, off, parts int
	delayed       bool
	fft           *spcFFT
	hr, hi        [2][]float32 // parts*(n+1)
	xr, xi        [2][]float32 // ring of input spectra
	head          int
	in            [2][]float32 // previous and current block
	out, next     [2][]float32
	ar, ai        [2][]float32 // accumulators
	tmp           []float32
	done          int
	running       bool
}

var spcPlans = map[int]*spcFFT{64: newSpcFFT(64), 512: newSpcFFT(512), 4096: newSpcFFT(4096), 1024: newSpcFFT(1024), 2048: newSpcFFT(2048)}

func newSpcStage(n, off, end int, delayed bool) *spcStage {
	s := &spcStage{n: n, off: off, delayed: delayed, fft: spcPlans[n]}
	s.parts = (end - off + n - 1) / n
	for c := 0; c < 2; c++ {
		s.hr[c], s.hi[c] = make([]float32, s.parts*(n+1)), make([]float32, s.parts*(n+1))
		s.xr[c], s.xi[c] = make([]float32, s.parts*(n+1)), make([]float32, s.parts*(n+1))
		s.in[c] = make([]float32, 2*n)
		s.out[c], s.next[c] = make([]float32, n), make([]float32, n)
		s.ar[c], s.ai[c] = make([]float32, n+1), make([]float32, n+1)
	}
	s.tmp = make([]float32, 2*n)
	return s
}

// load computes the spectrum of one partition from up to n impulse samples.
func (s *spcStage) load(ch, part int, h []float32) {
	clear(s.tmp)
	copy(s.tmp, h[:min(len(h), s.n)])
	k := s.n + 1
	s.fft.real(s.tmp, s.hr[ch][part*k:(part+1)*k], s.hi[ch][part*k:(part+1)*k])
}

func (s *spcStage) units() int { return 2 * (s.parts + 2) }

// unit runs one slice of the block's work: transform, one partition, or inverse.
func (s *spcStage) unit(u int, dst *[2][]float32) {
	c, k := u&1, s.n+1
	switch p := u/2 - 1; {
	case p < 0:
		s.fft.real(s.in[c], s.xr[c][s.head*k:(s.head+1)*k], s.xi[c][s.head*k:(s.head+1)*k])
		clear(s.ar[c])
		clear(s.ai[c])
	case p < s.parts:
		x := s.head - p
		if x < 0 {
			x += s.parts
		}
		spcMulAdd(s.ar[c], s.ai[c], s.xr[c][x*k:(x+1)*k], s.xi[c][x*k:(x+1)*k], s.hr[c][p*k:(p+1)*k], s.hi[c][p*k:(p+1)*k])
	default:
		s.fft.inverse(s.ar[c], s.ai[c], s.tmp)
		copy(dst[c], s.tmp[s.n:])
	}
}

func spcMulAdd(ar, ai, xr, xi, hr, hi []float32) {
	n := len(ar)
	ai, xr, xi, hr, hi = ai[:n], xr[:n], xi[:n], hr[:n], hi[:n]
	i := 0
	for ; i+1 < n; i += 2 {
		a, b, c, d := xr[i], xi[i], hr[i], hi[i]
		ar[i] += a*c - b*d
		ai[i] += a*d + b*c
		a, b, c, d = xr[i+1], xi[i+1], hr[i+1], hi[i+1]
		ar[i+1] += a*c - b*d
		ai[i+1] += a*d + b*c
	}
	for ; i < n; i++ {
		ar[i] += xr[i]*hr[i] - xi[i]*hi[i]
		ai[i] += xr[i]*hi[i] + xi[i]*hr[i]
	}
}

// boundary is called when pos has filled a block.
func (s *spcStage) boundary() {
	s.head++
	if s.head >= s.parts {
		s.head = 0
	}
	n := s.units()
	if !s.delayed {
		for u := 0; u < n; u++ {
			s.unit(u, &s.out)
		}
	} else {
		s.out, s.next = s.next, s.out
		// both transforms must see this block before the input buffer moves
		s.unit(0, &s.next)
		s.unit(1, &s.next)
		s.done, s.running = 2, true
	}
	for c := 0; c < 2; c++ {
		copy(s.in[c][:s.n], s.in[c][s.n:])
	}
}

// work keeps a delayed job on schedule: finished when frac reaches 1.
func (s *spcStage) work(pos int) {
	if !s.running {
		return
	}
	n := s.units()
	for goal := 2 + (n-2)*pos/s.n; s.done < goal; s.done++ {
		s.unit(s.done, &s.next)
	}
	if s.done >= n {
		s.running = false
	}
}

// spcConvCore convolves a stereo signal with one stereo impulse.
type spcConvCore struct {
	n      int
	head   [2][spcHead]float32 // reversed
	stages []*spcStage
	pos    int
	// loading state
	src     func(ch, from int, dst []float32)
	jobs    int
	jobDone int
	scratch []float32
}

func newSpcConvCore(n int, src func(ch, from int, dst []float32)) *spcConvCore {
	c := &spcConvCore{n: n, src: src}
	c.stages = append(c.stages, newSpcStage(64, 64, max(65, min(n, 1024)), false))
	if n > 1024 {
		c.stages = append(c.stages, newSpcStage(512, 1024, min(n, 8192), true))
	}
	if n > 8192 {
		c.stages = append(c.stages, newSpcStage(4096, 8192, n, true))
	}
	c.jobs = 1
	big := 64
	for _, s := range c.stages {
		c.jobs += s.parts
		big = max(big, s.n)
	}
	c.scratch = make([]float32, big)
	return c
}

// loadStep transforms one more partition of the impulse; true when complete.
func (c *spcConvCore) loadStep() bool {
	if c.jobDone >= c.jobs {
		return true
	}
	j := c.jobDone
	c.jobDone++
	fill := func(ch, from, n int) []float32 {
		d := c.scratch[:n]
		clear(d)
		if from < c.n {
			c.src(ch, from, d[:min(n, c.n-from)])
		}
		return d
	}
	if j == 0 {
		for ch := 0; ch < 2; ch++ {
			for i, v := range fill(ch, 0, spcHead) {
				c.head[ch][spcHead-1-i] = v
			}
		}
		return c.jobDone >= c.jobs
	}
	j--
	for _, s := range c.stages {
		if j < s.parts {
			for ch := 0; ch < 2; ch++ {
				s.load(ch, j, fill(ch, s.off+j*s.n, s.n))
			}
			break
		}
		j -= s.parts
	}
	return c.jobDone >= c.jobs
}

// process convolves l and r into ol and or.
func (c *spcConvCore) process(l, r, ol, or []float32) {
	in := [2][]float32{l, r}
	out := [2][]float32{ol, or}
	a := c.stages[0]
	for i := 0; i < len(l); {
		p := c.pos & 63
		m := min(len(l)-i, 64-p)
		for ch := 0; ch < 2; ch++ {
			x, y := in[ch][i:i+m], out[ch][i:i+m]
			for _, s := range c.stages {
				q := c.pos & (s.n - 1)
				copy(s.in[ch][s.n+q:s.n+q+m], x)
			}
			hist, h := a.in[ch], &c.head[ch]
			ao := a.out[ch][p : p+m]
			for k := range y {
				w := hist[p+k+1 : p+k+1+spcHead : p+k+1+spcHead]
				var s0, s1, s2, s3 float32
				for t := 0; t < spcHead; t += 4 {
					s0 += h[t] * w[t]
					s1 += h[t+1] * w[t+1]
					s2 += h[t+2] * w[t+2]
					s3 += h[t+3] * w[t+3]
				}
				y[k] = s0 + s1 + s2 + s3 + ao[k]
			}
			for _, s := range c.stages[1:] {
				q := c.pos & (s.n - 1)
				so := s.out[ch][q : q+m]
				for k := range y {
					y[k] += so[k]
				}
			}
		}
		c.pos += m
		i += m
		if c.pos&63 == 0 {
			for _, s := range c.stages {
				if s.delayed {
					q := c.pos & (s.n - 1)
					if q == 0 {
						q = s.n
					}
					s.work(q)
				}
				if c.pos&(s.n-1) == 0 {
					s.boundary()
				}
			}
			c.pos &= 1<<20 - 1
		}
	}
}

// spcConvolver swaps impulses without a gap: a new one is prepared a little per
// block, then crossfaded in.
type spcConvolver struct {
	cur, nxt *spcConvCore
	ready    bool
	fade     int
	fadeLen  int
	bl, br   [64]float32
}

// set loads an impulse of n samples. now builds it at once (before playback).
func (v *spcConvolver) set(n int, src func(ch, from int, dst []float32), now bool, fs float64) {
	v.fadeLen = int(fs * 0.03)
	c := newSpcConvCore(max(1, n), src)
	if now || v.cur == nil {
		for !c.loadStep() {
		}
		v.cur, v.nxt = c, nil
		return
	}
	v.nxt, v.ready, v.fade = c, false, 0
}

func (v *spcConvolver) busy() bool { return v.nxt != nil }

func (v *spcConvolver) process(l, r, ol, or []float32) {
	for len(l) > 64 {
		v.process(l[:64], r[:64], ol[:64], or[:64])
		l, r, ol, or = l[64:], r[64:], ol[64:], or[64:]
	}
	if v.cur == nil {
		clear(ol)
		clear(or)
		return
	}
	if v.nxt != nil && !v.ready {
		for i := 0; i < 1+len(l)/32 && !v.ready; i++ {
			v.ready = v.nxt.loadStep()
		}
	}
	v.cur.process(l, r, ol, or)
	if v.nxt == nil || !v.ready {
		return
	}
	n := len(l)
	v.nxt.process(l, r, v.bl[:n], v.br[:n])
	// let the new impulse fill for its own length of history before the swap
	for i := 0; i < n; i++ {
		g := float32(v.fade) / float32(v.fadeLen)
		ol[i] += (v.bl[i] - ol[i]) * g
		or[i] += (v.br[i] - or[i]) * g
		if v.fade < v.fadeLen {
			v.fade++
		}
	}
	if v.fade >= v.fadeLen {
		v.cur, v.nxt = v.nxt, nil
	}
}

// ---- Convolution effect ----

// spcConvFX is the convolution reverb.
type spcConvFX struct {
	fs       float64
	user     *spcImpulse
	ir       *spcImpulse
	conv     spcConvolver
	p        spcConvP
	set      bool
	wantIR   bool
	pre      [2]*spcLine
	preLen   spcRamp
	hp, lp   [2]Biquad
	level    spcRamp
	width    float32
	tl, tr   [64]float32
	lenSec   float64
	hpOn     bool
	lpOn     bool
	oldShape spcIRShape
}

type spcConvP struct{ ir, predelay, length, decay, size, reverse, lowcut, highcut, width, level float64 }

type spcIRShape struct{ ir, length, decay, size, reverse float64 }

func newSpcConvFX(fs float64) *spcConvFX {
	return &spcConvFX{fs: fs, pre: [2]*spcLine{newSpcLine(int(fs * 0.52)), newSpcLine(int(fs * 0.52))}}
}

func (e *spcConvFX) SetAssets(au map[string]*audio.Buffer, _ map[string][]byte) error {
	b := au["ir"]
	if b == nil || b.Frames() == 0 {
		return nil
	}
	e.user = spcImpulseFrom(b, int(e.fs*12))
	return nil
}

func (e *spcConvFX) SetParams(p Params, _ float64) {
	np := spcConvP{p.Get("ir", 5), p.Get("predelay", 0), p.Get("length", 1), p.Get("decay", 1), p.Get("size", 1),
		p.Get("reverse", 0), p.Get("lowcut", 20), p.Get("highcut", 20000), p.Get("width", 1), p.Get("level", 0)}
	if e.set && np == e.p {
		return
	}
	first := !e.set
	e.p, e.set = np, true
	e.preLen.to(1+np.predelay/1000*e.fs, 60, e.fs)
	e.level.to(DBToGain(np.level), 20, e.fs)
	e.width = float32(np.width)
	e.hpOn, e.lpOn = np.lowcut > 21, np.highcut < 19900
	for c := 0; c < 2; c++ {
		e.hp[c].SetRBJ("hp", np.lowcut, 0.7071, 0, e.fs)
		e.lp[c].SetRBJ("lp", np.highcut, 0.7071, 0, e.fs)
	}
	sh := spcIRShape{np.ir, np.length, np.decay, np.size, np.reverse}
	if first || sh != e.oldShape {
		e.oldShape = sh
		e.rebuild(first)
	}
}

func (e *spcConvFX) rebuild(now bool) {
	if e.conv.busy() { // finish the running swap first
		e.wantIR = true
		return
	}
	e.wantIR = false
	ir := e.user
	if ir == nil {
		ir = spcBuiltinIR(int(e.p.ir), e.fs)
	}
	e.ir = ir
	n, src := ir.shaped(e.p.size, e.p.length, e.p.decay, e.p.reverse >= 0.5, e.fs)
	e.lenSec = float64(n) / e.fs
	e.conv.set(n, src, now, e.fs)
}

func (e *spcConvFX) Process(l, r []float32) {
	for len(l) > 64 {
		e.Process(l[:64], r[:64])
		l, r = l[64:], r[64:]
	}
	if e.wantIR && !e.conv.busy() {
		e.rebuild(false)
	}
	n := len(l)
	for i := 0; i < n; i++ {
		t := float32(e.preLen.next())
		xl, xr := l[i], r[i]
		e.pre[0].write(xl)
		e.pre[1].write(xr)
		if t > 1.0001 {
			xl, xr = e.pre[0].lin(t), e.pre[1].lin(t)
		}
		e.tl[i], e.tr[i] = xl, xr
	}
	e.conv.process(e.tl[:n], e.tr[:n], l, r)
	for c, ch := range [2][]float32{l, r} {
		if e.hpOn {
			for i, x := range ch {
				ch[i] = float32(e.hp[c].Process(float64(x) + spcTiny))
			}
		}
		if e.lpOn {
			for i, x := range ch {
				ch[i] = float32(e.lp[c].Process(float64(x) + spcTiny))
			}
		}
	}
	for i := range l {
		g := float32(e.level.next())
		a, b := spcWidth(l[i], r[i], e.width)
		l[i], r[i] = a*g, b*g
	}
}

func (e *spcConvFX) Tail() float64 { return e.lenSec + e.p.predelay/1000 + 0.05 }
func (e *spcConvFX) WetOnly()      {}

// Latency is zero. Declaring it makes the engine prepare a fresh copy off the
// audio thread when a control changes, which fills the impulse cache early.
func (e *spcConvFX) Latency() int { return 0 }

func init() {
	RegisterEffect("convolution", func(fs float64, _ uint64) Effect { return newSpcConvFX(fs) })
}

// shaped returns the length and a reader for a stretched, trimmed, re-enveloped
// impulse. length is the kept fraction, decay scales the fall time.
func (ir *spcImpulse) shaped(size, length, decay float64, reverse bool, fs float64) (int, func(ch, from int, dst []float32)) {
	src := float64(len(ir.l))
	total := int(math.Max(1, src*size*length))
	total = min(total, int(12*fs))
	step := 1 / size
	// extra exponential so the measured decay time scales by the decay control
	k := 0.0
	if decay < 0.999 || decay > 1.001 {
		k = 6.9078 / (ir.rt * size * fs) * (1/decay - 1)
	}
	fade := min(total/4, int(0.02*fs)) + 1
	norm := ir.gain / math.Sqrt(size)
	return total, func(ch, from int, dst []float32) {
		x := ir.l
		if ch == 1 {
			x = ir.r
		}
		g, gk := norm, 1.0
		if k != 0 {
			at := from
			if reverse {
				at = total - 1 - from
				gk = math.Exp(k)
			} else {
				gk = math.Exp(-k)
			}
			g = norm * math.Exp(-k*float64(at))
		}
		for i := range dst {
			n := from + i
			if reverse {
				n = total - 1 - n
			}
			w := g
			if (length < 0.999 || reverse) && n > total-fade {
				w *= float64(total-n) / float64(fade)
			}
			var v float64
			if step == 1 {
				if n < len(x) {
					v = float64(x[n])
				}
			} else {
				f := float64(n) * step
				j := int(f)
				if j+1 < len(x) {
					v = float64(x[j]) + (float64(x[j+1])-float64(x[j]))*(f-float64(j))
				}
			}
			dst[i] = float32(v * w)
			g *= gk
		}
	}
}
