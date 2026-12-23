package core

import "testing"

func TestIndependentChains(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"instrument": "keys"})
	for _, name := range []string{"drum-punch", "bass-focus", "bus-glue", "master-warm", "master-open", "master-punch"} {
		ex(t, e, "chain.apply", map[string]any{"name": name, "track": "t1"})
		ex(t, e, "undo", nil)
	}
	ex(t, e, "chain.apply", map[string]any{"name": "drum-punch", "track": "t1"})
	ex(t, e, "chain.save", map[string]any{"track": "t1", "name": "Custom"})
	fail(t, e, "chain.save", map[string]any{"track": "t1", "name": "Custom"})
	ex(t, e, "chain.apply", map[string]any{"name": "Custom", "track": "master"})
	p := e.Project()
	a, b := p.Tracks[0].Inserts[0], p.Master.Inserts[0]
	if a.ID == b.ID || a.Params["lowGain"] != b.Params["lowGain"] {
		t.Fatal("copy")
	}
	ex(t, e, "fx.set", map[string]any{"effect": b.ID, "mix": .3})
	if e.Project().Tracks[0].Inserts[0].Mix == .3 {
		t.Fatal("shared inserts")
	}
	ex(t, e, "chain.remove", map[string]any{"name": "Custom"})
	if len(e.Project().Master.Inserts) != 2 {
		t.Fatal("removed applied effects")
	}
	fail(t, e, "chain.remove", map[string]any{"name": "drum-punch"})
}
