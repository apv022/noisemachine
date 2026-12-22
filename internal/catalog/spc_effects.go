package catalog

// Space, modulation, pitch, creative and guitar effects.

var spaceTypes []string

// SpaceEffectTypes lists the effects defined in the spc_ and amp_ files.
func SpaceEffectTypes() []string { return append([]string(nil), spaceTypes...) }

func spcAdd(k *Kind) {
	spaceTypes = append(spaceTypes, k.Type)
	AddEffect(k)
}

// spcSync matches dsp.spcBeats.
var spcSync = []string{"off", "1/32", "1/16t", "1/16", "1/16d", "1/8t", "1/8", "1/8d", "1/4t", "1/4", "1/4d", "1/2", "1 bar", "2 bars", "4 bars"}

func syncp(name, label string, def float64) Param { return enump(name, label, def, spcSync...) }

// spcShapes matches the dsp shapes.
var spcShapes = []string{"sine", "triangle", "saw up", "saw down", "square", "random", "smooth random"}

func pct(name, label string, def float64) Param { return lin(name, label, "", 0, 1, def) }

var spcIRNames = []string{"small room", "wood room", "studio live room", "drum room", "echo chamber", "concert hall", "large hall", "cathedral",
	"bright plate", "dark plate", "spring tank", "car interior", "phone speaker", "small box", "tiled bathroom", "stairwell", "tunnel", "canyon"}

func init() {
	const rev = "Reverb"
	spcAdd(&Kind{Type: "hall", DefaultMix: 0.35, Group: rev, Label: "Hall reverb", Desc: "Large, smooth space with separate early reflections and a decay time you can shape for lows and highs", Params: []Param{
		logp("size", "Size", "m", 8, 70, 30),
		logp("decay", "Decay", "s", 0.2, 20, 2.4),
		lin("predelay", "Pre-delay", "ms", 0, 250, 12),
		pct("early", "Early reflections", 0.35),
		pct("late", "Tail", 0.8),
		logp("lowMult", "Low decay", "x", 0.3, 2.5, 1.2),
		logp("highMult", "High decay", "x", 0.1, 1.5, 0.5),
		logp("highcut", "High cut", "Hz", 1000, 20000, 12000),
		adv(pct("diffusion", "Diffusion", 0.8)),
		adv(logp("lowXover", "Low crossover", "Hz", 100, 1500, 500)),
		adv(logp("highXover", "High crossover", "Hz", 1000, 16000, 5000)),
		adv(logp("lowcut", "Low cut", "Hz", 10, 1000, 20)),
		adv(lin("width", "Width", "", 0, 1.5, 1)),
		adv(desc(logp("spin", "Spin", "Hz", 0.05, 8, 1), "How fast the tail moves")),
		adv(desc(pct("wander", "Wander", 0.3), "How far the tail moves")),
	}})
	spcAdd(&Kind{Type: "room", DefaultMix: 0.3, Group: rev, Label: "Room reverb", Desc: "Small to medium rooms with clear walls and a dense, short tail", Params: []Param{
		enump("room", "Shape", 0, "small room", "live room", "hall", "stage", "corridor", "stairwell", "garage", "cathedral"),
		lin("size", "Size", "m", 3, 32, 10),
		logp("decay", "Decay", "s", 0.1, 8, 0.6),
		lin("predelay", "Pre-delay", "ms", 0, 200, 4),
		pct("early", "Early reflections", 0.6),
		pct("late", "Tail", 0.6),
		logp("damping", "Damping", "Hz", 500, 20000, 6000),
		adv(pct("diffusion", "Diffusion", 0.7)),
		adv(pct("lowBoost", "Low boost", 0.2)),
		adv(logp("boostFreq", "Boost frequency", "Hz", 50, 1050, 300)),
		adv(logp("lowcut", "Low cut", "Hz", 10, 1000, 30)),
		adv(logp("highcut", "High cut", "Hz", 1000, 20000, 14000)),
		adv(lin("width", "Width", "", 0, 1.5, 1)),
		adv(pct("wander", "Movement", 0.2)),
	}})
	spcAdd(&Kind{Type: "plate", DefaultMix: 0.3, Group: rev, Label: "Plate reverb", Desc: "Bright, instantly dense plate, good on vocals and snares", Params: []Param{
		logp("decay", "Decay", "s", 0.2, 20, 1.8),
		lin("predelay", "Pre-delay", "ms", 0, 250, 0),
		logp("damping", "Damping", "Hz", 500, 20000, 7000),
		lin("size", "Plate size", "x", 0.4, 1.6, 1),
		pct("diffusion", "Diffusion", 0.9),
		pct("modulation", "Modulation", 0.4),
		adv(logp("lowMult", "Low decay", "x", 0.3, 2, 1)),
		adv(logp("lowcut", "Low cut", "Hz", 10, 1000, 60)),
		adv(logp("highcut", "High cut", "Hz", 1000, 20000, 14000)),
		adv(lin("width", "Width", "", 0, 1.5, 1)),
	}})
	spcAdd(&Kind{Type: "earlyref", DefaultMix: 0.3, Group: rev, Label: "Early reflections", Desc: "Only the first echoes of a room, to place a sound without a tail", Params: []Param{
		enump("room", "Shape", 1, "small room", "live room", "hall", "stage", "corridor", "stairwell", "garage", "cathedral"),
		lin("size", "Size", "m", 2, 40, 8),
		lin("predelay", "Pre-delay", "ms", 0, 100, 0),
		logp("damping", "Damping", "Hz", 1000, 20000, 9000),
		lin("width", "Width", "", 0, 1.5, 1),
		lin("level", "Level", "dB", -24, 12, 0),
		adv(logp("lowcut", "Low cut", "Hz", 10, 1000, 20)),
	}})
	spcAdd(&Kind{Type: "spring", DefaultMix: 0.3, Group: rev, Label: "Spring reverb", Desc: "Three-spring tank with the splash and chirp of a guitar amp", Params: []Param{
		logp("decay", "Decay", "s", 0.3, 6, 2.2),
		pct("tension", "Tension", 0.5),
		pct("chirp", "Splash", 0.7),
		logp("tone", "Tone", "Hz", 1000, 5000, 3800),
		pct("drive", "Drive", 0.2),
		adv(pct("wobble", "Wobble", 0.2)),
		adv(logp("lowcut", "Low cut", "Hz", 20, 1000, 120)),
		adv(lin("width", "Width", "", 0, 1.5, 0.8)),
	}})
	spcAdd(&Kind{Type: "shimmer", DefaultMix: 0.4, Group: rev, Label: "Shimmer reverb", Desc: "A long tail that climbs in pitch each time round", Params: []Param{
		pct("shimmer", "Shimmer", 0.5),
		logp("decay", "Decay", "s", 0.5, 20, 5),
		pct("size", "Size", 0.7),
		intp("pitch", "Pitch", -12, 24, 12),
		enump("second", "Second voice", 0, "off", "fifth", "octave and fifth", "two octaves", "octave down"),
		logp("tone", "Shimmer tone", "Hz", 500, 16000, 5000),
		lin("predelay", "Pre-delay", "ms", 0, 250, 20),
		adv(pct("modulation", "Modulation", 0.4)),
		adv(logp("lowcut", "Low cut", "Hz", 20, 1000, 120)),
		adv(lin("width", "Width", "", 0, 1.5, 1)),
	}})
	spcAdd(&Kind{Type: "gatedverb", DefaultMix: 0.4, Group: rev, Label: "Gated reverb", Desc: "A big burst of reverb that stops dead, the 80s snare sound", Params: []Param{
		pct("size", "Size", 0.6),
		logp("hold", "Hold", "ms", 30, 1500, 220),
		logp("release", "Release", "ms", 5, 500, 40),
		lin("threshold", "Threshold", "dB", -60, 0, -30),
		logp("tone", "Tone", "Hz", 1000, 20000, 9000),
		pct("early", "Early reflections", 0.5),
		adv(lin("predelay", "Pre-delay", "ms", 0, 150, 0)),
		adv(logp("lowcut", "Low cut", "Hz", 20, 1000, 80)),
		adv(lin("width", "Width", "", 0, 1.5, 1)),
	}})
	spcAdd(&Kind{Type: "reverseverb", DefaultMix: 0.4, Group: rev, Label: "Reverse reverb", Desc: "A tail that swells up instead of dying away", Params: []Param{
		syncp("sync", "Length", 11),
		logp("time", "Length (sync off)", "ms", 80, 3000, 600),
		pct("curve", "Curve", 0.5),
		pct("diffusion", "Smoothness", 1),
		logp("tone", "Tone", "Hz", 1000, 20000, 7000),
		adv(lin("end", "End fade", "ms", 2, 150, 15)),
		adv(logp("lowcut", "Low cut", "Hz", 20, 1000, 120)),
		adv(lin("width", "Width", "", 0, 1.5, 1)),
	}})
	spcAdd(&Kind{Type: "freeze", DefaultMix: 0.5, Group: rev, Label: "Infinite reverb", Desc: "Turn on Freeze to hold the sound in the room for as long as you like", Params: []Param{
		desc(boolp("freeze", "Freeze", 0), "Holds the current tail and stops new sound going in"),
		pct("size", "Size", 0.8),
		logp("decay", "Decay when not frozen", "s", 0.5, 20, 8),
		lin("tone", "Tone", "", -1, 1, 0),
		pct("drift", "Drift", 0.4),
		adv(logp("fade", "Freeze fade", "ms", 5, 1000, 120)),
		adv(logp("lowcut", "Low cut", "Hz", 20, 1000, 60)),
		adv(lin("width", "Width", "", 0, 1.5, 1)),
	}})
	spcAdd(&Kind{Type: "convolution", DefaultMix: 0.35, Group: rev, Label: "Convolution reverb", Desc: "Places a sound inside a recorded or built-in space. Load your own impulse response to replace the built-in one", Assets: []string{"ir"}, Params: []Param{
		desc(enump("ir", "Space", 5, spcIRNames...), "Used when no impulse file is loaded"),
		lin("predelay", "Pre-delay", "ms", 0, 500, 0),
		desc(logp("decay", "Decay", "x", 0.1, 2, 1), "Shortens or stretches how fast the tail falls"),
		desc(lin("length", "Length", "", 0.02, 1, 1), "Keeps only the start of the impulse"),
		logp("size", "Size", "x", 0.5, 2, 1),
		logp("lowcut", "Low cut", "Hz", 20, 1000, 20),
		logp("highcut", "High cut", "Hz", 1000, 20000, 20000),
		boolp("reverse", "Reverse", 0),
		adv(lin("width", "Width", "", 0, 1.5, 1)),
		adv(lin("level", "Level", "dB", -24, 12, 0)),
	}})
}
