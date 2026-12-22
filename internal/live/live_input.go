package live

import (
	"math"
	"strconv"
	"strings"
	"sync/atomic"
)

const retroSeconds = 60

// route is one track that listens to the input device.
type route struct {
	track   string
	a, b    int // channels, b < 0 = mono
	armed   bool
	monitor string // "", on, off
	open    bool
	gain    float32
}

// input owns captured audio: it feeds the monitored tracks, the recorder, the
// looper, the tuner and the buffer behind "capture that".
type input struct {
	ch       int
	j        int64 // frames captured so far
	simDelay int64 // round trip in tests without a device clock
	routes   []route
	retro    []float32 // last minute, interleaved
	fifo     []float32
	fr, fw   int64
	primed   bool
	arrive   int
	low      int64
	lowAt    int64
	mon      []float32
	glitches int
	rec      *recorder
	peak     [32]float32
	tuner    tapRing
}

func parseInput(s string) (a, b int) {
	x, y, two := strings.Cut(s, "+")
	a, _ = strconv.Atoi(strings.TrimSpace(x))
	a = max(1, a) - 1
	b = -1
	if two {
		if n, err := strconv.Atoi(strings.TrimSpace(y)); err == nil && n > 0 {
			b = n - 1
		}
	}
	return
}

// buffers are made ahead of time so the audio goroutine never allocates them.
type inputBuffers struct{ retro, fifo, mon []float32 }

func newInputBuffers(ch, fs int) inputBuffers {
	return inputBuffers{make([]float32, retroSeconds*fs*ch), make([]float32, 32768*ch), make([]float32, maxBlock*ch)}
}

func (in *input) open(ch int, b inputBuffers) {
	in.ch = ch
	in.j, in.fr, in.fw, in.primed, in.arrive = 0, 0, 0, false, 0
	in.low, in.lowAt = 1<<40, 0
	in.retro, in.fifo, in.mon = b.retro, b.fifo, b.mon
}

func (in *input) close() {
	in.ch, in.retro, in.primed = 0, nil, false
}

// setRoutes follows the project's armed and monitored tracks.
func (in *input) setRoutes(p *player) {
	old := in.routes
	in.routes = nil
	for _, t := range p.s.Project().Tracks {
		if t.Kind != "audio" || !t.Armed && t.Monitor != "on" {
			continue
		}
		a, b := parseInput(t.Input)
		r := route{track: t.ID, a: a, b: b, armed: t.Armed, monitor: t.Monitor}
		for _, o := range old {
			if o.track == r.track {
				r.gain = o.gain
			}
		}
		in.routes = append(in.routes, r)
	}
	for _, o := range old {
		p.s.MuteSource(o.track, false)
	}
	p.monitorEdges()
}

// monitorEdges opens and closes the monitors like a tape machine: an armed
// track plays its clips while the song plays and its input otherwise.
func (p *player) monitorEdges() {
	rec := p.recordingNow()
	for i := range p.in.routes {
		r := &p.in.routes[i]
		switch r.monitor {
		case "on":
			r.open = true
		case "off":
			r.open = false
		default:
			r.open = r.armed && (rec || !p.playing || p.countLeft > 0)
		}
		p.s.MuteSource(r.track, r.armed && rec)
	}
}

// take files away everything captured since the last block.
func (in *input) take(p *player, raw []float32, ch int) {
	if ch == 0 || ch != in.ch || len(raw) == 0 {
		return
	}
	n := len(raw) / ch
	in.arrive = max(in.arrive, n)
	for i := 0; i < n; i++ {
		for c := 0; c < ch && c < len(in.peak); c++ {
			if x := raw[i*ch+c]; x > in.peak[c] {
				in.peak[c] = x
			} else if -x > in.peak[c] {
				in.peak[c] = -x
			}
		}
	}
	ringPut(in.retro, in.j, raw, ch)
	tc := 0
	if len(in.routes) > 0 && in.routes[0].a < ch {
		tc = in.routes[0].a
	}
	for i := 0; i < n; i++ {
		in.tuner.put(raw[i*ch+tc])
	}
	if in.rec != nil {
		in.rec.feed(in.j, raw, ch)
	}
	size := int64(len(in.fifo) / ch)
	if in.fw-in.fr+int64(n) > size {
		in.fr = in.fw + int64(n) - size
	}
	ringPut(in.fifo, in.fw, raw, ch)
	in.fw += int64(n)
	in.j += int64(n)
}

// ringPut writes interleaved frames so that frame at lands on at modulo the ring size.
func ringPut(ring []float32, at int64, x []float32, ch int) {
	size := len(ring) / ch
	if size == 0 {
		return
	}
	if n := len(x) / ch; n > size {
		x = x[(n-size)*ch:]
		at += int64(n - size)
	}
	o := int(at%int64(size)) * ch
	k := copy(ring[o:], x)
	copy(ring, x[k:])
}

// monitor hands the live input to the tracks that listen to it.
func (in *input) monitor(p *player, i, m int) {
	if in.ch == 0 {
		return
	}
	if i == 0 {
		in.pull(p.n)
	}
	for k := range in.routes {
		r := &in.routes[k]
		goal := float32(0)
		if r.open {
			goal = 1
		}
		if r.gain == 0 && goal == 0 {
			continue
		}
		l, rr := p.s.Input(r.track, m)
		if l == nil {
			continue
		}
		step := (goal - r.gain) / float32(m)
		g := r.gain
		a, b := r.a, r.b
		if a >= in.ch {
			a = 0
		}
		if b >= in.ch {
			b = -1
		}
		for x := 0; x < m; x++ {
			g += step
			v := in.mon[(i+x)*in.ch+a] * g
			l[x], rr[x] = v, v
			if b >= 0 {
				rr[x] = in.mon[(i+x)*in.ch+b] * g
			}
		}
		r.gain = goal
	}
}

// pull takes the next n frames for monitoring and keeps the queue as short as
// the device's delivery allows.
func (in *input) pull(n int) {
	ch := int64(in.ch)
	size := int64(len(in.fifo)) / ch
	have := in.fw - in.fr
	if !in.primed {
		if have < int64(max(n, in.arrive)) || in.arrive == 0 {
			clear(in.mon[:n*in.ch])
			return
		}
		in.primed, in.low, in.lowAt = true, 1<<40, in.fw
		in.fr = in.fw - int64(max(n, in.arrive))
		have = in.fw - in.fr
	}
	if have < int64(n) {
		in.primed = false
		in.glitches++
		clear(in.mon[:n*in.ch])
		return
	}
	in.low = min(in.low, have-int64(n))
	copyRing := func(at int64) {
		for i := int64(0); i < int64(n); i++ {
			s := ((at + i) % size) * ch
			copy(in.mon[i*ch:(i+1)*ch], in.fifo[s:s+ch])
		}
	}
	copyRing(in.fr)
	if in.fw-in.lowAt > size*2 { // about every second: drop what is never needed
		if extra := in.low - 32; extra > int64(n)/2 && n >= 64 {
			for i := int64(0); i < 64; i++ { // crossfade into the later audio
				s := ((in.fr + extra + i) % size) * ch
				g := float32(i+1) / 64
				for c := int64(0); c < ch; c++ {
					in.mon[i*ch+c] += (in.fifo[s+c] - in.mon[i*ch+c]) * g
				}
			}
			for i := int64(64); i < int64(n); i++ {
				s := ((in.fr + extra + i) % size) * ch
				copy(in.mon[i*ch:(i+1)*ch], in.fifo[s:s+ch])
			}
			in.fr += extra
		}
		in.low, in.lowAt = 1<<40, in.fw
	}
	in.fr += int64(n)
}

// tapRing is a mono ring that another goroutine may read a little torn: it is
// for displays only.
type tapRing struct {
	buf []atomic.Uint32
	w   atomic.Uint64
}

func (t *tapRing) init(n int) { t.buf = make([]atomic.Uint32, n) }

func (t *tapRing) put(x float32) {
	if len(t.buf) == 0 {
		return
	}
	w := t.w.Load()
	t.buf[w%uint64(len(t.buf))].Store(math.Float32bits(x))
	t.w.Store(w + 1)
}

// last copies the newest frames into dst and reports whether there were enough.
func (t *tapRing) last(dst []float32) bool {
	w := t.w.Load()
	if len(t.buf) < len(dst) || w < uint64(len(dst)) {
		return false
	}
	for i := range dst {
		dst[i] = math.Float32frombits(t.buf[(w-uint64(len(dst)-i))%uint64(len(t.buf))].Load())
	}
	return true
}
