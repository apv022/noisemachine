package live

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/apv022/noisemachine/internal/core"
)

func (h *Engine) beginRecording(ctx context.Context, s *sessionDevice, a core.Args) (any, error) {
	info := s.dev.Info
	pr := s.current.Project()
	var tracks []*recTrack
	midi := map[string][]recNote{}
	for _, t := range pr.Tracks {
		if t.Kind == "instrument" && t.Armed {
			midi[t.ID] = nil
		}
		if t.Kind != "audio" || !t.Armed {
			continue
		}
		left, right := parseInput(t.Input)
		if left >= info.InChannels || right >= info.InChannels {
			return nil, core.Errf("invalid", "track %s needs an unavailable input", t.ID)
		}
		tracks = append(tracks, &recTrack{Track: t.ID, Name: t.Name, A: left, B: right})
	}
	if len(tracks) == 0 && len(midi) == 0 {
		return nil, core.Errf("invalid", "arm an audio or instrument track with track set --armed first")
	}
	if len(tracks) > 0 && !info.HasIn {
		return nil, core.Errf("invalid", "select an input with audio set --input first")
	}
	// Wait for the duplex clocks before anchoring the first sample.
	deadline := time.NewTimer(4 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	var ready bool
	for !ready {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, core.Errf("unavailable", "capture clock did not start")
		case <-tick.C:
			s.do(func(p *player) {
				ready = p.tm.valid && (len(tracks) == 0 || p.tm.inValid && p.in.j >= int64(info.Rate/4))
			})
		}
	}
	root, err := h.project.Store.Path(".nm/recordings")
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	if _, err = h.project.Store.Path(".nm/recordings/session"); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(root, "rec-")
	if err != nil {
		return nil, err
	}
	beat := a.Float("beat")
	if !a.Has("beat") {
		beat = s.status().Beat
	}
	meta := &session{MIDI: midi, dir: dir, Rate: info.Rate, Started: time.Now().UTC().Format(time.RFC3339), Tracks: tracks, Beat: beat}
	var r *recorder
	if len(tracks) > 0 {
		r, err = newRecorder(dir, info.Rate, info.InChannels, tracks)
		if err != nil {
			return nil, err
		}
	}
	if err = meta.save(dir); err != nil {
		if r != nil {
			r.done.Store(true)
			_ = r.finish()
		}
		return nil, err
	}
	s.rec, s.meta = r, meta
	_, length := pr.BarStart(beat)
	count := int(math.Round(float64(a.Int("countIn")) * length * 60 * float64(info.Rate) / s.current.Tempo(beat)))
	s.do(func(p *player) {
		from := p.s.FrameAt(beat)
		p.set.MetroRec = a.Bool("click")
		if count > 0 {
			p.countIn(from, count)
		} else {
			p.play(from)
		}
		p.startRecording(r, from, 0)
	})
	st := s.status()
	st.Session = filepath.Base(dir)
	return st, nil
}

func (s *sessionDevice) finishRecording() (Status, error) {
	r, meta := s.rec, s.meta
	var result recResult
	offset := int64(math.Round(s.current.Project().RecordOffsetMs * float64(meta.Rate) / 1000))
	s.do(func(p *player) { result = p.stopRecording(offset); p.stop() })
	var err error
	if r != nil {
		err = r.finish()
		s.do(func(p *player) { p.in.rec = nil })
		meta.Lost = r.lost.Load()
	}
	s.rec, s.meta = nil, nil
	if err != nil {
		return Status{}, fmt.Errorf("recording %s: %w", filepath.Base(meta.dir), err)
	}
	for track := range meta.MIDI {
		meta.MIDI[track], _ = notesOnSong(result.notes, track, result.segs, result.endK, result.lat, result.from, result.to, result.proj)
	}
	meta.Takes, meta.Finished = result.takes, true
	if err = meta.save(meta.dir); err != nil {
		return Status{}, err
	}
	st := s.status()
	st.Session = filepath.Base(meta.dir)
	return st, nil
}
