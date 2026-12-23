package core

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
)

func TestSixTaggedMixes(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"instrument": "keys"})
	ex(t, e, "chord.add", map[string]any{"name": "Am7", "start": 0, "length": 4})
	ex(t, e, "chord.to-clip", map[string]any{"track": "t1", "style": "arpeggio"})
	ex(t, e, "tags.set", map[string]any{"title": "Violet", "artist": "Tést", "album": "Demo", "track": 2, "extra": map[string]string{"SOURCE": "Vocal booth"}})
	var art bytes.Buffer
	if err := png.Encode(&art, image.NewRGBA(image.Rect(0, 0, 32, 32))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "cover.png")
	if err := os.WriteFile(path, art.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	ex(t, e, "tags.cover", map[string]any{"path": path})
	ex(t, e, "tags.check", nil)
	ex(t, e, "render.export", map[string]any{"name": "test", "formats": "wav,aiff,mp3,flac,ogg,opus", "tail": "none", "lufs": -14})
	for _, ext := range []string{"wav", "aiff", "mp3", "flac", "ogg", "opus"} {
		data, err := os.ReadFile(filepath.Join(e.Store.Dir, "renders", "test", "mix."+ext))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Violet", "Tést", "Demo", "Vocal booth"} {
			if !bytes.Contains(data, []byte(want)) {
				t.Errorf("%s missing %s", ext, want)
			}
		}
		if !bytes.Contains(data, art.Bytes()) && !bytes.Contains(data, []byte("METADATA_BLOCK_PICTURE=")) {
			t.Errorf("%s missing picture", ext)
		}
		b, _, err := audio.DecodeNative(data, "mix."+ext, audio.DefaultLimits)
		if err != nil || b.Frames() < 48000 {
			t.Errorf("%s unreadable: %v", ext, err)
		}
	}
	ex(t, e, "tags.clear", nil)
	if e.Project().Tags != nil {
		t.Fatal("clear failed")
	}
	ex(t, e, "undo", nil)
	if e.Project().Tags.Title != "Violet" || e.Project().Tags.Cover == "" {
		t.Fatal("undo tags")
	}
}
