package analysis

import (
	"context"
	"math"

	"github.com/apv022/noisemachine/internal/audio"
)

// CorrectSustained shifts confident monophonic notes within one semitone of
// the closest allowed target using pitch-synchronous overlap-add. Amount scales the correction in
// cents, not a dry/wet blend. Other notes and unvoiced regions are left alone.
// The caller supplies a bounded clip buffer; neither timing nor input is changed.
func CorrectSustained(ctx context.Context, b *audio.Buffer, targetsFor func(start, end float64) []int, amount float64) (*audio.Buffer, int, error) {
	result, err := Transcribe(ctx, b, Options{})
	if err != nil {
		return nil, 0, err
	}
	out := audio.NewBuffer(b.SampleRate, len(b.Channels), b.Frames())
	for i := range b.Channels {
		copy(out.Channels[i], b.Channels[i])
	}
	count := 0
	for _, note := range result.Notes {
		pitch := float64(note.Pitch) + note.Cents/100
		delta := math.Inf(1)
		// Targets are ordered ascending. Break true ties toward the lower note.
		for _, target := range targetsFor(note.Start, note.End) {
			d := float64(target) - pitch
			if math.Abs(d) < math.Abs(delta) {
				delta = d
			}
		}
		if note.Low || note.Slide || math.Abs(delta) > 1 || math.Abs(delta*amount) < .01 {
			continue
		}
		lo := max(0, int(math.Ceil(note.Start*float64(b.SampleRate))))
		hi := min(b.Frames(), int(math.Floor(note.End*float64(b.SampleRate))))
		period := float64(b.SampleRate) / (440 * math.Exp2((pitch-69)/12))
		newPeriod := period / math.Exp2(delta*amount/12)
		if period < 8 || hi-lo < int(10*period) {
			continue
		}
		// Leave onsets and note boundaries dry. In the center, destination
		// pulses follow the target period and use the closest source pulse.
		// Both grains use the same source epoch on both channels.
		edge := int(math.Ceil(3 * period))
		for i := lo + edge; i < hi-edge; i++ {
			if i&4095 == 0 && ctx.Err() != nil {
				return nil, 0, ctx.Err()
			}
			t := float64(i - lo)
			n := math.Floor(t / newPeriod)
			p1, p2 := n*newPeriod, (n+1)*newPeriod
			a1 := math.Round(p1/period)*period + t - p1 + float64(lo)
			a2 := math.Round(p2/period)*period + t - p2 + float64(lo)
			w := .5 - .5*math.Cos(math.Pi*(t-p1)/newPeriod)
			fade := math.Min(1, float64(min(i-lo-edge, hi-edge-i))/float64(edge))
			for ch, src := range b.Channels {
				y := (1-w)*linear(src, a1) + w*linear(src, a2)
				out.Channels[ch][i] = float32(float64(src[i]) + fade*(y-float64(src[i])))
			}
		}
		count++
	}
	return out, count, nil
}

func linear(x []float32, pos float64) float64 {
	i := int(pos)
	if pos < 0 || i+1 >= len(x) {
		return 0
	}
	a, b := float64(x[i]), float64(x[i+1])
	return a + (pos-float64(i))*(b-a)
}
