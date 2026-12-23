package core

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
)

func TestWarpCompUndo(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "project.set", map[string]any{"tempo": 120})
	ex(t, e, "track.add", map[string]any{"kind": "audio"})
	for _, name := range []string{"alternate", "base"} {
		b := audio.NewBuffer(48000, 1, 96000)
		for j := range b.Channels[0] {
			if name == "alternate" || j >= 48000 {
				b.Channels[0][j] = float32(.3 * math.Sin(2*math.Pi*220*float64(j)/48000))
			}
		}
		path := filepath.Join(t.TempDir(), name+".wav")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = audio.EncodeWAV(f, b, audio.EncodeOptions{BitDepth: 24})
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		a := idOfResult(t, ex(t, e, "asset.import", map[string]any{"path": path}))
		ex(t, e, "record.add-take", map[string]any{"track": "t1", "asset": a})
	}
	ex(t, e, "warp.set", map[string]any{"clip": "c2", "markers": []map[string]any{{"src": 1, "at": 3}}})
	ex(t, e, "clip.comp", map[string]any{"clip": "c2", "parts": []map[string]any{{"clip": "c1", "from": .5, "to": 1}}})
	check := func(name string, comp, warped bool) {
		t.Helper()
		ex(t, e, "render.export", map[string]any{"name": name, "tail": "none"})
		f, err := os.Open(filepath.Join(e.Store.Dir, "renders", name, "mix.wav"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		b, _, err := audio.DecodeWAV(f, audio.DefaultLimits)
		if err != nil {
			t.Fatal(err)
		}
		for sec, want := range map[float64]bool{.1: false, .35: comp, .8: false, 1.2: !warped, 1.65: true} {
			i := int(sec * 48000)
			peak := 0.
			for _, x := range b.Channels[0][i : i+480] {
				peak = max(peak, math.Abs(float64(x)))
			}
			if (peak > .1) != want {
				t.Errorf("%s at %g seconds peak %g want sound %v", name, sec, peak, want)
			}
		}
	}
	check("both", true, true)
	ex(t, e, "undo", nil)
	check("warp", false, true)
	ex(t, e, "undo", nil)
	check("original", false, false)
}
