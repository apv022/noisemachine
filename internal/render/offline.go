package render

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

// Render renders the project into sink.
func Render(ctx context.Context, p *model.Project, load AssetLoader, opt Options, sink Sink) (*Result, error) {
	t0 := time.Now()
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
	s, err := NewStream(ctx, p, load, opt)
	if err != nil {
		return nil, err
	}
	res := s.res
	fs := s.fs
	prerollF := int(math.Round((res.StartSec - s.start) * fs))
	musicEndF := s.toFrame(end)
	tailFrames := int(s.tail() * fs)
	hardEnd := musicEndF + tailFrames + s.latency
	silentRun, silenceNeed := 0, int(0.25*fs)
	if opt.Metronome {
		s.SetClicks(opt.StartBeat, end)
	}
	written := 0 // frames delivered to sink (after preroll/latency trim)
	trim := prerollF + s.latency
	auto := opt.TailMode == "" || opt.TailMode == "auto"
	for s.frame < hardEnd {
		if ctx.Err() != nil {
			return nil, ErrCancelled
		}
		f0 := s.frame
		n := min(chunk, hardEnd-f0)
		s.Process(n)
		if opt.MeterBlock > 0 {
			for _, st := range s.order {
				meterAccum(st, n, opt.MeterBlock, res)
			}
		}
		// silence detection for auto tail
		var pk float32
		for i := 0; i < n; i++ {
			pk = max(pk, abs32(s.OutL[i]), abs32(s.OutR[i]))
		}
		pastMusic := f0+n > musicEndF+s.latency
		if pastMusic && pk < 3e-5 && !s.sounding() {
			silentRun += n
		} else {
			silentRun = 0
		}
		// deliver, trimming preroll+latency from the front
		a, b := min(n, max(0, trim-f0)), n
		if a < b {
			if err := sink.Write("mix", "master", s.OutL[a:b], s.OutR[a:b]); err != nil {
				return nil, err
			}
			for _, st := range s.order {
				if st.t.Kind == "master" || !st.audible {
					continue
				}
				if opt.Stems == "processed" || opt.Stems == "both" {
					if err := writeStem(sink, "stem", st, st.l, st.r, f0, b, prerollF+st.arrive, written+b-a); err != nil {
						return nil, err
					}
				}
				if st.dryL != nil {
					if err := writeStem(sink, "dry", st, st.dryL, st.dryR, f0, b, prerollF+st.inArrive, written+b-a); err != nil {
						return nil, err
					}
				}
			}
			written += b - a
		}
		if opt.Progress != nil {
			opt.Progress(math.Min(1, float64(s.frame)/float64(hardEnd)))
		}
		if pastMusic && silentRun >= silenceNeed && auto {
			break
		}
	}
	// Flush stems so every stem has exactly the mix's length.
	if fl, ok := sink.(interface{ Pad(frames int) error }); ok {
		if err := fl.Pad(written); err != nil {
			return nil, err
		}
	}
	for _, st := range s.order {
		for _, in := range st.inserts {
			switch fx := in.fx.(type) {
			case *dsp.Compressor:
				res.GainReduction[in.id] = round2(fx.MaxReduction)
			case *dsp.Limiter:
				res.GainReduction[in.id] = round2(fx.MaxReduction)
			case dsp.Reporter:
				if v, ok := fx.Report()["maxGr"]; ok {
					res.GainReduction[in.id] = round2(v)
				}
			}
		}
	}
	res.Frames = written
	res.MusicFrames = min(written, musicEndF-prerollF)
	res.TailFrames = written - res.MusicFrames
	res.RenderSec = time.Since(t0).Seconds()
	return res, nil
}

// tail is the longest time in seconds to keep rendering after the music ends.
func (s *Stream) tail() float64 {
	maxTail := s.opt.TailSeconds
	switch s.opt.TailMode {
	case "none":
		return 0
	case "", "auto":
		est := 0.5
		for _, st := range s.order {
			chain := 2.0
			for _, in := range st.inserts {
				if !in.bypass {
					chain += in.fx.Tail()
				}
			}
			est = max(est, chain)
		}
		if maxTail <= 0 || maxTail > est {
			maxTail = est
		}
		return min(60, maxTail)
	}
	return maxTail
}

func (s *Stream) sounding() bool {
	for _, st := range s.order {
		if st.inst != nil && st.inst.Active() {
			return true
		}
	}
	return false
}

// writeStem trims a per-track latency so stems line up with the mix. The stem
// timeline starts at engine frame trim for this track and never runs longer
// than the mix (limit = mix frames delivered after this chunk).
func writeStem(sink Sink, kind string, st *trackState, l, r []float32, f0, b, trim, limit int) error {
	a, e := max(0, trim-f0), b
	cnt := &st.stemW
	if kind == "dry" {
		cnt = &st.dryW
	}
	if room := limit - *cnt; e-a > room {
		e = a + room
	}
	if a >= e {
		return nil
	}
	*cnt += e - a
	return sink.Write(kind, st.t.ID, l[a:e], r[a:e])
}

func meterAccum(st *trackState, n, mb int, res *Result) {
	for i := 0; i < n; i++ {
		st.meterAcc = max(st.meterAcc, abs32(st.l[i]), abs32(st.r[i]))
		st.meterCnt++
		if st.meterCnt == mb {
			res.Meters[st.t.ID] = append(res.Meters[st.t.ID], float32(math.Round(float64(st.meterAcc)*1000)/1000))
			st.meterAcc, st.meterCnt = 0, 0
		}
	}
}
