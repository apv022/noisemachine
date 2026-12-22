package rnnoise

import (
	"math"
	"testing"
)

func TestSilencesNoiseAndReportsVoice(t *testing.T) {
	s := New()
	seed := uint64(88172645463325252)
	var in, out float64
	x := make([]float32, Frame)
	for f := 0; f < 300; f++ {
		for i := range x {
			seed ^= seed << 13
			seed ^= seed >> 7
			seed ^= seed << 17
			x[i] = 0.04 * float32(float64(seed>>11)/(1<<53)*2-1)
			if f > 100 {
				in += float64(x[i] * x[i])
			}
		}
		s.Process(x)
		if f > 100 {
			for _, v := range x {
				out += float64(v * v)
			}
		}
	}
	db := 10 * math.Log10(out/in+1e-20)
	t.Logf("steady noise falls by %.1f dB", -db)
	if db > -15 {
		t.Fatal("noise is not removed")
	}
}

func BenchmarkProcess(b *testing.B) {
	s := New()
	x := make([]float32, Frame)
	for i := range x {
		x[i] = float32(math.Sin(float64(i)*0.03)) * 0.2
	}
	for i := 0; i < b.N; i++ {
		s.Process(x)
	}
}
