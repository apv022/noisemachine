package core

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/store"
)

func TestAudioTrimKeepsRenderedSourceInPlace(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		name := "forward"
		if reverse {
			name = "reverse"
		}
		t.Run(name, func(t *testing.T) {
			e := newEngine(t)
			ex(t, e, "project.set", map[string]any{"tempo": 120.0})
			src := filepath.Join(t.TempDir(), "tone.wav")
			writeTone(t, src, 6)
			asset := idOfResult(t, ex(t, e, "asset.import", map[string]any{"path": src}))
			track := idOfResult(t, ex(t, e, "track.add", map[string]any{"kind": "audio"}))
			clip := idOfResult(t, ex(t, e, "clip.add", map[string]any{"track": track, "asset": asset, "start": 0.0, "length": 8.0}))
			ex(t, e, "clip.set", map[string]any{"clip": clip, "pitch": 12.0, "reverse": reverse, "length": 5.0})
			assetPath := filepath.Join(e.Store.Dir, e.Project().Assets[0].File)
			beforeBytes, err := os.ReadFile(assetPath)
			if err != nil {
				t.Fatal(err)
			}
			read := func(e *Engine, label string) *audio.Buffer {
				t.Helper()
				ex(t, e, "render.export", map[string]any{"name": label})
				f, err := os.Open(filepath.Join(e.Store.Dir, "renders", label, "mix.wav"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				b, _, err := audio.DecodeWAV(f, audio.DefaultLimits)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			before := read(e, "before")
			ex(t, e, "clip.trim", map[string]any{"clip": clip, "start": 1.0, "end": 4.0})
			st, p, err := store.Open(e.Store.Dir)
			if err != nil {
				t.Fatal(err)
			}
			e = New(st, p)
			cl := e.Project().Tracks[0].Clips[0]
			if cl.Start != 1 || cl.Length != 3 || cl.Offset != 1 {
				t.Fatalf("wrong trim placement: %+v", cl)
			}
			after := read(e, "trimmed")
			n, sum, peak := 0, 0.0, 0.0
			for i := int(0.75 * float64(before.SampleRate)); i < int(1.75*float64(before.SampleRate)); i++ {
				d := float64(before.Channels[0][i] - after.Channels[0][i])
				sum += d * d
				n++
				peak = math.Max(peak, math.Abs(float64(after.Channels[0][i])))
			}
			if rms := math.Sqrt(sum / float64(n)); rms > 0.0001 || peak < 0.01 {
				t.Fatalf("overlap shifted or silent: delta RMS %.8f, peak %.6f", rms, peak)
			}
			ex(t, e, "undo", nil)
			cl = e.Project().Tracks[0].Clips[0]
			if cl.Start != 0 || cl.Length != 5 || cl.Offset != 0 {
				t.Fatalf("undo did not restore edit: %+v", cl)
			}
			afterBytes, err := os.ReadFile(assetPath)
			if err != nil || !bytes.Equal(beforeBytes, afterBytes) {
				t.Fatal("trim changed the stored source asset")
			}
		})
	}
}
