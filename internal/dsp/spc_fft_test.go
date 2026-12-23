package dsp

import (
	"math"
	"testing"
)

func TestSpcFFTAgainstDFT(t *testing.T) {
	for _, n := range []int{4, 8, 16, 64, 128, 512} {
		f := newSpcFFT(n / 2)
		rng := NewRand(uint64(n))
		x := make([]float32, n)
		for i := range x {
			x[i] = float32(rng.Bipolar())
		}
		re, im := make([]float32, n/2+1), make([]float32, n/2+1)
		f.real(x, re, im)
		for k := 0; k <= n/2; k++ {
			var a, b float64
			for i, v := range x {
				s, c := math.Sincos(-2 * math.Pi * float64(i*k) / float64(n))
				a += float64(v) * c
				b += float64(v) * s
			}
			if math.Abs(a-float64(re[k])) > 1e-3 || math.Abs(b-float64(im[k])) > 1e-3 {
				t.Fatalf("n=%d bin %d: got %g%+gi want %g%+gi", n, k, re[k], im[k], a, b)
			}
		}
		y := make([]float32, n)
		f.inverse(re, im, y)
		for i := range x {
			if math.Abs(float64(x[i]-y[i])) > 1e-5 {
				t.Fatalf("n=%d round trip sample %d: %g vs %g", n, i, x[i], y[i])
			}
		}
	}
}

func BenchmarkSpcFFT4096(b *testing.B) {
	f := newSpcFFT(2048)
	x, re, im := make([]float32, 4096), make([]float32, 2049), make([]float32, 2049)
	x[3] = 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f.real(x, re, im)
	}
}
