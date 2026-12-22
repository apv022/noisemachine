// Package vfft is a small power-of-two FFT for the voice, repair and analysis
// code. Plans keep their own scratch space: Forward and Inverse don't allocate,
// and one plan must not be shared between goroutines.
package vfft

import (
	"math"
	"math/bits"
)

// Real transforms real signals of length N (a power of two, at least 4).
type Real struct {
	N    int
	half int
	rev  []int32
	tw   []complex128 // e^(-2πik/half)
	rtw  []complex128 // e^(-2πik/N)
	z    []complex128
}

// Size returns the smallest power of two >= n (at least 4).
func Size(n int) int {
	if n < 4 {
		return 4
	}
	return 1 << bits.Len(uint(n-1))
}

// New makes a plan for n points; n is rounded up to a power of two.
func New(n int) *Real {
	n = Size(n)
	h := n / 2
	f := &Real{N: n, half: h, rev: make([]int32, h), tw: make([]complex128, h/2+1), rtw: make([]complex128, h/2+1), z: make([]complex128, h)}
	lg := bits.Len(uint(h)) - 1
	for i := range f.rev {
		f.rev[i] = int32(bits.Reverse32(uint32(i)) >> (32 - lg))
	}
	if lg == 0 {
		f.rev[0] = 0
	}
	for i := range f.tw {
		s, c := math.Sincos(-2 * math.Pi * float64(i) / float64(h))
		f.tw[i] = complex(c, s)
	}
	for i := range f.rtw {
		s, c := math.Sincos(-2 * math.Pi * float64(i) / float64(n))
		f.rtw[i] = complex(c, s)
	}
	return f
}

// Bins is the number of output bins, N/2+1.
func (f *Real) Bins() int { return f.half + 1 }

func (f *Real) core(z []complex128) {
	n := len(z)
	for i := 0; i+1 < n; i += 2 {
		a, b := z[i], z[i+1]
		z[i], z[i+1] = a+b, a-b
	}
	for size := 4; size <= n; size <<= 1 {
		h, step := size>>1, n/size
		for s := 0; s < n; s += size {
			lo, hi := z[s:s+h:s+h], z[s+h:s+size:s+size]
			k := 0
			for i := range lo {
				w, x := f.tw[k], hi[i]
				wr, wi, xr, xi := real(w), imag(w), real(x), imag(x)
				tr, ti := wr*xr-wi*xi, wr*xi+wi*xr
				a := lo[i]
				lo[i] = complex(real(a)+tr, imag(a)+ti)
				hi[i] = complex(real(a)-tr, imag(a)-ti)
				k += step
			}
		}
	}
}

// Forward writes the N/2+1 bin spectrum of x to out.
func (f *Real) Forward(x []float64, out []complex128) {
	z, h := f.z, f.half
	for i, r := range f.rev {
		z[r] = complex(x[2*i], x[2*i+1])
	}
	f.core(z)
	z0 := z[0]
	out[0] = complex(real(z0)+imag(z0), 0)
	out[h] = complex(real(z0)-imag(z0), 0)
	for k := 1; k <= h/2; k++ {
		a, b := z[k], z[h-k]
		b = complex(real(b), -imag(b))
		e, o := (a+b)*0.5, (a-b)*0.5
		o = complex(imag(o), -real(o)) * f.rtw[k]
		out[k] = e + o
		d := e - o
		out[h-k] = complex(real(d), -imag(d))
	}
}

// Inverse turns a spectrum back into N samples, scaled so that
// Inverse(Forward(x)) = x. in is left unchanged.
func (f *Real) Inverse(in []complex128, x []float64) {
	z, h := f.z, f.half
	d0, dn := real(in[0]), real(in[h])
	z[f.rev[0]] = complex((d0+dn)*0.5, -(d0-dn)*0.5)
	for k := 1; k <= h/2; k++ {
		a, b := in[k], in[h-k]
		b = complex(real(b), -imag(b))
		e, o := (a+b)*0.5, (a-b)*0.5
		w := f.rtw[k]
		o *= complex(real(w), -imag(w))
		o = complex(-imag(o), real(o))
		// conjugate so the forward core computes the inverse
		p, q := e+o, e-o
		z[f.rev[k]] = complex(real(p), -imag(p))
		z[f.rev[h-k]] = q
	}
	f.core(z)
	s := 1 / float64(h)
	for i := range z {
		x[2*i], x[2*i+1] = real(z[i])*s, -imag(z[i])*s
	}
}

// Hann returns a periodic Hann window.
func Hann(n int) []float64 {
	w := make([]float64, n)
	for i := range w {
		w[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n))
	}
	return w
}

// SqrtHann is the square root of Hann, for windowing before and after a
// spectral change.
func SqrtHann(n int) []float64 {
	w := Hann(n)
	for i := range w {
		w[i] = math.Sqrt(w[i])
	}
	return w
}

// Pow2 is the squared magnitude of a bin.
func Pow2(c complex128) float64 { return real(c)*real(c) + imag(c)*imag(c) }
