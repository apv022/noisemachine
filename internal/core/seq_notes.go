package core

import (
	"math"
	"sort"

	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/notefx"
)

// pickNotes returns the clip and the chosen notes in time order (all notes
// when none are named).
func pickNotes(c *Ctx) (*model.Clip, []*model.Note, error) {
	cl, _, err := midiClip(c, "clip")
	if err != nil {
		return nil, nil, err
	}
	notes := append([]*model.Note{}, cl.Notes...)
	if c.Args.Has("notes") {
		if notes, err = notesByIDs(cl, c.Args.IDs("notes")); err != nil {
			return nil, nil, err
		}
	}
	if len(notes) == 0 {
		return nil, nil, Errf("invalid", "clip %s has no notes to change", cl.ID).WithParam("clip")
	}
	sort.SliceStable(notes, func(i, j int) bool {
		if notes[i].Start != notes[j].Start {
			return notes[i].Start < notes[j].Start
		}
		return notes[i].Pitch < notes[j].Pitch
	})
	return cl, notes, nil
}

func noteSpan(notes []*model.Note) (lo, hi float64) {
	lo = math.Inf(1)
	for _, n := range notes {
		lo, hi = math.Min(lo, n.Start), math.Max(hi, n.Start+n.Length)
	}
	return
}

// chordGroups splits time-ordered notes into groups that start together.
func chordGroups(notes []*model.Note, window float64) [][]*model.Note {
	var out [][]*model.Note
	for i := 0; i < len(notes); {
		j := i + 1
		for j < len(notes) && notes[j].Start-notes[i].Start <= window+1e-9 {
			j++
		}
		out = append(out, notes[i:j])
		i = j
	}
	return out
}

func clipBeats(c *Ctx, cl *model.Clip, ms float64) float64 {
	return ms / 60000 * c.P.TempoAt(cl.Start)
}

func removeNotes(cl *model.Clip, drop map[*model.Note]bool) {
	keep := cl.Notes[:0]
	for _, n := range cl.Notes {
		if !drop[n] {
			keep = append(keep, n)
		}
	}
	cl.Notes = keep
}

type quantizeOpts struct {
	grid, strength, swing, window float64
	ends                          bool
	groove                        *groove
}

func quantize(notes []*model.Note, o quantizeOpts) int {
	place := func(x float64) float64 {
		k := math.Round(x / o.grid)
		best, dist := 0.0, math.Inf(1)
		for _, s := range []float64{k - 1, k, k + 1} { // a swung step can be nearer than its straight neighbour
			if s < 0 {
				continue
			}
			t := s * o.grid
			if int(s)%2 == 1 {
				t += o.swing * o.grid
			}
			if o.groove != nil {
				t += o.groove.at(t)
			}
			if d := math.Abs(t - x); d < dist {
				best, dist = t, d
			}
		}
		return best
	}
	changed := 0
	for _, n := range notes {
		q := place(n.Start)
		if o.window < 1 && math.Abs(q-n.Start) > o.window*o.grid/2+1e-9 {
			continue
		}
		end := n.Start + n.Length
		was, wasLen := n.Start, n.Length
		n.Start = r6(math.Max(0, n.Start+(q-n.Start)*o.strength))
		if o.ends {
			qe := place(end)
			if qe <= q+1e-9 {
				qe = q + o.grid
			}
			end += (qe - end) * o.strength
			n.Length = r6(math.Max(0.01, end-n.Start))
		}
		if n.Start != was || n.Length != wasLen {
			changed++
		}
	}
	return changed
}

func init() {
	clip := req(pID("clip", "MIDI clip"))
	some := pIDs("notes", "Only these notes (default: all)")
	seed := def(pInt("seed", "Seed (same seed, same result)", 0, 1e9), 1.0)
	add := func(name, summary, example string, params []Param, run func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error)) {
		Register(&Command{Name: name, Summary: summary, Mutates: true, Example: "noisemachine " + example, Params: append([]Param{clip, some}, params...),
			Run: func(c *Ctx) (any, error) {
				cl, notes, err := pickNotes(c)
				if err != nil {
					return nil, err
				}
				res, err := run(c, cl, notes)
				if err != nil {
					return nil, err
				}
				if len(cl.Notes) > model.MaxNotesPerClip {
					return nil, Errf("invalid", "that would make %d notes in one clip (limit %d)", len(cl.Notes), model.MaxNotesPerClip)
				}
				cl.SortNotes()
				if res == nil {
					res = map[string]any{"changed": len(notes)}
				}
				return res, nil
			}})
	}

	add("note.quantize", "Pull notes to the grid, with strength, swing, note ends or a groove", "note quantize --clip c1 --grid 0.25 --strength 0.7 --swing 0.2 --ends true",
		[]Param{def(pNum("grid", "Grid in beats (0.25 = 1/16, 0.3333 = triplet eighth)", 0.03125, 4), 0.25), def(pNum("strength", "How far notes move, 0 to 1", 0, 1), 1.0),
			def(pNum("swing", "How late every second grid line falls", 0, 0.75), 0.0), pBool("ends", "Also place note ends on the grid"),
			pStr("groove", "Groove to follow instead of a straight grid (see groove.list)"), def(pNum("window", "Leave notes further than this share of half a grid step alone", 0, 1), 1.0)},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			o := quantizeOpts{grid: c.Args.Float("grid"), strength: c.Args.Float("strength"), swing: c.Args.Float("swing"), window: c.Args.Float("window"), ends: c.Args.Bool("ends")}
			if g := c.Args.String("groove"); g != "" {
				gr, err := findGroove(c, g)
				if err != nil {
					return nil, err
				}
				o.groove = gr
			}
			return map[string]any{"changed": quantize(notes, o), "notes": len(notes)}, nil
		})
	add("note.humanize", "Loosen timing, level and length like a player", "note humanize --clip c1 --timing 12 --velocity 0.1",
		[]Param{def(pNum("timing", "Largest timing change in ms", 0, 100), 10.0), def(pNum("velocity", "Largest level change", 0, 0.5), 0.08), def(pNum("length", "Largest length change as a share", 0, 0.5), 0.0), seed},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			r := dsp.NewRand(dsp.Hash(uint64(c.Args.Int("seed")), 0x4d))
			t := clipBeats(c, cl, c.Args.Float("timing"))
			walk := 0.0
			for _, n := range notes {
				x := r.Bipolar()
				walk = clampF(0.7*walk+0.5*x, -1, 1)
				n.Start = r6(math.Max(0, n.Start+t*(0.5*x+0.5*walk)))
				n.Velocity = r6(clampF(n.Velocity+r.Bipolar()*c.Args.Float("velocity"), 0.02, 1))
				n.Length = r6(math.Max(0.01, n.Length*(1+r.Bipolar()*c.Args.Float("length"))))
			}
			return nil, nil
		})
	add("note.strum", "Spread chords like a strum", "note strum --clip c1 --time 20 --way down",
		[]Param{def(pNum("time", "Time per string in ms", 0, 200), 18.0), def(pEnum("way", "Strum direction", "down", "up", "alternate"), "down"), def(pNum("tilt", "Level change along the strings", -1, 1), 0.0)},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			dt := clipBeats(c, cl, c.Args.Float("time"))
			chords := 0
			for g, grp := range chordGroups(notes, 0.03) {
				if len(grp) < 2 {
					continue
				}
				chords++
				up := c.Args.String("way") == "up" || c.Args.String("way") == "alternate" && g%2 == 1
				sort.SliceStable(grp, func(i, j int) bool { return (grp[i].Pitch < grp[j].Pitch) != up })
				at := grp[0].Start
				for _, n := range grp {
					at = math.Min(at, n.Start)
				}
				for k, n := range grp {
					end := n.Start + n.Length
					n.Start = r6(math.Min(at+float64(k)*dt, end-0.02))
					n.Length = r6(end - n.Start)
					x := float64(k)/float64(len(grp)-1) - 0.5
					n.Velocity = r6(clampF(n.Velocity*(1+c.Args.Float("tilt")*x), 0.02, 1))
				}
			}
			return map[string]any{"chords": chords}, nil
		})
	add("note.legato", "Make every note last until the next one", "note legato --clip c1",
		[]Param{def(pNum("overlap", "Overlap into the next note in beats", -1, 1), 0.0), pBool("slide", "Mark the joined notes to slide")},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			gs := chordGroups(notes, 0.02)
			for i := 0; i+1 < len(gs); i++ {
				next := gs[i+1][0].Start
				for _, n := range gs[i] {
					n.Length = r6(math.Max(0.01, next-n.Start+c.Args.Float("overlap")))
				}
				if c.Args.Bool("slide") {
					for _, n := range gs[i+1] {
						n.Slide = true
					}
				}
			}
			return nil, nil
		})
	add("note.fill-gaps", "Lengthen notes over the silence after them", "note fill-gaps --clip c1 --max 1",
		[]Param{def(pNum("max", "Longest gap to close in beats", 0.01, 64), 1.0)},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			gs := chordGroups(notes, 0.02)
			filled := 0
			for i := range gs {
				next := cl.Length
				if cl.LoopLength > 0 {
					next = cl.LoopLength
				}
				if i+1 < len(gs) {
					next = gs[i+1][0].Start
				}
				for _, n := range gs[i] {
					if gap := next - n.Start - n.Length; gap > 1e-6 && gap <= c.Args.Float("max")+1e-9 {
						n.Length = r6(next - n.Start)
						filled++
					}
				}
			}
			return map[string]any{"filled": filled}, nil
		})
	add("note.chop", "Cut notes into equal pieces", "note chop --clip c1 --grid 0.25",
		[]Param{pNum("grid", "Piece length in beats", 0.03125, 16), pInt("parts", "Or this many pieces per note", 2, 64), def(pNum("gate", "Share of each piece that sounds", 0.05, 1), 1.0), def(pNum("fade", "Level of the last piece compared with the first", 0, 1), 1.0)},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			made := 0
			for _, n := range notes {
				g := c.Args.Float("grid")
				if c.Args.Has("parts") {
					g = n.Length / float64(c.Args.Int("parts"))
				} else if g == 0 {
					g = 0.25
				}
				var cuts []float64
				for k := 0; float64(k)*g < n.Length-0.01; k++ {
					cuts = append(cuts, float64(k)*g)
				}
				if made+len(cuts) > model.MaxNotesPerClip {
					return nil, Errf("invalid", "that grid makes too many pieces").WithParam("grid")
				}
				orig := *n
				for k, off := range cuts {
					x := n
					if k > 0 {
						cp := orig
						cp.ID = c.P.NewID("n")
						cp.Slide = false
						x = &cp
						cl.Notes = append(cl.Notes, x)
					}
					x.Start = r6(orig.Start + off)
					x.Length = r6(math.Min(g, orig.Length-off) * c.Args.Float("gate"))
					if len(cuts) > 1 {
						x.Velocity = r6(math.Max(0.01, orig.Velocity*(1-(1-c.Args.Float("fade"))*float64(k)/float64(len(cuts)-1))))
					}
					made++
				}
			}
			return map[string]any{"pieces": made}, nil
		})
	add("note.limit-length", "Keep note lengths between two limits", "note limit-length --clip c1 --max 0.5",
		[]Param{def(pNum("min", "Shortest length in beats", 0.01, 64), 0.01), def(pNum("max", "Longest length in beats", 0.01, 96000), 96000.0)},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			lo, hi := c.Args.Float("min"), c.Args.Float("max")
			if hi < lo {
				return nil, Errf("invalid", "max must not be below min").WithParam("max")
			}
			for _, n := range notes {
				n.Length = r6(clampF(n.Length, lo, hi))
			}
			return nil, nil
		})
	add("note.invert", "Turn a melody upside down", "note invert --clip c1 --axis C4",
		[]Param{pPitch("axis", "Pitch to mirror around (default: the middle of the notes)"), pBool("inKey", "Keep the result in the project scale")},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			lo, hi := 127, 0
			for _, n := range notes {
				lo, hi = min(lo, n.Pitch), max(hi, n.Pitch)
			}
			sum := lo + hi
			if c.Args.Has("axis") {
				sum = 2 * c.Args.Int("axis")
			}
			for _, n := range notes {
				p := sum - n.Pitch
				if c.Args.Bool("inKey") {
					p = model.SnapToScale(p, c.P.KeyRoot, c.P.Scale)
				}
				if p < 0 || p > 127 {
					return nil, Errf("invalid", "note %s would leave the MIDI range", n.ID).WithParam("axis")
				}
				n.Pitch = p
			}
			return map[string]any{"axis": float64(sum) / 2, "changed": len(notes)}, nil
		})
	add("note.reverse", "Play notes back to front", "note reverse --clip c1", nil,
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			lo, hi := noteSpan(notes)
			if !c.Args.Has("notes") {
				lo, hi = 0, math.Max(cl.Length, hi)
				if cl.LoopLength > 0 {
					hi = cl.LoopLength
				}
			}
			for _, n := range notes {
				n.Start = r6(math.Max(0, lo+hi-n.Start-n.Length))
			}
			return nil, nil
		})
	add("note.stretch", "Stretch or squeeze notes in time", "note stretch --clip c1 --factor 2",
		[]Param{req(pNum("factor", "2 = twice as long, 0.5 = double speed", 0.0625, 16)), pBool("resize", "Change the clip length too")},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			f := c.Args.Float("factor")
			from, _ := noteSpan(notes)
			if !c.Args.Has("notes") {
				from = 0
			}
			for _, n := range notes {
				n.Start = r6(from + (n.Start-from)*f)
				n.Length = r6(math.Max(0.01, n.Length*f))
				n.Micro = r6(clampF(n.Micro*f, -4, 4))
			}
			if c.Args.Bool("resize") {
				cl.Length = r6(cl.Length * f)
				cl.LoopLength = r6(cl.LoopLength * f)
				for _, x := range cl.Controls {
					x.Beat = r6(x.Beat * f)
				}
			}
			return nil, nil
		})
	add("note.scale-velocity", "Make notes louder or softer by a factor and an offset", "note scale-velocity --clip c1 --factor 0.8",
		[]Param{def(pNum("factor", "Multiply by", 0, 4), 1.0), def(pNum("offset", "Then add", -1, 1), 0.0)},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			for _, n := range notes {
				n.Velocity = r6(clampF(n.Velocity*c.Args.Float("factor")+c.Args.Float("offset"), 0.01, 1))
			}
			return nil, nil
		})
	add("note.ramp-velocity", "Fade note levels in or out over the notes", "note ramp-velocity --clip c1 --from 0.3 --to 1",
		[]Param{req(pNum("from", "Level of the first note", 0, 1)), req(pNum("to", "Level of the last note", 0, 1)), def(pNum("curve", "Below 1 rises early, above 1 rises late", 0.1, 10), 1.0), pBool("relative", "Multiply the current levels instead of replacing them")},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			a, b := notes[0].Start, notes[len(notes)-1].Start
			for _, n := range notes {
				x := 1.0
				if b > a {
					x = math.Pow((n.Start-a)/(b-a), c.Args.Float("curve"))
				}
				v := c.Args.Float("from") + (c.Args.Float("to")-c.Args.Float("from"))*x
				if c.Args.Bool("relative") {
					v *= n.Velocity
				}
				n.Velocity = r6(clampF(v, 0.01, 1))
			}
			return nil, nil
		})
	add("note.to-scale", "Move notes into a scale", "note to-scale --clip c1 --key A --scale minor",
		[]Param{pEnum("key", "Key (default: the project's)", model.NoteNames...), pEnum("scale", "Scale (default: the project's)", scaleNames()...), def(pEnum("way", "Where other notes go", "nearest", "up", "down"), "nearest")},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			root, scale := keyArgs(c)
			moved := 0
			for _, n := range notes {
				p := n.Pitch
				switch d := map[string]int{"up": 1, "down": -1}[c.Args.String("way")]; d {
				case 0:
					p = model.SnapToScale(p, root, scale)
				default:
					for i := 0; i < 12 && model.SnapToScale(p, root, scale) != p; i++ {
						p += d
					}
				}
				if p != n.Pitch && p >= 0 && p <= 127 {
					n.Pitch = p
					moved++
				}
			}
			return map[string]any{"changed": moved}, nil
		})
	add("note.transpose", "Shift notes by semitones, octaves or scale steps", "note transpose --clip c1 --steps 2",
		[]Param{def(pInt("semitones", "Semitones", -127, 127), 0.0), def(pInt("octaves", "Octaves", -10, 10), 0.0), def(pInt("steps", "Steps along the project scale", -70, 70), 0.0)},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			for _, n := range notes {
				p := n.Pitch
				if s := c.Args.Int("steps"); s != 0 {
					p = notefx.ScaleStep(p, c.P.KeyRoot, c.P.Scale, s)
				}
				p += c.Args.Int("semitones") + 12*c.Args.Int("octaves")
				if p < 0 || p > 127 {
					return nil, Errf("invalid", "note %s would leave the MIDI range 0 to 127", n.ID)
				}
				n.Pitch = p
			}
			return nil, nil
		})
	add("note.duplicate", "Repeat notes after themselves", "note duplicate --clip c1 --count 3",
		[]Param{def(pInt("count", "Copies", 1, 256), 1.0), pBeats("at", "Clip beat of the first copy (default: right after, on the next whole beat)"), def(pInt("semitones", "Transpose each copy by this much more", -48, 48), 0.0)},
		func(c *Ctx, cl *model.Clip, notes []*model.Note) (any, error) {
			lo, hi := noteSpan(notes)
			lo = math.Floor(lo + 1e-6)
			span := math.Max(1, math.Ceil(hi-lo-1e-6))
			first := lo + span
			if c.Args.Has("at") {
				first = c.Args.Float("at")
				span = math.Max(span, first-lo)
			}
			var ids []string
			for k := 0; k < c.Args.Int("count"); k++ {
				for _, n := range notes {
					x := *n
					x.ID = c.P.NewID("n")
					x.Start = r6(n.Start - lo + first + float64(k)*span)
					x.Pitch += (k + 1) * c.Args.Int("semitones")
					if x.Pitch < 0 || x.Pitch > 127 {
						return nil, Errf("invalid", "copy %d would leave the MIDI range", k+1).WithParam("semitones")
					}
					cl.Notes = append(cl.Notes, &x)
					ids = append(ids, x.ID)
				}
			}
			if _, end := noteSpan(cl.Notes); end > cl.Length && cl.LoopLength == 0 {
				cl.Length = r6(math.Ceil(end - 1e-6))
			}
			return map[string]any{"notes": ids}, nil
		})
}

func keyArgs(c *Ctx) (int, string) {
	root, scale := c.P.KeyRoot, c.P.Scale
	for i, n := range model.NoteNames {
		if n == c.Args.String("key") {
			root = i
		}
	}
	if s := c.Args.String("scale"); s != "" {
		scale = s
	}
	return root, scale
}
