package core

import (
	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	Register(&Command{Name: "time.ripple", Summary: "Insert or cut beats across the whole song", Mutates: true, UI: []string{"arrange:ripple"}, Params: []Param{req(pBeats("at", "First beat")), req(pBeats("length", "Number of beats")), req(pEnum("mode", "Operation", "insert", "cut"))}, Run: rippleTime})
}

// Cut removes [at,end). An insertion splits clips at the boundary and
// extends spanning sections. Do all source calculations on the old tempo map.
func rippleTime(c *Ctx) (any, error) {
	p := c.P
	at, n := r6(c.Args.Float("at")), r6(c.Args.Float("length"))
	if n <= 0 {
		return nil, Errf("invalid", "choose a positive length")
	}
	cut := c.Args.String("mode") == "cut"
	end, delta := at, n
	if cut {
		end = r6(at + n)
		delta = -n
	}
	move := func(x float64) float64 {
		if x < at {
			return x
		}
		if x < end {
			return at
		}
		return r6(x + delta)
	}
	for _, t := range p.AllTracks() {
		if t.Locked || t.Frozen != "" {
			return nil, Errf("invalid", "unlock and unfreeze %s before a song edit", t.ID)
		}
		out := make([]*model.Clip, 0, len(t.Clips))
		for _, cl := range t.Clips {
			if cl.End() <= at {
				out = append(out, cl)
				continue
			}
			if cl.Start >= end {
				cl.Start = move(cl.Start)
				out = append(out, cl)
				continue
			}
			if cut && cl.Start >= at && cl.End() <= end {
				continue
			}
			if cl.LoopLength > 0 || len(cl.Warps) > 0 || len(cl.PitchEdits) > 0 || cl.HitMove != nil || cl.TakeGroup != "" || cl.PitchAmount > 0 || len(cl.Comp) > 0 {
				return nil, Errf("invalid", "print or split complex clip %s before editing through it", cl.ID)
			}
			if cl.Start < at && p.Seconds(at)-p.Seconds(cl.Start) < cl.FadeIn || cl.End() > end && p.Seconds(cl.End())-p.Seconds(end) < cl.FadeOut {
				return nil, Errf("invalid", "shorten the fade on %s first", cl.ID)
			}
			if cl.Start < at {
				right := rippleSplit(p, cl, at)
				out = append(out, cl)
				cl = right
			}
			if cl.End() > end {
				if cl.Start < end {
					cl = rippleSplit(p, cl, end)
				}
				cl.Start = move(cl.Start)
				out = append(out, cl)
			}
		}
		t.Clips = out
		sortClips(t)
		for _, lane := range t.Automation {
			pts := lane.Points[:0]
			for _, pt := range lane.Points {
				if pt.Beat >= at && pt.Beat < end {
					continue
				}
				pt.Beat = move(pt.Beat)
				pts = append(pts, pt)
			}
			if len(pts) == 0 && len(lane.Points) > 0 {
				return nil, Errf("invalid", "cut would erase all automation on %s. Remove that lane first", t.ID)
			}
			lane.Points = pts
		}
	}
	span := func(a, b float64) (float64, float64) {
		if b <= at {
			return a, b
		}
		return move(a), move(b)
	}
	sections := p.Sections[:0]
	for _, s := range p.Sections {
		a, b := span(s.Start, s.Start+s.Length)
		if b <= a {
			continue
		}
		s.Start, s.Length = a, r6(b-a)
		sections = append(sections, s)
	}
	p.Sections = sections
	chords := p.Chords[:0]
	for _, s := range p.Chords {
		a, b := span(s.Start, s.Start+s.Length)
		if b <= a {
			continue
		}
		s.Start, s.Length = a, r6(b-a)
		chords = append(chords, s)
	}
	p.Chords = chords
	p.Markers = shiftEvents(p.Markers, func(x *model.Marker) *float64 { return &x.Beat }, at, end, move)
	p.LyricLines = shiftEvents(p.LyricLines, func(x *model.LyricLine) *float64 { return &x.Beat }, at, end, move)
	p.Meters = shiftEvents(p.Meters, func(x *model.MeterPoint) *float64 { return &x.Beat }, at, end, move)
	for i := range p.TempoPoints {
		pt := &p.TempoPoints[i]
		if pt.Beat >= at && pt.Beat < end {
			return nil, Errf("invalid", "move the tempo change at %g before cutting", pt.Beat)
		}
		if pt.Ramp && pt.Beat < end && i+1 < len(p.TempoPoints) && p.TempoPoints[i+1].Beat > at {
			return nil, Errf("invalid", "edit outside the tempo ramp")
		}
		pt.Beat = move(pt.Beat)
	}
	for _, loop := range []*model.Loop{&p.Loop, p.Punch} {
		if loop == nil || loop.End <= loop.Start {
			continue
		}
		loop.Start, loop.End = span(loop.Start, loop.End)
		if loop.End <= loop.Start {
			if loop == p.Punch {
				p.Punch = nil
			} else {
				*loop = model.Loop{}
			}
		}
	}
	return map[string]any{"at": at, "delta": delta}, nil
}

func shiftEvents[T any](events []T, beat func(T) *float64, at, end float64, move func(float64) float64) []T {
	out := events[:0]
	for _, e := range events {
		b := beat(e)
		if *b >= at && *b < end {
			continue
		}
		*b = move(*b)
		out = append(out, e)
	}
	return out
}

// Keep a new attack on the right for notes that sustain across the split.
func rippleSplit(p *model.Project, cl *model.Clip, at float64) *model.Clip {
	var held []*model.Note
	for _, n := range cl.Notes {
		start := cl.Start + n.Start
		if start < at && start+n.Length > at {
			nn := model.DeepCopy(n)
			nn.ID = p.NewID("n")
			nn.Start = 0
			nn.Length = r6(start + n.Length - at)
			held = append(held, nn)
		}
	}
	right := splitClip(p, cl, at)
	right.Notes = append(right.Notes, held...)
	right.SortNotes()
	return right
}
