package render

import (
	"context"
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/model"
)

const fs = 48000

func sineAsset(freq, amp, sec float64) *audio.Buffer {
	n := int(sec * fs)
	b := audio.NewBuffer(fs, 1, n)
	for i := 0; i < n; i++ {
		b.Channels[0][i] = float32(amp * math.Sin(2*math.Pi*freq*float64(i)/fs))
	}
	return b
}

func impulseAsset() *audio.Buffer {
	b := audio.NewBuffer(fs, 1, 4800)
	b.Channels[0][0] = 0.8
	return b
}

func loader(m map[string]*audio.Buffer) AssetLoader {
	return func(id string) (*audio.Buffer, error) { return m[id], nil }
}

func addAudioTrack(p *model.Project, asset string, start, length float64) *model.Track {
	t := &model.Track{ID: p.NewID("t"), Name: "a", Kind: "audio", Output: "master", Inserts: []*model.Effect{}, Sends: []*model.Send{}, Automation: []*model.Lane{}}
	t.Clips = []*model.Clip{{ID: p.NewID("c"), Kind: "audio", Start: start, Length: length, Asset: asset, Swing: -1, Notes: []*model.Note{}}}
	p.Tracks = append(p.Tracks, t)
	return t
}

func addSynth(p *model.Project, typ string, params map[string]float64, notes ...*model.Note) *model.Track {
	t := &model.Track{ID: p.NewID("t"), Name: typ, Kind: "instrument", Output: "master", Instrument: &model.Instrument{Type: typ, Params: params},
		Inserts: []*model.Effect{}, Sends: []*model.Send{}, Automation: []*model.Lane{}}
	c := &model.Clip{ID: p.NewID("c"), Kind: "midi", Start: 0, Length: 16, Swing: -1, Notes: notes}
	t.Clips = []*model.Clip{c}
	p.Tracks = append(p.Tracks, t)
	return t
}

func render(t *testing.T, p *model.Project, assets map[string]*audio.Buffer, opt Options) (*MemorySink, *Result) {
	t.Helper()
	sink := NewMemorySink(fs)
	res, err := Render(context.Background(), p, loader(assets), opt, sink)
	if err != nil {
		t.Fatal(err)
	}
	return sink, res
}

func firstOnset(ch []float32, thr float32) int {
	for i, v := range ch {
		if v > thr || v < -thr {
			return i
		}
	}
	return -1
}

func peak(ch []float32) float64 {
	var m float64
	for _, v := range ch {
		if a := math.Abs(float64(v)); a > m {
			m = a
		}
	}
	return m
}

func TestAudioClipTimingAcrossTempoChange(t *testing.T) {
	p := model.New("t")
	p.TempoPoints = []model.TempoPoint{{ID: "tp1", Beat: 4, BPM: 90}}
	// clips at beat 2 (1.0 s) and beat 6 (2.0 s + 2 beats at 90 = 3.333 s)
	addAudioTrack(p, "imp", 2, 1)
	addAudioTrack(p, "imp", 6, 1)
	s, _ := render(t, p, map[string]*audio.Buffer{"imp": impulseAsset()}, Options{TailMode: "none", EndBeat: 8})
	l := s.Mix.Channels[0]
	want := []int{48000, int(math.Round((2 + 2*60.0/90) * fs))}
	var got []int
	for i, v := range l {
		if v > 0.3 {
			got = append(got, i)
		}
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("impulses at %v, want %v", got, want)
	}
	// total length = 8 beats = 2 s + 4 beats @ 90 = 4.667 s
	if f := s.Mix.Frames(); f != int(math.Round((2+4*60.0/90)*fs)) {
		t.Fatalf("frames %d", f)
	}
}

func TestNoteOnsetSampleAccurate(t *testing.T) {
	p := model.New("t")
	addSynth(p, "lead", map[string]float64{"osc1.wave": 0, "amp.attack": 0.001, "filter.type": 0, "lfo.toPitch": 0, "drift": 0, "unison.voices": 1},
		&model.Note{ID: "n1", Pitch: 69, Start: 1.37, Length: 0.5, Velocity: 1})
	s, _ := render(t, p, nil, Options{TailMode: "none", EndBeat: 4})
	on := firstOnset(s.Mix.Channels[0], 1e-4)
	want := int(math.Round(1.37 * 0.5 * fs))
	if on < want || on > want+48 {
		t.Fatalf("onset %d want %d (+1 ms)", on, want)
	}
}

func TestGainPanMuteSolo(t *testing.T) {
	p := model.New("t")
	a := addAudioTrack(p, "sine", 0, 4)
	a.Gain = -6.0206
	b := addAudioTrack(p, "sine", 0, 4)
	b.Pan = -1
	assets := map[string]*audio.Buffer{"sine": sineAsset(1000, 0.5, 3)}
	b.Mute = true
	s, _ := render(t, p, assets, Options{TailMode: "none"})
	if pk := peak(s.Mix.Channels[0]); math.Abs(pk-0.25) > 0.002 {
		t.Fatalf("gain: peak %f want 0.25", pk)
	}
	b.Mute = false
	b.Solo = true
	s, _ = render(t, p, assets, Options{TailMode: "none"})
	if pk := peak(s.Mix.Channels[1]); pk > 1e-6 {
		t.Fatalf("pan hard left leaked to right: %f", pk)
	}
	if pk := peak(s.Mix.Channels[0]); math.Abs(pk-0.5) > 0.003 {
		t.Fatalf("solo/pan left peak %f want 0.5", pk)
	}
}

func TestBusRoutingAndSends(t *testing.T) {
	p := model.New("t")
	bus := &model.Track{ID: p.NewID("t"), Name: "bus", Kind: "bus", Output: "master", Gain: -6.0206, Inserts: []*model.Effect{}, Sends: []*model.Send{}, Clips: []*model.Clip{}, Automation: []*model.Lane{}}
	a := addAudioTrack(p, "sine", 0, 4)
	p.Tracks = append(p.Tracks, bus)
	a.Output = bus.ID
	s, _ := render(t, p, map[string]*audio.Buffer{"sine": sineAsset(500, 0.5, 2)}, Options{TailMode: "none"})
	if pk := peak(s.Mix.Channels[0]); math.Abs(pk-0.25) > 0.002 {
		t.Fatalf("bus gain: %f", pk)
	}
	// send to the bus at 0 dB as well as direct out -> 0.5 + 0.25
	a.Output = "master"
	a.Sends = []*model.Send{{ID: "s1", Bus: bus.ID, Level: 0}}
	s, _ = render(t, p, map[string]*audio.Buffer{"sine": sineAsset(500, 0.5, 2)}, Options{TailMode: "none"})
	if pk := peak(s.Mix.Channels[0]); math.Abs(pk-0.75) > 0.004 {
		t.Fatalf("send sum: %f", pk)
	}
	// soloing the bus keeps its source audible but drops the direct path
	bus.Solo = true
	s, _ = render(t, p, map[string]*audio.Buffer{"sine": sineAsset(500, 0.5, 2)}, Options{TailMode: "none"})
	if pk := peak(s.Mix.Channels[0]); math.Abs(pk-0.25) > 0.003 {
		t.Fatalf("solo bus: %f", pk)
	}
}

func TestLimiterCeilingAndLatencyCompensation(t *testing.T) {
	p := model.New("t")
	addAudioTrack(p, "loud", 0, 4)
	addAudioTrack(p, "imp", 0, 1)
	p.Tracks[0].Gain = 12
	p.Tracks[0].Inserts = []*model.Effect{{ID: "fx1", Type: "limiter", Mix: 1, Params: map[string]float64{"ceiling": -1}}}
	assets := map[string]*audio.Buffer{"loud": sineAsset(220, 0.9, 2), "imp": impulseAsset()}
	p.Tracks[0].Gain = 0
	p.Tracks[0].Inserts[0].Params["input"] = 18
	s, res := render(t, p, assets, Options{TailMode: "none", Stems: "both"})
	ceil := math.Pow(10, -1.0/20)
	if res.LatencyFrames <= 0 {
		t.Fatal("limiter reported no latency")
	}
	// the impulse track has no latency; it must still land exactly at frame 0
	imp := s.Stems[p.Tracks[1].ID]
	if on := firstOnset(imp.Channels[0], 0.3); on != 0 {
		t.Fatalf("impulse stem onset %d", on)
	}
	if on := firstOnset(s.Mix.Channels[0], 0.7); on != 0 {
		t.Fatalf("mix onset %d (latency not compensated)", on)
	}
	lim := s.Stems[p.Tracks[0].ID]
	if pk := peak(lim.Channels[0]); pk > ceil+1e-6 {
		t.Fatalf("limiter peak %f > ceiling %f", pk, ceil)
	}
	for id, st := range s.Stems {
		if st.Frames() != s.Mix.Frames() {
			t.Fatalf("stem %s has %d frames, mix %d", id, st.Frames(), s.Mix.Frames())
		}
	}
	// processed stems sum to the mix when the master has no inserts
	var maxErr float64
	for i := 0; i < s.Mix.Frames(); i++ {
		var sum float64
		for _, st := range s.Stems {
			sum += float64(st.Channels[0][i])
		}
		if e := math.Abs(sum - float64(s.Mix.Channels[0][i])); e > maxErr {
			maxErr = e
		}
	}
	if maxErr > 1e-5 {
		t.Fatalf("stems do not sum to mix: max err %g", maxErr)
	}
}

func TestDelayTailNotChopped(t *testing.T) {
	p := model.New("t")
	a := addAudioTrack(p, "imp", 0, 1)
	a.Inserts = []*model.Effect{{ID: "fx1", Type: "delay", Mix: 1, Params: map[string]float64{"sync": 9, "feedback": 0.5, "wow": 0, "flutter": 0}}}
	s, res := render(t, p, map[string]*audio.Buffer{"imp": impulseAsset()}, Options{EndBeat: 1})
	if res.TailFrames <= 0 {
		t.Fatal("no tail rendered")
	}
	// the last 0.25 s of the render must be (near) silent: nothing chopped
	n := s.Mix.Frames()
	if pk := peak(s.Mix.Channels[0][n-fs/4:]); pk > 1e-3 {
		t.Fatalf("tail chopped: end peak %f", pk)
	}
	// echoes of 1/4 at 120 bpm = 0.5 s
	if pk := peak(s.Mix.Channels[0][fs/2-200 : fs/2+2000]); pk < 0.05 {
		t.Fatalf("first echo missing: %f", pk)
	}
}

func TestDeterministicAndCancel(t *testing.T) {
	p := model.New("t")
	addSynth(p, "pad", map[string]float64{}, &model.Note{ID: "n1", Pitch: 60, Start: 0, Length: 4, Velocity: 0.8},
		&model.Note{ID: "n2", Pitch: 64, Start: 0, Length: 4, Velocity: 0.8})
	addSynth(p, "drums", map[string]float64{}, &model.Note{ID: "n3", Pitch: 36, Start: 0, Length: 0.25, Velocity: 1},
		&model.Note{ID: "n4", Pitch: 38, Start: 1, Length: 0.25, Velocity: 1})
	s1, _ := render(t, p, nil, Options{})
	s2, _ := render(t, p, nil, Options{})
	if s1.Mix.Frames() != s2.Mix.Frames() {
		t.Fatal("lengths differ")
	}
	for i := range s1.Mix.Channels[0] {
		if s1.Mix.Channels[0][i] != s2.Mix.Channels[0][i] {
			t.Fatalf("not deterministic at %d", i)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Render(ctx, p, nil, Options{}, NewMemorySink(fs)); err != ErrCancelled {
		t.Fatalf("want cancel, got %v", err)
	}
}

func TestAutomationGain(t *testing.T) {
	p := model.New("t")
	a := addAudioTrack(p, "sine", 0, 8)
	a.Automation = []*model.Lane{{ID: "l1", Param: "gain", Points: []model.AutoPoint{{Beat: 0, Value: 0}, {Beat: 2, Value: 0}, {Beat: 2, Value: -70, Curve: ""}, {Beat: 4, Value: -70}}}}
	s, _ := render(t, p, map[string]*audio.Buffer{"sine": sineAsset(500, 0.5, 4)}, Options{TailMode: "none", EndBeat: 4})
	if pk := peak(s.Mix.Channels[0][:fs-100]); math.Abs(pk-0.5) > 0.003 {
		t.Fatalf("before: %f", pk)
	}
	if pk := peak(s.Mix.Channels[0][fs+200:]); pk > 1e-6 {
		t.Fatalf("after automation to -inf: %f", pk)
	}
}

func TestSwing(t *testing.T) {
	if got := SwingBeat(0.25, 0.5); math.Abs(got-0.375) > 1e-9 {
		t.Fatal(got)
	}
	if got := SwingBeat(0.5, 0.5); math.Abs(got-0.5) > 1e-9 {
		t.Fatal(got)
	}
	if got := SwingBeat(0.75, 0); got != 0.75 {
		t.Fatal(got)
	}
}

func TestMissingAssetWarns(t *testing.T) {
	p := model.New("t")
	addAudioTrack(p, "gone", 0, 4)
	_, res := render(t, p, map[string]*audio.Buffer{}, Options{TailMode: "none"})
	if len(res.Warnings) == 0 {
		t.Fatal("expected a missing-asset warning")
	}
}

func TestHitMoveWithTempoChangeAndSourceOffset(t *testing.T) {
	const rate = 44100
	p := model.New("hit")
	p.TempoPoints = []model.TempoPoint{{ID: "tp1", Beat: 2, BPM: 90}}
	c := addAudioTrack(p, "beat", 1, 3).Clips[0]
	c.Offset = .1
	b := audio.NewBuffer(rate, 2, rate*2)
	b.Channels[1][rate/2] = .8
	b.Channels[0][rate] = .75
	for _, delta := range []int{101, -101, 250, -250} {
		c.HitMove = &model.HitMove{FromMs: 350, ToMs: 450, ShiftMs: delta}
		s, _ := render(t, p, map[string]*audio.Buffer{"beat": b}, Options{SampleRate: rate, TailMode: "none"})
		// Song time 0.5 s + (source 0.5 s - offset 0.1 s).
		expected := rate*9/10 + int(math.Round(float64(delta)*rate/1000))
		for ch, samples := range s.Mix.Channels {
			want := expected
			if ch == 0 {
				want = rate * 14 / 10
			}
			count := 0
			for i, sample := range samples {
				if math.Abs(float64(sample)) > .1 {
					count++
					if i != want {
						t.Fatalf("move %d ms: channel %d at %d, want %d", delta, ch, i, want)
					}
				}
			}
			if count != 1 {
				t.Fatalf("channel %d: got %d impulses", ch, count)
			}
		}
	}
}
