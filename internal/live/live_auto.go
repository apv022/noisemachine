package live

import (
	"math"

	"github.com/apv022/noisemachine/internal/model"
)

// Automation write modes.
const (
	autoOff   = ""
	autoTouch = "touch"
	autoLatch = "latch"
	autoWrite = "write"
)

type heldParam struct {
	track, target string
	value         float64
	released      bool
	wait          int // blocks to keep a released value for its command to land
	writing       bool
	pts           []model.AutoPoint
	from          float64
}

// autoPass is a finished move to be stored on a lane.
type autoPass struct {
	Track  string            `json:"track"`
	Param  string            `json:"param"`
	From   float64           `json:"from"`
	To     float64           `json:"to"`
	Points []model.AutoPoint `json:"points"`
}

// automation keeps values that a hand is moving and records the moves.
type automation struct {
	held  []*heldParam
	out   chan autoPass
	tick0 int
}

func (a *automation) init() { a.out = make(chan autoPass, 256) }

func (a *automation) find(track, target string) *heldParam {
	for _, h := range a.held {
		if h.track == track && h.target == target {
			return h
		}
	}
	return nil
}

// setLive applies a value before the next block.
func (p *player) setLive(track, target string, v float64) bool {
	if !p.s.Poke(track, target, v) {
		return false
	}
	h := p.auto.find(track, target)
	if h == nil {
		h = &heldParam{track: track, target: target, pts: make([]model.AutoPoint, 0, 1024)}
		p.auto.held = append(p.auto.held, h)
	}
	h.value, h.released, h.wait = v, false, 0
	if p.set.Automation != autoOff && p.playing && p.countLeft == 0 {
		p.auto.write(p, h)
	}
	return true
}

func (a *automation) beat(p *player) float64 {
	f, _ := p.heard(p.k)
	return math.Max(0, p.s.BeatAt(f))
}

func (a *automation) write(p *player, h *heldParam) {
	b := a.beat(p)
	if !h.writing {
		h.writing, h.from, h.pts = true, b, h.pts[:0]
	}
	if n := len(h.pts); n > 0 {
		if h.pts[n-1].Beat >= b {
			h.pts[n-1].Value = h.value
			return
		}
		if n == cap(h.pts) {
			a.flush(p, h, b)
			h.writing, h.from = true, b
		}
	}
	h.pts = append(h.pts, model.AutoPoint{Beat: b, Value: h.value})
}

func (a *automation) flush(p *player, h *heldParam, to float64) {
	if !h.writing {
		return
	}
	h.writing = false
	if n := len(h.pts); n > 0 {
		pts := make([]model.AutoPoint, n, n+1)
		copy(pts, h.pts)
		if to > pts[n-1].Beat {
			pts = append(pts, model.AutoPoint{Beat: to, Value: h.value})
		}
		select {
		case a.out <- autoPass{Track: h.track, Param: h.target, From: h.from, To: to, Points: pts}:
		default:
		}
	}
	h.pts = h.pts[:0]
}

// releaseLive lets go of a control. Without automation the value stays until
// the stored project has it.
func (p *player) releaseLive(track, target string) {
	h := p.auto.find(track, target)
	if h == nil {
		return
	}
	if h.writing && p.set.Automation != autoTouch {
		return // latch and write hold the last value until the transport stops
	}
	if h.writing {
		p.auto.flush(p, h, p.auto.beat(p))
	}
	h.released, h.wait = true, int(2*p.fs)
	if p.s.HasLane(track, target) && p.set.Automation == autoOff {
		p.auto.drop(p, h)
	}
}

func (a *automation) drop(p *player, h *heldParam) {
	p.s.Unpoke(h.track, h.target)
	for i, x := range a.held {
		if x == h {
			a.held = append(a.held[:i], a.held[i+1:]...)
			return
		}
	}
}

// adopted drops released values: the new project carries them now.
func (a *automation) adopted(p *player) {
	for i := 0; i < len(a.held); i++ {
		if h := a.held[i]; h.released {
			a.drop(p, h)
			i--
		}
	}
}

func (a *automation) tick(p *player, n int) {
	for i := 0; i < len(a.held); i++ {
		h := a.held[i]
		if h.writing && p.playing && p.set.Automation == autoWrite {
			a.write(p, h)
		}
		if h.released {
			if h.wait -= n; h.wait <= 0 {
				a.drop(p, h)
				i--
			}
		}
	}
}

func (a *automation) wrapped(p *player) {
	for _, h := range a.held {
		if h.writing {
			a.flush(p, h, p.s.BeatAt(p.loopB))
		}
	}
}

func (a *automation) stopped(p *player) {
	b := a.beat(p)
	for _, h := range a.held {
		if h.writing {
			a.flush(p, h, b)
			h.released, h.wait = true, int(2*p.fs)
		}
	}
}

// thinPoints drops points that a straight line between their neighbours
// already describes to within tol.
func thinPoints(pts []model.AutoPoint, tol float64) []model.AutoPoint {
	if len(pts) < 3 {
		return pts
	}
	keep := make([]bool, len(pts))
	keep[0], keep[len(pts)-1] = true, true
	type span struct{ a, b int }
	stack := []span{{0, len(pts) - 1}}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		worst, at := tol, -1
		p, q := pts[s.a], pts[s.b]
		for i := s.a + 1; i < s.b; i++ {
			y := p.Value
			if q.Beat > p.Beat {
				y += (q.Value - p.Value) * (pts[i].Beat - p.Beat) / (q.Beat - p.Beat)
			}
			if d := math.Abs(pts[i].Value - y); d > worst {
				worst, at = d, i
			}
		}
		if at > 0 {
			keep[at] = true
			stack = append(stack, span{s.a, at}, span{at, s.b})
		}
	}
	out := pts[:0:0]
	for i, k := range keep {
		if k {
			out = append(out, pts[i])
		}
	}
	return out
}
