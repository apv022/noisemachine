package analysis

import (
	"context"
	"github.com/apv022/noisemachine/internal/audio"
	"math"
	"testing"
)

func TestMusicFeatures(t *testing.T) {
	for _, rate := range []int{44100, 48000} {
		b := audio.NewBuffer(rate, 1, rate*3)
		for i := range b.Channels[0] {
			t := float64(i) / float64(rate)
			for _, f := range []float64{220, 261.626, 329.628} {
				b.Channels[0][i] += float32(.2 * math.Sin(2*math.Pi*f*t))
			}
		}
		m, _ := MusicFeatures(context.Background(), b)
		if m.Key != "A minor" || m.Chord != "Am" {
			t.Fatal(m.Key, m.Chord)
		}
		clear(b.Channels[0])
		for j := 0; j < 6; j++ {
			for i := 0; i < rate/15; i++ {
				b.Channels[0][j*rate/2+i] = float32(.5 * math.Sin(2*math.Pi*[]float64{100, 1000, 8000}[j%3]*float64(i)/float64(rate)))
			}
		}
		m, _ = MusicFeatures(context.Background(), b)
		if len(m.Hits) != 6 || m.BPM != 120 {
			t.Fatal(m)
		}
		for j, h := range m.Hits {
			if h.Pitch != []int{36, 38, 42}[j%3] {
				t.Fatal(h)
			}
		}
	}
}
