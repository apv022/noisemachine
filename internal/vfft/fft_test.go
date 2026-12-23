package vfft

import (
	"math"
	"math/cmplx"
	"math/rand"
	"testing"
)

func TestAgainstDFT(t *testing.T) {
	for _, n := range []int{4, 8, 16, 64, 256} {
		f := New(n)
		x := make([]float64, n)
		for i := range x {
			x[i] = rand.Float64() - 0.5
		}
		X := make([]complex128, f.Bins())
		f.Forward(x, X)
		for k := range X {
			var s complex128
			for i, v := range x {
				s += complex(v, 0) * cmplx.Exp(complex(0, -2*math.Pi*float64(k*i)/float64(n)))
			}
			if cmplx.Abs(s-X[k]) > 1e-10 {
				t.Fatalf("n=%d bin %d: %v want %v", n, k, X[k], s)
			}
		}
		y := make([]float64, n)
		f.Inverse(X, y)
		for i := range x {
			if math.Abs(x[i]-y[i]) > 1e-12 {
				t.Fatalf("n=%d round trip sample %d: %g want %g", n, i, y[i], x[i])
			}
		}
	}
}

func BenchmarkForward2048(b *testing.B) {
	f := New(2048)
	x := make([]float64, 2048)
	X := make([]complex128, f.Bins())
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		f.Forward(x, X)
	}
}
