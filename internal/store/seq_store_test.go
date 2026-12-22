package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/apv022/noisemachine/internal/model"
)

func TestEncodeMatchesPlainJSON(t *testing.T) {
	p := model.New("song \"tracks\": []")
	for i := 0; i < 3; i++ {
		want, _ := json.MarshalIndent(p, "", "  ")
		got, err := Encode(p)
		if err != nil || string(got) != string(want)+"\n" {
			t.Fatalf("%d tracks: %v\n%s\n%s", i, err, got, want)
		}
		p.Tracks = append(p.Tracks, &model.Track{ID: p.NewID("t"), Name: "\n  \"tracks\": []", Kind: "audio", Clips: []*model.Clip{{ID: p.NewID("c")}}})
	}
}

func TestLinkedSnapshotKeepsTheOldState(t *testing.T) {
	s, p, err := Create(filepath.Join(t.TempDir(), "x"), "x")
	if err != nil {
		t.Fatal(err)
	}
	h := &History{}
	next := p.Clone()
	next.Tempo, next.Revision = 99, 1
	name, err := s.SnapshotSaved(h, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(next); err != nil {
		t.Fatal(err)
	}
	old, err := s.LoadSnapshot(name)
	if err != nil || old.Tempo != 120 {
		t.Fatalf("%v %+v", err, old)
	}
	// someone else replaced the file: fall back to writing a copy of what we hold
	os.WriteFile(filepath.Join(s.Dir, ProjectFile), []byte("{}"), 0o644)
	name, err = s.SnapshotSaved(h, next)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.LoadSnapshot(name); err != nil || got.Tempo != 99 {
		t.Fatalf("%v %+v", err, got)
	}
}
