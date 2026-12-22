package core

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/model"
)

func track(c *Ctx, key string) (*model.Track, error) {
	id := c.Args.String(key)
	t := c.P.Track(id)
	if t == nil {
		return nil, Errf("not_found", "no track %q", id).WithParam(key).WithHint("list tracks with `noisemachine state get`")
	}
	return t, nil
}

func clipArg(c *Ctx, key string) (*model.Clip, *model.Track, error) {
	id := c.Args.String(key)
	cl, t := c.P.FindClip(id)
	if cl == nil {
		return nil, nil, Errf("not_found", "no clip %q", id).WithParam(key)
	}
	return cl, t, nil
}

func midiClip(c *Ctx, key string) (*model.Clip, *model.Track, error) {
	cl, t, err := clipArg(c, key)
	if err != nil {
		return nil, nil, err
	}
	if cl.Kind != "midi" {
		return nil, nil, Errf("invalid", "clip %s is an audio clip; this needs a MIDI clip", cl.ID).WithParam(key)
	}
	return cl, t, nil
}

func effectArg(c *Ctx, key string) (*model.Effect, *model.Track, int, error) {
	id := c.Args.String(key)
	e, t, i := c.P.FindEffect(id)
	if e == nil {
		return nil, nil, 0, Errf("not_found", "no effect %q", id).WithParam(key)
	}
	return e, t, i, nil
}

func notesByIDs(cl *model.Clip, ids []string) ([]*model.Note, error) {
	var out []*model.Note
	for _, id := range ids {
		n, _ := cl.FindNote(id)
		if n == nil {
			return nil, Errf("not_found", "clip %s has no note %q", cl.ID, id).WithParam("notes")
		}
		out = append(out, n)
	}
	return out, nil
}

func r6(x float64) float64 { return model.Round6(x) }

func clampF(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) }

// checkParam validates a catalog param value.
func checkParam(k *catalog.Kind, name string, v float64) error {
	p, ok := k.Param(name)
	if !ok {
		var names []string
		for _, pp := range k.Params {
			names = append(names, pp.Name)
		}
		return Errf("invalid", "%s has no parameter %q", k.Type, name).WithParam("param").WithHint("parameters: " + strings.Join(names, ", "))
	}
	if err := p.Check(v); err != nil {
		return Errf("invalid", "%v", err).WithParam("value")
	}
	return nil
}

func kindDefaults(kind string) map[string]float64 {
	if k, ok := catalog.Instrument(kind); ok {
		return k.Defaults()
	}
	if k, ok := catalog.Effect(kind); ok {
		return k.Defaults()
	}
	if k, ok := catalog.NoteEffect(kind); ok {
		return k.Defaults()
	}
	return map[string]float64{}
}

// applyPresetParams returns the full parameter set: catalog defaults with the
// preset's values on top, so every parameter is visible and editable.
func applyPresetParams(kind, preset string, userPresets []*model.UserPreset) (map[string]float64, string, error) {
	out, name, err := presetOnly(kind, preset, userPresets)
	if err != nil {
		return nil, "", err
	}
	full := kindDefaults(kind)
	for k, v := range out {
		full[k] = v
	}
	return full, name, nil
}

func presetOnly(kind, preset string, userPresets []*model.UserPreset) (map[string]float64, string, error) {
	if preset == "" {
		preset = catalog.DefaultPreset(kind)
		if preset == "" {
			return map[string]float64{}, "", nil
		}
	}
	if !strings.Contains(preset, "/") {
		preset = kind + "/" + preset
	}
	if pr, ok := catalog.GetPreset(preset); ok {
		if pr.Kind != kind {
			return nil, "", Errf("invalid", "preset %s is for %s, not %s", preset, pr.Kind, kind).WithParam("preset")
		}
		out := map[string]float64{}
		for k, v := range pr.Params {
			out[k] = v
		}
		return out, preset, nil
	}
	for _, up := range userPresets {
		if up.Name == preset {
			if up.Kind != kind {
				return nil, "", Errf("invalid", "preset %s is for %s, not %s", preset, up.Kind, kind).WithParam("preset")
			}
			out := map[string]float64{}
			for k, v := range up.Params {
				out[k] = v
			}
			return out, preset, nil
		}
	}
	var names []string
	for _, p := range catalog.Presets(kind) {
		names = append(names, p.Name)
	}
	for _, up := range userPresets {
		if up.Kind == kind {
			names = append(names, up.Name)
		}
	}
	return nil, "", Errf("not_found", "no preset %q for %s", preset, kind).WithParam("preset").WithHint("available: " + strings.Join(names, ", "))
}

var trackColors = []string{"#e8a33d", "#5fb3b3", "#c678dd", "#98c379", "#e06c75", "#61afef", "#d19a66", "#56b6c2"}

func nextColor(p *model.Project) string { return trackColors[len(p.Tracks)%len(trackColors)] }

func sortClips(t *model.Track) {
	sort.SliceStable(t.Clips, func(i, j int) bool { return t.Clips[i].Start < t.Clips[j].Start })
}

func ensureLane(t *model.Track, p *model.Project, param string) *model.Lane {
	for _, l := range t.Automation {
		if l.Param == param {
			return l
		}
	}
	l := &model.Lane{ID: p.NewID("l"), Param: param, Points: []model.AutoPoint{}}
	t.Automation = append(t.Automation, l)
	return l
}

func sortPoints(l *model.Lane) {
	sort.SliceStable(l.Points, func(i, j int) bool { return l.Points[i].Beat < l.Points[j].Beat })
}

func noteSummary(n *model.Note) map[string]any {
	m := map[string]any{"id": n.ID, "pitch": n.Pitch, "name": model.PitchName(n.Pitch), "start": n.Start, "length": n.Length, "velocity": n.Velocity}
	if n.Confidence != nil {
		m["confidence"] = *n.Confidence
	}
	if n.Flag != "" {
		m["flag"] = n.Flag
	}
	if n.Chance != nil {
		m["chance"] = *n.Chance
	}
	for k, v := range map[string]float64{"micro": n.Micro, "ratchet": float64(n.Ratchet), "cents": n.Cents} {
		if v != 0 {
			m[k] = v
		}
	}
	if n.Slide {
		m["slide"] = true
	}
	if n.Mute {
		m["mute"] = true
	}
	if n.Lyric != "" {
		m["lyric"] = n.Lyric
	}
	return m
}

func fmtBeats(b float64) string {
	bar := int(b/4) + 1
	beat := math.Mod(b, 4) + 1
	return fmt.Sprintf("%d:%g", bar, r6(beat))
}
