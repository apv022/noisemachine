package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"strings"

	"github.com/apv022/noisemachine/internal/catalog"
)

// Limits on project size keep imported data bounded.
const (
	MaxTracks        = 128
	MaxClipsPerTrack = 4096
	MaxNotesPerClip  = 20000
	MaxAssets        = 4096
	MaxSongBeats     = 4 * 60 * 400 // 400 minutes at 240 BPM
	MaxInserts       = 16
	MaxSends         = 16
	MaxAutoPoints    = 20000
	MaxNameLen       = 200
)

// validID accepts one to four lowercase letters and one to nine digits.
func validID(s string) bool {
	i := 0
	for i < len(s) && s[i] >= 'a' && s[i] <= 'z' {
		i++
	}
	d := len(s) - i
	if i < 1 || i > 4 || d < 1 || d > 9 {
		return false
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

var assetFileRe = regexp.MustCompile(`^assets/[a-f0-9]{16,64}\.(wav|aiff|flac|mp3|ogg|opus|bin)$`)
var colorRe = regexp.MustCompile(`^(#[0-9a-fA-F]{6})?$`)

// Decode parses and validates a project document.
func Decode(r io.Reader) (*Project, error) {
	dec := json.NewDecoder(io.LimitReader(r, 64<<20))
	var p Project
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("project.json is not valid JSON: %w", err)
	}
	if p.Format != Format {
		return nil, fmt.Errorf("not a Noise Machine project (format %q)", p.Format)
	}
	if p.Version > Version {
		return nil, fmt.Errorf("project was saved by a newer Noise Machine (schema v%d, this build reads v%d)", p.Version, Version)
	}
	if p.Version < 1 {
		return nil, fmt.Errorf("unknown project version %d", p.Version)
	}
	p.Normalize()
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

// Normalize fills nil collections so serialisation is stable.
func (p *Project) Normalize() {
	if p.NextIDs == nil {
		p.NextIDs = map[string]int{}
	}
	if p.TempoPoints == nil {
		p.TempoPoints = []TempoPoint{}
	}
	if p.Tracks == nil {
		p.Tracks = []*Track{}
	}
	if p.Assets == nil {
		p.Assets = []*Asset{}
	}
	if p.Markers == nil {
		p.Markers = []*Marker{}
	}
	if p.Sections == nil {
		p.Sections = []*Section{}
	}
	if p.UserPresets == nil {
		p.UserPresets = []*UserPreset{}
	}
	if p.Master == nil {
		p.Master = New("").Master
	}
	for _, t := range p.AllTracks() {
		if t.Inserts == nil {
			t.Inserts = []*Effect{}
		}
		if t.Sends == nil {
			t.Sends = []*Send{}
		}
		if t.Clips == nil {
			t.Clips = []*Clip{}
		}
		if t.Automation == nil {
			t.Automation = []*Lane{}
		}
		for _, e := range t.Inserts {
			if e.Params == nil {
				e.Params = map[string]float64{}
			}
		}
		if t.Instrument != nil && t.Instrument.Params == nil {
			t.Instrument.Params = map[string]float64{}
		}
		for _, c := range t.Clips {
			if c.Kind == "midi" && c.Notes == nil {
				c.Notes = []*Note{}
			}
		}
	}
}

func finite(xs ...float64) bool {
	for _, x := range xs {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
	}
	return true
}

// Validate checks every invariant of the project. Commands call it after each
// change so an invalid state is never committed.
func (p *Project) Validate() error {
	var errs []string
	bad := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }
	if len(p.Lyrics) > 4096 {
		bad("lyrics exceed 4096 bytes")
	}
	if len(p.Name) > MaxNameLen {
		bad("name too long")
	}
	switch p.SampleRate {
	case 22050, 32000, 44100, 48000, 88200, 96000:
	default:
		bad("sampleRate %d unsupported (use 44100, 48000 or 96000)", p.SampleRate)
	}
	if !finite(p.Tempo) || p.Tempo < 20 || p.Tempo > 400 {
		bad("tempo must be 20-400 BPM")
	}
	if p.TimeSigNum < 1 || p.TimeSigNum > 32 {
		bad("time signature numerator must be 1-32")
	}
	switch p.TimeSigDen {
	case 1, 2, 4, 8, 16:
	default:
		bad("time signature denominator must be 1, 2, 4, 8 or 16")
	}
	if !finite(p.Swing) || p.Swing < 0 || p.Swing > 0.75 {
		bad("swing must be 0-0.75")
	}
	if p.KeyRoot < 0 || p.KeyRoot > 11 {
		bad("keyRoot must be 0-11")
	}
	if _, ok := Scales[p.Scale]; !ok {
		bad("unknown scale %q", p.Scale)
	}
	if !finite(p.Loop.Start, p.Loop.End) || p.Loop.Start < 0 || p.Loop.End <= p.Loop.Start || p.Loop.End > MaxSongBeats {
		bad("loop must satisfy 0 <= start < end")
	}
	if !finite(p.Metronome.Level) || p.Metronome.Level < 0 || p.Metronome.Level > 1 || p.Metronome.CountInBars < 0 || p.Metronome.CountInBars > 8 {
		bad("metronome level 0-1 and count-in 0-8 bars")
	}
	if !finite(p.RecordOffsetMs) || math.Abs(p.RecordOffsetMs) > 2000 {
		bad("recordOffsetMs must be within ±2000")
	}
	count := 64
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			count += 1 + len(c.Notes)
		}
	}
	ids := make(map[string]string, count)
	seen := func(id, what string) {
		if !validID(id) && id != "master" {
			bad("%s has invalid id %q", what, id)
		}
		if prev, ok := ids[id]; ok {
			bad("duplicate id %q (%s and %s)", id, prev, what)
		}
		ids[id] = what
	}
	for _, tp := range p.TempoPoints {
		seen(tp.ID, "tempo point")
		if !finite(tp.Beat, tp.BPM) || tp.Beat < 0 || tp.BPM < 20 || tp.BPM > 400 {
			bad("tempo point %s out of range", tp.ID)
		}
	}
	if len(p.Assets) > MaxAssets {
		bad("too many assets")
	}
	assets := map[string]bool{}
	for _, a := range p.Assets {
		seen(a.ID, "asset")
		assets[a.ID] = true
		if !assetFileRe.MatchString(a.File) || path.Clean(a.File) != a.File {
			bad("asset %s has unsafe file path %q", a.ID, a.File)
		}
		if a.Kind == "blob" {
			continue
		}
		if a.SampleRate < 4000 || a.SampleRate > 384000 || a.Channels < 1 || a.Channels > 8 || a.Frames < 0 {
			bad("asset %s has bad audio metadata", a.ID)
		}
	}
	if len(p.Tracks) > MaxTracks {
		bad("too many tracks (max %d)", MaxTracks)
	}
	buses := map[string]bool{"master": true}
	for _, t := range p.Tracks {
		if t.Kind == "bus" {
			buses[t.ID] = true
		}
	}
	if p.Master == nil || p.Master.ID != "master" || p.Master.Kind != "master" {
		bad("missing master bus")
	}
	for _, t := range p.AllTracks() {
		if t.ID != "master" {
			seen(t.ID, "track")
		}
		if len(t.Name) > MaxNameLen {
			bad("track %s name too long", t.ID)
		}
		if !colorRe.MatchString(t.Color) {
			bad("track %s color must be #rrggbb", t.ID)
		}
		switch t.Kind {
		case "instrument":
			if t.Instrument == nil {
				bad("instrument track %s has no instrument", t.ID)
			} else {
				validateInstrument(t, assets, bad, seen)
			}
		case "audio", "bus", "master":
			if t.Instrument != nil {
				bad("%s track %s cannot have an instrument", t.Kind, t.ID)
			}
		default:
			bad("track %s has unknown kind %q", t.ID, t.Kind)
		}
		if !finite(t.Gain, t.Pan) || t.Gain < -70 || t.Gain > 12 || t.Pan < -1 || t.Pan > 1 {
			bad("track %s gain must be -70..12 dB and pan -1..1", t.ID)
		}
		if t.Kind == "master" {
			if t.Output != "" {
				bad("master cannot route anywhere")
			}
		} else if !buses[t.Output] || t.Output == t.ID {
			bad("track %s outputs to unknown bus %q", t.ID, t.Output)
		}
		if len(t.Inserts) > MaxInserts {
			bad("track %s has too many inserts", t.ID)
		}
		for _, e := range t.Inserts {
			seen(e.ID, "effect")
			k, ok := catalog.Effect(e.Type)
			if !ok {
				bad("effect %s has unknown type %q", e.ID, e.Type)
				continue
			}
			if !finite(e.Mix) || e.Mix < 0 || e.Mix > 1 {
				bad("effect %s mix must be 0-1", e.ID)
			}
			for name, v := range e.Params {
				prm, ok := k.Param(name)
				if !ok {
					bad("effect %s (%s) has unknown parameter %q", e.ID, e.Type, name)
					continue
				}
				if err := prm.Check(v); err != nil {
					bad("effect %s: %v", e.ID, err)
				}
			}
		}
		if len(t.Sends) > MaxSends {
			bad("track %s has too many sends", t.ID)
		}
		for _, s := range t.Sends {
			seen(s.ID, "send")
			if !buses[s.Bus] || s.Bus == "master" || s.Bus == t.ID {
				bad("send %s targets %q, which is not a bus", s.ID, s.Bus)
			}
			if !finite(s.Level) || s.Level < -70 || s.Level > 6 {
				bad("send %s level must be -70..6 dB", s.ID)
			}
		}
		if len(t.Clips) > MaxClipsPerTrack {
			bad("track %s has too many clips", t.ID)
		}
		if (t.Kind == "bus" || t.Kind == "master") && len(t.Clips) > 0 {
			bad("%s %s cannot hold clips", t.Kind, t.ID)
		}
		for _, c := range t.Clips {
			validateClip(t, c, assets, bad, seen)
			if m := c.HitMove; m != nil {
				if c.Kind != "audio" || c.Pitch != 0 || c.Reverse || c.LoopLength != 0 || c.PitchAmount != 0 || c.TakeGroup != "" {
					bad("clip %s: move hits only on forward, unlooped, untuned single audio clips", c.ID)
				}
				if m.FromMs < 0 || m.ToMs > 36000000 || m.ToMs <= m.FromMs || m.ToMs-m.FromMs < 5 || m.ShiftMs == 0 || m.ShiftMs < -2000 || m.ShiftMs > 2000 {
					bad("clip %s: select at least 5 ms and shift up to 2000 ms", c.ID)
				} else if a := p.Asset(c.Asset); a != nil {
					lo, hi := m.Bounds()
					duration := p.Seconds(c.End()) - p.Seconds(c.Start)
					if float64(lo)/1000 < c.FadeIn || float64(hi)/1000 > min(duration-c.FadeOut, float64(a.Frames)/float64(a.SampleRate)-c.Offset)+1e-9 {
						bad("clip %s: keep the hit and shift within the recording, clip and fades", c.ID)
					}
				}
			}
		}
		for _, l := range t.Automation {
			seen(l.ID, "automation lane")
			prm, err := p.AutomationParam(t, l.Param)
			if err != nil {
				bad("automation %s: %v", l.ID, err)
				continue
			}
			if len(l.Points) > MaxAutoPoints {
				bad("automation %s has too many points", l.ID)
			}
			for i, pt := range l.Points {
				if !finite(pt.Beat, pt.Value) || pt.Beat < 0 || pt.Beat > MaxSongBeats {
					bad("automation %s point %d out of range", l.ID, i)
				}
				if err := prm.Check(pt.Value); err != nil {
					bad("automation %s point %d: %v", l.ID, i, err)
				}
				switch pt.Curve {
				case "", "linear", "step", "smooth", "exp", "log":
				default:
					bad("automation %s point %d curve must be linear, step, smooth, exp or log", l.ID, i)
				}
				if i > 0 && pt.Beat < l.Points[i-1].Beat {
					bad("automation %s points must be sorted by beat", l.ID)
				}
			}
		}
	}
	p.validateStudio(assets, bad, seen)
	if err := p.checkRoutingCycles(); err != nil {
		bad("%v", err)
	}
	for _, m := range p.Markers {
		seen(m.ID, "marker")
		if !finite(m.Beat) || m.Beat < 0 || m.Beat > MaxSongBeats || len(m.Name) > MaxNameLen {
			bad("marker %s out of range", m.ID)
		}
	}
	for _, s := range p.Sections {
		seen(s.ID, "section")
		if !finite(s.Start, s.Length) || s.Start < 0 || s.Length <= 0 || s.Start+s.Length > MaxSongBeats || len(s.Name) > MaxNameLen {
			bad("section %s out of range", s.ID)
		}
		if !colorRe.MatchString(s.Color) {
			bad("section %s color must be #rrggbb", s.ID)
		}
	}
	for _, up := range p.UserPresets {
		if up.Name == "" || len(up.Name) > MaxNameLen {
			bad("user preset needs a name")
		}
	}
	if len(errs) > 0 {
		if len(errs) > 12 {
			errs = append(errs[:12], fmt.Sprintf("... and %d more", len(errs)-12))
		}
		return errors.New("invalid project: " + strings.Join(errs, "; "))
	}
	return nil
}

func validateInstrument(t *Track, assets map[string]bool, bad func(string, ...any), seen func(string, string)) {
	in := t.Instrument
	if !inRange(in.PresetTrim, -48, 24) {
		bad("invalid preset gain on %s", t.ID)
	}
	k, ok := catalog.Instrument(in.Type)
	if !ok {
		bad("track %s has unknown instrument type %q", t.ID, in.Type)
		return
	}
	for name, v := range in.Params {
		prm, ok := k.Param(name)
		if !ok {
			bad("instrument on %s (%s) has unknown parameter %q", t.ID, in.Type, name)
			continue
		}
		if err := prm.Check(v); err != nil {
			bad("instrument on %s: %v", t.ID, err)
		}
	}
	if !k.Zones && len(in.Zones) > 0 {
		bad("instrument %s has no zones", in.Type)
	}
	for _, z := range in.Zones {
		seen(z.ID, "zone")
		if !assets[z.Asset] {
			bad("zone %s references missing asset %q", z.ID, z.Asset)
		}
		if z.Root < 0 || z.Root > 127 || z.Low < 0 || z.High > 127 || z.Low > z.High {
			bad("zone %s key range invalid", z.ID)
		}
		if !finite(z.Start, z.End, z.LoopStart, z.LoopEnd, z.Gain) || z.Start < 0 || z.End < 0 || (z.End > 0 && z.End <= z.Start) || z.LoopStart < 0 || (z.LoopEnd > 0 && z.LoopEnd <= z.LoopStart) || z.Gain < -60 || z.Gain > 24 {
			bad("zone %s bounds invalid", z.ID)
		}
	}
}

func validateClip(t *Track, c *Clip, assets map[string]bool, bad func(string, ...any), seen func(string, string)) {
	seen(c.ID, "clip")
	if !finite(c.Start, c.Length, c.LoopLength) || c.Start < 0 || c.Length <= 0 || c.End() > MaxSongBeats || c.LoopLength < 0 {
		bad("clip %s timing out of range", c.ID)
	}
	if !colorRe.MatchString(c.Color) || len(c.Name) > MaxNameLen {
		bad("clip %s name/color invalid", c.ID)
	}
	switch c.Kind {
	case "midi":
		if t.Kind != "instrument" {
			bad("MIDI clip %s must be on an instrument track", c.ID)
		}
		if len(c.Notes) > MaxNotesPerClip {
			bad("clip %s has too many notes", c.ID)
		}
		if c.Transpose < -48 || c.Transpose > 48 {
			bad("clip %s transpose must be ±48", c.ID)
		}
		if !finite(c.Swing) || c.Swing < -1 || c.Swing > 0.75 || (c.Swing < 0 && c.Swing != -1) {
			bad("clip %s swing must be -1 (project) or 0-0.75", c.ID)
		}
		for _, n := range c.Notes {
			seen(n.ID, "note")
			if n.Pitch < 0 || n.Pitch > 127 || !finite(n.Start, n.Length, n.Velocity) || n.Start < 0 || n.Length <= 0 || n.Velocity < 0 || n.Velocity > 1 || n.Length > MaxSongBeats {
				bad("note %s in %s out of range", n.ID, c.ID)
			}
			if n.Confidence != nil && (!finite(*n.Confidence) || *n.Confidence < 0 || *n.Confidence > 1) {
				bad("note %s confidence out of range", n.ID)
			}
		}
		if c.PitchScale != "" || len(c.PitchMarkers) > 0 {
			bad("MIDI clip %s cannot have tuning overrides", c.ID)
		}
		if c.Asset != "" {
			bad("MIDI clip %s cannot reference audio", c.ID)
		}
		if c.Source != nil && !assets[c.Source.Asset] {
			bad("clip %s transcription source asset missing", c.ID)
		}
	case "audio":
		if t.Kind != "audio" {
			bad("audio clip %s must be on an audio track", c.ID)
		}
		if !assets[c.Asset] {
			bad("clip %s references missing asset %q", c.ID, c.Asset)
		}
		if len(c.Notes) > 0 {
			bad("audio clip %s cannot hold notes", c.ID)
		}
		if !finite(c.TuneStart, c.TuneEnd) || c.TuneStart < 0 || c.TuneStart > 36000 || c.TuneEnd < 0 || c.TuneEnd > 36000 || (c.TuneEnd != 0 && c.TuneEnd <= c.TuneStart) {
			bad("clip %s: tune region end must follow start (or use 0 for clip end)", c.ID)
		}
		if c.PitchScale != "" && Scales[c.PitchScale] == nil {
			bad("clip %s: unknown tuning scale", c.ID)
		}
		if len(c.PitchMarkers) > 128 {
			bad("clip %s: at most 128 pitch markers", c.ID)
		}
		for i, m := range c.PitchMarkers {
			if !finite(m.At) || m.At < 0 || m.At > 36000 || i > 0 && m.At <= c.PitchMarkers[i-1].At || m.Target < 36 || m.Target > 84 {
				bad("clip %s: pitch markers need increasing seconds (0–36000) and MIDI targets 36–84", c.ID)
				break
			}
		}
		if c.PitchMode != "markers" && c.PitchMode != "" && c.PitchMode != "note" && c.PitchMode != "scale" {
			bad("clip %s: unsupported pitch correction mode", c.ID)
		}
		if !finite(c.PitchAmount) || c.PitchAmount < 0 || c.PitchAmount > 1 ||
			(c.PitchAmount > 0 && ((c.PitchMode != "markers" && c.PitchMode != "scale" && (c.PitchTarget < 36 || c.PitchTarget > 84)) || c.Pitch != 0 || c.Reverse || c.LoopLength > 0)) {
			bad("clip %s: pitch correction needs markers, project scale or MIDI target 36–84 and an unlooped, forward, non-varispeed clip", c.ID)
		}
		if !finite(c.Offset, c.Gain, c.FadeIn, c.FadeOut, c.Pitch, c.LatencyMs) || c.Offset < 0 || c.Gain < -70 || c.Gain > 24 || c.FadeIn < 0 || c.FadeOut < 0 || c.FadeIn > 600 || c.FadeOut > 600 || math.Abs(c.Pitch) > 24 {
			bad("clip %s audio settings out of range", c.ID)
		}
	default:
		bad("clip %s has unknown kind %q", c.ID, c.Kind)
	}
}

func (p *Project) checkRoutingCycles() error {
	next := map[string][]string{}
	for _, t := range p.Tracks {
		next[t.ID] = append(next[t.ID], t.Output)
		for _, s := range t.Sends {
			next[t.ID] = append(next[t.ID], s.Bus)
		}
		for _, o := range t.Outputs {
			next[t.ID] = append(next[t.ID], o)
		}
	}
	// a sidechain source must be processed before the track it keys
	for _, t := range p.Tracks {
		for _, e := range t.Inserts {
			if e.Sidechain != "" {
				next[e.Sidechain] = append(next[e.Sidechain], t.ID)
			}
		}
	}
	state := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return fmt.Errorf("routing loop through %s", id)
		case 2:
			return nil
		}
		state[id] = 1
		for _, n := range next[id] {
			if err := visit(n); err != nil {
				return err
			}
		}
		state[id] = 2
		return nil
	}
	for _, t := range p.Tracks {
		if err := visit(t.ID); err != nil {
			return err
		}
	}
	return nil
}

// AutomationParam resolves a lane parameter path for a track.
func (p *Project) AutomationParam(t *Track, param string) (catalog.Param, error) {
	parts := strings.Split(param, "/")
	switch {
	case param == "gain":
		return catalog.TrackParams[0], nil
	case param == "pan":
		return catalog.TrackParams[1], nil
	case len(parts) == 2 && parts[0] == "inst":
		if t.Instrument == nil {
			return catalog.Param{}, fmt.Errorf("track %s has no instrument", t.ID)
		}
		k, _ := catalog.Instrument(t.Instrument.Type)
		prm, ok := k.Param(parts[1])
		if !ok {
			return catalog.Param{}, fmt.Errorf("instrument %s has no parameter %q", t.Instrument.Type, parts[1])
		}
		return prm, nil
	case len(parts) == 3 && parts[0] == "fx":
		for _, e := range t.Inserts {
			if e.ID == parts[1] {
				if parts[2] == "mix" {
					return catalog.EffectMixParam, nil
				}
				k, _ := catalog.Effect(e.Type)
				prm, ok := k.Param(parts[2])
				if !ok {
					return catalog.Param{}, fmt.Errorf("effect %s (%s) has no parameter %q", e.ID, e.Type, parts[2])
				}
				return prm, nil
			}
		}
		return catalog.Param{}, fmt.Errorf("track %s has no effect %q", t.ID, parts[1])
	case len(parts) == 3 && parts[0] == "send" && parts[2] == "level":
		for _, s := range t.Sends {
			if s.ID == parts[1] {
				return catalog.SendParam, nil
			}
		}
		return catalog.Param{}, fmt.Errorf("track %s has no send %q", t.ID, parts[1])
	}
	return catalog.Param{}, fmt.Errorf("unknown automation target %q (use gain, pan, inst/<param>, fx/<id>/<param>, fx/<id>/mix or send/<id>/level)", param)
}
