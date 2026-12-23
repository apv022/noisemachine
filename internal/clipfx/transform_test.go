package clipfx

import (
	"context"
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/model"
)

func TestTransform(t *testing.T) {
	const fs = 48000
	b := audio.NewBuffer(fs, 2, fs)
	for i := range b.Channels[0] {
		v := float32(.25 * math.Sin(2*math.Pi*220*float64(i)/fs))
		b.Channels[0][i], b.Channels[1][i] = v, v
	}
	for _, c := range []model.Clip{{Stretch: 1.5}, {Stretch: .75, StretchMode: "drums"}, {Semitones: 7, Stretch: 1}, {Semitones: -5, Stretch: 1.25}, {Semitones: 5, Formant: 2, StretchMode: "vocal", Stretch: 1}} {
		n := int(fs * c.Stretch)
		out, err := Transform(context.Background(), b, &c, n)
		if err != nil || out.Frames() != n {
			t.Fatal(err)
		}
		var crossings []float64
		for i := n / 5; i < n*4/5; i++ {
			v, w := out.Channels[0][i], out.Channels[0][i+1]
			if v != out.Channels[1][i] {
				t.Fatal("stereo drift")
			}
			if v < 0 && w >= 0 {
				crossings = append(crossings, float64(i)+float64(v/(v-w)))
			}
		}
		if len(crossings) < 2 {
			t.Fatal("silent")
		}
		hz := float64(len(crossings)-1) * fs / (crossings[len(crossings)-1] - crossings[0])
		cents := 1200*math.Log2(hz/220) - 100*c.Semitones
		t.Logf("%s %.2fx %+.1f semitones, %.2f cents error", c.StretchMode, c.Stretch, c.Semitones, cents)
		if math.Abs(cents) > 5 {
			t.Fail()
		}
	}
}
