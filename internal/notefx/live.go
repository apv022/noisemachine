package notefx

import (
	"math"

	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

// Event is one note on or off, Frame frames into the block it came from.
type Event struct {
	Frame int
	On    bool
	ID    int // pass to the instrument; always negative
	Pitch int
	Vel   float64
	Cents float64
	Slide bool
}

// Live runs a track's note effects on notes played now, so a held chord
// arpeggiates in real time. It belongs to the audio goroutine and does not
// allocate after NewLive. Call it once per block:
//
//	l.SetTransport(beat, bpm, playing)
//	l.NoteOn(id, pitch, vel) // since the last block
//	for _, e := range l.Process(n) { ... }
type Live struct {
	p      *model.Project
	fs     float64
	stages []stage
	queues []queue // queues[i] feeds stage i; the last one is the output
	now    int64
	clock  float64 // beats since the start, never jumps
	songAt float64 // song beat minus clock, valid while playing
	bpm    float64
	play   bool
	nextID int
	due    []lev
	out    []Event
}

type lev struct {
	at    int64
	on    bool
	id    int
	pitch int
	vel   float64
	cents float64
	slide bool
}

const queueSize = 1024

type queue struct {
	n  int
	ev [queueSize]lev
}

func (q *queue) push(e lev) {
	// keep room so a note off always fits
	if q.n >= queueSize || e.on && q.n >= queueSize*3/4 {
		return
	}
	q.ev[q.n] = e
	q.n++
}

type stage interface {
	run(l *Live, to int64, in []lev, out *queue)
	// flush ends everything the stage started.
	flush(l *Live, out *queue)
}

// NewLive prepares the live chain of a track at an engine rate.
func NewLive(p *model.Project, t *model.Track, fs float64) *Live {
	l := &Live{p: p, fs: fs, bpm: p.Tempo, nextID: -1 << 24, due: make([]lev, 0, queueSize), out: make([]Event, 0, queueSize)}
	for _, e := range t.NoteFX {
		if e.Bypass || offline[e.Type] == nil {
			continue
		}
		f := &effect{e: e, set: read(e), seed: dsp.Hash(uint64(p.Seed), str(e.ID))}
		f.seed = dsp.Hash(f.seed, uint64(f.set["seed"]))
		var s stage
		switch e.Type {
		case "arp":
			s = &arpStage{arp: newArp(f)}
		case "ratchet", "euclid":
			s = &gateStage{f: f, euclid: e.Type == "euclid", rng: dsp.NewRand(f.seed)}
		case "length":
			s = &lengthStage{f: f}
		case "glide":
			s = &glideStage{f: f}
		default:
			s = &mapStage{f: f, rng: dsp.NewRand(f.seed)}
		}
		l.stages = append(l.stages, s)
	}
	l.queues = make([]queue, len(l.stages)+1)
	return l
}

// Active reports whether the track has any note effect to run.
func (l *Live) Active() bool { return len(l.stages) > 0 }

// SetTransport gives the song position at the start of the next block.
func (l *Live) SetTransport(beat, bpm float64, playing bool) {
	if bpm > 0 {
		l.bpm = bpm
	}
	l.play = playing
	if playing {
		l.songAt = beat - l.clock
	}
}

// NoteOn adds a played note at the start of the next block.
func (l *Live) NoteOn(id, pitch int, vel float64) {
	l.queues[0].push(lev{at: l.now, on: true, id: id, pitch: pitch, vel: vel})
}

// NoteOff releases a played note.
func (l *Live) NoteOff(id int) { l.queues[0].push(lev{at: l.now, id: id}) }

// AllOff releases everything, including latched and scheduled notes.
func (l *Live) AllOff() {
	for i, s := range l.stages {
		l.queues[i].n = 0
		s.flush(l, &l.queues[i+1])
	}
	q := &l.queues[len(l.stages)]
	k := 0
	for _, e := range q.ev[:q.n] {
		if !e.on {
			e.at = l.now
			q.ev[k] = e
			k++
		}
	}
	q.n = k
}

// Process advances n frames and returns the events that fall in them, in
// order. The slice is reused by the next call.
func (l *Live) Process(n int) []Event {
	to := l.now + int64(n)
	for i, s := range l.stages {
		s.run(l, to, l.take(&l.queues[i], to), &l.queues[i+1])
	}
	l.out = l.out[:0]
	for _, e := range l.take(&l.queues[len(l.stages)], to) {
		if e.on && (e.pitch < 0 || e.pitch > 127 || e.vel <= 0) {
			continue
		}
		l.out = append(l.out, Event{Frame: int(max(0, e.at-l.now)), On: e.on, ID: e.id, Pitch: e.pitch, Vel: math.Min(1, e.vel), Cents: e.cents, Slide: e.slide})
	}
	l.now = to
	l.clock += l.beatsIn(int64(n))
	return l.out
}

// take removes the events before frame to, sorted by time with offs first.
func (l *Live) take(q *queue, to int64) []lev {
	l.due = l.due[:0]
	k := 0
	for _, e := range q.ev[:q.n] {
		if e.at >= to {
			q.ev[k] = e
			k++
			continue
		}
		j := len(l.due)
		l.due = append(l.due, e)
		for j > 0 && (l.due[j-1].at > e.at || l.due[j-1].at == e.at && l.due[j-1].on && !e.on && l.due[j-1].id != e.id) {
			l.due[j] = l.due[j-1]
			j--
		}
		l.due[j] = e
	}
	q.n = k
	return l.due
}

func (l *Live) beatsIn(frames int64) float64 { return float64(frames) / l.fs * l.bpm / 60 }
func (l *Live) frames(beats float64) int64   { return int64(math.Round(beats * 60 / l.bpm * l.fs)) }
func (l *Live) ms(x float64) int64           { return int64(x / 1000 * l.fs) }

// clockAt is the running beat clock at a frame of this block.
func (l *Live) clockAt(at int64) float64 { return l.clock + l.beatsIn(at-l.now) }

func (l *Live) frameAt(clock float64) int64 { return l.now + l.frames(clock-l.clock) }

// song is the song beat for a clock value; stopped, the clock stands in.
func (l *Live) song(clock float64) float64 {
	if l.play {
		return clock + l.songAt
	}
	return clock
}

func (l *Live) id() int { l.nextID--; return l.nextID }

// voices maps a played note to the notes made from it.
type voices struct {
	n int
	v [512]voice
}

type voice struct {
	in, out int
	delay   int64
}

func (t *voices) add(in, out int, delay int64) bool {
	if t.n == len(t.v) {
		return false
	}
	t.v[t.n] = voice{in, out, delay}
	t.n++
	return true
}

// end sends the offs of every note made from in.
func (t *voices) end(in int, at int64, out *queue) {
	k := 0
	for _, v := range t.v[:t.n] {
		if v.in == in {
			out.push(lev{at: at + v.delay, id: v.out})
			continue
		}
		t.v[k] = v
		k++
	}
	t.n = k
}

func (t *voices) endAll(at int64, out *queue) {
	for _, v := range t.v[:t.n] {
		out.push(lev{at: at, id: v.out})
	}
	t.n = 0
}

// mapStage covers effects where each note becomes zero or more others.
type mapStage struct {
	f     *effect
	rng   *dsp.Rand
	v     voices
	walk  float64
	first int64 // strum: start and size of the chord being played
	count int
	group int
}

func (s *mapStage) flush(l *Live, out *queue) { s.v.endAll(l.now, out) }

func (s *mapStage) run(l *Live, to int64, in []lev, out *queue) {
	f := s.f
	for _, e := range in {
		if !e.on {
			s.v.end(e.id, e.at, out)
			continue
		}
		emit := func(pitch int, vel float64, delay int64) {
			if pitch < 0 || pitch > 127 || vel <= 0 {
				return
			}
			x := e
			x.pitch, x.vel, x.at, x.id = pitch, vel, e.at+delay, l.id()
			if s.v.add(e.id, x.id, delay) {
				out.push(x)
			}
		}
		switch f.e.Type {
		case "chord":
			var buf [maxChord]int
			step := l.ms(f.num("spread"))
			for i, p := range buf[:chordFor(f, l.p, e.pitch, &buf)] {
				v := e.vel
				if p != e.pitch {
					v *= f.num("level")
				}
				emit(p, v, int64(i)*step)
			}
		case "scale":
			if p, ok := scalePitch(f, l.p, e.pitch); ok {
				emit(p, e.vel, 0)
			}
		case "transpose":
			e.cents += f.num("cents")
			emit(transposed(f, l.p, e.pitch), e.vel, 0)
		case "octave":
			for o := -f.int("down"); o <= f.int("up"); o++ {
				v := e.vel
				if o != 0 {
					v *= f.num("level")
				}
				emit(e.pitch+12*o, v, 0)
			}
		case "echo":
			emit(e.pitch, e.vel, 0)
			for r := 1; r <= f.int("repeats"); r++ {
				p, v := echoed(f, l.p, e.pitch, e.vel, r)
				if v >= 0.02 {
					emit(p, v, l.frames(float64(r)*f.rate("rate")))
				}
			}
		case "velocity":
			emit(e.pitch, shapeVelocity(f, e.vel, s.rng), 0)
		case "randomize":
			if s.rng.Float() < f.num("chance") {
				d := math.Abs(s.rng.Bipolar()) * f.num("timing")
				emit(randomPitch(f, l.p, e.pitch, s.rng), e.vel, l.frames(d))
			}
		case "humanize": // played notes can only be moved later
			x := human(f, s.rng, &s.walk)
			emit(e.pitch, math.Max(0.02, e.vel+x.vel), l.ms(math.Max(0, x.ms)))
		case "strum":
			if s.count == 0 || e.at-s.first > l.ms(f.num("window")) {
				s.first, s.count = e.at, 0
				s.group++
			}
			d := s.first + int64(s.count)*l.ms(f.num("time")) - e.at
			emit(e.pitch, strumLevel(f, e.vel, min(s.count, 5), 6), max(0, d))
			s.count++
		case "follow-chords":
			if p, ok := follow(f, l.p, e.pitch, l.song(l.clockAt(e.at))); ok {
				emit(p, e.vel, 0)
			}
		default:
			emit(e.pitch, e.vel, 0)
		}
	}
}

type arpStage struct {
	arp     *arp
	k       int
	origin  float64 // clock beat of step 0
	running bool
}

func (s *arpStage) flush(l *Live, out *queue) {
	s.arp.clear()
	s.running = false
}

func (s *arpStage) run(l *Live, to int64, in []lev, out *queue) {
	a := s.arp
	for i := 0; ; i++ {
		limit := to
		if i < len(in) {
			limit = in[i].at
		}
		for s.running {
			c := s.origin + a.stepAt(s.k)
			at := l.frameAt(c)
			if at >= limit {
				break
			}
			if a.empty() {
				s.running = false
				break
			}
			at = max(at, l.now)
			var picks [maxHeld]pick
			for _, x := range picks[:a.step(s.k, l.song(c), &picks)] {
				id := l.id()
				out.push(lev{at: at, on: true, id: id, pitch: x.pitch, vel: x.vel, cents: x.cents})
				out.push(lev{at: at + max(1, l.frames(a.rate*a.gate)), id: id})
			}
			s.k++
		}
		if i >= len(in) {
			return
		}
		e := in[i]
		if !e.on {
			a.release(e.id)
			continue
		}
		if !s.running {
			a.restart()
			s.k, s.running = 0, true
			s.origin = l.clockAt(e.at)
			if a.grid && l.play {
				b := l.song(s.origin)
				s.origin += math.Ceil(b/a.rate-0.02)*a.rate - b
			}
		}
		a.press(e.id, e.pitch, e.vel, e.cents)
	}
}

// gateStage retriggers held notes: ratchets from each note's start, euclid on
// the shared step grid.
type gateStage struct {
	f      *effect
	euclid bool
	rng    *dsp.Rand
	seen   int
	n      int
	held   [maxHeld]gated
	v      voices
}

type gated struct {
	e    lev
	from float64
	k    int
}

func (s *gateStage) flush(l *Live, out *queue) { s.n = 0; s.v.endAll(l.now, out) }

func (s *gateStage) run(l *Live, to int64, in []lev, out *queue) {
	for i := 0; ; i++ {
		limit := to
		if i < len(in) {
			limit = in[i].at
		}
		s.fire(l, limit, out)
		if i >= len(in) {
			return
		}
		e := in[i]
		if !e.on {
			s.v.end(e.id, e.at, out)
			for j := 0; j < s.n; j++ {
				if s.held[j].e.id == e.id {
					copy(s.held[j:s.n-1], s.held[j+1:s.n])
					s.n--
					break
				}
			}
			continue
		}
		s.seen++
		if !s.euclid && ((s.seen-1)%s.f.int("every") != 0 || s.rng.Float() >= s.f.num("chance")) {
			id := l.id()
			if s.v.add(e.id, id, 0) {
				x := e
				x.id = id
				out.push(x)
			}
			continue
		}
		if s.n == maxHeld {
			continue
		}
		g := gated{e: e, from: l.clockAt(e.at)}
		if s.euclid {
			rate := s.f.rate("rate")
			b := l.song(g.from)
			g.k = int(math.Ceil(b/rate - 0.25))
			g.from -= b // step k falls at from + k*rate
		}
		s.held[s.n] = g
		s.n++
	}
}

func (s *gateStage) fire(l *Live, limit int64, out *queue) {
	rate := s.f.rate("rate")
	for j := 0; j < s.n; j++ {
		g := &s.held[j]
		for {
			at := l.frameAt(g.from + float64(g.k)*rate)
			if at >= limit {
				break
			}
			at = max(at, l.now)
			v := g.e.vel
			if s.euclid {
				v *= euclidLevel(s.f, g.k)
			} else if r := s.f.num("ramp"); r != 0 {
				v = rampLevel(r, v, min(g.k, 7), 8)
			}
			g.k++
			if v <= 0 {
				continue
			}
			id := l.id()
			x := g.e
			x.at, x.id, x.vel = at, id, v
			out.push(x)
			out.push(lev{at: at + max(1, l.frames(rate*s.f.num("gate"))), id: id})
		}
	}
}

// lengthStage ends notes on its own schedule. Multiplying needs the played
// length, so live it only applies the limits.
type lengthStage struct {
	f *effect
	v voices
}

func (s *lengthStage) flush(l *Live, out *queue) { s.v.endAll(l.now, out) }

func (s *lengthStage) run(l *Live, to int64, in []lev, out *queue) {
	for _, e := range in {
		if !e.on {
			s.v.end(e.id, e.at, out)
			continue
		}
		x := e
		x.id = l.id()
		out.push(x)
		if s.f.int("mode") == 0 {
			out.push(lev{at: e.at + max(1, l.frames(s.f.rate("rate"))), id: x.id})
			continue
		}
		s.v.add(e.id, x.id, 0)
		if m := s.f.num("max"); m < 64 {
			out.push(lev{at: e.at + max(1, l.frames(m)), id: x.id})
		}
	}
}

// glideStage holds each note until the next one starts.
type glideStage struct {
	f    *effect
	n    int
	held [maxHeld]glided
	last int64
	any  bool
}

type glided struct {
	in, out  int
	at       int64
	released bool
	end      int64 // when a released note gives up waiting
}

func (s *glideStage) flush(l *Live, out *queue) {
	for _, h := range s.held[:s.n] {
		out.push(lev{at: l.now, id: h.out})
	}
	s.n, s.any = 0, false
}

func (s *glideStage) run(l *Live, to int64, in []lev, out *queue) {
	gap := l.frames(s.f.num("gap"))
	expire := func(limit int64) {
		k := 0
		for _, h := range s.held[:s.n] {
			if h.released && h.end < limit {
				out.push(lev{at: max(h.end, l.now), id: h.out})
				continue
			}
			s.held[k] = h
			k++
		}
		s.n = k
	}
	chord := l.ms(25)
	for _, e := range in {
		expire(e.at)
		if !e.on {
			for i := range s.held[:s.n] {
				h := &s.held[i]
				if h.in == e.id && !h.released {
					h.released, h.end = true, e.at
					if s.f.on("legato") {
						h.end += gap
					}
					break
				}
			}
			continue
		}
		x := e
		x.id = l.id()
		k := 0
		for _, h := range s.held[:s.n] {
			if e.at-h.at > chord && h.released {
				out.push(lev{at: e.at + l.frames(s.f.num("overlap")), id: h.out})
				x.slide = x.slide || s.f.on("slide")
				continue
			}
			x.slide = x.slide || e.at-h.at > chord && s.f.on("slide")
			s.held[k] = h
			k++
		}
		s.n = k
		if s.n < maxHeld {
			s.held[s.n] = glided{in: e.id, out: x.id, at: e.at}
			s.n++
			out.push(x)
		}
	}
	expire(to)
}
