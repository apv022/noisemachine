package catalog

func init() {
	const group = "Amp and pedals"
	spcAdd(&Kind{Type: "nam", Label: "Amp model", Desc: "Select an imported Linear, LSTM, classic WaveNet or ConvNet .nam model. Empty slot passes audio through", Group: group, Assets: []string{"model"}, Params: []Param{lin("input", "Input", "dB", -24, 24, 0), lin("output", "Output", "dB", -36, 12, 0)}})
	for _, d := range []struct{ key, label, desc string }{
		{"overdrive", "Overdrive", "Soft asymmetric saturation"}, {"distortion", "Distortion", "Hard clipping"}, {"fuzz", "Fuzz", "Saturating square-wave drive"}, {"octavefuzz", "Octave fuzz", "Rectified fuzz with an octave above"}, {"booster", "Booster", "Adjustable preamp with soft headroom"}, {"amp", "Guitar amp", "Two gain stages and a three-band tone stack"},
	} {
		params := []Param{lin("drive", "Drive", "dB", 0, 42, 12), lin("level", "Output", "dB", -42, 6, -9)}
		if d.key == "amp" {
			params = append(params, enump("model", "Voice", 1, "Clean", "Crunch", "Lead", "Bass"), lin("bass", "Bass", "dB", -12, 12, 0), lin("middle", "Middle", "dB", -12, 12, 0), lin("treble", "Treble", "dB", -12, 12, 0))
		} else {
			params = append(params, logp("tone", "Tone", "Hz", 400, 16000, 5500))
		}
		spcAdd(&Kind{Type: d.key, Label: d.label, Desc: d.desc, Group: group, Params: params})
	}
	spcAdd(&Kind{Type: "cabinet", Label: "Speaker cabinet", Group: group, Desc: "Speaker resonance, bass rolloff and treble damping. Load an impulse for a recorded cabinet", Assets: []string{"ir"}, Params: []Param{logp("lowcut", "Low cut", "Hz", 35, 250, 85), logp("highcut", "High cut", "Hz", 1600, 12000, 5100), pct("resonance", "Resonance", .4)}})
	for _, typ := range []string{"wah", "autowah"} {
		param := pct("position", "Pedal", .5)
		label := "Wah"
		if typ == "autowah" {
			param = pct("sensitivity", "Sensitivity", .7)
			label = "Envelope wah"
		}
		spcAdd(&Kind{Type: typ, Label: label, Group: group, Desc: "Swept resonant band-pass", Params: []Param{param, pct("resonance", "Resonance", .75)}})
	}
	for i, label := range []string{"Clean", "Crunch", "Lead", "Bass"} {
		AddChain(&Chain{Name: "guitar/" + []string{"clean", "crunch", "lead", "bass"}[i], Label: label + " stack", Use: "guitar", Steps: []ChainStep{{Type: "amp", Params: map[string]float64{"model": float64(i)}}, {Type: "cabinet"}}})
	}
}
