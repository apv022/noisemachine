package core

import (
	"context"
	"testing"
	"time"

	"github.com/apv022/noisemachine/internal/model"
)

// bigEngine holds 20 tracks, 480 clips and 7,680 notes.
func bigEngine(t testing.TB) *Engine {
	e := newEngineTB(t)
	p := e.p
	for i := 0; i < 20; i++ {
		tr := &model.Track{ID: p.NewID("t"), Name: "Track", Kind: "instrument", Output: "master", Color: "#e8a33d", Inserts: []*model.Effect{}, Sends: []*model.Send{}, Automation: []*model.Lane{},
			Instrument: &model.Instrument{Type: "keys", Preset: "keys/tine-piano", Params: kindDefaults("keys")}}
		for k := 0; k < 24; k++ {
			c := &model.Clip{ID: p.NewID("c"), Name: "Pattern", Kind: "midi", Start: float64(k * 4), Length: 4, Swing: -1}
			for n := 0; n < 16; n++ {
				c.Notes = append(c.Notes, &model.Note{ID: p.NewID("n"), Pitch: 48 + n, Start: float64(n) * 0.25, Length: 0.25, Velocity: 0.8})
			}
			tr.Clips = append(tr.Clips, c)
		}
		p.Tracks = append(p.Tracks, tr)
	}
	if err := e.Store.Save(p); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestLargeSongEditsAreFast(t *testing.T) {
	e := bigEngine(t)
	best, total := time.Hour, time.Duration(0)
	const n = 20
	for i := 0; i < n; i++ {
		t0 := time.Now()
		ex(t, e, "track.set", map[string]any{"track": "t3", "gain": -float64(i%9) - 1})
		d := time.Since(t0)
		total += d
		best = min(best, d)
	}
	t.Logf("mean %v best %v", total/n, best)
	if best > 50*time.Millisecond { // best of 20: the machine may be busy
		t.Fatalf("an edit takes %v", best)
	}
}

func BenchmarkLargeSongEdit(b *testing.B) {
	e := bigEngine(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := e.Exec(context.Background(), Request{Command: "track.set", Args: map[string]any{"track": "t3", "gain": -float64(i%9) - 1}})
		if !r.OK {
			b.Fatal(r.Error)
		}
	}
}
