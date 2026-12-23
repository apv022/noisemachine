package catalog

func init() {
	for _, k := range []*Kind{
		{Type: "beatrepeat", Label: "Beat repeat", Desc: "Capture one beat division and loop it for the rest of a cycle"},
		{Type: "stutter", Label: "Stutter", Desc: "Retrigger short segments with a gated envelope"},
		{Type: "reverser", Label: "Reverse slices", Desc: "Play the previous division backwards"},
		{Type: "tapestop", Label: "Tape stop", Desc: "Slow the transport sound to a halt each cycle"},
		{Type: "trancegate", Label: "Trance gate", Desc: "Tempo-synced pulse with soft edges"},
		{Type: "stepfilter", Label: "Step filter", Desc: "Cutoff climbs and falls over four steps"},
	} {
		k.Group = "Spectral and glitch"
		k.Params = []Param{syncp("sync", "Division", 6), logp("rate", "Free rate", "Hz", 1, 30, 4)}
		switch k.Type {
		case "beatrepeat":
			k.Params = append(k.Params, intp("count", "Repeats", 2, 16, 4))
		case "stutter", "trancegate":
			k.Params = append(k.Params, pct("gate", "Open", .65))
		case "stepfilter":
			k.Params = append(k.Params, logp("cutoff", "Cutoff", "Hz", 60, 8000, 700), pct("resonance", "Resonance", .45))
		}
		spcAdd(k)
	}
	spcAdd(&Kind{Type: "lofi", Label: "Lo-fi sampler", Group: "Distortion", Desc: "Hold samples and reduce the word length", Params: []Param{intp("bits", "Bits", 3, 16, 8), intp("hold", "Hold samples", 1, 48, 6)}})
	spcAdd(&Kind{Type: "radio", Label: "Pocket radio", Group: "Distortion", Desc: "Narrow speaker bandwidth and soft overload", Params: []Param{logp("low", "Low cut", "Hz", 100, 900, 320), logp("high", "High cut", "Hz", 1400, 6500, 3400), lin("drive", "Drive", "dB", 0, 36, 9)}})
}
