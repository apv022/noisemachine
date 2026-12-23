package render

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

// Stream is the audio engine. The offline renderer and the live engine both
// drive it block by block, so what you hear is what you export.
//
// A Stream belongs to one goroutine. To apply an edit while it runs, call
// Next from any goroutine to prepare a successor, then Adopt on the audio
// goroutine: instruments and effects that did not change keep their state.
type Stream struct {
	p       *model.Project
	tm      *model.TempoMap
	opt     Options
	fs      float64
	load    AssetLoader
	order   []*trackState
	states  map[string]*trackState
	levels  [][]*trackState
	master  *trackState
	extras  []region
	clicks  []clickEv
	click   clickState
	scale   []int
	start   float64 // seconds on the song timeline at frame 0
	frame   int
	latency int
	res     *Result
	// Playing is false while a live transport is stopped: clips and notes stay
	// silent but effects, live input and live notes keep sounding.
	Playing    bool
	OutL, OutR []float32
	adopt      []func()
	extraTail  float64
	soloActive bool
	live       liveStream
}

type region struct {
	hitStart, hitEnd, hitShift int
	tuned                      *audio.Buffer
	tunedFrom                  int
	tuneLo, tuneHi, tuneFade   int
	startF, endF               int
	buf                        *audio.Buffer
	offsetF                    float64
	rate                       float64
	gain                       float64
	fadeIn                     int
	fadeOut                    int
	shapeIn, shapeOut          string
	reverse                    bool
	loopF                      int
	env                        []model.GainPoint
	envFS                      float64
	invert                     bool
	mode                       string
	dc                         [2]float64
}

type insert struct {
	id     string
	sig    string
	fx     dsp.Effect
	ctx    dsp.ContextUser
	tempo  bool // reads the tempo from SetParams
	mix    float64
	bypass bool
	base   dsp.Params
	live   dsp.Params // scratch for automated params
	wet    bool
	lat    int
	fxLat  int // the effect's own latency, also while bypassed
	dry    [2][]float32
	dryDly *delayBuf
	side   *trackState
}

type lane struct {
	target string // gain, pan, inst/x, fx/id/x, fx/id/mix, send/id/level
	fx     string // insert id
	name   string // parameter name
	pts    []model.AutoPoint
}

type edge struct {
	dst    *trackState
	send   *model.Send // nil = main output
	on     bool
	level  float64
	cur    float64
	delay  *delayBuf
	tl, tr []float32
	part   string // instrument part output
}

type trackState struct {
	t          *model.Track
	isBus      bool
	inst       dsp.Instrument
	instSig    string
	instBase   dsp.Params
	instCtx    dsp.ContextUser
	events     []event
	evPos      int
	sounding   map[int]bool
	regions    []region
	inserts    []*insert
	lanes      []*lane
	gain       float64
	groupGain  float64
	pan        float64
	trim       float32
	width      float64
	curG       [2]float64
	audible    bool
	edges      []*edge
	parts      map[string]*edge
	l, r       []float32
	inL, inR   []float32
	liveL      []float32
	liveR      []float32
	hasLive    bool
	dryL, dryR []float32
	latency    int
	arrive     int
	inArrive   int
	meter      []float32
	meterAcc   float32
	meterCnt   int
	peak       [2]float32
	order      int
	instAuto   bool
	ctx        dsp.Context
	mu         sync.Mutex // guards inL/inR while siblings mix into this bus
	stemW      int
	dryW       int
	lv         liveTrack
}

type delayBuf struct {
	n    int
	bufL []float32
	bufR []float32
	pos  int
}

const tuneMemoryBytes = 512 << 20

// ClipAudio prepares a clip whose sound can't be read straight from its asset
// (time stretch, formant-preserving pitch, warps, note edits, comps). It
// returns stereo audio at the engine rate whose first frame is the clip start,
// before clip gain and fades, or nil to use the asset directly. Package clipfx
// sets it from init and caches results.
var ClipAudio func(ctx context.Context, p *model.Project, t *model.Track, c *model.Clip, get func(id string) *audio.Buffer, fs int) (*audio.Buffer, error)

func sigOf(v ...any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// NewStream builds the engine. opt.StartBeat and opt.Preroll place frame 0.
func NewStream(ctx context.Context, p *model.Project, load AssetLoader, opt Options) (*Stream, error) {
	return newStream(ctx, p, load, opt, nil)
}

// Next prepares a stream for an edited project that continues from s.
func (s *Stream) Next(ctx context.Context, p *model.Project) (*Stream, error) {
	return newStream(ctx, p, s.load, s.opt, s)
}

// NextSnapshot prepares an edit whose newly imported assets belong to p.
func (s *Stream) NextSnapshot(ctx context.Context, p *model.Project, load AssetLoader, opt Options) (*Stream, error) {
	opt.SampleRate, opt.StartBeat, opt.Preroll = s.opt.SampleRate, s.opt.StartBeat, s.opt.Preroll
	return newStream(ctx, p, load, opt, s)
}

// NextWith is Next with changed options. The sample rate and start must stay.
func (s *Stream) NextWith(ctx context.Context, p *model.Project, opt Options) (*Stream, error) {
	opt.SampleRate, opt.StartBeat, opt.Preroll = s.opt.SampleRate, s.opt.StartBeat, s.opt.Preroll
	return newStream(ctx, p, s.load, opt, s)
}

func newStream(ctx context.Context, p *model.Project, load AssetLoader, opt Options, prev *Stream) (*Stream, error) {
	if opt.SampleRate == 0 {
		opt.SampleRate = p.SampleRate
	}
	if opt.SampleRate < 8000 || opt.SampleRate > 192000 {
		return nil, fmt.Errorf("sample rate %d not supported", opt.SampleRate)
	}
	fs := float64(opt.SampleRate)
	s := &Stream{p: p, tm: p.TempoMap(), opt: opt, fs: fs, load: load, states: map[string]*trackState{}, Playing: true,
		res:  &Result{SampleRate: opt.SampleRate, MeterBlock: opt.MeterBlock, GainReduction: map[string]float64{}},
		OutL: make([]float32, chunk), OutR: make([]float32, chunk), scale: model.Scales[p.Scale]}
	startSec := s.beatSec(opt.StartBeat)
	s.start = startSec - opt.Preroll
	s.res.StartSec = startSec
	if opt.MeterBlock > 0 {
		s.res.Meters = map[string][]float32{}
	}
	getAsset := s.assetGetter()

	soloSet, muteSet := map[string]bool{}, map[string]bool{}
	for _, id := range opt.Solo {
		soloSet[id] = true
	}
	for _, id := range opt.Mute {
		muteSet[id] = true
	}
	groups := map[string]*model.Group{}
	for _, g := range p.Groups {
		groups[g.ID] = g
	}
	for i, t := range p.AllTracks() {
		st := &trackState{t: t, isBus: t.Kind == "bus" || t.Kind == "master", gain: t.Gain, pan: t.Pan, order: i,
			trim: float32(dsp.DBToGain(t.Trim)), width: 1, sounding: map[int]bool{}}
		if t.Polarity {
			st.trim = -st.trim
		}
		if t.Width != nil {
			st.width = *t.Width
		}
		if g := groups[t.Group]; g != nil {
			st.groupGain = g.Gain
			if g.Mute {
				muteSet[t.ID] = true
			}
			if g.Solo {
				soloSet[t.ID] = true
			}
		}
		st.l, st.r = make([]float32, chunk), make([]float32, chunk)
		st.liveL, st.liveR = make([]float32, chunk), make([]float32, chunk)
		if st.isBus {
			st.inL, st.inR = make([]float32, chunk), make([]float32, chunk)
		}
		if opt.Stems == "dry" || opt.Stems == "both" {
			st.dryL, st.dryR = make([]float32, chunk), make([]float32, chunk)
		}
		s.states[t.ID] = st
		s.order = append(s.order, st)
	}
	s.master = s.states["master"]
	s.markDirect()
	tuneBudget := tuneMemoryBytes
	for _, st := range s.order {
		var old *trackState
		if prev != nil {
			old = prev.states[st.t.ID]
		}
		if err := s.buildSource(ctx, st, old, getAsset, &tuneBudget); err != nil {
			return nil, err
		}
		if err := s.buildInserts(st, old, getAsset); err != nil {
			return nil, err
		}
		for _, ln := range st.t.Automation {
			if len(ln.Points) == 0 {
				continue
			}
			l := &lane{target: ln.Param, pts: ln.Points}
			if parts := strings.SplitN(ln.Param, "/", 3); parts[0] == "fx" && len(parts) == 3 {
				l.fx, l.name = parts[1], parts[2]
			} else if parts[0] == "inst" {
				l.name = parts[1]
				st.instAuto = true
			}
			st.lanes = append(st.lanes, l)
		}
	}
	s.route()
	s.audibility(soloSet, muteSet)
	s.schedule()
	s.compensate()
	for _, ex := range opt.Extra {
		b := getAsset(ex.Asset)
		if b == nil {
			continue
		}
		sf := s.toFrame(ex.StartBeat)
		s.extras = append(s.extras, region{startF: sf, endF: sf + b.Frames(), buf: b, offsetF: ex.OffsetSec * fs, rate: 1, gain: dsp.DBToGain(ex.GainDB)})
	}
	return s, nil
}

func (s *Stream) toFrame(beat float64) int {
	return int(math.Round((s.beatSec(beat) - s.start) * s.fs))
}

func (s *Stream) beatSec(b float64) float64 {
	if b < 0 {
		return b * 60 / s.tm.BPM(0)
	}
	return s.tm.Seconds(b)
}

func (s *Stream) beatAt(frame int) float64 {
	sec := s.start + float64(frame)/s.fs
	if sec < 0 {
		return 0
	}
	return s.tm.Beat(sec)
}

func (s *Stream) assetGetter() func(string) *audio.Buffer {
	cache := map[string]*audio.Buffer{}
	return func(id string) *audio.Buffer {
		if b, ok := cache[id]; ok {
			return b
		}
		var b *audio.Buffer
		if s.load != nil {
			b = resampled(s.p, id, s.opt.SampleRate, s.load)
			if b == nil {
				s.res.Warnings = append(s.res.Warnings, fmt.Sprintf("asset %s is missing; it renders as silence", id))
			}
		}
		cache[id] = b
		return b
	}
}

func (s *Stream) files(refs map[string]string, get func(string) *audio.Buffer) (map[string]*audio.Buffer, map[string][]byte) {
	au, blobs := map[string]*audio.Buffer{}, map[string][]byte{}
	for slot, id := range refs {
		a := s.p.Asset(id)
		if a == nil {
			continue
		}
		if a.Kind == "blob" {
			if s.opt.Blob != nil {
				if b, err := s.opt.Blob(id); err == nil {
					blobs[slot] = b
					continue
				}
			}
			s.res.Warnings = append(s.res.Warnings, fmt.Sprintf("file %s is missing", id))
		} else if b := get(id); b != nil {
			au[slot] = b
		}
	}
	return au, blobs
}

func (s *Stream) buildSource(ctx context.Context, st, old *trackState, getAsset func(string) *audio.Buffer, budget *int) error {
	t := st.t
	reuse := s.reuseSource(st, old)
	if t.Frozen != "" {
		if b := getAsset(t.Frozen); b != nil && !reuse {
			f := s.toFrame(0)
			st.regions = []region{{startF: f, endF: f + b.Frames(), buf: b, rate: 1, gain: 1}}
		}
		return nil
	}
	if t.Kind == "audio" {
		if reuse {
			return nil
		}
		var err error
		st.regions, err = buildRegions(ctx, s.p, t, s.toFrame, getAsset, s.fs, budget, s.res)
		return err
	}
	if t.Kind != "instrument" || t.Instrument == nil {
		return nil
	}
	in := t.Instrument
	k, ok := catalog.Instrument(in.Type)
	if !ok {
		return fmt.Errorf("unknown instrument %q", in.Type)
	}
	base := dsp.Params(k.Defaults())
	for kk, v := range in.Params {
		base[kk] = v
	}
	st.instBase = base
	if !reuse {
		st.events = buildEvents(s.p, t, s.toFrame)
	}
	st.instSig = sigOf(in.Type, in.Zones, in.Assets, in.Data)
	setup := func() {
		if m, ok := st.inst.(dsp.ModUser); ok {
			var routes []dsp.ModRoute
			for _, x := range in.Mods {
				routes = append(routes, dsp.ModRoute{Source: x.Source, Target: x.Target, Via: x.Via, Amount: x.Amount})
			}
			m.SetMods(routes)
		}
		if u, ok := st.inst.(dsp.TuningUser); ok {
			tn := s.p.Tuning
			if tn == nil {
				u.SetTuning(nil)
			} else {
				u.SetTuning(tn.Hz)
			}
		}
		st.inst.SetParams(base)
		st.instCtx, _ = st.inst.(dsp.ContextUser)
	}
	if old != nil && old.inst != nil && old.instSig == st.instSig {
		same := s.opt.Live && !old.instAuto && len(old.lanesFor("inst/")) == 0 && sigOf(old.t.Instrument, old.tuning()) == sigOf(in, s.p.Tuning)
		st.lv.tuning = s.p.Tuning
		s.adopt = append(s.adopt, func() {
			st.inst = old.inst
			if same && !old.lv.poked {
				st.instCtx = old.instCtx
				return
			}
			setup()
		})
		return nil
	}
	seed := dsp.Hash(uint64(s.p.Seed), hashString(t.ID))
	var zones []dsp.SampleZone
	if k.Zones {
		for _, z := range in.Zones {
			b := getAsset(z.Asset)
			if b == nil {
				continue
			}
			zones = append(zones, sampleZone(z, b, s.fs))
		}
	}
	inst, err := dsp.NewInstrument(in.Type, s.fs, seed, zones)
	if err != nil {
		return err
	}
	st.inst = inst
	st.lv.tuning = s.p.Tuning
	if u, ok := inst.(dsp.AssetUser); ok && len(in.Assets) > 0 {
		au, blobs := s.files(in.Assets, getAsset)
		if err := u.SetAssets(au, blobs); err != nil {
			s.res.Warnings = append(s.res.Warnings, fmt.Sprintf("track %s: %v", t.ID, err))
		}
	}
	if u, ok := inst.(dsp.DataUser); ok && len(in.Data) > 0 {
		u.SetData(in.Data)
	}
	setup()
	return nil
}

func (s *Stream) buildInserts(st, old *trackState, getAsset func(string) *audio.Buffer) error {
	t := st.t
	if t.Frozen != "" {
		return nil
	}
	seed := dsp.Hash(uint64(s.p.Seed), hashString(t.ID))
	tempo := s.tm.BPM(math.Max(0, s.opt.StartBeat))
	st.lv.tempo = tempo
	for _, e := range t.Inserts {
		k, ok := catalog.Effect(e.Type)
		if !ok {
			return fmt.Errorf("unknown effect %q", e.Type)
		}
		base := dsp.Params(k.Defaults())
		for kk, v := range e.Params {
			base[kk] = v
		}
		in := &insert{id: e.ID, mix: e.Mix, bypass: e.Bypass || s.opt.BypassFX, base: base, live: dsp.Params{}}
		in.sig = sigOf(e.Type, e.Assets, e.Data)
		in.dry = [2][]float32{make([]float32, chunk), make([]float32, chunk)}
		var prevIn *insert
		if old != nil {
			for _, o := range old.inserts {
				if o.id == in.id && o.sig == in.sig {
					prevIn = o
				}
			}
		}
		build := func() (dsp.Effect, error) {
			fx, err := dsp.NewEffect(e.Type, s.fs, dsp.Hash(seed, hashString(e.ID)))
			if err != nil {
				return nil, err
			}
			if u, ok := fx.(dsp.AssetUser); ok && len(e.Assets) > 0 {
				au, blobs := s.files(e.Assets, getAsset)
				if err := u.SetAssets(au, blobs); err != nil {
					s.res.Warnings = append(s.res.Warnings, fmt.Sprintf("effect %s: %v", e.ID, err))
				}
			}
			if u, ok := fx.(dsp.DataUser); ok && len(e.Data) > 0 {
				u.SetData(e.Data)
			}
			fx.SetParams(base, tempo)
			return fx, nil
		}
		if prevIn != nil {
			in.fx = prevIn.fx
			_, latent := prevIn.fx.(dsp.Latent)
			in.fxLat = prevIn.fxLat
			if latent && sigOf(prevIn.base) != sigOf(base) {
				// a parameter may change the latency: ask a fresh instance
				fresh, err := build()
				if err != nil {
					return err
				}
				if l := fresh.(dsp.Latent).Latency(); l != prevIn.fxLat {
					in.fx, in.fxLat, prevIn = fresh, l, nil
				}
			}
		} else {
			fx, err := build()
			if err != nil {
				return err
			}
			in.fx = fx
			in.fxLat = in.latencyNow()
		}
		if prevIn != nil {
			fx, o := prevIn.fx, old
			same := s.opt.Live && len(old.lanes) == 0 && sigOf(prevIn.base) == sigOf(base) && old.lv.tempo == tempo
			s.adopt = append(s.adopt, func() {
				if !same || o.lv.poked {
					fx.SetParams(base, tempo)
				}
			})
		}
		_, in.wet = in.fx.(dsp.WetOnly)
		_, in.tempo = in.fx.(*dsp.Delay)
		in.ctx, _ = in.fx.(dsp.ContextUser)
		if st.lv.lean && in.fxLat > maxDirectLatency {
			in.bypass = true
		}
		if !in.bypass {
			in.lat = in.fxLat
			st.latency += in.lat
			if in.lat > 0 && !in.wet {
				in.dryDly = newDelayBuf(in.lat)
			}
		}
		if e.Sidechain != "" {
			in.side = s.states[e.Sidechain]
		}
		st.inserts = append(st.inserts, in)
	}
	return nil
}

func (in *insert) latencyNow() int {
	if l, ok := in.fx.(dsp.Latent); ok {
		return l.Latency()
	}
	return 0
}

func (s *Stream) route() {
	for _, st := range s.order {
		t := st.t
		newEdge := func(id string) *edge {
			return &edge{dst: s.states[id], tl: make([]float32, chunk), tr: make([]float32, chunk), on: true}
		}
		for _, sd := range t.Sends {
			e := newEdge(sd.Bus)
			e.send, e.level, e.cur = sd, sd.Level, dsp.DBToGain(sd.Level)
			st.edges = append(st.edges, e)
		}
		if t.Output != "" {
			st.edges = append(st.edges, newEdge(t.Output))
		}
		for part, bus := range t.Outputs {
			e := newEdge(bus)
			e.part = part
			if st.parts == nil {
				st.parts = map[string]*edge{}
			}
			st.parts[part] = e
		}
	}
}

// audibility applies mute and solo.
func (s *Stream) audibility(soloSet, muteSet map[string]bool) {
	p := s.p
	for _, t := range p.Tracks {
		if t.Solo {
			soloSet[t.ID] = true
		}
	}
	anySolo := len(soloSet) > 0
	s.soloActive = anySolo
	downstream := map[string]bool{}
	var markDown func(id string)
	markDown = func(id string) {
		t := p.Track(id)
		if t == nil || downstream[id] {
			return
		}
		downstream[id] = true
		if t.Output != "" {
			markDown(t.Output)
		}
		for _, sd := range t.Sends {
			markDown(sd.Bus)
		}
		for _, b := range t.Outputs {
			markDown(b)
		}
	}
	for id := range soloSet {
		markDown(id)
	}
	// reach: the track is soloed or feeds (via output or sends) a soloed track.
	memo := map[string]int{}
	var reach func(id string) bool
	reach = func(id string) bool {
		switch memo[id] {
		case 1:
			return true
		case 2, 3:
			return false
		}
		memo[id] = 3 // in progress (cycles are rejected by validation)
		t := p.Track(id)
		ok := false
		if t != nil && t.Kind != "master" {
			ok = soloSet[id] || t.Output != "" && reach(t.Output)
			for _, sd := range t.Sends {
				ok = ok || reach(sd.Bus)
			}
		}
		memo[id] = 2
		if ok {
			memo[id] = 1
		}
		return ok
	}
	for _, st := range s.order {
		t := st.t
		st.audible = !t.Mute && (t.Kind == "master" || !muteSet[t.ID])
		if anySolo && t.Kind != "master" && !downstream[t.ID] {
			// not soloed and not fed by a solo: only paths into a soloed track play
			any := false
			for _, e := range st.edges {
				e.on = e.dst != nil && reach(e.dst.t.ID)
				any = any || e.on
			}
			st.audible = st.audible && any
		}
		st.curG = s.fader(st, st.gain, st.pan)
	}
	if s.opt.Stems != "" {
		for _, st := range s.order {
			if st.t.Kind != "master" && !st.audible {
				s.res.SkippedStems = append(s.res.SkippedStems, st.t.ID)
			}
		}
	}
}

func (s *Stream) fader(st *trackState, db, pan float64) [2]float64 {
	if !st.audible {
		return [2]float64{}
	}
	g := dsp.DBToGain(db + st.groupGain)
	l, r := dsp.PanGains(pan)
	return [2]float64{g * l, g * r}
}

// schedule groups tracks into levels; everything a track depends on (inputs
// and sidechain sources) is in an earlier level.
func (s *Stream) schedule() {
	deps := map[*trackState][]*trackState{}
	for _, st := range s.order {
		for _, e := range st.edges {
			if e.dst != nil {
				deps[e.dst] = append(deps[e.dst], st)
			}
		}
		for _, e := range st.parts {
			if e.dst != nil {
				deps[e.dst] = append(deps[e.dst], st)
			}
		}
		for _, in := range st.inserts {
			if in.side != nil {
				deps[st] = append(deps[st], in.side)
			}
		}
	}
	depth := map[*trackState]int{}
	var visit func(st *trackState, guard int) int
	visit = func(st *trackState, guard int) int {
		if d, ok := depth[st]; ok {
			return d
		}
		d := 0
		if guard < 512 {
			for _, x := range deps[st] {
				if v := visit(x, guard+1) + 1; v > d {
					d = v
				}
			}
		}
		depth[st] = d
		return d
	}
	for _, st := range s.order {
		d := visit(st, 0)
		for len(s.levels) <= d {
			s.levels = append(s.levels, nil)
		}
		s.levels[d] = append(s.levels[d], st)
	}
}

// compensate delays every path so signals line up where they meet.
func (s *Stream) compensate() {
	for _, lv := range s.levels {
		for _, st := range lv {
			st.arrive = st.inArrive + st.latency
			for _, e := range st.edges {
				if e.dst != nil && st.arrive > e.dst.inArrive {
					e.dst.inArrive = st.arrive
				}
			}
			for _, e := range st.parts {
				if e.dst != nil && st.inArrive > e.dst.inArrive {
					e.dst.inArrive = st.inArrive
				}
			}
		}
	}
	for _, st := range s.order {
		for _, e := range st.edges {
			if e.dst != nil && !st.lv.direct {
				e.delay = newDelayBuf(e.dst.inArrive - st.arrive)
			}
		}
		for _, e := range st.parts {
			if e.dst != nil {
				e.delay = newDelayBuf(e.dst.inArrive - st.inArrive)
			}
		}
	}
	s.latency = s.master.arrive
	s.res.LatencyFrames = s.latency
}

// Adopt takes over from prev: position, held notes, meters and the state of
// every unchanged instrument and effect. Call it on the audio goroutine, and
// do not use prev afterwards.
func (s *Stream) Adopt(prev *Stream) {
	for _, f := range s.adopt {
		f()
	}
	s.adopt = nil
	s.frame, s.Playing = prev.frame, prev.Playing
	s.click = prev.click
	if s.opt.Live && !sameTempo(s.p, prev.p) {
		s.frame = s.toFrame(prev.BeatAt(prev.frame)) // stay on the beat
	}
	for id, st := range s.states {
		old := prev.states[id]
		s.adoptLive(st, old, prev)
		if old == nil {
			st.evPos = st.seekEvents(s.frame)
			continue
		}
		st.curG = old.curG // ramps to the new level
		for i, e := range st.edges {
			if i < len(old.edges) && e.send != nil && old.edges[i].send != nil && old.edges[i].send.ID == e.send.ID {
				e.cur = old.edges[i].cur
			}
			if i < len(old.edges) && old.edges[i].dst != nil && e.dst != nil && old.edges[i].dst.t.ID == e.dst.t.ID && e.delay != nil && old.edges[i].delay != nil && old.edges[i].delay.n == e.delay.n {
				e.delay = old.edges[i].delay
			}
		}
		for _, in := range st.inserts {
			for _, o := range old.inserts {
				if o.id == in.id && in.dryDly != nil && o.dryDly != nil && o.dryDly.n == in.dryDly.n {
					in.dryDly = o.dryDly
				}
			}
		}
		st.evPos = st.seekEvents(s.frame)
		if st.inst == nil || st.inst != old.inst {
			continue
		}
		st.sounding = old.sounding
		// stop held notes that the edit removed
		ends := map[int]bool{}
		for _, e := range st.events[st.evPos:] {
			if e.kind == evOff {
				ends[e.id] = true
			}
		}
		for id := range st.sounding {
			if !ends[id] {
				st.inst.NoteOff(id)
				delete(st.sounding, id)
			}
		}
	}
}

func (st *trackState) seekEvents(frame int) int {
	return sort.Search(len(st.events), func(i int) bool { return st.events[i].frame >= frame })
}

// Seek moves the song position. Voices are released; effect tails ring on.
func (s *Stream) Seek(beat float64) {
	s.frame = s.toFrame(beat)
	for _, st := range s.order {
		st.evPos = st.seekEvents(s.frame)
		st.releaseAll()
	}
}

func (st *trackState) releaseAll() {
	if st.inst == nil {
		return
	}
	for id := range st.sounding {
		st.inst.NoteOff(id)
		delete(st.sounding, id)
	}
}

// Stop silences clips and sequenced notes but keeps the engine running.
func (s *Stream) Stop() {
	for _, st := range s.order {
		s.breakAt(st)
		st.releaseAll()
	}
	s.Playing = false
}

// Panic silences every voice, including live ones.
func (s *Stream) Panic() {
	for _, st := range s.order {
		if st.inst != nil {
			st.inst.AllOff()
			clear(st.sounding)
		}
	}
}

// Beat is the song position of the next block at the engine input.
func (s *Stream) Beat() float64 { return s.beatAt(s.frame) }

// Frame is the next frame to process.
func (s *Stream) Frame() int { return s.frame }

// Latency is the delay in frames from engine input to output.
func (s *Stream) Latency() int { return s.latency }

// Warnings lists problems found while building.
func (s *Stream) Warnings() []string { return s.res.Warnings }

// NoteOn plays a live note on a track. ids must be negative so they never
// collide with sequenced notes.
func (s *Stream) NoteOn(track string, id, pitch int, vel float64) {
	if st := s.states[track]; st != nil && st.inst != nil {
		st.inst.NoteOn(id, pitch, vel)
	}
}

// NoteOff ends a live note.
func (s *Stream) NoteOff(track string, id int) {
	if st := s.states[track]; st != nil && st.inst != nil {
		st.inst.NoteOff(id)
	}
}

// Control sends a live controller to a track's instrument.
func (s *Stream) Control(track string, kind, num int, v float64) {
	if st := s.states[track]; st != nil {
		if c, ok := st.inst.(dsp.Controller); ok {
			c.Control(kind, num, v)
		}
	}
}

// Input returns buffers of n frames to fill with live audio for a track. The
// next Process call adds them to the track's source, ahead of its inserts.
func (s *Stream) Input(track string, n int) (l, r []float32) {
	st := s.states[track]
	if st == nil {
		return nil, nil
	}
	st.hasLive = true
	return st.liveL[:n], st.liveR[:n]
}

// Peaks returns and resets the post-fader peak of a track.
func (s *Stream) Peaks(track string) (l, r float32) {
	st := s.states[track]
	if st == nil {
		return 0, 0
	}
	l, r = st.peak[0], st.peak[1]
	st.peak = [2]float32{}
	return
}

// Reports collects live readings from effects, keyed by effect id.
func (s *Stream) Reports() map[string]map[string]float64 {
	out := map[string]map[string]float64{}
	for _, st := range s.order {
		for _, in := range st.inserts {
			if r, ok := in.fx.(dsp.Reporter); ok && !in.bypass {
				out[in.id] = r.Report()
			}
		}
	}
	return out
}

// MaxBlock is the largest block Process accepts.
const MaxBlock = chunk

// Process runs n frames (at most MaxBlock) and leaves the mix in OutL/OutR.
// Tracks run in parallel when the block is big enough to pay for it.
func (s *Stream) Process(n int) {
	for _, st := range s.order {
		if st.isBus {
			clear(st.inL[:n])
			clear(st.inR[:n])
		}
	}
	parallel := s.opt.Run == nil && n >= 256 && runtime.GOMAXPROCS(0) > 1
	for _, lv := range s.levels {
		if s.opt.Run != nil && len(lv) > 1 {
			s.live.level, s.live.n = lv, n
			s.opt.Run(len(lv), s.live.run)
		} else if len(lv) == 1 || !parallel {
			for _, st := range lv {
				s.runTrack(st, n)
			}
		} else {
			var wg sync.WaitGroup
			for _, st := range lv {
				wg.Add(1)
				go func(st *trackState) {
					defer wg.Done()
					s.runTrack(st, n)
				}(st)
			}
			wg.Wait()
		}
		// mix in a fixed order so parallel renders stay bit-identical
		for _, st := range lv {
			s.mixOut(st, n)
		}
	}
	copy(s.OutL[:n], s.master.l[:n])
	copy(s.OutR[:n], s.master.r[:n])
	if s.Playing {
		for i := range s.extras {
			mixRegion(&s.extras[i], s.OutL, s.OutR, s.frame, n)
		}
		if len(s.clicks) > 0 {
			s.click.render(s.clicks, s.OutL, s.OutR, s.frame, n, s.fs, s.p.Metronome.Level)
		}
		s.frame += n
	}
}

// SetClicks turns the metronome on between two beats, or off when end <= start.
func (s *Stream) SetClicks(start, end float64) {
	s.clicks = nil
	if end > start {
		s.clicks = metronomeClicks(s.p, start, end, s.toFrame)
	}
}

func (s *Stream) runTrack(st *trackState, n int) {
	clear(st.l[:n])
	clear(st.r[:n])
	if st.isBus {
		copy(st.l[:n], st.inL[:n])
		copy(st.r[:n], st.inR[:n])
	} else {
		s.renderSource(st, n)
	}
	if s.opt.Live {
		s.finishSource(st, n)
	}
	if st.hasLive {
		for i := 0; i < n; i++ {
			st.l[i] += st.liveL[i]
			st.r[i] += st.liveR[i]
		}
		st.hasLive = false
	}
	if st.trim != 1 {
		for i := 0; i < n; i++ {
			st.l[i] *= st.trim
			st.r[i] *= st.trim
		}
	}
	if st.dryL != nil {
		copy(st.dryL[:n], st.l[:n])
		copy(st.dryR[:n], st.r[:n])
	}
	s.processChain(st, n)
}

func (s *Stream) renderSource(st *trackState, n int) {
	if st.lv.launch != nil {
		s.renderLaunch(st, n)
		return
	}
	s.renderSpan(st, 0, n, s.frame, st.events, &st.evPos, st.regions)
}

// renderSpan plays events and regions into frames i to n of the block. f0 is
// the position of block frame 0 on their timeline.
func (s *Stream) renderSpan(st *trackState, i, n, f0 int, events []event, evPos *int, regions []region) {
	from := i
	if st.inst != nil {
		for i < n {
			blockEnd := min(i+block, n)
			if s.Playing {
				for *evPos < len(events) && events[*evPos].frame <= f0+i {
					st.play(events[*evPos])
					*evPos++
				}
				if *evPos < len(events) {
					if nf := events[*evPos].frame - f0; nf > i && nf < blockEnd {
						blockEnd = nf
					}
				}
				if st.instAuto && (s.frame+i)%block == 0 {
					pp := st.lv.scratch()
					for k, v := range st.instBase {
						pp[k] = v
					}
					beat := s.beatAt(s.frame + i)
					for _, ln := range st.lanes {
						if strings.HasPrefix(ln.target, "inst/") {
							pp[ln.name] = LaneValue(ln.pts, beat)
						}
					}
					st.inst.SetParams(pp)
				}
			}
			if st.instCtx != nil {
				s.context(st, i, nil, 0, 0)
				st.instCtx.SetContext(&st.ctx)
			}
			if pi, ok := st.inst.(dsp.PartsInstrument); ok && st.parts != nil {
				a, b := i, blockEnd
				pi.ProcessParts(st.l[a:b], st.r[a:b], func(name string) ([]float32, []float32) {
					if e := st.parts[name]; e != nil {
						return e.tl[a:b], e.tr[a:b]
					}
					return nil, nil
				})
			} else {
				st.inst.Process(st.l[i:blockEnd], st.r[i:blockEnd])
			}
			i = blockEnd
		}
	}
	if s.Playing {
		for k := range regions {
			mixRegion(&regions[k], st.l[from:n], st.r[from:n], f0+from, n-from)
		}
	}
}

func (st *trackState) play(e event) {
	switch e.kind {
	case evOn:
		st.sounding[e.id] = true
		if x, ok := st.inst.(dsp.ExprInstrument); ok && e.expr != (dsp.Expr{}) {
			x.NoteOnExpr(e.id, e.pitch, e.vel, e.expr)
			return
		}
		st.inst.NoteOn(e.id, e.pitch, e.vel)
	case evOff:
		delete(st.sounding, e.id)
		st.inst.NoteOff(e.id)
	case evCtl:
		if c, ok := st.inst.(dsp.Controller); ok {
			c.Control(e.ctl, e.pitch, e.vel)
		}
	}
}

func (s *Stream) context(st *trackState, at int, side *trackState, a, b int) {
	beat := s.beatAt(s.frame)
	if s.Playing && at > 0 {
		beat = s.beatAt(s.frame + at)
	}
	st.ctx = dsp.Context{FS: s.fs, Tempo: s.tm.BPM(beat), Beat: beat, Playing: s.Playing, KeyRoot: s.p.KeyRoot, Scale: s.scale}
	if side != nil {
		st.ctx.SideL, st.ctx.SideR = side.l[a:b], side.r[a:b]
	}
}

func (s *Stream) processChain(st *trackState, n int) {
	hasLanes := len(st.lanes) > 0
	for bs := 0; bs < n; bs += block {
		be := min(bs+block, n)
		beat := 0.0
		if hasLanes {
			beat = s.beatAt(s.frame + bs)
		}
		for _, in := range st.inserts {
			if in.bypass {
				continue
			}
			mix := in.mix
			if hasLanes {
				used := false
				for _, ln := range st.lanes {
					if ln.fx != in.id {
						continue
					}
					v := LaneValue(ln.pts, beat)
					if ln.name == "mix" {
						mix = v
						continue
					}
					if !used {
						used = true
						for k, v := range in.base {
							in.live[k] = v
						}
					}
					in.live[ln.name] = v
				}
				if used {
					in.fx.SetParams(in.live, s.tm.BPM(beat))
				} else if in.tempo {
					in.fx.SetParams(in.base, s.tm.BPM(beat))
				}
			}
			l, r := st.l[bs:be], st.r[bs:be]
			if in.ctx != nil {
				s.context(st, bs, in.side, bs, be)
				in.ctx.SetContext(&st.ctx)
			}
			if !in.wet && mix >= 1 {
				if in.dryDly != nil {
					dl, dr := in.dry[0][bs:be], in.dry[1][bs:be]
					copy(dl, l)
					copy(dr, r)
					in.dryDly.process(dl, dr)
				}
				in.fx.Process(l, r)
				continue
			}
			dl, dr := in.dry[0][bs:be], in.dry[1][bs:be]
			copy(dl, l)
			copy(dr, r)
			in.fx.Process(l, r)
			if in.wet {
				for i := range l {
					l[i] = dl[i] + float32(mix)*l[i]
					r[i] = dr[i] + float32(mix)*r[i]
				}
				continue
			}
			in.dryDly.process(dl, dr) // the dry path waits for a latent effect
			for i := range l {
				l[i] = dl[i]*float32(1-mix) + l[i]*float32(mix)
				r[i] = dr[i]*float32(1-mix) + r[i]*float32(mix)
			}
		}
		if st.width != 1 {
			w := float32(st.width)
			for i := bs; i < be; i++ {
				m, d := (st.l[i]+st.r[i])*0.5, (st.l[i]-st.r[i])*0.5*w
				st.l[i], st.r[i] = m+d, m-d
			}
		}
		g, pan := st.gain, st.pan
		if hasLanes {
			for _, ln := range st.lanes {
				switch ln.target {
				case "gain":
					g = LaneValue(ln.pts, beat)
				case "pan":
					pan = LaneValue(ln.pts, beat)
				}
			}
		}
		cnt := float64(be - bs)
		// pre-fader sends tap here
		for _, e := range st.edges {
			if e.send == nil {
				continue
			}
			lvl := e.send.Level
			for _, ln := range st.lanes {
				if ln.target == "send/"+e.send.ID+"/level" {
					lvl = LaneValue(ln.pts, beat)
				}
			}
			e.level = lvl
			if e.send.Pre {
				s.tapSend(st, e, bs, be)
			}
		}
		target := s.fader(st, g, pan)
		if st.lv.glide > 0 {
			target = st.lv.approach(st.curG, target, be-bs, s.fs)
		}
		dL, dR := (target[0]-st.curG[0])/cnt, (target[1]-st.curG[1])/cnt
		gl, gr := st.curG[0], st.curG[1]
		for i := bs; i < be; i++ {
			gl += dL
			gr += dR
			st.l[i] = float32(float64(st.l[i]) * gl)
			st.r[i] = float32(float64(st.r[i]) * gr)
		}
		st.curG = target
		for _, e := range st.parts {
			for i := bs; i < be; i++ {
				e.tl[i] *= float32(target[0])
				e.tr[i] *= float32(target[1])
			}
		}
		for _, e := range st.edges {
			if e.send != nil && !e.send.Pre {
				s.tapSend(st, e, bs, be)
			}
		}
		if st.dryL != nil {
			// dry stem: source with fader/pan, no inserts
			for i := bs; i < be; i++ {
				st.dryL[i] = float32(float64(st.dryL[i]) * target[0])
				st.dryR[i] = float32(float64(st.dryR[i]) * target[1])
			}
		}
	}
	if s.opt.Live {
		st.lv.measure(st.l[:n], st.r[:n])
	}
	for i := 0; i < n; i++ {
		if a := abs32(st.l[i]); a > st.peak[0] {
			st.peak[0] = a
		}
		if a := abs32(st.r[i]); a > st.peak[1] {
			st.peak[1] = a
		}
	}
}

func (s *Stream) tapSend(st *trackState, e *edge, bs, be int) {
	target := dsp.DBToGain(e.level)
	if !e.on || e.dst == nil || !st.audible && !st.fading() {
		clear(e.tl[bs:be])
		clear(e.tr[bs:be])
		e.cur = target
		return
	}
	g, d := e.cur, (target-e.cur)/float64(be-bs)
	for i := bs; i < be; i++ {
		g += d
		e.tl[i] = st.l[i] * float32(g)
		e.tr[i] = st.r[i] * float32(g)
	}
	e.cur = target
}

func (s *Stream) mixOut(st *trackState, n int) {
	add := func(e *edge, l, r []float32) {
		dl, dr := e.dst.inL[:n], e.dst.inR[:n]
		for i := range dl {
			dl[i] += l[i]
			dr[i] += r[i]
		}
	}
	for _, e := range st.edges {
		if e.dst == nil || !e.on || !st.audible && !st.fading() {
			continue
		}
		if e.send == nil {
			if e.delay == nil {
				add(e, st.l, st.r)
				continue
			}
			copy(e.tl[:n], st.l[:n]) // delay a copy so stems stay undelayed
			copy(e.tr[:n], st.r[:n])
		}
		e.delay.process(e.tl[:n], e.tr[:n])
		add(e, e.tl, e.tr)
	}
	for _, e := range st.parts {
		if e.dst != nil && st.audible {
			e.delay.process(e.tl[:n], e.tr[:n])
			add(e, e.tl, e.tr)
		}
		clear(e.tl[:n])
		clear(e.tr[:n])
	}
}

// LaneValue evaluates automation points at a beat.
func LaneValue(pts []model.AutoPoint, beat float64) float64 {
	if len(pts) == 0 {
		return 0
	}
	if beat <= pts[0].Beat {
		return pts[0].Value
	}
	last := pts[len(pts)-1]
	if beat >= last.Beat {
		return last.Value
	}
	i := sort.Search(len(pts), func(i int) bool { return pts[i].Beat > beat }) - 1
	a, b := pts[i], pts[i+1]
	if a.Curve == "step" || b.Beat == a.Beat {
		return a.Value
	}
	t := (beat - a.Beat) / (b.Beat - a.Beat)
	switch a.Curve {
	case "smooth":
		t = t * t * (3 - 2*t)
	case "exp":
		t = t * t * t
	case "log":
		t = 1 - (1-t)*(1-t)*(1-t)
	}
	return a.Value + (b.Value-a.Value)*t
}
