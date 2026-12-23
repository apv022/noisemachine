package render

import (
	"context"
	"encoding/json"
	"math"
	"strings"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

// This file holds what only the live engine needs from a Stream: values moved
// by hand, clip launching, level readings and click-free changes.

const maxDirectLatency = 128

type liveStream struct {
	level []*trackState
	n     int
	run   func(int)
}

type liveTrack struct {
	direct, lean bool // monitored; on the path of a monitored track
	srcSig       string
	tempo        float64
	tuning       *model.Tuning
	params       [2]dsp.Params // scratch for automated instrument parameters
	flip         int
	poked        bool
	pokes        int // hand-moved values at the end of lanes
	glide        int // frames left of the soft gain approach
	jump         bool
	contL, contR float32 // what the source would have played next
	offL, offR   float32 // decaying offset that hides a step in the source
	muteSrc      bool
	srcGain      float32
	launch       *launch
	rms          [2]float64
	rmsN         int
}

// scratch alternates two maps so an instrument may keep the last one it got.
func (lv *liveTrack) scratch() dsp.Params {
	lv.flip ^= 1
	if lv.params[lv.flip] == nil {
		lv.params[lv.flip] = dsp.Params{}
	}
	return lv.params[lv.flip]
}

func (st *trackState) lanesFor(prefix string) []*lane {
	var out []*lane
	for _, l := range st.lanes {
		if strings.HasPrefix(l.target, prefix) {
			out = append(out, l)
		}
	}
	return out
}

func (st *trackState) tuning() *model.Tuning { return st.lv.tuning }

// markDirect finds the monitored tracks and everything they play into.
func (s *Stream) markDirect() {
	s.live.run = func(i int) { s.runTrack(s.live.level[i], s.live.n) }
	for _, st := range s.order {
		st.lv.srcGain = 1
	}
	var down func(id string, depth int)
	down = func(id string, depth int) {
		st := s.states[id]
		if st == nil || depth > 64 {
			return
		}
		st.lv.lean = true
		if st.t.Output != "" {
			down(st.t.Output, depth+1)
		}
		for _, sd := range st.t.Sends {
			down(sd.Bus, depth+1)
		}
	}
	for _, id := range s.opt.Direct {
		if st := s.states[id]; st != nil {
			st.lv.direct = true
			down(id, 0)
		}
	}
}

// reuseSource takes over clips and notes when nothing they depend on changed.
func (s *Stream) reuseSource(st, old *trackState) bool {
	if !s.opt.Live {
		return false
	}
	t := st.t
	b, _ := json.Marshal([]any{t.Kind, t.Clips, t.NoteFX, t.Frozen, s.p.Tempo, s.p.TempoPoints, s.p.Swing, s.p.KeyRoot, s.p.Scale, s.p.Seed,
		s.p.Meters, s.p.TimeSigNum, s.p.TimeSigDen, len(t.NoteFX) > 0 && len(s.p.Chords) > 0, chordsIf(s.p, t)})
	st.lv.srcSig = string(b)
	if old == nil || old.lv.srcSig != st.lv.srcSig {
		return false
	}
	st.events, st.regions = old.events, old.regions
	return true
}

func chordsIf(p *model.Project, t *model.Track) []*model.Chord {
	if len(t.NoteFX) == 0 {
		return nil
	}
	return p.Chords
}

// adoptLive carries hand-moved values, launches and gain ramps over an edit.
func (s *Stream) adoptLive(st, old *trackState, prev *Stream) {
	if !s.opt.Live {
		return
	}
	st.lv.glide = int(0.05 * s.fs)
	if old == nil {
		st.lv.jump = true
		return
	}
	st.peak = old.peak
	st.lv.rms, st.lv.rmsN = old.lv.rms, old.lv.rmsN
	st.lv.offL, st.lv.offR = old.lv.offL, old.lv.offR
	st.lv.muteSrc, st.lv.srcGain = old.lv.muteSrc, old.lv.srcGain
	st.lv.launch = old.lv.launch
	if old.lv.srcSig != st.lv.srcSig {
		prev.breakAt(old)
	}
	st.lv.jump, st.lv.contL, st.lv.contR = old.lv.jump, old.lv.contL, old.lv.contR
	for _, l := range old.lanes[len(old.lanes)-old.lv.pokes:] {
		s.setPoke(st, l.target, l.pts[0].Value)
	}
}

func parseTarget(target string) *lane {
	l := &lane{target: target, pts: []model.AutoPoint{{}}}
	if parts := strings.SplitN(target, "/", 3); parts[0] == "fx" && len(parts) == 3 {
		l.fx, l.name = parts[1], parts[2]
	} else if parts[0] == "inst" && len(parts) >= 2 {
		l.name = parts[1]
	}
	return l
}

func (s *Stream) setPoke(st *trackState, target string, v float64) bool {
	for _, l := range st.lanes[len(st.lanes)-st.lv.pokes:] {
		if l.target == target {
			l.pts[0].Value = v
			return true
		}
	}
	l := parseTarget(target)
	if l.fx != "" {
		found := false
		for _, in := range st.inserts {
			found = found || in.id == l.fx
		}
		if !found {
			return false
		}
	}
	l.pts[0].Value = v
	st.lanes = append(st.lanes, l)
	st.lv.pokes++
	return true
}

// Poke holds a value that a hand is moving: it wins over the stored value and
// over automation until Unpoke. Targets are the ones automation lanes use.
func (s *Stream) Poke(track, target string, v float64) bool {
	st := s.states[track]
	if st == nil || !s.setPoke(st, target, v) {
		return false
	}
	st.lv.poked = true
	st.lv.glide = int(0.05 * s.fs)
	if strings.HasPrefix(target, "inst/") && st.inst != nil {
		st.instBase = cloneParams(st.instBase)
		st.instBase[target[5:]] = v
		st.inst.SetParams(st.instBase)
	}
	return true
}

func cloneParams(p dsp.Params) dsp.Params {
	q := make(dsp.Params, len(p)+1)
	for k, v := range p {
		q[k] = v
	}
	return q
}

// Unpoke returns a value to the project and its automation.
func (s *Stream) Unpoke(track, target string) {
	st := s.states[track]
	if st == nil {
		return
	}
	first := len(st.lanes) - st.lv.pokes
	for i, l := range st.lanes[first:] {
		if l.target != target {
			continue
		}
		st.lanes = append(st.lanes[:first+i], st.lanes[first+i+1:]...)
		st.lv.pokes--
		st.lv.glide = int(0.05 * s.fs)
		if l.fx != "" {
			for _, in := range st.inserts {
				if in.id == l.fx && l.name != "mix" {
					in.fx.SetParams(in.base, s.tm.BPM(s.Beat()))
				}
			}
		} else if l.name != "" && st.inst != nil && st.t.Instrument != nil {
			st.instBase = cloneParams(st.instBase)
			if v, ok := st.t.Instrument.Params[l.name]; ok {
				st.instBase[l.name] = v
			} else {
				delete(st.instBase, l.name)
			}
			st.inst.SetParams(st.instBase)
		}
		return
	}
}

// Poked reports whether a value is held by hand.
func (s *Stream) Poked(track, target string) bool {
	if st := s.states[track]; st != nil {
		for _, l := range st.lanes[len(st.lanes)-st.lv.pokes:] {
			if l.target == target {
				return true
			}
		}
	}
	return false
}

// HasLane reports whether the project automates a target.
func (s *Stream) HasLane(track, target string) bool {
	if st := s.states[track]; st != nil {
		for _, l := range st.lanes[:len(st.lanes)-st.lv.pokes] {
			if l.target == target {
				return true
			}
		}
	}
	return false
}

// approach moves gain softly after a hand move or an edit, so it never clicks.
func (lv *liveTrack) approach(cur, target [2]float64, n int, fs float64) [2]float64 {
	k := 1 - math.Exp(-float64(n)/(0.008*fs))
	lv.glide -= n
	for i := range target {
		if d := target[i] - cur[i]; math.Abs(d) > 1e-5 {
			target[i] = cur[i] + d*k
			if lv.glide <= 0 {
				lv.glide = 1
			}
		}
	}
	return target
}

// fading is true while a muted track still has level to lose.
func (st *trackState) fading() bool {
	return st.lv.glide > 0 && (st.curG[0] != 0 || st.curG[1] != 0)
}

// finishSource applies the clip mute of a recording track and hides steps
// that seeks, stops and clip edits would leave in the sound.
func (s *Stream) finishSource(st *trackState, n int) {
	lv := &st.lv
	if st.isBus {
		return
	}
	goal := float32(1)
	if lv.muteSrc {
		goal = 0
	}
	if lv.srcGain != goal {
		step := (goal - lv.srcGain) / float32(n)
		g := lv.srcGain
		for i := 0; i < n; i++ {
			g += step
			st.l[i] *= g
			st.r[i] *= g
		}
		lv.srcGain = goal
	} else if goal == 0 {
		clear(st.l[:n])
		clear(st.r[:n])
	}
	if st.inst != nil {
		return
	}
	if lv.jump {
		lv.offL += lv.contL - st.l[0]
		lv.offR += lv.contR - st.r[0]
		lv.jump, lv.contL, lv.contR = false, 0, 0
	}
	if lv.offL == 0 && lv.offR == 0 {
		return
	}
	k := float32(math.Exp(-1 / (0.003 * s.fs)))
	a, b := lv.offL, lv.offR
	for i := 0; i < n; i++ {
		st.l[i] += a
		st.r[i] += b
		a *= k
		b *= k
	}
	if abs32(a)+abs32(b) < 1e-6 {
		a, b = 0, 0
	}
	lv.offL, lv.offR = a, b
}

// breakAt notes the next sample of a track's clips before the position or the
// clips change, so finishSource can bridge the step.
func (s *Stream) breakAt(st *trackState) {
	lv := &st.lv
	if !s.opt.Live || st.isBus || st.inst != nil || lv.jump {
		return
	}
	lv.jump, lv.contL, lv.contR = true, 0, 0
	if !s.Playing {
		return
	}
	regions, at := st.regions, s.frame
	if la := lv.launch; la != nil {
		if la.Launch == nil {
			return
		}
		regions, at = la.regions, la.pos
	}
	var l, r [1]float32
	for i := range regions {
		mixRegion(&regions[i], l[:], r[:], at, 1)
	}
	lv.contL, lv.contR = l[0]*lv.srcGain, r[0]*lv.srcGain
}

func sameTempo(a, b *model.Project) bool {
	if a.Tempo != b.Tempo || len(a.TempoPoints) != len(b.TempoPoints) {
		return false
	}
	for i := range a.TempoPoints {
		if a.TempoPoints[i] != b.TempoPoints[i] {
			return false
		}
	}
	return true
}

// MuteSource silences a track's clips but not its live input.
func (s *Stream) MuteSource(track string, on bool) {
	if st := s.states[track]; st != nil {
		st.lv.muteSrc = on
	}
}

// chase starts the notes that are already sounding at a position and sets
// controllers to their last value.
func (st *trackState) chase(frame int) {
	if st.inst == nil || st.lv.launch != nil {
		return
	}
	past := st.events[:st.evPos]
	for i := range past {
		e := past[i]
		switch e.kind {
		case evCtl:
			st.play(e)
		case evOn:
			if frame-e.frame > 48000*120 {
				continue
			}
			// the matching off is after the position when none came before it
			held := true
			for j := i + 1; j < len(past); j++ {
				if past[j].id == e.id && past[j].kind == evOff {
					held = false
					break
				}
				if past[j].id == e.id && past[j].kind == evOn {
					held = false
					break
				}
			}
			if held {
				st.play(e)
			}
		}
	}
}

func (lv *liveTrack) measure(l, r []float32) {
	var a, b float64
	for i := range l {
		a += float64(l[i]) * float64(l[i])
		b += float64(r[i]) * float64(r[i])
	}
	lv.rms[0] += a
	lv.rms[1] += b
	lv.rmsN += len(l)
}

// Level is a post-fader reading since the last call, as linear gain.
type Level struct{ PeakL, PeakR, RMSL, RMSR float32 }

// Level reads and resets a track's meter.
func (s *Stream) Level(track string) (x Level) {
	st := s.states[track]
	if st == nil {
		return
	}
	x.PeakL, x.PeakR = st.peak[0], st.peak[1]
	st.peak = [2]float32{}
	if n := float64(st.lv.rmsN); n > 0 {
		x.RMSL, x.RMSR = float32(math.Sqrt(st.lv.rms[0]/n)), float32(math.Sqrt(st.lv.rms[1]/n))
	}
	st.lv.rms, st.lv.rmsN = [2]float64{}, 0
	return
}

// Tap returns the post-fader signal of a track from the last block.
func (s *Stream) Tap(track string, n int) (l, r []float32) {
	if st := s.states[track]; st != nil {
		return st.l[:n], st.r[:n]
	}
	return nil, nil
}

// FrameAt is the engine frame of a beat, and BeatAt the reverse.
func (s *Stream) FrameAt(beat float64) int { return s.toFrame(beat) }

// BeatAt is the beat at an engine frame. Before the song start it is negative.
func (s *Stream) BeatAt(frame int) float64 {
	if sec := s.start + float64(frame)/s.fs; sec < 0 {
		return sec * s.tm.BPM(0) / 60
	}
	return s.beatAt(frame)
}

// Tempo is the tempo at a beat.
func (s *Stream) Tempo(beat float64) float64 { return s.tm.BPM(math.Max(0, beat)) }

// Project is the project this stream was built from. Do not change it.
func (s *Stream) Project() *model.Project { return s.p }

// Rate is the sample rate.
func (s *Stream) Rate() int { return s.opt.SampleRate }

// SeekFrame is Seek by engine frame.
func (s *Stream) SeekFrame(f int) {
	for _, st := range s.order {
		if st.lv.launch == nil {
			s.breakAt(st)
		}
	}
	s.frame = f
	for _, st := range s.order {
		st.evPos = st.seekEvents(f)
		if st.lv.launch != nil {
			continue
		}
		st.releaseAll()
		if s.Playing {
			st.chase(f)
		}
	}
}

// ---- clip launcher ----

// Launch is one clip prepared to loop on its own, away from the song timeline.
type Launch struct {
	Clip    string
	Frames  int // loop length
	events  []event
	regions []region
}

type launch struct {
	*Launch    // nil = the track is silent
	pos, evPos int
	loops      int
}

// PrepareLaunch builds a clip for launching. Call it off the audio goroutine.
func (s *Stream) PrepareLaunch(ctx context.Context, track, clip string, bpm float64) (*Launch, error) {
	t := s.p.Track(track)
	c, owner := s.p.FindClip(clip)
	if t == nil || c == nil || owner == nil {
		return nil, nil
	}
	p := *s.p
	p.Tempo, p.TempoPoints = bpm, nil
	cc, tt := *c, *t
	cc.Start, cc.Muted = 0, false
	tt.Clips = []*model.Clip{&cc}
	toFrame := func(b float64) int { return int(math.Round(b * 60 / bpm * s.fs)) }
	l := &Launch{Clip: clip, Frames: max(64, toFrame(cc.Length))}
	if t.Kind == "audio" {
		budget := tuneMemoryBytes
		res := &Result{}
		var err error
		cache := map[string]*audio.Buffer{}
		l.regions, err = buildRegions(ctx, &p, &tt, toFrame, func(id string) *audio.Buffer {
			if b, ok := cache[id]; ok {
				return b
			}
			cache[id] = resampled(s.p, id, s.opt.SampleRate, s.load)
			return cache[id]
		}, s.fs, &budget, res)
		return l, err
	}
	l.events = buildEvents(&p, &tt, toFrame)
	return l, nil
}

// Launch replaces what a track plays from the next block on. nil silences it.
func (s *Stream) Launch(track string, l *Launch) {
	if st := s.states[track]; st != nil {
		s.breakAt(st)
		st.releaseAll()
		st.lv.launch = &launch{Launch: l}
	}
}

// Unlaunch returns a track to the arrangement ("" = every track).
func (s *Stream) Unlaunch(track string) {
	for _, st := range s.order {
		if (track == "" || st.t.ID == track) && st.lv.launch != nil {
			s.breakAt(st)
			st.releaseAll()
			st.lv.launch = nil
			st.evPos = st.seekEvents(s.frame)
		}
	}
}

// Launched reports the clip a track is looping, its position in frames and
// how often it has wrapped. on is false while the track plays the arrangement.
func (s *Stream) Launched(track string) (clip string, pos, loops int, on bool) {
	if st := s.states[track]; st != nil && st.lv.launch != nil {
		la := st.lv.launch
		if la.Launch == nil {
			return "", 0, 0, true
		}
		return la.Clip, la.pos, la.loops, true
	}
	return "", 0, 0, false
}

func (s *Stream) renderLaunch(st *trackState, n int) {
	la := st.lv.launch
	if la.Launch == nil || !s.Playing {
		s.renderSpan(st, 0, n, s.frame, nil, &la.evPos, nil)
		return
	}
	for i := 0; i < n; {
		if la.pos >= la.Frames {
			st.releaseAll()
			la.pos, la.evPos = 0, 0
			la.loops++
		}
		end := min(n, i+la.Frames-la.pos)
		s.renderSpan(st, i, end, la.pos-i, la.events, &la.evPos, la.regions)
		la.pos += end - i
		i = end
	}
}

// ---- live note effects ----

// LiveNote is a note that a live note effect wants played now.
type LiveNote struct {
	On    bool
	ID    int // positive, unique while it sounds
	Pitch int
	Vel   float64
	At    int // frames into the block
}

// LiveNoteFX turns held keys into played notes, such as a live arpeggio.
// It runs on the audio goroutine.
type LiveNoteFX interface {
	NoteOn(pitch int, vel float64)
	NoteOff(pitch int)
	// Block covers the beats from..to that n frames will play.
	Block(from, to float64, n int, emit func(LiveNote))
}

// NewLiveNoteFX builds the live side of a track's note effects, or returns nil
// when it has none. Package notefx sets it.
var NewLiveNoteFX func(p *model.Project, t *model.Track) LiveNoteFX
