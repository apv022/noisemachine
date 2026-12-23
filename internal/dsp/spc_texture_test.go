package dsp

import (
	"math"
	"testing"
)

func TestTexturePitches(t *testing.T) {
	for _, tc := range []struct {
		kind   string
		params Params
		want   float64
	}{
		{"octaver", nil, 220}, {"octaver", Params{"octave": 1}, 880}, {"pitchshift", Params{"semitones": 12}, 880},
	} {
		e := spcMake(t, tc.kind, tc.params)
		x := spcSine(440, .3, 48000)
		spcRun(e, x, spcCopy(x), 64)
		got := spcPeakHz(x[6000:], 100, 1200)
		if math.Abs(got-tc.want) > 2 {
			t.Fatalf("%s %v: %v", tc.kind, tc.params, got)
		}
	}
}
func TestTextureSignals(t *testing.T) {
	for _, typ := range []string{"vocoder", "formant", "granular", "resonator", "comb", "detune"} {
		e := spcMake(t, typ, nil)
		x := spcNoise(17, .3, 48000)
		y := spcCopy(x)
		spcRun(e, y, spcCopy(x), 64)
		if spcRMS(y) < .001 {
			t.Fatal(typ, "silent")
		}
		for i := range x {
			x[i] -= y[i]
		}
		if spcRMS(x) < .005 {
			t.Fatal(typ, "bypassed")
		}
	}
}
