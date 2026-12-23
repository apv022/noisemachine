package catalog

func init() {
	add := func(typ, label, d string, reports []string, ps ...Param) *Kind {
		k := &Kind{Type: typ, Group: "Repair", Label: label, Desc: d, Params: ps, Reports: reports}
		AddEffect(k)
		return k
	}
	add("denoise", "Noise reduction", "Lowers steady noise such as hiss, fans and room tone. Learn a profile from a quiet spot, or let it find the noise itself", []string{"gr"},
		lin("reduction", "Reduction", "dB", 0, 40, 12),
		desc(lin("sensitivity", "Sensitivity", "dB", -12, 12, 0), "Raise it when noise still leaks through, lower it when the sound turns dull"),
		desc(lin("smooth", "Smoothing", "", 0, 1, 0.5), "Blurs what is left of the noise so it doesn't warble"),
		adv(logp("release", "Release", "ms", 5, 500, 80)),
		desc(enump("mode", "Noise from", 0, "profile", "listening"), "With no stored profile it always listens for itself"),
		adv(desc(boolp("listen", "Hear what is removed", 0), "Check that no voice is in there")),
	).Data = []string{"profile"}
	add("voicedenoise", "Voice denoise", "Keeps speech and singing and removes everything else, with the RNNoise network", []string{"voice"},
		lin("amount", "Amount", "", 0, 1, 1),
		desc(lin("gate", "Voice gate", "", 0, 0.95, 0.2), "Mutes quiet room tone and frames below this voice confidence. Set to zero to disable gating."),
	)
	add("dereverb", "De-reverb", "Turns down the tail a room adds after each sound", []string{"gr"},
		lin("amount", "Amount", "", 0, 1, 0.6),
		desc(logp("decay", "Room decay", "s", 0.1, 5, 0.6), "About how long the room rings"),
		lin("reduction", "Deepest cut", "dB", 0, 40, 18),
	)
	add("dehum", "Hum removal", "Narrow notches at the mains frequency and its harmonics", nil,
		enump("mains", "Mains", 0, "50 Hz", "60 Hz", "custom"),
		adv(lin("freq", "Custom frequency", "Hz", 20, 400, 50)),
		intp("harmonics", "Harmonics", 1, 32, 8),
		lin("depth", "Depth", "dB", 0, 60, 40),
		adv(lin("width", "Notch width", "Hz", 0.5, 20, 3)),
	)
	add("declick", "Click removal", "Finds clicks, vinyl crackle or mouth noise and redraws the few samples they cover", []string{"count"},
		enump("mode", "Remove", 0, "clicks", "crackle", "mouth noise"),
		lin("sensitivity", "Sensitivity", "", 0, 1, 0.5),
		adv(lin("length", "Longest click", "ms", 0.1, 5, 1.5)),
	)
	add("debreath", "Breath control", "Turns down breaths between phrases and leaves consonants alone", []string{"gr"},
		lin("reduction", "Reduction", "dB", 0, 60, 15),
		lin("sensitivity", "Sensitivity", "", 0, 1, 0.5),
		adv(lin("fade", "Fade", "ms", 2, 200, 20)),
	)
	add("deplosive", "Pop removal", "Takes the low thump out of p and b sounds", []string{"gr"},
		lin("sensitivity", "Sensitivity", "", 0, 1, 0.5),
		lin("amount", "Amount", "", 0, 1, 0.9),
		adv(logp("freq", "Thump below", "Hz", 60, 300, 160)),
	)
}
