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

	const dly = "Delay"
	spcAdd(&Kind{Type: "multitap", DefaultMix: 0.4, Group: dly, Label: "Multitap delay", Desc: "Up to 16 echoes in a pattern across the stereo field. Draw your own levels with the drawn shape", Data: []string{"levels", "pans"}, Params: []Param{
		syncp("sync", "Tap spacing", 6),
		logp("time", "Spacing (sync off)", "ms", 5, 2000, 200),
		intp("taps", "Taps", 1, 16, 6),
		enump("shape", "Shape", 0, "fade out", "fade in", "even", "swell", "accent", "drawn"),
		pct("spread", "Stereo spread", 0.7),
		lin("feedback", "Feedback", "", 0, 0.95, 0.2),
		logp("tone", "Tone", "Hz", 300, 20000, 7000),
		adv(pct("swing", "Swing", 0)),
		adv(desc(lin("skew", "Rush or drag", "", -1, 1, 0), "Bunches the echoes toward the start or the end")),
		adv(logp("lowcut", "Low cut", "Hz", 10, 2000, 80)),
	}})
	spcAdd(&Kind{Type: "revdelay", DefaultMix: 0.45, Group: dly, Label: "Reverse delay", Desc: "Plays what you just did backwards, in time with the song", Params: []Param{
		syncp("sync", "Length", 9),
		logp("time", "Length (sync off)", "ms", 20, 4000, 500),
		lin("feedback", "Feedback", "", 0, 0.95, 0.3),
		pct("smooth", "Smooth joins", 0.3),
		logp("tone", "Tone", "Hz", 300, 20000, 9000),
		adv(pct("cross", "Swap sides", 0)),
		adv(logp("lowcut", "Low cut", "Hz", 10, 2000, 60)),
	}})
	spcAdd(&Kind{Type: "duckdelay", DefaultMix: 0.4, Group: dly, Label: "Ducking delay", Desc: "Echoes that step back while you play and rise in the gaps", Reports: []string{"gr"}, Params: []Param{
		enump("mode", "Mode", 0, "stereo", "ping-pong", "two times"),
		syncp("sync", "Time", 9),
		adv(syncp("syncR", "Right time", 7)),
		logp("time", "Time (sync off)", "ms", 1, 4000, 400),
		lin("feedback", "Feedback", "", 0, 0.98, 0.35),
		pct("duck", "Duck", 0.7),
		lin("threshold", "Duck threshold", "dB", -60, 0, -30),
		logp("release", "Duck release", "ms", 20, 2000, 350),
		logp("tone", "Tone", "Hz", 300, 20000, 6000),
		adv(logp("lowcut", "Low cut", "Hz", 10, 2000, 150)),
		adv(lin("width", "Width", "", 0, 1.5, 1)),
	}})
	spcAdd(&Kind{Type: "dubdelay", DefaultMix: 0.45, Group: dly, Label: "Dub delay", Desc: "Repeats pass through a moving filter and a hot tape stage. Push feedback past one for endless dub echoes", Params: []Param{
		syncp("sync", "Time", 7),
		logp("time", "Time (sync off)", "ms", 1, 4000, 375),
		lin("feedback", "Feedback", "", 0, 1.2, 0.6),
		enump("type", "Filter", 0, "lowpass", "bandpass", "highpass"),
		logp("cutoff", "Cutoff", "Hz", 60, 12000, 1800),
		pct("resonance", "Resonance", 0.4),
		lin("lfoDepth", "Sweep", "oct", 0, 4, 1),
		desc(pct("send", "Send", 1), "Turn down to stop feeding the echo and let it ring"),
		adv(logp("lfoRate", "Sweep rate", "Hz", 0.02, 10, 0.2)),
		adv(pct("drive", "Drive", 0.4)),
		adv(pct("wow", "Wow", 0.2)),
		adv(boolp("pingpong", "Ping-pong", 0)),
		adv(logp("lowcut", "Low cut", "Hz", 10, 1000, 90)),
	}})
	const mod = "Modulation"
	spcAdd(&Kind{Type: "ensemble", Group: mod, Label: "String ensemble", Desc: "The lush three-phase chorus of old string machines", Params: []Param{
		logp("rate", "Rate", "Hz", 0.05, 5, 0.6),
		pct("depth", "Depth", 0.6),
		logp("vibRate", "Shimmer rate", "Hz", 2, 12, 6),
		pct("vibDepth", "Shimmer depth", 0.35),
		lin("width", "Width", "", 0, 1.5, 1),
		pct("dry", "Dry", 0),
		adv(intp("voices", "Voices", 2, 6, 3)),
		adv(logp("tone", "Tone", "Hz", 1000, 20000, 9000)),
	}})
	spcAdd(&Kind{Type: "dimension", Group: mod, Label: "Dimension", Desc: "Widens a sound without an obvious wobble", Params: []Param{
		enump("mode", "Mode", 1, "1 subtle", "2 wide", "3 deep", "4 strong"),
		pct("amount", "Amount", 0.7),
		adv(logp("tone", "Tone", "Hz", 1000, 20000, 9000)),
		adv(logp("lowcut", "Keep lows centred below", "Hz", 20, 1000, 200)),
	}})
	spcAdd(&Kind{Type: "univibe", Group: mod, Label: "Uni-vibe", Desc: "The throbbing phase pedal of late 60s guitar", Params: []Param{
		logp("rate", "Speed", "Hz", 0.1, 12, 1.6),
		syncp("sync", "Sync", 0),
		pct("intensity", "Intensity", 0.7),
		enump("mode", "Mode", 0, "chorus", "vibrato"),
		adv(pct("center", "Centre", 0.5)),
		adv(lin("feedback", "Feedback", "", 0, 0.9, 0.1)),
		adv(pct("stereo", "Stereo phase", 0.15)),
	}})
	spcAdd(&Kind{Type: "tremolo", Group: mod, Label: "Tremolo", Desc: "Volume pulses, free or in time, with a two-band harmonic mode", Params: []Param{
		syncp("sync", "Sync", 0),
		logp("rate", "Rate", "Hz", 0.05, 30, 5),
		pct("depth", "Depth", 0.6),
		enump("shape", "Shape", 0, spcShapes...),
		pct("stereo", "Stereo phase", 0),
		pct("smooth", "Smooth", 0.2),
		enump("mode", "Mode", 0, "volume", "harmonic"),
		adv(pct("phase", "Start phase", 0)),
	}})
	spcAdd(&Kind{Type: "autopan", Group: mod, Label: "Auto-pan", Desc: "Moves the sound from side to side", Params: []Param{
		syncp("sync", "Sync", 11),
		logp("rate", "Rate (sync off)", "Hz", 0.02, 20, 0.5),
		pct("depth", "Depth", 0.8),
		enump("shape", "Shape", 0, spcShapes...),
		pct("smooth", "Smooth", 0.2),
		adv(pct("phase", "Start phase", 0)),
	}})
	spcAdd(&Kind{Type: "vibrato", Group: mod, Label: "Vibrato", Desc: "Pitch wobble with a set depth in cents and an optional slow start", Params: []Param{
		logp("rate", "Rate", "Hz", 0.1, 14, 5.5),
		lin("depth", "Depth", "cents", 0, 200, 30),
		syncp("sync", "Sync", 0),
		lin("onset", "Fade in", "s", 0, 3, 0),
		adv(enump("shape", "Shape", 0, spcShapes[:2]...)),
		adv(pct("stereo", "Stereo phase", 0)),
	}})
	spcAdd(&Kind{Type: "rotary", Group: mod, Label: "Rotary speaker", Desc: "Spinning horn and drum cabinet for organ and guitar", Params: []Param{
		desc(enump("speed", "Speed", 1, "stop", "slow", "fast"), "Automate this to ramp between speeds"),
		pct("drive", "Drive", 0.2),
		pct("horn", "Horn", 0.8),
		pct("drum", "Drum", 0.8),
		pct("distance", "Mic distance", 0.4),
		pct("spread", "Mic spread", 0.8),
		adv(lin("ramp", "Ramp speed", "x", 0.1, 4, 1)),
		adv(logp("slow", "Slow speed", "Hz", 0.2, 2, 0.8)),
		adv(logp("fast", "Fast speed", "Hz", 3, 10, 6.7)),
		adv(logp("crossover", "Crossover", "Hz", 300, 2000, 800)),
	}})
	spcAdd(&Kind{Type: "ringmod", Group: mod, Label: "Ring modulator", Desc: "Multiplies the sound by a tone, for bells, robots and tremble. Can use another track instead of the tone", Sidechain: true, Params: []Param{
		logp("freq", "Frequency", "Hz", 0.5, 8000, 220),
		enump("shape", "Shape", 0, "sine", "triangle", "square"),
		desc(pct("bias", "Keep original", 0), "Blends toward tremolo, which keeps the original pitch"),
		logp("lfoRate", "Sweep rate", "Hz", 0.02, 20, 0.5),
		lin("lfoDepth", "Sweep", "oct", 0, 4, 0),
		pct("stereo", "Stereo offset", 0),
		adv(logp("tone", "Tone", "Hz", 500, 20000, 20000)),
		desc(boolp("external", "Use key input", 0), "Multiply by the track chosen as key input"),
	}})
	spcAdd(&Kind{Type: "freqshift", Group: mod, Label: "Frequency shifter", Desc: "Slides every frequency by the same number of Hz. Small shifts phase endlessly, large ones turn metallic", Params: []Param{
		lin("shift", "Shift", "Hz", -500, 500, 5),
		enump("range", "Range", 1, "x0.1", "x1", "x10"),
		enump("mode", "Mode", 0, "one way", "opposite sides", "both ways"),
		lin("feedback", "Feedback", "", 0, 0.95, 0),
		logp("delay", "Feedback delay", "ms", 1, 500, 10),
		pct("lfoDepth", "Sweep", 0),
		adv(logp("lfoRate", "Sweep rate", "Hz", 0.02, 20, 0.2)),
		adv(syncp("sync", "Sweep sync", 0)),
	}})
	spcAdd(&Kind{Type: "flanger", Group: mod, Label: "Flanger", Desc: "Jet sweep that can pass through zero like two tape machines", Params: []Param{
		logp("rate", "Rate", "Hz", 0.01, 10, 0.15),
		syncp("sync", "Sync", 0),
		pct("depth", "Depth", 0.8),
		logp("delay", "Delay", "ms", 0.2, 4.5, 3),
		lin("feedback", "Feedback", "", -0.95, 0.95, 0.2),
		boolp("zero", "Through zero", 1),
		boolp("invert", "Invert", 0),
		pct("stereo", "Stereo phase", 0.1),
		adv(pct("blend", "Blend", 1)),
		adv(enump("shape", "Shape", 0, spcShapes[:2]...)),
	}})
}
