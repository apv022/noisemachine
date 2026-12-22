package dsp

import (
	"math"
	"testing"
)

func TestOversamplerIsFlatAndLatencyIsExact(t *testing.T) {
	for _, f := range []int{1, 2, 4, 8} {
		o := NewOversampler(f)
		const n = 4096
		for _, hz := range []float64{100, 1000, 10000, 19000} {
			var worst float64
			for i := 0; i < n; i++ {
				w := 2 * math.Pi * hz / 48000
				var b [8]float64
				o.Up(math.Sin(w*float64(i)), &b)
				y := o.Down(&b)
				if i > 600 {
					worst = max(worst, math.Abs(y-math.Sin(w*float64(i-o.Latency()))))
				}
			}
			if worst > 2e-3 {
				t.Errorf("%dx at %g Hz: error %g (latency %d)", f, hz, worst, o.Latency())
			}
		}
	}
}

func TestOversamplerRejectsImages(t *testing.T) {
	// a tone put in at the high rate above the base Nyquist must vanish
	o := NewOversampler(4)
	var e float64
	for i := 0; i < 8000; i++ {
		var b [8]float64
		for k := 0; k < 4; k++ {
			b[k] = math.Sin(2 * math.Pi * 30000 / 192000 * float64(4*i+k))
		}
		if y := o.Down(&b); i > 500 {
			e = max(e, math.Abs(y))
		}
	}
	if dbOf(e) > -80 {
		t.Errorf("30 kHz folds back at %.1f dB", dbOf(e))
	}
}

func TestTruePeakReading(t *testing.T) {
	// fs/4 sine sampled at 45 degrees: samples peak at -3 dB, the wave at 0
	var tp TruePeak
	var pk float64
	for i := 0; i < 1000; i++ {
		v := tp.Next(math.Sin(math.Pi/2*float64(i) + math.Pi/4))
		if i > 100 {
			pk = max(pk, v)
		}
	}
	if d := dbOf(pk); math.Abs(d) > 0.1 {
		t.Errorf("true peak reads %.2f dB, want 0", d)
	}
}
