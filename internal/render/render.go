// Package render is the single authoritative audio engine. Exports, stems,
// previews and the browser's playback buffers all come from here.
package render

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

// AssetLoader returns decoded audio for an asset id (nil if missing).
type AssetLoader func(id string) (*audio.Buffer, error)

// Options control a render.
type Options struct {
	SampleRate  int
	StartBeat   float64 // may be negative only for count-in clicks
	EndBeat     float64 // <= 0 means the end of the song
	TailMode    string  // "auto" (default), "none" or "fixed"
	TailSeconds float64 // max tail for auto, exact for fixed
	Metronome   bool
	Solo        []string // render only these tracks (plus their buses)
	Mute        []string // additionally mute these tracks
	Stems       string   // "", "processed", "dry", "both"
	MeterBlock  int      // frames per meter value (0 = no meters)
	Preroll     float64  // seconds rendered and discarded before StartBeat
	Extra       []Extra  // raw assets mixed into the output (audition A/B)
	Progress    func(done float64)
	BypassFX    bool // render with every insert bypassed (A/B checks)
}

// Extra is a raw asset mixed into the output, e.g. the original take
// auditioned against its transcription.
type Extra struct {
	Asset     string
	StartBeat float64
	OffsetSec float64
	GainDB    float64
}

// Sink receives rendered blocks. kind is "mix", "stem" or "dry"; id is a track id.
type Sink interface {
	Write(kind, id string, l, r []float32) error
}

// Result summarises a render.
type Result struct {
	SampleRate    int                  `json:"sampleRate"`
	Frames        int                  `json:"frames"`
	MusicFrames   int                  `json:"musicFrames"`
	TailFrames    int                  `json:"tailFrames"`
	StartSec      float64              `json:"startSec"`
	LatencyFrames int                  `json:"latencyFrames"`
	RenderSec     float64              `json:"renderSec"`
	Meters        map[string][]float32 `json:"meters,omitempty"`
	MeterBlock    int                  `json:"meterBlock,omitempty"`
	Warnings      []string             `json:"warnings,omitempty"`
	GainReduction map[string]float64   `json:"gainReductionDb,omitempty"`
	// SkippedStems lists tracks that were muted or silenced by solo, so no stem file was written for them.
	SkippedStems []string `json:"skippedStems,omitempty"`
}

// ErrCancelled is returned when the context is cancelled.
var ErrCancelled = errors.New("render cancelled")

const block = 64
const chunk = 2048

type event struct {
	frame int
	on    bool
	id    int
	pitch int
	vel   float64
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
	reverse                    bool
	loopF                      int
}

type insert struct {
	id     string
	fx     dsp.Effect
	mix    float64
	bypass bool
	base   dsp.Params
	wet    bool
	lat    int
	dry    [2][]float32
}

type lane struct {
	target string // gain, pan, inst/x, fx/id/x, fx/id/mix, send/id/level
	pts    []model.AutoPoint
	frames []int
}

type trackState struct {
	t           *model.Track
	isBus       bool
	inst        dsp.Instrument
	instBase    dsp.Params
	events      []event
	evPos       int
	regions     []region
	inserts     []*insert
	lanes       []*lane
	gain        float64
	pan         float64
	curG        [2]float64
	audible     bool
	sends       []*sendState
	l, r        []float32 // chunk buffers
	inL, inR    []float32 // bus input accumulators
	dryL        []float32
	dryR        []float32
	latency     int // own insert latency
	arrive      int // latency at output (inputs + own)
	outDelay    *delayBuf
	dryDelay    int
	meter       []float32
	meterAcc    float32
	meterCnt    int
	order       int
	instAuto    bool
	engineStart float64
	mainOn      bool
	stemW, dryW int
}

type sendState struct {
	on    bool
	s     *model.Send
	level float64
	cur   float64
	dst   *trackState
}

type delayBuf struct {
	n    int
	bufL []float32
	bufR []float32
	pos  int
}

func newDelayBuf(n int) *delayBuf {
	if n <= 0 {
		return nil
	}
	return &delayBuf{n: n, bufL: make([]float32, n), bufR: make([]float32, n)}
}

func (d *delayBuf) process(l, r []float32) {
	if d == nil {
		return
	}
	for i := range l {
		ol, or := d.bufL[d.pos], d.bufR[d.pos]
		d.bufL[d.pos], d.bufR[d.pos] = l[i], r[i]
		l[i], r[i] = ol, or
		d.pos++
		if d.pos == d.n {
			d.pos = 0
		}
	}
}

// Render renders the project into sink.
func Render(ctx context.Context, p *model.Project, load AssetLoader, opt Options, sink Sink) (*Result, error) {
	t0 := time.Now()
	if opt.SampleRate == 0 {
		opt.SampleRate = p.SampleRate
	}
	fs := float64(opt.SampleRate)
	res := &Result{SampleRate: opt.SampleRate, MeterBlock: opt.MeterBlock, GainReduction: map[string]float64{}}
	if opt.SampleRate < 8000 || opt.SampleRate > 192000 {
		return nil, fmt.Errorf("sample rate %d not supported", opt.SampleRate)
	}
	end := opt.EndBeat
	if end <= 0 {
		end = p.SongEnd()
		if end <= 0 {
			end = p.BeatsPerBar()
		}
	}
	if end <= opt.StartBeat {
		return nil, fmt.Errorf("render range is empty (start %g, end %g beats)", opt.StartBeat, end)
	}
	// frame 0 of the engine = time engineStart (seconds on the song timeline)
	startSec := beatSec(p, opt.StartBeat)
	engineStart := startSec - opt.Preroll
	if opt.Preroll > 0 && engineStart < 0 && opt.StartBeat >= 0 {
		engineStart = math.Max(engineStart, -opt.Preroll)
	}
	res.StartSec = startSec
	toFrame := func(beat float64) int { return int(math.Round((beatSec(p, beat) - engineStart) * fs)) }
	prerollF := int(math.Round((startSec - engineStart) * fs))
	musicEndF := toFrame(end)

	assetCache := map[string]*audio.Buffer{}
	getAsset := func(id string) *audio.Buffer {
		if b, ok := assetCache[id]; ok {
			return b
		}
		var b *audio.Buffer
		if load != nil {
			raw, err := load(id)
			if err != nil || raw == nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("asset %s is missing; it renders as silence", id))
			} else {
				b = audio.Resample(raw.Stereo(), opt.SampleRate)
			}
		}
		assetCache[id] = b
		return b
	}

	soloSet := map[string]bool{}
	for _, id := range opt.Solo {
		soloSet[id] = true
	}
	muteSet := map[string]bool{}
	for _, id := range opt.Mute {
		muteSet[id] = true
	}

	states := map[string]*trackState{}
	var order []*trackState
	tuneBudget := opt.SampleRate * 60
	for i, t := range p.AllTracks() {
		st := &trackState{t: t, isBus: t.Kind == "bus" || t.Kind == "master", gain: t.Gain, pan: t.Pan, order: i, engineStart: engineStart}
		st.l, st.r = make([]float32, chunk), make([]float32, chunk)
		if st.isBus {
			st.inL, st.inR = make([]float32, chunk), make([]float32, chunk)
		}
		if opt.Stems == "dry" || opt.Stems == "both" {
			st.dryL, st.dryR = make([]float32, chunk), make([]float32, chunk)
		}
		states[t.ID] = st
		order = append(order, st)
	}
	// Instruments and events
	for _, st := range order {
		t := st.t
		seed := dsp.Hash(uint64(p.Seed), hashString(t.ID))
		if t.Kind == "instrument" && t.Instrument != nil {
			k, _ := catalog.Instrument(t.Instrument.Type)
			base := dsp.Params(k.Defaults())
			for kk, v := range t.Instrument.Params {
				base[kk] = v
			}
			st.instBase = base
			switch t.Instrument.Type {
			case "drums":
				st.inst = dsp.NewDrums(fs, seed)
			case "sampler":
				var zones []dsp.SampleZone
				for _, z := range t.Instrument.Zones {
					b := getAsset(z.Asset)
					if b == nil {
						continue
					}
					sz := dsp.SampleZone{Buf: b, Root: z.Root, Low: z.Low, High: z.High, Gain: z.Gain,
						Start: int(z.Start * fs), End: int(z.End * fs), LoopStart: int(z.LoopStart * fs), LoopEnd: int(z.LoopEnd * fs)}
					zones = append(zones, sz)
				}
				st.inst = dsp.NewSampler(fs, seed, zones)
			default:
				st.inst = dsp.NewSynth(fs, seed)
			}
			st.inst.SetParams(base)
			st.events = buildEvents(p, t, toFrame, 0)
		}
		if t.Kind == "audio" {
			var err error
			st.regions, err = buildRegions(ctx, p, t, toFrame, getAsset, fs, &tuneBudget, res)
			if err != nil {
				return nil, err
			}
		}
		for _, e := range t.Inserts {
			fx, err := dsp.NewEffect(e.Type, fs, dsp.Hash(seed, hashString(e.ID)))
			if err != nil {
				return nil, err
			}
			k, _ := catalog.Effect(e.Type)
			base := dsp.Params(k.Defaults())
			for kk, v := range e.Params {
				base[kk] = v
			}
			fx.SetParams(base, p.TempoAt(math.Max(0, opt.StartBeat)))
			in := &insert{id: e.ID, fx: fx, mix: e.Mix, bypass: e.Bypass || opt.BypassFX, base: base}
			if _, ok := fx.(dsp.WetOnly); ok {
				in.wet = true
			}
			if lt, ok := fx.(dsp.Latent); ok && !in.bypass {
				in.lat = lt.Latency()
				st.latency += in.lat
			}
			in.dry = [2][]float32{make([]float32, chunk), make([]float32, chunk)}
			st.inserts = append(st.inserts, in)
		}
		for _, ln := range t.Automation {
			if len(ln.Points) == 0 {
				continue
			}
			l := &lane{target: ln.Param, pts: ln.Points}
			st.lanes = append(st.lanes, l)
			if strings.HasPrefix(ln.Param, "inst/") {
				st.instAuto = true
			}
		}
		for _, s := range t.Sends {
			st.sends = append(st.sends, &sendState{s: s, level: s.Level, cur: dsp.DBToGain(s.Level)})
		}
	}
	for _, st := range order {
		for _, ss := range st.sends {
			ss.dst = states[ss.s.Bus]
		}
	}
	// Audibility (mute/solo)
	anySolo := len(soloSet) > 0
	for _, t := range p.Tracks {
		if t.Solo {
			anySolo = true
			soloSet[t.ID] = true
		}
	}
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
		for _, s := range t.Sends {
			markDown(s.Bus)
		}
	}
	for id := range soloSet {
		markDown(id)
	}
	// reach: the track is soloed or feeds (via output or sends) a soloed track.
	reachMemo := map[string]int{}
	var reach func(id string) bool
	reach = func(id string) bool {
		switch reachMemo[id] {
		case 1:
			return true
		case 2, 3:
			return false
		}
		reachMemo[id] = 3 // in progress (cycles are rejected by validation)
		t := p.Track(id)
		ok := false
		if t != nil && t.Kind != "master" {
			ok = soloSet[id]
			if !ok && t.Output != "" && reach(t.Output) {
				ok = true
			}
			for _, s := range t.Sends {
				if !ok && reach(s.Bus) {
					ok = true
				}
			}
		}
		if ok {
			reachMemo[id] = 1
		} else {
			reachMemo[id] = 2
		}
		return ok
	}
	for _, st := range order {
		t := st.t
		st.audible = !t.Mute && !muteSet[t.ID]
		st.mainOn = true
		for _, ss := range st.sends {
			ss.on = true
		}
		if anySolo && t.Kind != "master" && !downstream[t.ID] {
			// not soloed and not fed by a solo: only paths into a soloed track play
			st.mainOn = t.Output != "" && reach(t.Output)
			any := st.mainOn
			for _, ss := range st.sends {
				ss.on = reach(ss.s.Bus)
				any = any || ss.on
			}
			st.audible = st.audible && any
		}
		if t.Kind == "master" {
			st.audible = !t.Mute
		}
		st.curG = panGain(st.gain, st.pan)
		if !st.audible {
			st.curG = [2]float64{}
		}
	}
	if opt.Stems != "" {
		for _, st := range order {
			if st.t.Kind != "master" && !st.audible {
				res.SkippedStems = append(res.SkippedStems, st.t.ID)
			}
		}
	}
	// Processing order: sources, then buses in dependency order, then master.
	var sources, buses []*trackState
	for _, st := range order {
		if st.t.Kind == "master" {
			continue
		}
		if st.isBus {
			buses = append(buses, st)
		} else {
			sources = append(sources, st)
		}
	}
	buses = topoBuses(p, buses, states)
	master := states["master"]
	// Latency compensation: arrival latency per node.
	for _, st := range sources {
		st.arrive = st.latency
	}
	inputArrive := map[string]int{}
	feeds := func(st *trackState) []string {
		out := []string{st.t.Output}
		for _, ss := range st.sends {
			out = append(out, ss.s.Bus)
		}
		return out
	}
	// compute bus arrivals in topo order
	allUp := append(append([]*trackState{}, sources...), buses...)
	for _, b := range append(append([]*trackState{}, buses...), master) {
		mx := 0
		for _, s := range allUp {
			for _, f := range feeds(s) {
				if f == b.t.ID && s.arrive > mx {
					mx = s.arrive
				}
			}
		}
		inputArrive[b.t.ID] = mx
		b.arrive = mx + b.latency
	}
	// Each source/bus output gets delayed to match the slowest input at its destination.
	// Sends and the main output can target different buses; we align to the main output's bus
	// and accept send-path skew only when latencies differ (rare: only latent inserts cause it).
	for _, s := range allUp {
		need := inputArrive[s.t.Output] - s.arrive
		s.outDelay = newDelayBuf(need)
	}
	latency := master.arrive
	res.LatencyFrames = latency

	// Extra (audition) sources
	var extras []region
	for _, ex := range opt.Extra {
		b := getAsset(ex.Asset)
		if b == nil {
			continue
		}
		sf := toFrame(ex.StartBeat)
		extras = append(extras, region{startF: sf, endF: sf + b.Frames(), buf: b, offsetF: ex.OffsetSec * fs, rate: 1, gain: dsp.DBToGain(ex.GainDB)})
	}

	// Tail estimate
	maxTail := opt.TailSeconds
	if opt.TailMode == "" || opt.TailMode == "auto" {
		est := 0.5
		for _, st := range order {
			var chainTail float64
			for _, in := range st.inserts {
				if !in.bypass {
					chainTail += in.fx.Tail()
				}
			}
			if t := chainTail + 2; t > est {
				est = t
			}
		}
		if maxTail <= 0 || maxTail > est {
			maxTail = est
		}
		if maxTail > 60 {
			maxTail = 60
		}
	} else if opt.TailMode == "none" {
		maxTail = 0
	}
	tailFrames := int(maxTail * fs)
	hardEnd := musicEndF + tailFrames + latency
	silentRun := 0
	silenceNeed := int(0.25 * fs)

	// metronome clicks
	var clicks []clickEv
	if opt.Metronome {
		clicks = metronomeClicks(p, opt.StartBeat, end, toFrame)
	}
	click := &clickState{}

	outL, outR := make([]float32, chunk), make([]float32, chunk)
	meterBlock := opt.MeterBlock
	if meterBlock > 0 {
		res.Meters = map[string][]float32{}
	}
	written := 0 // frames delivered to sink (after preroll/latency trim)
	trim := prerollF + latency
	var wg sync.WaitGroup
	f0 := 0
	for f0 < hardEnd {
		if err := ctx.Err(); err != nil {
			return nil, ErrCancelled
		}
		n := chunk
		if hardEnd-f0 < n {
			n = hardEnd - f0
		}
		// clear
		for _, st := range order {
			clear(st.l)
			clear(st.r)
			if st.isBus {
				clear(st.inL)
				clear(st.inR)
			}
		}
		// sources in parallel
		for _, st := range sources {
			wg.Add(1)
			go func(st *trackState) {
				defer wg.Done()
				renderSource(p, st, f0, n, fs)
				processChain(p, st, f0, n, fs, toFrame, engineStart)
			}(st)
		}
		wg.Wait()
		for _, st := range sources {
			route(st, n, states)
		}
		for _, b := range buses {
			copy(b.l, b.inL)
			copy(b.r, b.inR)
			if b.dryL != nil {
				copy(b.dryL, b.inL)
				copy(b.dryR, b.inR)
			}
			processChain(p, b, f0, n, fs, toFrame, engineStart)
			route(b, n, states)
		}
		copy(master.l, master.inL)
		copy(master.r, master.inR)
		processChain(p, master, f0, n, fs, toFrame, engineStart)
		copy(outL, master.l)
		copy(outR, master.r)
		for _, ex := range extras {
			mixRegion(ex, outL, outR, f0, n)
		}
		if len(clicks) > 0 {
			click.render(clicks, outL, outR, f0, n, fs, p.Metronome.Level)
		}
		// meters (per track post-fader)
		if meterBlock > 0 {
			for _, st := range order {
				meterAccum(st, n, meterBlock, res)
			}
		}
		// silence detection for auto tail
		var pk float32
		for i := 0; i < n; i++ {
			if a := abs32(outL[i]); a > pk {
				pk = a
			}
			if a := abs32(outR[i]); a > pk {
				pk = a
			}
		}
		pastMusic := f0+n > musicEndF+latency
		if pastMusic && pk < 3e-5 && !anyActive(sources) {
			silentRun += n
		} else {
			silentRun = 0
		}
		// deliver, trimming preroll+latency from the front
		a, b := 0, n
		if f0 < trim {
			a = trim - f0
			if a > n {
				a = n
			}
		}
		if a < b {
			if err := sink.Write("mix", "master", outL[a:b], outR[a:b]); err != nil {
				return nil, err
			}
			if opt.Stems == "processed" || opt.Stems == "both" {
				for _, st := range order {
					if st.t.Kind == "master" || !st.audible {
						continue
					}
					if err := writeStem(sink, "stem", st, st.l, st.r, f0, a, b, prerollF+st.arrive, written+b-a); err != nil {
						return nil, err
					}
				}
			}
			if opt.Stems == "dry" || opt.Stems == "both" {
				for _, st := range order {
					if st.t.Kind == "master" || st.dryL == nil || !st.audible {
						continue
					}
					if err := writeStem(sink, "dry", st, st.dryL, st.dryR, f0, a, b, prerollF+inputArrive[st.t.ID]*boolInt(st.isBus), written+b-a); err != nil {
						return nil, err
					}
				}
			}
			written += b - a
		}
		f0 += n
		if opt.Progress != nil {
			opt.Progress(math.Min(1, float64(f0)/float64(hardEnd)))
		}
		if pastMusic && silentRun >= silenceNeed && (opt.TailMode == "" || opt.TailMode == "auto") {
			break
		}
	}
	// Flush stems so every stem has exactly the mix's length.
	if fl, ok := sink.(interface{ Pad(frames int) error }); ok {
		if err := fl.Pad(written); err != nil {
			return nil, err
		}
	}
	for _, st := range order {
		for _, in := range st.inserts {
			switch fx := in.fx.(type) {
			case *dsp.Compressor:
				res.GainReduction[in.id] = round2(fx.MaxReduction)
			case *dsp.Limiter:
				res.GainReduction[in.id] = round2(fx.MaxReduction)
			}
		}
	}
	res.Frames = written
	res.MusicFrames = musicEndF - prerollF
	if res.MusicFrames > written {
		res.MusicFrames = written
	}
	res.TailFrames = written - res.MusicFrames
	res.RenderSec = time.Since(t0).Seconds()
	return res, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

// writeStem trims a per-track latency so stems line up with the mix.
func writeStem(sink Sink, kind string, st *trackState, l, r []float32, f0, a, b, trim, limit int) error {
	// The stem timeline starts at engine frame `trim` for this track and never
	// runs longer than the mix (limit = mix frames delivered after this chunk).
	s, e := 0, b
	if f0+s < trim {
		s = trim - f0
	}
	cnt := &st.stemW
	if kind == "dry" {
		cnt = &st.dryW
	}
	if room := limit - *cnt; e-s > room {
		e = s + room
	}
	if s >= e {
		return nil
	}
	*cnt += e - s
	return sink.Write(kind, st.t.ID, l[s:e], r[s:e])
}

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

func anyActive(sources []*trackState) bool {
	for _, st := range sources {
		if st.inst != nil && st.inst.Active() {
			return true
		}
	}
	return false
}

func hashString(s string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}

func beatSec(p *model.Project, b float64) float64 {
	if b < 0 {
		return b * 60 / p.TempoAt(0)
	}
	return p.Seconds(b)
}

func panGain(db, pan float64) [2]float64 {
	g := dsp.DBToGain(db)
	l, r := dsp.PanGains(pan)
	return [2]float64{g * l, g * r}
}

func topoBuses(p *model.Project, buses []*trackState, states map[string]*trackState) []*trackState {
	// a bus must run after every bus that feeds it
	feedsInto := func(a, b *trackState) bool {
		if a.t.Output == b.t.ID {
			return true
		}
		for _, s := range a.t.Sends {
			if s.Bus == b.t.ID {
				return true
			}
		}
		return false
	}
	var out []*trackState
	done := map[*trackState]bool{}
	var visit func(b *trackState)
	visit = func(b *trackState) {
		if done[b] {
			return
		}
		done[b] = true
		for _, a := range buses {
			if a != b && feedsInto(a, b) {
				visit(a)
			}
		}
		out = append(out, b)
	}
	for _, b := range buses {
		visit(b)
	}
	return out
}

func noteSwing(p *model.Project, c *model.Clip) float64 {
	if c.Swing >= 0 {
		return c.Swing
	}
	return p.Swing
}

// SwingBeat applies swing to an absolute beat position (16th-note grid).
func SwingBeat(b, swing float64) float64 {
	if swing <= 0 {
		return b
	}
	const g = 0.25
	pair := math.Floor(b/(2*g)) * 2 * g
	off := b - pair
	if off < g {
		return pair + off*(1+swing)
	}
	// second half compressed so the pair still spans 2g
	return pair + g*(1+swing) + (off-g)*(1-swing)
}

// NoteEvent is a scheduled note (beats are absolute song positions).
type NoteEvent struct {
	Clip, Note string
	Pitch      int
	StartBeat  float64
	EndBeat    float64
	Velocity   float64
}

// ClipNotes expands a MIDI clip (looping, transpose, swing, clip-end cut).
func ClipNotes(p *model.Project, c *model.Clip) []NoteEvent {
	var out []NoteEvent
	if c.Kind != "midi" || c.Muted {
		return out
	}
	loop := c.LoopLength
	if loop <= 0 || loop > c.Length {
		loop = c.Length
	}
	sw := noteSwing(p, c)
	reps := int(math.Ceil(c.Length/loop - 1e-9))
	for k := 0; k < reps; k++ {
		segStart := c.Start + float64(k)*loop
		segEnd := math.Min(segStart+loop, c.End())
		for _, n := range c.Notes {
			if n.Start >= loop-1e-9 {
				continue
			}
			s := segStart + n.Start
			if s >= segEnd-1e-9 {
				continue
			}
			e := math.Min(s+n.Length, segEnd)
			// swing is relative to the clip's own grid
			ss := c.Start + SwingBeat(s-c.Start, sw)
			es := c.Start + SwingBeat(e-c.Start, sw)
			if e >= segEnd-1e-9 {
				es = e
			}
			if es <= ss {
				es = ss + 0.01
			}
			pitch := n.Pitch + c.Transpose
			if pitch < 0 || pitch > 127 {
				continue
			}
			out = append(out, NoteEvent{Clip: c.ID, Note: n.ID, Pitch: pitch, StartBeat: ss, EndBeat: es, Velocity: n.Velocity})
		}
	}
	return out
}

func buildEvents(p *model.Project, t *model.Track, toFrame func(float64) int, _ int) []event {
	var evs []event
	id := 0
	for _, c := range t.Clips {
		for _, ne := range ClipNotes(p, c) {
			id++
			s, e := toFrame(ne.StartBeat), toFrame(ne.EndBeat)
			if e <= 0 {
				continue
			}
			if s < 0 {
				s = 0 // sounding at engine start: trigger immediately (preroll warms it up)
			}
			if e <= s {
				e = s + 1
			}
			evs = append(evs, event{frame: s, on: true, id: id, pitch: ne.Pitch, vel: ne.Velocity}, event{frame: e, on: false, id: id, pitch: ne.Pitch})
		}
	}
	sort.SliceStable(evs, func(i, j int) bool {
		if evs[i].frame != evs[j].frame {
			return evs[i].frame < evs[j].frame
		}
		return !evs[i].on && evs[j].on // offs first
	})
	return evs
}

func buildRegions(ctx context.Context, p *model.Project, t *model.Track, toFrame func(float64) int, getAsset func(string) *audio.Buffer, fs float64, budget *int, res *Result) ([]region, error) {
	var out []region
	for _, c := range t.Clips {
		if c.Kind != "audio" || c.Muted {
			continue
		}
		b := getAsset(c.Asset)
		if b == nil {
			continue
		}
		r := region{startF: toFrame(c.Start), endF: toFrame(c.End()), buf: b, offsetF: c.Offset * fs,
			rate: math.Pow(2, c.Pitch/12), gain: dsp.DBToGain(c.Gain), fadeIn: int(c.FadeIn * fs), fadeOut: int(c.FadeOut * fs), reverse: c.Reverse}
		if c.LoopLength > 0 && c.LoopLength < c.Length {
			r.loopF = toFrame(c.Start+c.LoopLength) - r.startF
		}
		if m := c.HitMove; m != nil {
			r.hitStart = int(math.Round(float64(m.FromMs) * fs / 1000))
			r.hitEnd = int(math.Round(float64(m.ToMs) * fs / 1000))
			r.hitShift = int(math.Round(float64(m.ShiftMs) * fs / 1000))
		}
		if c.PitchAmount > 0 {
			limit := min(r.offsetF+float64(r.endF-r.startF), float64(b.Frames()))
			if c.TuneEnd > 0 {
				limit = min(limit, r.offsetF+c.TuneEnd*fs)
			}
			first := int(math.Ceil(min(limit, r.offsetF+c.TuneStart*fs)))
			n := int(math.Floor(limit)) - first
			if n > int(10*fs)+1 || n > *budget {
				return nil, fmt.Errorf("clip %s: tuning is limited to 10 seconds per clip and 60 seconds per render", c.ID)
			}
			changed := 0
			if n > 1 {
				r.tuneLo, r.tuneHi, r.tuneFade = first, first+n, max(1, int(.01*fs))
				pad := int(.25 * fs)
				last := min(b.Frames(), first+n+pad)
				first = max(0, first-pad)
				n = last - first
				if n > *budget {
					return nil, fmt.Errorf("clip %s: tuning exceeds the 60 second render analysis budget", c.ID)
				}
				*budget -= n
				window := &audio.Buffer{SampleRate: b.SampleRate}
				for _, ch := range b.Channels {
					window.Channels = append(window.Channels, ch[first:first+n])
				}
				targets := []int{c.PitchTarget}
				if c.PitchMode == "scale" {
					targets = nil
					scale := c.PitchScale
					if scale == "" {
						scale = p.Scale
					}
					for note := 36; note <= 84; note++ {
						for _, interval := range model.Scales[scale] {
							if (p.KeyRoot+interval)%12 == note%12 {
								targets = append(targets, note)
								break
							}
						}
					}
				}
				tuned, count, err := analysis.CorrectSustained(ctx, window, func(start, end float64) []int {
					if c.PitchMode != "markers" {
						return targets
					}
					// Analysis includes padding. Translate marker times into window seconds
					// and ignore markers outside the audible tuning interval.
					for _, m := range c.PitchMarkers {
						frame := r.offsetF + m.At*fs
						at := (frame - float64(first)) / fs
						if frame >= float64(r.tuneLo) && frame < float64(r.tuneHi) && at >= start && at < end {
							return []int{m.Target}
						}
					}
					return nil
				}, c.PitchAmount)
				if err != nil {
					return nil, err
				}
				changed = count
				if count > 0 {
					r.tuned, r.tunedFrom = tuned, first
				}
			}
			if changed == 0 {
				res.Warnings = append(res.Warnings, fmt.Sprintf("clip %s: no sustained note within one semitone of an allowed note; tuning bypassed", c.ID))
			}
		}
		out = append(out, r)
	}
	return out, nil
}

func mixRegion(rg region, l, r []float32, f0, n int) {
	if rg.endF <= f0 || rg.startF >= f0+n {
		return
	}
	bl := rg.buf.Channels[0]
	br := rg.buf.Channels[1]
	length := rg.endF - rg.startF
	for i := 0; i < n; i++ {
		f := f0 + i
		if f < rg.startF || f >= rg.endF {
			continue
		}
		rel := f - rg.startF
		// Read the destination at unity rate. Destination takes precedence
		// when the two ranges overlap. The vacated part contributes silence.
		if rg.hitShift != 0 {
			src := rel - rg.hitShift
			if src >= rg.hitStart && src < rg.hitEnd {
				rel = src
			} else if rel >= rg.hitStart && rel < rg.hitEnd {
				continue
			}
		}
		if rg.loopF > 0 {
			rel %= rg.loopF
		}
		var pos float64
		if rg.reverse {
			span := length
			if rg.loopF > 0 {
				span = rg.loopF
			}
			pos = rg.offsetF + float64(span-1-rel)*rg.rate
		} else {
			pos = rg.offsetF + float64(rel)*rg.rate
		}
		if pos < 0 || pos >= float64(len(bl)-1) {
			continue
		}
		g := rg.gain
		pf := f - rg.startF
		if rg.fadeIn > 0 && pf < rg.fadeIn {
			g *= float64(pf) / float64(rg.fadeIn)
		}
		if rg.fadeOut > 0 && rg.endF-f <= rg.fadeOut {
			g *= float64(rg.endF-f-1) / float64(rg.fadeOut)
		}
		var xl, xr float64
		if rg.rate == 1 && pos == math.Trunc(pos) {
			xl, xr = float64(bl[int(pos)]), float64(br[int(pos)])
		} else {
			xl, xr = cubicAt(bl, pos), cubicAt(br, pos)
		}
		if rg.tuned != nil && pos >= float64(rg.tuneLo) && pos < float64(rg.tuneHi) {
			p := pos - float64(rg.tunedFrom)
			if p >= 1 && p < float64(rg.tuned.Frames()-2) {
				mix := min(1, min(pos-float64(rg.tuneLo), float64(rg.tuneHi)-pos)/float64(rg.tuneFade))
				xl += mix * (cubicAt(rg.tuned.Channels[0], p) - xl)
				xr += mix * (cubicAt(rg.tuned.Channels[1], p) - xr)
			}
		}
		l[i] += float32(xl * g)
		r[i] += float32(xr * g)
	}
}

func cubicAt(ch []float32, pos float64) float64 {
	n := len(ch)
	i := int(math.Floor(pos))
	f := pos - float64(i)
	at := func(k int) float64 {
		if k < 0 || k >= n {
			return 0
		}
		return float64(ch[k])
	}
	y0, y1, y2, y3 := at(i-1), at(i), at(i+1), at(i+2)
	return y1 + 0.5*f*(y2-y0+f*(2*y0-5*y1+4*y2-y3+f*(3*(y1-y2)+y3-y0)))
}

func renderSource(p *model.Project, st *trackState, f0, n int, fs float64) {
	if st.inst != nil {
		i := 0
		for i < n {
			// next event boundary
			blockEnd := i + block
			if blockEnd > n {
				blockEnd = n
			}
			for st.evPos < len(st.events) && st.events[st.evPos].frame <= f0+i {
				e := st.events[st.evPos]
				if e.on {
					st.inst.NoteOn(e.id, e.pitch, e.vel)
				} else {
					st.inst.NoteOff(e.id)
				}
				st.evPos++
			}
			if st.evPos < len(st.events) {
				nf := st.events[st.evPos].frame - f0
				if nf > i && nf < blockEnd {
					blockEnd = nf
				}
			}
			if st.instAuto && (f0+i)%block == 0 {
				pp := dsp.Params{}
				for k, v := range st.instBase {
					pp[k] = v
				}
				for _, ln := range st.lanes {
					if strings.HasPrefix(ln.target, "inst/") {
						pp[ln.target[5:]] = laneValue(ln, beatAtFrame(p, f0+i, fs, st))
					}
				}
				st.inst.SetParams(pp)
			}
			st.inst.Process(st.l[i:blockEnd], st.r[i:blockEnd])
			i = blockEnd
		}
	}
	for _, rg := range st.regions {
		mixRegion(rg, st.l, st.r, f0, n)
	}
	if st.dryL != nil {
		copy(st.dryL, st.l)
		copy(st.dryR, st.r)
	}
}

func beatAtFrame(p *model.Project, frame int, fs float64, st *trackState) float64 {
	sec := st.engineStart + float64(frame)/fs
	if sec < 0 {
		return 0
	}
	return p.Beat(sec)
}

func laneValue(ln *lane, beat float64) float64 {
	pts := ln.pts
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
	return a.Value + (b.Value-a.Value)*t
}

// LaneValue evaluates automation points at a beat (exported for tests/UI).
func LaneValue(pts []model.AutoPoint, beat float64) float64 {
	if len(pts) == 0 {
		return 0
	}
	return laneValue(&lane{pts: pts}, beat)
}

func processChain(p *model.Project, st *trackState, f0, n int, fs float64, toFrame func(float64) int, engineStart float64) {
	hasLanes := len(st.lanes) > 0
	for bs := 0; bs < n; bs += block {
		be := bs + block
		if be > n {
			be = n
		}
		var beat float64
		if hasLanes {
			sec := engineStart + float64(f0+bs)/fs
			if sec < 0 {
				sec = 0
			}
			beat = p.Beat(sec)
		}
		tempo := p.TempoAt(beat)
		// inserts
		for _, in := range st.inserts {
			if in.bypass {
				continue
			}
			mix := in.mix
			if hasLanes {
				var pp dsp.Params
				for _, ln := range st.lanes {
					if strings.HasPrefix(ln.target, "fx/"+in.id+"/") {
						name := ln.target[len("fx/"+in.id+"/"):]
						v := laneValue(ln, beat)
						if name == "mix" {
							mix = v
							continue
						}
						if pp == nil {
							pp = dsp.Params{}
							for k, v := range in.base {
								pp[k] = v
							}
						}
						pp[name] = v
					}
				}
				if pp != nil {
					in.fx.SetParams(pp, tempo)
				} else if _, ok := in.fx.(*dsp.Delay); ok {
					in.fx.SetParams(in.base, tempo)
				}
			}
			l, r := st.l[bs:be], st.r[bs:be]
			dl, dr := in.dry[0][bs:be], in.dry[1][bs:be]
			copy(dl, l)
			copy(dr, r)
			in.fx.Process(l, r)
			if in.wet {
				for i := range l {
					l[i] = dl[i] + float32(mix)*l[i]
					r[i] = dr[i] + float32(mix)*r[i]
				}
			} else if mix < 1 {
				// latent effects need a delayed dry path; mix < 1 on a latent effect
				// blends against an undelayed dry signal (documented limitation)
				for i := range l {
					l[i] = dl[i]*float32(1-mix) + l[i]*float32(mix)
					r[i] = dr[i]*float32(1-mix) + r[i]*float32(mix)
				}
			}
		}
		// fader with per-sample ramp
		g, pan := st.gain, st.pan
		if hasLanes {
			for _, ln := range st.lanes {
				switch ln.target {
				case "gain":
					g = laneValue(ln, beat)
				case "pan":
					pan = laneValue(ln, beat)
				}
			}
			for _, ss := range st.sends {
				ss.level = ss.s.Level
				for _, ln := range st.lanes {
					if ln.target == "send/"+ss.s.ID+"/level" {
						ss.level = laneValue(ln, beat)
					}
				}
			}
		}
		target := panGain(g, pan)
		if !st.audible {
			target = [2]float64{0, 0}
		}
		cnt := float64(be - bs)
		dL := (target[0] - st.curG[0]) / cnt
		dR := (target[1] - st.curG[1]) / cnt
		gl, gr := st.curG[0], st.curG[1]
		// pre-fader sends tap here
		for _, ss := range st.sends {
			if ss.s.Pre && ss.on && ss.dst != nil && st.audible {
				sg := float32(dsp.DBToGain(ss.level))
				for i := bs; i < be; i++ {
					ss.dst.inL[i] += st.l[i] * sg
					ss.dst.inR[i] += st.r[i] * sg
				}
			}
		}
		for i := bs; i < be; i++ {
			gl += dL
			gr += dR
			st.l[i] = float32(float64(st.l[i]) * gl)
			st.r[i] = float32(float64(st.r[i]) * gr)
		}
		st.curG = target
		if st.dryL != nil {
			// dry stem: source with fader/pan, no inserts
			for i := bs; i < be; i++ {
				st.dryL[i] = float32(float64(st.dryL[i]) * target[0])
				st.dryR[i] = float32(float64(st.dryR[i]) * target[1])
			}
		}
	}
}

func route(st *trackState, n int, states map[string]*trackState) {
	// post-fader sends
	for _, ss := range st.sends {
		if ss.s.Pre || !ss.on || ss.dst == nil || !st.audible {
			continue
		}
		sg := float32(dsp.DBToGain(ss.level))
		for i := 0; i < n; i++ {
			ss.dst.inL[i] += st.l[i] * sg
			ss.dst.inR[i] += st.r[i] * sg
		}
	}
	dst := states[st.t.Output]
	if dst == nil || !st.mainOn {
		return
	}
	if st.outDelay != nil {
		// delay a copy so stems stay undelayed
		tl := make([]float32, n)
		tr := make([]float32, n)
		copy(tl, st.l[:n])
		copy(tr, st.r[:n])
		st.outDelay.process(tl, tr)
		for i := 0; i < n; i++ {
			dst.inL[i] += tl[i]
			dst.inR[i] += tr[i]
		}
		return
	}
	for i := 0; i < n; i++ {
		dst.inL[i] += st.l[i]
		dst.inR[i] += st.r[i]
	}
}

func meterAccum(st *trackState, n, mb int, res *Result) {
	for i := 0; i < n; i++ {
		a := abs32(st.l[i])
		if b := abs32(st.r[i]); b > a {
			a = b
		}
		if a > st.meterAcc {
			st.meterAcc = a
		}
		st.meterCnt++
		if st.meterCnt == mb {
			res.Meters[st.t.ID] = append(res.Meters[st.t.ID], float32(math.Round(float64(st.meterAcc)*1000)/1000))
			st.meterAcc, st.meterCnt = 0, 0
		}
	}
}

type clickEv struct {
	frame  int
	accent bool
}

type clickState struct {
	active []clickVoice
}

type clickVoice struct {
	start  int
	accent bool
}

func metronomeClicks(p *model.Project, start, end float64, toFrame func(float64) int) []clickEv {
	var out []clickEv
	bpb := p.BeatsPerBar()
	b := math.Ceil(start - 1e-9)
	for ; b < end; b++ {
		rel := math.Mod(b, bpb)
		if rel < 0 {
			rel += bpb
		}
		out = append(out, clickEv{frame: toFrame(b), accent: rel < 1e-6})
	}
	return out
}

func (c *clickState) render(evs []clickEv, l, r []float32, f0, n int, fs, level float64) {
	for _, e := range evs {
		if e.frame >= f0-int(0.05*fs) && e.frame < f0+n {
			dur := int(0.035 * fs)
			freq := 1500.0
			if e.accent {
				freq = 2400
			}
			for i := 0; i < n; i++ {
				k := f0 + i - e.frame
				if k < 0 || k >= dur {
					continue
				}
				t := float64(k) / fs
				x := math.Sin(2*math.Pi*freq*t) * math.Exp(-t/0.008) * level * 0.5
				l[i] += float32(x)
				r[i] += float32(x)
			}
		}
	}
}
