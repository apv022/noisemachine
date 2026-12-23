package live

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/core"
	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/native"
	"github.com/apv022/noisemachine/internal/render"
)

// Engine serializes control requests and stream construction. Only the pump
// touches player state, and it never waits for a project edit or a client.
type Engine struct {
	project   *core.Engine
	mu        sync.Mutex
	closed    bool
	session   *sessionDevice
	cancel    context.CancelFunc
	done      chan struct{}
	lastError string
}

type sessionDevice struct {
	dev        *native.Device
	p          *player
	period     int
	quit, done chan struct{}
	current    *render.Stream
	rec        *recorder
	meta       *session
}

func New(e *core.Engine) *Engine {
	ctx, cancel := context.WithCancel(context.Background())
	h := &Engine{project: e, cancel: cancel, done: make(chan struct{})}
	id, ch := e.Subscribe()
	go func() {
		defer close(h.done)
		defer e.Unsubscribe(id)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-ch:
				if ev.Type != "state" {
					continue
				}
			case <-tick.C: // also catch a dropped state event
			}
			h.mu.Lock()
			if s := h.session; s != nil && s.current.Project().Revision != e.Revision() {
				if err := h.syncProject(ctx, s); err != nil {
					h.lastError = err.Error()
				}
			}
			h.mu.Unlock()
		}
	}()
	return h
}

func (h *Engine) Close() {
	h.cancel()
	<-h.done
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	h.stopDevice()
}

func (h *Engine) stopDevice() {
	if s := h.session; s != nil {
		if s.meta != nil {
			_, _ = s.finishRecording()
		}
		close(s.quit)
		s.dev.Wake()
		<-s.done
		s.dev.Close()
		h.session = nil
	}
}

// do runs f between blocks. Wait for the acknowledgement before reading results.
func (s *sessionDevice) do(f func(*player)) {
	ack := make(chan struct{})
	s.p.cmds <- func(p *player) { f(p); close(ack) }
	s.dev.Wake()
	<-ack
}

func (h *Engine) build(ctx context.Context, pr *model.Project, fs int, prev *render.Stream) (*render.Stream, error) {
	st := h.project.Store
	load := func(id string) (*audio.Buffer, error) { return st.LoadAsset(pr, id) }
	opt := render.Options{Live: true, SampleRate: fs, Blob: func(id string) ([]byte, error) { return st.LoadBlob(pr, id) }}
	for _, t := range pr.Tracks {
		if t.Kind == "audio" && (t.Monitor == "on" || t.Armed && t.Monitor != "off") {
			opt.Direct = append(opt.Direct, t.ID)
		}
	}
	if prev == nil {
		return render.NewStream(ctx, pr, load, opt)
	}
	return prev.NextSnapshot(ctx, pr, load, opt)
}

func (h *Engine) syncProject(ctx context.Context, s *sessionDevice) error {
	next, err := h.build(ctx, h.project.Project(), s.dev.Info.Rate, s.current)
	if err != nil {
		return err
	}
	s.do(func(p *player) {
		p.next.Store(next)
		p.adopt()
		p.notes.setTargets(p)
		if p.in.ch > 0 {
			p.in.setRoutes(p)
		}
	})
	s.current = next
	h.lastError = ""
	return nil
}

func (h *Engine) open(ctx context.Context, a core.Args) error {
	pr := h.project.Project()
	cfg := native.Config{Backend: a.String("backend"), Rate: a.Int("rate"), Period: a.Int("period")}
	if cfg.Rate == 0 {
		cfg.Rate = pr.SampleRate
	}
	if cfg.Period == 0 {
		cfg.Period = 256
	}
	for key, dest := range map[string]*string{"output": &cfg.Playback, "input": &cfg.Capture} {
		id := a.String(key)
		if id == "" {
			continue
		}
		b, name := native.SplitID(id)
		if b == "" || (cfg.Backend != "" && cfg.Backend != b) {
			return core.Errf("invalid", "%s must be a device ID for the chosen backend", key)
		}
		cfg.Backend = b
		*dest = name
		if key == "input" {
			cfg.InChannels = 2
		}
	}
	if cfg.Backend == native.Pulse || cfg.Backend == "" {
		cfg.Periods = 4
		// At small periods Pulse needs headroom on both streams. Keep the
		// requested block size. Do not lengthen already large device queues.
		if cfg.InChannels > 0 && cfg.Period <= 256 {
			cfg.Periods = 6
		}
	}
	d, err := native.Open(cfg)
	if err != nil {
		return err
	}
	st, err := h.build(ctx, pr, d.Info.Rate, nil)
	if err != nil {
		d.Close()
		return err
	}
	p := newPlayer(d.Info.Rate)
	p.next.Store(st)
	p.adopt()
	p.notes.setTargets(p)
	p.set.StopAtEnd = true
	if ch := d.Info.InChannels; ch > 0 {
		p.in.open(ch, newInputBuffers(ch, d.Info.Rate))
		p.in.setRoutes(p)
	}
	s := &sessionDevice{dev: d, p: p, period: cfg.Period, current: st, quit: make(chan struct{}), done: make(chan struct{})}
	p.k = int64(d.Write(make([]float32, 2*s.queueFrames())))
	if err = d.Start(); err != nil {
		d.Close()
		return err
	}
	h.stopDevice()
	h.session = s
	h.lastError = ""
	go s.pump()
	return nil
}

// Keep extra headroom for a busy desktop during playback. Monitoring uses a
// shorter queue. The device period itself stays at the requested size.
func (s *sessionDevice) queueFrames() int {
	if s.dev.Info.HasIn {
		return 5 * s.period
	}
	return 12 * s.period
}

// Pulse returns timing updates independently. Count a pair only when both
// endpoints advanced so a stalled callback cannot vote more than once.
type clockFilter struct {
	samples             [3]float64
	inputSeq, outputSeq uint32
	count               int
	value               float64
}

func (f *clockFilter) update(x float64, input, output uint32) float64 {
	if input != f.inputSeq && output != f.outputSeq {
		f.inputSeq, f.outputSeq = input, output
		f.samples[f.count%len(f.samples)] = x
		f.count++
		a := f.samples
		n := min(f.count, len(a))
		slices.Sort(a[:n])
		f.value = a[n/2]
	}
	return f.value
}

func (s *sessionDevice) pump() {
	runtime.LockOSThread()
	// Exit with this OS thread locked so other work cannot inherit its FP mode.
	defer close(s.done)
	native.NoDenormals()
	d, p := s.dev, s.p
	ch := d.Info.InChannels
	raw := make([]float32, maxBlock*ch)
	out := make([]float32, 2*s.period)
	var deltaClock clockFilter
	for {
		select {
		case <-s.quit:
			return
		default:
		}
		// Service commands even when a device is suspended or the queue is full.
		select {
		case f := <-p.cmds:
			f(p)
		default:
		}
		stats := d.Stats()
		target := min(16384, max(s.queueFrames(), stats.MaxRequest+s.period))
		if d.FillOut() >= target {
			d.Wait(10)
			continue
		}
		z, n := d.ClockOut()
		iz, in := d.ClockIn()
		// Filter the relative offset, not the two time origins independently.
		// A delayed PulseAudio callback can move both clocks by the same amount.
		if n != 0 && in != 0 {
			iz = z - deltaClock.update(z-iz, in, n)
		}
		p.tm = timing{valid: n != 0, outZero: z, inValid: in != 0, inZero: iz, silence: stats.Silence}
		got := d.Read(raw)
		p.notes.last, p.notes.now = p.notes.now, native.Now()
		p.block(s.period, raw[:got*ch], ch)
		// Elapsed render time as a fraction of the period, smoothed over blocks.
		p.load += .05 * ((native.Now()-p.notes.now)*p.fs/float64(s.period) - p.load)
		for i := 0; i < s.period; i++ {
			out[2*i], out[2*i+1] = p.outL[i], p.outR[i]
		}
		d.Write(out)
	}
}

type Status struct {
	RenderLoad  float64           `json:"renderLoad"`
	Launched    map[string]string `json:"launched,omitempty"`
	Recording   bool              `json:"recording"`
	Session     string            `json:"session,omitempty"`
	Counting    bool              `json:"countingIn"`
	QueueFrames int               `json:"queueFrames"`
	Open        bool              `json:"open"`
	Playing     bool              `json:"playing"`
	Beat        float64           `json:"beat"`
	Revision    int64             `json:"revision"`
	Device      native.Info       `json:"device"`
	Stats       native.Stats      `json:"stats"`
	Output      render.Level      `json:"output"`
	Tracks      []trackLevel      `json:"tracks"`
	Error       string            `json:"error,omitempty"`
}

func (s *sessionDevice) status() Status {
	st := Status{QueueFrames: s.queueFrames(), Open: true, Device: s.dev.Info, Revision: s.current.Project().Revision, Tracks: make([]trackLevel, model.MaxTracks)}
	s.do(func(p *player) {
		st.RenderLoad = p.load
		st.Playing = p.playing
		st.Recording, st.Counting = p.recording, p.countLeft > 0
		f, _ := p.heard(p.k)
		if p.playing && p.tm.valid {
			f, _ = p.heard(min(p.k, p.outAt(native.Now())))
		}
		if !p.playing {
			f = p.s.Frame()
		}
		st.Beat = p.s.BeatAt(max(0, f))
		st.Output = p.met.output
		for _, t := range p.s.Project().Tracks {
			if clip, _, _, on := p.s.Launched(t.ID); on && clip != "" {
				if st.Launched == nil {
					st.Launched = map[string]string{}
				}
				st.Launched[t.ID] = clip
			}
		}
		st.Tracks = st.Tracks[:copy(st.Tracks, p.met.tracks[:p.met.count])]
		st.Stats = s.dev.Stats()
	})
	return st
}

func (h *Engine) Status() Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.session == nil {
		return Status{}
	}
	st := h.session.status()
	st.Error = h.lastError
	return st
}

func (h *Engine) LiveCommand(ctx context.Context, name string, a core.Args) (any, error) {
	if name == "audio.status" {
		return h.Status(), nil
	}
	if name == "audio.devices" {
		return native.Devices(a.String("backend"), a.Bool("capture"))
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, errors.New("live engine closed")
	}
	if h.session != nil && h.session.meta != nil {
		switch name {
		case "transport.stop":
			return h.session.finishRecording()
		case "audio.close", "audio.set", "transport.record", "transport.play", "transport.seek":
			return nil, core.Errf("invalid", "stop the recording with transport stop first")
		}
	}
	if name == "audio.close" {
		h.stopDevice()
		return Status{}, nil
	}
	if name == "audio.set" || (h.session == nil && name == "transport.play") {
		if err := h.open(ctx, a); err != nil {
			return nil, err
		}
	}
	s := h.session
	if s == nil {
		return nil, core.Errf("unavailable", "open a device with audio set first")
	}
	if s.current.Project().Revision != h.project.Revision() {
		if err := h.syncProject(ctx, s); err != nil {
			return nil, err
		}
	}
	id := a.String("track")
	t := s.current.Project().Track(id)
	switch name {
	case "audio.set":
	case "transport.record":
		return h.beginRecording(ctx, s, a)
	case "audio.test":
		return s.testClick(ctx)
	case "launcher.play":
		if err := s.launch(ctx, a); err != nil {
			return nil, err
		}
	case "transport.play":
		s.do(func(p *player) {
			f := p.s.Frame()
			if a.Has("beat") {
				f = p.s.FrameAt(a.Float("beat"))
			}
			p.set.MetroPlay = a.Bool("click")
			p.play(f)
		})
	case "transport.seek":
		s.do(func(p *player) { p.seek(p.s.FrameAt(a.Float("beat"))) })
	case "transport.stop":
		s.do(func(p *player) { p.stop() })
	case "live.note":
		if t == nil || t.Kind != "instrument" {
			return nil, core.Errf("invalid", "select an instrument track")
		}
		ev := liveEvent{track: id, key: a.Int("pitch"), val: a.Float("velocity"), kind: evNoteOn}
		if ev.val == 0 {
			ev.kind = evNoteOff
		}
		s.do(func(p *player) { p.notes.push(p, ev) })
	case "live.control":
		target, v := a.String("target"), a.Float("value")
		if t == nil || strings.HasPrefix(target, "send/") {
			return nil, core.Errf("invalid", "invalid live target")
		}
		prm, err := s.current.Project().AutomationParam(t, target)
		if err != nil || (!a.Bool("release") && (!a.Has("value") || prm.Check(v) != nil)) {
			return nil, core.Errf("invalid", "invalid track or mixer value")
		}
		s.do(func(p *player) {
			if a.Bool("release") {
				p.s.Unpoke(id, target)
			} else {
				p.s.Poke(id, target, v)
			}
		})
	default:
		return nil, core.Errf("invalid", "unknown live action")
	}
	return s.status(), nil
}
