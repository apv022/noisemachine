package core

import (
	"math"
	"path/filepath"
	"testing"
)

func TestPrintTrack(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"instrument": "keys"})
	ex(t, e, "track.set", map[string]any{"track": "t1", "gain": -8, "pan": -.2})
	ex(t, e, "chord.add", map[string]any{"name": "Am7", "start": 0, "length": 4})
	ex(t, e, "chord.to-clip", map[string]any{"track": "t1", "style": "arpeggio"})
	ex(t, e, "fx.add", map[string]any{"track": "t1", "type": "eq"})
	read := func(name string) []float32 {
		ex(t, e, "render.export", map[string]any{"name": name, "bits": 32, "tail": "none", "end": 4})
		b, err := readWAV(filepath.Join(e.Store.Dir, "renders", name, "mix.wav"))
		if err != nil {
			t.Fatal(err)
		}
		return b.Channels[0]
	}
	before := read("original")
	check := func(name string) {
		after := read(name)
		var diff, signal float64
		for i, x := range before {
			diff += math.Pow(float64(x-after[i]), 2)
			signal += float64(x * x)
		}
		if signal == 0 || diff/signal > 1e-8 {
			t.Fatalf("%s residual %g", name, diff/signal)
		}
	}
	args := map[string]any{"track": "t1"}
	ex(t, e, "track.freeze", args)
	check("frozen")
	ex(t, e, "track.unfreeze", args)
	check("thawed")
	ex(t, e, "track.bounce", args)
	check("printed")
	t2 := e.Project().Tracks[1]
	ex(t, e, "clip.split", map[string]any{"ids": t2.Clips[0].ID, "at": 2})
	ex(t, e, "clip.join", map[string]any{"track": t2.ID})
	check("joined")
	ex(t, e, "undo", nil)
	if len(e.Project().Tracks[1].Clips) != 2 {
		t.Fatal("join undo")
	}
	ex(t, e, "undo", nil)
	ex(t, e, "undo", nil)
	if len(e.Project().Tracks) != 1 || e.Project().Tracks[0].Mute {
		t.Fatal("bounce undo")
	}
}
