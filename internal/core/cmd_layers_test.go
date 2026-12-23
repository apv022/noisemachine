package core

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/catalog"
)

func TestVocalLayers(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "project.set", map[string]any{"key": "C", "scale": "major", "tempo": 120})
	b := analysis.Sing(48000, 1.4, .004, 43, []analysis.SungNote{{Start: .2, Dur: 1, Pitch: 60, Vowel: 'a'}})
	path := filepath.Join(t.TempDir(), "voice.wav")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = audio.EncodeWAV(f, b, audio.EncodeOptions{BitDepth: 24})
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	ex(t, e, "asset.import", map[string]any{"path": path})
	ex(t, e, "record.add-take", map[string]any{"asset": "a1"})
	ex(t, e, "vocal.detect", map[string]any{"clip": "c1"})
	ex(t, e, "vocal.harmony", map[string]any{"clip": "c1"})
	ex(t, e, "vocal.double", map[string]any{"clip": "c1"})
	ex(t, e, "vocal.align", map[string]any{"clip": "c3", "guide": "c1"})
	p := e.Project()
	if len(p.Tracks) != 3 || p.Tracks[1].Clips[0].PitchEdits[0].Target != 64 || math.Abs(p.Tracks[2].Clips[0].PitchEdits[0].Shift+.018) > .0001 {
		t.Fatal("wrong scale or alignment")
	}
	ex(t, e, "render.export", map[string]any{"name": "layered"})
	for i := 0; i < 3; i++ {
		ex(t, e, "undo", nil)
	}
	if len(e.Project().Tracks) != 1 {
		t.Fatal("layer undo")
	}
	for _, ch := range catalog.Chains() {
		if ch.Use != "vocal" {
			continue
		}
		t.Run(ch.Name, func(t *testing.T) {
			ex(t, e, "vocal.chain", map[string]any{"track": "t1", "name": ch.Name})
			if len(e.Project().Tracks[0].Inserts) != len(ch.Steps) {
				t.Fatal("missing inserts")
			}
			ex(t, e, "render.export", map[string]any{"name": ch.Name, "tail": "none"})
			f, err := os.Open(filepath.Join(e.Store.Dir, "renders", ch.Name, "mix.wav"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			buf, _, err := audio.DecodeWAV(f, audio.DefaultLimits)
			if err != nil {
				t.Fatal(err)
			}
			peak := 0.
			for _, x := range buf.Channels[0] {
				peak = max(peak, math.Abs(float64(x)))
			}
			if peak < .001 || peak >= .99999 {
				t.Errorf("peak %.4f", peak)
			}
			ex(t, e, "undo", nil)
			if len(e.Project().Tracks[0].Inserts) != 0 {
				t.Fatal("chain undo")
			}
		})
	}
}
