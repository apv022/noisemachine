// Package notefx runs note effects: arpeggiator, chords, echo, feel and the
// rest. The offline side rewrites a track's expanded notes; Live does the same
// for notes played right now. Both use the same pitch and step rules.
package notefx

import (
	"math"
	"sort"
	"strconv"

	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/render"
)

func init() { render.NoteFX = Apply }

// Apply runs every note effect of a track over its notes, in chain order.
func Apply(p *model.Project, t *model.Track, notes []render.NoteEvent) []render.NoteEvent {
	c := &song{p: p, t: t, tm: p.TempoMap()}
	for _, e := range t.NoteFX {
		f := offline[e.Type]
		if e.Bypass || f == nil {
			continue
		}
		sort.SliceStable(notes, func(i, j int) bool { return notes[i].StartBeat < notes[j].StartBeat })
		fx := &effect{e: e, set: read(e), seed: dsp.Hash(uint64(p.Seed), str(e.ID))}
		fx.seed = dsp.Hash(fx.seed, uint64(fx.set["seed"]))
		notes = f(c, fx, notes)
	}
	out := notes[:0]
	for _, n := range notes {
		if n.Pitch < 0 || n.Pitch > 127 || n.Velocity <= 0 {
			continue
		}
		n.StartBeat = math.Max(0, n.StartBeat)
		n.EndBeat = math.Max(n.EndBeat, n.StartBeat+0.005)
		n.Velocity = math.Min(1, n.Velocity)
		out = append(out, n)
	}
	return out
}

type song struct {
	p  *model.Project
	t  *model.Track
	tm *model.TempoMap
}

func (c *song) beats(at, ms float64) float64 { return ms / 60000 * c.tm.BPM(at) }

type effect struct {
	e    *model.Effect
	set  dsp.Params
	seed uint64
}

func read(e *model.Effect) dsp.Params {
	k, _ := catalog.NoteEffect(e.Type)
	ps := dsp.Params(k.Defaults())
	for n, v := range e.Params {
		ps[n] = v
	}
	return ps
}

func (f *effect) num(name string) float64 { return f.set[name] }
func (f *effect) int(name string) int     { return int(f.set[name]) }
func (f *effect) on(name string) bool     { return f.set[name] >= 0.5 }
func (f *effect) rate(name string) float64 {
	return catalog.Rates[min(max(0, int(f.set[name])), len(catalog.Rates)-1)].Beats
}

// rng gives the same numbers for the same note on every render.
func (f *effect) rng(n *render.NoteEvent) *dsp.Rand {
	return dsp.NewRand(dsp.Hash(f.seed, str(n.Clip), str(n.Note), uint64(math.Round(n.StartBeat*960))))
}

func str(s string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(s); i++ {
		h = (h ^ uint64(s[i])) * 1099511628211
	}
	return h
}

// child is a note made from n; tag keeps its id apart from its siblings.
func child(n render.NoteEvent, f *effect, tag int) render.NoteEvent {
	n.Note = n.Note + "~" + f.e.ID + "." + strconv.Itoa(tag)
	return n
}

type transform func(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent

var offline = map[string]transform{
	"arp": arpNotes, "chord": chordNotes, "scale": scaleNotes, "transpose": transposeNotes, "echo": echoNotes,
	"velocity": velocityNotes, "randomize": randomNotes, "humanize": humanNotes, "strum": strumNotes, "glide": glideNotes,
	"length": lengthNotes, "follow-chords": followNotes, "ratchet": ratchetNotes, "euclid": euclidNotes, "octave": octaveNotes,
}

func arpNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	type ev struct {
		beat float64
		on   bool
		i    int
	}
	var evs []ev
	for i, n := range in {
		evs = append(evs, ev{n.StartBeat, true, i}, ev{n.EndBeat, false, i})
	}
	sort.SliceStable(evs, func(i, j int) bool {
		if evs[i].beat != evs[j].beat {
			return evs[i].beat < evs[j].beat
		}
		return !evs[i].on && evs[j].on
	})
	ends := map[string]float64{}
	for _, cl := range c.t.Clips {
		ends[cl.ID] = cl.End()
	}
	a := newArp(f)
	var out []render.NoteEvent
	const early = 0.02 // notes a hair late still join the step
	at := 0
	src := map[int]render.NoteEvent{}
	limit := 0.0
	serial := 0
	for at < len(evs) {
		origin := evs[at].beat
		if !evs[at].on { // an off left over from a finished phrase
			a.release(evs[at].i)
			at++
			continue
		}
		a.restart()
		if a.grid {
			origin = math.Ceil(origin/a.rate-early) * a.rate
		}
		for k := 0; ; k++ {
			b := origin + a.stepAt(k)
			for at < len(evs) && (evs[at].beat <= b+1e-9 || evs[at].on && evs[at].beat <= b+early) {
				e := evs[at]
				at++
				if e.on {
					n := in[e.i]
					if a.press(e.i, n.Pitch, n.Velocity, n.Cents) {
						clear(src)
						limit = 0
					}
					src[e.i] = n
					limit = math.Max(limit, ends[n.Clip])
				} else {
					a.release(e.i)
				}
			}
			if a.empty() || a.latch && a.down == 0 && b >= limit-1e-9 {
				a.clear()
				break
			}
			var picks [maxHeld]pick
			for _, x := range picks[:a.step(k, b, &picks)] {
				n := child(src[x.id], f, serial)
				serial++
				n.Pitch, n.Velocity = x.pitch, x.vel
				n.StartBeat, n.EndBeat = b, b+a.rate*a.gate
				out = append(out, n)
			}
		}
	}
	return out
}

func chordNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	var out []render.NoteEvent
	var buf [maxChord]int
	for _, n := range in {
		step := c.beats(n.StartBeat, f.num("spread"))
		for i, pitch := range buf[:chordFor(f, c.p, n.Pitch, &buf)] {
			x := child(n, f, i)
			x.Pitch = pitch
			if pitch != n.Pitch {
				x.Velocity *= f.num("level")
			}
			x.StartBeat = math.Min(n.StartBeat+float64(i)*step, n.EndBeat-0.01)
			out = append(out, x)
		}
	}
	return out
}

func scaleNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	out := in[:0]
	for _, n := range in {
		var ok bool
		if n.Pitch, ok = scalePitch(f, c.p, n.Pitch); ok {
			out = append(out, n)
		}
	}
	return out
}

func transposeNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	for i := range in {
		in[i].Pitch = transposed(f, c.p, in[i].Pitch)
		in[i].Cents += f.num("cents")
	}
	return in
}

func echoNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	out := append([]render.NoteEvent{}, in...)
	for _, n := range in {
		for r := 1; r <= f.int("repeats"); r++ {
			x := child(n, f, r)
			d := float64(r) * f.rate("rate")
			x.StartBeat += d
			x.EndBeat += d
			x.Pitch, x.Velocity = echoed(f, c.p, n.Pitch, n.Velocity, r)
			if x.Velocity < 0.02 {
				break
			}
			out = append(out, x)
		}
	}
	return out
}

func velocityNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	for i := range in {
		in[i].Velocity = shapeVelocity(f, in[i].Velocity, f.rng(&in[i]))
	}
	return in
}

func randomNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	out := in[:0]
	for _, n := range in {
		r := f.rng(&n)
		if r.Float() >= f.num("chance") {
			continue
		}
		d := r.Bipolar() * f.num("timing")
		n.Pitch = randomPitch(f, c.p, n.Pitch, r)
		length := n.EndBeat - n.StartBeat
		n.StartBeat = math.Max(0, n.StartBeat+d)
		n.EndBeat = n.StartBeat + length
		out = append(out, n)
	}
	return out
}

func humanNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	walk := 0.0
	for i := range in {
		n := &in[i]
		r := f.rng(n)
		x := human(f, r, &walk)
		length := (n.EndBeat - n.StartBeat) * (1 + x.length)
		n.StartBeat = math.Max(0, n.StartBeat+c.beats(n.StartBeat, x.ms))
		n.EndBeat = n.StartBeat + length
		n.Velocity = math.Max(0.02, n.Velocity+x.vel)
	}
	return in
}

func strumNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	for i, g := 0, 0; i < len(in); g++ {
		win := c.beats(in[i].StartBeat, f.num("window"))
		j := i + 1
		for j < len(in) && in[j].StartBeat-in[i].StartBeat <= win {
			j++
		}
		grp := in[i:j]
		up := f.int("way") == 1 || f.int("way") == 2 && g%2 == 1
		sort.SliceStable(grp, func(a, b int) bool {
			if up {
				return grp[a].Pitch > grp[b].Pitch
			}
			return grp[a].Pitch < grp[b].Pitch
		})
		start := grp[0].StartBeat
		for _, n := range grp {
			start = math.Min(start, n.StartBeat)
		}
		for k := range grp {
			at := start + float64(k)*c.beats(start, f.num("time"))
			grp[k].StartBeat = math.Min(at, math.Max(start, grp[k].EndBeat-0.02))
			grp[k].Velocity = strumLevel(f, grp[k].Velocity, k, len(grp))
		}
		i = j
	}
	return in
}

func glideNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	const same = 1e-3
	for i := 0; i < len(in); {
		j := i
		for j < len(in) && in[j].StartBeat-in[i].StartBeat < same {
			j++
		}
		if j == len(in) {
			break
		}
		next := in[j].StartBeat
		near := false
		for k := i; k < j; k++ {
			if next-in[k].EndBeat <= f.num("gap")+1e-9 {
				near = true
				if f.on("legato") {
					in[k].EndBeat = next + f.num("overlap")
				}
			}
		}
		if near && f.on("slide") {
			for k := j; k < len(in) && in[k].StartBeat-next < same; k++ {
				in[k].Slide = true
			}
		}
		i = j
	}
	return in
}

func lengthNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	for i := range in {
		in[i].EndBeat = in[i].StartBeat + noteLength(f, in[i].EndBeat-in[i].StartBeat)
	}
	return in
}

func followNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	var out []render.NoteEvent
	for _, n := range in {
		// a held note follows each chord it sounds through
		cuts := []float64{n.StartBeat}
		for _, ch := range c.p.Chords {
			for _, b := range []float64{ch.Start, ch.Start + ch.Length} {
				if b > n.StartBeat+0.05 && b < n.EndBeat-0.05 {
					cuts = append(cuts, b)
				}
			}
		}
		sort.Float64s(cuts)
		last := -1
		for i, b := range cuts {
			end := n.EndBeat
			if i+1 < len(cuts) {
				end = cuts[i+1]
			}
			if end-b < 1e-9 {
				continue
			}
			pitch, ok := follow(f, c.p, n.Pitch, b)
			if !ok {
				last = -1
				continue
			}
			if last == pitch {
				out[len(out)-1].EndBeat = end
				continue
			}
			x := child(n, f, i)
			x.Pitch, x.StartBeat, x.EndBeat = pitch, b, end
			out = append(out, x)
			last = pitch
		}
	}
	return out
}

func ratchetNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	var out []render.NoteEvent
	rate := f.rate("rate")
	for i, n := range in {
		count := int(math.Round((n.EndBeat - n.StartBeat) / rate))
		if count < 2 || i%f.int("every") != 0 || f.rng(&n).Float() >= f.num("chance") {
			out = append(out, n)
			continue
		}
		for k := 0; k < count; k++ {
			x := child(n, f, k)
			x.StartBeat += float64(k) * rate
			x.EndBeat = x.StartBeat + rate*f.num("gate")
			x.Velocity = rampLevel(f.num("ramp"), n.Velocity, k, count)
			out = append(out, x)
		}
	}
	return out
}

func euclidNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	var out []render.NoteEvent
	rate := f.rate("rate")
	for _, n := range in {
		// a note a little behind the grid still catches its step
		for k := int(math.Ceil(n.StartBeat/rate - 0.25)); float64(k)*rate < n.EndBeat-0.02; k++ {
			v := euclidLevel(f, k)
			if v <= 0 {
				continue
			}
			x := child(n, f, k)
			x.StartBeat = math.Max(n.StartBeat, float64(k)*rate)
			x.EndBeat = float64(k)*rate + rate*f.num("gate")
			x.Velocity *= v
			if x.EndBeat > x.StartBeat {
				out = append(out, x)
			}
		}
	}
	return out
}

func octaveNotes(c *song, f *effect, in []render.NoteEvent) []render.NoteEvent {
	out := append([]render.NoteEvent{}, in...)
	for _, n := range in {
		for o := -f.int("down"); o <= f.int("up"); o++ {
			if o == 0 {
				continue
			}
			x := child(n, f, o)
			x.Pitch += 12 * o
			x.Velocity *= f.num("level")
			out = append(out, x)
		}
	}
	return out
}
