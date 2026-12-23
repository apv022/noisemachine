package core

import (
	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	for _, op := range []string{"music", "beatbox"} {
		Register(&Command{Name: "asset." + op, UI: []string{"library:" + op}, Mutates: op == "beatbox", Long: true, Summary: map[string]string{"music": "Estimate tempo, key, strongest triad and attacks in the first two minutes", "beatbox": "Map isolated attacks to kick, snare and hat notes on a new drum track"}[op], Params: []Param{req(pID("asset", "Audio file"))}, Run: func(c *Ctx) (any, error) {
			b, err := c.Store().LoadAsset(c.P, c.Args.String("asset"))
			if err != nil {
				return nil, err
			}
			m, err := analysis.MusicFeatures(c.Context, b)
			if err != nil {
				return nil, err
			}
			if op == "music" {
				return m, nil
			}
			if len(m.Hits) == 0 {
				return nil, Errf("invalid", "no clear attacks found")
			}
			p := c.P
			params, preset, err := applyPresetParams("drums", "", p.UserPresets)
			if err != nil {
				return nil, err
			}
			t := &model.Track{ID: p.NewID("t"), Kind: "instrument", Name: "Beatbox", Output: "master", Instrument: &model.Instrument{Type: "drums", Preset: preset, Params: params}, Inserts: []*model.Effect{}, Sends: []*model.Send{}, Automation: []*model.Lane{}, Color: nextColor(p)}
			cl := &model.Clip{ID: p.NewID("c"), Kind: "midi", Name: "Beatbox", Swing: -1, Length: p.Beat(m.Seconds)}
			for _, h := range m.Hits {
				at := p.Beat(h.Seconds)
				cl.Length = max(cl.Length, at+.125)
				cl.Notes = append(cl.Notes, &model.Note{ID: p.NewID("n"), Start: at, Pitch: h.Pitch, Length: .125, Velocity: h.Velocity})
			}
			t.Clips = []*model.Clip{cl}
			p.Tracks = append(p.Tracks, t)
			return t, nil
		}})
	}
}
