package catalog

import "sort"

var presets = map[string]*Preset{}

func addPreset(p *Preset) {
	p.Source = "builtin"
	presets[p.Name] = p
}

// Presets returns builtin presets, optionally filtered by kind.
func Presets(kind string) []*Preset {
	var out []*Preset
	for _, p := range presets {
		if kind == "" || p.Kind == kind {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// GetPreset finds a builtin preset by name.
func GetPreset(name string) (*Preset, bool) { p, ok := presets[name]; return p, ok }

// DefaultPreset is the preset a new instrument of the given type starts with.
func DefaultPreset(kind string) string {
	for _, id := range StudioVoices {
		if kind == id {
			return kind + "/amber-natural"
		}
	}
	switch kind {
	case "keys":
		return "keys/tine-piano"
	case "bass":
		return "bass/round-sub"
	case "lead":
		return "lead/saw-lead"
	case "pad":
		return "pad/warm-pad"
	case "drumkit2":
		return "drumkit2/808"
	case "drums":
		return "drums/analog-kit"
	case "sampler":
		return "sampler/basic"
	}
	return ""
}

func init() {
	// Keys
	addPreset(&Preset{Name: "keys/tine-piano", Label: "Tine piano", Kind: "keys", Tags: []string{"fm", "electric piano"}, Params: map[string]float64{
		"osc1.wave": 6, "fm.ratio": 1, "fm.index": 2.2, "fm.decay": 0.9, "osc1.level": 0.85,
		"osc2.wave": 0, "osc2.level": 0.25, "osc2.octave": 1, "osc2.fine": 3,
		"amp.attack": 0.002, "amp.decay": 1.6, "amp.sustain": 0.25, "amp.release": 0.45,
		"filter.type": 1, "filter.cutoff": 6500, "filter.resonance": 0.05, "velocity.amount": 0.85, "drift": 0.05,
	}})
	addPreset(&Preset{Name: "keys/drawbar-organ", Label: "Drawbar organ", Kind: "keys", Tags: []string{"organ"}, Params: map[string]float64{
		"osc1.wave": 0, "osc1.level": 0.7, "osc2.wave": 0, "osc2.octave": 1, "osc2.level": 0.45, "sub.level": 0.35,
		"amp.attack": 0.004, "amp.decay": 0.1, "amp.sustain": 1, "amp.release": 0.06,
		"filter.type": 1, "filter.cutoff": 9000, "lfo.rate": 6.2, "lfo.toAmp": 0.12, "velocity.amount": 0.1,
	}})
	addPreset(&Preset{Name: "keys/glass-bells", Label: "Glass bells", Kind: "keys", Tags: []string{"fm", "bell"}, Params: map[string]float64{
		"osc1.wave": 6, "fm.ratio": 3.5, "fm.index": 5, "fm.decay": 1.8, "osc1.level": 0.7,
		"amp.attack": 0.001, "amp.decay": 3, "amp.sustain": 0, "amp.release": 2.5, "filter.type": 0, "drift": 0.15,
	}})
	addPreset(&Preset{Name: "keys/guitar-pluck", Label: "Guitar-like pluck", Kind: "keys", Tags: []string{"pluck"}, Params: map[string]float64{
		"osc1.wave": 2, "osc1.level": .65, "osc2.wave": 0, "osc2.level": .25, "osc2.octave": 1,
		"amp.attack": .002, "amp.decay": .32, "amp.sustain": .06, "amp.release": .14, "filter.type": 1, "filter.cutoff": 2600, "velocity.amount": .8,
	}})
	// Bass
	addPreset(&Preset{Name: "bass/round-sub", Label: "Round sub", Kind: "bass", Tags: []string{"sub"}, Params: map[string]float64{
		"osc1.wave": 1, "osc1.octave": -1, "osc1.level": 0.9, "sub.level": 0.4,
		"amp.attack": 0.003, "amp.decay": 0.3, "amp.sustain": 0.85, "amp.release": 0.08,
		"filter.type": 1, "filter.cutoff": 900, "filter.resonance": 0.1, "mono": 1, "glide": 0.02, "drive": 0.15,
	}})
	addPreset(&Preset{Name: "bass/rubber-acid", Label: "Rubber acid", Kind: "bass", Tags: []string{"acid", "resonant"}, Params: map[string]float64{
		"osc1.wave": 2, "osc1.octave": -1, "osc1.level": 0.9,
		"amp.attack": 0.002, "amp.decay": 0.25, "amp.sustain": 0.6, "amp.release": 0.05,
		"filter.type": 1, "filter.cutoff": 380, "filter.resonance": 0.78, "filter.envAmount": 3.5,
		"fenv.attack": 0.001, "fenv.decay": 0.18, "fenv.sustain": 0.0, "fenv.release": 0.1, "filter.velocity": 1.5,
		"mono": 1, "glide": 0.06, "drive": 0.45,
	}})
	addPreset(&Preset{Name: "bass/fuzz-bass", Label: "Fuzz bass", Kind: "bass", Tags: []string{"distorted"}, Params: map[string]float64{
		"osc1.wave": 3, "osc1.octave": -1, "osc2.wave": 2, "osc2.octave": -1, "osc2.fine": -9, "osc2.level": 0.6,
		"amp.attack": 0.002, "amp.decay": 0.2, "amp.sustain": 0.9, "amp.release": 0.06,
		"filter.type": 1, "filter.cutoff": 1400, "filter.resonance": 0.25, "drive": 0.8, "mono": 1,
	}})
	// Leads
	addPreset(&Preset{Name: "lead/saw-lead", Label: "Saw lead", Kind: "lead", Tags: []string{"bright"}, Params: map[string]float64{
		"osc1.wave": 2, "osc2.wave": 2, "osc2.fine": 9, "osc2.level": 0.6,
		"amp.attack": 0.004, "amp.decay": 0.2, "amp.sustain": 0.8, "amp.release": 0.18,
		"filter.type": 1, "filter.cutoff": 3200, "filter.resonance": 0.25, "filter.envAmount": 1.5,
		"lfo.rate": 5.5, "lfo.toPitch": 0.15, "lfo.delay": 0.4, "mono": 1, "glide": 0.05,
	}})
	addPreset(&Preset{Name: "lead/square-whistle", Label: "Square whistle", Kind: "lead", Tags: []string{"hollow"}, Params: map[string]float64{
		"osc1.wave": 4, "osc1.pw": 0.3, "lfo.toPw": 0.15, "lfo.rate": 0.8,
		"amp.attack": 0.01, "amp.decay": 0.2, "amp.sustain": 0.9, "amp.release": 0.2,
		"filter.type": 1, "filter.cutoff": 2600, "filter.resonance": 0.15,
	}})
	addPreset(&Preset{Name: "lead/liquid-sine", Label: "Liquid sine glide", Kind: "lead", Tags: []string{"psychedelic", "glide"}, Params: map[string]float64{
		"osc1.wave": 0, "osc2.wave": 1, "osc2.octave": 1, "osc2.level": 0.2,
		"amp.attack": 0.03, "amp.decay": 0.3, "amp.sustain": 0.85, "amp.release": 0.6,
		"filter.type": 0, "lfo.rate": 4.2, "lfo.toPitch": 0.35, "lfo.delay": 0.6, "lfo2.toPitch": 0.15, "mono": 1, "glide": 0.25, "drift": 0.3,
	}})
	// Pads
	addPreset(&Preset{Name: "pad/warm-pad", Label: "Warm pad", Kind: "pad", Tags: []string{"warm"}, Params: map[string]float64{
		"osc1.wave": 2, "osc2.wave": 2, "osc2.fine": -12, "osc2.level": 0.7, "unison.voices": 3, "unison.detune": 14,
		"amp.attack": 0.9, "amp.decay": 1, "amp.sustain": 0.8, "amp.release": 1.8,
		"filter.type": 1, "filter.cutoff": 1800, "filter.resonance": 0.15, "lfo.rate": 0.2, "lfo.toCutoff": 0.6,
		"level": 0.55,
	}})
	addPreset(&Preset{Name: "pad/drift-cloud", Label: "Drifting cloud", Kind: "pad", Tags: []string{"evolving", "psychedelic"}, Params: map[string]float64{
		"osc1.wave": 4, "osc1.pw": 0.35, "osc2.wave": 2, "osc2.octave": 1, "osc2.fine": 6, "osc2.level": 0.45,
		"noise.level": 0.05, "unison.voices": 5, "unison.detune": 22, "unison.spread": 1,
		"amp.attack": 2.5, "amp.decay": 2, "amp.sustain": 0.75, "amp.release": 4,
		"filter.type": 3, "filter.cutoff": 900, "filter.resonance": 0.55,
		"lfo.rate": 0.11, "lfo.shape": 5, "lfo.toCutoff": 2.2, "lfo.toPw": 0.2,
		"lfo2.rate": 0.03, "lfo2.toCutoff": 1.5, "lfo2.toPan": 0.6, "drift": 0.5, "level": 0.5,
	}})
	addPreset(&Preset{Name: "pad/dark-drone", Label: "Dark drone", Kind: "pad", Tags: []string{"drone", "experimental"}, Params: map[string]float64{
		"osc1.wave": 2, "osc1.octave": -1, "osc2.wave": 6, "fm.ratio": 1.414, "fm.index": 1.2, "fm.decay": 10, "osc2.level": 0.5,
		"sub.level": 0.3, "amp.attack": 3, "amp.decay": 1, "amp.sustain": 1, "amp.release": 5,
		"filter.type": 1, "filter.cutoff": 500, "filter.resonance": 0.6, "lfo2.rate": 0.02, "lfo2.toCutoff": 2.5, "drift": 0.4, "level": 0.5,
	}})
	// Drums
	addPreset(&Preset{Name: "drums/analog-kit", Label: "Analog kit", Kind: "drums", Tags: []string{"classic"}, Params: map[string]float64{}})
	addPreset(&Preset{Name: "drums/tight-kit", Label: "Tight kit", Kind: "drums", Tags: []string{"short"}, Params: map[string]float64{
		"kick.decay": 0.55, "kick.tone": 0.7, "snare.decay": 0.6, "snare.tone": 0.7, "chh.decay": 0.6, "ohh.decay": 0.5, "clap.decay": 0.6, "drive": 0.2,
	}})
	addPreset(&Preset{Name: "drums/boom-kit", Label: "Boom kit", Kind: "drums", Tags: []string{"long", "sub"}, Params: map[string]float64{
		"kick.decay": 3.5, "kick.tune": -3, "kick.tone": 0.25, "snare.decay": 1.4, "snare.tune": -2, "drive": 0.3,
	}})
	addPreset(&Preset{Name: "drums/lofi-kit", Label: "Lo-fi kit", Kind: "drums", Tags: []string{"dusty"}, Params: map[string]float64{
		"kick.tone": 0.2, "snare.tone": 0.25, "chh.tone": 0.2, "ohh.tone": 0.2, "chh.level": 0.55, "drive": 0.6, "level": 0.75,
	}})
	// Sampler
	addPreset(&Preset{Name: "sampler/basic", Label: "Basic sampler", Kind: "sampler", Params: map[string]float64{}})
	addPreset(&Preset{Name: "sampler/reverse-swell", Label: "Reverse swell", Kind: "sampler", Tags: []string{"reverse"}, Params: map[string]float64{
		"reverse": 1, "amp.attack": 0.4, "amp.release": 1.2, "filter.type": 1, "filter.cutoff": 5000,
	}})
	addPreset(&Preset{Name: "sampler/grain-cloud", Label: "Grain cloud", Kind: "sampler", Tags: []string{"granular", "texture"}, Params: map[string]float64{
		"grain.enabled": 1, "grain.size": 0.12, "grain.density": 45, "grain.spray": 0.35, "grain.scan": 0.05,
		"grain.pitchJitter": 0.3, "grain.reverse": 0.3, "grain.stereo": 0.9, "amp.attack": 1.2, "amp.release": 2.5,
	}})
	// Effects
	addPreset(&Preset{Name: "delay/tape-echo", Label: "Tape echo", Kind: "delay", Params: map[string]float64{"sync": 7, "feedback": 0.55, "tone": 3200, "wow": 0.35, "flutter": 0.25, "saturate": 0.5}})
	addPreset(&Preset{Name: "delay/dub-throw", Label: "Dub throw", Kind: "delay", Params: map[string]float64{"sync": 10, "feedback": 0.78, "tone": 2200, "wow": 0.2, "pingpong": 1, "saturate": 0.6}})
	addPreset(&Preset{Name: "reverb/small-room", Label: "Small room", Kind: "reverb", Params: map[string]float64{"size": 0.3, "decay": 0.7, "damping": 0.55, "predelay": 4}})
	addPreset(&Preset{Name: "reverb/endless-hall", Label: "Endless hall", Kind: "reverb", Params: map[string]float64{"size": 0.95, "decay": 14, "damping": 0.25, "predelay": 40, "modulation": 0.7}})
	addPreset(&Preset{Name: "filter/slow-sweep", Label: "Slow sweep", Kind: "filter", Params: map[string]float64{"type": 0, "cutoff": 700, "resonance": 0.65, "lfoRate": 0.08, "lfoDepth": 3, "lfoShape": 1}})
	addPreset(&Preset{Name: "compressor/glue", Label: "Bus glue", Kind: "compressor", Params: map[string]float64{"threshold": -14, "ratio": 2, "attack": 25, "release": 200, "knee": 8, "makeup": 2}})
}
