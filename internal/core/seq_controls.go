package core

import (
	"math"
	"sort"

	"github.com/apv022/noisemachine/internal/model"
)

func sortControls(cl *model.Clip) {
	sort.SliceStable(cl.Controls, func(i, j int) bool { return cl.Controls[i].Beat < cl.Controls[j].Beat })
}

func init() {
	clip := req(pID("clip", "MIDI clip"))
	typ := def(pEnum("type", "What it controls: a numbered controller, pitch bend, channel pressure or key pressure", "cc", "bend", "pressure", "polypressure"), "cc")
	num := def(pInt("num", "Controller number (1 mod wheel, 7 volume, 11 expression, 64 sustain, 74 brightness), or the key for key pressure", 0, 127), 1.0)
	value := pNum("value", "0 to 1 for controllers and pressure, semitones for bend", -48, 48)
	lane := func(c *Ctx) (*model.Clip, func(x *model.Control) bool, error) {
		cl, _, err := midiClip(c, "clip")
		t, n := c.Args.String("type"), c.Args.Int("num")
		if t == "bend" || t == "pressure" {
			n = 0
		}
		return cl, func(x *model.Control) bool { return x.Type == t && x.Num == n }, err
	}
	make1 := func(c *Ctx, beat, v float64) *model.Control {
		x := &model.Control{Type: c.Args.String("type"), Num: c.Args.Int("num"), Beat: r6(beat), Value: r6(v)}
		if x.Type == "bend" || x.Type == "pressure" {
			x.Num = 0
		}
		if x.Type != "bend" {
			x.Value = clampF(x.Value, 0, 1)
		}
		return x
	}
	drop := func(cl *model.Clip, f func(x *model.Control) bool) int {
		keep := cl.Controls[:0]
		for _, x := range cl.Controls {
			if !f(x) {
				keep = append(keep, x)
			}
		}
		n := len(cl.Controls) - len(keep)
		cl.Controls = keep
		return n
	}
	Register(&Command{Name: "control.add", Summary: "Add a controller, bend or pressure event to a MIDI clip", Mutates: true, Example: "noisemachine control add --clip c1 --type cc --num 64 --beat 0 --value 1",
		Params: []Param{clip, typ, num, req(pBeats("beat", "Beat within the clip")), req(value)},
		Run: func(c *Ctx) (any, error) {
			cl, in, err := lane(c)
			if err != nil {
				return nil, err
			}
			x := make1(c, c.Args.Float("beat"), c.Args.Float("value"))
			drop(cl, func(y *model.Control) bool { return in(y) && y.Beat == x.Beat })
			cl.Controls = append(cl.Controls, x)
			sortControls(cl)
			return x, nil
		}})
	Register(&Command{Name: "control.set", Summary: "Change or move one controller event", Mutates: true, Example: "noisemachine control set --clip c1 --type bend --beat 1 --value -2",
		Params: []Param{clip, typ, num, req(pBeats("beat", "Beat of the event")), pBeats("to", "New beat"), value},
		Run: func(c *Ctx) (any, error) {
			cl, in, err := lane(c)
			if err != nil {
				return nil, err
			}
			for _, x := range cl.Controls {
				if in(x) && math.Abs(x.Beat-c.Args.Float("beat")) < 1e-5 {
					v, b := x.Value, x.Beat
					if c.Args.Has("value") {
						v = c.Args.Float("value")
					}
					if c.Args.Has("to") {
						b = c.Args.Float("to")
					}
					*x = *make1(c, b, v)
					sortControls(cl)
					return x, nil
				}
			}
			return nil, Errf("not_found", "no %s event at beat %g", c.Args.String("type"), c.Args.Float("beat")).WithParam("beat")
		}})
	Register(&Command{Name: "control.remove", Summary: "Remove controller events at a beat or in a range", Mutates: true, Example: "noisemachine control remove --clip c1 --type cc --num 1 --beat 0 --to 4",
		Params: []Param{clip, typ, num, req(pBeats("beat", "Beat of the event, or start of the range")), pBeats("to", "End of the range")},
		Run: func(c *Ctx) (any, error) {
			cl, in, err := lane(c)
			if err != nil {
				return nil, err
			}
			a := c.Args.Float("beat") - 1e-5
			b := a + 2e-5
			if c.Args.Has("to") {
				b = c.Args.Float("to")
			}
			n := drop(cl, func(x *model.Control) bool { return in(x) && x.Beat >= a && x.Beat < b })
			if n == 0 {
				return nil, Errf("not_found", "no events there").WithParam("beat")
			}
			return map[string]any{"removed": n}, nil
		}})
	Register(&Command{Name: "control.clear", Summary: "Clear a controller lane of a clip, or all of them", Mutates: true, Example: "noisemachine control clear --clip c1 --all true",
		Params: []Param{clip, typ, num, pBool("all", "Clear every lane")},
		Run: func(c *Ctx) (any, error) {
			cl, in, err := lane(c)
			if err != nil {
				return nil, err
			}
			return map[string]any{"removed": drop(cl, func(x *model.Control) bool { return c.Args.Bool("all") || in(x) })}, nil
		}})
	Register(&Command{Name: "control.draw", Summary: "Draw a controller curve over a range, replacing what was there", Mutates: true,
		Example: "noisemachine control draw --clip c1 --type bend --start 3 --end 4 --from 0 --to 2 --shape ease",
		Params: []Param{clip, typ, num, def(pBeats("start", "Start beat"), 0.0), pBeats("end", "End beat (default: end of the clip)"), def(pNum("from", "Value at the start, or the low point of a wave", -48, 48), 0.0), def(pNum("to", "Value at the end, or the high point of a wave", -48, 48), 1.0),
			def(pEnum("shape", "Curve", "line", "ease", "late", "early", "sine", "triangle", "square", "hold"), "line"), def(pNum("cycle", "Wave length in beats", 0.0625, 64), 1.0),
			def(pNum("step", "Distance between events in beats", 0.01, 1), 0.0625), pJSON("points", `Or give the events: [[0,0],[1,0.5],[2,1]] as beat and value`)},
		Run: func(c *Ctx) (any, error) {
			cl, in, err := lane(c)
			if err != nil {
				return nil, err
			}
			var pts [][2]float64
			a, b := c.Args.Float("start"), cl.Length
			if c.Args.Has("end") {
				b = c.Args.Float("end")
			}
			if c.Args.Has("points") {
				if err := c.Args.Decode("points", &pts); err != nil {
					return nil, err
				}
				if len(pts) == 0 {
					return nil, Errf("invalid", "give at least one point").WithParam("points")
				}
				sort.SliceStable(pts, func(i, j int) bool { return pts[i][0] < pts[j][0] })
				a, b = pts[0][0], pts[len(pts)-1][0]
				if a < 0 {
					return nil, Errf("invalid", "points must not start before the clip").WithParam("points")
				}
			} else {
				if b <= a {
					return nil, Errf("invalid", "end must be after start").WithParam("end")
				}
				from, to := c.Args.Float("from"), c.Args.Float("to")
				n := int(math.Round((b - a) / c.Args.Float("step")))
				for i := 0; i <= max(1, n); i++ {
					x := float64(i) / float64(max(1, n))
					beat := a + (b-a)*x
					v := from + (to-from)*shapeAt(c.Args.String("shape"), x, (beat-a)/c.Args.Float("cycle"))
					if len(pts) > 0 && math.Abs(pts[len(pts)-1][1]-v) < 1e-7 && i < n {
						continue // an event that repeats the last value adds nothing
					}
					pts = append(pts, [2]float64{beat, v})
				}
			}
			drop(cl, func(x *model.Control) bool { return in(x) && x.Beat >= a-1e-6 && x.Beat <= b+1e-6 })
			if len(cl.Controls)+len(pts) > model.MaxControls {
				return nil, Errf("invalid", "too many events for one clip").WithParam("step")
			}
			for _, pt := range pts {
				cl.Controls = append(cl.Controls, make1(c, pt[0], pt[1]))
			}
			sortControls(cl)
			return map[string]any{"events": len(pts), "start": r6(a), "end": r6(b)}, nil
		}})
}

// shapeAt gives 0 to 1: one-way curves over x, waves over the phase.
func shapeAt(shape string, x, phase float64) float64 {
	phase -= math.Floor(phase)
	switch shape {
	case "ease":
		return x * x * (3 - 2*x)
	case "late":
		return x * x * x
	case "early":
		return 1 - math.Pow(1-x, 3)
	case "hold":
		return 1
	case "sine":
		return 0.5 - 0.5*math.Cos(2*math.Pi*phase)
	case "triangle":
		return 1 - math.Abs(2*phase-1)
	case "square":
		if phase < 0.5 {
			return 1
		}
		return 0
	case "saw":
		return phase
	case "saw-down":
		return 1 - phase
	}
	return x
}
