package model

import (
	"math"

	"github.com/apv022/noisemachine/internal/catalog"
)

// MeterPoint changes the time signature from a beat (the start of a bar).
type MeterPoint struct {
	ID   string  `json:"id"`
	Beat float64 `json:"beat"`
	Num  int     `json:"num"`
	Den  int     `json:"den"`
}

// Chord is one entry of the chord track.
type Chord struct {
	ID     string  `json:"id"`
	Start  float64 `json:"start"`
	Length float64 `json:"length"`
	Root   int     `json:"root"`           // pitch class 0-11
	Type   string  `json:"type"`           // see ChordTypes
	Bass   *int    `json:"bass,omitempty"` // slash bass pitch class
}

// ChordTypes maps chord names to semitone sets above the root.
var ChordTypes = map[string][]int{
	"maj": {0, 4, 7}, "min": {0, 3, 7}, "dim": {0, 3, 6}, "aug": {0, 4, 8},
	"sus2": {0, 2, 7}, "sus4": {0, 5, 7}, "5": {0, 7},
	"6": {0, 4, 7, 9}, "min6": {0, 3, 7, 9}, "7": {0, 4, 7, 10}, "maj7": {0, 4, 7, 11},
	"min7": {0, 3, 7, 10}, "minmaj7": {0, 3, 7, 11}, "dim7": {0, 3, 6, 9}, "m7b5": {0, 3, 6, 10},
	"aug7": {0, 4, 8, 10}, "7sus4": {0, 5, 7, 10}, "add9": {0, 4, 7, 14}, "minadd9": {0, 3, 7, 14},
	"9": {0, 4, 7, 10, 14}, "maj9": {0, 4, 7, 11, 14}, "min9": {0, 3, 7, 10, 14},
	"11": {0, 4, 7, 10, 14, 17}, "min11": {0, 3, 7, 10, 14, 17}, "13": {0, 4, 7, 10, 14, 21},
}

// ChordAt returns the chord sounding at a beat, or nil.
func (p *Project) ChordAt(b float64) *Chord {
	for _, c := range p.Chords {
		if b >= c.Start-1e-9 && b < c.Start+c.Length-1e-9 {
			return c
		}
	}
	return nil
}

// Group is a VCA fader over a set of tracks; members can also be edited together.
type Group struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Color string  `json:"color,omitempty"`
	Gain  float64 `json:"gain"` // dB, added to every member
	Mute  bool    `json:"mute,omitempty"`
	Solo  bool    `json:"solo,omitempty"`
	Edit  bool    `json:"edit,omitempty"` // clip edits on one member apply to the others
}

// Scene is a stored mixer state (levels, pans, mutes, inserts, sends).
type Scene struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Tracks map[string]*Track `json:"tracks"` // clips, instrument and automation left out
}

// LyricLine is one timed line, or word when Words is set.
type LyricLine struct {
	ID   string  `json:"id"`
	Beat float64 `json:"beat"`
	Text string  `json:"text"`
}

// Tags is the release metadata written into exported files.
type Tags struct {
	Title       string            `json:"title,omitempty"`
	Artist      string            `json:"artist,omitempty"`
	Album       string            `json:"album,omitempty"`
	AlbumArtist string            `json:"albumArtist,omitempty"`
	Track       int               `json:"track,omitempty"`
	TrackTotal  int               `json:"trackTotal,omitempty"`
	Disc        int               `json:"disc,omitempty"`
	DiscTotal   int               `json:"discTotal,omitempty"`
	Date        string            `json:"date,omitempty"` // YYYY or YYYY-MM-DD
	Genre       string            `json:"genre,omitempty"`
	Composer    string            `json:"composer,omitempty"`
	Lyricist    string            `json:"lyricist,omitempty"`
	Producer    string            `json:"producer,omitempty"`
	Publisher   string            `json:"publisher,omitempty"`
	Copyright   string            `json:"copyright,omitempty"`
	ISRC        string            `json:"isrc,omitempty"`
	Barcode     string            `json:"barcode,omitempty"`
	Language    string            `json:"language,omitempty"`
	Mood        string            `json:"mood,omitempty"`
	Comment     string            `json:"comment,omitempty"`
	Website     string            `json:"website,omitempty"`
	Explicit    bool              `json:"explicit,omitempty"`
	Compilation bool              `json:"compilation,omitempty"`
	Cover       string            `json:"cover,omitempty"` // blob asset (JPEG or PNG)
	Extra       map[string]string `json:"extra,omitempty"`
}

// Tuning retunes every pitched instrument.
type Tuning struct {
	Name    string    `json:"name"`
	RefNote int       `json:"refNote"` // MIDI note that sounds at RefHz
	RefHz   float64   `json:"refHz"`
	Cents   []float64 `json:"cents"` // scale degrees above RefNote, last entry = period
}

// Hz returns the frequency of a (fractional) MIDI note under the tuning.
func (t *Tuning) Hz(note float64) float64 {
	if t == nil {
		return 440 * math.Pow(2, (note-69)/12)
	}
	n := len(t.Cents)
	base := int(math.Floor(note))
	frac := note - float64(base)
	at := func(k int) float64 {
		if n == 0 {
			return float64(k-t.RefNote) * 100
		}
		d := k - t.RefNote
		oct := int(math.Floor(float64(d) / float64(n)))
		deg := d - oct*n
		c := float64(oct) * t.Cents[n-1]
		if deg > 0 {
			c += t.Cents[deg-1]
		}
		return c
	}
	c := at(base)
	if frac > 0 {
		c += frac * (at(base+1) - c)
	}
	return t.RefHz * math.Pow(2, c/1200)
}

// Mod is one modulation-matrix route inside an instrument.
type Mod struct {
	ID     string  `json:"id"`
	Source string  `json:"source"`        // lfo1, lfo2, env1.., velocity, keytrack, modwheel, bend, pressure, random, mseg1, step1, macro1..
	Target string  `json:"target"`        // instrument parameter name
	Amount float64 `json:"amount"`        // -1..1 of the parameter's range (log parameters: of its octave span)
	Via    string  `json:"via,omitempty"` // second source that scales the amount
}

// Warp pins a source time to a clip time. Between pins audio is stretched.
type Warp struct {
	ID  string  `json:"id"`
	Src float64 `json:"src"` // seconds into the asset
	At  float64 `json:"at"`  // beats from the clip start
}

// PitchEdit is one detected note of a vocal or solo line and what to do with it.
type PitchEdit struct {
	ID      string  `json:"id"`
	Start   float64 `json:"start"` // seconds into the asset
	End     float64 `json:"end"`
	Pitch   float64 `json:"pitch"`             // detected centre, MIDI note with cents
	Target  float64 `json:"target"`            // wanted centre
	Drift   float64 `json:"drift"`             // 0 = keep slow drift, 1 = remove
	Vibrato float64 `json:"vibrato"`           // 1 = keep, 0 = flatten, 2 = double
	Glide   float64 `json:"glide,omitempty"`   // seconds to reach the target from the previous note
	Gain    float64 `json:"gain,omitempty"`    // dB
	Formant float64 `json:"formant,omitempty"` // semitones
	Shift   float64 `json:"shift,omitempty"`   // seconds moved in time
	Mute    bool    `json:"mute,omitempty"`
}

// GainPoint is one breakpoint of a clip's gain envelope.
type GainPoint struct {
	At float64 `json:"at"` // seconds from the clip start
	DB float64 `json:"db"`
}

// CompPart plays part of another take in place of the clip that owns it.
type CompPart struct {
	Clip string  `json:"clip"` // source take (same take group)
	From float64 `json:"from"` // beats, song position
	To   float64 `json:"to"`
}

// Control is one continuous-controller event in a MIDI clip.
type Control struct {
	Type  string  `json:"type"`          // cc, bend, pressure, polypressure
	Num   int     `json:"num,omitempty"` // controller number, or key for polypressure
	Beat  float64 `json:"beat"`
	Value float64 `json:"value"` // cc and pressure 0-1, bend in semitones
}

// Launcher is the clip-launch grid: cells reference existing clips.
type Launcher struct {
	Rows []*LaunchRow `json:"rows"`
}

// LaunchRow is one scene of the launcher.
type LaunchRow struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Cells  map[string]string `json:"cells"`            // track id -> clip id
	Bars   float64           `json:"bars"`             // length before the follow action, 0 = until stopped
	Follow string            `json:"follow,omitempty"` // "", next, previous, first, random, again, stop
}

// Limits for the fields above.
const (
	MaxControls = 100000
	MaxData     = 1 << 20
)

func validBlobs(where string, refs map[string]string, assets map[string]bool, bad func(string, ...any)) {
	for k, id := range refs {
		if len(k) > 64 || !assets[id] {
			bad("%s: asset slot %q references missing asset %q", where, k, id)
		}
	}
}

func validData(where string, d map[string][]float64, bad func(string, ...any)) {
	n := 0
	for k, xs := range d {
		n += len(xs)
		if len(k) > 64 || !finite(xs...) {
			bad("%s: data %q invalid", where, k)
		}
	}
	if n > MaxData {
		bad("%s: too much curve data", where)
	}
}

func inRange(x, lo, hi float64) bool { return finite(x) && x >= lo && x <= hi }

func (p *Project) validateStudio(assets map[string]bool, bad func(string, ...any), seen func(string, string)) {
	for _, m := range p.Meters {
		seen(m.ID, "meter point")
		ok := m.Den == 1 || m.Den == 2 || m.Den == 4 || m.Den == 8 || m.Den == 16
		if !inRange(m.Beat, 0, MaxSongBeats) || m.Num < 1 || m.Num > 32 || !ok {
			bad("meter point %s out of range", m.ID)
		}
	}
	for _, c := range p.Chords {
		seen(c.ID, "chord")
		if _, ok := ChordTypes[c.Type]; !ok || c.Root < 0 || c.Root > 11 || !inRange(c.Start, 0, MaxSongBeats) || !finite(c.Length) || c.Length <= 0 || (c.Bass != nil && (*c.Bass < 0 || *c.Bass > 11)) {
			bad("chord %s invalid", c.ID)
		}
	}
	groups := map[string]bool{}
	for _, g := range p.Groups {
		seen(g.ID, "group")
		groups[g.ID] = true
		if !inRange(g.Gain, -70, 12) || !colorRe.MatchString(g.Color) || len(g.Name) > MaxNameLen {
			bad("group %s out of range", g.ID)
		}
	}
	for _, s := range p.Scenes {
		seen(s.ID, "scene")
	}
	for _, l := range p.LyricLines {
		seen(l.ID, "lyric line")
		if !inRange(l.Beat, 0, MaxSongBeats) || len(l.Text) > 1000 {
			bad("lyric line %s out of range", l.ID)
		}
	}
	if p.Punch != nil && (!finite(p.Punch.Start, p.Punch.End) || p.Punch.Start < 0 || p.Punch.End <= p.Punch.Start) {
		bad("punch range must satisfy 0 <= in < out")
	}
	if p.Reference != "" && !assets[p.Reference] {
		bad("reference track asset %q is missing", p.Reference)
	}
	if t := p.Tuning; t != nil && (t.RefNote < 0 || t.RefNote > 127 || !inRange(t.RefHz, 10, 20000) || len(t.Cents) > 256 || !finite(t.Cents...)) {
		bad("tuning is invalid")
	}
	if t := p.Tags; t != nil {
		if t.Cover != "" && !assets[t.Cover] {
			bad("cover art asset %q is missing", t.Cover)
		}
		for _, s := range []string{t.Title, t.Artist, t.Album, t.AlbumArtist, t.Genre, t.Composer, t.Lyricist, t.Producer, t.Publisher, t.Copyright, t.ISRC, t.Barcode, t.Date, t.Language, t.Mood, t.Website} {
			if len(s) > 500 {
				bad("a tag is longer than 500 bytes")
			}
		}
	}
	clips := map[string]bool{}
	tracks := map[string]bool{}
	for _, t := range p.Tracks {
		tracks[t.ID] = true
		for _, c := range t.Clips {
			clips[c.ID] = true
		}
	}
	if p.Launcher != nil {
		for _, r := range p.Launcher.Rows {
			seen(r.ID, "launcher row")
			for t, c := range r.Cells {
				if !tracks[t] || !clips[c] {
					bad("launcher row %s references a missing track or clip", r.ID)
				}
			}
		}
	}
	for _, t := range p.AllTracks() {
		if !inRange(t.Trim, -40, 40) || (t.Width != nil && !inRange(*t.Width, 0, 2)) {
			bad("track %s trim must be ±40 dB and width 0-2", t.ID)
		}
		if t.Group != "" && !groups[t.Group] {
			bad("track %s is in missing group %q", t.ID, t.Group)
		}
		if t.Frozen != "" && !assets[t.Frozen] {
			bad("track %s frozen audio is missing", t.ID)
		}
		switch t.Monitor {
		case "", "on", "off":
		default:
			bad("track %s monitor must be on, off or empty", t.ID)
		}
		for part, bus := range t.Outputs {
			if b := p.Track(bus); b == nil || b.Kind != "bus" {
				bad("track %s part %s goes to missing bus %q", t.ID, part, bus)
			}
		}
		if len(t.NoteFX) > 0 && t.Kind != "instrument" {
			bad("track %s: note effects need an instrument track", t.ID)
		}
		for _, e := range t.NoteFX {
			seen(e.ID, "note effect")
			k, ok := catalog.NoteEffect(e.Type)
			if !ok {
				bad("note effect %s has unknown type %q", e.ID, e.Type)
				continue
			}
			for name, v := range e.Params {
				if prm, ok := k.Param(name); !ok {
					bad("note effect %s has unknown parameter %q", e.ID, name)
				} else if err := prm.Check(v); err != nil {
					bad("note effect %s: %v", e.ID, err)
				}
			}
			validData("note effect "+e.ID, e.Data, bad)
		}
		for _, e := range t.Inserts {
			if e.Sidechain != "" && (!tracks[e.Sidechain] || e.Sidechain == t.ID) {
				bad("effect %s sidechain source %q is not another track", e.ID, e.Sidechain)
			}
			validBlobs("effect "+e.ID, e.Assets, assets, bad)
			validData("effect "+e.ID, e.Data, bad)
		}
		if in := t.Instrument; in != nil {
			validBlobs("instrument on "+t.ID, in.Assets, assets, bad)
			validData("instrument on "+t.ID, in.Data, bad)
			k, _ := catalog.Instrument(in.Type)
			for _, m := range in.Mods {
				seen(m.ID, "modulation")
				if k == nil {
					continue
				}
				if _, ok := k.Param(m.Target); !ok || !inRange(m.Amount, -1, 1) || !catalog.IsModSource(m.Source) || (m.Via != "" && !catalog.IsModSource(m.Via)) {
					bad("modulation %s on %s is invalid", m.ID, t.ID)
				}
			}
			for _, z := range in.Zones {
				if z.VelHigh > 0 && z.VelHigh < z.VelLow || z.RandHigh > 0 && z.RandHigh <= z.RandLow || !inRange(z.RandLow, 0, 1) || !inRange(z.RandHigh, 0, 1) || !inRange(z.VelLow, 0, 1) || !inRange(z.VelHigh, 0, 1) || !inRange(z.Pan, -1, 1) || !inRange(z.Tune, -9600, 9600) || !inRange(z.Crossfade, 0, 30) || z.Seq < 0 || z.SeqLen < 0 || z.Seq > max(1, z.SeqLen) {
					bad("zone %s layer settings invalid", z.ID)
				}
			}
		}
		for _, c := range t.Clips {
			validateStudioClip(c, clips, bad, seen)
			if len(c.Warps) > 0 {
				ratio := c.Stretch
				if ratio == 0 {
					ratio = 1
				}
				end := c.Offset + (p.Seconds(c.End())-p.Seconds(c.Start))/ratio
				if a := p.Asset(c.Asset); a != nil {
					end = min(end, a.Duration)
				}
				if len(c.Warps) > 1024 || c.Warps[len(c.Warps)-1].Src >= end {
					bad("clip %s: warp markers must lie inside the source", c.ID)
				}
			}
			if len(c.Comp) > 0 {
				if c.Kind != "audio" || c.TakeGroup == "" || c.Reverse || c.Pitch != 0 || c.LoopLength > 0 || len(c.Comp) > 1024 {
					bad("clip %s: comp needs a forward, unlooped audio take", c.ID)
				}
				last := c.Start
				for _, part := range c.Comp {
					src, track := p.FindClip(part.Clip)
					if src == nil || src == c || track != t || src.Kind != "audio" || src.TakeGroup != c.TakeGroup || src.Reverse || src.Pitch != 0 || src.LoopLength > 0 || part.From < max(last, src.Start) || part.To > min(c.End(), src.End()) {
						bad("clip %s: comp sections must be ordered and covered by both takes", c.ID)
					}
					last = part.To
				}
			}
		}
	}
}

func validateStudioClip(c *Clip, clips map[string]bool, bad func(string, ...any), seen func(string, string)) {
	if c.Stretch != 0 && !inRange(c.Stretch, 0.1, 10) || !inRange(c.Semitones, -36, 36) || !inRange(c.Formant, -24, 24) {
		bad("clip %s: stretch must be 0.1-10, pitch ±36 and formant ±24 semitones", c.ID)
	}
	if (len(c.PitchEdits) > 0 || len(c.Warps) > 0 || c.Stretch != 0 && c.Stretch != 1 || c.Semitones != 0 || c.Formant != 0) && (c.Kind != "audio" || c.Reverse || c.Pitch != 0 || c.HitMove != nil) {
		bad("clip %s: use a forward audio clip without varispeed or hit moves for independent pitch and stretch", c.ID)
	}
	switch c.StretchMode {
	case "", "vocal", "drums", "music":
	default:
		bad("clip %s: unknown stretch mode %q", c.ID, c.StretchMode)
	}
	switch c.ChannelMode {
	case "", "left", "right", "swap", "mono":
	default:
		bad("clip %s: unknown channel mode %q", c.ID, c.ChannelMode)
	}
	for _, s := range []string{c.FadeInShape, c.FadeOutShape} {
		switch s {
		case "", "linear", "equal-power", "exp", "log", "s-curve":
		default:
			bad("clip %s: unknown fade shape %q", c.ID, s)
		}
	}
	for i, w := range c.Warps {
		seen(w.ID, "warp marker")
		if w.Src <= c.Offset || w.At <= 0 || w.At >= c.Length || !inRange(w.Src, 0, 36000) || !inRange(w.At, 0, MaxSongBeats) || i > 0 && (w.Src <= c.Warps[i-1].Src || w.At <= c.Warps[i-1].At) {
			bad("clip %s: warp markers must increase in source and clip time", c.ID)
			break
		}
	}
	if len(c.PitchEdits) > 4096 {
		bad("clip %s: too many vocal edits", c.ID)
	}
	for i, e := range c.PitchEdits {
		if i > 0 && e.Start < c.PitchEdits[i-1].End {
			bad("clip %s: overlapping vocal notes", c.ID)
		}
		seen(e.ID, "pitch edit")
		if !finite(e.Start, e.End) || e.Start < 0 || e.End <= e.Start || !inRange(e.Pitch, 0, 127) || !inRange(e.Target, 0, 127) || !inRange(e.Drift, 0, 1) || !inRange(e.Vibrato, 0, 4) || !inRange(e.Glide, 0, 5) || !inRange(e.Gain, -70, 24) || !inRange(e.Formant, -24, 24) || !inRange(e.Shift, -60, 60) {
			bad("clip %s: pitch edit %s out of range", c.ID, e.ID)
		}
	}
	for i, g := range c.GainPoints {
		if !inRange(g.At, 0, 36000) || !inRange(g.DB, -70, 24) || i > 0 && g.At < c.GainPoints[i-1].At {
			bad("clip %s: gain envelope must be sorted and within -70..24 dB", c.ID)
			break
		}
	}
	for _, cp := range c.Comp {
		if !clips[cp.Clip] || !finite(cp.From, cp.To) || cp.To <= cp.From {
			bad("clip %s: comp part is invalid", c.ID)
		}
	}
	if len(c.Controls) > MaxControls {
		bad("clip %s: too many controller events", c.ID)
	}
	for _, e := range c.Controls {
		ok := inRange(e.Beat, 0, MaxSongBeats) && e.Num >= 0 && e.Num < 128
		switch e.Type {
		case "cc", "pressure", "polypressure":
			ok = ok && inRange(e.Value, 0, 1)
		case "bend":
			ok = ok && inRange(e.Value, -48, 48)
		default:
			ok = false
		}
		if !ok {
			bad("clip %s: controller event out of range", c.ID)
			break
		}
	}
	for _, n := range c.Notes {
		if n.Chance != nil && !inRange(*n.Chance, 0, 1) || !inRange(n.Micro, -4, 4) || n.Ratchet < 0 || n.Ratchet > 32 || !inRange(n.Cents, -1200, 1200) || len(n.Lyric) > 200 {
			bad("note %s expression out of range", n.ID)
		}
	}
}
