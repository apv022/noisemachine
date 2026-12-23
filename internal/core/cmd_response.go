package core

import (
	"github.com/apv022/noisemachine/internal/dsp"
	"math"
)

type deviceCurve struct {
	Axis string               `json:"axis"`
	X    []float64            `json:"x"`
	DB   map[string][]float64 `json:"db"`
}

func init() {
	Register(&Command{Name: "fx.response", Summary: "Static wet EQ response or compressor transfer at stored settings", Example: "noisemachine fx response --effect fx1", UI: []string{"fx:response"}, Params: []Param{req(pID("effect", "Effect ID"))}, Run: func(c *Ctx) (any, error) {
		e, _, _, err := effectArg(c, "effect")
		if err != nil {
			return nil, err
		}
		fs := float64(c.P.SampleRate)
		d := deviceCurve{Axis: "Hz", DB: map[string][]float64{}}
		if e.Type == "compressor" {
			d.Axis = "dBFS"
			var comp dsp.Compressor
			comp.SetParams(e.Params, 120)
			for i := -60; i <= 0; i++ {
				input := float64(i)
				d.X = append(d.X, input)
				d.DB["Output"] = append(d.DB["Output"], comp.StaticOutput(input))
			}
			return d, nil
		}
		for i := 0; i <= 180; i++ {
			d.X = append(d.X, 20*math.Pow(min(20000., fs*.49)/20, float64(i)/180))
		}
		points, err := dsp.EQResponse(e.Type, e.Params, e.Data, fs, d.X)
		if err != nil {
			return nil, Errf("unsupported", "%s has no static EQ response", e.Type)
		}
		for _, q := range points {
			d.DB["Mid"] = append(d.DB["Mid"], q.Mid)
			d.DB["Side"] = append(d.DB["Side"], q.Side)
			d.DB["Left"] = append(d.DB["Left"], q.Left)
			d.DB["Right"] = append(d.DB["Right"], q.Right)
		}
		return d, nil
	}})
}
