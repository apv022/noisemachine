package analysis

import (
	"context"
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/vfft"
	"math"
	"sort"
)

type Hit struct {
	Seconds  float64 `json:"seconds"`
	Pitch    int     `json:"pitch"`
	Velocity float64 `json:"velocity"`
}
type Music struct {
	BPM     float64 `json:"bpm"`
	Key     string  `json:"key"`
	Chord   string  `json:"chord"`
	Hits    []Hit   `json:"hits"`
	Seconds float64 `json:"seconds"`
}

var names = [12]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

// MusicFeatures estimates one global key and triad and maps isolated attacks
// to kick, snare or closed hat. Highly syncopated patterns can imply half time.
func MusicFeatures(ctx context.Context, b *audio.Buffer) (Music, error) {
	fs := b.SampleRate
	limit := min(b.Frames(), 120*fs)
	x := make([]float64, limit)
	for _, y := range b.Channels {
		for i, v := range y[:limit] {
			x[i] += float64(v) / float64(len(b.Channels))
		}
	}
	out := Music{Seconds: float64(limit) / float64(fs), Hits: []Hit{}}
	hop := fs / 100
	var floor, peak float64
	levels := make([]float64, 0, limit/hop)
	for i := 0; i < limit; i += hop {
		var p float64
		for _, v := range x[i:min(limit, i+hop)] {
			p += v * v
		}
		p = math.Sqrt(p / float64(hop))
		peak = max(peak, p)
		levels = append(levels, p)
	}
	last := -8
	for j, v := range levels {
		if v > max(.0001, max(.09*peak, 2.3*floor)) && j-last >= 7 {
			at := j * hop
			end := min(at+fs/16, limit)
			var energy, diff float64
			for i := at + 1; i < end; i++ {
				energy += x[i] * x[i]
				d := x[i] - x[i-1]
				diff += d * d
			}
			// First-difference energy gives an effective brightness for short bursts.
			bright := math.Sqrt(diff/(energy+1e-16)) * float64(fs) / (2 * math.Pi)
			pitch := 38
			if bright < 280 {
				pitch = 36
			} else if bright > 4500 {
				pitch = 42
			}
			out.Hits = append(out.Hits, Hit{float64(at) / float64(fs), pitch, min(1, v/peak)})
			last = j
		}
		floor = .72*floor + .28*v
	}
	var gaps []float64
	for i, h := range out.Hits {
		if i > 0 {
			g := h.Seconds - out.Hits[i-1].Seconds
			if g > .12 && g < 2 {
				gaps = append(gaps, g)
			}
		}
	}
	if len(gaps) >= 2 {
		sort.Float64s(gaps)
		tempo := 60 / gaps[len(gaps)/2]
		for tempo > 200 {
			tempo /= 2
		}
		for tempo < 60 {
			tempo *= 2
		}
		out.BPM = math.Round(tempo*10) / 10
	}
	n := vfft.Size(fs / 6)
	fft := vfft.New(n)
	win := vfft.Hann(n)
	buf := make([]float64, n)
	spec := make([]complex128, fft.Bins())
	var chroma [12]float64
	for off := 0; off < limit; off += n / 2 {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		clear(buf)
		for i, v := range x[off:min(limit, off+n)] {
			buf[i] = v * win[i]
		}
		fft.Forward(buf, spec)
		for j := 2; j < len(spec)-1; j++ {
			hz := float64(j*fs) / float64(n)
			if hz < 55 || hz > 1800 {
				continue
			}
			p := vfft.Pow2(spec[j])
			if p < 1e-8 || p < vfft.Pow2(spec[j-1]) || p <= vfft.Pow2(spec[j+1]) {
				continue
			}
			note := int(math.Round(69 + 12*math.Log2(hz/440)))
			chroma[note%12] += math.Sqrt(p)
		}
	}
	best, triad := 0., 0.
	for root, name := range names {
		for mode, intervals := range [2][7]int{{0, 2, 4, 5, 7, 9, 11}, {0, 2, 3, 5, 7, 8, 10}} {
			a, b, c := chroma[root], chroma[(root+intervals[2])%12], chroma[(root+7)%12]
			score := a*1.1 + b + c
			if score > triad && min(a, b, c) > .03*score {
				out.Chord = name + []string{"", "m"}[mode]
				triad = score
			}
			score *= .4
			for _, d := range intervals {
				score += chroma[(root+d)%12]
			}
			if score > best {
				best = score
				out.Key = name + []string{" major", " minor"}[mode]
			}
		}
	}
	return out, nil
}
