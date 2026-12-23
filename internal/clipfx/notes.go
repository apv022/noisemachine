package clipfx

import (
	"context"
	"math"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

// HasEdits keeps detection alone bit-transparent.
func HasEdits(c *model.Clip) bool {
	for _, n := range c.PitchEdits {
		if changed(n) {
			return true
		}
	}
	return false
}
func changed(n *model.PitchEdit) bool {
	return n.Target != n.Pitch || n.Formant != 0 || n.Gain != 0 || n.Shift != 0 || n.Drift != 0 || n.Vibrato != 1 || n.Glide != 0 || n.Mute
}

// Render against the original asset timeline, then stretch. Adjacent notes
// share neither pitch state nor edits. Pad each analysis with dry context.
func edited(ctx context.Context, src *audio.Buffer, c *model.Clip) (*audio.Buffer, error) {
	fs := float64(src.SampleRate)
	out := audio.NewBuffer(src.SampleRate, 2, src.Frames())
	for j, ch := range src.Channels {
		copy(out.Channels[j], ch)
	}
	for index, n := range c.PitchEdits {
		if !changed(n) {
			continue
		}
		a := max(0, int(math.Round((n.Start-c.Offset)*fs)))
		end := min(src.Frames(), int(math.Round((n.End-c.Offset)*fs)))
		if end <= a {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		low, high := max(0, a-int(.1*fs)), min(src.Frames(), end+int(.1*fs))
		section := &audio.Buffer{SampleRate: src.SampleRate}
		for _, ch := range src.Channels {
			section.Channels = append(section.Channels, ch[low:high])
		}
		wet := section
		if !n.Mute && (n.Target != n.Pitch || n.Formant != 0 || n.Drift != 0 || n.Vibrato != 1 || n.Glide != 0) {
			var pt *analysis.PitchTrack
			var err error
			if n.Drift != 0 || n.Vibrato != 1 {
				pt, err = analysis.TrackPitch(ctx, section, analysis.TrackOptions{})
				if err != nil {
					return nil, err
				}
			}
			params := dsp.Params{"amount": 0, "formant": n.Formant}
			wet, err = processVoice(ctx, section, params, func(sec float64) {
				shift := n.Target - n.Pitch
				if index > 0 && n.Glide > 0 {
					f := min(1, max(0, (sec-float64(a-low)/fs)/n.Glide))
					shift += (1 - f) * (c.PitchEdits[index-1].Target - n.Target)
				}
				if pt != nil {
					pitch := pt.At(sec)
					if pitch > 0 {
						var mean, count float64
						for k := -20; k <= 20; k++ {
							v := pt.At(sec + float64(k)*pt.Hop)
							if v > 0 && math.Abs(v-n.Pitch) < 3 {
								mean += v
								count++
							}
						}
						if count > 0 && math.Abs(pitch-n.Pitch) < 3 {
							mean /= count
							shift += (n.Pitch-mean)*n.Drift + (pitch-mean)*(n.Vibrato-1)
						}
					}
				}
				params["transpose"] = shift
			})
			if err != nil {
				return nil, err
			}
		}
		gain := float32(dsp.DBToGain(n.Gain))
		if n.Mute {
			gain = 0
		}
		fade := max(1, min(int(fs*.008), (end-a)/2))
		offset := int(math.Round(n.Shift * fs))
		for j, ch := range out.Channels {
			for i := a; i < end; i++ {
				f := float32(min(fade, i-a, end-1-i)) / float32(fade)
				ch[i] *= 1 - f
			}
			for i := a; i < end; i++ {
				dst := i + offset
				if dst < 0 || dst >= len(ch) {
					continue
				}
				f := float32(min(fade, i-a, end-1-i)) / float32(fade)
				ch[dst] += gain * f * wet.Channels[j][i-low]
			}
		}
	}
	return out, nil
}
