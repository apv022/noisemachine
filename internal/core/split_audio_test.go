package core

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/apv022/noisemachine/internal/render"
	"github.com/apv022/noisemachine/internal/store"
)

func TestSplitAudioPreservesRenderedSignal(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		name := "forward"
		if reverse {
			name = "reverse"
		}
		t.Run(name, func(t *testing.T) {
			e := newEngine(t)
			ex(t, e, "project.set", map[string]any{"tempo": 120.0})
			src := filepath.Join(t.TempDir(), "chirp.wav")
			samples := make([]float32, 48000*5)
			for i := range samples {
				x := float64(i) / 48000
				samples[i] = float32(.3 * math.Sin(2*math.Pi*(110*x+37*x*x)))
			}
			w, err := render.CreateWAV(src, 48000, 16, false)
			if err != nil {
				t.Fatal(err)
			}
			if err = w.WriteFrames(samples, samples); err != nil {
				t.Fatal(err)
			}
			if err = w.Close(); err != nil {
				t.Fatal(err)
			}
			a := idOfResult(t, ex(t, e, "asset.import", map[string]any{"path": src}))
			track := idOfResult(t, ex(t, e, "track.add", map[string]any{"kind": "audio"}))
			clip := idOfResult(t, ex(t, e, "clip.add", map[string]any{"track": track, "asset": a, "start": 0.0, "length": 4.0}))
			ex(t, e, "clip.set", map[string]any{"clip": clip, "reverse": reverse, "pitch": 12.0, "fadeIn": .1, "fadeOut": .15, "gainPoints": []map[string]any{{"at": 0., "db": -8.}, {"at": 2., "db": 0.}}})
			assetPath := filepath.Join(e.Store.Dir, e.Project().Assets[0].File)
			read := func(path string) []byte {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			wav := func(name string) []byte {
				t.Helper()
				ex(t, e, "render.export", map[string]any{"name": name})
				return read(filepath.Join(e.Store.Dir, "renders", name, "mix.wav"))
			}
			source, before := read(assetPath), wav("before")
			denied := e.Exec(context.Background(), Request{Command: "clip.split", Args: map[string]any{"ids": clip, "at": 0.05}})
			if denied.OK || len(e.Project().Tracks[0].Clips) != 1 || !bytes.Equal(before, wav("rejected")) {
				t.Fatal("cut through a fade was not rejected without a side effect")
			}
			ex(t, e, "clip.split", map[string]any{"ids": clip, "at": 1.5})
			st, p, err := store.Open(e.Store.Dir)
			if err != nil {
				t.Fatal(err)
			}
			e = New(st, p)
			cs := e.Project().Tracks[0].Clips
			if len(cs) != 2 || cs[0].Length != 1.5 || cs[1].Start != 1.5 || cs[1].Length != 2.5 {
				t.Fatalf("wrong split: %+v", cs)
			}
			if after := wav("after"); !bytes.Equal(before, after) {
				t.Fatal("rendered chirp or original edge fades changed")
			}
			if !bytes.Equal(source, read(assetPath)) {
				t.Fatal("source changed")
			}
			ex(t, e, "undo", nil)
			if len(e.Project().Tracks[0].Clips) != 1 || !bytes.Equal(before, wav("undo")) {
				t.Fatal("undo did not restore the pre-split clip")
			}
		})
	}
}
