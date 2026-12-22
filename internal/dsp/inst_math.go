package dsp

import "math"

const sinBits = 12
const sinSize = 1 << sinBits

var sinTab [sinSize + 1]float64

func init() {
	for i := range sinTab {
		sinTab[i] = math.Sin(2 * math.Pi * float64(i) / sinSize)
	}
}

// fsin is sin(2*pi*p) for p in cycles, p > -4096. Error is below 3e-7.
func fsin(p float64) float64 {
	x := (p + 4096) * sinSize
	i := int(x)
	f := x - float64(i)
	i &= sinSize - 1
	a := sinTab[i]
	return a + (sinTab[i+1]-a)*f
}

// fexp2 is 2^x with a relative error below 1e-7.
func fexp2(x float64) float64 {
	if x < -1000 {
		return 0
	}
	if x > 1000 {
		x = 1000
	}
	n := math.Floor(x + 0.5)
	f := x - n
	p := 1 + f*(0.6931471806+f*(0.2402264689+f*(0.0555033471+f*(0.0096183547+f*(0.0013395231+f*0.0001546973)))))
	return p * math.Float64frombits(uint64(int64(n)+1023)<<52)
}

// noteHz converts a 12-tone note number (fractional) to Hz.
func noteHz(n float64) float64 { return 440 * fexp2((n-69)/12) }

func hzNote(hz float64) float64 { return 69 + 12*math.Log2(hz/440) }

func seedRand(seed uint64) Rand {
	if seed == 0 {
		seed = 0x9E3779B97F4A7C15
	}
	r := Rand{s: seed}
	r.Next()
	r.Next()
	return r
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func frac(x float64) float64 { return x - math.Floor(x) }

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// instFFT is an in-place radix-2 transform; inverse is unscaled.
func instFFT(re, im []float64, inverse bool) {
	n := len(re)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	sign := -1.0
	if inverse {
		sign = 1
	}
	for size := 2; size <= n; size <<= 1 {
		half, step := size/2, 1/float64(size)
		for k := 0; k < half; k++ {
			a := 2 * math.Pi * float64(k) * step
			wr, wi := math.Cos(a), sign*math.Sin(a)
			for s := k; s < n; s += size {
				t := s + half
				xr, xi := re[t]*wr-im[t]*wi, re[t]*wi+im[t]*wr
				re[t], im[t] = re[s]-xr, im[s]-xi
				re[s] += xr
				im[s] += xi
			}
		}
	}
}

// halfband2 halves the rate of a 2x oversampled signal.
type halfband2 struct{ h [hbTaps - 1 + 2*tickN]float64 }

const hbTaps = 47

var hbCoef [hbTaps]float64

func init() {
	c := float64(hbTaps-1) / 2
	sum := 0.0
	for i := range hbCoef {
		x := float64(i) - c
		s := 0.5
		if x != 0 {
			s = math.Sin(math.Pi*x/2) / (math.Pi * x)
		}
		hbCoef[i] = s * kaiser(x/(c+1), 8)
		sum += hbCoef[i]
	}
	for i := range hbCoef {
		hbCoef[i] /= sum
	}
}

func kaiser(x, beta float64) float64 {
	if x <= -1 || x >= 1 {
		return 0
	}
	return bessel0(beta*math.Sqrt(1-x*x)) / bessel0(beta)
}

func bessel0(x float64) float64 {
	s, t := 1.0, 1.0
	for k := 1; k < 40; k++ {
		t *= (x / 2 / float64(k)) * (x / 2 / float64(k))
		s += t
	}
	return s
}

// process reads 2n samples from in and writes n to out.
func (b *halfband2) process(in, out []float64) {
	const c = (hbTaps - 1) / 2
	copy(b.h[hbTaps-1:], in)
	for i := range out {
		w := b.h[2*i+1 : 2*i+1+hbTaps]
		y := hbCoef[c] * w[c]
		for k := 1; k <= c; k += 2 {
			y += hbCoef[c+k] * (w[c+k] + w[c-k])
		}
		out[i] = y
	}
	copy(b.h[:hbTaps-1], b.h[len(in):len(in)+hbTaps-1])
}

// stepAfter and stepBefore are the band-limiting residuals of a unit step that
// happened a samples (0-1) before the current sample.
func stepAfter(a float64) float64  { return -(1 - a) * (1 - a) / 2 }
func stepBefore(a float64) float64 { return a * a / 2 }
