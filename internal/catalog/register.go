package catalog

import "strings"

// Every instrument, effect and note effect registers here from an init in this
// package. The DSP side registers a constructor under the same type name.

var noteEffects = map[string]*Kind{}

// Group names order the effect browser.
var EffectGroups = []string{"Dynamics", "EQ and filter", "Distortion", "Delay", "Reverb", "Modulation", "Pitch and voice", "Amp and pedals", "Spectral and glitch", "Mastering", "Repair", "Utility"}

// AddInstrument registers an instrument kind.
func AddInstrument(k *Kind) { add(instruments, k) }

// AddEffect registers an effect kind.
func AddEffect(k *Kind) { add(effects, k) }

// AddNoteEffect registers a note (MIDI) effect kind.
func AddNoteEffect(k *Kind) { add(noteEffects, k) }

func add(m map[string]*Kind, k *Kind) {
	if _, dup := m[k.Type]; dup {
		panic("catalog: duplicate kind " + k.Type)
	}
	m[k.Type] = k
}

// NoteEffect returns a note effect kind.
func NoteEffect(t string) (*Kind, bool) { k, ok := noteEffects[t]; return k, ok }

// NoteEffects returns all note effect kinds sorted by type.
func NoteEffects() []*Kind { return sorted(noteEffects) }

// ModSources lists modulation-matrix sources.
var ModSources = []string{"lfo1", "lfo2", "lfo3", "lfo4", "env1", "env2", "env3", "mseg1", "mseg2", "step1", "step2",
	"velocity", "release-velocity", "keytrack", "modwheel", "bend", "pressure", "timbre", "random", "alternate",
	"macro1", "macro2", "macro3", "macro4", "macro5", "macro6", "macro7", "macro8"}

// IsModSource reports whether s names a modulation source (cc<N> is allowed).
func IsModSource(s string) bool {
	for _, x := range ModSources {
		if x == s {
			return true
		}
	}
	return strings.HasPrefix(s, "cc") && len(s) > 2 && len(s) < 6
}
