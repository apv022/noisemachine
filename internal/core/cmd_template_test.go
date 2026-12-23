package core

import "testing"

func TestPlayableStarters(t *testing.T) {
	for name := range starters {
		e := newEngine(t)
		ex(t, e, "project.template", map[string]any{"style": name})
		fail(t, e, "project.template", map[string]any{"style": name})
		r := ex(t, e, "master.analyze", nil).Result.(mixReport)
		t.Log(name, r.Stats.LUFS, r.Stats.TruePeakDBFS)
		if r.Stats.LUFS <= -50 || r.Stats.TruePeakDBFS > 0 {
			t.Fatal(name)
		}
		ex(t, e, "undo", nil)
		if len(e.Project().Tracks) != 0 {
			t.Fatal("undo template")
		}
	}
}
