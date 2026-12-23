package dsp

import (
	"github.com/apv022/noisemachine/internal/catalog"
	"math"
	"testing"
)

func TestFMAlgorithms(t *testing.T) {
	for i, a := range fmAlgos {
		if a.out == 0 || a.fbFrom < 0 || a.fbFrom > 5 || a.fbInto < 0 || a.fbInto > 5 {
			t.Fatal(i + 1)
		}
		for j, m := range a.mod {
			if m&((1<<(j+1))-1) != 0 {
				t.Fatalf("cyclic algorithm %d", i+1)
			}
		}
		in, _ := mkInst(t, "fm6", 48000, map[string]float64{"algorithm": float64(i + 1)})
		l, r := play(in, 48000, .4, []tnote{{off: .3, pitch: 60, vel: .8}})
		if !(rmsOf(l) > .001 && peakOf(l, r) < 1) {
			t.Fatal(i + 1)
		}
	}
}

func TestFMPrograms(t *testing.T) {
	lo, hi := 0., -200.
	for _, p := range catalog.Presets("fm6") {
		in, _ := mkInst(t, "fm6", 48000, p.Params)
		l, r := play(in, 48000, 1.2, []tnote{{off: .85, pitch: 60, vel: .85}, {off: .85, pitch: 64, vel: .85}, {off: .85, pitch: 67, vel: .85}})
		db := 20 * math.Log10(rmsOf(l))
		t.Log(p.Name, db, peakOf(l, r))
		if !(db > -45 && peakOf(l, r) < 1) {
			t.Errorf("bad level: %s", p.Name)
		}
		lo, hi = min(lo, db), max(hi, db)
	}
	if hi-lo > 3 {
		t.Fatalf("FM preset spread %.2f dB", hi-lo)
	}
}
