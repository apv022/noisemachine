package dsp

import (
	"math"
	"math/bits"
)

// spcFFT is an in-place split-array complex FFT for power-of-two sizes, with a
// packed real transform on top. Tables are read-only, so one plan can be shared.
type spcFFT struct {
	n    int // complex size
	rev  []int32
	tw   [][]float32 // per radix-4 stage: w1r w1i w2r w2i w3r w3i ...
	cosr []float32   // real-split twiddles for size 2n
	sinr []float32
}

func newSpcFFT(n int) *spcFFT {
	lg := bits.TrailingZeros(uint(n))
	f := &spcFFT{n: n, rev: make([]int32, n)}
	for i := range f.rev {
		f.rev[i] = int32(bits.Reverse32(uint32(i)) >> (32 - uint(lg)))
	}
	if n == 1 {
		f.rev[0] = 0
	}
	h := 1
	if lg&1 == 1 {
		h = 2
	}
	for ; h*4 <= n; h *= 4 {
		t := make([]float32, 6*h)
		for j := 0; j < h; j++ {
			for k := 0; k < 3; k++ {
				m := [3]int{2, 1, 3}[k] // b uses w^2j, c uses w^j, d uses w^3j of size 4h
				s, c := math.Sincos(-2 * math.Pi * float64(j*m) / float64(4*h))
				t[6*j+2*k], t[6*j+2*k+1] = float32(c), float32(s)
			}
		}
		f.tw = append(f.tw, t)
	}
	f.cosr, f.sinr = make([]float32, n/2+1), make([]float32, n/2+1)
	for i := range f.cosr {
		s, c := math.Sincos(-math.Pi * float64(i) / float64(n))
		f.cosr[i], f.sinr[i] = float32(c), float32(s)
	}
	return f
}

// forward transforms re, im in place.
func (f *spcFFT) forward(re, im []float32) {
	n := f.n
	re, im = re[:n], im[:n]
	for i, r := range f.rev {
		if j := int(r); j > i {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	h := 1
	if bits.TrailingZeros(uint(n))&1 == 1 {
		for i := 0; i+1 < n; i += 2 {
			ar, ai, br, bi := re[i], im[i], re[i+1], im[i+1]
			re[i], im[i], re[i+1], im[i+1] = ar+br, ai+bi, ar-br, ai-bi
		}
		h = 2
	}
	for _, t := range f.tw {
		for g := 0; g < n; g += 4 * h {
			r0, r1, r2, r3 := re[g:g+h], re[g+h:g+2*h], re[g+2*h:g+3*h], re[g+3*h:g+4*h]
			i0, i1, i2, i3 := im[g:g+h], im[g+h:g+2*h], im[g+2*h:g+3*h], im[g+3*h:g+4*h]
			r1, r2, r3 = r1[:len(r0)], r2[:len(r0)], r3[:len(r0)]
			i0, i1, i2, i3 = i0[:len(r0)], i1[:len(r0)], i2[:len(r0)], i3[:len(r0)]
			w := t
			for j := range r0 {
				ww := w[6*j : 6*j+6 : 6*j+6]
				br, bi := r1[j], i1[j]
				t1r, t1i := br*ww[0]-bi*ww[1], br*ww[1]+bi*ww[0]
				cr, ci := r2[j], i2[j]
				t2r, t2i := cr*ww[2]-ci*ww[3], cr*ww[3]+ci*ww[2]
				dr, di := r3[j], i3[j]
				t3r, t3i := dr*ww[4]-di*ww[5], dr*ww[5]+di*ww[4]
				ar, ai := r0[j], i0[j]
				a1r, a1i, b1r, b1i := ar+t1r, ai+t1i, ar-t1r, ai-t1i
				c1r, c1i, d1r, d1i := t2r+t3r, t2i+t3i, t2r-t3r, t2i-t3i
				r0[j], i0[j] = a1r+c1r, a1i+c1i
				r2[j], i2[j] = a1r-c1r, a1i-c1i
				r1[j], i1[j] = b1r+d1i, b1i-d1r
				r3[j], i3[j] = b1r-d1i, b1i+d1r
			}
		}
		h *= 4
	}
}

// real transforms 2n real samples into n+1 bins.
func (f *spcFFT) real(x, re, im []float32) {
	n := f.n
	x, re, im = x[:2*n], re[:n+1], im[:n+1]
	for i := 0; i < n; i++ {
		re[i], im[i] = x[2*i], x[2*i+1]
	}
	f.forward(re, im)
	r0, i0 := re[0], im[0]
	re[0], im[0] = r0+i0, 0
	re[n], im[n] = r0-i0, 0
	for i, j := 1, n-1; i <= j; i, j = i+1, j-1 {
		er, ei := (re[i]+re[j])*0.5, (im[i]-im[j])*0.5
		or, oi := (im[i]+im[j])*0.5, (re[j]-re[i])*0.5
		c, s := f.cosr[i], f.sinr[i]
		tr, ti := or*c-oi*s, or*s+oi*c
		re[i], im[i] = er+tr, ei+ti
		re[j], im[j] = er-tr, ti-ei
	}
}

// inverse is the exact inverse of real. re and im are overwritten.
func (f *spcFFT) inverse(re, im, x []float32) {
	n := f.n
	x, re, im = x[:2*n], re[:n+1], im[:n+1]
	r0, rn := re[0], re[n]
	re[0], im[0] = (r0+rn)*0.5, (r0-rn)*0.5
	for i, j := 1, n-1; i <= j; i, j = i+1, j-1 {
		er, ei := (re[i]+re[j])*0.5, (im[i]-im[j])*0.5
		tr, ti := (re[i]-re[j])*0.5, (im[i]+im[j])*0.5
		c, s := f.cosr[i], -f.sinr[i]
		or, oi := tr*c-ti*s, tr*s+ti*c
		re[i], im[i] = er-oi, ei+or
		re[j], im[j] = er+oi, or-ei
	}
	// inverse complex transform by swapping real and imaginary parts
	f.forward(im[:n], re[:n])
	g := 1 / float32(n)
	for i := 0; i < n; i++ {
		x[2*i], x[2*i+1] = re[i]*g, im[i]*g
	}
}

// spcHann is a periodic Hann window.
func spcHann(n int) []float32 {
	w := make([]float32, n)
	for i := range w {
		w[i] = float32(0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n)))
	}
	return w
}
