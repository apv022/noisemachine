package audio

import "math"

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
	LRA           float64 `json:"loudnessRange"` // LU
	MaxMomentary  float64 `json:"lufsMomentaryMax"`
	MaxShortTerm  float64 `json:"lufsShortTermMax"`
}

// DB converts linear amplitude to dB (floored at -160).
func DB(x float64) float64 {
	if x <= 1e-8 {
		return -160
	}
	return 20 * math.Log10(x)
}

// Analyze computes peak, true peak, RMS, BS.1770 loudness and loudness range.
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
	st.TruePeakDBFS, st.LUFS, st.MaxMomentary, st.MaxShortTerm = -160, -70, -70, -70
	if b.SampleRate > 0 && b.Frames() > 0 {
		m := measure(b)
		r := func(x float64) float64 { return math.Round(x*100) / 100 }
		st.TruePeakDBFS = DB(m.TruePeak())
		st.LUFS, st.LRA, st.MaxMomentary, st.MaxShortTerm = r(m.Integrated()), r(m.Range()), r(m.Momentary()), r(m.ShortTerm())
	}
	return st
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
	if b.SampleRate == 0 || b.Frames() == 0 {
		return -70
	}
	return math.Round(measure(b).Integrated()*100) / 100
}

func measure(b *Buffer) *LoudnessMeter {
	m := NewLoudnessMeter(b.SampleRate, len(b.Channels))
	const n = 4096
	view := make([][]float32, len(b.Channels))
	for i := 0; i < b.Frames(); i += n {
		for c, ch := range b.Channels {
			view[c] = ch[i:min(len(ch), i+n)]
		}
		m.Write(view)
	}
	return m
}
