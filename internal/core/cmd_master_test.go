package core

import (
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
)

func TestMasterCommands(t *testing.T) {
	e := newEngine(t)
	fail(t, e, "master.auto", nil)
	if len(e.Project().Master.Inserts) > 0 {
		t.Fatal("failed auto changed project")
	}
	ex(t, e, "track.add", map[string]any{"instrument": "keys"})
	ex(t, e, "chord.add", map[string]any{"name": "Am7", "start": 0, "length": 8})
	ex(t, e, "chord.to-clip", map[string]any{"track": "t1", "style": "arpeggio"})
	ex(t, e, "mix.auto", nil)
	ex(t, e, "master.chain", map[string]any{"style": "warm"})
	ex(t, e, "master.auto", map[string]any{"target": "streaming"})
	r := ex(t, e, "master.analyze", nil).Result.(mixReport)
	if math.Abs(r.Stats.LUFS+14) > .3 || r.Stats.TruePeakDBFS > -1 {
		t.Fatal(r)
	}
	ex(t, e, "undo", nil)
	if len(e.Project().Master.Inserts) != 3 {
		t.Fatal("incorrect undo")
	}
}

func TestPhaseFinding(t *testing.T) {
	b := audio.NewBuffer(48000, 2, 48000)
	for i := range b.Channels[0] {
		x := float32(.2 * math.Sin(2*math.Pi*440*float64(i)/48000))
		b.Channels[0][i] = x
		b.Channels[1][i] = -x
	}
	r := inspectMix(b)
	if r.Correlation > -.999 || len(r.Findings) == 0 {
		t.Fatal(r)
	}
}
