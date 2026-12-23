package dsp

import (
	"github.com/apv022/noisemachine/internal/audio"
	"testing"
)

func TestLayerEvents(t *testing.T) {
	b := audio.NewBuffer(48000, 1, 256)
	for i := range b.Channels[0] {
		b.Channels[0][i] = 1
	}
	base := SampleZone{Buf: b, Root: 60, High: 127, KeyTrack: 100}
	lo, a, c, off := base, base, base, base
	lo.VelHigh = .5
	a.VelLow = .5
	a.SeqLen = 2
	a.Seq = 1
	a.Choke = 1
	a.OneShot = true
	c = a
	c.Seq = 2
	c.Pan = -1
	c.Tune = 1200
	c.LoopEnd = 256
	c.Crossfade = 32
	off.Release = true
	s := NewSampler(48000, 1, []SampleZone{lo, a, c, off})
	s.SetParams(Params{"loop": 1})
	s.NoteOn(1, 60, 1)
	s.NoteOn(2, 60, 1)
	if len(s.voices) != 2 || !s.voices[0].choked || s.voices[1].inc != 2 {
		t.Fatal("sequence, choke or tuning")
	}
	l, r := make([]float32, 512), make([]float32, 512)
	s.Process(l, r)
	if l[510] <= 0 || r[510] > 1e-5 || s.voices[1].pos != 128 {
		t.Fatalf("pan or loop %g %g %g", l[510], r[510], s.voices[1].pos)
	}
	s.NoteOff(2)
	if s.voices[1].released || !s.voices[0].zone.Release {
		t.Fatal("one shot or release")
	}
	s.NoteOn(3, 60, .25)
	if s.voices[2].zone.VelHigh != .5 {
		t.Fatal("velocity")
	}
}
