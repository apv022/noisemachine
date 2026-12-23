package core

import "testing"

func TestMixerScenes(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"instrument": "keys"})
	ex(t, e, "track.add", map[string]any{"instrument": "keys"})
	ex(t, e, "group.add", map[string]any{"tracks": "t1,t2", "name": "Keys"})
	g := e.Project().Groups[0].ID
	ex(t, e, "group.set", map[string]any{"group": g, "gain": -3, "mute": true})
	ex(t, e, "group.remove", map[string]any{"group": g})
	if e.Project().Tracks[0].Group != "" {
		t.Fatal("stale group")
	}
	ex(t, e, "undo", nil)
	if e.Project().Tracks[0].Group != g || !e.Project().Groups[0].Mute {
		t.Fatal("group undo")
	}
	ex(t, e, "track.set", map[string]any{"track": "t1", "trim": -4, "width": .5, "polarity": true})
	ex(t, e, "scene.save", map[string]any{"name": "A"})
	id := e.Project().Scenes[0].ID
	ex(t, e, "track.set", map[string]any{"track": "t1", "trim": 0, "width": 1, "polarity": false})
	ex(t, e, "fx.add", map[string]any{"track": "t1", "type": "eq"})
	ex(t, e, "clip.add", map[string]any{"track": "t1", "length": 4})
	ex(t, e, "scene.recall", map[string]any{"scene": id})
	x := e.Project().Tracks[0]
	if len(x.Clips) != 1 || x.Instrument == nil || x.Trim != -4 || !x.Polarity || *x.Width != .5 || len(x.Inserts) != 0 {
		t.Fatal("scene recall")
	}
	ex(t, e, "undo", nil)
	if len(e.Project().Tracks[0].Inserts) != 1 {
		t.Fatal("undo recall")
	}
	ex(t, e, "scene.remove", map[string]any{"scene": id})
	ex(t, e, "undo", nil)
	ex(t, e, "automation.add-point", map[string]any{"track": "t1", "param": "gain", "beat": 0, "curve": "smooth", "value": -4})
}
