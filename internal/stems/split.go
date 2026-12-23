// Package stems estimates complementary parts with spectral masks. The
// centre voice estimate includes other centred instruments in the same band.
package stems

import (
	"context"
	"fmt"
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/vfft"
	"math"
)

type Part struct {
	Name  string
	Audio *audio.Buffer
}

func Split(ctx context.Context, b *audio.Buffer, karaoke bool) ([]Part, error) {
	const n = 2048
	frames, ch := b.Frames(), len(b.Channels)
	if ch < 1 || ch > 2 || frames < 1 || frames > 24_000_000/ch {
		return nil, fmt.Errorf("expected mono or stereo, up to 24 million channel samples")
	}
	fresh := func() *audio.Buffer { return audio.NewBuffer(b.SampleRate, ch, frames) }
	parts := []Part{{"Vocals", fresh()}}
	if !karaoke {
		parts = append(parts, Part{"Bass", fresh()}, Part{"Drums", fresh()})
	}
	fft := vfft.New(n)
	win := vfft.SqrtHann(n)
	x := make([]float64, n)
	bins := fft.Bins()
	spec := [2][]complex128{make([]complex128, bins), make([]complex128, bins)}
	work := make([]complex128, bins)
	hist := make([]float64, bins)
	masks := make([][3]float64, bins)
	for start := -n / 2; start < frames; start += n / 2 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lo, hi := max(0, -start), min(n, frames-start)
		for c, y := range b.Channels {
			clear(x)
			for i := lo; i < hi; i++ {
				x[i] = float64(y[start+i]) * win[i]
			}
			fft.Forward(x, spec[c])
		}
		for k, left := range spec[0] {
			right := spec[ch-1][k]
			energy := vfft.Pow2(left) + vfft.Pow2(right)
			centre := math.Max(0, 1-vfft.Pow2(left-right)/(energy+1e-18))
			onset := math.Max(0, (energy-2*hist[k])/(energy+1e-18))
			hist[k] = .7*hist[k] + .3*energy
			hz := float64(k*b.SampleRate) / n
			bass := 1 / (1 + math.Pow(hz/155, 6))
			voice := (1 - bass) * centre * centre / (1 + math.Pow(hz/5200, 6))
			masks[k] = [3]float64{voice * (1 - onset), bass * (1 - onset), onset}
		}
		for j, p := range parts {
			for c, y := range p.Audio.Channels {
				for k, m := range masks {
					work[k] = spec[c][k] * complex(m[j], 0)
				}
				fft.Inverse(work, x)
				for i := lo; i < hi; i++ {
					y[start+i] += float32(x[i] * win[i])
				}
			}
		}
	}
	rest := Part{"Other", fresh()}
	for c, y := range b.Channels {
		for i, v := range y {
			sum := float64(v)
			for _, p := range parts {
				sum -= float64(p.Audio.Channels[c][i])
			}
			rest.Audio.Channels[c][i] = float32(sum)
		}
	}
	if karaoke {
		rest.Name = "Karaoke"
		return []Part{rest}, nil
	}
	return append(parts, rest), nil
}
