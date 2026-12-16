package audio

import "math"

// Resample converts buf to rate using a windowed-sinc interpolator
// (Blackman window, 32 zero crossings, cutoff below the lower Nyquist).
func Resample(buf *Buffer, rate int) *Buffer {
	if buf.SampleRate == rate || buf.Frames() == 0 {
		return buf
	}
	out := &Buffer{SampleRate: rate, Channels: make([][]float32, len(buf.Channels))}
	for c, ch := range buf.Channels {
		out.Channels[c] = ResampleSlice(ch, buf.SampleRate, rate)
	}
	return out
}

// ResampleSlice resamples one channel.
func ResampleSlice(in []float32, from, to int) []float32 {
	if from == to {
		o := make([]float32, len(in))
		copy(o, in)
		return o
	}
	ratio := float64(to) / float64(from)
	n := int(math.Ceil(float64(len(in)) * ratio))
	out := make([]float32, n)
	const zc = 16 // zero crossings on each side
	cutoff := 1.0
	if ratio < 1 {
		cutoff = ratio
	}
	cutoff *= 0.97
	half := float64(zc) / cutoff
	// Precompute a fine table of the windowed sinc.
	const res = 512
	tableLen := int(half*res) + 2
	table := make([]float64, tableLen)
	for i := range table {
		x := float64(i) / res
		if x > half {
			break
		}
		var s float64
		if x == 0 {
			s = 1
		} else {
			px := math.Pi * x * cutoff
			s = math.Sin(px) / px
		}
		w := 0.42 + 0.5*math.Cos(math.Pi*x/half) + 0.08*math.Cos(2*math.Pi*x/half)
		table[i] = s * w * cutoff
	}
	look := func(d float64) float64 {
		d = math.Abs(d) * res
		i := int(d)
		if i+1 >= tableLen {
			return 0
		}
		f := d - float64(i)
		return table[i]*(1-f) + table[i+1]*f
	}
	for j := 0; j < n; j++ {
		t := float64(j) / ratio
		center := int(math.Floor(t))
		lo := center - int(half) - 1
		hi := center + int(half) + 1
		if lo < 0 {
			lo = 0
		}
		if hi >= len(in) {
			hi = len(in) - 1
		}
		var acc float64
		for k := lo; k <= hi; k++ {
			acc += float64(in[k]) * look(t-float64(k))
		}
		out[j] = float32(acc)
	}
	return out
}

// Stats summarises the level of a buffer.
type Stats struct {
	PeakDBFS      float64 `json:"peakDbfs"`
	TruePeakDBFS  float64 `json:"truePeakDbfs"`
	RMSDBFS       float64 `json:"rmsDbfs"`
	LUFS          float64 `json:"lufsIntegrated"`
	ClippedFrames int     `json:"clippedFrames"`
	Channels      int     `json:"channels"`
	Frames        int     `json:"frames"`
	DurationSec   float64 `json:"durationSec"`
	SilentChannel []int   `json:"silentChannels,omitempty"`
}

// DB converts linear amplitude to dB (floored at -160).
func DB(x float64) float64 {
	if x <= 1e-8 {
		return -160
	}
	return 20 * math.Log10(x)
}

// Analyze computes peak, approximate true peak (4x linear-phase oversample),
// RMS and BS.1770 integrated loudness.
func Analyze(b *Buffer) Stats {
	st := Stats{Channels: len(b.Channels), Frames: b.Frames(), DurationSec: b.Duration()}
	var peak, sum float64
	for c, ch := range b.Channels {
		var chPeak float64
		for _, v := range ch {
			a := math.Abs(float64(v))
			if a > chPeak {
				chPeak = a
			}
			sum += float64(v) * float64(v)
		}
		if chPeak > peak {
			peak = chPeak
		}
		if chPeak < 1e-6 && len(ch) > 0 {
			st.SilentChannel = append(st.SilentChannel, c)
		}
	}
	for i := 0; i < b.Frames(); i++ {
		for _, ch := range b.Channels {
			if math.Abs(float64(ch[i])) >= 0.99999 {
				st.ClippedFrames++
				break
			}
		}
	}
	st.PeakDBFS = DB(peak)
	n := float64(b.Frames() * len(b.Channels))
	if n > 0 {
		st.RMSDBFS = DB(math.Sqrt(sum / n))
	} else {
		st.RMSDBFS = -160
	}
	st.TruePeakDBFS = DB(truePeak(b))
	st.LUFS = Loudness(b)
	return st
}

func truePeak(b *Buffer) float64 {
	// 4x oversampling with a short windowed-sinc kernel.
	const os = 4
	const taps = 12
	var kern [os][2 * taps]float64
	for p := 0; p < os; p++ {
		frac := float64(p) / os
		for k := -taps; k < taps; k++ {
			x := float64(k) - frac
			var s float64
			if x == 0 {
				s = 1
			} else {
				s = math.Sin(math.Pi*x) / (math.Pi * x)
			}
			w := 0.5 + 0.5*math.Cos(math.Pi*x/float64(taps))
			kern[p][k+taps] = s * w
		}
	}
	var peak float64
	for _, ch := range b.Channels {
		n := len(ch)
		for i := 0; i < n; i++ {
			a := math.Abs(float64(ch[i]))
			if a > peak {
				peak = a
			}
			if a < peak*0.5 { // cheap skip: true peak cannot exceed ~2x neighbours here
				continue
			}
			for p := 1; p < os; p++ {
				var acc float64
				for k := -taps; k < taps; k++ {
					j := i - k
					if j < 0 || j >= n {
						continue
					}
					acc += float64(ch[j]) * kern[p][k+taps]
				}
				if math.Abs(acc) > peak {
					peak = math.Abs(acc)
				}
			}
		}
	}
	return peak
}

type biquad struct{ b0, b1, b2, a1, a2, z1, z2 float64 }

func (q *biquad) process(x float64) float64 {
	y := q.b0*x + q.z1
	q.z1 = q.b1*x - q.a1*y + q.z2
	q.z2 = q.b2*x - q.a2*y
	return y
}

// Loudness returns BS.1770-4 integrated loudness in LUFS (-70 if silent).
func Loudness(b *Buffer) float64 {
	fs := float64(b.SampleRate)
	if fs == 0 || b.Frames() == 0 {
		return -70
	}
	// K-weighting: high shelf then high pass (coefficients derived for any fs).
	shelf := func() biquad {
		f0, g, q := 1681.974450955533, 3.999843853973347, 0.7071752369554196
		k := math.Tan(math.Pi * f0 / fs)
		vh := math.Pow(10, g/20)
		vb := math.Pow(vh, 0.4996667741545416)
		a0 := 1 + k/q + k*k
		return biquad{b0: (vh + vb*k/q + k*k) / a0, b1: 2 * (k*k - vh) / a0, b2: (vh - vb*k/q + k*k) / a0,
			a1: 2 * (k*k - 1) / a0, a2: (1 - k/q + k*k) / a0}
	}
	hp := func() biquad {
		f0, q := 38.13547087602444, 0.5003270373238773
		k := math.Tan(math.Pi * f0 / fs)
		a0 := 1 + k/q + k*k
		return biquad{b0: 1 / a0, b1: -2 / a0, b2: 1 / a0, a1: 2 * (k*k - 1) / a0, a2: (1 - k/q + k*k) / a0}
	}
	block := int(0.4 * fs)
	step := int(0.1 * fs)
	nb := (b.Frames()-block)/step + 1
	if nb < 1 {
		nb = 1
	}
	power := make([]float64, nb)
	for _, ch := range b.Channels {
		s, h := shelf(), hp()
		w := make([]float64, len(ch))
		for i, v := range ch {
			w[i] = h.process(s.process(float64(v)))
			w[i] *= w[i]
		}
		// prefix sums
		ps := make([]float64, len(w)+1)
		for i, v := range w {
			ps[i+1] = ps[i] + v
		}
		for j := 0; j < nb; j++ {
			a := j * step
			e := a + block
			if e > len(w) {
				e = len(w)
			}
			if e > a {
				power[j] += (ps[e] - ps[a]) / float64(e-a)
			}
		}
	}
	lk := func(p float64) float64 { return -0.691 + 10*math.Log10(p+1e-20) }
	var sum float64
	cnt := 0
	for _, p := range power {
		if lk(p) > -70 {
			sum += p
			cnt++
		}
	}
	if cnt == 0 {
		return -70
	}
	rel := lk(sum/float64(cnt)) - 10
	sum, cnt = 0, 0
	for _, p := range power {
		if lk(p) > -70 && lk(p) > rel {
			sum += p
			cnt++
		}
	}
	if cnt == 0 {
		return -70
	}
	return math.Round(lk(sum/float64(cnt))*100) / 100
}
