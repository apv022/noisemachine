package core

import (
	"math"
	"sort"
	"strconv"

	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

// drumRow is one bar (or two) of a drum voice. X accent, x hit, o soft hit,
// g ghost note, ? plays half the time.
type drumRow struct {
	note  int
	steps string
}

type drumBeat struct {
	div   float64 // steps per beat
	swing float64 // how late odd steps fall, as a share of a step
	rows  []drumRow
}

const (
	gmKick, gmRim, gmSnare, gmClap, gmHat, gmTomLow, gmOpenHat, gmTomHigh, gmCrash, gmRide, gmBell, gmPerc = 36, 37, 38, 39, 42, 45, 46, 50, 49, 51, 56, 60
)

// genreBeats holds a few standard beats per genre, written from how each style
// is usually played.
var genreBeats = map[string][]drumBeat{
	"house": {
		{4, 0.08, []drumRow{{gmKick, "X...X...X...X..."}, {gmClap, "....X.......X..."}, {gmOpenHat, "..x...x...x...x."}, {gmHat, "x.o.x.o.x.o.x.og"}, {gmPerc, "...?..?....?..?."}}},
		{4, 0.12, []drumRow{{gmKick, "X...X...X...X..."}, {gmClap, "....X.......X..?"}, {gmHat, "xoxoxoxoxoxoxoxo"}, {gmOpenHat, "..x...x...x...x."}, {gmRim, "?..x..?...x..?.."}}},
	},
	"techno": {
		{4, 0, []drumRow{{gmKick, "X...X...X...X..."}, {gmHat, "..x...x...x...x."}, {gmRide, "o.o.o.o.o.o.o.o."}, {gmClap, "............x..."}, {gmPerc, "...x..?...x..?.."}}},
		{4, 0, []drumRow{{gmKick, "X...X...X...X..g"}, {gmHat, "oxoxoxoxoxoxoxox"}, {gmOpenHat, "..x...x...x...x."}, {gmTomLow, "......?..x....?."}}},
	},
	"trap": {
		{4, 0, []drumRow{{gmKick, "X.....x...x....."}, {gmSnare, "........X......."}, {gmHat, "x.x.x.x.x.xxx.x."}, {gmOpenHat, "..............?."}, {gmRim, "...?......?....."}}},
		{4, 0, []drumRow{{gmKick, "X......x..X..x.."}, {gmClap, "........X......."}, {gmHat, "xxx.x.x.xxxxx.xx"}, {gmPerc, "....?.......?..."}}},
		{4, 0, []drumRow{{gmKick, "X..x......x....."}, {gmSnare, "........X......?"}, {gmHat, "x.x.xxx.x.x.x.x."}, {gmOpenHat, "......x........."}}},
	},
	"boom-bap": {
		{4, 0.24, []drumRow{{gmKick, "X......x..X....."}, {gmSnare, "....X.......X..g"}, {gmHat, "x.x.x.x.x.x.x.x."}, {gmOpenHat, "..............?."}}},
		{4, 0.28, []drumRow{{gmKick, "X.x....x.X......"}, {gmSnare, "....X..g....X..."}, {gmHat, "x.xox.x.x.xox.x."}}},
	},
	"dnb": {
		{4, 0, []drumRow{{gmKick, "X.........x....."}, {gmSnare, "....X..g.g..X..g"}, {gmHat, "x.x.x.x.x.x.x.x."}, {gmRide, "o...o...o...o..."}}},
		{4, 0, []drumRow{{gmKick, "X.x.......x..?.."}, {gmSnare, "....X..g.g.gX..."}, {gmHat, "xoxoxoxoxoxoxoxo"}}},
	},
	"rock": {
		{4, 0, []drumRow{{gmKick, "X.......x.x....."}, {gmSnare, "....X.......X..."}, {gmHat, "x.o.x.o.x.o.x.o."}}},
		{4, 0, []drumRow{{gmKick, "X.....x.x......."}, {gmSnare, "....X.......X..."}, {gmRide, "x.o.x.o.x.o.x.o."}, {gmHat, "....o.......o..."}}},
		{4, 0, []drumRow{{gmKick, "X..x....X.x....."}, {gmSnare, "....X..g....X..."}, {gmOpenHat, "x...x...x...x..."}}},
	},
	"reggaeton": {
		{4, 0, []drumRow{{gmKick, "X...X...X...X..."}, {gmSnare, "...x..x....x..x."}, {gmHat, "x.x.x.x.x.x.x.x."}, {gmPerc, "..?...?...?...?."}}},
		{4, 0, []drumRow{{gmKick, "X...x...X...x..."}, {gmRim, "...x..x....x..x."}, {gmClap, "......x.......x."}, {gmHat, "o.x.o.x.o.x.o.x."}}},
	},
	"afrobeat": {
		{4, 0.1, []drumRow{{gmKick, "X..x....x..x..?."}, {gmSnare, "....g..x....x..g"}, {gmHat, "x.xxx.xxx.xxx.xx"}, {gmRim, "..x..x...x..x..."}, {gmPerc, "x..x..x...x.x..."}}},
		{4, 0.08, []drumRow{{gmKick, "X.....x...x....."}, {gmRim, "...x..x....x.x.."}, {gmHat, "x.x.x.x.x.x.x.x."}, {gmPerc, "..xx..x...xx..x."}, {gmBell, "x..x..x...x.x..."}}},
	},
	"lo-fi": {
		{4, 0.3, []drumRow{{gmKick, "X......x..x....."}, {gmSnare, "....x.......x..."}, {gmHat, "o.o.o.o.o.o.o.og"}, {gmRim, "...........?...."}}},
		{4, 0.26, []drumRow{{gmKick, "X..x....x......."}, {gmRim, "....X.......X..."}, {gmHat, "o.x.o.x.o.x.o.x."}}},
	},
	"funk": {
		{4, 0.1, []drumRow{{gmKick, "X.x....x..x..x.."}, {gmSnare, "....X..g.g..X..g"}, {gmHat, "xoxoxoxoxoxoxoxo"}, {gmOpenHat, ".............?.."}}},
		{4, 0.06, []drumRow{{gmKick, "X.x...x...x....."}, {gmSnare, "....X..g.gg.X..."}, {gmHat, "x.xxx.xxx.xxx.xx"}, {gmBell, "x...x...x...x..."}}},
	},
	"jazz": { // triplet grid
		{3, 0, []drumRow{{gmRide, "X..x.ox..x.o"}, {gmHat, "...x.....x.."}, {gmKick, "g..g..g..g.."}, {gmSnare, ".....?..g..?"}}},
		{3, 0, []drumRow{{gmRide, "x..X.ox..X.o"}, {gmHat, "...x.....x.."}, {gmSnare, "..?..g...?.."}, {gmKick, "o.....?....."}}},
	},
	"waltz": {
		{4, 0, []drumRow{{gmKick, "X..........."}, {gmSnare, "....x...x..."}, {gmHat, "x...o...o..."}}},
		{4, 0, []drumRow{{gmKick, "X.........?."}, {gmRim, "....x...x..."}, {gmRide, "x...x.o.x..."}}},
	},
	"disco": {
		{4, 0, []drumRow{{gmKick, "X...X...X...X..."}, {gmSnare, "....X.......X..."}, {gmHat, "x...x...x...x..."}, {gmOpenHat, "..x...x...x...x."}}},
	},
	"ballad": {
		{4, 0, []drumRow{{gmKick, "X.........x....."}, {gmSnare, "........X......."}, {gmHat, "x...o...x...o..."}, {gmRide, "..o...o...o...o."}}},
	},
	"synthwave": {
		{4, 0, []drumRow{{gmKick, "X...X...X...X..."}, {gmSnare, "....X.......X..."}, {gmHat, "x.x.x.x.x.x.x.x."}, {gmTomHigh, "..............?."}}},
		{4, 0, []drumRow{{gmKick, "X.....x.X......."}, {gmSnare, "....X.......X..."}, {gmHat, "xoxoxoxoxoxoxoxo"}}},
	},
}

var melodicStyles = []string{"melody", "hook", "counter-melody", "bass-root", "bass-octave", "bass-808", "bass-offbeat", "bass-walking", "bass-funk", "bass-reggaeton", "bass-eighths"}

func genreStyles() []string {
	var out []string
	for k := range genreBeats {
		out = append(out, k)
	}
	sort.Strings(out)
	return append(out, melodicStyles...)
}

func generateGenre(p *model.Project, cl *model.Clip, style string, bars int, seed uint64, root int) (int, bool) {
	r := dsp.NewRand(dsp.Hash(seed, hashName(style)))
	before := len(cl.Notes)
	at := 0.0
	type bar struct{ start, length float64 }
	var bs []bar
	for i := 0; i < bars; i++ {
		_, l := p.BarStart(cl.Start + at)
		bs = append(bs, bar{at, l})
		at += l
	}
	add := func(pitch int, start, length, vel float64) {
		if pitch >= 0 && pitch <= 127 && start >= 0 && start < at-1e-6 {
			cl.Notes = append(cl.Notes, &model.Note{ID: p.NewID("n"), Pitch: pitch, Start: r6(start), Length: r6(math.Max(0.03, length)), Velocity: r6(clampF(vel, 0.05, 1))})
		}
	}
	if beats := genreBeats[style]; beats != nil {
		beat := beats[int(r.Float()*float64(len(beats)))]
		for bi, b := range bs {
			steps := int(math.Round(b.length * beat.div))
			fill := bars >= 4 && bi%4 == 3 && beat.div == 4
			for _, row := range beat.rows {
				for i := 0; i < steps; i++ {
					ch := row.steps[i%len(row.steps)]
					v := 0.0
					switch ch {
					case 'X':
						v = 0.95
					case 'x':
						v = 0.8
					case 'o':
						v = 0.55
					case 'g':
						v = 0.28
					case '?':
						if r.Float() < 0.5 {
							v = 0.6
						}
					}
					late := steps - i
					if fill && late <= 4 && (row.note == gmSnare || row.note == gmHat) {
						v = 0 // the fill takes over the last beat
					}
					if v == 0 {
						continue
					}
					s := float64(i) / beat.div
					if i%2 == 1 && beat.div == 4 {
						s += beat.swing / beat.div
					}
					add(row.note, b.start+s, 0.9/beat.div, v+0.06*r.Bipolar())
				}
			}
			if fill {
				pick := [][2]int{{gmSnare, gmTomLow}, {gmTomHigh, gmTomLow}, {gmSnare, gmSnare}}[int(r.Float()*3)]
				for i := 0; i < 4; i++ {
					if i == 1 && r.Float() < 0.4 {
						continue
					}
					add(pick[i/2], b.start+b.length-1+float64(i)*0.25, 0.2, 0.6+0.1*float64(i))
				}
			}
			if bars >= 4 && bi%4 == 0 && (style == "rock" || style == "disco" || style == "synthwave" || style == "house") {
				add(gmCrash, b.start, 1, 0.7)
			}
		}
		finishClip(cl, at)
		return len(cl.Notes) - before, true
	}
	if !hasString(melodicStyles, style) {
		return 0, false
	}
	scale := model.Scales[p.Scale]
	if len(scale) == 0 || len(scale) == 12 {
		scale = model.Scales["minor"]
	}
	home := root - mod12(root-p.KeyRoot)
	deg := func(d int) int {
		o := int(math.Floor(float64(d) / float64(len(scale))))
		return home + 12*o + scale[d-o*len(scale)]
	}
	// chordAt gives the chord tones above the clip position, or the scale's own triad
	chordAt := func(b float64) (int, []int) {
		if ch := p.ChordAt(cl.Start + b); ch != nil {
			pc := ch.Root
			if ch.Bass != nil {
				pc = *ch.Bass
			}
			return pc, model.ChordTypes[ch.Type]
		}
		return p.KeyRoot, []int{0, mod12(deg(2) - home), 7}
	}
	low := func(b float64) (int, int) {
		pc, iv := chordAt(b)
		x := home - mod12(home-pc)
		if x < home-6 {
			x += 12
		}
		fifth := 7
		if len(iv) > 2 {
			fifth = iv[2]
		}
		return x, x + fifth
	}
	for bi, b := range bs {
		switch style {
		case "bass-root":
			for s := 0.0; s < b.length; s += 2 {
				x, _ := low(b.start + s)
				add(x, b.start+s, math.Min(1.8, b.length-s), 0.85)
			}
		case "bass-eighths":
			for s := 0.0; s < b.length-1e-6; s += 0.5 {
				x, f := low(b.start + s)
				if s >= b.length-0.5 && bi%2 == 1 && r.Float() < 0.6 {
					x = f
				}
				add(x, b.start+s, 0.42, 0.75+0.12*b2f(math.Mod(s, 1) == 0))
			}
		case "bass-octave":
			for s := 0.0; s < b.length-1e-6; s += 0.5 {
				x, _ := low(b.start + s)
				if math.Mod(s, 1) != 0 {
					x += 12
				}
				add(x, b.start+s, 0.35, 0.82)
			}
		case "bass-offbeat":
			for s := 0.5; s < b.length; s++ {
				x, _ := low(b.start + s)
				add(x, b.start+s, 0.38, 0.88)
				if r.Float() < 0.2 {
					add(x+12, b.start+s+0.25, 0.2, 0.6)
				}
			}
		case "bass-808":
			pat := []string{"x......x..x.....", "x.....x...x..x..", "x..x......x....."}[int(r.Float()*3)]
			var hits []int
			for i := 0; i < int(b.length*4); i++ {
				if pat[i%16] == 'x' {
					hits = append(hits, i)
				}
			}
			for k, i := range hits {
				end := b.length
				if k+1 < len(hits) {
					end = float64(hits[k+1]) / 4
				}
				s := float64(i) / 4
				x, f := low(b.start + s)
				if k == len(hits)-1 && r.Float() < 0.35 {
					x = f
				}
				add(x, b.start+s, (end-s)*0.95, 0.9)
				if k > 0 && r.Float() < 0.3 {
					cl.Notes[len(cl.Notes)-1].Slide = true
				}
			}
		case "bass-walking":
			n := int(b.length)
			for i := 0; i < n; i++ {
				at := b.start + float64(i)
				x, f := low(at)
				_, iv := chordAt(at)
				line := []int{x, x + iv[1], f, x + 12}
				pitch := line[i%4]
				if i%4 == 1 && r.Float() < 0.4 {
					pitch = x + 2
				}
				if i == n-1 {
					nx, _ := low(at + 1)
					pitch = nx - 1 // lead into the next bar
					if r.Float() < 0.5 {
						pitch = nx + 1
					}
				}
				add(pitch, at, 0.9, 0.78+0.05*r.Bipolar())
			}
		case "bass-funk":
			pat := []string{"X..xo.x...X.x.o.", "X.o...xX..x..x.."}[int(r.Float()*2)]
			for i := 0; i < int(b.length*4); i++ {
				ch := pat[i%16]
				if ch == '.' {
					continue
				}
				s := float64(i) / 4
				x, f := low(b.start + s)
				v := 0.8
				switch {
				case ch == 'X':
					v = 0.95
				case ch == 'o':
					x, v = x+12, 0.6
				case r.Float() < 0.3:
					x = f
				}
				add(x, b.start+s, 0.2, v)
			}
		case "bass-reggaeton":
			for _, s := range []float64{0, 0.75, 1.5, 2, 2.75, 3.5} {
				if s < b.length {
					x, f := low(b.start + s)
					if s == 3.5 {
						x = f
					}
					add(x, b.start+s, 0.45, 0.85)
				}
			}
		}
	}
	if style == "melody" || style == "hook" || style == "counter-melody" {
		up := home + 24
		var pool []int
		for d := -len(scale); d <= 2*len(scale); d++ {
			pool = append(pool, deg(d)+24)
		}
		near := func(x int) int {
			best := 0
			for i := range pool {
				if math.Abs(float64(pool[i]-x)) < math.Abs(float64(pool[best]-x)) {
					best = i
				}
			}
			return best
		}
		rhythms := map[string][][]float64{
			"melody":         {{0, 1, 1.5, 2, 3}, {0, 0.5, 1, 2, 2.5, 3}, {0, 1.5, 2, 3.5}, {0.5, 1, 1.5, 2.5, 3}},
			"hook":           {{0, 0.5, 0.75, 1.5, 2, 3}, {0, 0.75, 1.5, 2, 2.75, 3.5}, {0, 0.25, 0.5, 1.5, 2, 2.5}},
			"counter-melody": {{1, 3}, {0.5, 2.5}, {1.5, 2, 3.5}},
		}[style]
		// a phrase is built from a motif: A, A varied, B, A
		motif := [][]float64{rhythms[int(r.Float()*float64(len(rhythms)))], rhythms[int(r.Float()*float64(len(rhythms)))]}
		var moves [2][]int
		for m := range moves {
			for range motif[m] {
				moves[m] = append(moves[m], int(r.Float()*5)-2)
			}
		}
		pos := near(up)
		for bi, b := range bs {
			m := 0
			if bi%4 == 2 {
				m = 1
			}
			starts := motif[m]
			for i, s := range starts {
				if s >= b.length {
					break
				}
				mv := moves[m][i]
				if bi%4 == 1 && i >= len(starts)-2 {
					mv = int(r.Float()*5) - 2
				}
				pos = min(max(3, pos+mv), len(pool)-4)
				pitch := pool[pos]
				if math.Mod(s, 1) == 0 || i == len(starts)-1 {
					pc, iv := chordAt(b.start + s)
					pitch = nearestTone(pitch, pc, iv)
				}
				if bi == len(bs)-1 && i == len(starts)-1 {
					pc, _ := chordAt(b.start + s)
					pitch = nearestTone(pitch, pc, []int{0})
				}
				pitch = model.SnapToScale(pitch, p.KeyRoot, p.Scale)
				end := b.length
				if i+1 < len(starts) {
					end = math.Min(end, starts[i+1])
				}
				v := 0.72
				if math.Mod(s, 1) == 0 {
					v = 0.85
				}
				add(pitch, b.start+s, (end-s)*0.92, v+0.06*r.Bipolar())
				pos = near(pitch)
			}
		}
	}
	finishClip(cl, at)
	return len(cl.Notes) - before, true
}

func nearestTone(pitch, root int, iv []int) int {
	for d := 0; d <= 6; d++ {
		for _, x := range []int{pitch - d, pitch + d} {
			for _, i := range iv {
				if mod12(x-root) == mod12(i) {
					return x
				}
			}
		}
	}
	return pitch
}

func finishClip(cl *model.Clip, length float64) {
	if length > cl.Length {
		cl.Length = r6(length)
	}
	cl.SortNotes()
}

func hashName(s string) uint64 {
	h := uint64(1469598103934665603)
	for i := 0; i < len(s); i++ {
		h = (h ^ uint64(s[i])) * 1099511628211
	}
	return h
}

func init() {
	Register(&Command{Name: "step.set", Group: "pattern", Summary: "Set one step of a step sequencer row: on or off, level, chance, ratchet, micro-timing, slide", Mutates: true,
		Example: "noisemachine step set --clip c1 --pitch 42 --step 6 --ratchet 3 --chance 0.5",
		Params: []Param{req(pID("clip", "MIDI clip")), req(pPitch("pitch", "Drum note or pitch of the row")), req(pInt("step", "Step number from 0", 0, 4095)), def(pNum("grid", "Step length in beats", 0.03125, 4), 0.25),
			pBool("on", "Turn the step on or off (default: on)"), pNum("velocity", "Level", 0.01, 1), pNum("chance", "Chance to play each time round", 0, 1), pInt("ratchet", "Repeats inside the step", 0, 32), pNum("micro", "Early or late, as a share of the step", -0.5, 0.5),
			pBool("slide", "Glide from the previous note"), pNum("gate", "Length as a share of the step", 0.05, 64)},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			a, g := c.Args, c.Args.Float("grid")
			at := float64(a.Int("step")) * g
			var n *model.Note
			for i, x := range cl.Notes {
				if x.Pitch == a.Int("pitch") && x.Start >= at-g/2 && x.Start < at+g/2 {
					if a.Has("on") && !a.Bool("on") {
						cl.Notes = removeAt(cl.Notes, i)
						return map[string]any{"removed": x.ID}, nil
					}
					n = x
					break
				}
			}
			if a.Has("on") && !a.Bool("on") {
				return map[string]any{"removed": nil}, nil
			}
			if n == nil {
				if at >= cl.Length {
					return nil, Errf("invalid", "step %d is past the end of the clip", a.Int("step")).WithParam("step")
				}
				n = &model.Note{ID: c.P.NewID("n"), Pitch: a.Int("pitch"), Start: r6(at), Length: r6(g * 0.9), Velocity: 0.8}
				cl.Notes = append(cl.Notes, n)
			}
			if a.Has("velocity") {
				n.Velocity = a.Float("velocity")
			}
			if a.Has("chance") {
				n.Chance = nil
				if v := a.Float("chance"); v < 1 {
					n.Chance = &v
				}
			}
			if a.Has("ratchet") {
				n.Ratchet = a.Int("ratchet")
				if n.Ratchet == 1 {
					n.Ratchet = 0
				}
			}
			if a.Has("micro") {
				n.Micro = r6(a.Float("micro") * g)
			}
			if a.Has("slide") {
				n.Slide = a.Bool("slide")
			}
			if a.Has("gate") {
				n.Length = r6(a.Float("gate") * g)
			}
			cl.SortNotes()
			return noteSummary(n), nil
		}})
	Register(&Command{Name: "pattern.row-length", Summary: "Loop one row of a pattern at its own length (polymeter); 0 follows the clip again", Mutates: true,
		Example: "noisemachine pattern row-length --clip c1 --pitch 42 --length 1.75",
		Params:  []Param{req(pID("clip", "MIDI clip")), req(pPitch("pitch", "Row")), req(pNum("length", "Loop length in beats", 0, 1024))},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			k, l := strconv.Itoa(c.Args.Int("pitch")), r6(c.Args.Float("length"))
			switch {
			case l == 0:
				delete(cl.PolyRows, k)
			case l < 0.0625:
				return nil, Errf("invalid", "the shortest loop is 0.0625 beats").WithParam("length")
			default:
				if cl.PolyRows == nil {
					cl.PolyRows = map[string]float64{}
				}
				cl.PolyRows[k] = l
			}
			return map[string]any{"clip": cl.ID, "rows": cl.PolyRows}, nil
		}})
}
