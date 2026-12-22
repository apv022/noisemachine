package catalog

import "strconv"

// FMCurves are the keyboard scaling curves of an FM operator.
var FMCurves = []string{"- linear", "- exponential", "+ exponential", "+ linear"}

func fm6Params() []Param {
	ps := []Param{
		desc(intp("algorithm", "Algorithm", 1, 32, 5), "How the six operators feed each other"),
		intp("feedback", "Feedback", 0, 7, 3),
		desc(intp("program", "Bank voice", 0, 32, 0), "Plays a voice from the loaded bank file; 0 uses the settings here"),
		lin("brightness", "Brightness", "", -1, 1, 0),
		lin("attack", "Attack time", "", -1, 1, 0),
		lin("release", "Decay and release time", "", -1, 1, 0),
		adv(boolp("keysync", "Restart waves on each note", 1)),
		adv(intp("transpose", "Transpose", -24, 24, 0)),
		adv(enump("lfo.wave", "LFO wave", 4, "triangle", "saw down", "saw up", "square", "sine", "random steps")),
		adv(intp("lfo.speed", "LFO speed", 0, 99, 35)),
		adv(intp("lfo.delay", "LFO delay", 0, 99, 0)),
		adv(intp("lfo.pitch", "LFO to pitch", 0, 99, 0)),
		adv(intp("lfo.amp", "LFO to level", 0, 99, 0)),
		adv(intp("lfo.pitchSens", "Pitch sensitivity", 0, 7, 3)),
		adv(boolp("lfo.sync", "LFO restarts on each note", 0)),
		adv(desc(intp("wheel", "Mod wheel to LFO pitch", 0, 99, 50), "Adds vibrato with the mod wheel")),
	}
	for i := 1; i <= 4; i++ {
		ps = append(ps, adv(intp("pitch.rate"+strconv.Itoa(i), "Pitch envelope rate "+strconv.Itoa(i), 0, 99, 99)))
	}
	for i := 1; i <= 4; i++ {
		ps = append(ps, adv(intp("pitch.level"+strconv.Itoa(i), "Pitch envelope level "+strconv.Itoa(i), 0, 99, 50)))
	}
	for i := 1; i <= 6; i++ {
		p, l := "op"+strconv.Itoa(i)+".", "Op "+strconv.Itoa(i)+" "
		lvl := 0.0
		switch i {
		case 1:
			lvl = 99
		case 2:
			lvl = 72
		}
		ps = append(ps, advAll(
			intp(p+"level", l+"level", 0, 99, lvl),
			boolp(p+"on", l+"on", 1),
			enump(p+"fixed", l+"frequency mode", 0, "ratio", "fixed"),
			intp(p+"coarse", l+"coarse", 0, 31, 1),
			intp(p+"fine", l+"fine", 0, 99, 0),
			intp(p+"detune", l+"detune", -7, 7, 0),
			intp(p+"rate1", l+"attack rate", 0, 99, 99),
			intp(p+"rate2", l+"rate 2", 0, 99, 50),
			intp(p+"rate3", l+"rate 3", 0, 99, 30),
			intp(p+"rate4", l+"release rate", 0, 99, 55),
			intp(p+"level1", l+"level 1", 0, 99, 99),
			intp(p+"level2", l+"level 2", 0, 99, 90),
			intp(p+"level3", l+"level 3", 0, 99, 70),
			intp(p+"level4", l+"level 4", 0, 99, 0),
			intp(p+"velocity", l+"velocity", 0, 7, 2),
			intp(p+"ampmod", l+"LFO sensitivity", 0, 3, 0),
			intp(p+"ratescale", l+"faster up the keyboard", 0, 7, 0),
			intp(p+"break", l+"scaling break point", 0, 99, 39),
			intp(p+"leftdepth", l+"scaling depth below", 0, 99, 0),
			intp(p+"rightdepth", l+"scaling depth above", 0, 99, 0),
			enump(p+"leftcurve", l+"scaling curve below", 0, FMCurves...),
			enump(p+"rightcurve", l+"scaling curve above", 0, FMCurves...),
		)...)
	}
	return append(ps, voiceParams(32, 16, 0, 0.001)...)
}

func init() {
	AddInstrument(&Kind{Type: "fm6", Label: "FM synth", Assets: []string{"bank"}, Params: fm6Params(),
		Desc: "Six-operator FM with the 32 classic algorithms and four-stage envelopes. Loads DX7 .syx banks"})
}
