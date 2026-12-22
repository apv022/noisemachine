package catalog

import "fmt"

// EQBandTypes and EQChannels are the choices of a parametric EQ band.
var (
	EQBandTypes = []string{"bell", "low shelf", "high shelf", "low cut", "high cut", "notch", "bandpass", "tilt"}
	EQSlopes    = []string{"6", "12", "18", "24", "36", "48"}
	EQChannels  = []string{"stereo", "mid", "side", "left", "right"}
	CompModels  = []string{"clean", "fet", "opto", "vari-mu", "bus"}
)

// GraphicBands10 and GraphicBands15 are the centres of the graphic EQ in Hz;
// MatchBands are the third-octave centres of the match EQ.
var (
	GraphicBands10 = []float64{31.5, 63, 125, 250, 500, 1000, 2000, 4000, 8000, 16000}
	GraphicBands15 = []float64{25, 40, 63, 100, 160, 250, 400, 630, 1000, 1600, 2500, 4000, 6300, 10000, 16000}
	MatchBands     = []float64{20, 25, 31.5, 40, 50, 63, 80, 100, 125, 160, 200, 250, 315, 400, 500, 630, 800, 1000,
		1250, 1600, 2000, 2500, 3150, 4000, 5000, 6300, 8000, 10000, 12500, 16000, 20000}
)

var dynSync = []string{"1/32", "1/16t", "1/16", "1/16d", "1/8t", "1/8", "1/8d", "1/4t", "1/4", "1/4d", "1/2", "1 bar", "2 bars"}

func hidden(ps ...Param) []Param {
	for i := range ps {
		ps[i].Advanced = true
	}
	return ps
}

func parametricParams() []Param {
	var ps []Param
	typ := []float64{3, 1, 0, 0, 0, 0, 2, 4}
	freq := []float64{30, 100, 250, 700, 1800, 4500, 10000, 18000}
	q := []float64{0.707, 0.707, 1, 1, 1, 1, 0.707, 0.707}
	for i := range typ {
		n, l := fmt.Sprintf("b%d.", i+1), fmt.Sprintf("Band %d ", i+1)
		on := 1.0
		if i == 0 || i == 7 {
			on = 0
		}
		g := lin(n+"gain", l+"gain", "dB", -24, 24, 0)
		g.Advanced = on == 0
		ps = append(ps, g)
		ps = append(ps, hidden(
			boolp(n+"on", l+"on", on),
			enump(n+"type", l+"type", typ[i], EQBandTypes...),
			logp(n+"freq", l+"frequency", "Hz", 10, 22000, freq[i]),
			logp(n+"q", l+"Q", "", 0.1, 30, q[i]),
			desc(enump(n+"slope", l+"slope", 1, EQSlopes...), "Steepness of low and high cut in dB per octave"),
			enump(n+"ch", l+"channel", 0, EQChannels...))...)
	}
	return append(ps, lin("output", "Output", "dB", -24, 24, 0))
}

func dynEQParams() []Param {
	ps := []Param{}
	freq := []float64{120, 400, 3000, 8000}
	typ := []float64{1, 0, 0, 2}
	for i := range freq {
		n, l := fmt.Sprintf("b%d.", i+1), fmt.Sprintf("Band %d ", i+1)
		on := 0.0
		if i == 2 {
			on = 1
		}
		th := lin(n+"threshold", l+"threshold", "dB", -60, 0, -30)
		rg := desc(lin(n+"range", l+"range", "dB", -24, 24, -6), "How far the band may move once the sound passes the threshold: down when negative, up when positive")
		ps = append(ps, boolp(n+"on", l+"on", on), th, rg)
		ps = append(ps, hidden(
			enump(n+"type", l+"type", typ[i], "bell", "low shelf", "high shelf"),
			logp(n+"freq", l+"frequency", "Hz", 20, 20000, freq[i]),
			logp(n+"q", l+"Q", "", 0.2, 12, 1),
			lin(n+"gain", l+"gain", "dB", -18, 18, 0),
			logp(n+"ratio", l+"ratio", ":1", 1, 20, 3),
			logp(n+"attack", l+"attack", "ms", 0.1, 300, 5),
			logp(n+"release", l+"release", "ms", 5, 3000, 120))...)
	}
	for i := range ps { // only the active band shows by default
		if ps[i].Name[:2] != "b3" {
			ps[i].Advanced = true
		}
	}
	for _, n := range []string{"b3.freq", "b3.q"} {
		for i := range ps {
			if ps[i].Name == n {
				ps[i].Advanced = false
			}
		}
	}
	return append(ps, adv(boolp("listen", "Listen to what triggers the bands", 0)), lin("output", "Output", "dB", -24, 24, 0))
}

func graphicParams() []Param {
	ps := []Param{enump("bands", "Bands", 0, "10", "15")}
	for i := range GraphicBands15 {
		p := lin(fmt.Sprintf("g%d", i+1), fmt.Sprintf("Band %d", i+1), "dB", -12, 12, 0)
		p.Desc = fmt.Sprintf("%g Hz with 15 bands", GraphicBands15[i])
		if i < 10 {
			p.Desc = fmt.Sprintf("%g Hz with 10 bands, ", GraphicBands10[i]) + p.Desc
		} else {
			p.Advanced = true
		}
		ps = append(ps, p)
	}
	return append(ps, lin("output", "Output", "dB", -24, 24, 0))
}

func multicompParams() []Param {
	ps := []Param{
		adv(logp("f1", "Low split", "Hz", 30, 500, 120)),
		adv(logp("f2", "Middle split", "Hz", 200, 4000, 800)),
		adv(logp("f3", "High split", "Hz", 1500, 16000, 5000)),
	}
	names := []string{"Low", "Low mid", "High mid", "High"}
	att, rel := []float64{30, 20, 10, 5}, []float64{200, 150, 120, 80}
	for i, l := range names {
		n := fmt.Sprintf("b%d.", i+1)
		ps = append(ps, lin(n+"threshold", l+" threshold", "dB", -60, 0, -24),
			lin(n+"gain", l+" gain", "dB", -18, 18, 0))
		ps = append(ps, hidden(
			logp(n+"ratio", l+" ratio", ":1", 1, 20, 2),
			logp(n+"attack", l+" attack", "ms", 0.1, 300, att[i]),
			logp(n+"release", l+" release", "ms", 5, 3000, rel[i]),
			boolp(n+"solo", l+" solo", 0),
			boolp(n+"bypass", l+" compression off", 0))...)
	}
	return append(ps, adv(lin("knee", "Knee", "dB", 0, 24, 6)), lin("output", "Output", "dB", -24, 24, 0))
}

func ottParams() []Param {
	ps := []Param{
		lin("depth", "Depth", "", 0, 1, 0.5),
		desc(logp("time", "Time", "x", 0.1, 10, 1), "Scales every attack and release"),
		lin("input", "Input", "dB", -24, 24, 0),
		lin("output", "Output", "dB", -24, 24, 0),
		lin("up", "Upward amount", "", 0, 2, 1),
		lin("down", "Downward amount", "", 0, 2, 1),
		adv(logp("f1", "Low split", "Hz", 30, 500, 88)),
		adv(logp("f2", "High split", "Hz", 800, 10000, 2500)),
		adv(lin("maxUp", "Most upward gain", "dB", 0, 48, 30)),
		adv(desc(lin("floor", "Quiet floor", "dB", -90, -30, -70), "Sound below this is left alone, so noise is not pulled up")),
	}
	lab := []string{"Low", "Mid", "High"}
	above, below := []float64{-33.8, -30.2, -35.5}, []float64{-40.8, -41.8, -40.8}
	gain := []float64{10.3, 5.7, 10.3}
	at, rl := []float64{48, 22, 13.5}, []float64{282, 282, 132}
	for i, l := range lab {
		n := fmt.Sprintf("b%d.", i+1)
		ps = append(ps, hidden(
			lin(n+"above", l+" downward threshold", "dB", -70, 0, above[i]),
			lin(n+"below", l+" upward threshold", "dB", -80, 0, below[i]),
			lin(n+"gain", l+" gain", "dB", -24, 24, gain[i]),
			logp(n+"attack", l+" attack", "ms", 0.5, 500, at[i]),
			logp(n+"release", l+" release", "ms", 5, 2000, rl[i]))...)
	}
	return ps
}

func init() {
	eq := "EQ and filter"
	AddEffect(&Kind{Type: "parameq", Group: eq, Label: "Parametric EQ", Desc: "Eight free bands with bell, shelf, cut, notch, band-pass and tilt shapes, each on stereo, mid, side, left or right", Params: parametricParams()})
	AddEffect(&Kind{Type: "dyneq", Group: eq, Label: "Dynamic EQ", Sidechain: true, Reports: []string{"gr", "maxGr", "g1", "g2", "g3", "g4"}, Desc: "Four bands that move only when their part of the sound gets loud, with an optional key input", Params: dynEQParams()})
	AddEffect(&Kind{Type: "graphiceq", Group: eq, Label: "Graphic EQ", Desc: "10 or 15 fixed bands whose combined curve goes through the sliders", Params: graphicParams()})
	AddEffect(&Kind{Type: "tilteq", Group: eq, Label: "Tilt EQ", Desc: "One knob from dark to bright around a pivot", Params: []Param{
		desc(lin("tilt", "Tilt", "dB", -12, 12, 0), "Right is brighter and thinner, left is darker and fuller"),
		logp("pivot", "Pivot", "Hz", 100, 5000, 650),
		logp("lowcut", "Low cut", "Hz", 10, 1000, 10),
		logp("highcut", "High cut", "Hz", 1000, 22000, 22000),
		lin("output", "Output", "dB", -24, 24, 0),
	}})
	AddEffect(&Kind{Type: "passiveeq", Group: eq, Label: "Passive EQ", Desc: "Broad vintage curves. Boost and cut the lows at once for weight without mud", Params: []Param{
		enump("lowFreq", "Low frequency", 2, "20 Hz", "30 Hz", "60 Hz", "100 Hz"),
		lin("lowBoost", "Low boost", "", 0, 10, 0),
		lin("lowCut", "Low cut", "", 0, 10, 0),
		enump("highFreq", "High boost frequency", 4, "3 kHz", "4 kHz", "5 kHz", "8 kHz", "10 kHz", "12 kHz", "16 kHz"),
		lin("highBoost", "High boost", "", 0, 10, 0),
		lin("bandwidth", "Bandwidth", "", 0, 10, 5),
		adv(enump("highCutFreq", "High cut frequency", 1, "5 kHz", "10 kHz", "20 kHz")),
		lin("highCut", "High cut", "", 0, 10, 0),
		adv(lin("output", "Output", "dB", -24, 24, 0)),
	}})
	AddEffect(&Kind{Type: "bassenhance", Group: eq, Label: "Bass enhancer", Desc: "Adds harmonics so bass is heard on small speakers, and a sub octave for big ones", Params: []Param{
		logp("freq", "Bass below", "Hz", 40, 300, 110),
		lin("harmonics", "Harmonics", "", 0, 1, 0.4),
		lin("sub", "Sub octave", "", 0, 1, 0),
		desc(lin("color", "Even to odd", "", 0, 1, 0.5), "Left is warm and round, right is gritty"),
		adv(lin("original", "Original bass", "", 0, 1, 1)),
		adv(logp("ceiling", "Harmonics up to", "Hz", 300, 4000, 1200)),
		lin("output", "Output", "dB", -24, 24, 0),
	}})
	AddEffect(&Kind{Type: "matcheq", Group: "Mastering", Label: "Match EQ", Data: []string{"curve"}, Desc: "Applies a stored tone curve, for example learned from a reference song", Params: []Param{
		lin("amount", "Amount", "", -1, 1, 1),
		adv(lin("smoothing", "Smoothing", "", 0, 1, 0)),
		lin("limit", "Most change", "dB", 1, 18, 12),
		adv(logp("low", "From", "Hz", 20, 1000, 20)),
		adv(logp("high", "To", "Hz", 1000, 20000, 20000)),
		lin("output", "Output", "dB", -24, 24, 0),
	}})

	gr := []string{"gr", "maxGr"}
	AddEffect(&Kind{Type: "comp2", Group: "Dynamics", Label: "Studio compressor", Sidechain: true, Reports: gr, Desc: "Compressor with five characters, look-ahead, key input, mid/side and parallel mix", Params: []Param{
		enump("model", "Character", 0, CompModels...),
		lin("threshold", "Threshold", "dB", -60, 0, -20),
		logp("ratio", "Ratio", ":1", 1, 100, 3),
		logp("attack", "Attack", "ms", 0.02, 500, 10),
		logp("release", "Release", "ms", 5, 5000, 120),
		boolp("autoRelease", "Auto release", 0),
		lin("makeup", "Makeup", "dB", -12, 36, 0),
		lin("blend", "Parallel mix", "", 0, 1, 1),
		adv(boolp("autoMakeup", "Auto makeup", 0)),
		adv(lin("knee", "Knee", "dB", 0, 36, 6)),
		adv(desc(lin("range", "Range", "dB", 1, 60, 60), "The most gain reduction allowed")),
		adv(enump("detect", "Detector", 1, "peak", "rms")),
		adv(logp("rms", "RMS window", "ms", 1, 300, 10)),
		adv(lin("lookahead", "Look-ahead", "ms", 0, 20, 0)),
		adv(lin("link", "Stereo link", "", 0, 1, 1)),
		adv(enump("channel", "Works on", 0, "stereo", "mid", "side", "mid and side apart")),
		adv(logp("scLowcut", "Key low cut", "Hz", 10, 2000, 10)),
		adv(logp("scHighcut", "Key high cut", "Hz", 500, 22000, 22000)),
		adv(boolp("listen", "Listen to the key", 0)),
		adv(desc(lin("color", "Colour", "", 0, 1, 0.5), "Harmonics of the fet, opto, vari-mu and bus characters")),
	}})
	AddEffect(&Kind{Type: "multicomp", Group: "Dynamics", Label: "Multiband compressor", Reports: append([]string{"g1", "g2", "g3", "g4"}, gr...), Desc: "Four bands with their own compressor, split so they add back together flat", Params: multicompParams()})
	AddEffect(&Kind{Type: "ott", Group: "Dynamics", Label: "Up and down squash", Reports: append([]string{"g1", "g2", "g3"}, gr...), Desc: "Three bands squashed from above and below for dense, bright, in-your-face sound", Params: ottParams()})
	AddEffect(&Kind{Type: "leveler", Group: "Dynamics", Label: "Leveller", Reports: append([]string{"loudness", "gain"}, gr...), Desc: "Slowly rides the volume towards a loudness target and rests in the gaps", Params: []Param{
		lin("target", "Target", "LUFS", -40, -6, -18),
		lin("maxGain", "Most boost", "dB", 0, 24, 9),
		lin("maxCut", "Most cut", "dB", 0, 24, 12),
		logp("speed", "Speed", "s", 0.2, 20, 2),
		lin("gate", "Ignore below", "LUFS", -70, -20, -45),
		adv(logp("window", "Listening window", "s", 0.1, 5, 0.6)),
		lin("output", "Output", "dB", -24, 24, 0),
	}})
	AddEffect(&Kind{Type: "gate", Group: "Dynamics", Label: "Gate / expander", Sidechain: true, Reports: append([]string{"open"}, gr...), Desc: "Turns the sound down between phrases or hits", Params: []Param{
		lin("threshold", "Threshold", "dB", -80, 0, -40),
		desc(lin("range", "Range", "dB", 0, 90, 60), "How far closed sound drops"),
		logp("attack", "Attack", "ms", 0.02, 200, 0.5),
		logp("hold", "Hold", "ms", 0.1, 2000, 40),
		logp("release", "Release", "ms", 2, 4000, 120),
		desc(lin("hysteresis", "Hysteresis", "dB", 0, 24, 4), "Closes this far below the threshold, which stops chatter"),
		adv(enump("mode", "Mode", 0, "gate", "expander")),
		adv(desc(logp("ratio", "Expander ratio", ":1", 1, 20, 2), "Used in expander mode")),
		adv(lin("lookahead", "Look-ahead", "ms", 0, 10, 0)),
		adv(logp("scLowcut", "Key low cut", "Hz", 10, 5000, 10)),
		adv(logp("scHighcut", "Key high cut", "Hz", 200, 22000, 22000)),
		adv(boolp("listen", "Listen to the key", 0)),
	}})
	AddEffect(&Kind{Type: "transient", Group: "Dynamics", Label: "Transient shaper", Reports: []string{"gr", "maxGr", "gain"}, Desc: "More or less attack and body, whatever the level", Params: []Param{
		lin("attack", "Attack", "", -1, 1, 0),
		lin("sustain", "Sustain", "", -1, 1, 0),
		logp("length", "Attack length", "ms", 5, 200, 30),
		adv(logp("body", "Sustain length", "ms", 50, 2000, 350)),
		boolp("clip", "Soft clip", 0),
		lin("output", "Output", "dB", -24, 24, 0),
	}})
	AddEffect(&Kind{Type: "ducker", Group: "Dynamics", Label: "Ducker / pump", Sidechain: true, Data: []string{"shape"}, Reports: gr, Desc: "Dips the volume from a key input, or in time with the song along a drawn shape", Params: []Param{
		enump("mode", "Driven by", 1, "key input", "tempo"),
		lin("depth", "Depth", "dB", 0, 60, 12),
		enump("rate", "Rate", 8, dynSync...),
		adv(lin("offset", "Shape offset", "", 0, 1, 0)),
		adv(logp("smooth", "Smoothing", "ms", 0.1, 50, 2)),
		adv(lin("threshold", "Key threshold", "dB", -60, 0, -30)),
		adv(logp("attack", "Key attack", "ms", 0.1, 200, 3)),
		adv(logp("hold", "Key hold", "ms", 0.1, 1000, 30)),
		adv(logp("release", "Key release", "ms", 5, 3000, 180)),
		adv(desc(logp("crossover", "Duck only below", "Hz", 60, 22000, 22000), "At the top the whole sound ducks")),
	}})
	AddEffect(&Kind{Type: "deesser", Group: "Dynamics", Label: "De-esser", Reports: gr, Desc: "Turns down harsh s and t sounds", Params: []Param{
		logp("freq", "Frequency", "Hz", 2000, 14000, 6000),
		lin("threshold", "Threshold", "dB", -60, 0, -30),
		lin("range", "Most cut", "dB", 0, 24, 9),
		enump("mode", "Mode", 0, "split", "wide"),
		boolp("listen", "Listen", 0),
		adv(desc(boolp("relative", "Follow the level", 0), "The threshold follows the voice, so soft and loud words are treated alike")),
		adv(logp("ratio", "Ratio", ":1", 1, 20, 5)),
		adv(logp("attack", "Attack", "ms", 0.1, 50, 1)),
		adv(logp("release", "Release", "ms", 5, 500, 60)),
	}})

	m := "Mastering"
	AddEffect(&Kind{Type: "truepeak", Group: m, Label: "True-peak limiter", Reports: gr, Desc: "Holds peaks between samples under the ceiling, so streams and players do not clip", Params: []Param{
		lin("gain", "Gain", "dB", -24, 24, 0),
		lin("ceiling", "Ceiling", "dBTP", -12, 0, -1),
		logp("release", "Release", "ms", 5, 2000, 100),
		boolp("autoRelease", "Auto release", 1),
		adv(logp("lookahead", "Look-ahead", "ms", 1, 10, 4)),
		adv(lin("link", "Stereo link", "", 0, 1, 1)),
	}})
	AddEffect(&Kind{Type: "maximizer", Group: m, Label: "Maximiser", Reports: append([]string{"clip"}, gr...), Desc: "Loudness: gain into a soft clipper and a true-peak limiter", Params: []Param{
		lin("gain", "Loudness", "dB", -24, 30, 0),
		lin("ceiling", "Ceiling", "dBTP", -12, 0, -1),
		desc(lin("soft", "Soft clip", "", 0, 1, 0.3), "How much of the peaks the clipper rounds off before the limiter"),
		logp("release", "Release", "ms", 5, 2000, 80),
		adv(boolp("autoRelease", "Auto release", 1)),
		adv(logp("lookahead", "Look-ahead", "ms", 1, 10, 4)),
	}})
	d := "Distortion"
	AddEffect(&Kind{Type: "clipper", Group: d, Label: "Clipper", Reports: gr, Desc: "Shaves peaks at four times the sample rate", Params: []Param{
		lin("drive", "Drive", "dB", 0, 36, 0),
		lin("ceiling", "Ceiling", "dB", -24, 0, -1),
		enump("mode", "Shape", 0, "soft", "hard", "cubic"),
		desc(lin("knee", "Softness", "", 0, 1, 0.5), "Where the soft shape starts to bend"),
		lin("output", "Output", "dB", -24, 24, 0),
	}})
	AddEffect(&Kind{Type: "tube", Group: d, Label: "Tube", Desc: "Warm, uneven valve drive that thickens as it gets louder", Params: []Param{
		lin("drive", "Drive", "dB", 0, 36, 9),
		desc(lin("bias", "Bias", "", 0, 1, 0.4), "Higher adds even harmonics"),
		enump("type", "Stage", 0, "single", "push-pull"),
		lin("tone", "Tone", "", -1, 1, 0),
		adv(desc(lin("sag", "Sag", "", 0, 1, 0.3), "The bias shifts under loud notes")),
		lin("output", "Output", "dB", -24, 12, 0),
	}})
	AddEffect(&Kind{Type: "console", Group: d, Label: "Console", Desc: "Desk channel and transformer colour: low-end weight, gentle glue", Params: []Param{
		lin("drive", "Drive", "dB", -12, 24, 0),
		enump("desk", "Desk", 0, "warm", "punchy", "clean"),
		desc(lin("iron", "Transformer", "", 0, 1, 0.5), "Saturates the lows first"),
		adv(lin("crosstalk", "Crosstalk", "dB", -90, -30, -70)),
		adv(lin("noise", "Noise", "dB", -120, -50, -120)),
		lin("output", "Output", "dB", -24, 24, 0),
	}})
	AddEffect(&Kind{Type: "exciter", Group: d, Label: "Exciter", Desc: "Adds new harmonics on top for air and presence", Params: []Param{
		logp("freq", "Above", "Hz", 500, 12000, 3500),
		lin("amount", "Amount", "", 0, 1, 0.3),
		lin("color", "Even to odd", "", 0, 1, 0.4),
		desc(lin("air", "Air", "dB", 0, 12, 0), "Gentle lift above 12 kHz"),
		adv(boolp("listen", "Listen to what is added", 0)),
		lin("output", "Output", "dB", -24, 24, 0),
	}})
	AddEffect(&Kind{Type: "tape", Group: d, Label: "Tape machine", Desc: "Reel-to-reel tape: speed, bias, head bump, wow, flutter and hiss", Params: []Param{
		enump("speed", "Speed", 1, "7.5 ips", "15 ips", "30 ips"),
		lin("drive", "Drive", "dB", -12, 24, 3),
		desc(lin("bias", "Bias", "", 0, 1, 0.5), "Low is gritty and bright, high is clean and dull"),
		lin("bump", "Head bump", "", 0, 1, 0.5),
		lin("wow", "Wow", "", 0, 1, 0.1),
		lin("flutter", "Flutter", "", 0, 1, 0.1),
		lin("hiss", "Hiss", "", 0, 1, 0),
		adv(desc(lin("wear", "Wear", "", 0, 1, 0), "Dull, uneven old tape")),
		lin("output", "Output", "dB", -24, 24, 0),
	}})
	AddEffect(&Kind{Type: "waveshaper", Group: d, Label: "Waveshaper", Data: []string{"curve"}, Desc: "Distortion along a curve you draw", Params: []Param{
		lin("drive", "Drive", "dB", -24, 36, 0),
		desc(lin("offset", "Offset", "", -1, 1, 0), "Shifts the sound along the curve"),
		lin("smooth", "Smooth curve", "", 0, 1, 1),
		adv(boolp("dc", "Remove DC", 1)),
		lin("output", "Output", "dB", -24, 24, 0),
	}})
	AddEffect(&Kind{Type: "imager", Group: m, Label: "Stereo imager", Reports: []string{"correlation"}, Desc: "Width in three bands, mono bass, Haas delay and mid/side balance", Params: []Param{
		lin("low", "Low width", "", 0, 2, 1),
		lin("mid", "Mid width", "", 0, 2, 1),
		lin("high", "High width", "", 0, 2, 1),
		desc(logp("bassMono", "Mono below", "Hz", 10, 500, 10), "At the bottom it is off"),
		adv(logp("f1", "Low split", "Hz", 50, 1000, 250)),
		adv(logp("f2", "High split", "Hz", 1000, 12000, 4000)),
		adv(desc(lin("haas", "Haas delay", "ms", -30, 30, 0), "Delays one side to widen: left when negative, right when positive")),
		lin("midGain", "Middle", "dB", -24, 24, 0),
		lin("sideGain", "Sides", "dB", -24, 24, 0),
		adv(lin("output", "Output", "dB", -24, 24, 0)),
	}})
}
