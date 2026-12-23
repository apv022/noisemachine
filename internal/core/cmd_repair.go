package core

import (
	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/repair"
)

func init() {
	for _, op := range []string{"run", "learn", "auto"} {
		summary := map[string]string{"run": "Declip the full source into a new asset for this clip", "learn": "Add a track denoiser trained on the quiet parts of this clip's source", "auto": "Scan the full source for hum, clicks and noise and add suggested track inserts"}
		Register(&Command{Name: "repair." + op, Summary: summary[op], Mutates: true, Long: true, UI: []string{"repair:" + op}, Params: []Param{req(pID("clip", "Audio clip"))}, Run: func(c *Ctx) (any, error) {
			cl, t, err := clipArg(c, "clip")
			if err != nil {
				return nil, err
			}
			if cl.Kind != "audio" {
				return nil, Errf("invalid", "select an audio clip")
			}
			src := c.P.Asset(cl.Asset)
			if src == nil {
				return nil, Errf("not_found", "source unavailable")
			}
			b, err := c.Store().LoadAsset(c.P, cl.Asset)
			if err != nil {
				return nil, err
			}
			if op == "run" {
				out, n, peak, err := repair.Declip(c.Context, b, nil)
				if err != nil {
					return nil, err
				}
				if n > 0 {
					if peak > 1 {
						for _, ch := range out.Channels {
							for i, x := range ch {
								ch[i] = float32(float64(x) * .99 / peak)
							}
						}
					}
					a, err := c.Store().ImportBuffer(c.P, out, "Declipped", "rendered", src.License)
					if err != nil {
						return nil, err
					}
					cl.Asset = a.Asset.ID
				}
				return Args{"repaired": n, "asset": cl.Asset}, nil
			}
			chain := &catalog.Chain{Label: "Repair"}
			result := Args{}
			learn := op == "learn"
			if op == "auto" {
				hum := repair.FindHum(b)
				_, clicks := repair.CountClicks(b)
				levels := repair.Measure(b)
				result["humHz"] = hum.Hz
				result["clicksPerSecond"] = clicks
				result["noiseDb"] = levels.NoiseDB
				if hum.Hz > 0 {
					chain.Steps = append(chain.Steps, catalog.ChainStep{Type: "dehum", Params: map[string]float64{"mains": 2, "freq": hum.Hz}})
				}
				if clicks >= 1 {
					chain.Steps = append(chain.Steps, catalog.ChainStep{Type: "declick"})
				}
				learn = levels.NoiseDB > -65 && levels.NoiseDB < levels.VoiceDB-12
			}
			if learn {
				chain.Steps = append(chain.Steps, catalog.ChainStep{Type: "denoise"})
			}
			ids, err := appendChain(c, t, chain)
			if err != nil {
				return nil, err
			}
			if learn {
				t.Inserts[len(t.Inserts)-1].Data = map[string][]float64{"profile": repair.LearnQuiet(b)}
			}
			result["inserts"] = ids
			return result, nil
		}})
	}
}
