package dsp

import (
	"math"
	"testing"
)

func TestRhythmFX(t *testing.T) {
	for _, typ := range []string{"stutter", "beatrepeat", "reverser", "tapestop", "trancegate", "stepfilter", "lofi", "radio"} {
		e := spcMake(t, typ, nil)
		x := spcNoise(4, .4, 48000)
		y := spcCopy(x)
		spcRun(e, y, spcCopy(x), 64)
		if spcRMS(y) < .01 {
			t.Fatal(typ, "silent")
		}
		switch typ {
		case "beatrepeat":
			if y[13000] != x[1000] || y[25000] != x[1000] {
				t.Fatal("beat division")
			}
		case "stutter":
			if y[13000] != x[1000] || y[16000] != x[1000] {
				t.Fatal("stutter subdivision")
			}
		case "reverser":
			if y[13000] != x[10999] {
				t.Fatal("reverse position")
			}
		case "lofi":
			if y[0] != y[5] || math.Mod(float64(y[0])*128, 1) != 0 {
				t.Fatal("quantization")
			}
		case "trancegate":
			if y[10000] != 0 || y[1500] != x[1500] {
				t.Fatal("gate")
			}
		}
	}
}
