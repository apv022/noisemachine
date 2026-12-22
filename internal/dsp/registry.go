package dsp

import (
	"fmt"

	"github.com/apv022/noisemachine/internal/audio"
)

// Constructors register from an init in this package under the catalog type name.
var (
	fxCtors   = map[string]func(fs float64, seed uint64) Effect{}
	instCtors = map[string]func(fs float64, seed uint64, zones []SampleZone) Instrument{}
)

// RegisterEffect adds an effect constructor.
func RegisterEffect(typ string, f func(fs float64, seed uint64) Effect) {
	if _, dup := fxCtors[typ]; dup {
		panic("dsp: duplicate effect " + typ)
	}
	fxCtors[typ] = f
}

// RegisterInstrument adds an instrument constructor.
func RegisterInstrument(typ string, f func(fs float64, seed uint64, zones []SampleZone) Instrument) {
	if _, dup := instCtors[typ]; dup {
		panic("dsp: duplicate instrument " + typ)
	}
	instCtors[typ] = f
}

// NewInstrument builds an instrument by catalog type.
func NewInstrument(typ string, fs float64, seed uint64, zones []SampleZone) (Instrument, error) {
	if f, ok := instCtors[typ]; ok {
		return f(fs, seed, zones), nil
	}
	switch typ {
	case "drums":
		return NewDrums(fs, seed), nil
	case "sampler":
		return NewSampler(fs, seed, zones), nil
	case "keys", "bass", "lead", "pad":
		return NewSynth(fs, seed), nil
	}
	return nil, fmt.Errorf("unknown instrument %q", typ)
}

// Context is the musical state at the start of a processing block (64 frames).
// The pointer and its slices are only valid during the call.
type Context struct {
	FS      float64
	Tempo   float64
	Beat    float64 // song position in beats
	Playing bool    // false while the live transport is stopped
	KeyRoot int
	Scale   []int // semitone set of the project scale
	// Side is the key input, nil when the effect has no sidechain source.
	// It has the same length as the block passed to Process.
	SideL, SideR []float32
}

// ContextUser effects and instruments receive the context before each block.
type ContextUser interface{ SetContext(c *Context) }

// AssetUser receives the files in its asset slots, once, before processing.
// Audio is stereo at the engine rate; blobs are raw bytes.
type AssetUser interface {
	SetAssets(audio map[string]*audio.Buffer, blobs map[string][]byte) error
}

// DataUser receives drawn curves and stored profiles.
type DataUser interface{ SetData(d map[string][]float64) }

// ModRoute is one modulation-matrix route.
type ModRoute struct {
	Source, Target, Via string
	Amount              float64
}

// ModUser instruments accept a modulation matrix.
type ModUser interface{ SetMods(m []ModRoute) }

// TuningUser instruments ask hz for the frequency of a fractional MIDI note.
type TuningUser interface {
	SetTuning(hz func(note float64) float64)
}

// Expr is per-note expression.
type Expr struct {
	Cents float64
	Slide bool // glide from the previous note
	Len   int  // note length in frames, 0 = unknown (live playing)
}

// ExprInstrument takes notes with expression.
type ExprInstrument interface {
	NoteOnExpr(id, pitch int, vel float64, e Expr)
}

// Control kinds for Controller.
const (
	CtlCC           = iota // num = controller, value 0-1
	CtlBend                // value in semitones
	CtlPressure            // value 0-1
	CtlPolyPressure        // num = key, value 0-1
)

// Controller instruments react to continuous controllers.
type Controller interface {
	Control(kind, num int, value float64)
}

// PartsInstrument can write named parts to separate buffers. part returns nil
// for parts that belong in the main output.
type PartsInstrument interface {
	ProcessParts(l, r []float32, part func(name string) (pl, pr []float32))
}

// Reporter exposes live readings (gain reduction in dB as "gr", detected pitch ...).
type Reporter interface{ Report() map[string]float64 }
