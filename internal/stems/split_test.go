package stems

import (
	"context"
	"github.com/apv022/noisemachine/internal/audio"
	"math"
	"testing"
)

func TestReconstruction(t *testing.T) {
	b := audio.NewBuffer(48000, 2, 48017)
	for i := range b.Channels[0] {
		mid := float32(.3 * math.Cos(2*math.Pi*440*float64(i)/48000))
		side := float32(.2 * math.Sin(2*math.Pi*1500*float64(i)/48000))
		b.Channels[0][i] = mid + side
		b.Channels[1][i] = mid - side
	}
	parts, err := Split(context.Background(), b, false)
	if err != nil {
		t.Fatal(err)
	}
	karaoke, err := Split(context.Background(), b, true)
	if err != nil {
		t.Fatal(err)
	}
	var peak, loss float64
	for c, y := range b.Channels {
		for i, v := range y {
			sum := float64(v)
			for _, p := range parts {
				sum -= float64(p.Audio.Channels[c][i])
			}
			peak = math.Max(peak, math.Abs(sum))
			if i > 10000 && i < 45000 {
				loss += math.Abs(float64(karaoke[0].Audio.Channels[c][i]) - float64(v-b.Channels[1-c][i])*.5)
			}
		}
	}
	t.Log(peak, loss/70000)
	if peak > 1e-6 || loss/70000 > .01 {
		t.Fatal("reconstruction or centre rejection")
	}
}
