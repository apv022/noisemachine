package codec

import (
	"math"
	"math/cmplx"
	"testing"
)

// spectrum returns the noise density in dB re one TPDF-dithered step in
// bands of a quantiser fed with a quiet tone.
func noiseBands(t *testing.T, kind string, rate int, bands [][2]float64) []float64 {
	const n = 4096
	q, err := NewQuantizer(16, kind, rate, 1, 7)
	if err != nil {
		t.Fatal(err)
	}
	in := make([]float32, n)
	out := make([]int32, n)
	pw := make([]float64, n/2+1)
	const rounds = 60
	for r := 0; r < rounds; r++ {
		for i := range in {
			in[i] = float32(.0004 * math.Sin(2*math.Pi*441*float64(r*n+i)/float64(rate)))
		}
		q.Quantize(0, in, out)
		x := make([]complex128, n)
		for i := range x {
			w := .5 - .5*math.Cos(2*math.Pi*float64(i)/n)
			x[i] = complex((float64(out[i])-float64(in[i])*32768)*w, 0)
		}
		fft(x)
		for k := range pw {
			pw[k] += real(x[k])*real(x[k]) + imag(x[k])*imag(x[k])
		}
	}
	res := make([]float64, len(bands))
	for i, b := range bands {
		var s float64
		c := 0
		for k := range pw {
			if f := float64(k) * float64(rate) / n; f >= b[0] && f < b[1] {
				s += pw[k]
				c++
			}
		}
		// A white TPDF-dithered quantiser has a variance of 1/4 step.
		res[i] = 10 * math.Log10(s/float64(c)/rounds/(n*.375)/.25)
	}
	return res
}

func fft(x []complex128) {
	n := len(x)
	if n == 1 {
		return
	}
	a, b := make([]complex128, n/2), make([]complex128, n/2)
	for i := range a {
		a[i], b[i] = x[2*i], x[2*i+1]
	}
	fft(a)
	fft(b)
	for k := range a {
		w := cmplx.Rect(1, -2*math.Pi*float64(k)/float64(n)) * b[k]
		x[k], x[k+n/2] = a[k]+w, a[k]-w
	}
}

func TestDitherNoiseSpectra(t *testing.T) {
	for _, rate := range []int{44100, 48000, 96000} {
		bands := [][2]float64{{100, 1000}, {2500, 4500}, {10000, 13000}, {.41 * float64(rate), .49 * float64(rate)}}
		flat := noiseBands(t, "tpdf", rate, bands)
		hp := noiseBands(t, "highpass", rate, bands)
		soft := noiseBands(t, "shaped", rate, bands)
		hard := noiseBands(t, "shaped-strong", rate, bands)
		t.Logf("%d Hz: tpdf %.1f, highpass %.1f, shaped %.1f, strong %.1f", rate, flat, hp, soft, hard)
		for i, v := range flat {
			if math.Abs(v) > .7 {
				t.Errorf("%d Hz: flat dither is %.1f dB off in band %d", rate, v, i)
			}
		}
		if hp[0] > -3.5 || hp[3] < hp[0]+3 {
			t.Errorf("%d Hz: highpass dither does not rise: %.1f", rate, hp)
		}
		if soft[1] > -4.5 || hard[1] > -13 || hard[1] > soft[1]-4 {
			t.Errorf("%d Hz: noise where hearing is keenest: shaped %.1f, strong %.1f", rate, soft[1], hard[1])
		}
		if soft[3] < 2 || hard[3] < 4 || hard[3] > 30 {
			t.Errorf("%d Hz: noise is not moved to the top: shaped %.1f, strong %.1f", rate, soft[3], hard[3])
		}
	}
}

func TestDitherKeepsQuietTones(t *testing.T) {
	// A tone of 0.4 steps vanishes without dither and survives with it.
	const n = 1 << 16
	in := make([]float32, n)
	for i := range in {
		in[i] = float32(.4 / 32768 * math.Sin(2*math.Pi*1000*float64(i)/48000))
	}
	for _, kind := range Dithers {
		q, _ := NewQuantizer(16, kind, 48000, 1, 1)
		out := make([]int32, n)
		q.Quantize(0, in, out)
		var re float64
		for i, v := range out {
			re += float64(v) * math.Sin(2*math.Pi*1000*float64(i)/48000) * 2 / n
		}
		if kind == "none" && re != 0 || kind != "none" && math.Abs(re-.4) > .03 {
			t.Errorf("%s: tone comes out at %.3f steps", kind, re)
		}
	}
}

func TestQuantizerLimitsAndSeeds(t *testing.T) {
	for _, kind := range Dithers {
		for _, bits := range []int{16, 24} {
			a, _ := NewQuantizer(bits, kind, 44100, 1, 5)
			b, _ := NewQuantizer(bits, kind, 44100, 1, 5)
			in := make([]float32, 5000)
			for i := range in {
				in[i] = float32(3 * math.Sin(float64(i)*.7))
			}
			in[7] = float32(math.NaN())
			x, y := make([]int32, len(in)), make([]int32, len(in))
			a.Quantize(0, in, x)
			b.Quantize(0, in[:100], y[:100])
			b.Quantize(0, in[100:], y[100:])
			full := int32(1) << (bits - 1)
			for i := range x {
				if x[i] != y[i] {
					t.Fatalf("%s: not repeatable", kind)
				}
				if x[i] < -full || x[i] >= full {
					t.Fatalf("%s: %d is outside %d bits", kind, x[i], bits)
				}
			}
			if a.Clipped() == 0 {
				t.Errorf("%s: clipping not counted", kind)
			}
		}
	}
}
