package core

import (
	"github.com/apv022/noisemachine/internal/model"
)

type starter struct {
	tempo             float64
	drums, bass, keys string
	vocal             bool
}

var starters = map[string]starter{
	"beat":  {118, "four-floor", "octave-bounce", "", false},
	"vocal": {96, "halftime", "", "drone-arp", true},
	"band":  {128, "motorik", "root-pulse", "drone-arp", true},
	"lo-fi": {78, "breakbeat", "root-pulse", "drone-arp", false},
}

func init() {
	Register(&Command{Name: "project.template", Summary: "Add a playable four-bar starter to an empty arrangement", Mutates: true, UI: []string{"library:template"}, Params: []Param{req(pEnum("style", "Starter", "beat", "vocal", "band", "lo-fi"))}, Run: applyStarter})
}

func applyStarter(c *Ctx) (any, error) {
	p := c.P
	if len(p.Tracks) > 0 || len(p.TempoPoints) > 0 || len(p.Sections) > 0 || len(p.Chords) > 0 {
		return nil, Errf("invalid", "start in an empty arrangement")
	}
	style := c.Args.String("style")
	spec := starters[style]
	p.Tempo = spec.tempo
	bars := 4
	length := p.BeatsPerBar() * float64(bars)
	for _, strip := range []struct {
		instrument, name, pattern string
		level                     float64
	}{
		{"drums", "Rhythm", spec.drums, -10}, {"bass", "Bass", spec.bass, -12}, {"keys", "Keys", spec.keys, -12},
	} {
		if strip.pattern == "" {
			continue
		}
		params, preset, err := applyPresetParams(strip.instrument, "", p.UserPresets)
		if err != nil {
			return nil, err
		}
		cl := &model.Clip{ID: p.NewID("c"), Name: style + " " + strip.name, Kind: "midi", Length: length, Swing: -1}
		generatePattern(p, cl, strip.pattern, bars, 3, 36+p.KeyRoot)
		t := &model.Track{ID: p.NewID("t"), Name: strip.name, Kind: "instrument", Gain: strip.level, Output: "master", Color: nextColor(p), Instrument: &model.Instrument{Type: strip.instrument, Preset: preset, Params: params}, Clips: []*model.Clip{cl}}
		p.Tracks = append(p.Tracks, t)
	}
	if spec.vocal {
		p.Tracks = append(p.Tracks, &model.Track{ID: p.NewID("t"), Name: "Voice", Kind: "audio", Output: "master", Color: nextColor(p), Monitor: "off"})
	}
	p.Loop = model.Loop{Start: 0, End: length, Enabled: true}
	return style, nil
}
