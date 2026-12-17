package core

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/render"
	"github.com/apv022/noisemachine/internal/store"
)

func newEngine(t *testing.T) *Engine {
	t.Helper()
	s, p, err := store.Create(filepath.Join(t.TempDir(), "song"), "song")
	if err != nil {
		t.Fatal(err)
	}
	return New(s, p)
}

func ex(t *testing.T, e *Engine, cmd string, args map[string]any) *Response {
	t.Helper()
	r := e.Exec(context.Background(), Request{Command: cmd, Args: args, Client: "test"})
	if !r.OK {
		t.Fatalf("%s %v: %+v", cmd, args, r.Error)
	}
	return r
}

func idOfResult(t *testing.T, r *Response) string {
	t.Helper()
	b, _ := json.Marshal(r.Result)
	var m struct {
		ID    string
		Asset struct{ ID string }
	}
	json.Unmarshal(b, &m)
	if m.ID == "" {
		m.ID = m.Asset.ID
	}
	if m.ID == "" {
		t.Fatalf("no id in %s", b)
	}
	return m.ID
}

func rev(v int64) *int64 { return &v }

func TestStaleRevisionIsRefused(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "project.set", map[string]any{"tempo": 100.0})
	r := e.Exec(context.Background(), Request{Command: "project.set", Args: map[string]any{"tempo": 90.0}, ExpectRevision: rev(0)})
	if r.OK || r.Error.Code != "conflict" {
		t.Fatalf("want conflict, got %+v", r)
	}
	if e.Project().Tempo != 100 {
		t.Fatalf("tempo changed to %v", e.Project().Tempo)
	}
	r = e.Exec(context.Background(), Request{Command: "undo", ExpectRevision: rev(0)})
	if r.OK || r.Error.Code != "conflict" {
		t.Fatalf("undo with a stale revision: %+v", r)
	}
}

func TestDryRunShowsDiffAndChangesNothing(t *testing.T) {
	e := newEngine(t)
	before, _ := os.ReadFile(filepath.Join(e.Store.Dir, store.ProjectFile))
	r := e.Exec(context.Background(), Request{Command: "track.add", Args: map[string]any{"instrument": "bass"}, DryRun: true})
	if !r.OK || !r.DryRun || len(r.Diff) == 0 {
		t.Fatalf("dry run: %+v", r)
	}
	if r.Revision != 0 || e.Revision() != 0 || len(e.Project().Tracks) != 0 {
		t.Fatalf("dry run changed the project")
	}
	after, _ := os.ReadFile(filepath.Join(e.Store.Dir, store.ProjectFile))
	if string(before) != string(after) {
		t.Fatal("dry run rewrote project.json")
	}
}

func TestBatchIsAtomicAndResolvesRefs(t *testing.T) {
	e := newEngine(t)
	ops := []any{
		map[string]any{"command": "track.add", "args": map[string]any{"instrument": "lead"}},
		map[string]any{"command": "clip.add", "args": map[string]any{"track": "$0.id", "start": 0.0, "length": 4.0}},
		map[string]any{"command": "note.add", "args": map[string]any{"clip": "$1.id", "pitch": "C4", "start": 0.0, "length": 1.0}},
	}
	r := ex(t, e, "batch", map[string]any{"ops": ops, "label": "seed a lead"})
	if r.Revision != 1 {
		t.Fatalf("batch should be one revision, got %d", r.Revision)
	}
	p := e.Project()
	if len(p.Tracks) != 1 || len(p.Tracks[0].Clips) != 1 || len(p.Tracks[0].Clips[0].Notes) != 1 {
		t.Fatalf("batch result wrong: %+v", p.Tracks)
	}
	// a failing op rolls back the whole batch
	bad := []any{
		map[string]any{"command": "track.add", "args": map[string]any{"instrument": "pad"}},
		map[string]any{"command": "clip.add", "args": map[string]any{"track": "t999", "start": 0.0}},
	}
	r = e.Exec(context.Background(), Request{Command: "batch", Args: map[string]any{"ops": bad}})
	if r.OK {
		t.Fatal("batch with a bad op succeeded")
	}
	if !strings.Contains(r.Error.Message, "t999") && r.Error.Param == "" {
		t.Logf("error: %+v", r.Error)
	}
	if len(e.Project().Tracks) != 1 || e.Revision() != 1 {
		t.Fatalf("failed batch left changes: %d tracks, rev %d", len(e.Project().Tracks), e.Revision())
	}
	h := e.HistoryList()["undo"].([]string)
	if len(h) != 1 || h[0] != "seed a lead" {
		t.Fatalf("history %v", h)
	}
}

func TestUndoRedoRoundTrip(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"instrument": "keys"})
	ex(t, e, "track.set", map[string]any{"track": "t1", "gain": -6.0})
	ex(t, e, "undo", nil)
	if g := e.Project().Tracks[0].Gain; g != 0 {
		t.Fatalf("undo: gain %v", g)
	}
	ex(t, e, "redo", nil)
	if g := e.Project().Tracks[0].Gain; g != -6 {
		t.Fatalf("redo: gain %v", g)
	}
	// history survives reopening the folder
	s2, p2, err := store.Open(e.Store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	e2 := New(s2, p2)
	ex(t, e2, "undo", nil)
	if g := e2.Project().Tracks[0].Gain; g != 0 {
		t.Fatalf("undo after reopen: gain %v", g)
	}
	r := e2.Exec(context.Background(), Request{Command: "undo"})
	r = e2.Exec(context.Background(), Request{Command: "undo"})
	if r.OK || r.Error.Code != "nothing_to_undo" {
		t.Fatalf("expected nothing_to_undo, got %+v", r)
	}
}

func TestTwoClientsRacingOnOneRevision(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"instrument": "keys"})
	at := e.Revision()
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, conflict := 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := e.Exec(context.Background(), Request{Command: "track.set", Args: map[string]any{"track": "t1", "gain": float64(-i - 1)}, ExpectRevision: rev(at), Client: "c"})
			mu.Lock()
			defer mu.Unlock()
			if r.OK {
				ok++
			} else if r.Error.Code == "conflict" {
				conflict++
			}
		}(i)
	}
	wg.Wait()
	if ok != 1 || conflict != 7 {
		t.Fatalf("want exactly one winner, got ok=%d conflict=%d", ok, conflict)
	}
	if e.Revision() != at+1 {
		t.Fatalf("revision %d", e.Revision())
	}
}

func TestMalformedInputIsActionable(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"instrument": "keys"})
	cases := []struct {
		cmd  string
		args map[string]any
		code string
	}{
		{"no.such", nil, "unknown_command"},
		{"project.set", map[string]any{"tempo": "fast"}, "invalid"},
		{"project.set", map[string]any{"tempo": 5000.0}, "invalid"},
		{"project.set", map[string]any{"bogus": 1.0}, "invalid"},
		{"track.set", map[string]any{"gain": 1.0}, "invalid"},
		{"track.set", map[string]any{"track": "t77", "gain": 1.0}, "not_found"},
		{"note.add", map[string]any{"clip": "c1", "pitch": "H9", "start": 0.0}, ""},
		{"asset.import", map[string]any{"path": "../../etc/passwd"}, ""},
	}
	for _, c := range cases {
		r := e.Exec(context.Background(), Request{Command: c.cmd, Args: c.args})
		if r.OK {
			t.Errorf("%s %v: accepted", c.cmd, c.args)
			continue
		}
		if c.code != "" && r.Error.Code != c.code {
			t.Errorf("%s %v: code %q, want %q (%s)", c.cmd, c.args, r.Error.Code, c.code, r.Error.Message)
		}
		if r.Error.Message == "" {
			t.Errorf("%s: empty message", c.cmd)
		}
	}
	if e.Revision() != 1 {
		t.Fatalf("bad input changed the project: rev %d", e.Revision())
	}
}

func TestMalformedProjectFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := store.Create(dir, "x"); err != nil {
		t.Fatal(err)
	}
	pf := filepath.Join(dir, store.ProjectFile)
	good, _ := os.ReadFile(pf)
	mut := func(f func(m map[string]any)) string {
		var m map[string]any
		json.Unmarshal(good, &m)
		f(m)
		b, _ := json.Marshal(m)
		return string(b)
	}
	asset := func(file string) func(m map[string]any) {
		return func(m map[string]any) {
			m["assets"] = []any{map[string]any{"id": "a1", "name": "x", "file": file, "sha256": "00", "sampleRate": 48000, "channels": 1, "frames": 10, "origin": "imported"}}
		}
	}
	cases := map[string]string{
		"truncated":      string(good[:len(good)/2]),
		"wrong format":   mut(func(m map[string]any) { m["format"] = "something-else" }),
		"future version": mut(func(m map[string]any) { m["version"] = 999 }),
		"escaping asset": mut(asset("../../secret.wav")),
		"absolute asset": mut(asset("/etc/passwd")),
		"absurd tempo":   mut(func(m map[string]any) { m["tempo"] = -4 }),
		"absurd rate":    mut(func(m map[string]any) { m["sampleRate"] = 7 }),
		"dangling clip": mut(func(m map[string]any) {
			m["tracks"] = []any{map[string]any{"id": "t1", "name": "A", "kind": "audio", "clips": []any{map[string]any{"id": "c1", "kind": "audio", "asset": "a404", "start": 0, "length": 4}}}}
		}),
	}
	for name, body := range cases {
		os.WriteFile(pf, []byte(body), 0o644)
		if _, _, err := store.Open(dir); err == nil {
			t.Errorf("%s: opened without error", name)
		}
	}
	os.WriteFile(pf, good, 0o644)
	if _, _, err := store.Open(dir); err != nil {
		t.Fatalf("restored good project fails: %v", err)
	}
}

func TestInterruptedSaveLeavesLastGoodProject(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "project.set", map[string]any{"tempo": 97.0})
	dir := e.Store.Dir
	// a crash mid-save leaves a temp file next to the intact project.json
	tmp := filepath.Join(dir, ".project.json.123.tmp")
	os.WriteFile(tmp, []byte(`{"format":"noisemachine.proj`), 0o644)
	_, p, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Tempo != 97 {
		t.Fatalf("tempo %v", p.Tempo)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatal("temp file from the interrupted save was not cleaned up")
	}
}

func TestFailedSaveChangesNothing(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "project.set", map[string]any{"tempo": 97.0})
	pf := filepath.Join(e.Store.Dir, store.ProjectFile)
	// make the final rename impossible: project.json becomes a non-empty directory
	os.Remove(pf)
	os.MkdirAll(filepath.Join(pf, "x"), 0o755)
	r := e.Exec(context.Background(), Request{Command: "project.set", Args: map[string]any{"tempo": 80.0}})
	if r.OK || r.Error.Code != "io" {
		t.Fatalf("want io error, got %+v", r)
	}
	if e.Project().Tempo != 97 || e.Revision() != 1 {
		t.Fatalf("in-memory project changed after a failed save")
	}
	if len(e.HistoryList()["undo"].([]string)) != 1 {
		t.Fatal("failed save left an undo entry")
	}
}

func writeTone(t *testing.T, path string, sec float64) {
	t.Helper()
	sr := 48000
	b := audio.NewBuffer(sr, 1, int(sec*float64(sr)))
	for i := range b.Channels[0] {
		b.Channels[0][i] = float32(0.3 * math.Sin(2*math.Pi*220*float64(i)/float64(sr)))
	}
	w, err := render.CreateWAV(path, sr, 16, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.WriteFrames(b.Channels[0], b.Channels[0]); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMissingAssetIsReportedNotFaked(t *testing.T) {
	e := newEngine(t)
	src := filepath.Join(t.TempDir(), "tone.wav")
	writeTone(t, src, 1)
	r := ex(t, e, "asset.import", map[string]any{"path": src})
	aid := idOfResult(t, r)
	ex(t, e, "track.add", map[string]any{"kind": "audio"})
	ex(t, e, "clip.add", map[string]any{"track": "t1", "asset": aid, "start": 0.0})
	asset := e.Project().Assets[0]
	os.Remove(filepath.Join(e.Store.Dir, asset.File))
	e.Store = mustReopenStore(t, e.Store.Dir)
	r = e.Exec(context.Background(), Request{Command: "asset.list"})
	if !r.OK || !strings.Contains(mustJSON(r.Result), "missing") {
		t.Fatalf("asset.list does not flag the missing file: %s", mustJSON(r.Result))
	}
	r = e.Exec(context.Background(), Request{Command: "render.export", Args: map[string]any{"name": "x"}})
	if r.OK && len(r.Warnings) == 0 {
		t.Fatalf("export with a missing asset succeeded silently")
	}
}

func mustReopenStore(t *testing.T, dir string) *store.Store {
	s, _, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestRawAudioIsNeverOverwritten(t *testing.T) {
	e := newEngine(t)
	src := filepath.Join(t.TempDir(), "tone.wav")
	writeTone(t, src, 0.5)
	orig, _ := os.ReadFile(src)
	r := ex(t, e, "asset.import", map[string]any{"path": src})
	aid := idOfResult(t, r)
	ex(t, e, "track.add", map[string]any{"kind": "audio"})
	cid := idOfResult(t, ex(t, e, "clip.add", map[string]any{"track": "t1", "asset": aid, "start": 0.0}))
	ap := filepath.Join(e.Store.Dir, e.Project().Assets[0].File)
	stored, _ := os.ReadFile(ap)
	ex(t, e, "clip.set", map[string]any{"clip": cid, "reverse": true, "gain": -6.0, "fadeIn": 0.1})
	ex(t, e, "clip.split", map[string]any{"ids": []any{cid}, "at": 0.25})
	ex(t, e, "render.export", map[string]any{"name": "a"})
	after, _ := os.ReadFile(ap)
	src2, _ := os.ReadFile(src)
	if string(stored) != string(after) || string(orig) != string(src2) {
		t.Fatal("an edit or render changed source audio")
	}
	// exporting again under the same name without overwrite is refused
	r = e.Exec(context.Background(), Request{Command: "render.export", Args: map[string]any{"name": "a"}})
	if r.OK {
		t.Fatal("export silently overwrote renders/a")
	}
	for _, bad := range []string{"../escape", "a/b", ".."} {
		r = e.Exec(context.Background(), Request{Command: "render.export", Args: map[string]any{"name": bad}})
		if r.OK {
			t.Errorf("render name %q accepted", bad)
		}
	}
}

func TestLongJobCancelLeavesNoPartialFiles(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"instrument": "pad"})
	cid := idOfResult(t, ex(t, e, "clip.add", map[string]any{"track": "t1", "start": 0.0, "length": 4.0}))
	ex(t, e, "note.add", map[string]any{"clip": cid, "pitch": "C3", "start": 0.0, "length": 4.0})
	ex(t, e, "clip.set", map[string]any{"clip": cid, "loopLength": 4.0, "length": 800.0})
	ex(t, e, "fx.add", map[string]any{"track": "t1", "type": "reverb"})
	r := e.Exec(context.Background(), Request{Command: "render.export", Args: map[string]any{"name": "long", "stems": "both"}, Async: true})
	if !r.OK || r.Job == nil {
		t.Fatalf("async export: %+v", r)
	}
	time.Sleep(50 * time.Millisecond)
	ex(t, e, "job.cancel", map[string]any{"id": r.Job.ID})
	j, _ := e.Jobs().Get(r.Job.ID)
	done := make(chan struct{})
	go func() { j.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not stop the job")
	}
	info := j.Info()
	if info.Status != "cancelled" {
		t.Fatalf("job status %q", info.Status)
	}
	if ents, _ := os.ReadDir(filepath.Join(e.Store.Dir, "renders", "long")); len(ents) > 0 {
		names := []string{}
		for _, en := range ents {
			names = append(names, en.Name())
		}
		t.Fatalf("cancelled export left files: %v", names)
	}
}

func TestDiffNamesTheEditedField(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "track.add", map[string]any{"instrument": "keys"})
	ex(t, e, "clip.add", map[string]any{"track": "t1", "length": 4.0, "notes": `[{"pitch":60,"start":0,"length":1,"velocity":0.8},{"pitch":64,"start":1,"length":1,"velocity":0.8}]`})
	nid := e.Project().Tracks[0].Clips[0].Notes[1].ID
	r := ex(t, e, "note.set", map[string]any{"clip": "c1", "notes": nid, "pitch": 67.0})
	want := "/tracks/t1/clips/c1/notes/" + nid + "/pitch"
	if len(r.Diff) != 1 || r.Diff[0].Path != want || r.Diff[0].Op != "change" || r.Diff[0].From != 64.0 || r.Diff[0].To != 67.0 {
		t.Fatalf("diff = %+v, want one change at %s 64→67", r.Diff, want)
	}
	ex(t, e, "track.add", map[string]any{"instrument": "bass"})
	ex(t, e, "track.move", map[string]any{"track": "t2", "index": 0.0})
	last := e.Exec(context.Background(), Request{Command: "undo"})
	found := false
	for _, c := range last.Diff {
		found = found || (c.Path == "/tracks" && c.Op == "reorder")
	}
	if !found {
		t.Fatalf("undoing a move should report a reorder: %+v", last.Diff)
	}
}

func TestAlignStartMovesNotesAndTakeTogether(t *testing.T) {
	e := newEngine(t)
	src, _ := filepath.Abs("../../testdata/hum-hook.wav")
	a := idOfResult(t, ex(t, e, "asset.import", map[string]any{"path": src}))
	ex(t, e, "record.add-take", map[string]any{"asset": a})
	plain := ex(t, e, "transcribe.run", map[string]any{"asset": a}).Result.(map[string]any)
	firstPlain := plain["notes"].([]map[string]any)[0]["start"].(float64)
	r := ex(t, e, "transcribe.run", map[string]any{"asset": a, "alignStart": true, "alignClip": "c1"}).Result.(map[string]any)
	shift := r["alignedSec"].(float64)
	first := r["notes"].([]map[string]any)[0]["start"].(float64)
	take, _ := e.Project().FindClip("c1")
	if first != 0 || shift < 0.1 || math.Abs(take.Offset-shift) > 1e-6 {
		t.Fatalf("aligned first note at %v (plain %v), shift %v s, take offset %v", first, firstPlain, shift, take.Offset)
	}
	if want := e.Project().Beat(shift); math.Abs(firstPlain-want) > 0.01 {
		t.Fatalf("shift %v s is %v beats but the plain first note was at %v", shift, want, firstPlain)
	}
	// transcribing again from where the take now starts shifts nothing more
	r2 := ex(t, e, "transcribe.run", map[string]any{"asset": a, "offsetSec": take.Offset, "alignStart": true, "alignClip": "c1"}).Result.(map[string]any)
	take2, _ := e.Project().FindClip("c1")
	if r2["alignedSec"].(float64) > 0.02 || math.Abs(take2.Offset-shift) > 0.02 {
		t.Fatalf("second alignment shifted again: %v, take offset %v", r2["alignedSec"], take2.Offset)
	}
	if _, err := json.Marshal(r2); err != nil {
		t.Fatal(err)
	}
	bad := e.Exec(context.Background(), Request{Command: "transcribe.run", Args: map[string]any{"asset": a, "alignStart": true, "alignClip": "c2"}})
	if bad.OK || bad.Error.Param != "alignClip" {
		t.Fatalf("aligning a MIDI clip should be refused: %+v", bad.Error)
	}
}
