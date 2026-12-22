package live

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/apv022/noisemachine/internal/core"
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
