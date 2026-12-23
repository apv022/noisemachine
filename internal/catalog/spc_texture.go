package catalog

func init() {
	for _, k := range []*Kind{
		{Type: "pitchshift", Label: "Pitch shifter", Desc: "Two overlapping delay heads shift pitch without changing tempo", Params: []Param{lin("semitones", "Shift", "st", -24, 24, 7), lin("fine", "Fine", "ct", -100, 100, 0)}},
		{Type: "octaver", Label: "Octaver", Desc: "Add one octave down or up", DefaultMix: .5, Params: []Param{enump("octave", "Octave", 0, "Down", "Up")}},
		{Type: "detune", Label: "Stereo detune", Desc: "Opposite fine shifts to widen a part", DefaultMix: .45, Params: []Param{lin("cents", "Spread", "ct", 0, 50, 9)}},
		{Type: "granular", Label: "Grain cloud", Desc: "Four overlapping grains read a moving or held window", Params: []Param{lin("semitones", "Shift", "st", -24, 24, 0), lin("size", "Grain", "ms", 10, 160, 70), pct("scatter", "Scatter", .5), boolp("freeze", "Hold", 0)}},
		{Type: "comb", Label: "Comb filter", Desc: "Tune a short echo with positive or negative feedback", Params: []Param{logp("frequency", "Pitch", "Hz", 40, 4000, 220), lin("feedback", "Feedback", "", -.96, .96, .65)}},
		{Type: "resonator", Label: "Modal resonator", Desc: "Three damped modes with adjustable spacing", Params: []Param{logp("frequency", "Pitch", "Hz", 40, 2000, 330), pct("decay", "Ring", .65), lin("spread", "Partial spacing", "", .25, 2, 1)}},
		{Type: "formant", Label: "Vowel filter", Desc: "Three resonances shape the input into a vowel", Params: []Param{enump("vowel", "Vowel", 0, "A", "E", "I", "O", "U"), lin("size", "Shift", "st", -12, 12, 0)}},
		{Type: "vocoder", Label: "Vocoder", Desc: "Eight envelope bands. Use a key input as carrier or play an internal saw", Sidechain: true, Params: []Param{logp("frequency", "Carrier", "Hz", 40, 1200, 110), lin("release", "Release", "ms", 5, 500, 65)}},
	} {
		k.Group = "Pitch and voice"
		spcAdd(k)
	}
}
