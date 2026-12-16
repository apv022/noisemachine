// Package analysis turns a monophonic recording (humming, singing, a single
// instrument line) into candidate notes. It is a lightweight local method:
// YIN pitch tracking, energy gating, octave-error smoothing and onset-aware
// segmentation. It does not transcribe chords.
package analysis

import (
	"context"
	"errors"
	"math"
	"sort"

	"github.com/apv022/noisemachine/internal/audio"
)

// Method names the algorithm for provenance in the project file.
const Method = "yin-mono-v1"

// Options tune transcription.
type Options struct {
	MinHz         float64 // lowest pitch (default 65 Hz, C2)
	MaxHz         float64 // highest pitch (default 1500 Hz)
	Threshold     float64 // YIN absolute threshold (default 0.15)
	MinNoteSec    float64 // shortest note kept (default 0.07)
	GateDB        float64 // extra dB above the noise floor needed to count as sound (default 12)
	MinConfidence float64 // notes below this are flagged low-confidence (default 0.6)
	SplitDB       float64 // energy re-attack (dB) that splits a repeated note (default 5)
	Tolerance     float64 // semitones of wobble (vibrato) allowed inside one note (default 1.0)
}

func (o *Options) defaults() {
	if o.MinHz <= 0 {
		o.MinHz = 65
	}
	if o.MaxHz <= 0 {
		o.MaxHz = 1500
	}
	if o.Threshold <= 0 {
		o.Threshold = 0.15
	}
	if o.MinNoteSec <= 0 {
		o.MinNoteSec = 0.07
	}
	if o.GateDB <= 0 {
		o.GateDB = 12
	}
	if o.MinConfidence <= 0 {
		o.MinConfidence = 0.6
	}
	if o.SplitDB <= 0 {
		o.SplitDB = 5
	}
	if o.Tolerance <= 0 {
		o.Tolerance = 1.0
	}
}

// Note is a detected note in seconds.
type Note struct {
	Start      float64 `json:"start"`
	End        float64 `json:"end"`
	Pitch      int     `json:"pitch"`
	Cents      float64 `json:"cents"` // median deviation from Pitch
	Velocity   float64 `json:"velocity"`
	Confidence float64 `json:"confidence"`
	Low        bool    `json:"lowConfidence"`
	Slide      bool    `json:"slide,omitempty"` // entered by a glide
}

// Frame is one pitch-track frame (for display).
type Frame struct {
	T       float64 `json:"t"`
	Midi    float64 `json:"midi"` // 0 when unvoiced
	Voiced  bool    `json:"voiced"`
	Clarity float64 `json:"clarity"`
	DB      float64 `json:"db"`
}

// Result is a transcription.
type Result struct {
	Notes      []Note   `json:"notes"`
	Frames     []Frame  `json:"frames,omitempty"`
	NoiseDB    float64  `json:"noiseFloorDb"`
	GateDB     float64  `json:"gateDb"`
	Duration   float64  `json:"duration"`
	Method     string   `json:"method"`
	Polyphonic bool     `json:"polyphonic"` // always false: this is a monophonic tracker
	Warnings   []string `json:"warnings,omitempty"`
}

const sr = 16000
const hop = 160 // 10 ms
const win = 512

// Transcribe analyses a buffer.
func Transcribe(ctx context.Context, buf *audio.Buffer, opt Options) (*Result, error) {
	opt.defaults()
	if buf == nil || buf.Frames() == 0 {
		return nil, errors.New("no audio to analyse")
	}
	mono := &audio.Buffer{SampleRate: buf.SampleRate, Channels: [][]float32{buf.Mono()}}
	x := audio.Resample(mono, sr).Channels[0]
	// DC removal + gentle high-pass (~40 Hz) to keep rumble out of the pitch tracker
	hp := make([]float64, len(x))
	var px, py float64
	a := math.Exp(-2 * math.Pi * 40 / sr)
	for i, v := range x {
		y := a * (py + float64(v) - px)
		px, py = float64(v), y
		hp[i] = y
	}
	maxTau := int(sr / opt.MinHz)
	minTau := int(sr / opt.MaxHz)
	if minTau < 2 {
		minTau = 2
	}
	nFrames := (len(hp) - win - maxTau) / hop
	if nFrames < 1 {
		// pad short inputs
		pad := make([]float64, win+maxTau+hop)
		copy(pad, hp)
		hp = pad
		nFrames = 1
	}
	res := &Result{Duration: buf.Duration(), Method: Method}
	frames := make([]Frame, nFrames)
	d := make([]float64, maxTau+1)
	for f := 0; f < nFrames; f++ {
		if f%200 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s := f * hop
		var e float64
		for i := 0; i < win; i++ {
			e += hp[s+i] * hp[s+i]
		}
		rms := math.Sqrt(e / win)
		db := 20 * math.Log10(rms+1e-9)
		fr := Frame{T: (float64(s) + win/2) / sr, DB: db}
		// YIN difference function
		for tau := 1; tau <= maxTau; tau++ {
			var sum float64
			xs := hp[s : s+win]
			ys := hp[s+tau : s+tau+win]
			for i := 0; i < win; i++ {
				diff := xs[i] - ys[i]
				sum += diff * diff
			}
			d[tau] = sum
		}
		// cumulative mean normalised difference
		d[0] = 1
		var run float64
		for tau := 1; tau <= maxTau; tau++ {
			run += d[tau]
			if run > 0 {
				d[tau] = d[tau] * float64(tau) / run
			} else {
				d[tau] = 1
			}
		}
		best := -1
		for tau := minTau; tau <= maxTau; tau++ {
			if d[tau] < opt.Threshold {
				for tau+1 <= maxTau && d[tau+1] < d[tau] {
					tau++
				}
				best = tau
				break
			}
		}
		if best < 0 {
			// no dip under the threshold: take the global minimum as a weak candidate
			m := 1.0
			for tau := minTau; tau <= maxTau; tau++ {
				if d[tau] < m {
					m, best = d[tau], tau
				}
			}
		}
		if best > minTau && best < maxTau {
			a, b, c := d[best-1], d[best], d[best+1]
			den := a - 2*b + c
			t := float64(best)
			if den != 0 {
				t += 0.5 * (a - c) / den
			}
			fr.Clarity = math.Max(0, 1-b)
			fr.Midi = 69 + 12*math.Log2(sr/t/440)
		}
		frames[f] = fr
	}
	// noise floor: 10th percentile of frame energy; gate above it
	dbs := make([]float64, len(frames))
	peak := -200.0
	for i, f := range frames {
		dbs[i] = f.DB
		peak = math.Max(peak, f.DB)
	}
	sort.Float64s(dbs)
	floor := dbs[len(dbs)/10]
	gate := math.Max(floor+opt.GateDB, -60)
	gate = math.Max(gate, peak-45)
	res.NoiseDB, res.GateDB = round2(floor), round2(gate)
	if peak < gate {
		res.Warnings = append(res.Warnings, "the take is silent or only noise; no notes were found")
	}
	for i := range frames {
		f := &frames[i]
		f.Voiced = f.DB >= gate && f.Clarity >= 0.6 && f.Midi > 0
	}
	// octave-error smoothing: fix frames that disagree by an octave with the
	// voiced frames on BOTH sides (isolated tracker errors, not real leaps)
	orig := make([]float64, len(frames))
	for i := range frames {
		orig[i] = frames[i].Midi
	}
	sideMed := func(i, dir int) (float64, bool) {
		var nb []float64
		for j := i + dir; j >= 0 && j < len(frames) && len(nb) < 3 && (j-i)*dir <= 6; j += dir {
			if frames[j].Voiced {
				nb = append(nb, orig[j])
			}
		}
		if len(nb) < 2 {
			return 0, false
		}
		return median(nb), true
	}
	for i := range frames {
		if !frames[i].Voiced {
			continue
		}
		l, lok := sideMed(i, -1)
		r, rok := sideMed(i, 1)
		if !lok || !rok {
			continue
		}
		dl, dr := orig[i]-l, orig[i]-r
		kl, kr := math.Round(dl/12), math.Round(dr/12)
		if kl != 0 && kl == kr && math.Abs(dl-12*kl) < 1 && math.Abs(dr-12*kr) < 1 {
			frames[i].Midi -= 12 * kl
		}
	}
	// drop isolated voiced frames (clicks) and fill single-frame dropouts
	for i := 1; i+1 < len(frames); i++ {
		if frames[i].Voiced && !frames[i-1].Voiced && !frames[i+1].Voiced {
			frames[i].Voiced = false
		}
	}
	for i := 1; i+1 < len(frames); i++ {
		if !frames[i].Voiced && frames[i-1].Voiced && frames[i+1].Voiced && math.Abs(frames[i-1].Midi-frames[i+1].Midi) < opt.Tolerance && frames[i].DB >= gate-6 {
			frames[i].Voiced = true
			frames[i].Midi = (frames[i-1].Midi + frames[i+1].Midi) / 2
			frames[i].Clarity = math.Min(frames[i-1].Clarity, frames[i+1].Clarity)
		}
	}
	res.Notes = segment(frames, opt, hp, gate)
	res.Frames = frames
	return res, nil
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

func median(xs []float64) float64 {
	c := append([]float64{}, xs...)
	sort.Float64s(c)
	if len(c) == 0 {
		return 0
	}
	if len(c)%2 == 1 {
		return c[len(c)/2]
	}
	return (c[len(c)/2-1] + c[len(c)/2]) / 2
}

type seg struct{ a, b int } // frame range [a,b)

func segment(fr []Frame, opt Options, x []float64, gate float64) []Note {
	minFrames := int(math.Ceil(opt.MinNoteSec * sr / hop))
	// 1. voiced runs
	var runs []seg
	for i := 0; i < len(fr); {
		if !fr[i].Voiced {
			i++
			continue
		}
		j := i
		for j < len(fr) && fr[j].Voiced {
			j++
		}
		runs = append(runs, seg{i, j})
		i = j
	}
	// 2. split runs at sustained pitch changes and energy re-attacks
	var segs []seg
	for _, r := range runs {
		start := r.a
		for i := r.a + 1; i < r.b; i++ {
			// pitch change: the next 4 frames all sit away from the current note's median
			cur := make([]float64, 0, i-start)
			for k := start; k < i; k++ {
				cur = append(cur, fr[k].Midi)
			}
			center := median(cur)
			if i+3 < r.b && i-start >= 3 {
				away := true
				for k := i; k < i+4; k++ {
					if math.Abs(fr[k].Midi-center) < opt.Tolerance {
						away = false
						break
					}
				}
				if away {
					segs = append(segs, seg{start, i})
					start = i
					continue
				}
			}
			// energy re-attack: dip then rise inside a voiced run (repeated note)
			if i-start >= minFrames && i+2 < r.b {
				lo := fr[i].DB
				var prevMax float64 = -200
				for k := max(start, i-15); k < i; k++ {
					prevMax = math.Max(prevMax, fr[k].DB)
				}
				nextMax := math.Max(fr[i+1].DB, fr[i+2].DB)
				if lo < fr[i-1].DB && lo <= fr[i+1].DB && prevMax-lo >= opt.SplitDB && nextMax-lo >= opt.SplitDB*0.6 {
					segs = append(segs, seg{start, i})
					start = i
				}
			}
		}
		segs = append(segs, seg{start, r.b})
	}
	// 3. merge too-short segments into a neighbour with similar pitch, else drop (glide frames)
	var kept []seg
	slideNext := false
	slideFrom := -1
	var slides []bool
	for _, s := range segs {
		if s.b-s.a >= minFrames {
			if slideNext && slideFrom >= 0 {
				// the glide frames belong to this note: it starts where the glide began
				s.a = slideFrom
			}
			kept = append(kept, s)
			slides = append(slides, slideNext)
			slideNext = false
			slideFrom = -1
			continue
		}
		// short: attach to the previous kept segment if contiguous and close in pitch
		if n := len(kept); n > 0 && kept[n-1].b == s.a && math.Abs(segPitch(fr, s)-segPitch(fr, kept[n-1])) < opt.Tolerance {
			kept[n-1].b = s.b
			continue
		}
		// glide or blip: if it runs straight into the next segment it is a slide-in
		if !slideNext || slideFrom < 0 {
			slideFrom = s.a
		}
		slideNext = true
	}
	maxDB := -200.0
	for _, f := range fr {
		if f.Voiced {
			maxDB = math.Max(maxDB, f.DB)
		}
	}
	var notes []Note
	for i, s := range kept {
		mid := make([]float64, 0)
		trim := (s.b - s.a) / 5
		for k := s.a + trim; k < s.b-trim; k++ {
			mid = append(mid, fr[k].Midi)
		}
		if len(mid) == 0 {
			for k := s.a; k < s.b; k++ {
				mid = append(mid, fr[k].Midi)
			}
		}
		m := median(mid)
		p := int(math.Round(m))
		var clar, stable, pk float64
		pk = -200
		for k := s.a; k < s.b; k++ {
			clar += fr[k].Clarity
			if math.Abs(fr[k].Midi-m) < 0.5 {
				stable++
			}
			pk = math.Max(pk, fr[k].DB)
		}
		n := float64(s.b - s.a)
		conf := (clar / n) * (0.5 + 0.5*stable/n)
		// short notes are less certain
		if dur := n * hop / sr; dur < 0.12 {
			conf *= 0.85
		}
		vel := 0.35 + 0.65*clampF((pk-(maxDB-36))/36, 0, 1)
		var start float64
		if s.a > 0 && fr[s.a-1].Voiced {
			// split inside a sounding run (legato or re-articulation): the change
			// shows up once the analysis window is about half into the new note
			start = math.Max(0, fr[s.a].T-0.012)
		} else {
			start = refineOnset(x, fr[s.a].T-float64(win)/2/sr, gate)
		}
		end := fr[s.b-1].T + float64(hop)/sr
		if i+1 < len(kept) {
			nextStart := fr[kept[i+1].a].T - 0.012
			end = math.Min(end, math.Max(start+0.01, nextStart))
		}
		notes = append(notes, Note{Start: round4(start), End: round4(end), Pitch: p, Cents: math.Round((m - float64(p)) * 100),
			Velocity: round2(vel), Confidence: round2(conf), Low: conf < opt.MinConfidence, Slide: slides[i]})
	}
	return notes
}

func segPitch(fr []Frame, s seg) float64 {
	var xs []float64
	for k := s.a; k < s.b; k++ {
		xs = append(xs, fr[k].Midi)
	}
	return median(xs)
}

// refineOnset finds the first 2.5 ms block within 60 ms before t0 that exceeds half the gate.
func refineOnset(x []float64, t0, gate float64) float64 {
	blk := 40 // 2.5 ms at 16 kHz
	thr := math.Pow(10, (gate-6)/20)
	end := int(math.Max(0, (t0+0.03)*sr))
	start := int(math.Max(0, (t0-0.06)*sr))
	if end > len(x) {
		end = len(x)
	}
	var rms []float64
	for i := start; i+blk <= end; i += blk / 2 {
		var e float64
		for k := i; k < i+blk; k++ {
			e += x[k] * x[k]
		}
		rms = append(rms, math.Sqrt(e/float64(blk)))
	}
	if len(rms) == 0 {
		return math.Max(0, t0)
	}
	// start from the quietest point, so a previous note's release tail in the
	// search window is not mistaken for this note's attack
	lo := 0
	for i, v := range rms {
		if v < rms[lo] {
			lo = i
		}
	}
	for i := lo; i < len(rms); i++ {
		if rms[i] >= thr {
			return float64(start+i*blk/2) / sr
		}
	}
	return math.Max(0, t0)
}

func round4(x float64) float64 { return math.Round(x*10000) / 10000 }

func clampF(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) }

// DetectClick finds the first sharp transient in a buffer (latency measurement).
// It returns the time in seconds, or -1.
func DetectClick(buf *audio.Buffer, threshold float64) float64 {
	m := buf.Mono()
	var pk float64
	for _, v := range m {
		pk = math.Max(pk, math.Abs(float64(v)))
	}
	if pk == 0 {
		return -1
	}
	for i, v := range m {
		if math.Abs(float64(v)) >= threshold*pk {
			return float64(i) / float64(buf.SampleRate)
		}
	}
	return -1
}
