package catalog

func init() {
	for _, s := range []struct {
		name, label, use                    string
		low, high, threshold, ratio, attack float64
	}{
		{"drum-punch", "Drum punch", "drums", 1, 1, -16, 3, 30},
		{"bass-focus", "Bass focus", "bass", 1.5, -1, -20, 3, 10},
		{"bus-glue", "Bus glue", "bus", 0, .5, -16, 1.5, 25},
		{"master-warm", "Warm master", "master", 1.5, -.6, -16, 1.5, 20},
		{"master-open", "Open master", "master", -.5, 1.5, -16, 1.5, 20},
		{"master-punch", "Punch master", "master", 0, 0, -16, 2.5, 35},
	} {
		steps := []ChainStep{
			{Type: "eq", Params: map[string]float64{"lowGain": s.low, "highGain": s.high}},
			{Type: "comp2", Params: map[string]float64{"threshold": s.threshold, "ratio": s.ratio, "attack": s.attack}},
		}
		if s.use == "master" {
			steps = append(steps, ChainStep{Type: "truepeak", Params: map[string]float64{"ceiling": -1.2}})
		}
		AddChain(&Chain{Name: s.name, Label: s.label, Use: s.use, Steps: steps})
	}
}
