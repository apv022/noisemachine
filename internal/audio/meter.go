package audio

import (
	"math"
	"sort"
)

// LoudnessMeter measures BS.1770-4 loudness, EBU R128 range and true peak
// from a stream of blocks.
type LoudnessMeter struct {
	rate, ch int
	shelf    []biquad
	hp       []biquad
	weight   []float64
	hop      int // 100 ms
	acc      float64
	n        int
	sub      []float64 // power of each 100 ms
	frames   int
	tp       *TruePeak
	peak     float64
	sum      float64
}

// kWeight returns the two K-weighting stages for any sample rate.
func kWeight(fs float64) (shelf, hp biquad) {
	f0, g, q := 1681.974450955533, 3.999843853973347, 0.7071752369554196
	k := math.Tan(math.Pi * f0 / fs)
	vh := math.Pow(10, g/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + k/q + k*k
	shelf = biquad{b0: (vh + vb*k/q + k*k) / a0, b1: 2 * (k*k - vh) / a0, b2: (vh - vb*k/q + k*k) / a0,
		a1: 2 * (k*k - 1) / a0, a2: (1 - k/q + k*k) / a0}
	f0, q = 38.13547087602444, 0.5003270373238773
	k = math.Tan(math.Pi * f0 / fs)
	a0 = 1 + k/q + k*k
	// The standard's high pass has an unscaled 1, -2, 1 numerator.
	hp = biquad{b0: 1, b1: -2, b2: 1, a1: 2 * (k*k - 1) / a0, a2: (1 - k/q + k*k) / a0}
	return
}

// NewLoudnessMeter returns a meter for a stream.
func NewLoudnessMeter(rate, channels int) *LoudnessMeter {
	m := &LoudnessMeter{rate: rate, ch: channels, hop: max(1, int(math.Round(float64(rate)/10))), tp: NewTruePeak(channels)}
	for c := 0; c < channels; c++ {
		s, h := kWeight(float64(rate))
		m.shelf, m.hp = append(m.shelf, s), append(m.hp, h)
		w := 1.0
		if channels >= 6 && c == 3 {
			w = 0 // LFE
		} else if channels >= 5 && c >= 3 {
			w = 1.41
		}
		m.weight = append(m.weight, w)
	}
	return m
}

// Write adds one planar block.
func (m *LoudnessMeter) Write(ch [][]float32) {
	if len(ch) == 0 {
		return
	}
	m.tp.Write(ch)
	total := len(ch[0])
	for at := 0; at < total; {
		n := min(total-at, m.hop-m.n)
		for c := 0; c < m.ch && c < len(ch); c++ {
			s, h := &m.shelf[c], &m.hp[c]
			var p, raw float64
			for _, v := range ch[c][at : at+n] {
				x := float64(v)
				if a := math.Abs(x); a > m.peak {
					m.peak = a
				}
				raw += x * x
				y := h.process(s.process(x))
				p += y * y
			}
			m.sum += raw
			m.acc += p * m.weight[c]
		}
		m.n += n
		at += n
		if m.n == m.hop {
			m.sub = append(m.sub, m.acc/float64(m.hop))
			m.acc, m.n = 0, 0
		}
	}
	m.frames += total
}

func lufs(p float64) float64 { return -0.691 + 10*math.Log10(p+1e-20) }

// windows returns the mean power of every window of n sub-blocks.
func (m *LoudnessMeter) windows(n int) []float64 {
	if len(m.sub) < n {
		return nil
	}
	out := make([]float64, 0, len(m.sub)-n+1)
	for i := n; i <= len(m.sub); i++ {
		var s float64
		for _, v := range m.sub[i-n : i] {
			s += v
		}
		out = append(out, s/float64(n))
	}
	return out
}

func (m *LoudnessMeter) blocks() []float64 {
	if w := m.windows(4); w != nil {
		return w
	}
	// Shorter than one gating block: measure what there is.
	if m.frames == 0 {
		return nil
	}
	s := m.acc
	for _, v := range m.sub {
		s += v * float64(m.hop)
	}
	return []float64{s / float64(m.frames)}
}

// gated averages the blocks above an absolute and then a relative gate.
func gated(blocks []float64, rel float64) (mean float64, kept []float64) {
	pass := func(th float64) (float64, []float64) {
		var s float64
		var k []float64
		for _, p := range blocks {
			if l := lufs(p); l > -70 && l > th {
				s += p
				k = append(k, p)
			}
		}
		if len(k) == 0 {
			return 0, nil
		}
		return s / float64(len(k)), k
	}
	a, k := pass(-70)
	if k == nil {
		return 0, nil
	}
	return pass(lufs(a) + rel)
}

// Integrated loudness in LUFS (-70 if silent).
func (m *LoudnessMeter) Integrated() float64 { return integrated(m.blocks()) }

func integrated(blocks []float64) float64 {
	p, k := gated(blocks, -10)
	if k == nil {
		return -70
	}
	return lufs(p)
}

// AlbumLoudness gates several meters together as one programme.
func AlbumLoudness(ms []*LoudnessMeter) float64 {
	var all []float64
	for _, m := range ms {
		all = append(all, m.blocks()...)
	}
	return integrated(all)
}

func maxLUFS(xs []float64) float64 {
	best := 0.0
	for _, x := range xs {
		best = max(best, x)
	}
	return max(-70, lufs(best))
}

// Momentary returns the loudest 400 ms in LUFS.
func (m *LoudnessMeter) Momentary() float64 { return maxLUFS(m.blocks()) }

// ShortTerm returns the loudest 3 s in LUFS.
func (m *LoudnessMeter) ShortTerm() float64 {
	if w := m.windows(30); w != nil {
		return maxLUFS(w)
	}
	return maxLUFS(m.blocks())
}

// Range returns the loudness range (EBU Tech 3342) in LU.
func (m *LoudnessMeter) Range() float64 {
	_, k := gated(m.windows(30), -20)
	if len(k) < 2 {
		return 0
	}
	sort.Float64s(k)
	at := func(q float64) float64 { return lufs(k[int(math.Round(q*float64(len(k)-1)))]) }
	return at(.95) - at(.10)
}

// TruePeak returns the highest inter-sample level, linear.
func (m *LoudnessMeter) TruePeak() float64 { return max(m.tp.Peak(), m.peak) }

// Peak returns the highest sample, linear.
func (m *LoudnessMeter) Peak() float64 { return m.peak }

// Frames seen so far.
func (m *LoudnessMeter) Frames() int { return m.frames }

// RMS level, linear.
func (m *LoudnessMeter) RMS() float64 {
	if m.frames == 0 {
		return 0
	}
	return math.Sqrt(m.sum / float64(m.frames*m.ch))
}

const (
	tpOver = 4
	tpTaps = 32 // per phase
)

var tpKernel, tpBound = func() (k [tpOver][tpTaps]float32, bound float64) {
	for p := range k {
		var sum float64
		var row [tpTaps]float64
		for i := range row {
			x := float64(i-tpTaps/2+1) - float64(p)/tpOver
			row[i] = sinc(x) * kaiser(x/(tpTaps/2), 7)
			sum += row[i]
		}
		var l1 float64
		for i := range row {
			k[p][i] = float32(row[i] / sum)
			l1 += math.Abs(row[i] / sum)
		}
		bound = max(bound, l1)
	}
	return
}()

func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	return math.Sin(math.Pi*x) / (math.Pi * x)
}

// kaiser window, x from -1 to 1.
func kaiser(x, beta float64) float64 {
	if x < -1 || x > 1 {
		return 0
	}
	return bessel0(beta*math.Sqrt(1-x*x)) / bessel0(beta)
}

func bessel0(x float64) float64 {
	s, t := 1.0, 1.0
	for k := 1.0; k < 200; k++ {
		t *= x / 2 / k
		s += t * t
		if t*t < s*1e-18 {
			break
		}
	}
	return s
}

// interSample returns the highest of the three points between w[tpTaps/2-1]
// and the sample after it.
func interSample(w []float32) float32 {
	w = w[:tpTaps]
	var best float32
	for p := 1; p < tpOver; p++ {
		k := &tpKernel[p]
		var a, b, c, d float32
		for i := 0; i < tpTaps; i += 4 {
			a += w[i] * k[i]
			b += w[i+1] * k[i+1]
			c += w[i+2] * k[i+2]
			d += w[i+3] * k[i+3]
		}
		s := a + b + c + d
		if s < 0 {
			s = -s
		}
		best = max(best, s)
	}
	return best
}

// TruePeak finds the highest level between samples with a 4x polyphase filter.
type TruePeak struct {
	hist [][]float32
	peak float32
}

// NewTruePeak returns a detector.
func NewTruePeak(channels int) *TruePeak {
	t := &TruePeak{hist: make([][]float32, channels)}
	for c := range t.hist {
		t.hist[c] = make([]float32, tpTaps-1, 4096)
	}
	return t
}

// Write adds one planar block.
func (t *TruePeak) Write(ch [][]float32) {
	const step = 32
	for c := range t.hist {
		if c >= len(ch) {
			break
		}
		h := append(t.hist[c], ch[c]...)
		n := len(h) - tpTaps + 1
		for i := 0; i < n; i += step {
			e := min(n, i+step)
			var m float32
			for _, v := range h[i : e+tpTaps-1] {
				if v < 0 {
					v = -v
				}
				m = max(m, v)
			}
			if m*float32(tpBound) <= t.peak {
				continue // nothing here can beat the peak so far
			}
			t.peak = max(t.peak, m)
			for j := i; j < e; j++ {
				t.peak = max(t.peak, interSample(h[j:j+tpTaps]))
			}
		}
		k := copy(h, h[len(h)-tpTaps+1:])
		t.hist[c] = h[:k]
	}
}

// Peak so far, linear. Pending samples at the end are included.
func (t *TruePeak) Peak() float64 {
	z := make([][]float32, len(t.hist))
	q := &TruePeak{peak: t.peak, hist: make([][]float32, len(t.hist))}
	for c := range z {
		z[c] = make([]float32, tpTaps)
		q.hist[c] = append([]float32{}, t.hist[c]...)
	}
	q.Write(z)
	return float64(q.peak)
}

// ReserveFrames preallocates the 100 ms history for a bounded audio stream.
func (m *LoudnessMeter) ReserveFrames(frames int) {
	if cap(m.sub) < frames/m.hop+1 {
		history := make([]float64, len(m.sub), frames/m.hop+1)
		copy(history, m.sub)
		m.sub = history
	}
}

// Recent returns momentary and short-term loudness at the last complete hop.
func (m *LoudnessMeter) Recent() (float64, float64) {
	recent := func(n int) float64 {
		n = min(n, len(m.sub))
		if n == 0 {
			return -160
		}
		var sum float64
		for _, p := range m.sub[len(m.sub)-n:] {
			sum += p
		}
		return max(-160, lufs(sum/float64(n)))
	}
	return recent(4), recent(30)
}
