package live

import (
	"math"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/render"
)

// launchReq starts, stops or releases a launcher track on a grid position.
type launchReq struct {
	at    int // song frame
	track string
	l     *render.Launch // nil = silence
	back  bool           // return to the arrangement
	row   string
}

// launchLog remembers launches so a performance can be written to the song.
type launchLog struct {
	k     int64
	f     int
	track string
	clip  string
	back  bool
	rec   bool
}

// gridAfter is the first launch position at or after the song position.
func (p *player) gridAfter(grid float64) int {
	f := p.s.Frame()
	if grid == 0 {
		return f
	}
	b := p.s.BeatAt(f)
	if grid < 0 {
		start, bar := p.s.Project().BarStart(math.Max(0, b))
		if b-start < 1e-3 {
			return p.s.FrameAt(start)
		}
		grid = bar
		return max(f, p.s.FrameAt(start+grid))
	}
	return max(f, p.s.FrameAt(math.Ceil(b/grid-1e-3)*grid))
}

func (p *player) queueLaunch(q launchReq) {
	keep := p.launchQ[:0]
	for _, o := range p.launchQ {
		if o.track != q.track {
			keep = append(keep, o)
		}
	}
	p.launchQ = append(keep, q)
}

func (p *player) launchDue() {
	f := p.s.Frame()
	keep := p.launchQ[:0]
	for _, q := range p.launchQ {
		if q.at > f {
			keep = append(keep, q)
			continue
		}
		clip := ""
		if q.back {
			p.s.Unlaunch(q.track)
		} else {
			p.s.Launch(q.track, q.l)
			if q.l != nil {
				clip = q.l.Clip
			}
		}
		if len(p.perf) < 100000 {
			p.perf = append(p.perf, launchLog{k: p.k, f: f, track: q.track, clip: clip, back: q.back, rec: p.recordingNow()})
		}
	}
	p.launchQ = keep
}

func (p *player) shiftLaunches(d int) {
	for i := range p.launchQ {
		p.launchQ[i].at += d
	}
}

// ---- audition ----

// audition plays a buffer next to the mix: a file, a preset note, a reference.
type audition struct {
	buf    *audio.Buffer
	pos    int
	gain   float32
	cur    float32
	loop   bool
	follow bool // locked to the song position
	name   string
	done   func()
}

func (a *audition) start(b *audio.Buffer, gain float64, name string, loop, follow bool) {
	*a = audition{buf: b, gain: float32(gain), name: name, loop: loop, follow: follow}
}

func (a *audition) stop() { a.gain = 0 }

func (a *audition) active() bool { return a.buf != nil && (a.gain > 0 || a.cur > 1e-5) }

// mix adds n frames; song is the song frame in the ear and rolling whether it moves.
func (a *audition) mix(l, r []float32, song int, rolling bool) {
	if !a.active() {
		a.buf = nil
		return
	}
	n := a.buf.Frames()
	if n == 0 {
		a.buf = nil
		return
	}
	bl, br := a.buf.Channels[0], a.buf.Channels[len(a.buf.Channels)-1]
	if a.follow {
		a.pos = song
	}
	for i := range l {
		g := a.gain
		if a.follow && !rolling {
			g = 0
		}
		a.cur += (g - a.cur) * 0.004
		if a.pos >= n {
			if !a.loop {
				if !a.follow {
					a.buf = nil
					return
				}
				continue
			}
			a.pos %= n
		}
		if a.pos >= 0 {
			l[i] += bl[a.pos] * a.cur
			r[i] += br[a.pos] * a.cur
		}
		a.pos++
	}
}

func (p *player) mixExtras(n int) {
	goal := float32(1)
	if p.ref.active() && p.ref.gain > 0 {
		goal = 0
	}
	if p.masterGain != goal || goal == 0 {
		for i := 0; i < n; i++ {
			p.masterGain += (goal - p.masterGain) * 0.004
			p.outL[i] *= p.masterGain
			p.outR[i] *= p.masterGain
		}
		if d := goal - p.masterGain; d < 1e-4 && d > -1e-4 {
			p.masterGain = goal
		}
	}
	f, s := p.heard(p.k - int64(n))
	p.ref.mix(p.outL[:n], p.outR[:n], f, s.rolling && !s.pre)
	p.aud.mix(p.outL[:n], p.outR[:n], f, true)
}

// ---- looper ----

const (
	loopIdle = iota
	loopRec
	loopPlay
	loopDub
)

var loopNames = []string{"empty", "recording", "playing", "overdubbing"}

// looper records the input into a loop that keeps playing while more layers
// are added, on one track and through its effects.
type looper struct {
	track   string
	a, b    int
	state   int
	want    int // state to enter at the next grid position, -1 = none
	wantK   int64
	wantE   int64 // captured frame that belongs to wantK
	l, r    []float32
	undoL   []float32
	undoR   []float32
	n       int   // loop length, 0 while the first pass records
	k0      int64 // output frame where the loop starts, as heard
	j       int64 // next captured frame to use
	gain    float32
	muted   bool
	fixed   int // wanted length in frames, 0 = until stopped
	layers  int
	canUndo bool
}

func (lp *looper) reset() {
	l, r, ul, ur := lp.l, lp.r, lp.undoL, lp.undoR
	*lp = looper{l: l, r: r, undoL: ul, undoR: ur, want: -1}
}

// feed plays the loop into its track and records into it. Recorded sound goes
// where the player heard it, so layers line up whatever the latency is.
func (lp *looper) feed(p *player, i, m int) {
	if lp.l == nil || lp.track == "" {
		return
	}
	if lp.want >= 0 && p.k+int64(m) > lp.wantK {
		lp.enter(p, lp.wantK)
	}
	in := &p.in
	if (lp.state == loopRec || lp.state == loopDub) && in.ch > 0 {
		lat := int64(p.s.Latency())
		// the captured frame that was played along with loop frame 0
		j0 := p.inputFor(lp.k0+lat, p.tm.silence)
		size := int64(len(in.retro) / in.ch)
		lp.j = max(lp.j, in.j-size, 0)
		for ; lp.j < in.j; lp.j++ {
			at := lp.j - j0
			if at < 0 {
				continue
			}
			if lp.n > 0 {
				at %= int64(lp.n)
			} else if at >= int64(len(lp.l)) || lp.fixed > 0 && at >= int64(lp.fixed) {
				lp.close(p, int(at))
				break
			}
			o := (lp.j % size) * int64(in.ch)
			a, b := lp.a, lp.b
			if a >= in.ch {
				a = 0
			}
			x := in.retro[o+int64(a)]
			y := x
			if b >= 0 && b < in.ch {
				y = in.retro[o+int64(b)]
			}
			lp.l[at] += x
			lp.r[at] += y
		}
	}
	if lp.n > 0 && lp.state != loopIdle {
		l, r := p.s.Input(lp.track, m)
		if l == nil {
			return
		}
		if !in.monitors(lp.track) {
			clear(l)
			clear(r)
		}
		for x := 0; x < m; x++ {
			g := float32(1)
			if lp.muted {
				g = 0
			}
			lp.gain += (g - lp.gain) * 0.005
			at := (p.k + int64(x) - lp.k0) % int64(lp.n)
			if at < 0 {
				continue
			}
			l[x] += lp.l[at] * lp.gain
			r[x] += lp.r[at] * lp.gain
		}
	}
}

func (in *input) monitors(track string) bool {
	for i := range in.routes {
		if r := &in.routes[i]; r.track == track && (r.gain > 0 || r.open) && in.ch > 0 {
			return true
		}
	}
	return false
}

func (lp *looper) enter(p *player, k int64) {
	w := lp.want
	lp.want = -1
	switch w {
	case loopRec:
		clear(lp.l)
		clear(lp.r)
		lp.state, lp.k0, lp.n, lp.layers, lp.canUndo, lp.muted = loopRec, k, 0, 1, false, false
		lp.j = 0
	case loopPlay, loopDub:
		if lp.state == loopRec && lp.n == 0 {
			lp.close(p, int(k-lp.k0))
		}
		if w == loopDub && lp.state != loopDub {
			copy(lp.undoL, lp.l[:lp.n])
			copy(lp.undoR, lp.r[:lp.n])
			lp.canUndo = true
			lp.layers++
			lp.j = p.in.j
		}
		lp.state, lp.muted = w, false
	case loopIdle:
		if lp.state == loopRec && lp.n == 0 {
			lp.close(p, int(k-lp.k0))
		}
		lp.state, lp.muted = loopPlay, true
	}
}

// close ends the first pass at n frames.
func (lp *looper) close(p *player, n int) {
	lp.n = max(64, min(n, len(lp.l)))
	lp.state = loopPlay
}

// request schedules a state on the grid. While the transport stands still the
// first recording starts at once.
func (lp *looper) request(p *player, state int, grid float64) {
	k := p.k
	if grid != 0 && p.playing {
		k += int64(p.gridAfter(grid) - p.s.Frame())
	} else if lp.n > 0 && grid != 0 && (state == loopPlay || state == loopIdle) {
		k = p.k
	}
	lp.want, lp.wantK = state, k
}
