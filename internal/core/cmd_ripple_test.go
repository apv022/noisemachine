package core

import "testing"

func TestRippleSong(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"instrument": "keys"})
	ex(t, e, "chord.add", map[string]any{"name": "Am7", "start": 0, "length": 8})
	ex(t, e, "chord.to-clip", map[string]any{"track": "t1", "style": "arpeggio"})
	ex(t, e, "section.add", map[string]any{"name": "Verse", "start": 0, "length": 8})
	ex(t, e, "marker.add", map[string]any{"name": "Hook", "beat": 5})
	ex(t, e, "time.ripple", map[string]any{"at": 2, "mode": "insert", "length": 3})
	p := e.Project()
	if p.Markers[0].Beat != 8 || p.Sections[0].Length != 11 || len(p.Tracks[0].Clips) != 2 || p.Tracks[0].Clips[1].Start != 5 {
		t.Fatal("insert")
	}
	ex(t, e, "undo", nil)
	if len(e.Project().Tracks[0].Clips) != 1 {
		t.Fatal("undo insert")
	}
	ex(t, e, "time.ripple", map[string]any{"at": 2, "mode": "cut", "length": 4})
	p = e.Project()
	if len(p.Markers) != 0 || p.Sections[0].Length != 4 || p.Tracks[0].Clips[1].Start != 2 || p.Tracks[0].Clips[1].Length != 2 {
		t.Fatal("cut")
	}
	ex(t, e, "undo", nil)
	if e.Project().Markers[0].Beat != 5 {
		t.Fatal("undo cut")
	}
}

func TestGeneratedAudioRipple(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"kind": "audio"})
	for _, kind := range []string{"tone", "chirp", "riser", "click", "dtmf", "noise", "silence"} {
		ex(t, e, "clip.generate", map[string]any{"track": "t1", "type": kind})
		p := e.Project()
		b, err := e.Store.LoadAsset(p, p.Assets[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		var peak float32
		for _, x := range b.Channels[0] {
			peak = max(peak, x, -x)
		}
		if peak > .252 || (kind == "silence") != (peak == 0) {
			t.Fatalf("%s peak %v", kind, peak)
		}
		ex(t, e, "undo", nil)
	}
	ex(t, e, "clip.generate", map[string]any{"track": "t1", "type": "tone"})
	ex(t, e, "time.ripple", map[string]any{"at": 1, "length": 2, "mode": "cut"})
	clips := e.Project().Tracks[0].Clips
	if len(clips) != 2 || clips[1].Start != 1 || clips[1].Offset != 1.5 {
		t.Fatal("wrong right-hand source offset")
	}
}
