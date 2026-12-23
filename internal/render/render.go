// Package render is the single authoritative audio engine. Exports, stems,
// previews and the browser's playback buffers all come from here.
package render

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/clipfx"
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
	// Blob returns the bytes of a non-audio asset (amp models, wavetables).
	Blob func(id string) ([]byte, error)
	// Live turns on level glides and click removal at edits, seeks and stops,
	// and lets edits reuse the clips that did not change.
	Live bool
	// Direct lists tracks that are monitored live: they skip latency
	// compensation, and inserts that delay by more than 128 frames are bypassed
	// on their way to the output.
	Direct []string
	// Run calls f(0..n-1), possibly in parallel, and returns when all are done.
	Run func(n int, f func(i int))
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

func round2(x float64) float64 { return math.Round(x*100) / 100 }

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

func hashString(s string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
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

// ClipAudio prepares time and pitch edits once per source and settings.
// The cached result is immutable and shares the source cache's byte limit.
func ClipAudio(ctx context.Context, p *model.Project, c *model.Clip, b *audio.Buffer, frames int) (*audio.Buffer, error) {
	if !clipfx.HasEdits(c) && len(c.Warps) == 0 && (c.Stretch == 0 || c.Stretch == 1) && c.Semitones == 0 && c.Formant == 0 {
		return nil, nil
	}
	var locations []int
	if len(c.Warps) > 0 {
		tm := p.TempoMap()
		start := tm.Seconds(c.Start)
		for _, w := range c.Warps {
			locations = append(locations, int(math.Round((tm.Seconds(c.Start+w.At)-start)*float64(b.SampleRate))))
		}
	}
	key := cacheKey{rate: b.SampleRate}
	if a := p.Asset(c.Asset); a != nil && a.SHA256 != "" {
		key.sha = "clip:" + sigOf(a.SHA256, frames, c.Offset, c.Stretch, c.Semitones, c.Formant, c.StretchMode, c.PitchEdits, c.Warps, locations)
		if hit := assetCache.get(key); hit != nil {
			return hit, nil
		}
	}
	var out *audio.Buffer
	var err error
	if len(c.Warps) > 0 {
		out, err = clipfx.Warp(ctx, b, c, frames, locations)
	} else {
		out, err = clipfx.Transform(ctx, b, c, frames)
	}
	if err == nil && key.sha != "" {
		assetCache.put(key, out)
	}
	return out, err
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
			rate: math.Pow(2, c.Pitch/12), gain: dsp.DBToGain(c.Gain), fadeIn: int(c.FadeIn * fs), fadeOut: int(c.FadeOut * fs), reverse: c.Reverse,
			shapeIn: c.FadeInShape, shapeOut: c.FadeOutShape, env: c.GainPoints, envFS: fs, invert: c.InvertPhase, mode: c.ChannelMode}
		if c.RemoveDC {
			r.dc = dcOf(b)
		}
		pre, err := ClipAudio(ctx, p, c, b, r.endF-r.startF)
		if err != nil {
			return nil, fmt.Errorf("clip %s: %w", c.ID, err)
		}
		if pre != nil {
			b, r.buf, r.offsetF = pre, pre, 0
			if c.RemoveDC {
				r.dc = dcOf(b)
			}
		}
		if len(c.Comp) > 0 {
			// A comp uses the alternate take's source, never another comp.
			// Copy before writing so cached takes stay immutable.
			frames := r.endF - r.startF
			if frames <= 0 || frames > 1<<25 {
				return nil, fmt.Errorf("clip %s: comp exceeds scratch memory allowance", c.ID)
			}
			mix := audio.NewBuffer(int(fs), 2, frames)
			offset := min(b.Frames(), int(math.Round(r.offsetF)))
			for j, ch := range mix.Channels {
				copy(ch, b.Channels[j][offset:])
			}
			for _, part := range c.Comp {
				src, _ := p.FindClip(part.Clip)
				if src == nil {
					return nil, fmt.Errorf("missing take %s", part.Clip)
				}
				alt := getAsset(src.Asset)
				if alt == nil {
					return nil, fmt.Errorf("missing take audio %s", src.Asset)
				}
				start := toFrame(src.Start)
				off := int(math.Round(src.Offset * fs))
				processed, err := ClipAudio(ctx, p, src, alt, toFrame(src.End())-start)
				if err != nil {
					return nil, err
				}
				if processed != nil {
					alt, off = processed, 0
				}
				lo, hi := toFrame(part.From)-r.startF, toFrame(part.To)-r.startF
				first := toFrame(part.From) - start + off
				if lo < 0 || hi > frames || hi <= lo || first < 0 || first+hi-lo > alt.Frames()+1 {
					return nil, fmt.Errorf("comp outside take %s", src.ID)
				}
				fade := max(1, min(int(fs*.005), (hi-lo)/2))
				for j, ch := range mix.Channels {
					for i := lo; i < hi && first+i-lo < alt.Frames(); i++ {
						f := float32(min(fade, i-lo, hi-1-i)) / float32(fade)
						ch[i] += (alt.Channels[j][first+i-lo] - ch[i]) * f
					}
				}
			}
			b, r.buf, r.offsetF = mix, mix, 0
			if c.RemoveDC {
				r.dc = dcOf(b)
			}
		}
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
			changed := 0
			if n > 1 {
				r.tuneLo, r.tuneHi, r.tuneFade = first, first+n, max(1, int(.01*fs))
				pad := int(.25 * fs)
				last := min(b.Frames(), first+n+pad)
				first = max(0, first-pad)
				n = last - first
				// Charge the retained output by bytes, not elapsed time. Analysis
				// uses bounded overlapping windows regardless of the clip length.
				size := int64(n) * int64(len(b.Channels)) * 4
				if size > int64(*budget) {
					return nil, fmt.Errorf("clip %s: tuned audio exceeds the render memory budget", c.ID)
				}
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
				tuned, count, err := clipfx.Correct(ctx, window, func(start, end float64) []int {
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
					*budget -= int(size)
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
