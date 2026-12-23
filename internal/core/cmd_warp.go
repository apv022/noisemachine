package core

import (
	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	Register(&Command{Name: "warp.set", UI: []string{"clip:warp"}, Summary: "Replace warp markers using source seconds and clip-relative beats", Mutates: true,
		Example: `noisemachine warp set --clip c1 --markers '[{"src":0.4,"at":1}]'`,
		Params:  []Param{req(pID("clip", "Audio clip")), req(pJSON("markers", "Ordered array of {src,at}, [] clears all"))},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := clipArg(c, "clip")
			if err != nil {
				return nil, err
			}
			if cl.Kind != "audio" {
				return nil, Errf("invalid", "warp needs audio")
			}
			var points []struct{ Src, At float64 }
			if err := c.Args.Decode("markers", &points); err != nil {
				return nil, err
			}
			if points == nil || len(points) > 1024 {
				return nil, Errf("invalid", "give a list of up to 1024 markers")
			}
			cl.Warps = nil
			for _, w := range points {
				cl.Warps = append(cl.Warps, &model.Warp{ID: c.P.NewID("w"), Src: w.Src, At: w.At})
			}
			c.Label("Warp clip")
			return cl, nil
		}})
	Register(&Command{Name: "clip.comp", UI: []string{"clip:comp"}, Summary: "Replace sections with audio from another take in the same group", Mutates: true,
		Example: `noisemachine clip comp --clip c2 --parts '[{"clip":"c1","from":1,"to":2}]'`,
		Params:  []Param{req(pID("clip", "Destination take")), req(pJSON("parts", "Ordered non-overlapping sections in song beats, [] clears all"))},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := clipArg(c, "clip")
			if err != nil {
				return nil, err
			}
			if cl.Kind != "audio" || cl.TakeGroup == "" {
				return nil, Errf("invalid", "select an audio take first")
			}
			var parts []model.CompPart
			if err := c.Args.Decode("parts", &parts); err != nil {
				return nil, err
			}
			if parts == nil || len(parts) > 1024 {
				return nil, Errf("invalid", "give a list of up to 1024 sections")
			}
			cl.Comp = nil
			for i := range parts {
				cl.Comp = append(cl.Comp, &parts[i])
			}
			c.Label("Comp takes")
			return cl, nil
		}})
}
