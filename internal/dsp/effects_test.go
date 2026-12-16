package dsp

import (
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/catalog"
)

func sineGainDB(t *testing.T, e Effect, hz float64) float64 {
	t.Helper()
	const fs, n = 48000.0, 48000
	l, r := make([]float32, n), make([]float32, n)
	for i := range l {
		v := float32(0.5 * math.Sin(2*math.Pi*hz*float64(i)/fs))
		l[i], r[i] = v, v
	}
	e.Process(l, r)
	var s float64
	for _, v := range l[n/2:] {
		s += float64(v) * float64(v)
	}
	rms := math.Sqrt(s / float64(n/2))
	return 20 * math.Log10(rms/(0.5/math.Sqrt2))
}

// The resonant filter's default must be the low-pass its catalog entry names.
func TestFilterDefaultIsLowpass(t *testing.T) {
	var k *catalog.Kind
	for _, x := range catalog.Effects() {
		if x.Type == "filter" {
			k = x
		}
	}
	var typ catalog.Param
	for _, p := range k.Params {
		if p.Name == "type" {
			typ = p
		}
	}
	if typ.Options[int(typ.Default)] != "lowpass" {
		t.Fatalf("catalog default filter type is %q", typ.Options[int(typ.Default)])
	}
	mk := func(cutoff float64) Effect {
		e, _ := NewEffect("filter", 48000, 1)
		e.SetParams(Params{"cutoff": cutoff, "resonance": 0.2}, 120)
		return e
	}
	if g := sineGainDB(t, mk(1000), 80); g < -1.5 {
		t.Errorf("80 Hz through a 1 kHz default filter lost %.1f dB", -g)
	}
	if g := sineGainDB(t, mk(1000), 8000); g > -24 {
		t.Errorf("8 kHz through a 1 kHz default filter only lost %.1f dB", -g)
	}
}
