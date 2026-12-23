// Package live plays, records and monitors a project in real time. It drives
// the same render.Stream as an export, so both sound the same.
//
// A player holds everything the audio goroutine touches. Other goroutines
// reach it only through Engine.do, which runs a function between two blocks.
package live

import (
	"math"
	"sync/atomic"

	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/render"
)

const maxBlock = render.MaxBlock

// seg says which song position the engine produced from output frame k on.
type seg struct {
	k       int64
	f       int
	rolling bool
	pre     bool   // counting in: the song is silent
	pass    int    // grows at every loop wrap
	silence uint64 // device silence before this segment
}

// timing relates engine frames to what the device played and captured.
type timing struct {
	valid   bool
	outZero float64 // seconds on native.Now when device frame 0 was heard
	inZero  float64 // when captured frame 0 reached the input
	inValid bool
	silence uint64 // frames of silence the device inserted so far
}

type click struct {
	due    int64
	accent bool
}

type transportSet struct {
	MetroPlay   bool    // click while playing
	MetroRec    bool    // click while recording
	PreRollBars float64 // play this much before a recording
	StopAtEnd   bool
	ReturnOnEnd bool // go back to the start position on stop
	Automation  string
	MidiMode    string  // overdub, replace, takes
	Quantize    float64 // beats, 0 = off
	LaunchGrid  float64 // beats, 0 = at once; -1 = one bar
}

type player struct {
	load float64
	s    *render.Stream
	next atomic.Pointer[render.Stream]
	took chan struct{}
	cmds chan func(*player)
	fs   float64
	n    int   // frames of the block being made
	k    int64 // output frames made so far
	tm   timing

	playing   bool
	countLeft int
	startF    int // where play started
	recording bool
	recFrom   int
	set       transportSet
	level     float64 // click level

	loopOn       bool
	loopA, loopB int
	punchOn      bool
	punchA       int
	punchB       int
	endF         int
	pass         int

	segs  []seg
	sHead int64 // count of segments ever added

	clickQ []click
	clicks []clickVoice
	hi, lo []float32

	outL, outR   []float32
	clickL       []float32
	offL, offR   float32
	lastL, lastR float32
	jump         bool
	masterGain   float32 // 0 while a reference plays instead of the mix

	in      input
	notes   notePlayer
	launchQ []launchReq
	perf    []launchLog
	aud     audition
	ref     audition
	loop    looper
	auto    automation
	met     meterTap

	// what other goroutines may read at any time
	pos      atomic.Uint64 // heard beat, float bits
	state    atomic.Uint32 // bit 0 playing, 1 recording, 2 counting in
	onStop   func()        // song ended by itself
	onWrap   func(pass int)
	onPunch  func()
	xrunSeen uint64
}

const segCap = 8192

func newPlayer(fs int) *player {
	p := &player{fs: float64(fs), took: make(chan struct{}, 1), cmds: make(chan func(*player), 1024),
		outL: make([]float32, maxBlock), outR: make([]float32, maxBlock), clickL: make([]float32, maxBlock),
		segs: make([]seg, segCap), clickQ: make([]click, 0, 64), clicks: make([]clickVoice, 0, 16),
		masterGain: 1, endF: -1, launchQ: make([]launchReq, 0, 64)}
	p.hi, p.lo = clickSound(p.fs, 1760), clickSound(p.fs, 1180)
	p.notes.init()
	p.auto.init()
	p.met.init(fs)
	p.addSeg(seg{})
	return p
}

func (p *player) addSeg(s seg) {
	s.silence = p.tm.silence
	if p.sHead > 0 {
		if l := &p.segs[(p.sHead-1)%segCap]; l.k == s.k {
			*l = s
			return
		}
	}
	p.segs[p.sHead%segCap] = s
	p.sHead++
}

// segAt finds the segment that made output frame k.
func (p *player) segAt(k int64) seg {
	for i := p.sHead - 1; i >= 0 && i > p.sHead-segCap; i-- {
		if s := p.segs[i%segCap]; s.k <= k {
			return s
		}
	}
	return seg{}
}

// heard is the song frame in the ear when output frame k plays.
func (p *player) heard(k int64) (f int, s seg) {
	k -= int64(p.s.Latency())
	s = p.segAt(k)
	f = s.f
	if s.rolling {
		f += int(k - s.k)
	}
	return f, s
}

// outAt is the engine output frame heard at a clock time.
func (p *player) outAt(t float64) int64 {
	if !p.tm.valid {
		return p.k
	}
	return int64(math.Round((t-p.tm.outZero)*p.fs)) - int64(p.tm.silence)
}

// inputFor is the captured frame that arrived while output frame k was heard.
func (p *player) inputFor(k int64, silence uint64) int64 {
	if !p.tm.valid || !p.tm.inValid {
		return k + p.in.simDelay
	}
	return int64(math.Round((p.tm.outZero-p.tm.inZero)*p.fs)) + k + int64(silence)
}

func (p *player) segsFrom(k int64) []seg {
	var out []seg
	for i := p.sHead - 1; i >= 0 && i > p.sHead-segCap; i-- {
		s := p.segs[i%segCap]
		out = append(out, s)
		if s.k <= k {
			break
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// refresh recomputes frame positions after an edit or a settings change.
func (p *player) refresh() {
	if p.s == nil {
		return
	}
	pr := p.s.Project()
	p.level = pr.Metronome.Level
	p.loopOn = pr.Loop.Enabled && pr.Loop.End > pr.Loop.Start
	p.loopA, p.loopB = p.s.FrameAt(pr.Loop.Start), p.s.FrameAt(pr.Loop.End)
	if p.loopB-p.loopA < int(p.fs/50) {
		p.loopOn = false
	}
	p.punchOn = false
	if u := pr.Punch; u != nil && u.Enabled && u.End > u.Start {
		p.punchOn = true
		p.punchA, p.punchB = p.s.FrameAt(u.Start), p.s.FrameAt(u.End)
	}
	p.endF = -1
	if e := pr.SongEnd(); e > 0 {
		p.endF = p.s.FrameAt(e) + int(1.5*p.fs) + p.s.Latency()
	}
}

func (p *player) adopt() {
	n := p.next.Swap(nil)
	if n == nil {
		return
	}
	if old := p.s; old != nil {
		at := old.Frame()
		if structural(old, n) {
			p.jump = true
		}
		n.Adopt(old)
		p.s = n
		if n.Frame() != at && p.playing {
			p.addSeg(seg{k: p.k, f: n.Frame(), rolling: true, pass: p.pass})
		}
	} else {
		n.Playing = false
		p.s = n
	}
	p.refresh()
	p.auto.adopted(p)
	select {
	case p.took <- struct{}{}:
	default:
	}
}

// structural says whether swapping streams can leave a step in the mix.
func structural(a, b *render.Stream) bool {
	if a.Latency() != b.Latency() {
		return true
	}
	x, y := a.Project(), b.Project()
	if len(x.Tracks) != len(y.Tracks) {
		return true
	}
	for i, t := range x.AllTracks() {
		u := y.AllTracks()[i]
		if t.ID != u.ID || t.Output != u.Output || len(t.Inserts) != len(u.Inserts) || len(t.Sends) != len(u.Sends) || t.Frozen != u.Frozen {
			return true
		}
		for j, e := range t.Inserts {
			if u.Inserts[j].ID != e.ID || u.Inserts[j].Type != e.Type || u.Inserts[j].Bypass != e.Bypass {
				return true
			}
		}
		if (t.Instrument == nil) != (u.Instrument == nil) || t.Instrument != nil && t.Instrument.Type != u.Instrument.Type {
			return true
		}
	}
	return false
}

// block makes the next n frames in outL and outR. raw holds every captured
// interleaved frame that arrived since the last call.
func (p *player) block(n int, raw []float32, ch int) {
	for {
		select {
		case f := <-p.cmds:
			f(p)
			continue
		default:
		}
		break
	}
	p.adopt()
	p.n = n
	if p.s == nil {
		clear(p.outL[:n])
		clear(p.outR[:n])
		p.in.take(p, raw, ch)
		p.k += int64(n)
		return
	}
	p.in.take(p, raw, ch)
	p.auto.tick(p, n)
	clear(p.clickL[:n])
	for i := 0; i < n; {
		m := p.span(i, n-i)
		p.run(i, m)
		i += m
		p.k += int64(m)
		p.edge()
	}
	p.mixExtras(n)
	for i, v := range p.clickL[:n] {
		p.outL[i] += v
		p.outR[i] += v
	}
	p.met.add(p, n)
	p.publish()
}

// span is how far the engine can run before something has to happen on the
// exact frame.
func (p *player) span(i, left int) int {
	m := left
	at := func(d int) {
		if d > 0 && d < m {
			m = d
		}
	}
	if p.countLeft > 0 {
		at(p.countLeft)
	}
	if p.playing {
		f := p.s.Frame()
		if p.loopActive() {
			at(p.loopB - f)
		}
		if p.recording && p.punchOn {
			at(p.punchA - f)
			at(p.punchB - f)
		}
		if p.recording {
			at(p.recFrom - f)
		}
		for _, q := range p.launchQ {
			at(q.at - f)
		}
	}
	at(p.notes.due(i))
	return m
}

// loopActive is false once playback has started beyond the loop.
func (p *player) loopActive() bool { return p.loopOn && p.s.Frame() < p.loopB }

func (p *player) run(i, m int) {
	s := p.s
	if p.playing && p.countLeft == 0 {
		p.launchDue()
	}
	p.notes.play(p, i, m)
	p.in.monitor(p, i, m)
	p.loop.feed(p, i, m)
	if p.clicking() {
		f := s.Frame()
		if p.countLeft > 0 {
			f -= p.countLeft
		}
		if p.playing || p.countLeft > 0 {
			p.findClicks(f, m)
		}
	}
	s.Process(m)
	copy(p.outL[i:i+m], s.OutL[:m])
	copy(p.outR[i:i+m], s.OutR[:m])
	if p.jump {
		p.offL += p.lastL - p.outL[i]
		p.offR += p.lastR - p.outR[i]
		p.jump = false
	}
	p.lastL, p.lastR = p.outL[i+m-1], p.outR[i+m-1]
	if p.offL != 0 || p.offR != 0 {
		k := float32(math.Exp(-1 / (0.003 * p.fs)))
		for j := i; j < i+m; j++ {
			p.outL[j] += p.offL
			p.outR[j] += p.offR
			p.offL *= k
			p.offR *= k
		}
		if math.Abs(float64(p.offL))+math.Abs(float64(p.offR)) < 1e-6 {
			p.offL, p.offR = 0, 0
		}
	}
	p.renderClicks(i, m)
	if p.countLeft > 0 {
		p.countLeft -= m
	}
}

// edge handles whatever falls on the frame just reached.
func (p *player) edge() {
	if !p.playing {
		return
	}
	if p.countLeft == 0 && !p.s.Playing {
		p.s.Playing = true
		p.s.SeekFrame(p.s.Frame()) // start notes that already sound here
		p.addSeg(seg{k: p.k, f: p.s.Frame(), rolling: true, pass: p.pass})
	}
	f := p.s.Frame()
	if p.loopOn && f == p.loopB {
		p.pass++
		p.s.SeekFrame(p.loopA)
		p.shiftLaunches(p.loopA - p.loopB)
		p.addSeg(seg{k: p.k, f: p.loopA, rolling: true, pass: p.pass})
		p.auto.wrapped(p)
		if p.onWrap != nil {
			p.onWrap(p.pass)
		}
	}
	p.monitorEdges()
	if p.set.StopAtEnd && !p.recording && !p.loopOn && p.endF > 0 && f >= p.endF && p.startF < p.endF && !p.launching() {
		p.stop()
		if p.onStop != nil {
			p.onStop()
		}
	}
}

func (p *player) launching() bool {
	if len(p.launchQ) > 0 {
		return true
	}
	for _, t := range p.s.Project().Tracks {
		if c, _, _, on := p.s.Launched(t.ID); on && c != "" {
			return true
		}
	}
	return false
}

// recordingNow is true while new material is being kept.
func (p *player) recordingNow() bool {
	if !p.recording || !p.playing || p.countLeft > 0 {
		return false
	}
	f := p.s.Frame()
	if f < p.recFrom {
		return false
	}
	return !p.punchOn || f >= p.punchA && f < p.punchB
}

func (p *player) play(from int) {
	p.playing, p.countLeft = true, 0
	p.startF = from
	p.s.Playing = true
	p.s.SeekFrame(from)
	p.addSeg(seg{k: p.k, f: from, rolling: true, pass: p.pass})
	p.monitorEdges()
}

// countIn holds the song at from while count frames of clicks go by.
func (p *player) countIn(from, count int) {
	if p.s.Playing {
		p.s.Stop()
	}
	p.s.SeekFrame(from)
	p.playing, p.countLeft, p.startF = true, count, from
	p.addSeg(seg{k: p.k, f: from - count, rolling: true, pre: true, pass: p.pass})
	p.monitorEdges()
}

func (p *player) stop() {
	p.playing, p.countLeft = false, 0
	p.s.Stop()
	p.auto.stopped(p)
	if p.set.ReturnOnEnd {
		p.s.SeekFrame(p.startF)
	}
	p.launchQ = p.launchQ[:0]
	for _, t := range p.s.Project().Tracks {
		if _, _, _, on := p.s.Launched(t.ID); on {
			p.s.Unlaunch(t.ID)
		}
	}
	p.addSeg(seg{k: p.k, f: p.s.Frame()})
	p.monitorEdges()
}

func (p *player) seek(f int) {
	if p.countLeft > 0 {
		p.countLeft = 0
		p.s.Playing = true
	}
	d := f - p.s.Frame()
	p.s.SeekFrame(f)
	p.shiftLaunches(d)
	p.startF = f
	p.addSeg(seg{k: p.k, f: f, rolling: p.playing, pass: p.pass})
}

func (p *player) publish() {
	f, s := p.heard(p.k)
	if !s.rolling {
		f = p.s.Frame()
	}
	p.pos.Store(math.Float64bits(p.s.BeatAt(f)))
	st := uint32(0)
	if p.playing {
		st |= 1
	}
	if p.recording {
		st |= 2
	}
	if p.countLeft > 0 {
		st |= 4
	}
	p.state.Store(st)
}

// ---- metronome ----

type clickVoice struct {
	at     int
	accent bool
}

func clickSound(fs, hz float64) []float32 {
	out := make([]float32, int(0.04*fs))
	for i := range out {
		t := float64(i) / fs
		out[i] = float32(math.Sin(2*math.Pi*hz*t) * math.Exp(-t/0.009) * 0.6)
	}
	return out
}

func (p *player) clicking() bool {
	if p.countLeft > 0 {
		return true
	}
	if !p.playing {
		return false
	}
	if p.recording {
		return p.set.MetroRec || p.s.Project().Metronome.Enabled
	}
	return p.set.MetroPlay || p.s.Project().Metronome.Enabled
}

// findClicks queues the beats that start in song frames f to f+m. They sound
// after the engine latency, together with the music.
func (p *player) findClicks(f, m int) {
	pr := p.s.Project()
	b := p.s.BeatAt(f)
	unit, bar, start := beatGrid(pr, b)
	for j := math.Ceil((b-start)/unit - 1e-6); ; j++ {
		x := start + j*unit
		d := p.s.FrameAt(x) - f
		if d >= m {
			return
		}
		if d < 0 {
			continue
		}
		pos := math.Mod(x-start, bar)
		if len(p.clickQ) < cap(p.clickQ) {
			p.clickQ = append(p.clickQ, click{due: p.k + int64(d+p.s.Latency()), accent: pos < 1e-6 || bar-pos < 1e-6})
		}
	}
}

// beatGrid returns the click unit, bar length and a bar start at or before b.
func beatGrid(pr *model.Project, b float64) (unit, bar, start float64) {
	at := math.Max(0, b)
	start, bar = pr.BarStart(at)
	_, den, _ := pr.MeterAt(at)
	unit = 4 / float64(den)
	for start > b {
		start -= bar
	}
	return
}

func (p *player) renderClicks(i, m int) {
	keep := p.clickQ[:0]
	for _, c := range p.clickQ {
		if c.due < p.k+int64(m) {
			if len(p.clicks) < cap(p.clicks) {
				p.clicks = append(p.clicks, clickVoice{at: int(p.k - c.due), accent: c.accent})
			}
			continue
		}
		keep = append(keep, c)
	}
	p.clickQ = keep
	live := p.clicks[:0]
	for _, v := range p.clicks {
		src := p.lo
		if v.accent {
			src = p.hi
		}
		g := float32(p.level)
		for j := 0; j < m; j++ {
			if x := v.at + j; x >= 0 && x < len(src) {
				p.clickL[i+j] += src[x] * g
			}
		}
		v.at += m
		if v.at < len(src) {
			live = append(live, v)
		}
	}
	p.clicks = live
}
