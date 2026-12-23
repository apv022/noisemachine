package core

import (
	"github.com/apv022/noisemachine/internal/catalog"
	"math"
	"testing"
)

func TestMatchedPreset(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", Args{"instrument": "drums", "preset": "boom-kit"})
	ex(t, e, "clip.add", Args{"track": "t1", "length": 8.})
	ex(t, e, "pattern.generate", Args{"clip": "c1", "style": "four-floor", "bars": 2.})
	measure := func() float64 { return ex(t, e, "master.analyze", nil).Result.(mixReport).Stats.RMSDBFS }
	old := measure()
	ex(t, e, "instrument.set", Args{"track": "t1", "preset": "drums/boom-kit", "matchLevel": true})
	db, _ := catalog.PresetTrim("drums/boom-kit")
	if math.Abs(measure()-old-db) > .05 {
		t.Fatal("render did not reflect trim")
	}
	ex(t, e, "undo", nil)
	if measure() != old {
		t.Fatal("undo")
	}
}
