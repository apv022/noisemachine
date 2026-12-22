package catalog

// Rate is a note length used by clocked note effects.
type Rate struct {
	Name  string
	Beats float64
}

// Rates lists note lengths from long to short; t is a triplet, d is dotted.
var Rates = []Rate{{"1/1", 4}, {"1/2d", 3}, {"1/2", 2}, {"1/4d", 1.5}, {"1/2t", 4.0 / 3}, {"1/4", 1}, {"1/8d", 0.75}, {"1/4t", 2.0 / 3},
	{"1/8", 0.5}, {"1/16d", 0.375}, {"1/8t", 1.0 / 3}, {"1/16", 0.25}, {"1/32d", 0.1875}, {"1/16t", 1.0 / 6}, {"1/32", 0.125}, {"1/32t", 1.0 / 12}, {"1/64", 0.0625}}

// RateIndex finds a rate by name, or -1.
func RateIndex(name string) int {
	for i, r := range Rates {
		if r.Name == name {
			return i
		}
	}
	return -1
}

func ratep(name, label, def string) Param {
	var opts []string
	for _, r := range Rates {
		opts = append(opts, r.Name)
	}
	return enump(name, label, float64(RateIndex(def)), opts...)
}

// ChordNames, ScaleNames and Keys list the choices of the chord and scale
// effects, in menu order. Their contents are defined in package model.
var (
	ChordNames = []string{"maj", "min", "dim", "aug", "sus2", "sus4", "5", "6", "min6", "7", "maj7", "min7", "minmaj7", "dim7", "m7b5",
		"aug7", "7sus4", "add9", "minadd9", "9", "maj9", "min9", "11", "min11", "13"}
	ScaleNames = []string{"chromatic", "major", "minor", "dorian", "phrygian", "lydian", "mixolydian", "harmonic-minor",
		"pentatonic-major", "pentatonic-minor", "blues", "whole-tone", "phrygian-dominant"}
	Keys = []string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}
)

// Option lists shared with package notefx, by index.
var (
	ArpModes    = []string{"up", "down", "up-down", "down-up", "as played", "random", "chord", "converge", "diverge"}
	Voicings    = []string{"close", "open", "drop 2", "drop 3", "shell", "wide"}
	ScaleSnaps  = []string{"nearest", "up", "down", "mute others"}
	StrumWays   = []string{"down", "up", "alternate"}
	LengthModes = []string{"fixed", "multiply", "limit"}
	FollowModes = []string{"nearest chord note", "move with the root", "bass note"}
)

func init() {
	seed := func() Param { return adv(intp("seed", "Seed", 0, 99999, 1)) }
	AddNoteEffect(&Kind{Type: "arp", Label: "Arpeggiator", Group: "Rhythm", Desc: "Plays held notes one after another in time", Data: []string{"velocity", "transpose"}, Params: []Param{
		enump("mode", "Order", 0, ArpModes...),
		ratep("rate", "Rate", "1/16"),
		intp("octaves", "Octaves", 1, 4, 1),
		desc(lin("gate", "Gate", "", 0.05, 2, 0.8), "Length of each step; above 1 the steps overlap"),
		lin("swing", "Swing", "", 0, 0.75, 0),
		boolp("latch", "Latch", 0),
		adv(desc(enump("sync", "Start", 0, "with the first note", "on the song grid"), "Where step one falls")),
		adv(intp("repeat", "Play each step", 1, 8, 1)),
		adv(desc(lin("accent", "Accent", "", 0, 1, 0), "Lowers every step that is not on a beat")),
		seed(),
	}})
	AddNoteEffect(&Kind{Type: "chord", Label: "Chord", Group: "Pitch", Desc: "Turns single notes into chords", Params: []Param{
		enump("type", "Chord", 0, append([]string{"from the scale", "seventh from the scale"}, ChordNames...)...),
		intp("inversion", "Inversion", 0, 5, 0),
		enump("voicing", "Voicing", 0, Voicings...),
		desc(lin("spread", "Strum", "ms", 0, 200, 0), "Delay from one chord note to the next"),
		lin("level", "Added notes level", "", 0, 1, 0.85),
		adv(boolp("bass", "Add the root an octave down", 0)),
	}})
	AddNoteEffect(&Kind{Type: "scale", Label: "Scale", Group: "Pitch", Desc: "Moves notes into a scale", Params: []Param{
		enump("source", "Scale from", 0, "the project", "the settings below"),
		enump("root", "Key", 0, Keys...),
		enump("scale", "Scale", 1, ScaleNames...),
		enump("snap", "Other notes", 0, ScaleSnaps...),
	}})
	AddNoteEffect(&Kind{Type: "transpose", Label: "Transpose", Group: "Pitch", Desc: "Shifts notes by semitones, scale steps and octaves", Params: []Param{
		intp("semitones", "Semitones", -36, 36, 0),
		intp("octaves", "Octaves", -4, 4, 0),
		desc(intp("steps", "Scale steps", -14, 14, 0), "Moves along the project scale"),
		adv(lin("cents", "Cents", "", -100, 100, 0)),
	}})
	AddNoteEffect(&Kind{Type: "echo", Label: "Note echo", Group: "Rhythm", Desc: "Repeats notes, softer each time and optionally stepping in pitch", Params: []Param{
		ratep("rate", "Time", "1/8"),
		intp("repeats", "Repeats", 1, 16, 3),
		lin("decay", "Level per repeat", "", 0.1, 1, 0.65),
		intp("pitch", "Pitch per repeat", -24, 24, 0),
		adv(boolp("snap", "Keep repeats in the scale", 0)),
	}})
	AddNoteEffect(&Kind{Type: "velocity", Label: "Velocity", Group: "Feel", Desc: "Shapes how hard notes are played", Params: []Param{
		desc(lin("curve", "Curve", "", -1, 1, 0), "Below zero is softer, above is harder"),
		lin("compress", "Even out", "", 0, 1, 0),
		lin("target", "Even out to", "", 0, 1, 0.75),
		lin("random", "Random", "", 0, 1, 0),
		boolp("fixed", "Same for every note", 0),
		adv(lin("min", "Lowest", "", 0, 1, 0)),
		adv(lin("max", "Highest", "", 0, 1, 1)),
		seed(),
	}})
	AddNoteEffect(&Kind{Type: "randomize", Label: "Randomise", Group: "Feel", Desc: "Random timing, pitch and dropped notes, the same on every playback", Params: []Param{
		lin("chance", "Chance to play", "", 0, 1, 1),
		lin("timing", "Timing", "beats", 0, 0.5, 0),
		intp("pitch", "Pitch range", 0, 24, 0),
		boolp("snap", "Keep in the scale", 1),
		adv(lin("octave", "Chance of an octave jump", "", 0, 1, 0)),
		seed(),
	}})
	AddNoteEffect(&Kind{Type: "humanize", Label: "Humanise", Group: "Feel", Desc: "Small, connected timing and level changes like a player's", Params: []Param{
		lin("timing", "Timing", "ms", 0, 50, 8),
		lin("velocity", "Velocity", "", 0, 0.5, 0.08),
		adv(lin("length", "Length", "", 0, 0.5, 0)),
		adv(desc(lin("drift", "Drift", "", 0, 1, 0.5), "How slowly the timing wanders")),
		seed(),
	}})
	AddNoteEffect(&Kind{Type: "strum", Label: "Strum", Group: "Rhythm", Desc: "Spreads chords like a guitar strum", Params: []Param{
		lin("time", "Time per string", "ms", 0, 120, 18),
		enump("way", "Direction", 0, StrumWays...),
		lin("tilt", "Level tilt", "", -1, 1, -0.2),
		adv(desc(lin("window", "Chord window", "ms", 1, 100, 25), "Notes this close count as one chord")),
	}})
	AddNoteEffect(&Kind{Type: "glide", Label: "Legato and glide", Group: "Feel", Desc: "Joins notes and slides between them", Params: []Param{
		boolp("legato", "Join notes", 1),
		boolp("slide", "Slide into the next note", 1),
		desc(lin("gap", "Largest gap", "beats", 0, 4, 1), "Notes further apart than this stay separate"),
		adv(lin("overlap", "Overlap", "beats", 0, 0.5, 0.03)),
	}})
	AddNoteEffect(&Kind{Type: "length", Label: "Note length", Group: "Rhythm", Desc: "Sets, scales or limits how long notes last", Params: []Param{
		enump("mode", "Mode", 0, LengthModes...),
		ratep("rate", "Length", "1/16"),
		lin("factor", "Multiply by", "", 0.05, 4, 1),
		adv(lin("min", "Shortest", "beats", 0, 4, 0)),
		adv(lin("max", "Longest", "beats", 0.01, 64, 64)),
	}})
	AddNoteEffect(&Kind{Type: "follow-chords", Label: "Follow chords", Group: "Pitch", Desc: "Fits notes to the song's chord track", Params: []Param{
		enump("mode", "Fit", 0, FollowModes...),
		enump("outside", "Where there is no chord", 0, "play as written", "mute"),
		adv(boolp("inversion", "Use the slash bass", 1)),
	}})
	AddNoteEffect(&Kind{Type: "ratchet", Label: "Ratchet", Group: "Rhythm", Desc: "Retriggers held notes for rolls", Params: []Param{
		ratep("rate", "Rate", "1/32"),
		lin("chance", "Chance per note", "", 0, 1, 1),
		desc(lin("ramp", "Level ramp", "", -1, 1, 0), "Below zero fades the roll out, above fades it in"),
		lin("gate", "Gate", "", 0.05, 1, 0.8),
		adv(intp("every", "Only every Nth note", 1, 16, 1)),
		seed(),
	}})
	AddNoteEffect(&Kind{Type: "euclid", Label: "Euclid gate", Group: "Rhythm", Desc: "Chops held notes into an evenly spread rhythm", Params: []Param{
		intp("hits", "Hits", 1, 32, 5),
		intp("steps", "Steps", 1, 32, 8),
		intp("rotate", "Rotate", 0, 31, 0),
		ratep("rate", "Step", "1/16"),
		lin("gate", "Gate", "", 0.05, 1, 0.8),
		adv(lin("ghost", "Level of the other steps", "", 0, 1, 0)),
	}})
	AddNoteEffect(&Kind{Type: "octave", Label: "Octave double", Group: "Pitch", Desc: "Adds the same note in other octaves", Params: []Param{
		intp("up", "Octaves above", 0, 3, 1),
		intp("down", "Octaves below", 0, 3, 0),
		lin("level", "Level of the added notes", "", 0, 1, 0.7),
	}})
}
