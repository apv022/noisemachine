package dsp

import (
	"github.com/apv022/noisemachine/internal/catalog"
	"math"
	"testing"
)

func TestStudioLevels(t *testing.T) {
	lo, hi := 0., -200.
	for _, id := range catalog.StudioVoices {
		if len(catalog.Presets(id)) != 20 {
			t.Fatal(id)
		}
		for _, p := range catalog.Presets(id) {
			in, _ := mkInst(t, id, 48000, p.Params)
			l, r := play(in, 48000, 1.2, []tnote{{off: .85, pitch: 60, vel: .85}, {off: .85, pitch: 64, vel: .85}, {off: .85, pitch: 67, vel: .85}})
			db := 20 * math.Log10(rmsOf(l))
			t.Log(p.Name, db, peakOf(l, r))
			if !(db > -45 && peakOf(l, r) < 1) {
				t.Errorf("bad level: %s", p.Name)
			}
			lo, hi = min(lo, db), max(hi, db)
		}
	}
	if hi-lo > 3 {
		t.Fatalf("preset spread %.2f dB", hi-lo)
	}
}
