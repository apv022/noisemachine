package render

import (
	"context"
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

func streamProject() *model.Project {
	p := model.New("t")
	p.Tracks = append(p.Tracks,
		&model.Track{ID: "t1", Kind: "instrument", Output: "master", Instrument: &model.Instrument{Type: "keys", Params: map[string]float64{}},
			Clips: []*model.Clip{{ID: "c1", Kind: "midi", Length: 16, Swing: -1, Notes: []*model.Note{{ID: "n1", Pitch: 60, Length: 15, Velocity: 1}}}}},
		&model.Track{ID: "t2", Kind: "bus", Output: "master"})
	p.Normalize()
	return p
}

func mustStream(t *testing.T, p *model.Project) *Stream {
	t.Helper()
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	s, err := NewStream(context.Background(), p, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func run(s *Stream, blocks, n int) []float32 {
	var out []float32
	for i := 0; i < blocks; i++ {
		s.Process(n)
		out = append(out, s.OutL[:n]...)
	}
	return out
}

func maxStep(x []float32) float64 {
	m := 0.0
	for i := 1; i < len(x); i++ {
		m = math.Max(m, math.Abs(float64(x[i]-x[i-1])))
	}
	return m
}

func TestAdoptKeepsPlaying(t *testing.T) {
	p := streamProject()
	s := mustStream(t, p)
	a := run(s, 200, 128)
	q := p.Clone()
	q.Tracks[0].Gain = -6
	q.Tracks[0].Inserts = append(q.Tracks[0].Inserts, &model.Effect{ID: "fx1", Type: "eq", Mix: 1, Params: map[string]float64{}})
	nx, err := s.Next(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	nx.Adopt(s)
	b := run(nx, 200, 128)
	if nx.states["t1"].inst != s.states["t1"].inst {
		t.Fatal("the instrument was rebuilt")
	}
	all := append(append([]float32{}, a[len(a)-2000:]...), b[:2000]...)
	if got, ref := maxStep(all), maxStep(a[len(a)-4000:]); got > ref*1.2 {
		t.Fatalf("click at the edit: step %.4f, normal %.4f", got, ref)
	}
	ratio := rmsOf(b[8000:16000]) / rmsOf(a[len(a)-8000:])
	if math.Abs(ratio-0.5) > 0.08 {
		t.Fatalf("level ratio %.3f, want about 0.5", ratio)
	}
	// deleting the held note must stop it
	r := q.Clone()
	r.Tracks[0].Clips[0].Notes = []*model.Note{}
	n3, _ := nx.Next(context.Background(), r)
	n3.Adopt(nx)
	c := run(n3, 1500, 128)
	if x := rmsOf(c[len(c)-4000:]); x > 1e-4 {
		t.Fatalf("a deleted note is still sounding (%.5f)", x)
	}
}

func rmsOf(x []float32) float64 {
	s := 0.0
	for _, v := range x {
		s += float64(v) * float64(v)
	}
	return math.Sqrt(s / float64(len(x)))
}

func TestBlockSizeDoesNotChangeSound(t *testing.T) {
	a := run(mustStream(t, streamProject()), 16, 2048)
	b := run(mustStream(t, streamProject()), 256, 128)
	for i := range a {
		if math.Abs(float64(a[i]-b[i])) > 1e-6 {
			t.Fatalf("frame %d differs: %g vs %g", i, a[i], b[i])
		}
	}
}

func TestLiveInputNotesAndStop(t *testing.T) {
	s := mustStream(t, streamProject())
	s.Stop()
	if x := rmsOf(run(s, 20, 256)); x != 0 {
		t.Fatalf("a stopped transport makes sound (%g)", x)
	}
	if s.Beat() != 0 {
		t.Fatal("a stopped transport moved")
	}
	s.NoteOn("t1", -1, 64, 1)
	if x := rmsOf(run(s, 20, 256)); x < 0.01 {
		t.Fatal("a live note is silent while stopped")
	}
	s.NoteOff("t1", -1)
	run(s, 400, 256)
	l, r := s.Input("t2", 256)
	for i := range l {
		l[i], r[i] = 0.5, 0.5
	}
	s.Process(256)
	if s.OutL[100] < 0.45 {
		t.Fatalf("live input did not reach the output: %g", s.OutL[100])
	}
	s.Process(256)
	if s.OutL[200] > 0.01 {
		t.Fatal("live input repeated")
	}
}

type sideProbe struct {
	dsp.Utility
	seen float32
}

func (s *sideProbe) SetContext(c *dsp.Context) {
	if len(c.SideL) > 0 && c.SideL[0] != 0 {
		s.seen = c.SideL[0]
	}
}

func TestSidechainComesFirst(t *testing.T) {
	p := streamProject()
	// t0 is listed before its key source t1
	p.Tracks = append([]*model.Track{{ID: "t9", Kind: "bus", Output: "master",
		Inserts: []*model.Effect{{ID: "fx1", Type: "utility", Mix: 1, Sidechain: "t1"}}}}, p.Tracks...)
	p.Normalize()
	s := mustStream(t, p)
	pr := &sideProbe{}
	in := s.states["t9"].inserts[0]
	in.fx, in.ctx = pr, pr
	run(s, 1, 2048)
	if pr.seen == 0 {
		t.Fatal("the key signal did not arrive in the same block")
	}
	p.Tracks[1].Inserts = []*model.Effect{{ID: "fx2", Type: "utility", Mix: 1, Params: map[string]float64{}, Sidechain: "t9"}}
	if p.Validate() == nil {
		t.Fatal("a sidechain loop was accepted")
	}
}

func TestLatentDryPathAligned(t *testing.T) {
	p := model.New("t")
	b := audio.NewBuffer(48000, 2, 48000)
	for i := range b.Channels[0] {
		v := float32(0.25 * math.Sin(float64(i)*0.05))
		b.Channels[0][i], b.Channels[1][i] = v, v
	}
	p.Assets = []*model.Asset{{ID: "a1", File: "assets/0123456789abcdef.wav", SampleRate: 48000, Channels: 2, Frames: 48000}}
	p.Tracks = []*model.Track{{ID: "t1", Kind: "audio", Output: "master", Clips: []*model.Clip{{ID: "c1", Kind: "audio", Asset: "a1", Length: 2, Swing: -1}},
		Inserts: []*model.Effect{{ID: "fx1", Type: "limiter", Mix: 0.5}}}}
	p.Normalize()
	sink := NewMemorySink(48000)
	if _, err := Render(context.Background(), p, func(string) (*audio.Buffer, error) { return b, nil }, Options{TailMode: "none"}, sink); err != nil {
		t.Fatal(err)
	}
	for i := 1000; i < 40000; i++ {
		if d := math.Abs(float64(sink.Mix.Channels[0][i] - b.Channels[0][i])); d > 0.002 {
			t.Fatalf("half-wet limiter combs at frame %d (off by %g)", i, d)
		}
	}
}

func TestChanceMicroRatchetPolyrow(t *testing.T) {
	p := model.New("t")
	half := 0.5
	c := &model.Clip{ID: "c1", Kind: "midi", Length: 256, LoopLength: 1, Swing: -1, Notes: []*model.Note{
		{ID: "n1", Pitch: 36, Length: 0.1, Velocity: 1, Chance: &half},
		{ID: "n2", Pitch: 38, Start: 0.5, Length: 0.25, Velocity: 1, Ratchet: 4, Micro: 0.02}}}
	count := map[int]int{}
	for _, e := range ClipNotes(p, c) {
		count[e.Pitch]++
	}
	if count[36] < 100 || count[36] > 156 || count[38] != 1024 {
		t.Fatalf("chance/ratchet counts %v", count)
	}
	c.LoopLength, c.Length = 4, 12
	c.Notes = []*model.Note{{ID: "n1", Pitch: 36, Length: 0.1, Velocity: 1}, {ID: "n2", Pitch: 42, Length: 0.1, Velocity: 1}}
	c.PolyRows = map[string]float64{"42": 3}
	count = map[int]int{}
	for _, e := range ClipNotes(p, c) {
		count[e.Pitch]++
	}
	if count[36] != 3 || count[42] != 4 {
		t.Fatalf("polymeter counts %v", count)
	}
}
