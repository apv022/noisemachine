package core

import "testing"

func TestRepairCommands(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", Args{"kind": "audio"})
	ex(t, e, "clip.generate", Args{"track": "t1", "type": "noise"})
	a := Args{"clip": "c1"}
	ex(t, e, "repair.learn", a)
	if len(e.Project().Tracks[0].Inserts[0].Data["profile"]) == 0 {
		t.Fatal("missing noise profile")
	}
	ex(t, e, "master.analyze", nil)
	ex(t, e, "undo", nil)
	if len(e.Project().Tracks[0].Inserts) != 0 {
		t.Fatal("undo")
	}
	ex(t, e, "repair.auto", a)
	ex(t, e, "repair.run", a)
}
