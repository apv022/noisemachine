package live

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/apv022/noisemachine/internal/core"
	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/store"
)

func liveProject(t *testing.T, n int) *core.Engine {
	t.Helper()
	s, _, err := store.Create(filepath.Join(t.TempDir(), "song"), "test")
	if err != nil {
		t.Fatal(err)
	}
	pr := testProject()
	pr.NextIDs["t"], pr.NextIDs["c"], pr.NextIDs["n"] = 1, 1, 1
	for i := 1; i < n; i++ {
		tr := testProject().Tracks[0]
		tr.ID, tr.Clips[0].ID, tr.Clips[0].Notes[0].ID = pr.NewID("t"), pr.NewID("c"), pr.NewID("n")
		tr.Gain = -32
		pr.Tracks = append(pr.Tracks, tr)
	}
	pr.Loop.Enabled = true
	pr.Loop.End = 4
	if err := s.Save(pr); err != nil {
		t.Fatal(err)
	}
	e := core.New(s, pr)
	h := New(e)
	e.Live = h
	t.Cleanup(h.Close)
	return e
}

func execLive(t *testing.T, e *core.Engine, cmd string, args map[string]any) any {
	t.Helper()
	r := e.Exec(context.Background(), core.Request{Command: cmd, Args: args})
	if !r.OK {
		t.Fatalf("%s: %+v", cmd, r.Error)
	}
	return r.Result
}

func TestSession(t *testing.T) {
	e := liveProject(t, 1)
	execLive(t, e, "audio.set", map[string]any{"backend": "null", "period": 256})
	execLive(t, e, "transport.play", nil)
	execLive(t, e, "live.control", map[string]any{"track": "t1", "target": "gain", "value": -6})
	execLive(t, e, "live.control", map[string]any{"track": "t1", "target": "gain", "release": true})
	execLive(t, e, "live.control", map[string]any{"track": "t1", "target": "inst/filter.cutoff", "value": 8000})
	execLive(t, e, "live.control", map[string]any{"track": "t1", "target": "inst/filter.cutoff", "release": true})
	for _, target := range []string{"pan", "inst/filter.cutoff", "fx/bad/filter", "send/s1/level"} {
		if e.Exec(context.Background(), core.Request{Command: "live.control", Args: map[string]any{"track": "t1", "target": target, "value": -2}}).OK {
			t.Fatal(target)
		}
	}
	execLive(t, e, "track.set", map[string]any{"track": "t1", "gain": -3})
	until := time.Now().Add(2 * time.Second)
	for {
		st := execLive(t, e, "audio.status", nil).(Status)
		if st.Playing && st.Beat > 0 && st.Revision == e.Revision() && st.Output.PeakL > 0 {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("no playback after edit: %+v", st)
		}
		time.Sleep(10 * time.Millisecond)
	}
	execLive(t, e, "transport.seek", map[string]any{"beat": 2})
	if st := execLive(t, e, "transport.stop", nil).(Status); st.Playing || math.Abs(st.Beat-2) > .25 {
		t.Fatalf("bad stop: %+v", st)
	}
	if execLive(t, e, "audio.close", nil).(Status).Open {
		t.Fatal("still open")
	}
}

func TestPulseEdits(t *testing.T) {
	id := os.Getenv("NM_TEST_SINK")
	if id == "" {
		t.Skip("set NM_TEST_SINK to a dedicated PulseAudio null sink")
	}
	e := liveProject(t, 20)
	execLive(t, e, "audio.set", map[string]any{"backend": "pulse", "output": "pulse:" + id, "period": 256})
	execLive(t, e, "transport.play", nil)
	time.Sleep(3 * time.Second)
	status := func() Status { return execLive(t, e, "audio.status", nil).(Status) }
	start := status()
	var peak float32
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for i := 0; i < 300; i++ {
		<-tick.C
		peak = max(peak, status().Output.PeakL)
		execLive(t, e, "track.set", map[string]any{"track": "t1", "gain": -1 - i%9})
	}
	time.Sleep(100 * time.Millisecond)
	end := status()
	t.Logf("start %+v end %+v", start.Stats, end.Stats)
	if end.Revision != e.Revision() || !end.Playing || end.Stats.Played-start.Stats.Played < 59*48000 || end.Stats.Underruns != start.Stats.Underruns || peak == 0 {
		t.Fatalf("playback failed: %+v", end)
	}
}

func TestPulseClick(t *testing.T) {
	id := os.Getenv("NM_TEST_SINK")
	if id == "" {
		t.Skip("set NM_TEST_SINK to a dedicated PulseAudio null sink")
	}
	e := liveProject(t, 1)
	st := execLive(t, e, "audio.set", map[string]any{"backend": "pulse", "output": "pulse:" + id, "input": "pulse:" + id + ".monitor", "period": 256}).(Status)
	if st.Device.OutPeriod != 256 {
		t.Fatalf("negotiated period: %d", st.Device.OutPeriod)
	}
	for i := 0; i < 5; i++ {
		r := execLive(t, e, "audio.test", nil).(map[string]any)
		t.Logf("click %d: %v", i, r)
		if math.Abs(r["offsetMs"].(float64)) > 1 {
			t.Errorf("click %d landed outside 1 ms", i)
		}
	}
}

func TestRecordingLoopPunchAndUndo(t *testing.T) {
	e := liveProject(t, 1)
	for _, input := range []string{"1", "1+2"} {
		tr := execLive(t, e, "track.add", map[string]any{"kind": "audio"})
		id := tr.(*model.Track).ID
		execLive(t, e, "track.set", map[string]any{"track": id, "armed": true, "monitor": "off", "input": input})
	}
	execLive(t, e, "loop.set", map[string]any{"enabled": true, "start": 0, "end": .5})
	execLive(t, e, "punch.set", map[string]any{"start": .05, "end": .2})
	execLive(t, e, "audio.set", map[string]any{"backend": "null", "input": "null:default"})
	st := execLive(t, e, "transport.record", map[string]any{"beat": 0}).(Status)
	if !st.Recording || st.Session == "" {
		t.Fatalf("record not started: %+v", st)
	}
	time.Sleep(720 * time.Millisecond)
	end := execLive(t, e, "transport.stop", nil).(Status)
	if end.Session != st.Session || end.Recording {
		t.Fatalf("bad stop: %+v", end)
	}
	execLive(t, e, "recording.keep", map[string]any{"session": st.Session})
	pr := e.Project()
	for i, tr := range pr.Tracks[1:] {
		if len(tr.Clips) < 2 {
			t.Fatalf("too few passes: %d", len(tr.Clips))
		}
		for j, cl := range tr.Clips {
			if cl.Start != .05 || cl.Length != .15 || cl.Muted != (j < len(tr.Clips)-1) || cl.TakeGroup == "" {
				t.Fatalf("bad take: %+v", cl)
			}
			if pr.Asset(cl.Asset).Channels != i+1 {
				t.Fatal("wrong channel count")
			}
		}
	}
	execLive(t, e, "undo", nil)
	if len(e.Project().Assets) != 0 || len(e.Project().Tracks[1].Clips) != 0 {
		t.Fatal("recording keep was not atomic")
	}
	execLive(t, e, "redo", nil)
	_, reopened, err := store.Open(e.Store.Dir)
	if err != nil || len(reopened.Tracks[1].Clips) < 2 {
		t.Fatal("lost recorded takes on reopen", err)
	}
}

func TestRecordInstrumentWithoutCapture(t *testing.T) {
	e := liveProject(t, 1)
	execLive(t, e, "track.set", map[string]any{"track": "t1", "armed": true})
	execLive(t, e, "audio.set", map[string]any{"backend": "null"})
	execLive(t, e, "transport.record", map[string]any{"beat": 0})
	time.Sleep(200 * time.Millisecond)
	for _, v := range []float64{.7, 0} {
		execLive(t, e, "live.note", map[string]any{"track": "t1", "pitch": 67, "velocity": v})
		time.Sleep(140 * time.Millisecond)
	}
	st := execLive(t, e, "transport.stop", nil).(Status)
	execLive(t, e, "recording.keep", map[string]any{"session": st.Session})
	clips := e.Project().Tracks[0].Clips
	if len(clips) != 2 || len(clips[1].Notes) != 1 {
		t.Fatal(clips)
	}
	n := clips[1].Notes[0]
	if n.Pitch != 67 || n.Velocity != .7 || n.Start != 0 || n.Length <= 0 {
		t.Fatal(n)
	}
}

func TestClockFilterIndependentUpdates(t *testing.T) {
	var f clockFilter
	for i := uint32(1); i <= 5; i++ {
		f.update(.05, i, i)
	}
	// One lagging output observation must not dominate the clock estimate.
	for i := uint32(6); i <= 12; i++ {
		if v := f.update(.065, i, 6); v != .05 {
			t.Fatal("reused output", v)
		}
	}
	if f.count != 6 {
		t.Fatal(f.count)
	}
	for i := uint32(7); i <= 14; i++ {
		if v := f.update(.05, 13, i); v != .05 {
			t.Fatal("reused input", v)
		}
	}
	if f.count != 7 {
		t.Fatal(f.count)
	}
	for i := uint32(15); i <= 19; i++ {
		f.update(.051, i, i)
	}
	if f.value != .051 {
		t.Fatal("did not follow drift", f.value)
	}
	if a := testing.AllocsPerRun(32, func() { f.update(.051, f.inputSeq+1, f.outputSeq+1) }); a != 0 {
		t.Fatal("clock allocations", a)
	}
}
