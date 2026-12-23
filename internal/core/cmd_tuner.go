package core

import (
	"math"
	"sort"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	Register(&Command{Name: "asset.tuner", Summary: "Measure one sustained note in up to three seconds of recorded audio", UI: []string{"library:tuner"}, Params: []Param{req(pID("asset", "Audio asset")), pNum("offset", "Start in seconds", 0, 36000), def(pNum("reference", "A4 frequency", 400, 480), 440.)}, Run: func(c *Ctx) (any, error) {
		b, err := c.Store().LoadAsset(c.P, c.Args.String("asset"))
		if err != nil {
			return nil, Errf("missing_asset", "%v", err)
		}
		fs := float64(b.SampleRate)
		d := analysis.NewDetector(fs, 40, 1500)
		start := int(c.Args.Float("offset") * fs)
		var pitches []float64
		for i := start; i < min(b.Frames(), start+3*b.SampleRate); i++ {
			var v float64
			for _, ch := range b.Channels {
				v += float64(ch[i])
			}
			if d.Push(v/float64(len(b.Channels))) && d.Hz > 0 && d.DB > -60 && d.Clarity > .75 {
				pitches = append(pitches, d.Hz)
			}
		}
		if len(pitches) < 3 {
			return nil, Errf("invalid", "no clear sustained note at that offset")
		}
		sort.Float64s(pitches)
		hz := pitches[len(pitches)/2]
		note := 69 + 12*math.Log2(hz/c.Args.Float("reference"))
		rounded := math.Round(note)
		return map[string]any{"hz": hz, "note": model.PitchName(int(rounded)), "cents": 100 * (note - rounded)}, nil
	}})
}
