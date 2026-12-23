package core

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/store"
)

func init() {
	Register(&Command{Name: "punch.set", Summary: "Record only inside a beat range", Example: "noisemachine punch set --start 4 --end 8", Mutates: true,
		Params: []Param{def(pBool("enabled", "Enable punch recording"), true), pBeats("start", "Punch in"), pBeats("end", "Punch out")},
		Run: func(c *Ctx) (any, error) {
			if !c.Args.Bool("enabled") {
				c.P.Punch = nil
				return map[string]bool{"enabled": false}, nil
			}
			if c.Args.Float("end") <= c.Args.Float("start") {
				return nil, Errf("invalid", "punch out must follow punch in")
			}
			c.P.Punch = &model.Loop{Enabled: true, Start: c.Args.Float("start"), End: c.Args.Float("end")}
			return c.P.Punch, nil
		}})
	Register(&Command{Name: "recording.list", Summary: "Find native recording sessions, including interrupted ones", Example: "noisemachine recording list", Run: func(c *Ctx) (any, error) {
		root, err := c.Store().Path(".nm/recordings/session")
		if err != nil {
			return nil, err
		}
		entries, err := os.ReadDir(filepath.Dir(root))
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		ids := []string{}
		for _, e := range entries {
			if e.IsDir() && strings.HasPrefix(e.Name(), "rec-") {
				ids = append(ids, e.Name())
			}
		}
		return ids, nil
	}})
	Register(&Command{Name: "recording.keep", UI: []string{"mixer:keep"}, Summary: "Add recorded passes to their tracks, leaving originals untouched", Example: "noisemachine recording keep --session rec-1234", Mutates: true,
		Params: []Param{req(pStr("session", "ID returned by transport stop or recording list")), pBool("recover", "Import the raw audio from an interrupted session at its start beat")},
		Run:    keepRecording})
}

// Never trust paths in a recording manifest. Read only the known filenames
// for tracks in the current project, with the same limits as a WAV import.
func recordedFile(c *Ctx, id, file string, limit int64) ([]byte, error) {
	path, err := c.Store().Path(filepath.Join(".nm", "recordings", id, file))
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, Errf("invalid", "invalid or oversized recording file %s", file)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

func keepRecording(c *Ctx) (any, error) {
	id := c.Args.String("session")
	if !strings.HasPrefix(id, "rec-") || safeName.MatchString(id) {
		return nil, Errf("invalid", "invalid session ID")
	}
	data, err := recordedFile(c, id, "session.json", 2<<20)
	if err != nil {
		return nil, err
	}
	var meta struct {
		Rate     int
		Beat     float64
		Finished bool
		Lost     int64
		MIDI     map[string][]struct {
			Pitch, Pass             int
			Start, Length, Velocity float64
		}
		Tracks []struct{ Track string }
		Takes  []struct {
			F0, F1 int
			Off    int64
			Pass   int
		}
	}
	if json.Unmarshal(data, &meta) != nil || meta.Rate < 8000 || meta.Rate > 192000 || len(meta.Tracks)+len(meta.MIDI) == 0 || len(meta.Tracks)+len(meta.MIDI) > model.MaxTracks || len(meta.Takes) > 8192 {
		return nil, Errf("invalid", "invalid session metadata")
	}
	if !meta.Finished && !c.Args.Bool("recover") {
		return nil, Errf("invalid", "session has not finished, stop first or use --recover after a crash")
	}
	if !meta.Finished {
		c.Warn("recovered raw recording, including any count-in; verify placement")
	}
	if meta.Lost > 0 {
		c.Warn("recording lost %d frames", meta.Lost)
	}
	var clips []*model.Clip
	fs := float64(meta.Rate)
	tm := c.P.TempoMap()
	for _, src := range meta.Tracks {
		t := c.P.Track(src.Track)
		if t == nil || t.Kind != "audio" {
			return nil, Errf("invalid", "recorded track %s is missing", src.Track)
		}
		wav, err := recordedFile(c, id, t.ID+".wav", store.MaxImportBytes)
		if err != nil {
			return nil, err
		}
		imp, err := c.Store().ImportWAV(c.P, wav, t.Name, "recorded", "own recording")
		if err != nil {
			return nil, err
		}
		a := imp.Asset
		if a.SampleRate != meta.Rate {
			return nil, Errf("invalid", "recording sample rate mismatch")
		}
		group := c.P.NewID("tk")
		add := func(start, end, offset float64) {
			if end <= start {
				return
			}
			cl := &model.Clip{ID: c.P.NewID("c"), Name: t.Name, Kind: "audio", Asset: a.ID, Start: r6(start), Length: r6(end - start), Offset: r6(offset), TakeGroup: group, Swing: -1}
			for _, old := range t.Clips {
				if old.TakeGroup == group && overlaps(old, cl) {
					old.Muted = true
				}
			}
			t.Clips = append(t.Clips, cl)
			clips = append(clips, cl)
		}
		if !meta.Finished {
			add(meta.Beat, tm.Beat(tm.Seconds(meta.Beat)+a.Duration), 0)
		} else {
			for _, take := range meta.Takes {
				if take.F0 < 0 || take.F1 <= take.F0 || take.Off > int64(a.Frames) || take.Off < -int64(a.Frames) {
					return nil, Errf("invalid", "invalid take boundaries")
				}
				start := float64(take.F0) / fs
				offset := float64(take.Off) / fs
				if offset < 0 {
					start -= offset
					offset = 0
				}
				end := min(float64(take.F1)/fs, start+a.Duration-offset)
				add(tm.Beat(start), tm.Beat(end), offset)
			}
		}
		sortClips(t)
	}
	for id := range meta.MIDI {
		if t := c.P.Track(id); t == nil || t.Kind != "instrument" {
			return nil, Errf("invalid", "recorded instrument %s is missing", id)
		}
	}
	for _, t := range c.P.Tracks {
		notes := meta.MIDI[t.ID]
		if len(notes) == 0 {
			continue
		}
		group := c.P.NewID("tk")
		passes := map[int]*model.Clip{}
		var ordered []*model.Clip
		for _, n := range notes {
			if n.Start < 0 || n.Length <= 0 || n.Pitch < 0 || n.Pitch > 127 || n.Velocity <= 0 || n.Velocity > 1 {
				return nil, Errf("invalid", "invalid recorded note")
			}
			cl := passes[n.Pass]
			if cl == nil {
				cl = &model.Clip{ID: c.P.NewID("c"), Name: t.Name, Kind: "midi", Start: n.Start, Swing: -1, TakeGroup: group}
				passes[n.Pass] = cl
				ordered = append(ordered, cl)
			}
			cl.Start = min(cl.Start, n.Start)
			cl.Length = max(cl.Length, n.Start+n.Length)
			cl.Notes = append(cl.Notes, &model.Note{ID: c.P.NewID("n"), Start: n.Start, Length: n.Length, Velocity: n.Velocity, Pitch: n.Pitch})
		}
		for _, cl := range ordered {
			cl.Length = r6(cl.Length - cl.Start)
			for _, n := range cl.Notes {
				n.Start = r6(n.Start - cl.Start)
			}
			cl.SortNotes()
			for _, old := range t.Clips {
				if old.TakeGroup == group && overlaps(old, cl) {
					old.Muted = true
				}
			}
			t.Clips = append(t.Clips, cl)
			clips = append(clips, cl)
		}
		sortClips(t)
	}
	if len(clips) == 0 {
		return nil, Errf("invalid", "no notes or audio inside the recorded range")
	}
	c.Label("Keep recorded takes")
	return map[string]any{"session": id, "clips": clips}, nil
}
