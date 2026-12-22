package render

import (
	"math"
	"sort"
	"strconv"

	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

// NoteEvent is a scheduled note (beats are absolute song positions).
type NoteEvent struct {
	Clip, Note string
	Pitch      int
	StartBeat  float64
	EndBeat    float64
	Velocity   float64
	Cents      float64
	Slide      bool
	Lyric      string
	rep        int
}

// NoteFX runs a track's note effects over its expanded notes. Package notefx
// sets it from init; nil leaves notes unchanged.
var NoteFX func(p *model.Project, t *model.Track, notes []NoteEvent) []NoteEvent

func noteSwing(p *model.Project, c *model.Clip) float64 {
	if c.Swing >= 0 {
		return c.Swing
	}
	return p.Swing
}

// ClipNotes expands a MIDI clip: looping, per-row loop lengths, transpose,
// swing, chance, micro-timing, ratchets and the cut at the clip end.
func ClipNotes(p *model.Project, c *model.Clip) []NoteEvent {
	var out []NoteEvent
	if c.Kind != "midi" || c.Muted {
		return out
	}
	loop := c.LoopLength
	if loop <= 0 || loop > c.Length {
		loop = c.Length
	}
	sw := noteSwing(p, c)
	emit := func(n *model.Note, loop float64) {
		reps := int(math.Ceil(c.Length/loop - 1e-9))
		if n.Start >= loop-1e-9 || n.Mute {
			return
		}
		pitch := n.Pitch + c.Transpose
		if pitch < 0 || pitch > 127 {
			return
		}
		for k := 0; k < reps; k++ {
			segStart := c.Start + float64(k)*loop
			segEnd := math.Min(segStart+loop, c.End())
			s := segStart + n.Start
			if s >= segEnd-1e-9 {
				continue
			}
			if n.Chance != nil && *n.Chance < 1 {
				r := dsp.NewRand(dsp.Hash(uint64(p.Seed), hashString(n.ID), uint64(k), 0xC4A2CE))
				if r.Float() >= *n.Chance {
					continue
				}
			}
			e := math.Min(s+n.Length, segEnd)
			// swing is relative to the clip's own grid
			ss := c.Start + SwingBeat(s-c.Start, sw)
			es := c.Start + SwingBeat(e-c.Start, sw)
			if e >= segEnd-1e-9 {
				es = e
			}
			if n.Micro != 0 {
				ss = math.Max(c.Start, ss+n.Micro)
				es += n.Micro
			}
			if es <= ss {
				es = ss + 0.01
			}
			ev := NoteEvent{Clip: c.ID, Note: n.ID, Pitch: pitch, StartBeat: ss, EndBeat: es, Velocity: n.Velocity, Cents: n.Cents, Slide: n.Slide, Lyric: n.Lyric, rep: k * 64}
			if n.Ratchet > 1 {
				step := (es - ss) / float64(n.Ratchet)
				for i := 0; i < n.Ratchet; i++ {
					r := ev
					r.StartBeat = ss + float64(i)*step
					r.EndBeat = r.StartBeat + step*0.9
					r.rep += i
					out = append(out, r)
				}
				continue
			}
			out = append(out, ev)
		}
	}
	if len(c.PolyRows) == 0 {
		// keep the original order: repetition first, then note
		reps := int(math.Ceil(c.Length/loop - 1e-9))
		for _, n := range c.Notes {
			emit(n, loop)
		}
		if reps > 1 {
			sort.SliceStable(out, func(i, j int) bool { return out[i].rep/64 < out[j].rep/64 })
		}
		return out
	}
	for _, n := range c.Notes {
		l := loop
		if v := c.PolyRows[strconv.Itoa(n.Pitch)]; v > 0 && v < c.Length {
			l = v
		}
		emit(n, l)
	}
	return out
}

// TrackNotes returns every note a track plays, after note effects.
func TrackNotes(p *model.Project, t *model.Track) []NoteEvent {
	var out []NoteEvent
	for _, c := range t.Clips {
		out = append(out, ClipNotes(p, c)...)
	}
	if NoteFX != nil && len(t.NoteFX) > 0 {
		sort.SliceStable(out, func(i, j int) bool { return out[i].StartBeat < out[j].StartBeat })
		out = NoteFX(p, t, out)
	}
	return out
}

const (
	evOff = iota
	evCtl
	evOn
)

type event struct {
	frame int
	kind  int
	id    int
	pitch int
	vel   float64
	expr  dsp.Expr
	ctl   int
}

// buildEvents turns notes and controllers into frame-stamped events. With
// keepPast, events before frame 0 are kept (the live engine seeks freely).
func buildEvents(p *model.Project, t *model.Track, toFrame func(float64) int) []event {
	var evs []event
	for _, ne := range TrackNotes(p, t) {
		id := int(dsp.Hash(hashString(ne.Clip), hashString(ne.Note), uint64(ne.rep), uint64(ne.Pitch))>>2) | 1
		s, e := toFrame(ne.StartBeat), toFrame(ne.EndBeat)
		if e <= 0 {
			continue
		}
		if s < 0 {
			s = 0 // sounding at engine start: trigger immediately (preroll warms it up)
		}
		if e <= s {
			e = s + 1
		}
		evs = append(evs, event{frame: s, kind: evOn, id: id, pitch: ne.Pitch, vel: ne.Velocity, expr: dsp.Expr{Cents: ne.Cents, Slide: ne.Slide, Len: e - s}},
			event{frame: e, kind: evOff, id: id, pitch: ne.Pitch})
	}
	for _, c := range t.Clips {
		evs = append(evs, clipControls(c, toFrame)...)
	}
	sort.SliceStable(evs, func(i, j int) bool {
		if evs[i].frame != evs[j].frame {
			return evs[i].frame < evs[j].frame
		}
		return evs[i].kind < evs[j].kind // offs, then controllers, then ons
	})
	return evs
}

func clipControls(c *model.Clip, toFrame func(float64) int) []event {
	if c.Kind != "midi" || c.Muted || len(c.Controls) == 0 {
		return nil
	}
	loop := c.LoopLength
	if loop <= 0 || loop > c.Length {
		loop = c.Length
	}
	kinds := map[string]int{"cc": dsp.CtlCC, "bend": dsp.CtlBend, "pressure": dsp.CtlPressure, "polypressure": dsp.CtlPolyPressure}
	var out []event
	for k := 0; k < int(math.Ceil(c.Length/loop-1e-9)); k++ {
		for _, x := range c.Controls {
			b := c.Start + float64(k)*loop + x.Beat
			if x.Beat >= loop || b >= c.End() {
				continue
			}
			out = append(out, event{frame: max(0, toFrame(b)), kind: evCtl, ctl: kinds[x.Type], pitch: x.Num, vel: x.Value})
		}
	}
	return out
}
