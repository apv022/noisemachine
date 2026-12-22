package core

import (
	"sort"
	"strings"

	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	Register(&Command{Name: "state.get", Summary: "Return the whole project state", Returns: "project JSON",
		UI:  []string{"app:load"},
		Run: func(c *Ctx) (any, error) { return c.P, nil }})
	Register(&Command{Name: "project.info", Summary: "Summarise the project (tracks, clips, length, assets)",
		Run: func(c *Ctx) (any, error) {
			p := c.P
			tr := []map[string]any{}
			for _, t := range p.Tracks {
				m := map[string]any{"id": t.ID, "name": t.Name, "kind": t.Kind, "clips": len(t.Clips), "gain": t.Gain, "pan": t.Pan, "mute": t.Mute, "solo": t.Solo, "output": t.Output}
				if t.Instrument != nil {
					m["instrument"] = t.Instrument.Type
					m["preset"] = t.Instrument.Preset
				}
				tr = append(tr, m)
			}
			end := p.SongEnd()
			return map[string]any{"name": p.Name, "revision": p.Revision, "tempo": p.Tempo, "timeSig": []int{p.TimeSigNum, p.TimeSigDen},
				"lengthBeats": end, "lengthSeconds": r6(p.Seconds(end)), "tracks": tr, "assets": len(p.Assets),
				"sections": p.Sections, "markers": p.Markers, "dir": c.E.Store.Dir, "missingAssets": c.E.Store.MissingAssets(p)}, nil
		}})
	Register(&Command{Name: "project.set", Summary: "Set song-wide settings", Mutates: true,
		UI: []string{"transport:tempo", "transport:timesig", "transport:swing", "transport:key", "transport:scale", "project:name", "settings:latency", "guide:lyrics"},
		Params: []Param{pStr("name", "Project name"), pStr("lyrics", "Song lyrics (up to 4096 UTF-8 bytes)"), pNum("tempo", "Tempo in BPM", 20, 400), pInt("timeSigNum", "Beats per bar", 1, 16),
			pEnum("timeSigDen", "Beat unit", "2", "4", "8", "16"), pNum("swing", "Swing amount for off-beat 16ths", 0, 0.75),
			pEnum("key", "Key root", model.NoteNames...), pEnum("scale", "Scale for snapping and generators", scaleNames()...),
			pInt("sampleRate", "Project sample rate", 8000, 192000), pInt("seed", "Random seed for reproducible variations and textures", 0, 1e9),
			pNum("recordOffsetMs", "Measured round-trip recording latency to compensate", -500, 500)},
		Run: func(c *Ctx) (any, error) {
			a, p := c.Args, c.P
			if a.Has("name") {
				p.Name = strings.TrimSpace(a.String("name"))
			}
			if a.Has("lyrics") {
				p.Lyrics = a.String("lyrics")
			}
			if a.Has("tempo") {
				p.Tempo = a.Float("tempo")
			}
			if a.Has("timeSigNum") {
				p.TimeSigNum = a.Int("timeSigNum")
			}
			if a.Has("timeSigDen") {
				switch a.String("timeSigDen") {
				case "2":
					p.TimeSigDen = 2
				case "8":
					p.TimeSigDen = 8
				case "16":
					p.TimeSigDen = 16
				default:
					p.TimeSigDen = 4
				}
			}
			if a.Has("swing") {
				p.Swing = a.Float("swing")
			}
			if a.Has("key") {
				for i, n := range model.NoteNames {
					if n == a.String("key") {
						p.KeyRoot = i
					}
				}
			}
			if a.Has("scale") {
				p.Scale = a.String("scale")
			}
			if a.Has("sampleRate") {
				p.SampleRate = a.Int("sampleRate")
			}
			if a.Has("seed") {
				p.Seed = int64(a.Int("seed"))
			}
			if a.Has("recordOffsetMs") {
				p.RecordOffsetMs = a.Float("recordOffsetMs")
			}
			return map[string]any{"tempo": p.Tempo, "timeSig": []int{p.TimeSigNum, p.TimeSigDen}, "swing": p.Swing, "key": model.NoteNames[p.KeyRoot], "scale": p.Scale}, nil
		}})
	Register(&Command{Name: "tempo.set-point", Summary: "Add or move a tempo change", Mutates: true, UI: []string{"timeline:tempo-point"},
		Params: []Param{req(pBeats("beat", "Beat where the new tempo starts (> 0)")), req(pNum("bpm", "Tempo from that beat", 20, 400))},
		Run: func(c *Ctx) (any, error) {
			b := r6(c.Args.Float("beat"))
			if b <= 0 {
				return nil, Errf("invalid", "use project.set --tempo for the starting tempo").WithParam("beat")
			}
			for i := range c.P.TempoPoints {
				if c.P.TempoPoints[i].Beat == b {
					c.P.TempoPoints[i].BPM = c.Args.Float("bpm")
					return c.P.TempoPoints[i], nil
				}
			}
			tp := model.TempoPoint{ID: c.P.NewID("tp"), Beat: b, BPM: c.Args.Float("bpm")}
			c.P.TempoPoints = append(c.P.TempoPoints, tp)
			sort.Slice(c.P.TempoPoints, func(i, j int) bool { return c.P.TempoPoints[i].Beat < c.P.TempoPoints[j].Beat })
			return tp, nil
		}})
	Register(&Command{Name: "tempo.remove-point", Summary: "Remove a tempo change", Mutates: true, UI: []string{"timeline:tempo-point-remove"},
		Params: []Param{req(pID("id", "Tempo point id"))},
		Run: func(c *Ctx) (any, error) {
			for i, tp := range c.P.TempoPoints {
				if tp.ID == c.Args.String("id") {
					c.P.TempoPoints = append(c.P.TempoPoints[:i], c.P.TempoPoints[i+1:]...)
					return map[string]any{"removed": tp.ID}, nil
				}
			}
			return nil, Errf("not_found", "no tempo point %q", c.Args.String("id")).WithParam("id")
		}})
	Register(&Command{Name: "loop.set", Summary: "Set the loop region", Mutates: true, UI: []string{"transport:loop", "timeline:loop-region"},
		Params: []Param{pBool("enabled", "Loop playback"), pBeats("start", "Loop start"), pBeats("end", "Loop end")},
		Run: func(c *Ctx) (any, error) {
			l := &c.P.Loop
			if c.Args.Has("enabled") {
				l.Enabled = c.Args.Bool("enabled")
			}
			if c.Args.Has("start") {
				l.Start = r6(c.Args.Float("start"))
			}
			if c.Args.Has("end") {
				l.End = r6(c.Args.Float("end"))
			}
			if l.End <= l.Start {
				return nil, Errf("invalid", "loop end %g must be after start %g", l.End, l.Start).WithParam("end")
			}
			return l, nil
		}})
	Register(&Command{Name: "metronome.set", Summary: "Metronome and count-in settings", Mutates: true, UI: []string{"transport:metronome", "capture:count-in"},
		Params: []Param{pBool("enabled", "Click during playback and recording"), pNum("level", "Click level", 0, 1), pInt("countInBars", "Bars of count-in before recording", 0, 4)},
		Run: func(c *Ctx) (any, error) {
			m := &c.P.Metronome
			if c.Args.Has("enabled") {
				m.Enabled = c.Args.Bool("enabled")
			}
			if c.Args.Has("level") {
				m.Level = c.Args.Float("level")
			}
			if c.Args.Has("countInBars") {
				m.CountInBars = c.Args.Int("countInBars")
			}
			return m, nil
		}})
	Register(&Command{Name: "undo", Summary: "Undo the last change", Mutates: true, NoUndo: true, UI: []string{"edit:undo", "key:ctrl+z"}})
	Register(&Command{Name: "redo", Summary: "Redo the last undone change", Mutates: true, NoUndo: true, UI: []string{"edit:redo", "key:ctrl+shift+z"}})
	Register(&Command{Name: "history.list", Summary: "List undo and redo steps", UI: []string{"edit:history"},
		Run: func(c *Ctx) (any, error) { return c.E.HistoryList(), nil }})
	Register(&Command{Name: "batch", UI: []string{"guide:beat"}, Summary: "Apply several changes atomically as one undo step", Mutates: true,
		Params:  []Param{req(pJSON("ops", `List of {"command":..., "args":{...}}. Later steps can use "$N.field" to refer to step N's result.`)), pStr("label", "Undo label")},
		Example: `noisemachine batch --ops '[{"command":"track.add","args":{"kind":"instrument","instrument":"bass"}},{"command":"clip.add","args":{"track":"$0.id","start":0,"length":4}}]'`,
		Run:     runBatch})
	Register(&Command{Name: "job.list", Summary: "List long-running jobs", UI: nil,
		Run: func(c *Ctx) (any, error) { return c.E.jobs.List(), nil }})
	Register(&Command{Name: "job.status", Summary: "Show a job's progress and result", Params: []Param{req(pID("id", "Job id"))},
		Run: func(c *Ctx) (any, error) {
			j, ok := c.E.jobs.Get(c.Args.String("id"))
			if !ok {
				return nil, Errf("not_found", "no job %q", c.Args.String("id"))
			}
			return j.Info(), nil
		}})
	Register(&Command{Name: "job.cancel", Summary: "Cancel a running job", Params: []Param{req(pID("id", "Job id"))}, UI: []string{"status:cancel-job"},
		Run: func(c *Ctx) (any, error) {
			if !c.E.jobs.Cancel(c.Args.String("id")) {
				return nil, Errf("not_found", "no job %q", c.Args.String("id"))
			}
			return map[string]any{"cancelled": c.Args.String("id")}, nil
		}})
	Register(&Command{Name: "catalog.list", Summary: "List instruments, effects and their parameters", UI: []string{"app:catalog"},
		Params: []Param{pEnum("kind", "Filter", "instruments", "effects", "noteEffects")},
		Run: func(c *Ctx) (any, error) {
			out := map[string]any{}
			want := func(k string) bool { return !c.Args.Has("kind") || c.Args.String("kind") == k }
			if want("instruments") {
				out["instruments"] = catalog.Instruments()
				out["modSources"] = catalog.ModSources
			}
			if want("effects") {
				out["effects"] = catalog.Effects()
				out["effectGroups"] = catalog.EffectGroups
			}
			if want("noteEffects") {
				out["noteEffects"] = catalog.NoteEffects()
			}
			return out, nil
		}})
}

func scaleNames() []string {
	var out []string
	for k := range model.Scales {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
