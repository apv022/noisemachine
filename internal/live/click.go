package live

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/core"
)

// testClick measures residual timing after device clock compensation. Use a
// dedicated loopback rather than an open microphone near a speaker.
func (s *sessionDevice) testClick(ctx context.Context) (any, error) {
	if !s.dev.Info.HasIn {
		return nil, core.Errf("invalid", "select a loopback input with audio set --input first")
	}
	fs := s.dev.Info.Rate
	buf := audio.NewBuffer(fs, 1, fs/20)
	at := fs / 40
	buf.Channels[0][at] = 0.4
	var predicted, frame int64
	var estimates [16]int64
	var count int
	var started bool
	until := time.NewTimer(4 * time.Second)
	defer until.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	window := int64(fs / 5)
	x := make([]float32, window*2)
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-until.C:
			return nil, core.Errf("unavailable", "device clocks or captured audio unavailable")
		case <-tick.C:
		}
		var ready, busy bool
		s.do(func(p *player) {
			busy = p.playing || p.recording
			if busy {
				return
			}
			if !started {
				if p.in.j < int64(fs) || !p.tm.valid || !p.tm.inValid {
					return
				}
				frame = p.k + int64(at)
				predicted = p.inputFor(frame, p.tm.silence)
				if predicted < window {
					return
				}
				p.aud.start(buf, 1, "test click", false, false)
				started = true
				return
			}
			// Use the median clock mapping across the capture interval. A
			// single timing snapshot can straddle a delayed playback callback.
			// The estimate never uses the position of the returned waveform.
			if count < len(estimates) {
				estimates[count] = p.inputFor(frame, p.tm.silence)
				count++
			}
			if p.in.j < predicted+window {
				return
			}
			samples := estimates
			slices.Sort(samples[:count])
			predicted = samples[count/2]
			if predicted < window || p.in.j < predicted+window {
				return
			}
			for i := range x {
				j := predicted - window + int64(i)
				x[i] = p.in.retro[int(j%int64(len(p.in.retro)/p.in.ch))*p.in.ch]
			}
			ready = true
		})
		if busy {
			return nil, core.Errf("invalid", "stop playback before testing the device")
		}
		if !ready {
			continue
		}
		var peak float64
		var offset int64
		for i, v := range x {
			if a := math.Abs(float64(v)); a > peak {
				peak = a
				offset = int64(i) - window
			}
		}
		if peak < 0.01 {
			return nil, core.Errf("unavailable", "no click returned through the input")
		}
		return map[string]any{"peak": peak, "offsetFrames": offset, "offsetMs": float64(offset) * 1000 / float64(fs), "rate": fs}, nil
	}
}
