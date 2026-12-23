package clipfx

import (
	"context"
	"fmt"
	"math"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

// Transform reads the requested trim and produces a fresh stereo buffer.
// The caller applies the clip envelope, fades and channel controls afterwards.
func Transform(ctx context.Context, b *audio.Buffer, c *model.Clip, frames int) (*audio.Buffer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fs := b.SampleRate
	ratio := c.Stretch
	if ratio == 0 {
		ratio = 1
	}
	start := min(b.Frames(), int(math.Round(c.Offset*float64(fs))))
	length := min(b.Frames()-start, int(math.Round(float64(frames)/ratio)))
	if length <= 0 || frames <= 0 {
		return nil, fmt.Errorf("no audio to transform")
	}
	outFrames := min(frames, int(math.Round(float64(length)*ratio)))
	pitch := math.Exp2(c.Semitones / 12)
	vocal := c.StretchMode == "vocal" || c.Formant != 0
	// Bound intermediate audio too, especially when transposing down.
	if max(length, outFrames) > 1<<25 || !vocal && float64(length)/pitch > 1<<25 {
		return nil, fmt.Errorf("clip transform exceeds scratch memory allowance")
	}
	src := &audio.Buffer{SampleRate: fs}
	for _, ch := range b.Channels {
		src.Channels = append(src.Channels, ch[start:start+length])
	}
	if HasEdits(c) {
		var err error
		src, err = edited(ctx, src, c)
		if err != nil {
			return nil, err
		}
	}
	if vocal && (c.Semitones != 0 || c.Formant != 0) {
		var err error
		src, err = voice(ctx, src, c)
		if err != nil {
			return nil, err
		}
	} else if c.Semitones != 0 {
		src = audio.Resample(src, int(math.Round(float64(fs)/pitch)))
		src.SampleRate = fs
	}
	if outFrames == src.Frames() {
		return src, nil
	}
	return stretch(ctx, src, outFrames, c.StretchMode)
}

// Use the same pitch-synchronous grains as the live vocal insert, with
// correction disabled. Flush the lookahead before discarding its delay.
func voice(ctx context.Context, b *audio.Buffer, c *model.Clip) (*audio.Buffer, error) {
	return processVoice(ctx, b, dsp.Params{"amount": 0, "transpose": c.Semitones, "formant": c.Formant}, nil)
}

func processVoice(ctx context.Context, b *audio.Buffer, params dsp.Params, update func(float64)) (*audio.Buffer, error) {
	fx := dsp.NewAutotune(float64(b.SampleRate))
	fx.SetParams(params, 120)
	n, lat := b.Frames(), fx.Latency()
	out := audio.NewBuffer(b.SampleRate, 2, n+lat)
	for i, ch := range out.Channels {
		copy(ch, b.Channels[i])
	}
	for i := 0; i < n+lat; i += 64 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		end := min(i+64, n+lat)
		if update != nil {
			update(float64(i-lat) / float64(b.SampleRate))
			fx.SetParams(params, 120)
		}
		fx.Process(out.Channels[0][i:end], out.Channels[1][i:end])
	}
	for i, ch := range out.Channels {
		out.Channels[i] = ch[lat:]
	}
	return out, nil
}

// Waveform-similarity overlap-add. Match both channels at one shared
// position so the stereo image does not drift. Shorter grains on drums
// limit transient smearing. Anchor the search to absolute time each hop.
func stretch(ctx context.Context, b *audio.Buffer, n int, mode string) (*audio.Buffer, error) {
	fs := b.SampleRate
	hop, radius := fs/40, fs/125
	switch mode {
	case "drums":
		hop, radius = fs/125, fs/500
	case "vocal":
		hop = fs / 60
	}
	hop = min(hop, max(1, b.Frames()/2), max(1, n/2))
	out := audio.NewBuffer(fs, 2, n)
	for pos := 0; pos < n; pos += hop {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		size := min(2*hop, n-pos, b.Frames())
		overlap := min(hop, size)
		if pos == 0 {
			overlap = 0
		}
		target := min(b.Frames()-size, int(float64(pos)*float64(b.Frames())/float64(n)))
		from := target
		if overlap > 1 {
			best := -math.MaxFloat64
			score := func(at int) {
				var corr, power float64
				for j, ch := range b.Channels {
					dst := out.Channels[j]
					for i := 0; i < overlap; i += 4 {
						x, y := float64(ch[at+i]), float64(dst[pos+i])
						corr += x * y
						power += x*x + y*y
					}
				}
				similarity := 2*corr/(power+1e-18) - .002*math.Abs(float64(at-target))/float64(radius)
				if similarity > best {
					best, from = similarity, at
				}
			}
			lo, hi := max(0, target-radius), min(b.Frames()-size, target+radius)
			score(target)
			for at := lo; at <= hi; at += 4 {
				score(at)
			}
			near := from
			for at := max(lo, near-3); at <= min(hi, near+3); at++ {
				score(at)
			}
		}
		for j, dst := range out.Channels {
			src := b.Channels[j][from : from+size]
			for i := 0; i < overlap; i++ {
				f := float32(i) / float32(overlap)
				dst[pos+i] += (src[i] - dst[pos+i]) * f
			}
			copy(dst[pos+overlap:pos+size], src[overlap:])
		}
	}
	return out, nil
}
