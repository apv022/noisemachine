package dsp

import "github.com/apv022/noisemachine/internal/vfft"

// Convolution stores split float32 spectra. Each stage owns its scratch
// buffers and FFT plan so concurrent renders never touch the same storage.
type spcFFT struct {
	plan    *vfft.Real
	samples []float64
	bins    []complex128
}

func newSpcFFT(n int) *spcFFT {
	plan := vfft.New(2 * n)
	return &spcFFT{plan, make([]float64, plan.N), make([]complex128, plan.Bins())}
}

func (f *spcFFT) real(x, re, im []float32) {
	for i := range f.samples {
		f.samples[i] = float64(x[i])
	}
	f.plan.Forward(f.samples, f.bins)
	for i, z := range f.bins {
		re[i], im[i] = float32(real(z)), float32(imag(z))
	}
}

func (f *spcFFT) inverse(re, im, x []float32) {
	for i := range f.bins {
		f.bins[i] = complex(float64(re[i]), float64(im[i]))
	}
	f.plan.Inverse(f.bins, f.samples)
	for i, y := range f.samples {
		x[i] = float32(y)
	}
}
