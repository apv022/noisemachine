package core

import "github.com/apv022/noisemachine/internal/stems"

func init() {
	for _, op := range []string{"split", "karaoke"} {
		Register(&Command{Name: "stems." + op, Summary: map[string]string{"split": "Estimate vocals, bass, drums and residual on four muted tracks", "karaoke": "Reduce centred vocals on a new muted track"}[op], Long: true, Mutates: true, UI: []string{"library:" + op}, Params: []Param{req(pID("asset", "Mono or stereo audio asset")), pBeats("start", "Placement beat")}, Run: func(c *Ctx) (any, error) {
			a := c.P.Asset(c.Args.String("asset"))
			if a == nil || a.Kind == "blob" {
				return nil, Errf("invalid", "select an audio asset")
			}
			b, err := c.Store().LoadAsset(c.P, a.ID)
			if err != nil {
				return nil, err
			}
			parts, err := stems.Split(c.Context, b, op == "karaoke")
			if err != nil {
				return nil, Errf("invalid", "%v", err)
			}
			ids := map[string]string{}
			for _, p := range parts {
				r, err := c.Store().ImportBuffer(c.P, p.Audio, p.Name, "rendered", a.License)
				if err != nil {
					return nil, err
				}
				if _, err = addTake(c, r.Asset, "", c.Args.Float("start"), 0, 0, "", p.Name); err != nil {
					return nil, err
				}
				t := c.P.Tracks[len(c.P.Tracks)-1]
				t.Mute = true
				t.Name = p.Name
				ids[p.Name] = t.ID
			}
			c.Warn("New tracks are muted. Spectral estimates may include other instruments.")
			return ids, nil
		}})
	}
}
