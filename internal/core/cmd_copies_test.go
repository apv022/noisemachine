package core

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/apv022/noisemachine/internal/store"
)

func TestCopiesAndSnapshots(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"kind": "audio"})
	ex(t, e, "clip.generate", map[string]any{"track": "t1", "type": "tone"})
	name := map[string]any{"name": "V1"}
	ex(t, e, "snapshot.save", name)
	ex(t, e, "track.set", map[string]any{"track": "t1", "gain": -6})
	ex(t, e, "snapshot.restore", name)
	if e.Project().Tracks[0].Gain != 0 {
		t.Fatal("not recalled")
	}
	ex(t, e, "undo", nil)
	if e.Project().Tracks[0].Gain != -6 {
		t.Fatal("not undone")
	}
	ex(t, e, "project.archive", name)
	fail(t, e, "project.archive", name)
	ex(t, e, "project.save-as", name)
	ex(t, e, "project.unpack", map[string]any{"name": "copy", "archive": "V1.zip"})
	for _, folder := range []string{"copy", "V1"} {
		s, p, err := store.Open(filepath.Join(e.Store.Dir, "renders", folder))
		if err != nil {
			t.Fatal(err)
		}
		if len(s.MissingAssets(p)) != 0 {
			t.Fatal("missing files")
		}
		copy := New(s, p)
		ex(t, copy, "snapshot.restore", name)
		ex(t, copy, "render.export", map[string]any{"name": "mix"})
	}
	f, err := os.Create(filepath.Join(e.Store.Dir, "renders", "bad.zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	z.Create("../outside")
	z.Close()
	f.Close()
	fail(t, e, "project.unpack", map[string]any{"name": "bad", "archive": "bad.zip"})
	if _, err := os.Stat(filepath.Join(e.Store.Dir, "renders", "bad")); !os.IsNotExist(err) {
		t.Fatal("partial copy")
	}
}

func TestRejectWrongAssetBytes(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"kind": "audio"})
	ex(t, e, "clip.generate", map[string]any{"track": "t1", "type": "tone"})
	p := e.Project()
	data, err := store.Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(e.Store.Dir, "renders")
	file, err := os.Create(filepath.Join(path, "bad.zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(file)
	for name, b := range map[string][]byte{store.ProjectFile: data, p.Assets[0].File: []byte("changed")} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	file.Close()
	fail(t, e, "project.unpack", map[string]any{"name": "restored", "archive": "bad.zip"})
	if _, err := os.Stat(filepath.Join(path, "restored")); !os.IsNotExist(err) {
		t.Fatal("partial extraction")
	}
}
