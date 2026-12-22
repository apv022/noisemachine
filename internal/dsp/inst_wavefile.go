package dsp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"

	"github.com/apv022/noisemachine/internal/audio"
)

// maxCycles bounds how many frames a user wavetable keeps.
const maxCycles = 256

// ParseWavetable reads a wavetable file: a WAV holding cycles back to back
// (2048 samples each unless the file says otherwise) or a .wt file.
func ParseWavetable(b []byte) ([][]float64, error) {
	switch {
	case len(b) >= 12 && string(b[:4]) == "vawt":
		size := int(binary.LittleEndian.Uint32(b[4:]))
		n := int(binary.LittleEndian.Uint16(b[8:]))
		flags := binary.LittleEndian.Uint16(b[10:])
		if size < 2 || size > 4096 || n < 1 || n > 512 {
			return nil, errors.New("the wavetable header is not valid")
		}
		width := 4
		if flags&4 != 0 {
			width = 2
		}
		if len(b) < 12+size*n*width {
			return nil, errors.New("the wavetable file is cut short")
		}
		x := make([]float64, size*n)
		for i := range x {
			if width == 2 {
				x[i] = float64(int16(binary.LittleEndian.Uint16(b[12+2*i:]))) / 16384
			} else {
				x[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[12+4*i:])))
			}
			if math.IsNaN(x[i]) || math.IsInf(x[i], 0) {
				return nil, errors.New("the wavetable holds broken numbers")
			}
		}
		return splitCycles(x, size), nil
	case len(b) >= 12 && string(b[:4]) == "RIFF":
		buf, _, err := audio.DecodeWAV(bytes.NewReader(b), audio.Limits{MaxFrames: 1 << 22, MaxChannels: 8})
		if err != nil {
			return nil, err
		}
		return CyclesFromAudio(buf.Mono(), float64(buf.SampleRate), wavFrameSize(b), 0), nil
	}
	return nil, errors.New("not a wavetable: use a WAV or .wt file")
}

// wavFrameSize reads the frame length some editors store in a "clm " chunk.
func wavFrameSize(b []byte) int {
	for p := 12; p+8 <= len(b); {
		n := int(binary.LittleEndian.Uint32(b[p+4:]))
		if string(b[p:p+4]) == "clm " && n >= 7 && p+8+n <= len(b) {
			d := b[p+8 : p+8+n]
			if string(d[:3]) == "<!>" {
				v := 0
				for _, c := range d[3:] {
					if c < '0' || c > '9' {
						break
					}
					v = v*10 + int(c-'0')
				}
				if v >= 32 && v <= 8192 {
					return v
				}
			}
		}
		if n < 0 || n > len(b) {
			return 0
		}
		p += 8 + n + n&1
	}
	return 0
}

func splitCycles(x []float64, size int) [][]float64 {
	var out [][]float64
	for i := 0; i+size <= len(x) && len(out) < 512; i += size {
		out = append(out, x[i:i+size])
	}
	return thin(out, maxCycles)
}

func thin(c [][]float64, n int) [][]float64 {
	if len(c) <= n {
		return c
	}
	out := make([][]float64, n)
	for i := range out {
		out[i] = c[i*(len(c)-1)/(n-1)]
	}
	return out
}

// CyclesFromAudio cuts audio into single cycles. size 0 detects it: a whole
// number of 2048-sample frames at a common rate, one short cycle, or else the
// pitch of the recording. frames caps the count (0 = as many as fit).
func CyclesFromAudio(mono []float32, fs float64, size, frames int) [][]float64 {
	x := make([]float64, len(mono))
	for i, v := range mono {
		x[i] = float64(v)
	}
	if frames <= 0 || frames > maxCycles {
		frames = maxCycles
	}
	if size > 0 && len(x) >= size {
		return thin(splitCycles(x, size), frames)
	}
	if len(x) < 32 {
		return nil
	}
	if len(x) <= 2048 {
		return [][]float64{x}
	}
	// a wavetable file, perhaps resampled to the engine rate
	for _, rate := range []float64{fs, 44100, 48000, 88200, 96000} {
		n := float64(len(x)) * rate / fs / 2048
		if k := math.Round(n); k >= 1 && k <= 512 && math.Abs(n-k)*2048*fs/rate < 1.01 {
			step := float64(len(x)) / k
			var out [][]float64
			for i := 0.0; i < k; i++ {
				out = append(out, readCycle(x, i*step, step))
			}
			return thin(out, frames)
		}
	}
	return resynth(x, fs, frames)
}

func readCycle(x []float64, at, n float64) []float64 {
	out := make([]float64, 2048)
	for i := range out {
		p := at + n*float64(i)/2048
		j := int(p)
		t := p - float64(j)
		g := func(k int) float64 {
			if k < 0 || k >= len(x) {
				return 0
			}
			return x[k]
		}
		y0, y1, y2, y3 := g(j-1), g(j), g(j+1), g(j+2)
		out[i] = y1 + 0.5*t*(y2-y0+t*(2*y0-5*y1+4*y2-y3+t*(3*(y1-y2)+y3-y0)))
	}
	return out
}

// resynth turns any recording into a table: at evenly spaced points it finds
// the local period, measures the strength of each harmonic over a few periods
// and rebuilds one clean cycle with phases that line up between frames.
func resynth(x []float64, fs float64, frames int) [][]float64 {
	peak := 0.0
	for _, v := range x {
		peak = math.Max(peak, math.Abs(v))
	}
	if peak < 1e-6 {
		return nil
	}
	// use the part that carries sound
	lo, hi := 0, len(x)
	for lo < hi && math.Abs(x[lo]) < peak*0.02 {
		lo++
	}
	for hi > lo && math.Abs(x[hi-1]) < peak*0.02 {
		hi--
	}
	x = x[lo:hi]
	if len(x) < 256 {
		return [][]float64{x}
	}
	n := min(frames, 64, max(1, len(x)/512))
	period := findPeriod(x[len(x)/3:], fs)
	if period == 0 {
		period = fs / 110
	}
	win := min(len(x), int(period*6))
	var out [][]float64
	for f := 0; f < n; f++ {
		at := 0
		if n > 1 {
			at = f * (len(x) - win) / (n - 1)
		}
		seg := x[at : at+win]
		if p := findPeriod(x[at:min(len(x), at+4*win)], fs); p > period*0.6 && p < period*1.6 {
			period = lerp(period, p, 0.7)
		}
		hmax := min(256, int(fs*0.45/fs*period))
		cyc := make([]float64, 2048)
		re, im := make([]float64, 2048), make([]float64, 2048)
		for h := 1; h <= hmax; h++ {
			var a, b, w float64
			for i, v := range seg {
				g := 0.5 - 0.5*math.Cos(2*math.Pi*(float64(i)+0.5)/float64(len(seg)))
				s, c := math.Sincos(2 * math.Pi * float64(h) * float64(i) / period)
				a += v * g * c
				b += v * g * s
				w += g
			}
			m := math.Hypot(a, b) / w
			// fixed scattered phases keep the crest low and morph cleanly
			ph := math.Pi * float64(h*h) / float64(hmax)
			re[h], im[h] = m*math.Cos(ph), m*math.Sin(ph)
			re[2048-h], im[2048-h] = re[h], -im[h]
		}
		instFFT(re, im, true)
		copy(cyc, re)
		out = append(out, cyc)
	}
	return out
}

// findPeriod is a normalised autocorrelation pitch search, 0 = no pitch.
func findPeriod(x []float64, fs float64) float64 {
	lo, hi := int(fs/1200), int(fs/40)
	n := min(len(x), 4096)
	if hi > n/2 {
		hi = n / 2
	}
	if hi <= lo+2 {
		return 0
	}
	m := n - hi
	score := make([]float64, hi+1)
	best := 0.0
	for lag := lo; lag <= hi; lag++ {
		var ab, aa, bb float64
		for i := 0; i < m; i++ {
			a, b := x[i], x[i+lag]
			ab += a * b
			aa += a * a
			bb += b * b
		}
		score[lag] = ab / math.Sqrt(aa*bb+1e-12)
		best = math.Max(best, score[lag])
	}
	if best < 0.5 {
		return 0
	}
	for lag := lo + 1; lag < hi; lag++ { // the first strong peak
		if s := score[lag]; s > best*0.93 && s >= score[lag-1] && s >= score[lag+1] {
			d := score[lag-1] - 2*s + score[lag+1]
			t := 0.0
			if d < 0 {
				t = 0.5 * (score[lag-1] - score[lag+1]) / d
			}
			return float64(lag) + t
		}
	}
	return 0
}

// EncodeWavetable writes cycles as a .wt file of 32-bit floats.
func EncodeWavetable(c [][]float64) []byte {
	var b bytes.Buffer
	size := 2048
	b.WriteString("vawt")
	binary.Write(&b, binary.LittleEndian, uint32(size))
	binary.Write(&b, binary.LittleEndian, uint16(len(c)))
	binary.Write(&b, binary.LittleEndian, uint16(0))
	for _, x := range c {
		if len(x) != size {
			x = readCycleLoop(x)
		}
		for _, v := range x {
			binary.Write(&b, binary.LittleEndian, float32(v))
		}
	}
	return b.Bytes()
}

func readCycleLoop(x []float64) []float64 {
	out := make([]float64, 2048)
	for i := range out {
		p := float64(i) * float64(len(x)) / 2048
		j := int(p)
		t := p - float64(j)
		out[i] = x[j]*(1-t) + x[(j+1)%len(x)]*t
	}
	return out
}
