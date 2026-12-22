// Package catalog defines every instrument, effect and parameter the engine
// understands. The UI builds its controls from this data (via the capability
// manifest), the command layer validates against it, and the renderer reads
// parameters by these names, so all three agree by construction.
package catalog

import (
	"fmt"
	"math"
	"sort"
	"sync"
)

// Param describes one numeric parameter.
type Param struct {
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	Unit     string   `json:"unit,omitempty"`
	Min      float64  `json:"min"`
	Max      float64  `json:"max"`
	Default  float64  `json:"default"`
	Scale    string   `json:"scale"` // lin, log, int, bool, enum
	Options  []string `json:"options,omitempty"`
	Advanced bool     `json:"advanced,omitempty"`
	Desc     string   `json:"desc,omitempty"`
}

// Clamp validates v against the parameter's range and type.
func (p Param) Check(v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("%s: not a finite number", p.Name)
	}
	if v < p.Min || v > p.Max {
		return fmt.Errorf("%s must be between %g and %g %s (got %g)", p.Name, p.Min, p.Max, p.Unit, v)
	}
	switch p.Scale {
	case "int", "enum", "bool":
		if v != math.Trunc(v) {
			return fmt.Errorf("%s must be a whole number (got %g)", p.Name, v)
		}
	}
	return nil
}

// Kind describes an instrument or effect type.
type Kind struct {
	Type   string  `json:"type"`
	Label  string  `json:"label"`
	Desc   string  `json:"desc"`
	Params []Param `json:"params"`

	Group      string   `json:"group,omitempty"`      // browser section, see EffectGroups
	DefaultMix float64  `json:"defaultMix,omitempty"` // dry/wet for a new insert, 0 = fully wet
	Sidechain  bool     `json:"sidechain,omitempty"`  // accepts a key input
	Assets     []string `json:"assets,omitempty"`     // file slots, e.g. "ir", "model"
	Data       []string `json:"data,omitempty"`       // drawable curves
	Zones      bool     `json:"zones,omitempty"`      // plays sample zones
	Mods       bool     `json:"mods,omitempty"`       // has a modulation matrix
	Parts      []string `json:"parts,omitempty"`      // separate outputs, e.g. drum pieces
	Reports    []string `json:"reports,omitempty"`    // live readings, e.g. "gr", "pitch"
	index      map[string]Param
	once       sync.Once
}

// Param looks up a parameter by name.
func (k *Kind) Param(name string) (Param, bool) {
	k.once.Do(func() {
		k.index = map[string]Param{}
		for _, p := range k.Params {
			k.index[p.Name] = p
		}
	})
	p, ok := k.index[name]
	return p, ok
}

// Defaults returns a map of default parameter values.
func (k *Kind) Defaults() map[string]float64 {
	m := make(map[string]float64, len(k.Params))
	for _, p := range k.Params {
		m[p.Name] = p.Default
	}
	return m
}

// Preset is a named parameter set for an instrument or effect.
type Preset struct {
	Name   string             `json:"name"`
	Label  string             `json:"label"`
	Kind   string             `json:"kind"` // instrument or effect type
	Desc   string             `json:"desc,omitempty"`
	Tags   []string           `json:"tags,omitempty"`
	Params map[string]float64 `json:"params"`
	Source string             `json:"source"` // builtin or user

	Mods []PresetMod          `json:"mods,omitempty"` // modulation matrix
	Data map[string][]float64 `json:"data,omitempty"` // drawn curves
}

// PresetMod is one modulation route of a preset.
type PresetMod struct {
	Source string  `json:"source"`
	Target string  `json:"target"`
	Amount float64 `json:"amount"`
	Via    string  `json:"via,omitempty"`
}

func lin(name, label, unit string, min, max, def float64) Param {
	return Param{Name: name, Label: label, Unit: unit, Min: min, Max: max, Default: def, Scale: "lin"}
}
func logp(name, label, unit string, min, max, def float64) Param {
	return Param{Name: name, Label: label, Unit: unit, Min: min, Max: max, Default: def, Scale: "log"}
}
func intp(name, label string, min, max, def float64) Param {
	return Param{Name: name, Label: label, Min: min, Max: max, Default: def, Scale: "int"}
}
func boolp(name, label string, def float64) Param {
	return Param{Name: name, Label: label, Min: 0, Max: 1, Default: def, Scale: "bool"}
}
func enump(name, label string, def float64, opts ...string) Param {
	return Param{Name: name, Label: label, Min: 0, Max: float64(len(opts) - 1), Default: def, Scale: "enum", Options: opts}
}
func adv(p Param) Param            { p.Advanced = true; return p }
func desc(p Param, d string) Param { p.Desc = d; return p }

// Waves lists oscillator shapes.
var Waves = []string{"sine", "triangle", "saw", "square", "pulse", "noise", "fm"}

// FilterTypes lists filter modes.
var FilterTypes = []string{"off", "lowpass", "highpass", "bandpass", "notch"}

// LFOShapes lists modulation shapes.
var LFOShapes = []string{"sine", "triangle", "saw", "square", "random", "smooth-random"}

func envParams(prefix, label string, a, d, s, r float64, advanced bool) []Param {
	ps := []Param{
		logp(prefix+".attack", label+" attack", "s", 0.001, 10, a),
		logp(prefix+".decay", label+" decay", "s", 0.001, 10, d),
		lin(prefix+".sustain", label+" sustain", "", 0, 1, s),
		logp(prefix+".release", label+" release", "s", 0.001, 20, r),
	}
	if advanced {
		for i := range ps {
			ps[i].Advanced = true
		}
	}
	return ps
}

func synthParams() []Param {
	ps := []Param{
		enump("osc1.wave", "Osc 1 wave", 2, Waves...),
		adv(intp("osc1.octave", "Osc 1 octave", -3, 3, 0)),
		adv(intp("osc1.semi", "Osc 1 semitones", -12, 12, 0)),
		adv(lin("osc1.fine", "Osc 1 fine", "cents", -100, 100, 0)),
		lin("osc1.level", "Osc 1 level", "", 0, 1, 0.8),
		adv(lin("osc1.pw", "Osc 1 pulse width", "", 0.05, 0.95, 0.5)),
		enump("osc2.wave", "Osc 2 wave", 3, Waves...),
		adv(intp("osc2.octave", "Osc 2 octave", -3, 3, 0)),
		adv(intp("osc2.semi", "Osc 2 semitones", -12, 12, 0)),
		adv(lin("osc2.fine", "Osc 2 fine", "cents", -100, 100, 7)),
		lin("osc2.level", "Osc 2 level", "", 0, 1, 0),
		adv(lin("osc2.pw", "Osc 2 pulse width", "", 0.05, 0.95, 0.5)),
		adv(lin("sub.level", "Sub oscillator", "", 0, 1, 0)),
		adv(lin("noise.level", "Noise", "", 0, 1, 0)),
		adv(desc(logp("fm.ratio", "FM ratio", "", 0.25, 16, 2), "Modulator frequency ratio for the fm wave")),
		adv(lin("fm.index", "FM index", "", 0, 20, 3)),
		adv(logp("fm.decay", "FM index decay", "s", 0.01, 10, 0.6)),
		adv(intp("unison.voices", "Unison voices", 1, 7, 1)),
		adv(lin("unison.detune", "Unison detune", "cents", 0, 50, 10)),
		adv(lin("unison.spread", "Unison stereo spread", "", 0, 1, 0.6)),
	}
	ps = append(ps, envParams("amp", "Amp", 0.005, 0.3, 0.7, 0.3, false)...)
	ps = append(ps,
		enump("filter.type", "Filter type", 1, FilterTypes...),
		logp("filter.cutoff", "Filter cutoff", "Hz", 20, 20000, 4000),
		lin("filter.resonance", "Resonance", "", 0, 1, 0.2),
		lin("filter.envAmount", "Filter envelope", "oct", -6, 6, 0),
		adv(lin("filter.keytrack", "Key tracking", "", 0, 1, 0.3)),
		adv(lin("filter.drive", "Filter drive", "", 0, 1, 0)),
		adv(lin("filter.velocity", "Velocity to cutoff", "oct", 0, 4, 0)),
	)
	ps = append(ps, envParams("fenv", "Filter env", 0.005, 0.3, 0.4, 0.3, true)...)
	ps = append(ps,
		adv(logp("lfo.rate", "LFO rate", "Hz", 0.01, 30, 5)),
		adv(enump("lfo.shape", "LFO shape", 0, LFOShapes...)),
		adv(lin("lfo.toPitch", "LFO to pitch", "semi", 0, 12, 0)),
		adv(lin("lfo.toCutoff", "LFO to cutoff", "oct", 0, 6, 0)),
		adv(lin("lfo.toAmp", "LFO to amp", "", 0, 1, 0)),
		adv(lin("lfo.toPan", "LFO to pan", "", 0, 1, 0)),
		adv(lin("lfo.toPw", "LFO to pulse width", "", 0, 0.45, 0)),
		adv(logp("lfo.delay", "LFO fade-in", "s", 0.001, 10, 0.001)),
		adv(desc(logp("lfo2.rate", "Drift LFO rate", "Hz", 0.005, 5, 0.07), "Slow free-running LFO for evolving textures")),
		adv(lin("lfo2.toCutoff", "Drift to cutoff", "oct", 0, 6, 0)),
		adv(lin("lfo2.toPitch", "Drift to pitch", "semi", 0, 2, 0)),
		adv(lin("lfo2.toPan", "Drift to pan", "", 0, 1, 0)),
		adv(desc(lin("drift", "Analog drift", "", 0, 1, 0.1), "Per-voice seeded random pitch drift")),
		adv(logp("glide", "Glide", "s", 0.001, 2, 0.001)),
		adv(boolp("mono", "Mono", 0)),
		adv(intp("polyphony", "Polyphony", 1, 32, 16)),
		adv(lin("velocity.amount", "Velocity to level", "", 0, 1, 0.7)),
		lin("tune", "Tune", "semi", -24, 24, 0),
		adv(lin("fine", "Fine tune", "cents", -100, 100, 0)),
		adv(desc(lin("drive", "Drive", "", 0, 1, 0), "Soft saturation after the filter")),
		lin("level", "Level", "", 0, 1, 0.7),
	)
	return ps
}

// DrumPieces are the drum kit voices, mapped to General MIDI notes.
var DrumPieces = []struct {
	Name  string
	Label string
	Note  int
}{
	{"kick", "Kick", 36}, {"rim", "Rim", 37}, {"snare", "Snare", 38}, {"clap", "Clap", 39},
	{"chh", "Closed hat", 42}, {"tomlo", "Low tom", 45}, {"ohh", "Open hat", 46},
	{"tommid", "Mid tom", 47}, {"tomhi", "High tom", 50}, {"crash", "Crash", 49},
	{"ride", "Ride", 51}, {"cowbell", "Cowbell", 56}, {"perc", "Perc", 60}, {"zap", "Zap", 61},
}

// DrumPieceForNote maps a MIDI note to a piece name ("" if unmapped).
func DrumPieceForNote(n int) string {
	for _, p := range DrumPieces {
		if p.Note == n {
			return p.Name
		}
	}
	switch n {
	case 35:
		return "kick"
	case 40:
		return "snare"
	case 44:
		return "chh"
	case 41, 43:
		return "tomlo"
	case 48:
		return "tommid"
	case 57:
		return "crash"
	case 53, 59:
		return "ride"
	}
	return ""
}

func drumParams() []Param {
	var ps []Param
	for i, d := range DrumPieces {
		ps = append(ps,
			lin(d.Name+".level", d.Label+" level", "", 0, 1, 0.8),
			adv(lin(d.Name+".tune", d.Label+" tune", "semi", -24, 24, 0)),
			adv(logp(d.Name+".decay", d.Label+" decay", "x", 0.1, 8, 1)),
			adv(lin(d.Name+".tone", d.Label+" tone", "", 0, 1, 0.5)),
			adv(lin(d.Name+".pan", d.Label+" pan", "", -1, 1, panFor(i))),
		)
	}
	ps = append(ps,
		lin("drive", "Kit drive", "", 0, 1, 0.1),
		adv(boolp("chokeHats", "Closed hat chokes open hat", 1)),
		adv(lin("velocity.amount", "Velocity to level", "", 0, 1, 0.8)),
		lin("level", "Kit level", "", 0, 1, 0.8),
	)
	return ps
}

func panFor(i int) float64 {
	pans := []float64{0, -0.1, 0, 0.05, 0.25, -0.3, 0.3, 0, 0.3, -0.35, 0.35, 0.2, -0.2, 0.1}
	if i < len(pans) {
		return pans[i]
	}
	return 0
}

func samplerParams() []Param {
	ps := []Param{
		lin("tune", "Tune", "semi", -24, 24, 0),
		adv(lin("fine", "Fine tune", "cents", -100, 100, 0)),
		lin("start", "Sample start", "", 0, 0.99, 0),
		boolp("reverse", "Reverse", 0),
		boolp("oneShot", "One shot (ignore note length)", 0),
		adv(boolp("loop", "Loop sustain", 0)),
		adv(lin("velocity.amount", "Velocity to level", "", 0, 1, 0.7)),
		adv(intp("polyphony", "Polyphony", 1, 32, 16)),
	}
	ps = append(ps, envParams("amp", "Amp", 0.002, 0.2, 1, 0.2, false)...)
	ps = append(ps,
		enump("filter.type", "Filter type", 0, FilterTypes...),
		logp("filter.cutoff", "Filter cutoff", "Hz", 20, 20000, 12000),
		lin("filter.resonance", "Resonance", "", 0, 1, 0.1),
		adv(boolp("grain.enabled", "Granular mode", 0)),
		adv(logp("grain.size", "Grain size", "s", 0.005, 0.5, 0.08)),
		adv(logp("grain.density", "Grain density", "/s", 1, 200, 30)),
		adv(lin("grain.position", "Grain position", "", 0, 1, 0.2)),
		adv(lin("grain.scan", "Grain scan speed", "x", -2, 2, 0.1)),
		adv(lin("grain.spray", "Position spray", "", 0, 1, 0.1)),
		adv(lin("grain.pitchJitter", "Pitch jitter", "semi", 0, 12, 0)),
		adv(lin("grain.reverse", "Reverse grain chance", "", 0, 1, 0)),
		adv(lin("grain.stereo", "Grain stereo spread", "", 0, 1, 0.5)),
		adv(intp("grain.seed", "Grain seed", 0, 99999, 1)),
		lin("level", "Level", "", 0, 1, 0.8),
	)
	return ps
}

var instruments = map[string]*Kind{}
var effects = map[string]*Kind{}

// InstrumentRoles lists synth-based instrument roles; they share the synth
// engine and differ in default preset and voice handling.
var InstrumentRoles = []string{"keys", "bass", "lead", "pad"}

func init() {
	instruments["drums"] = &Kind{Type: "drums", Label: "Drum kit", Desc: "Synthesised drum kit mapped to General MIDI notes (36 kick, 38 snare, 42 closed hat, 46 open hat ...)", Params: drumParams()}
	for _, r := range InstrumentRoles {
		label := map[string]string{"keys": "Keys", "bass": "Bass", "lead": "Lead", "pad": "Pad"}[r]
		instruments[r] = &Kind{Type: r, Label: label, Desc: "Subtractive/FM synth (" + r + " role)", Params: synthParams()}
	}
	instruments["sampler"] = &Kind{Type: "sampler", Zones: true, Label: "Sampler", Desc: "Plays WAV zones across the keyboard with envelopes, filter, reverse, loop and a granular mode", Params: samplerParams()}

	effects["eq"] = &Kind{Type: "eq", Group: "EQ and filter", Label: "EQ", Desc: "High-pass, low shelf, peak, high shelf and low-pass", Params: []Param{
		logp("lowcut", "Low cut", "Hz", 10, 2000, 10),
		logp("highcut", "High cut", "Hz", 1000, 22000, 22000),
		lin("lowGain", "Low shelf", "dB", -18, 18, 0),
		adv(logp("lowFreq", "Low shelf freq", "Hz", 30, 600, 120)),
		lin("midGain", "Mid", "dB", -18, 18, 0),
		logp("midFreq", "Mid freq", "Hz", 100, 10000, 1000),
		adv(logp("midQ", "Mid Q", "", 0.2, 10, 0.8)),
		lin("highGain", "High shelf", "dB", -18, 18, 0),
		adv(logp("highFreq", "High shelf freq", "Hz", 1500, 16000, 8000)),
		lin("output", "Output", "dB", -24, 24, 0),
	}}
	effects["filter"] = &Kind{Type: "filter", Group: "EQ and filter", Label: "Resonant filter", Desc: "State-variable filter with LFO and envelope follower (auto-wah)", Params: []Param{
		enump("type", "Type", 0, FilterTypes[1:]...),
		logp("cutoff", "Cutoff", "Hz", 20, 20000, 1200),
		lin("resonance", "Resonance", "", 0, 1, 0.5),
		lin("drive", "Drive", "", 0, 1, 0),
		logp("lfoRate", "LFO rate", "Hz", 0.01, 20, 0.25),
		lin("lfoDepth", "LFO depth", "oct", 0, 5, 0),
		adv(enump("lfoShape", "LFO shape", 0, LFOShapes...)),
		adv(lin("lfoStereo", "LFO stereo phase", "", 0, 1, 0.25)),
		adv(lin("follow", "Envelope follower", "oct", -5, 5, 0)),
	}}
	effects["compressor"] = &Kind{Type: "compressor", Group: "Dynamics", Label: "Compressor", Desc: "Feed-forward RMS compressor with soft knee", Params: []Param{
		lin("threshold", "Threshold", "dB", -60, 0, -18),
		logp("ratio", "Ratio", ":1", 1, 20, 3),
		logp("attack", "Attack", "ms", 0.1, 300, 10),
		logp("release", "Release", "ms", 5, 3000, 120),
		adv(lin("knee", "Knee", "dB", 0, 24, 6)),
		lin("makeup", "Makeup", "dB", 0, 30, 0),
	}}
	effects["limiter"] = &Kind{Type: "limiter", Group: "Dynamics", Label: "Limiter", Desc: "Look-ahead peak limiter", Params: []Param{
		lin("input", "Input gain", "dB", 0, 24, 0),
		lin("ceiling", "Ceiling", "dBFS", -12, 0, -1),
		logp("release", "Release", "ms", 1, 2000, 80),
		adv(logp("lookahead", "Look-ahead", "ms", 0.5, 10, 5)),
	}}
	effects["saturation"] = &Kind{Type: "saturation", Group: "Distortion", Label: "Saturation", Desc: "Oversampled tanh, tape and wavefold saturation", Params: []Param{
		lin("drive", "Drive", "dB", 0, 36, 6),
		enump("mode", "Mode", 0, "tanh", "tape", "fold"),
		lin("tone", "Tone", "", -1, 1, 0),
		lin("output", "Output", "dB", -24, 6, 0),
	}}
	effects["delay"] = &Kind{Type: "delay", DefaultMix: 0.35, Group: "Delay", Label: "Tape delay", Desc: "Delay with filtered, saturated feedback and wow/flutter", Params: []Param{
		enump("sync", "Sync", 7, "off", "1/32", "1/16t", "1/16", "1/16d", "1/8t", "1/8", "1/8d", "1/4t", "1/4", "1/4d", "1/2", "1"),
		logp("time", "Time (sync off)", "ms", 1, 2000, 350),
		lin("feedback", "Feedback", "", 0, 0.98, 0.45),
		logp("tone", "Tone", "Hz", 300, 20000, 5000),
		adv(logp("lowcut", "Feedback low cut", "Hz", 10, 2000, 80)),
		lin("wow", "Wow", "", 0, 1, 0.15),
		adv(lin("flutter", "Flutter", "", 0, 1, 0.1)),
		adv(lin("saturate", "Saturate", "", 0, 1, 0.3)),
		boolp("pingpong", "Ping-pong", 0),
	}}
	effects["reverb"] = &Kind{Type: "reverb", DefaultMix: 0.35, Group: "Reverb", Label: "Reverb", Desc: "Eight-line feedback delay network with damping and modulation", Params: []Param{
		lin("size", "Size", "", 0, 1, 0.6),
		logp("decay", "Decay", "s", 0.1, 30, 2.5),
		lin("damping", "Damping", "", 0, 1, 0.4),
		logp("predelay", "Pre-delay", "ms", 0.1, 300, 12),
		adv(lin("width", "Width", "", 0, 1, 1)),
		adv(lin("modulation", "Modulation", "", 0, 1, 0.3)),
		adv(logp("lowcut", "Low cut", "Hz", 10, 1000, 80)),
	}}
	effects["chorus"] = &Kind{Type: "chorus", DefaultMix: 0.35, Group: "Modulation", Label: "Chorus / flanger", Desc: "Modulated stereo delay; short delay plus feedback gives flanging", Params: []Param{
		logp("rate", "Rate", "Hz", 0.01, 10, 0.6),
		lin("depth", "Depth", "ms", 0, 10, 3),
		logp("delay", "Delay", "ms", 0.3, 40, 12),
		lin("feedback", "Feedback", "", -0.95, 0.95, 0),
	}}
	effects["phaser"] = &Kind{Type: "phaser", Group: "Modulation", Label: "Phaser", Desc: "All-pass phaser", Params: []Param{
		logp("rate", "Rate", "Hz", 0.01, 10, 0.3),
		lin("depth", "Depth", "", 0, 1, 0.7),
		intp("stages", "Stages", 2, 12, 6),
		lin("feedback", "Feedback", "", -0.95, 0.95, 0.4),
		adv(logp("center", "Center", "Hz", 100, 5000, 800)),
	}}
	effects["bitcrush"] = &Kind{Type: "bitcrush", Group: "Distortion", Label: "Bitcrusher", Desc: "Bit depth and sample-rate reduction", Params: []Param{
		lin("bits", "Bits", "", 1, 16, 8),
		intp("downsample", "Downsample", 1, 64, 4),
	}}
	effects["utility"] = &Kind{Type: "utility", Group: "Utility", Label: "Utility", Desc: "Gain, stereo width and polarity", Params: []Param{
		lin("gain", "Gain", "dB", -48, 24, 0),
		lin("width", "Width", "", 0, 2, 1),
		boolp("invert", "Invert polarity", 0),
		boolp("mono", "Mono", 0),
	}}
}

// Instrument returns an instrument kind.
func Instrument(t string) (*Kind, bool) { k, ok := instruments[t]; return k, ok }

// Effect returns an effect kind.
func Effect(t string) (*Kind, bool) { k, ok := effects[t]; return k, ok }

// Instruments returns all instrument kinds sorted by type.
func Instruments() []*Kind { return sorted(instruments) }

// Effects returns all effect kinds sorted by type.
func Effects() []*Kind { return sorted(effects) }

func sorted(m map[string]*Kind) []*Kind {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	out := make([]*Kind, len(ks))
	for i, k := range ks {
		out[i] = m[k]
	}
	return out
}

// TrackParams are automatable mixer parameters on every track.
var TrackParams = []Param{
	lin("gain", "Gain", "dB", -70, 12, 0),
	lin("pan", "Pan", "", -1, 1, 0),
}

// SendParam is the automatable send level.
var SendParam = lin("level", "Send level", "dB", -70, 6, -12)

// EffectMixParam is the universal dry/wet control.
var EffectMixParam = lin("mix", "Dry/wet", "", 0, 1, 1)
