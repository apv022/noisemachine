package catalog

func init() {
	for _, k := range []*Kind{
		{Type: "spectralfreeze", Label: "Spectral freeze", Desc: "Hold the first audible spectrum after arming. Release to follow the input again.", Params: []Param{boolp("hold", "Hold", 1), lin("threshold", "Trigger", "dB", -80, -6, -45)}},
		{Type: "spectralblur", Label: "Spectral blur", Desc: "Spread each frequency over time with drifting phase", Params: []Param{logp("time", "Smear", "ms", 20, 2000, 300), pct("diffusion", "Diffusion", .7)}},
		{Type: "talkbox", Label: "Talk box", Desc: "Shape a carrier with the vocal spectrum. Use a key input for guitar or the built-in saw.", Sidechain: true, Params: []Param{logp("frequency", "Carrier", "Hz", 40, 900, 110), intp("width", "Envelope width (bins)", 1, 12, 4)}},
	} {
		k.Group = "Spectral and glitch"
		spcAdd(k)
	}
}
