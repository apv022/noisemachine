package core

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The guide can unmute an isolated preview without changing the saved mix.
func TestGuidedComparison(t *testing.T) {
	e := newEngine(t)
	path := filepath.Join(t.TempDir(), "original.wav")
	writeTone(t, path, 1)
	asset := idOfResult(t, ex(t, e, "asset.import", map[string]any{"path": path}))
	raw := idOfResult(t, ex(t, e, "track.add", map[string]any{"kind": "audio"}))
	take := idOfResult(t, ex(t, e, "clip.add", map[string]any{"track": raw, "asset": asset}))
	preview := func(id string) []byte {
		t.Helper()
		rev := e.Revision()
		ex(t, e, "render.preview", map[string]any{"onlyClip": id})
		if e.Revision() != rev {
			t.Fatal("preview changed project")
		}
		b, err := os.ReadFile(filepath.Join(e.Store.Dir, "renders", "preview.wav"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	original := preview(take)
	track := idOfResult(t, ex(t, e, "track.add", map[string]any{"instrument": "keys"}))
	clip := idOfResult(t, ex(t, e, "clip.add", map[string]any{"track": track, "length": 2}))
	ex(t, e, "note.add", map[string]any{"clip": clip, "pitch": "C4", "start": 0, "length": 1})
	notes := preview(clip)
	ex(t, e, "track.set", map[string]any{"track": raw, "mute": true})
	ex(t, e, "track.set", map[string]any{"track": track, "solo": true})
	if !bytes.Equal(notes, preview(clip)) || !bytes.Equal(original, preview(take)) || bytes.Equal(original, notes) {
		t.Fatal("raw and notes must be independent of other layers and mute/solo")
	}
	ex(t, e, "instrument.set", map[string]any{"track": track, "type": "keys", "preset": "keys/guitar-pluck"})
	if bytes.Equal(notes, preview(clip)) || !bytes.Equal(original, preview(take)) {
		t.Fatal("sound change leaked into the recording or failed to affect notes")
	}
	if !e.Project().Track(raw).Mute || !e.Project().Track(track).Solo {
		t.Fatal("preview changed mixer")
	}
	ex(t, e, "project.set", map[string]any{"lyrics": "line one\nline two"})
	ex(t, e, "undo", nil)
	if e.Project().Lyrics != "" {
		t.Fatal("undo retained lyrics")
	}
	ex(t, e, "redo", nil)
	if e.Project().Lyrics != "line one\nline two" {
		t.Fatal("redo lost lyrics")
	}
}
