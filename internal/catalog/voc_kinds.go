package catalog

// VoiceRanges are the singer ranges of the pitch tools.
var VoiceRanges = []string{"any voice", "soprano", "alto", "tenor", "bass", "instrument"}

// VoiceScales lists the scales of the voice effects in enum order. The DSP side
// holds the matching semitone sets.
var VoiceScales = []string{"chromatic", "major", "minor", "dorian", "phrygian", "lydian", "mixolydian", "harmonic-minor", "pentatonic-major", "pentatonic-minor", "blues", "whole-tone", "phrygian-dominant"}

var pitchClasses = []string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

func init() {
	ps := []Param{
		desc(enump("key", "Key from", 0, "project", "below"), "Follow the project key, or the root and scale set here"),
		enump("root", "Root", 0, pitchClasses...),
		enump("scale", "Scale", 0, VoiceScales...),
		desc(lin("speed", "Retune speed", "ms", 0, 400, 20), "0 snaps hard to the note, 20 to 60 sounds tuned but natural, 100 and up only fixes long notes"),
		desc(lin("amount", "Amount", "", 0, 1, 1), "How far notes are pulled to the target"),
		desc(lin("humanise", "Humanise", "", 0, 1, 0), "Loosens the tuning on held notes so vibrato survives"),
		desc(lin("formant", "Throat", "semi", -12, 12, 0), "Moves the voice's resonances: down for a bigger body, up for a smaller one"),
		desc(enump("range", "Voice", 0, VoiceRanges...), "A narrower range tracks better; higher voices also get lower delay"),
		desc(boolp("fast", "Low delay", 0), "About half the delay, for singing through it live. Very low notes are skipped"),
		adv(desc(lin("flex", "Flex", "", 0, 1, 0), "Only corrects notes that are already close, leaving slides and bends alone")),
		adv(desc(lin("bias", "Note bias", "cents", -50, 50, 0), "Leans towards the note above or below when in doubt")),
		adv(desc(lin("hysteresis", "Note hold", "cents", 0, 50, 10), "How far past the midpoint the voice must go before the target changes")),
		adv(lin("offset", "Fine offset", "cents", -100, 100, 0)),
		adv(intp("transpose", "Transpose", -24, 24, 0)),
		adv(lin("vibDepth", "Vibrato depth", "cents", 0, 200, 0)),
		adv(lin("vibRate", "Vibrato rate", "Hz", 1, 10, 5.5)),
		adv(lin("vibOnset", "Vibrato delay", "s", 0, 2, 0.3)),
		adv(desc(boolp("follow", "Follow key input", 0), "Sing the notes of the track chosen as key input instead of the scale")),
	}
	names := []string{"note.c", "note.cs", "note.d", "note.ds", "note.e", "note.f", "note.fs", "note.g", "note.gs", "note.a", "note.as", "note.b"}
	for i, n := range names {
		ps = append(ps, adv(desc(boolp(n, "Allow "+pitchClasses[i], 1), "Turn off to keep this note from being a target")))
	}
	AddEffect(&Kind{Type: "autotune", Group: "Pitch and voice", Label: "Autotune", Desc: "Pitch correction for one voice: natural tuning, hard snap, throat shift, added vibrato",
		Params: ps, Sidechain: true, Reports: []string{"pitch", "target", "cents", "confidence"}})
}

func init() {
	ps := []Param{
		desc(enump("key", "Key from", 0, "project", "below"), "Follow the project key, or the root and scale set here"),
		enump("root", "Root", 0, pitchClasses...),
		enump("scale", "Scale", 1, VoiceScales...),
		lin("level", "Harmony level", "dB", -70, 12, -6),
		lin("dry", "Lead level", "dB", -70, 12, 0),
	}
	for i, d := range []struct {
		step, pan float64
	}{{2, -0.5}, {4, 0.5}, {0, -0.8}, {0, 0.8}} {
		n, l := "v"+string(rune('1'+i)), "Part "+string(rune('1'+i))
		s := desc(intp(n+".step", l+" interval", -14, 14, d.step), "Scale steps from the lead: 2 is a third above, 4 a fifth, -3 a fourth below, 0 is off")
		if i > 1 {
			s = adv(s)
		}
		ps = append(ps, s, adv(lin(n+".level", l+" level", "dB", -70, 12, 0)), adv(lin(n+".pan", l+" pan", "", -1, 1, d.pan)))
	}
	ps = append(ps,
		desc(lin("humanise", "Humanise", "", 0, 1, 0.3), "Small pitch and timing differences between the parts"),
		adv(desc(lin("tune", "Tuning", "", 0, 1, 0.5), "0 copies the lead's pitch wobble, 1 sings the exact notes")),
		adv(lin("formant", "Throat", "semi", -12, 12, 0)),
		adv(desc(enump("steps", "Count in", 0, "scale steps", "semitones"), "Semitones keep the same distance whatever the key")),
		adv(enump("range", "Voice", 0, VoiceRanges...)),
	)
	AddEffect(&Kind{Type: "harmoniser", Group: "Pitch and voice", Label: "Harmoniser", Desc: "Adds up to four backing parts in key to one voice", Params: ps, Reports: []string{"pitch"}})
}
