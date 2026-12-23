// Package clipfx prepares clip audio without modifying the source asset.
package clipfx

import (
	"context"
	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/audio"
)

// Correct keeps the original detector and pitch-synchronous correction.
// Each analysis includes context on both sides of a join. Crossfade the
// two estimates around the join so a changed pulse phase cannot click.
func Correct(ctx context.Context, b *audio.Buffer, targets func(start, end float64) []int, amount float64) (*audio.Buffer, int, error) {
	fs, n := b.SampleRate, b.Frames()
	step, pad, fade := 16*fs, fs/2, fs/50
	if n <= step {
		return analysis.CorrectSustained(ctx, b, targets, amount)
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	out := audio.NewBuffer(fs, len(b.Channels), n)
	changed := 0
	for start := 0; start < n; start += step {
		lo, hi := max(0, start-pad), min(n, start+step+pad)
		part := &audio.Buffer{SampleRate: fs}
		for _, ch := range b.Channels {
			part.Channels = append(part.Channels, ch[lo:hi])
		}
		origin := float64(lo) / float64(fs)
		tuned, count, err := analysis.CorrectSustained(ctx, part, func(a, b float64) []int { return targets(a+origin, b+origin) }, amount)
		if err != nil {
			return nil, 0, err
		}
		changed += count
		for j, dst := range out.Channels {
			src := tuned.Channels[j]
			first, last := start, min(n, start+step+fade)
			if start > 0 {
				for i := start - fade; i < min(start+fade, n); i++ {
					f := float32(i-start+fade) / float32(2*fade)
					dst[i] += (src[i-lo] - dst[i]) * f
				}
				first = min(start+fade, n)
			}
			copy(dst[first:last], src[first-lo:last-lo])
		}
	}
	return out, changed, nil
}
