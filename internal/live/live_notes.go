package live

import (
	"math"
	"sort"

	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/render"
)

// Kinds of live event.
const (
	evNoteOn = iota
	evNoteOff
	evCC
	evBend
	evPressure
	evPolyPressure
	evAllOff
)

// liveEvent is one key press, controller move or pad hit from any source.
type liveEvent struct {
	kind  int
	track string  // "" = every track that listens
	key   int     // key, or controller number
	val   float64 // velocity, controller 0-1, bend in semitones
	t     float64 // native.Now when it happened, 0 = now
	src   int     // tells equal keys of different sources apart
	at    int     // frame in the block
}

// noteLog is one event as recorded: k is the output frame in the ear then.
type noteLog struct {
	liveEvent
	k int64
}

type heldNote struct {
	track     string
	key, src  int
	id        int
	sustained bool
	fx        bool
}

type notePlayer struct {
	q       []liveEvent
	held    []heldNote
	targets []string
	focus   string
	pedal   map[string]bool
	fx      map[string]render.LiveNoteFX
	fxTrack []string
	fxRate  float64
	id      int
	fxID    map[int]int
	log     []noteLog // ring
	logN    int64
	startK  int64
	emitTo  string
	emitP   *player
	emit    func(render.LiveNote)
	last    float64 // clock at the start of the previous block
	now     float64
}

const logCap = 32768

func (n *notePlayer) init() {
	n.q = make([]liveEvent, 0, 1024)
	n.held = make([]heldNote, 0, 512)
	n.log = make([]noteLog, logCap)
	n.pedal = map[string]bool{}
	n.fxID = map[int]int{}
	n.emit = n.emitted
}

// setTargets follows the project: armed instrument tracks play live notes,
// or the focused track when none is armed.
func (n *notePlayer) setTargets(p *player) {
	pr := p.s.Project()
	var armed []string
	focusOK := ""
	for _, t := range pr.Tracks {
		if t.Kind != "instrument" {
			continue
		}
		if t.Armed {
			armed = append(armed, t.ID)
		}
		if t.ID == n.focus {
			focusOK = t.ID
		}
	}
	if len(armed) == 0 && focusOK != "" {
		armed = []string{focusOK}
	}
	for _, h := range n.held { // a key held on a track that no longer listens
		keep := false
		for _, t := range armed {
			keep = keep || t == h.track
		}
		if !keep && pr.Track(h.track) == nil {
			n.release(p, h.track, -1, -1)
		}
	}
	n.targets = armed
	old := n.fx
	n.fx, n.fxTrack = map[string]render.LiveNoteFX{}, nil
	if render.NewLiveNoteFX == nil {
		return
	}
	for _, t := range pr.Tracks {
		if t.Kind != "instrument" || len(t.NoteFX) == 0 {
			continue
		}
		x := render.NewLiveNoteFX(pr, t)
		if x == nil {
			continue
		}
		if old[t.ID] != nil {
			for _, h := range n.held {
				if h.track == t.ID && h.fx {
					x.NoteOn(h.key, 0.8)
				}
			}
			n.stopFX(p, t.ID)
		}
		n.fx[t.ID] = x
		n.fxTrack = append(n.fxTrack, t.ID)
	}
}

func (n *notePlayer) stopFX(p *player, track string) {
	for k, id := range n.fxID {
		p.s.NoteOff(track, id)
		delete(n.fxID, k)
	}
}

// push queues an event for the block being prepared.
func (n *notePlayer) push(p *player, ev liveEvent) {
	if ev.t > 0 && n.last > 0 {
		ev.at = int((ev.t - n.last) * p.fs)
	}
	ev.at = max(0, min(ev.at, p.n-1))
	if len(n.q) == cap(n.q) {
		return
	}
	i := len(n.q)
	n.q = append(n.q, ev)
	for i > 0 && n.q[i-1].at > ev.at {
		n.q[i], n.q[i-1] = n.q[i-1], n.q[i]
		i--
	}
}

func (n *notePlayer) due(i int) int {
	if len(n.q) == 0 {
		return 0
	}
	for _, e := range n.q {
		if e.at > i {
			return e.at - i
		}
	}
	return 0
}

func (n *notePlayer) play(p *player, i, m int) {
	k := 0
	for k < len(n.q) && n.q[k].at <= i {
		n.apply(p, n.q[k])
		k++
	}
	if k > 0 {
		n.q = n.q[:copy(n.q, n.q[k:])]
	}
	if len(n.fxTrack) > 0 {
		from := p.s.BeatAt(p.s.Frame())
		to := p.s.BeatAt(p.s.Frame() + m)
		if !p.s.Playing { // free-running clock while stopped
			bpm := p.s.Tempo(from)
			from = float64(p.k) / p.fs * bpm / 60
			to = from + float64(m)/p.fs*bpm/60
		}
		n.emitP = p
		for _, t := range n.fxTrack {
			n.emitTo = t
			n.fx[t].Block(from, to, m, n.emit)
		}
	}
}

func (n *notePlayer) emitted(x render.LiveNote) {
	if x.On {
		n.id++
		n.fxID[x.ID] = -n.id
		n.emitP.s.NoteOn(n.emitTo, -n.id, x.Pitch, x.Vel)
		return
	}
	if id, ok := n.fxID[x.ID]; ok {
		n.emitP.s.NoteOff(n.emitTo, id)
		delete(n.fxID, x.ID)
	}
}

func (n *notePlayer) record(p *player, e liveEvent) {
	k := p.k
	if e.t > 0 {
		k = p.outAt(e.t)
	} else if p.tm.valid {
		k = p.outAt(n.now)
	}
	n.log[n.logN%logCap] = noteLog{liveEvent: e, k: k}
	n.logN++
}

func (n *notePlayer) apply(p *player, e liveEvent) {
	if e.kind == evAllOff {
		n.release(p, e.track, -1, -1)
		return
	}
	if e.track != "" {
		n.applyTo(p, e.track, e)
		n.record(p, e)
		return
	}
	for _, t := range n.targets {
		n.applyTo(p, t, e)
		x := e
		x.track = t
		n.record(p, x)
	}
}

func (n *notePlayer) applyTo(p *player, track string, e liveEvent) {
	fx := n.fx[track]
	switch e.kind {
	case evNoteOn:
		n.release(p, track, e.key, e.src)
		if len(n.held) == cap(n.held) {
			return
		}
		n.id++
		n.held = append(n.held, heldNote{track: track, key: e.key, src: e.src, id: -n.id, fx: fx != nil})
		if fx != nil {
			fx.NoteOn(e.key, e.val)
			return
		}
		p.s.NoteOn(track, -n.id, e.key, e.val)
	case evNoteOff:
		if n.pedal[track] {
			for i := range n.held {
				if h := &n.held[i]; h.track == track && h.key == e.key && h.src == e.src {
					h.sustained = true
				}
			}
			return
		}
		n.release(p, track, e.key, e.src)
	case evCC:
		p.s.Control(track, dsp.CtlCC, e.key, e.val)
		switch e.key {
		case 64:
			down := e.val >= 0.5
			if n.pedal[track] && !down {
				n.pedal[track] = false
				for i := 0; i < len(n.held); i++ {
					if h := n.held[i]; h.track == track && h.sustained {
						n.drop(p, i)
						i--
					}
				}
			}
			n.pedal[track] = down
		case 120, 123:
			n.release(p, track, -1, -1)
		}
	case evBend:
		p.s.Control(track, dsp.CtlBend, 0, e.val)
	case evPressure:
		p.s.Control(track, dsp.CtlPressure, 0, e.val)
	case evPolyPressure:
		p.s.Control(track, dsp.CtlPolyPressure, e.key, e.val)
	}
}

func (n *notePlayer) drop(p *player, i int) {
	h := n.held[i]
	if h.fx {
		if fx := n.fx[h.track]; fx != nil {
			fx.NoteOff(h.key)
		}
	} else {
		p.s.NoteOff(h.track, h.id)
	}
	n.held = append(n.held[:i], n.held[i+1:]...)
}

// release ends held notes. Negative key or source match all, "" every track.
func (n *notePlayer) release(p *player, track string, key, src int) {
	for i := 0; i < len(n.held); i++ {
		h := n.held[i]
		if (track == "" || h.track == track) && (key < 0 || h.key == key) && (src < 0 || h.src == src) {
			n.drop(p, i)
			i--
		}
	}
	if key < 0 {
		for t := range n.pedal {
			if track == "" || t == track {
				n.pedal[t] = false
			}
		}
	}
}

func (n *notePlayer) recStart(p *player) {
	n.startK = p.k
	if p.tm.valid {
		n.startK = min(p.k, p.outAt(n.now))
	}
}

// since returns the events heard from output frame k on.
func (n *notePlayer) since(k int64) []noteLog {
	first := max(0, n.logN-logCap)
	var out []noteLog
	for i := first; i < n.logN; i++ {
		if e := n.log[i%logCap]; e.k >= k {
			out = append(out, e)
		}
	}
	return out
}

// recNote is a note on the song timeline.
type recNote struct {
	Pitch    int     `json:"pitch"`
	Start    float64 `json:"start"`
	Length   float64 `json:"length"`
	Velocity float64 `json:"velocity"`
	Pass     int     `json:"pass"`
	open     bool
}

type recControl struct {
	Type  string  `json:"type"`
	Num   int     `json:"num,omitempty"`
	Beat  float64 `json:"beat"`
	Value float64 `json:"value"`
	Pass  int     `json:"-"`
}

// notesOnSong turns logged events into song notes. Notes that are still held
// at endK, or that cross a loop wrap, end there; open marks the held ones.
func notesOnSong(evs []noteLog, track string, segs []seg, endK int64, lat, from, to int, tm projectTimes) ([]recNote, []recControl) {
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].k < evs[j].k })
	find := func(k int64) (int, bool) {
		for i := len(segs) - 1; i >= 0; i-- {
			if segs[i].k+int64(lat) <= k {
				return i, segs[i].rolling
			}
		}
		return 0, false
	}
	// place puts an output frame on the song. Notes played just ahead of the
	// first beat count as on it.
	grace := tm.frame(0.25) - tm.frame(0)
	place := func(k int64) (f, pass int, ok bool, end int) {
		i, roll := find(k)
		if !roll || len(segs) == 0 {
			return 0, 0, false, 0
		}
		s := segs[i]
		f = s.f + int(k-int64(lat)-s.k)
		last := endK
		if i+1 < len(segs) {
			last = segs[i+1].k
		}
		end = s.f + int(last-s.k)
		if s.pre {
			if end-f > grace || i+1 >= len(segs) {
				return 0, 0, false, 0
			}
			n := segs[i+1]
			f, end = n.f, n.f+int(endK-n.k)
			if i+2 < len(segs) {
				end = n.f + int(segs[i+2].k-n.k)
			}
		}
		if f < from && from-f <= grace {
			f = from
		}
		return f, s.pass, f >= from && f < to, min(end, to)
	}
	var notes []recNote
	var ctl []recControl
	for i, e := range evs {
		if e.track != track {
			continue
		}
		f, pass, ok, end := place(e.k)
		if !ok {
			continue
		}
		b := tm.beat(f)
		switch e.kind {
		case evNoteOn:
			stop, open := end, true
			for _, o := range evs[i+1:] {
				if o.track == e.track && o.src == e.src && (o.kind == evNoteOff || o.kind == evNoteOn) && o.key == e.key {
					open = false
					if g := f + int(o.k-e.k); g < end {
						stop = g
					}
					break
				}
			}
			l := math.Max(tm.beat(stop)-b, 1.0/64)
			notes = append(notes, recNote{Pitch: e.key, Start: b, Length: l, Velocity: math.Max(0.01, math.Min(1, e.val)), Pass: pass, open: open && end == stop})
		case evCC:
			ctl = append(ctl, recControl{Type: "cc", Num: e.key, Beat: b, Value: e.val, Pass: pass})
		case evBend:
			ctl = append(ctl, recControl{Type: "bend", Beat: b, Value: e.val, Pass: pass})
		case evPressure:
			ctl = append(ctl, recControl{Type: "pressure", Beat: b, Value: e.val, Pass: pass})
		case evPolyPressure:
			ctl = append(ctl, recControl{Type: "polypressure", Num: e.key, Beat: b, Value: e.val, Pass: pass})
		}
	}
	return notes, ctl
}
