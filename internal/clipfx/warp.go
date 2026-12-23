package clipfx

import (
	"context"
	"fmt"
	"math"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/model"
)

// Warp maps asset seconds to clip beats. Stretch each span independently
// so a transient at a marker starts on the exact destination frame.
func Warp(ctx context.Context, b *audio.Buffer, c *model.Clip, frames int, locations []int) (*audio.Buffer, error) {
	if frames <= 0 || frames > 1<<25 {
		return nil, fmt.Errorf("warped clip exceeds scratch memory allowance")
	}
	fs := float64(b.SampleRate)
	start := int(math.Round(c.Offset * fs))
	ratio := c.Stretch
	if ratio == 0 {
		ratio = 1
	}
	end := min(b.Frames(), start+int(math.Round(float64(frames)/ratio)))
	out := audio.NewBuffer(b.SampleRate, 2, frames)
	src, dest := start, 0
	for i := 0; i <= len(c.Warps); i++ {
		next, to := end, frames
		if i < len(c.Warps) {
			next, to = int(math.Round(c.Warps[i].Src*fs)), locations[i]
		}
		if next <= src || to <= dest || next > end || to > frames {
			return nil, fmt.Errorf("warp points must be strictly inside the source and clip")
		}
		part := *c
		part.Offset, part.Stretch = float64(src)/fs, float64(to-dest)/float64(next-src)
		chunk, err := Transform(ctx, b, &part, to-dest)
		if err != nil {
			return nil, err
		}
		for j, ch := range out.Channels {
			copy(ch[dest:to], chunk.Channels[j])
			// Smooth a discontinuity without shifting the marker.
			if dest > 0 {
				width := min(b.SampleRate/1000, to-dest)
				delta := ch[dest-1] - ch[dest]
				for k := 0; k < width; k++ {
					ch[dest+k] += delta * float32(width-k) / float32(width)
				}
			}
		}
		src, dest = next, to
	}
	return out, nil
}
