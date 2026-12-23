package live

import (
	"context"
	"testing"

	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/render"
)

func testProject() *model.Project {
	pr := model.New("live")
	pr.Tracks = []*model.Track{{ID: "t1", Kind: "instrument", Output: "master", Instrument: &model.Instrument{Type: "keys", Params: map[string]float64{}},
		Clips: []*model.Clip{{ID: "c1", Kind: "midi", Length: 4, Swing: -1, Notes: []*model.Note{{ID: "n1", Pitch: 60, Length: 3, Velocity: 1}}}}}}
	pr.Normalize()
	return pr
}

func testPlayer(t *testing.T, pr *model.Project) *player {
	t.Helper()
	s, err := render.NewStream(context.Background(), pr, nil, render.Options{Live: true, SampleRate: 48000})
	if err != nil {
		t.Fatal(err)
	}
	p := newPlayer(48000)
	p.next.Store(s)
	p.adopt()
	return p
}

func TestPlayerMetersAndEdit(t *testing.T) {
	pr := testProject()
	p := testPlayer(t, pr)
	p.play(0)
	for i := 0; i < 10; i++ {
		p.block(256, nil, 0)
	}
	if p.met.count != 1 || p.met.tracks[0].Track != "t1" || p.met.tracks[0].PeakL <= 0 || p.met.output.RMSR <= 0 || p.met.output.PeakR < p.met.output.RMSR {
		t.Fatal("no signal on track or output")
	}
	q := pr.Clone()
	q.Tracks[0].Gain = -6
	s, err := p.s.Next(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	p.next.Store(s)
	p.block(256, nil, 0)
	if p.s != s || p.s.Frame() != 11*256 || p.state.Load() != 1 {
		t.Fatal("playback position lost on edit")
	}
	if n := testing.AllocsPerRun(100, func() { p.block(256, nil, 0) }); n != 0 {
		t.Fatalf("%.2f allocations per block", n)
	}
	p.stop()
	p.block(256, nil, 0)
	if p.state.Load() != 0 {
		t.Fatal("still playing")
	}
}

func TestClickReachesOutput(t *testing.T) {
	p := testPlayer(t, model.New("empty"))
	p.set.MetroPlay = true
	p.play(0)
	for i := 0; i < 10; i++ {
		p.block(256, nil, 0)
	}
	if p.met.output.PeakL < .01 || p.met.output.PeakL != p.met.output.PeakR {
		t.Fatalf("click missing: %+v", p.met.output)
	}
	for i := 0; i < 30; i++ {
		p.block(256, nil, 0)
	}
	if p.met.output.PeakL != 0 {
		t.Fatal("peak did not reset")
	}
}

func TestMonitorInputRouting(t *testing.T) {
	pr := model.New("monitor")
	pr.Tracks = []*model.Track{{ID: "t1", Kind: "audio", Armed: true, Input: "2", Gain: -6, Output: "master"}}
	pr.Normalize()
	p := testPlayer(t, pr)
	p.in.open(2, newInputBuffers(2, 48000))
	p.in.setRoutes(p)
	raw := make([]float32, 512)
	for i := 1; i < len(raw); i += 2 {
		raw[i] = .5
	}
	for i := 0; i < 8; i++ {
		p.block(256, raw, 2)
	}
	if p.outL[255] < .24 || p.outL[255] > .26 || p.outL[255] != p.outR[255] {
		t.Fatalf("right input not monitored through fader: %v", p.outL[255])
	}
	p.play(0)
	for i := 0; i < 8; i++ {
		p.block(256, raw, 2)
	}
	if p.outL[255] != 0 {
		t.Fatal("automatic monitor stayed open during ordinary playback")
	}
}

func TestLauncherBoundaryAndStop(t *testing.T) {
	p := testPlayer(t, testProject())
	l, err := p.s.PrepareLaunch(context.Background(), "t1", "c1", 120)
	if err != nil {
		t.Fatal(err)
	}
	p.play(0)
	p.block(256, nil, 0)
	at := p.gridAfter(1)
	if at != 24000 {
		t.Fatal(at)
	}
	p.queueLaunch(launchReq{track: "t1", at: at, l: l})
	for p.s.Frame()+256 <= at {
		p.block(256, nil, 0)
	}
	if _, _, _, on := p.s.Launched("t1"); on {
		t.Fatal("early launch")
	}
	p.block(256, nil, 0)
	id, pos, _, on := p.s.Launched("t1")
	if !on || id != "c1" || pos != p.s.Frame()-at {
		t.Fatalf("late launch %s %d", id, pos)
	}
	p.stop()
	if _, _, _, on := p.s.Launched("t1"); on {
		t.Fatal("launch survived stop")
	}
}
