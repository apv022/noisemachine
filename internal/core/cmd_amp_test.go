package core

import (
	"math"
	"testing"
)

func TestGuitarAndTuner(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", Args{"kind": "audio"})
	ex(t, e, "clip.generate", Args{"track": "t1", "type": "tone", "hz": 220.})
	r := ex(t, e, "asset.tuner", Args{"asset": "a1"}).Result.(map[string]any)
	if r["note"] != "A3" || math.Abs(r["cents"].(float64)) > 1 {
		t.Fatal(r)
	}
	levels := map[float64]bool{}
	for _, model := range []string{"clean", "crunch", "lead", "bass"} {
		ex(t, e, "chain.apply", Args{"track": "t1", "name": "guitar/" + model})
		m := ex(t, e, "master.analyze", nil).Result.(mixReport)
		if m.Stats.LUFS < -55 || m.Stats.TruePeakDBFS > 0 || levels[m.Stats.LUFS] {
			t.Fatal(model, m.Stats)
		}
		levels[m.Stats.LUFS] = true
		ex(t, e, "undo", nil)
	}
}
