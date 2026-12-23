package core

import (
	"github.com/apv022/noisemachine/internal/catalog"
	"testing"
)

func TestStudioKit(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"instrument": "drumkit2"})
	ex(t, e, "track.add", map[string]any{"kind": "bus"})
	ex(t, e, "clip.add", map[string]any{"track": "t1", "length": 8})
	ex(t, e, "pattern.generate", map[string]any{"clip": "c1", "style": "four-floor", "bars": 2})
	for _, k := range catalog.Presets("drumkit2") {
		ex(t, e, "instrument.set", map[string]any{"track": "t1", "preset": k.Name})
		m := ex(t, e, "master.analyze", nil).Result.(mixReport)
		t.Log(k.Name, m.Stats.LUFS, m.Stats.TruePeakDBFS)
		if m.Stats.LUFS < -19.5 || m.Stats.LUFS > -16.5 || m.Stats.TruePeakDBFS > 0 {
			t.Error(k.Name)
		}
	}
	measure := func() float64 { return ex(t, e, "master.analyze", nil).Result.(mixReport).Stats.RMSDBFS }
	base := measure()
	ex(t, e, "drum.output", map[string]any{"track": "t1", "part": "kick", "bus": "t2"})
	ex(t, e, "track.set", map[string]any{"track": "t2", "mute": true})
	if measure() >= base {
		t.Fatal("kick not routed")
	}
	ex(t, e, "undo", nil)
	ex(t, e, "undo", nil)
	if measure() != base {
		t.Fatal("output undo")
	}
}
