package catalog

import "strconv"

// SyncOpts are the note lengths a rate can lock to.
var SyncOpts = []string{"off", "1/32", "1/16t", "1/16", "1/16d", "1/8t", "1/8", "1/8d", "1/4t", "1/4", "1/4d", "1/2", "1 bar", "2 bars", "4 bars", "8 bars"}

// VoiceModes are the shared play modes.
var VoiceModes = []string{"poly", "mono", "legato"}

// SynthFilters lists the wave synth's filter types.
var SynthFilters = []string{"off", "low 12 dB", "low 24 dB", "high 12 dB", "high 24 dB", "band 12 dB", "band 24 dB", "notch",
	"ladder low 24", "ladder low 12", "ladder band", "ladder high", "diode low", "K35 low", "K35 high", "comb +", "comb -", "vowel", "phaser"}

// WaveTables lists the built-in tables, after the two user slots.
var WaveTables = []string{"my file", "drawn wave", "basic shapes", "saw to square", "pulse width", "triangle folder", "sine folder", "harmonic sweep",
	"odd sweep", "harmonics build up", "octaves", "drawbars", "bells", "vowels", "choir", "throat", "robot voice", "formant sweep", "synced saw", "synced sine",
	"FM 1:1", "FM 1:2", "FM metal", "phase saw", "phase resonance", "stairs", "sample steps", "glitch", "random harmonics", "comb", "moving notch",
	"filtered saw", "twin peaks", "hollow reed", "electric piano", "bowed strings", "brass", "twin pulse", "stacked shaper", "binary", "cloud", "supersaw cycle"}

var synthLFOShapes = []string{"sine", "triangle", "saw up", "saw down", "square", "random steps", "smooth random"}

// voiceParams are the playing controls shared by the newer instruments.
func voiceParams(maxPoly int, poly float64, mode, glide float64) []Param {
	return []Param{
		adv(enump("mode", "Play mode", mode, VoiceModes...)),
		adv(desc(logp("glide", "Glide", "s", 0.001, 3, glide), "Slide time between notes")),
		adv(intp("polyphony", "Polyphony", 1, float64(maxPoly), poly)),
		adv(lin("velocity", "Velocity to level", "", 0, 1, 0.7)),
		lin("tune", "Tune", "semi", -48, 48, 0),
		adv(lin("fine", "Fine tune", "cents", -100, 100, 0)),
		lin("level", "Level", "dB", -60, 12, -9),
	}
}

func advAll(ps ...Param) []Param {
	for i := range ps {
		ps[i].Advanced = true
	}
	return ps
}

func env6(prefix, label string, a, d, s, r float64) []Param {
	return []Param{
		adv(lin(prefix+".delay", label+" delay", "s", 0, 5, 0)),
		logp(prefix+".attack", label+" attack", "s", 0.0005, 20, a),
		adv(lin(prefix+".hold", label+" hold", "s", 0, 5, 0)),
		logp(prefix+".decay", label+" decay", "s", 0.001, 30, d),
		lin(prefix+".sustain", label+" sustain", "", 0, 1, s),
		logp(prefix+".release", label+" release", "s", 0.001, 30, r),
		adv(lin(prefix+".attackCurve", label+" attack curve", "", -1, 1, 0)),
		adv(lin(prefix+".decayCurve", label+" decay curve", "", -1, 1, 0.6)),
		adv(lin(prefix+".releaseCurve", label+" release curve", "", -1, 1, 0.6)),
	}
}

func waveSynthParams() []Param {
	var ps []Param
	for i := 1; i <= 3; i++ {
		n := strconv.Itoa(i)
		p, l := "osc"+n+".", "Osc "+n+" "
		lvl := 0.0
		if i == 1 {
			lvl = 0.8
		}
		o := []Param{
			enump(p+"type", l+"type", 0, "classic", "wavetable", "FM", "string", "noise", "sample and hold"),
			enump(p+"wave", l+"wave", 2, "sine", "triangle", "saw", "pulse"),
			desc(lin(p+"shape", l+"shape", "", 0, 1, 0), "Folds a sine, leans a triangle, doubles a saw, narrows a pulse; tone of string and noise"),
			enump(p+"table", l+"table", 2, WaveTables...),
			lin(p+"position", l+"position", "", 0, 1, 0),
			enump(p+"warp", l+"warp", 0, "off", "bend early", "bend late", "squeeze", "mirror", "FM", "quantise", "sync"),
			lin(p+"warpAmount", l+"warp amount", "", 0, 1, 0),
			desc(lin(p+"sync", l+"hard sync", "semi", 0, 60, 0), "Raises the wave above the note while restarting it every cycle"),
			intp(p+"octave", l+"octave", -4, 4, 0),
			lin(p+"semi", l+"semitones", "semi", -24, 24, 0),
			lin(p+"fine", l+"fine", "cents", -100, 100, 0),
			lin(p+"level", l+"level", "", 0, 1, lvl),
			lin(p+"pan", l+"pan", "", -1, 1, 0),
			boolp(p+"keytrack", l+"follows the keyboard", 1),
			lin(p+"phase", l+"start phase", "", 0, 1, 0),
			desc(lin(p+"random", l+"random phase", "", 0, 1, 1), "0 starts every note at the same point of the wave"),
			intp(p+"unison", l+"unison", 1, 16, 1),
			lin(p+"detune", l+"detune", "cents", 0, 200, 18),
			lin(p+"spread", l+"stereo spread", "", 0, 1, 0.7),
			lin(p+"blend", l+"unison blend", "", 0, 1, 0.8),
			logp(p+"ratio", l+"FM ratio", "x", 0.125, 32, 2),
			lin(p+"index", l+"FM depth", "", 0, 1, 0.3),
			logp(p+"ratio2", l+"FM second ratio", "x", 0.125, 32, 7),
			lin(p+"index2", l+"FM second depth", "", 0, 1, 0),
			lin(p+"feedback", l+"FM feedback", "", 0, 1, 0),
			logp(p+"ring", l+"string decay", "s", 0.05, 30, 3),
			lin(p+"pluck", l+"string pluck position", "", 0.02, 0.5, 0.2),
			enump(p+"route", l+"goes to", 0, "filter 1", "filter 2", "both filters", "no filter"),
		}
		show := map[string]bool{"osc1.type": true, "osc1.position": true}
		for _, q := range o {
			q.Advanced = !show[q.Name]
			ps = append(ps, q)
		}
	}
	ps = append(ps, advAll(
		lin("fm21", "Osc 2 to osc 1 FM", "", 0, 1, 0),
		lin("fm31", "Osc 3 to osc 1 FM", "", 0, 1, 0),
		lin("fm32", "Osc 3 to osc 2 FM", "", 0, 1, 0),
		lin("ring12", "Ring osc 1 and 2", "", 0, 1, 0),
		lin("ring23", "Ring osc 2 and 3", "", 0, 1, 0),
		lin("sub.level", "Sub level", "", 0, 1, 0),
		enump("sub.wave", "Sub wave", 0, "sine", "triangle", "saw", "square"),
		intp("sub.octave", "Sub octave", -3, 0, -1),
		lin("noise.level", "Noise level", "", 0, 1, 0),
		lin("noise.color", "Noise colour", "", 0, 1, 0.5),
	)...)
	for i := 1; i <= 2; i++ {
		n := strconv.Itoa(i)
		p, l := "filter"+n+".", "Filter "+n+" "
		typ, cut := 0.0, 8000.0
		if i == 1 {
			typ, cut = 2, 6000
		}
		f := []Param{
			enump(p+"type", l+"type", typ, SynthFilters...),
			logp(p+"cutoff", l+"cutoff", "Hz", 20, 20000, cut),
			lin(p+"resonance", l+"resonance", "", 0, 1, 0.15),
			adv(lin(p+"keytrack", l+"key tracking", "", -1, 2, 0.3)),
			adv(lin(p+"env", l+"envelope 2", "oct", -8, 8, 0)),
			adv(lin(p+"drive", l+"drive", "", 0, 1, 0)),
		}
		if i == 2 {
			f = advAll(f...)
		}
		ps = append(ps, f...)
	}
	ps = append(ps, advAll(
		enump("routing", "Filter routing", 0, "one after the other", "side by side", "left and right"),
		lin("balance", "Filter balance", "", -1, 1, 0),
	)...)
	amp := env6("env1", "Amp", 0.003, 0.4, 0.8, 0.25)
	amp[3].Advanced, amp[4].Advanced = true, true
	ps = append(ps, amp...)
	ps = append(ps, advAll(env6("env2", "Envelope 2", 0.002, 0.4, 0.2, 0.3)...)...)
	ps = append(ps, advAll(env6("env3", "Envelope 3", 0.01, 1, 0, 0.5)...)...)
	for i := 1; i <= 4; i++ {
		n := strconv.Itoa(i)
		p, l := "lfo"+n+".", "LFO "+n+" "
		rate := []float64{5, 0.3, 1, 0.08}[i-1]
		ps = append(ps, advAll(
			enump(p+"shape", l+"shape", 0, synthLFOShapes...),
			logp(p+"rate", l+"rate", "Hz", 0.01, 60, rate),
			enump(p+"sync", l+"tempo sync", 0, SyncOpts...),
			enump(p+"mode", l+"start", 0, "each note", "free running", "one shot"),
			lin(p+"phase", l+"phase", "", 0, 1, 0),
			lin(p+"skew", l+"skew", "", -1, 1, 0),
			lin(p+"delay", l+"delay", "s", 0, 5, 0),
			lin(p+"fade", l+"fade in", "s", 0, 10, 0),
			boolp(p+"positive", l+"only upward", 0),
		)...)
	}
	for i := 1; i <= 2; i++ {
		n := strconv.Itoa(i)
		p, l := "mseg"+n+".", "Drawn envelope "+n+" "
		ps = append(ps, advAll(
			logp(p+"time", l+"length", "s", 0.02, 60, 1),
			enump(p+"sync", l+"tempo sync", 0, SyncOpts...),
			enump(p+"mode", l+"playback", 0, "once", "loop", "loop until release", "free running loop"),
		)...)
		p, l = "step"+n+".", "Steps "+n+" "
		ps = append(ps, advAll(
			logp(p+"rate", l+"rate", "Hz", 0.05, 60, 8),
			enump(p+"sync", l+"tempo sync", 3, SyncOpts...),
			enump(p+"mode", l+"start", 1, "each note", "free running", "one shot"),
			lin(p+"smooth", l+"smoothing", "", 0, 1, 0),
		)...)
	}
	for i := 1; i <= 8; i++ {
		n := strconv.Itoa(i)
		ps = append(ps, desc(Param{Name: "macro" + n, Label: "Macro " + n, Max: 1, Scale: "lin", Advanced: i > 2}, "A free knob to use as a modulation source"))
	}
	ps = append(ps, advAll(
		lin("vibrato", "Mod wheel vibrato", "semi", 0, 2, 0.4),
		desc(lin("drift", "Analog drift", "", 0, 1, 0.1), "Small random pitch movement per voice"),
		lin("pan", "Pan", "", -1, 1, 0),
		lin("width", "Width", "", 0, 1, 1),
		lin("drive", "Output drive", "", 0, 1, 0),
		desc(enump("quality", "Quality", 0, "auto", "normal", "high"), "High runs the oscillators at twice the rate; auto does so for sync, warp and FM"),
	)...)
	return append(ps, voiceParams(32, 16, 0, 0.001)...)
}

func init() {
	AddInstrument(&Kind{Type: "wavesynth", Label: "Wave synth", Mods: true,
		Desc:   "Three oscillators (classic, wavetable, FM, string, noise), two filters, three envelopes, four LFOs, drawn envelopes, step patterns and a modulation matrix",
		Assets: []string{"table"}, Data: []string{"wave", "mseg1", "mseg2", "step1", "step2"}, Params: waveSynthParams()})
}
