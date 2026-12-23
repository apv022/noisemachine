// Package model defines the versioned Noise Machine project format.
//
// Musical time is measured in beats (quarter notes) from the start of the
// song. Audio offsets inside source files are measured in seconds. A project
// folder holds project.json plus immutable audio under assets/.
package model

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Format identifies project files.
const Format = "noisemachine.project"

// Version is the current schema version.
const Version = 1

// Project is the whole song.
type Project struct {
	Format         string         `json:"format"`
	Version        int            `json:"version"`
	Name           string         `json:"name"`
	Lyrics         string         `json:"lyrics,omitempty"`
	Revision       int64          `json:"revision"`
	SampleRate     int            `json:"sampleRate"`
	Tempo          float64        `json:"tempo"`
	TempoPoints    []TempoPoint   `json:"tempoPoints"`
	TimeSigNum     int            `json:"timeSigNum"`
	TimeSigDen     int            `json:"timeSigDen"`
	Swing          float64        `json:"swing"`
	KeyRoot        int            `json:"keyRoot"`
	Scale          string         `json:"scale"`
	Loop           Loop           `json:"loop"`
	Metronome      Metronome      `json:"metronome"`
	RecordOffsetMs float64        `json:"recordOffsetMs"`
	Tracks         []*Track       `json:"tracks"`
	Master         *Track         `json:"master"`
	Assets         []*Asset       `json:"assets"`
	Markers        []*Marker      `json:"markers"`
	Sections       []*Section     `json:"sections"`
	UserPresets    []*UserPreset  `json:"userPresets"`
	NextIDs        map[string]int `json:"nextIds"`
	Seed           int64          `json:"seed"`

	Meters     []*MeterPoint     `json:"meters,omitempty"` // time-signature changes
	Chords     []*Chord          `json:"chords,omitempty"` // chord track
	Groups     []*Group          `json:"groups,omitempty"` // VCA / edit groups
	Scenes     []*Scene          `json:"scenes,omitempty"` // mixer snapshots
	Snapshots  map[string]string `json:"snapshots,omitempty"`
	LyricLines []*LyricLine      `json:"lyricLines,omitempty"` // timed lyrics
	Tags       *Tags             `json:"tags,omitempty"`       // release metadata
	Punch      *Loop             `json:"punch,omitempty"`      // punch-in / punch-out range
	Reference  string            `json:"reference,omitempty"`  // reference track asset for mastering
	Tuning     *Tuning           `json:"tuning,omitempty"`     // microtuning, nil = 12-TET at 440 Hz
	Launcher   *Launcher         `json:"launcher,omitempty"`   // clip launcher grid
}

// TempoPoint changes the tempo at a beat (step change).
type TempoPoint struct {
	ID   string  `json:"id"`
	Beat float64 `json:"beat"`
	BPM  float64 `json:"bpm"`
	Ramp bool    `json:"ramp,omitempty"` // glide linearly (in beats) to the next point
}

// Loop region for playback.
type Loop struct {
	Enabled bool    `json:"enabled"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
}

// Metronome settings.
type Metronome struct {
	Enabled     bool    `json:"enabled"`
	Level       float64 `json:"level"`
	CountInBars int     `json:"countInBars"`
}

// Track is an instrument, audio or bus channel. The master bus uses Kind "master".
type Track struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Kind       string      `json:"kind"` // instrument, audio, bus, master
	Color      string      `json:"color"`
	Instrument *Instrument `json:"instrument,omitempty"`
	Gain       float64     `json:"gain"` // dB
	Pan        float64     `json:"pan"`
	Mute       bool        `json:"mute"`
	Solo       bool        `json:"solo"`
	Armed      bool        `json:"armed"`
	Output     string      `json:"output"` // "master" or a bus id
	Inserts    []*Effect   `json:"inserts"`
	Sends      []*Send     `json:"sends"`
	Clips      []*Clip     `json:"clips"`
	Automation []*Lane     `json:"automation"`

	NoteFX   []*Effect         `json:"noteFx,omitempty"`   // MIDI effects before the instrument
	Trim     float64           `json:"trim,omitempty"`     // input trim in dB, before inserts
	Polarity bool              `json:"polarity,omitempty"` // invert before inserts
	Width    *float64          `json:"width,omitempty"`    // stereo width 0-2, nil = 1
	Group    string            `json:"group,omitempty"`    // VCA group id
	Folder   string            `json:"folder,omitempty"`   // display folder name
	Hidden   bool              `json:"hidden,omitempty"`
	Locked   bool              `json:"locked,omitempty"`
	Input    string            `json:"input,omitempty"`   // capture channel: "", "1", "2", "1+2" ...
	Monitor  string            `json:"monitor,omitempty"` // "" (auto), on, off
	Outputs  map[string]string `json:"outputs,omitempty"` // instrument part (e.g. drum piece) -> bus id
	Frozen   string            `json:"frozen,omitempty"`  // asset that replaces instrument/clips + inserts
}

// Instrument is the sound source of an instrument track.
type Instrument struct {
	PresetTrim     float64 `json:"presetTrim,omitempty"`
	ReverseFromEnd bool    `json:"reverseFromEnd,omitempty"` // old samplers stopped before their first reverse sample

	Type   string             `json:"type"`
	Preset string             `json:"preset"`
	Params map[string]float64 `json:"params"`
	Zones  []*Zone            `json:"zones,omitempty"`

	Assets map[string]string    `json:"assets,omitempty"` // named audio/blob assets the instrument uses
	Data   map[string][]float64 `json:"data,omitempty"`   // drawn curves: MSEG, step LFO, wavetable frames
	Mods   []*Mod               `json:"mods,omitempty"`   // modulation matrix
}

// Zone maps a sample asset onto a key range for the sampler.
type Zone struct {
	ID        string  `json:"id"`
	Asset     string  `json:"asset"`
	Root      int     `json:"root"`
	Low       int     `json:"low"`
	High      int     `json:"high"`
	Start     float64 `json:"start"`     // seconds into asset
	End       float64 `json:"end"`       // seconds, 0 = end of file
	LoopStart float64 `json:"loopStart"` // seconds
	LoopEnd   float64 `json:"loopEnd"`   // seconds, 0 = no loop
	Gain      float64 `json:"gain"`      // dB

	VelLow    float64            `json:"velLow,omitempty"`  // 0-1
	VelHigh   float64            `json:"velHigh,omitempty"` // 0 = 1
	Seq       int                `json:"seq,omitempty"`     // round-robin position, 1-based
	SeqLen    int                `json:"seqLen,omitempty"`
	RandLow   float64            `json:"randLow,omitempty"`
	RandHigh  float64            `json:"randHigh,omitempty"`
	Choke     int                `json:"choke,omitempty"`     // group silenced by / belonging to this zone
	Tune      float64            `json:"tune,omitempty"`      // cents
	Pan       float64            `json:"pan,omitempty"`       // -1..1
	Crossfade float64            `json:"crossfade,omitempty"` // loop crossfade seconds
	OneShot   bool               `json:"oneShot,omitempty"`
	Trigger   string             `json:"trigger,omitempty"`  // "" attack, release
	KeyTrack  *float64           `json:"keyTrack,omitempty"` // cents per key, nil = 100
	Env       map[string]float64 `json:"env,omitempty"`      // per-zone ampeg: delay attack hold decay sustain release
	Name      string             `json:"name,omitempty"`     // pad name
}

// Effect is one insert.
type Effect struct {
	ID     string             `json:"id"`
	Type   string             `json:"type"`
	Bypass bool               `json:"bypass"`
	Mix    float64            `json:"mix"`
	Params map[string]float64 `json:"params"`

	Sidechain string               `json:"sidechain,omitempty"` // track whose post-fader signal keys this effect
	Assets    map[string]string    `json:"assets,omitempty"`    // e.g. {"ir": "a3"} or {"model": "a7"}
	Data      map[string][]float64 `json:"data,omitempty"`      // drawn curves, noise profiles, step patterns
}

// Send routes a copy of a track to a bus.
type Send struct {
	ID    string  `json:"id"`
	Bus   string  `json:"bus"`
	Level float64 `json:"level"` // dB
	Pre   bool    `json:"pre"`
}

// HitMove relocates one isolated region. All times are milliseconds from
// the original clip start except ShiftMs, which is a signed displacement.
type HitMove struct {
	FromMs  int `json:"fromMs"`
	ToMs    int `json:"toMs"`
	ShiftMs int `json:"shiftMs"`
}

func (m HitMove) Bounds() (int, int) {
	return m.FromMs + min(0, m.ShiftMs), m.ToMs + max(0, m.ShiftMs)
}

// Clip is a MIDI or audio region on a track.
type Clip struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"` // midi or audio
	Start      float64  `json:"start"`
	Length     float64  `json:"length"`
	Color      string   `json:"color,omitempty"`
	Muted      bool     `json:"muted"`
	LoopLength float64  `json:"loopLength"` // beats; 0 = content plays once
	HitMove    *HitMove `json:"hitMove,omitempty"`
	// MIDI
	Notes     []*Note        `json:"notes,omitempty"`
	Transpose int            `json:"transpose"`
	Swing     float64        `json:"swing"` // -1 = use project swing
	Source    *Transcription `json:"source,omitempty"`
	// Audio
	Asset        string        `json:"asset,omitempty"`
	Offset       float64       `json:"offset"` // seconds into the asset
	Gain         float64       `json:"gain"`   // dB
	FadeIn       float64       `json:"fadeIn"` // seconds
	FadeOut      float64       `json:"fadeOut"`
	Reverse      bool          `json:"reverse"`
	Pitch        float64       `json:"pitch"`                 // semitones (varispeed)
	PitchMode    string        `json:"pitchMode,omitempty"`   // omitted or note = fixed note, scale = project scale, markers = marked notes only
	PitchTarget  int           `json:"pitchTarget,omitempty"` // one MIDI target for sustained-note correction
	PitchAmount  float64       `json:"pitchAmount,omitempty"` // 0 = bypass, 1 = full cents correction
	PitchScale   string        `json:"pitchScale,omitempty"`  // empty inherits project scale
	PitchMarkers []PitchMarker `json:"pitchMarkers,omitempty"`
	TuneStart    float64       `json:"tuneStart,omitempty"` // seconds from clip start
	TuneEnd      float64       `json:"tuneEnd,omitempty"`   // seconds from clip start; 0 = clip end
	TakeGroup    string        `json:"takeGroup,omitempty"`
	LatencyMs    float64       `json:"latencyMs"` // recording latency already compensated in Offset

	// Audio, pitch and time independent. These are rendered ahead by internal/clipfx.
	Stretch      float64      `json:"stretch,omitempty"`     // output length / source length, 0 = 1
	Semitones    float64      `json:"semitones,omitempty"`   // pitch shift that keeps time
	Formant      float64      `json:"formant,omitempty"`     // formant shift in semitones
	StretchMode  string       `json:"stretchMode,omitempty"` // "" (auto), vocal, drums, music
	Warps        []*Warp      `json:"warps,omitempty"`
	PitchEdits   []*PitchEdit `json:"pitchEdits,omitempty"`  // graphical note edits
	GainPoints   []GainPoint  `json:"gainPoints,omitempty"`  // clip gain envelope
	Comp         []*CompPart  `json:"comp,omitempty"`        // parts of other takes that replace this one
	FadeInShape  string       `json:"fadeInShape,omitempty"` // "" linear, equal-power, exp, log, s-curve
	FadeOutShape string       `json:"fadeOutShape,omitempty"`
	InvertPhase  bool         `json:"invertPhase,omitempty"`
	ChannelMode  string       `json:"channelMode,omitempty"` // "" stereo, left, right, swap, mono
	RemoveDC     bool         `json:"removeDc,omitempty"`
	// MIDI
	Controls []*Control         `json:"controls,omitempty"` // CC, bend, pressure
	PolyRows map[string]float64 `json:"polyRows,omitempty"` // drum row pitch -> its own loop length in beats
	Locked   bool               `json:"locked,omitempty"`
}

// Note is a MIDI note. Start and Length are beats relative to the clip.
type Note struct {
	ID         string   `json:"id"`
	Pitch      int      `json:"pitch"`
	Start      float64  `json:"start"`
	Length     float64  `json:"length"`
	Velocity   float64  `json:"velocity"`
	Confidence *float64 `json:"confidence,omitempty"`
	Flag       string   `json:"flag,omitempty"`    // "low-confidence" from transcription
	Chance     *float64 `json:"chance,omitempty"`  // 0-1, nil = always
	Micro      float64  `json:"micro,omitempty"`   // timing offset in beats, not quantised away
	Ratchet    int      `json:"ratchet,omitempty"` // retriggers inside the note
	Slide      bool     `json:"slide,omitempty"`   // glide from the previous note
	Mute       bool     `json:"mute,omitempty"`
	Cents      float64  `json:"cents,omitempty"` // per-note detune
	Lyric      string   `json:"lyric,omitempty"`
}

// Transcription records how a clip was derived from audio.
type Transcription struct {
	Asset    string             `json:"asset"`
	Params   map[string]float64 `json:"params"`
	Method   string             `json:"method"`
	StartSec float64            `json:"startSec"`
}

// Asset is an immutable audio file inside the project folder.
type Asset struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	File       string  `json:"file"` // relative path, e.g. assets/ab12...wav
	SHA256     string  `json:"sha256"`
	SampleRate int     `json:"sampleRate"`
	Channels   int     `json:"channels"`
	Frames     int     `json:"frames"`
	Origin     string  `json:"origin"` // recorded, imported, rendered
	License    string  `json:"license,omitempty"`
	Duration   float64 `json:"duration"`
	Kind       string  `json:"kind,omitempty"` // "" audio, "blob" = non-audio data (amp models, wavetables, cover art)
}

// Marker is a named point in the song.
type Marker struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Beat float64 `json:"beat"`
}

// Section is a named span (intro, verse, chorus ...).
type Section struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Start  float64 `json:"start"`
	Length float64 `json:"length"`
	Color  string  `json:"color,omitempty"`
}

// Lane is an automation curve for one parameter of a track.
// Param is relative to the track: "gain", "pan", "inst/<p>", "fx/<id>/<p>",
// "fx/<id>/mix" or "send/<id>/level".
type Lane struct {
	ID     string      `json:"id"`
	Param  string      `json:"param"`
	Points []AutoPoint `json:"points"`
}

// AutoPoint is one automation breakpoint. Curve shapes the segment that follows it.
type AutoPoint struct {
	Beat  float64 `json:"beat"`
	Value float64 `json:"value"`
	Curve string  `json:"curve,omitempty"` // linear, step, smooth, exp, log
}

// UserPreset is a preset saved into the project.
type UserPreset struct {
	Name   string             `json:"name"`
	Kind   string             `json:"kind"`
	Params map[string]float64 `json:"params"`

	Instrument *Instrument `json:"instrument,omitempty"` // full instrument state
	Chain      []*Effect   `json:"chain,omitempty"`      // effect chain preset (kind "chain")
}

// New returns an empty project.
func New(name string) *Project {
	p := &Project{
		Format: Format, Version: Version, Name: name, SampleRate: 48000, Tempo: 120,
		TimeSigNum: 4, TimeSigDen: 4, Scale: "chromatic",
		Loop:      Loop{Enabled: false, Start: 0, End: 16},
		Metronome: Metronome{Enabled: false, Level: 0.6, CountInBars: 1},
		NextIDs:   map[string]int{}, Seed: 1,
		TempoPoints: []TempoPoint{}, Tracks: []*Track{}, Assets: []*Asset{}, Markers: []*Marker{},
		Sections: []*Section{}, UserPresets: []*UserPreset{},
	}
	p.Master = &Track{ID: "master", Name: "Master", Kind: "master", Output: "", Inserts: []*Effect{}, Sends: []*Send{}, Clips: []*Clip{}, Automation: []*Lane{}}
	return p
}

// NewID allocates a stable id with the given prefix (t, c, n, fx ...).
func (p *Project) NewID(prefix string) string {
	if p.NextIDs == nil {
		p.NextIDs = map[string]int{}
	}
	p.NextIDs[prefix]++
	return prefix + strconv.Itoa(p.NextIDs[prefix])
}

// Clone deep-copies the project.
func (p *Project) Clone() *Project { return DeepCopy(p) }

// Track finds a track (including "master").
func (p *Project) Track(id string) *Track {
	if id == "master" {
		return p.Master
	}
	for _, t := range p.Tracks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// TrackIndex returns the index of a track or -1.
func (p *Project) TrackIndex(id string) int {
	for i, t := range p.Tracks {
		if t.ID == id {
			return i
		}
	}
	return -1
}

// AllTracks returns user tracks followed by the master.
func (p *Project) AllTracks() []*Track {
	out := append([]*Track{}, p.Tracks...)
	return append(out, p.Master)
}

// FindClip returns a clip and its track.
func (p *Project) FindClip(id string) (*Clip, *Track) {
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.ID == id {
				return c, t
			}
		}
	}
	return nil, nil
}

// FindEffect finds an insert on any track.
func (p *Project) FindEffect(id string) (*Effect, *Track, int) {
	for _, t := range p.AllTracks() {
		for i, e := range t.Inserts {
			if e.ID == id {
				return e, t, i
			}
		}
	}
	return nil, nil, -1
}

// Asset finds an asset.
func (p *Project) Asset(id string) *Asset {
	for _, a := range p.Assets {
		if a.ID == id {
			return a
		}
	}
	return nil
}

// FindNote returns a note within a clip.
func (c *Clip) FindNote(id string) (*Note, int) {
	for i, n := range c.Notes {
		if n.ID == id {
			return n, i
		}
	}
	return nil, -1
}

// SortNotes orders notes by start then pitch (stable output).
func (c *Clip) SortNotes() {
	sort.SliceStable(c.Notes, func(i, j int) bool {
		if c.Notes[i].Start != c.Notes[j].Start {
			return c.Notes[i].Start < c.Notes[j].Start
		}
		return c.Notes[i].Pitch < c.Notes[j].Pitch
	})
}

// End returns the clip's end beat.
func (c *Clip) End() float64 { return c.Start + c.Length }

// SongEnd returns the last beat used by any clip, section or marker.
func (p *Project) SongEnd() float64 {
	end := 0.0
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.End() > end {
				end = c.End()
			}
		}
	}
	for _, s := range p.Sections {
		if s.Start+s.Length > end {
			end = s.Start + s.Length
		}
	}
	return end
}

// BeatsPerBar from the time signature (in quarter-note beats).
func (p *Project) BeatsPerBar() float64 {
	return float64(p.TimeSigNum) * 4 / float64(p.TimeSigDen)
}

// TempoAt returns the BPM in effect at beat b.
func (p *Project) TempoAt(b float64) float64 { return p.TempoMap().BPM(b) }

// Seconds converts a beat position to seconds using the tempo map.
func (p *Project) Seconds(b float64) float64 { return p.TempoMap().Seconds(b) }

// Beat converts seconds to a beat position using the tempo map.
func (p *Project) Beat(sec float64) float64 { return p.TempoMap().Beat(sec) }

// Scales lists supported key constraints (semitone sets).
var Scales = map[string][]int{
	"chromatic":         {0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11},
	"major":             {0, 2, 4, 5, 7, 9, 11},
	"minor":             {0, 2, 3, 5, 7, 8, 10},
	"dorian":            {0, 2, 3, 5, 7, 9, 10},
	"phrygian":          {0, 1, 3, 5, 7, 8, 10},
	"lydian":            {0, 2, 4, 6, 7, 9, 11},
	"mixolydian":        {0, 2, 4, 5, 7, 9, 10},
	"harmonic-minor":    {0, 2, 3, 5, 7, 8, 11},
	"pentatonic-major":  {0, 2, 4, 7, 9},
	"pentatonic-minor":  {0, 3, 5, 7, 10},
	"blues":             {0, 3, 5, 6, 7, 10},
	"whole-tone":        {0, 2, 4, 6, 8, 10},
	"phrygian-dominant": {0, 1, 4, 5, 7, 8, 10},
}

// NoteNames for display and parsing.
var NoteNames = []string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

// PitchName renders a MIDI note number (60 = C4).
func PitchName(n int) string {
	return NoteNames[((n%12)+12)%12] + strconv.Itoa(n/12-1)
}

// ParsePitch accepts a MIDI number or a name like C4, F#3, Bb2.
func ParsePitch(s string) (int, error) {
	s = strings.TrimSpace(s)
	if n, err := strconv.Atoi(s); err == nil {
		if n < 0 || n > 127 {
			return 0, fmt.Errorf("pitch %d out of range 0-127", n)
		}
		return n, nil
	}
	if len(s) < 2 {
		return 0, fmt.Errorf("bad pitch %q", s)
	}
	base := map[byte]int{'C': 0, 'D': 2, 'E': 4, 'F': 5, 'G': 7, 'A': 9, 'B': 11}
	b, ok := base[strings.ToUpper(s[:1])[0]]
	if !ok {
		return 0, fmt.Errorf("bad pitch %q", s)
	}
	rest := s[1:]
	if strings.HasPrefix(rest, "#") {
		b++
		rest = rest[1:]
	} else if strings.HasPrefix(rest, "b") {
		b--
		rest = rest[1:]
	}
	oct, err := strconv.Atoi(rest)
	if err != nil {
		return 0, fmt.Errorf("bad pitch %q", s)
	}
	n := (oct+1)*12 + b
	if n < 0 || n > 127 {
		return 0, fmt.Errorf("pitch %q out of range", s)
	}
	return n, nil
}

// SnapToScale moves a pitch to the nearest pitch in the key (ties go down).
func SnapToScale(pitch, root int, scale string) int {
	set, ok := Scales[scale]
	if !ok || len(set) == 12 {
		return pitch
	}
	in := func(n int) bool {
		pc := ((n-root)%12 + 12) % 12
		for _, s := range set {
			if s == pc {
				return true
			}
		}
		return false
	}
	for d := 0; d <= 6; d++ {
		if in(pitch - d) {
			return pitch - d
		}
		if in(pitch + d) {
			return pitch + d
		}
	}
	return pitch
}

// Round6 rounds to 1e-6 to keep JSON stable.
func Round6(x float64) float64 { return math.Round(x*1e6) / 1e6 }

// PitchMarker selects the detected note containing a time relative to clip start.
type PitchMarker struct {
	At     float64 `json:"at"`
	Target int     `json:"target"`
}
