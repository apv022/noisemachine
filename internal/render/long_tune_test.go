package render

import (
	"context"
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/model"
)

func TestTuneLongTake(t *testing.T) {
	const rate = 16000
	b := audio.NewBuffer(rate, 1, rate*63)
	for _, start := range []int{15, 61} {
		for i := start * rate; i < (start+2)*rate; i++ {
			b.Channels[0][i] = float32(.2 * math.Sin(2*math.Pi*430*float64(i)/rate))
		}
	}
	p := model.New("long")
	tr := addAudioTrack(p, "a1", 0, 126)
	c := tr.Clips[0]
	c.PitchMode, c.PitchAmount, c.PitchTarget = "note", 1, 69
	budget := tuneMemoryBytes
	regions, err := buildRegions(context.Background(), p, tr, func(beat float64) int { return int(beat * rate / 2) }, func(string) *audio.Buffer { return b }, rate, &budget, &Result{})
	if err != nil {
		t.Fatal(err)
	}
	if len(regions) != 1 || regions[0].tuned == nil {
		t.Fatal("no corrected audio")
	}
	result := regions[0].tuned
	if result.Frames() != b.Frames() {
		t.Fatal("duration changed")
	}
	pt, err := analysis.TrackPitch(context.Background(), result, analysis.TrackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sec := range []float64{15.8, 16.2, 62} {
		if cents := (pt.At(sec) - 69) * 100; math.Abs(cents) > 5 {
			t.Errorf("at %g seconds: %.2f cents", sec, cents)
		}
	}
}
