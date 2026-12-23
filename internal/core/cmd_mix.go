package core

import (
	"strings"

	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/model"
)

func init() {

	fxTypes := []string{}
	for _, k := range catalog.Effects() {
		fxTypes = append(fxTypes, k.Type)
	}
	Register(&Command{Name: "track.add", Summary: "Add a track", Mutates: true, UI: []string{"tracks:add"},
		Params: []Param{def(pEnum("kind", "Track kind", "instrument", "audio", "bus"), "instrument"),
			pEnum("instrument", "Instrument for instrument tracks", instTypes...), pStr("preset", "Preset name (see preset.list)"), pBool("matchLevel", "Use built-in reference loudness trim"),
			pStr("name", "Track name"), pStr("output", "Output bus id or master"), pStr("color", "#rrggbb"),
			pInt("index", "Position in the track list", 0, 127)},
		Returns: "the new track",
		Run: func(c *Ctx) (any, error) {
			a, p := c.Args, c.P
			if len(p.Tracks) >= model.MaxTracks {
				return nil, Errf("invalid", "the project already has %d tracks (limit)", model.MaxTracks)
			}
			t := &model.Track{ID: p.NewID("t"), Kind: a.String("kind"), Output: "master", Inserts: []*model.Effect{}, Sends: []*model.Send{}, Clips: []*model.Clip{}, Automation: []*model.Lane{}, Color: nextColor(p)}
			switch t.Kind {
			case "instrument":
				typ := a.String("instrument")
				if typ == "" {
					typ = "keys"
				}
				params, preset, err := applyPresetParams(typ, a.String("preset"), p.UserPresets)
				if err != nil {
					return nil, err
				}
				t.Instrument = &model.Instrument{Type: typ, Preset: preset, Params: params}
				applyInstrumentData(c.P, t.Instrument)
				if c.Args.Bool("matchLevel") {
					trim, ok := catalog.PresetTrim(preset)
					if !ok {
						return nil, Errf("invalid", "no reference for %s", preset)
					}
					t.Instrument.PresetTrim = trim
				}
				t.Name = strings.Title(typ)
			case "audio":
				t.Name = "Audio"
				if a.Has("instrument") {
					return nil, Errf("invalid", "audio tracks have no instrument").WithParam("instrument")
				}
			case "bus":
				t.Name = "Bus"
			}
			if n := a.String("name"); n != "" {
				t.Name = n
			}
			if o := a.String("output"); o != "" {
				t.Output = o
			}
			if a.Has("color") {
				t.Color = a.String("color")
			}
			idx := len(p.Tracks)
			if a.Has("index") && a.Int("index") < idx {
				idx = a.Int("index")
			}
			p.Tracks = append(p.Tracks, nil)
			copy(p.Tracks[idx+1:], p.Tracks[idx:])
			p.Tracks[idx] = t
			c.Label("Add " + t.Name + " track")
			return t, nil
		}})
	Register(&Command{Name: "track.remove", Summary: "Remove tracks (undoable; assets stay on disk)", Mutates: true, UI: []string{"tracks:remove"},
		Params: []Param{req(pIDs("ids", "Track ids"))},
		Run: func(c *Ctx) (any, error) {
			for _, id := range c.Args.IDs("ids") {
				i := c.P.TrackIndex(id)
				if i < 0 {
					return nil, Errf("not_found", "no track %q", id).WithParam("ids")
				}
				c.P.Tracks = append(c.P.Tracks[:i], c.P.Tracks[i+1:]...)
				for _, t := range c.P.AllTracks() {
					for part, bus := range t.Outputs {
						if bus == id {
							delete(t.Outputs, part)
						}
					}
					if t.Output == id {
						t.Output = "master"
						c.Warn("track %s was routed to removed bus %s; it now goes to master", t.ID, id)
					}
					var keep []*model.Send
					for _, s := range t.Sends {
						if s.Bus != id {
							keep = append(keep, s)
						}
					}
					if keep == nil {
						keep = []*model.Send{}
					}
					t.Sends = keep
				}
			}
			return map[string]any{"removed": c.Args.IDs("ids")}, nil
		}})
	Register(&Command{Name: "track.set", Summary: "Change track mixer settings (gain, pan, mute, solo, arm, output, name)", Mutates: true,
		UI: []string{"mixer:gain", "mixer:pan", "mixer:mute", "mixer:solo", "tracks:arm", "track:monitor", "track:input", "tracks:rename", "mixer:output", "tracks:color", "track:trim", "track:width", "track:polarity"},
		Params: []Param{req(pID("track", "Track id or master")), pNum("trim", "Input trim dB", -40, 40), pNum("width", "Stereo width", 0, 2), pBool("polarity", "Invert polarity"), pStr("name", "Name"), pNum("gain", "Fader in dB", -70, 12), pNum("pan", "Pan -1 (left) to 1 (right)", -1, 1),
			pBool("mute", "Mute"), pBool("solo", "Solo"), pBool("armed", "Arm for recording"), pEnum("input", "Capture channels", "1", "2", "1+2"), pEnum("monitor", "Monitor the audio input", "auto", "on", "off"), pStr("output", "Output bus id or master"), pStr("color", "#rrggbb")},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			a := c.Args
			if a.Has("name") {
				t.Name = strings.TrimSpace(a.String("name"))
			}
			if a.Has("trim") {
				t.Trim = a.Float("trim")
			}
			if a.Has("polarity") {
				t.Polarity = a.Bool("polarity")
			}
			if a.Has("width") {
				w := a.Float("width")
				t.Width = &w
			}
			if a.Has("gain") {
				t.Gain = r6(a.Float("gain"))
			}
			if a.Has("pan") {
				t.Pan = r6(a.Float("pan"))
			}
			if a.Has("mute") {
				t.Mute = a.Bool("mute")
			}
			if a.Has("solo") {
				if t.Kind == "master" {
					return nil, Errf("invalid", "the master track cannot be soloed").WithParam("solo")
				}
				t.Solo = a.Bool("solo")
			}
			if (a.Has("input") || a.Has("monitor")) && t.Kind != "audio" {
				return nil, Errf("invalid", "input and monitoring need an audio track")
			}
			if a.Has("input") {
				t.Input = a.String("input")
			}
			if a.Has("monitor") {
				t.Monitor = a.String("monitor")
				if t.Monitor == "auto" {
					t.Monitor = ""
				}
			}
			if a.Has("armed") {
				t.Armed = a.Bool("armed")
			}
			if a.Has("output") {
				if t.Kind == "master" {
					return nil, Errf("invalid", "the master has no output to route").WithParam("output")
				}
				t.Output = a.String("output")
			}
			if a.Has("color") {
				t.Color = a.String("color")
			}
			return t, nil
		}})
	Register(&Command{Name: "track.move", Summary: "Reorder a track", Mutates: true, UI: []string{"tracks:drag-reorder"},
		Params: []Param{req(pID("track", "Track id")), req(pInt("index", "New position", 0, 127))},
		Run: func(c *Ctx) (any, error) {
			i := c.P.TrackIndex(c.Args.String("track"))
			if i < 0 {
				return nil, Errf("not_found", "no track %q", c.Args.String("track")).WithParam("track")
			}
			t := c.P.Tracks[i]
			c.P.Tracks = append(c.P.Tracks[:i], c.P.Tracks[i+1:]...)
			j := c.Args.Int("index")
			if j > len(c.P.Tracks) {
				j = len(c.P.Tracks)
			}
			c.P.Tracks = append(c.P.Tracks, nil)
			copy(c.P.Tracks[j+1:], c.P.Tracks[j:])
			c.P.Tracks[j] = t
			return map[string]any{"track": t.ID, "index": j}, nil
		}})
	Register(&Command{Name: "track.duplicate", Summary: "Duplicate a track with its clips, effects and automation", Mutates: true, UI: []string{"tracks:duplicate"},
		Params: []Param{req(pID("track", "Track id"))},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			if t.Kind == "master" {
				return nil, Errf("invalid", "the master cannot be duplicated")
			}
			nt := cloneTrack(c.P, t)
			nt.Name = t.Name + " copy"
			i := c.P.TrackIndex(t.ID)
			c.P.Tracks = append(c.P.Tracks, nil)
			copy(c.P.Tracks[i+2:], c.P.Tracks[i+1:])
			c.P.Tracks[i+1] = nt
			return nt, nil
		}})

	Register(&Command{Name: "instrument.set", Summary: "Swap a track's instrument or load a preset", Mutates: true, UI: []string{"instrument:type", "instrument:preset"},
		Params: []Param{req(pID("track", "Instrument track id")), pEnum("type", "Instrument type", instTypes...), pStr("preset", "Preset name"), pBool("matchLevel", "Use built-in reference loudness trim")},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			if t.Instrument == nil {
				return nil, Errf("invalid", "track %s is a %s track and has no instrument", t.ID, t.Kind).WithParam("track")
			}
			typ := t.Instrument.Type
			if c.Args.Has("type") {
				typ = c.Args.String("type")
			}
			params, preset, err := applyPresetParams(typ, c.Args.String("preset"), c.P.UserPresets)
			if err != nil {
				return nil, err
			}
			if typ != t.Instrument.Type {
				t.Outputs = nil
			}
			zones := t.Instrument.Zones
			if typ != "sampler" {
				zones = nil
			}
			t.Instrument = &model.Instrument{Type: typ, Preset: preset, Params: params, Zones: zones}
			applyInstrumentData(c.P, t.Instrument)
			if c.Args.Bool("matchLevel") {
				trim, ok := catalog.PresetTrim(preset)
				if !ok {
					return nil, Errf("invalid", "no reference for %s", preset)
				}
				t.Instrument.PresetTrim = trim
			}
			// drop automation for params the new instrument lacks
			var keep []*model.Lane
			for _, l := range t.Automation {
				if strings.HasPrefix(l.Param, "inst/") {
					k, _ := catalog.Instrument(typ)
					if _, ok := k.Param(l.Param[5:]); !ok {
						c.Warn("removed automation of %s (not on %s)", l.Param, typ)
						continue
					}
				}
				keep = append(keep, l)
			}
			if keep == nil {
				keep = []*model.Lane{}
			}
			t.Automation = keep
			if strings.EqualFold(t.Name, "keys") || strings.EqualFold(t.Name, "bass") || strings.EqualFold(t.Name, "lead") || strings.EqualFold(t.Name, "pad") || strings.EqualFold(t.Name, "drums") || strings.EqualFold(t.Name, "sampler") {
				t.Name = strings.Title(typ)
			}
			c.Label("Set instrument to " + preset)
			return t.Instrument, nil
		}})
	Register(&Command{Name: "instrument.param", Summary: "Set instrument parameters", Mutates: true, UI: []string{"instrument:knob"},
		Params: []Param{req(pID("track", "Instrument track id")), pStr("param", "Parameter name (see catalog.list)"), pNum("value", "Value", -1e9, 1e9), pJSON("params", `Several at once: {"filter.cutoff":800,"amp.release":1.2}`)},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			if t.Instrument == nil {
				return nil, Errf("invalid", "track %s has no instrument", t.ID).WithParam("track")
			}
			k, _ := catalog.Instrument(t.Instrument.Type)
			set, err := paramSet(c)
			if err != nil {
				return nil, err
			}
			for name, v := range set {
				if err := checkParam(k, name, v); err != nil {
					return nil, err
				}
				t.Instrument.Params[name] = v
			}
			return t.Instrument.Params, nil
		}})
	Register(&Command{Name: "zone.add", Summary: "Add a sample zone to a sampler", Mutates: true, UI: []string{"sampler:add-zone", "sampler:drop-wav"},
		Params: []Param{req(pID("track", "Sampler track id")), req(pID("asset", "Asset id")), def(pPitch("root", "Root note"), 60.0),
			def(pPitch("low", "Lowest note"), 0.0), def(pPitch("high", "Highest note"), 127.0), pNum("start", "Start (s)", 0, 36000), pNum("end", "End (s, 0 = file end)", 0, 36000),
			pNum("loopStart", "Loop start (s)", 0, 36000), pNum("loopEnd", "Loop end (s, 0 = no loop)", 0, 36000), pNum("gain", "Gain dB", -48, 24)},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			if t.Instrument == nil || t.Instrument.Type != "sampler" {
				return nil, Errf("invalid", "track %s is not a sampler", t.ID).WithParam("track")
			}
			if c.P.Asset(c.Args.String("asset")) == nil {
				return nil, Errf("not_found", "no asset %q", c.Args.String("asset")).WithParam("asset")
			}
			z := &model.Zone{ID: c.P.NewID("z"), Asset: c.Args.String("asset"), Root: c.Args.Int("root"), Low: c.Args.Int("low"), High: c.Args.Int("high"),
				Start: c.Args.Float("start"), End: c.Args.Float("end"), LoopStart: c.Args.Float("loopStart"), LoopEnd: c.Args.Float("loopEnd"), Gain: c.Args.Float("gain")}
			t.Instrument.Zones = append(t.Instrument.Zones, z)
			return z, nil
		}})
	Register(&Command{Name: "zone.set", Summary: "Edit a sample zone (non-destructive trim, loop, key range)", Mutates: true, UI: []string{"sampler:zone-edit"},
		Params: []Param{req(pID("track", "Sampler track id")), req(pID("zone", "Zone id")), pPitch("root", "Root note"), pPitch("low", "Lowest note"), pPitch("high", "Highest note"),
			pNum("start", "Start (s)", 0, 36000), pNum("end", "End (s)", 0, 36000), pNum("loopStart", "Loop start (s)", 0, 36000), pNum("loopEnd", "Loop end (s)", 0, 36000), pNum("gain", "Gain dB", -48, 24),
			pNum("velLow", "velocity min", 0, 1),
			pNum("velHigh", "velocity max (0 = full)", 0, 1),
			pNum("randLow", "random min", 0, 1),
			pNum("randHigh", "random max (0 = full)", 0, 1),
			pInt("seqLen", "cycle length", 0, 128),
			pInt("seq", "cycle position", 0, 128),
			pInt("choke", "choke group", 0, 128),
			pNum("tune", "tune cents", -9600, 9600),
			pNum("keyTrack", "cents per key", -1200, 1200),
			pNum("pan", "pan", -1, 1),
			pNum("crossfade", "loop fade s", 0, 30),
			pNum("attack", "attack s", 0, 30),
			pNum("decay", "decay s", 0, 30),
			pNum("sustain", "sustain", 0, 1),
			pNum("release", "release s", 0, 30), pBool("oneShot", "Ignore note-off"), pEnum("trigger", "Trigger event", "attack", "release"), pBool("resetEnv", "Use instrument envelope")},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			if t.Instrument == nil {
				return nil, Errf("invalid", "track %s has no instrument", t.ID)
			}
			for _, z := range t.Instrument.Zones {
				if z.ID == c.Args.String("zone") {
					a := c.Args
					if a.Has("root") {
						z.Root = a.Int("root")
					}
					if a.Has("low") {
						z.Low = a.Int("low")
					}
					if a.Has("high") {
						z.High = a.Int("high")
					}
					if a.Has("start") {
						z.Start = a.Float("start")
					}
					if a.Has("end") {
						z.End = a.Float("end")
					}
					if a.Has("loopStart") {
						z.LoopStart = a.Float("loopStart")
					}
					if a.Has("loopEnd") {
						z.LoopEnd = a.Float("loopEnd")
					}
					if a.Has("gain") {
						z.Gain = a.Float("gain")
					}
					if a.Bool("resetEnv") {
						z.Env = nil
					}
					if a.Has("oneShot") {
						z.OneShot = a.Bool("oneShot")
					}
					if a.Has("trigger") {
						z.Trigger = a.String("trigger")
					}
					if a.Has("velLow") {
						z.VelLow = a.Float("velLow")
					}
					if a.Has("velHigh") {
						z.VelHigh = a.Float("velHigh")
					}
					if a.Has("randLow") {
						z.RandLow = a.Float("randLow")
					}
					if a.Has("randHigh") {
						z.RandHigh = a.Float("randHigh")
					}
					if a.Has("seqLen") {
						z.SeqLen = a.Int("seqLen")
					}
					if a.Has("seq") {
						z.Seq = a.Int("seq")
					}
					if a.Has("choke") {
						z.Choke = a.Int("choke")
					}
					if a.Has("tune") {
						z.Tune = a.Float("tune")
					}
					if a.Has("keyTrack") {
						v := a.Float("keyTrack")
						z.KeyTrack = &v
					}
					if a.Has("pan") {
						z.Pan = a.Float("pan")
					}
					if a.Has("crossfade") {
						z.Crossfade = a.Float("crossfade")
					}
					if a.Has("attack") {
						if z.Env == nil {
							z.Env = map[string]float64{}
						}
						z.Env["attack"] = a.Float("attack")
					}
					if a.Has("decay") {
						if z.Env == nil {
							z.Env = map[string]float64{}
						}
						z.Env["decay"] = a.Float("decay")
					}
					if a.Has("sustain") {
						if z.Env == nil {
							z.Env = map[string]float64{}
						}
						z.Env["sustain"] = a.Float("sustain")
					}
					if a.Has("release") {
						if z.Env == nil {
							z.Env = map[string]float64{}
						}
						z.Env["release"] = a.Float("release")
					}
					return z, nil
				}
			}
			return nil, Errf("not_found", "no zone %q on %s", c.Args.String("zone"), t.ID).WithParam("zone")
		}})
	Register(&Command{Name: "zone.remove", Summary: "Remove a sample zone", Mutates: true, UI: []string{"sampler:zone-remove"},
		Params: []Param{req(pID("track", "Sampler track id")), req(pID("zone", "Zone id"))},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			if t.Instrument != nil {
				for i, z := range t.Instrument.Zones {
					if z.ID == c.Args.String("zone") {
						t.Instrument.Zones = append(t.Instrument.Zones[:i], t.Instrument.Zones[i+1:]...)
						return map[string]any{"removed": z.ID}, nil
					}
				}
			}
			return nil, Errf("not_found", "no zone %q", c.Args.String("zone")).WithParam("zone")
		}})

	Register(&Command{Name: "preset.list", Summary: "List presets for an instrument or effect type", UI: []string{"instrument:preset", "fx:preset"},
		Params: []Param{pStr("kind", "Instrument or effect type (empty = all)"), pStr("search", "Filter by name, label or tag")},
		Run: func(c *Ctx) (any, error) {
			kinds := []string{c.Args.String("kind")}
			if kinds[0] == "" {
				kinds = nil
				for _, k := range catalog.Instruments() {
					kinds = append(kinds, k.Type)
				}
				for _, k := range catalog.Effects() {
					kinds = append(kinds, k.Type)
				}
			}
			out := []map[string]any{}
			term := strings.ToLower(strings.TrimSpace(c.Args.String("search")))
			for _, k := range kinds {
				for _, pr := range catalog.Presets(k) {
					if !strings.Contains(strings.ToLower(pr.Name+" "+pr.Label+" "+strings.Join(pr.Tags, " ")), term) {
						continue
					}
					out = append(out, map[string]any{"name": pr.Name, "label": pr.Label, "kind": pr.Kind, "desc": pr.Desc, "tags": pr.Tags, "source": "builtin"})
				}
				for _, up := range c.P.UserPresets {
					if up.Kind == k && strings.Contains(strings.ToLower(up.Name), term) {
						out = append(out, map[string]any{"name": up.Name, "kind": up.Kind, "source": "project"})
					}
				}
			}
			return out, nil
		}})
	Register(&Command{Name: "preset.save", Summary: "Save a track's instrument or an effect's settings as a project preset", Mutates: true, UI: []string{"instrument:save-preset", "fx:save-preset"},
		Params: []Param{pID("track", "Instrument track id"), pID("effect", "Effect id"), req(pStr("name", "Preset name (letters, digits, -)"))},
		Run: func(c *Ctx) (any, error) {
			name := c.Args.String("name")
			for _, r := range name {
				if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
					return nil, Errf("invalid", "use lowercase letters, digits and -").WithParam("name")
				}
			}
			var kind string
			var params map[string]float64
			switch {
			case c.Args.Has("track"):
				t, err := track(c, "track")
				if err != nil {
					return nil, err
				}
				if t.Instrument == nil {
					return nil, Errf("invalid", "track %s has no instrument", t.ID)
				}
				kind, params = t.Instrument.Type, t.Instrument.Params
			case c.Args.Has("effect"):
				e, _, _, err := effectArg(c, "effect")
				if err != nil {
					return nil, err
				}
				kind, params = e.Type, e.Params
			default:
				return nil, Errf("invalid", "give --track or --effect")
			}
			full := "user/" + kind + "/" + name
			cp := map[string]float64{}
			for k, v := range params {
				cp[k] = v
			}
			for _, up := range c.P.UserPresets {
				if up.Name == full {
					up.Params = cp
					return up, nil
				}
			}
			up := &model.UserPreset{Name: full, Kind: kind, Params: cp}
			c.P.UserPresets = append(c.P.UserPresets, up)
			return up, nil
		}})
	Register(&Command{Name: "preset.delete", Summary: "Delete a project preset", Mutates: true, UI: []string{"instrument:delete-preset"},
		Params: []Param{req(pStr("name", "Preset name (user/...)"))},
		Run: func(c *Ctx) (any, error) {
			for i, up := range c.P.UserPresets {
				if up.Name == c.Args.String("name") {
					c.P.UserPresets = append(c.P.UserPresets[:i], c.P.UserPresets[i+1:]...)
					return map[string]any{"removed": up.Name}, nil
				}
			}
			return nil, Errf("not_found", "no project preset %q (built-in presets cannot be deleted)", c.Args.String("name")).WithParam("name")
		}})

	Register(&Command{Name: "fx.add", Summary: "Insert an effect on a track or the master", Mutates: true, UI: []string{"fx:add"},
		Params: []Param{req(pID("track", "Track id or master")), req(pEnum("type", "Effect type", fxTypes...)), pStr("preset", "Preset"), pInt("index", "Position in the chain", 0, 15), def(pNum("mix", "Dry/wet", 0, 1), 1.0)},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			if len(t.Inserts) >= model.MaxInserts {
				return nil, Errf("invalid", "track %s already has %d inserts (limit)", t.ID, model.MaxInserts)
			}
			typ := c.Args.String("type")
			params, preset, err := applyPresetParams(typ, c.Args.String("preset"), c.P.UserPresets)
			if err != nil {
				return nil, err
			}
			mix := c.Args.Float("mix")
			if k, _ := catalog.Effect(typ); k.DefaultMix > 0 && !c.Args.Has("mix") {
				mix = k.DefaultMix // wet-only effects add on top of the dry signal
			}
			e := &model.Effect{ID: c.P.NewID("fx"), Type: typ, Mix: mix, Params: params}
			idx := len(t.Inserts)
			if c.Args.Has("index") && c.Args.Int("index") < idx {
				idx = c.Args.Int("index")
			}
			t.Inserts = append(t.Inserts, nil)
			copy(t.Inserts[idx+1:], t.Inserts[idx:])
			t.Inserts[idx] = e
			_ = preset
			c.Label("Add " + typ)
			return e, nil
		}})
	Register(&Command{Name: "fx.remove", Summary: "Remove an effect", Mutates: true, UI: []string{"fx:remove"},
		Params: []Param{req(pID("effect", "Effect id"))},
		Run: func(c *Ctx) (any, error) {
			e, t, i, err := effectArg(c, "effect")
			if err != nil {
				return nil, err
			}
			t.Inserts = append(t.Inserts[:i], t.Inserts[i+1:]...)
			var keep []*model.Lane
			for _, l := range t.Automation {
				if !strings.HasPrefix(l.Param, "fx/"+e.ID+"/") {
					keep = append(keep, l)
				}
			}
			if keep == nil {
				keep = []*model.Lane{}
			}
			t.Automation = keep
			return map[string]any{"removed": e.ID}, nil
		}})
	Register(&Command{Name: "fx.set", Summary: "Bypass an effect or set its dry/wet mix", Mutates: true, UI: []string{"fx:bypass", "fx:mix"},
		Params: []Param{req(pID("effect", "Effect id")), pBool("bypass", "Bypass"), pNum("mix", "Dry/wet 0..1", 0, 1)},
		Run: func(c *Ctx) (any, error) {
			e, _, _, err := effectArg(c, "effect")
			if err != nil {
				return nil, err
			}
			if c.Args.Has("bypass") {
				e.Bypass = c.Args.Bool("bypass")
			}
			if c.Args.Has("mix") {
				e.Mix = r6(c.Args.Float("mix"))
			}
			return e, nil
		}})
	Register(&Command{Name: "fx.param", Summary: "Set effect parameters", Mutates: true, UI: []string{"fx:knob", "fx:preset"},
		Params: []Param{req(pID("effect", "Effect id")), pStr("param", "Parameter"), pNum("value", "Value", -1e9, 1e9), pJSON("params", "Several at once"), pStr("preset", "Load a preset instead")},
		Run: func(c *Ctx) (any, error) {
			e, _, _, err := effectArg(c, "effect")
			if err != nil {
				return nil, err
			}
			k, _ := catalog.Effect(e.Type)
			if c.Args.Has("preset") {
				params, _, err := applyPresetParams(e.Type, c.Args.String("preset"), c.P.UserPresets)
				if err != nil {
					return nil, err
				}
				e.Params = params
				return e, nil
			}
			set, err := paramSet(c)
			if err != nil {
				return nil, err
			}
			for name, v := range set {
				if err := checkParam(k, name, v); err != nil {
					return nil, err
				}
				e.Params[name] = v
			}
			return e, nil
		}})
	Register(&Command{Name: "fx.move", Summary: "Reorder an effect in its chain", Mutates: true, UI: []string{"fx:drag-reorder"},
		Params: []Param{req(pID("effect", "Effect id")), req(pInt("index", "New position", 0, 15))},
		Run: func(c *Ctx) (any, error) {
			e, t, i, err := effectArg(c, "effect")
			if err != nil {
				return nil, err
			}
			t.Inserts = append(t.Inserts[:i], t.Inserts[i+1:]...)
			j := c.Args.Int("index")
			if j > len(t.Inserts) {
				j = len(t.Inserts)
			}
			t.Inserts = append(t.Inserts, nil)
			copy(t.Inserts[j+1:], t.Inserts[j:])
			t.Inserts[j] = e
			order := []string{}
			for _, x := range t.Inserts {
				order = append(order, x.ID)
			}
			return map[string]any{"track": t.ID, "order": order}, nil
		}})

	Register(&Command{Name: "send.add", Summary: "Send a track to a bus", Mutates: true, UI: []string{"mixer:add-send"},
		Params: []Param{req(pID("track", "Source track")), req(pID("bus", "Bus track id")), def(pNum("level", "Send level dB", -70, 6), -12.0), pBool("pre", "Pre-fader")},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			b := c.P.Track(c.Args.String("bus"))
			if b == nil || b.Kind != "bus" {
				return nil, Errf("invalid", "%q is not a bus track", c.Args.String("bus")).WithParam("bus").WithHint("create one with track.add --kind bus")
			}
			for _, s := range t.Sends {
				if s.Bus == b.ID {
					return nil, Errf("invalid", "track %s already sends to %s (send %s)", t.ID, b.ID, s.ID).WithParam("bus")
				}
			}
			s := &model.Send{ID: c.P.NewID("s"), Bus: b.ID, Level: c.Args.Float("level"), Pre: c.Args.Bool("pre")}
			t.Sends = append(t.Sends, s)
			return s, nil
		}})
	Register(&Command{Name: "send.set", Summary: "Change a send", Mutates: true, UI: []string{"mixer:send-level"},
		Params: []Param{req(pID("send", "Send id")), pNum("level", "Level dB", -70, 6), pBool("pre", "Pre-fader")},
		Run: func(c *Ctx) (any, error) {
			for _, t := range c.P.AllTracks() {
				for _, s := range t.Sends {
					if s.ID == c.Args.String("send") {
						if c.Args.Has("level") {
							s.Level = r6(c.Args.Float("level"))
						}
						if c.Args.Has("pre") {
							s.Pre = c.Args.Bool("pre")
						}
						return s, nil
					}
				}
			}
			return nil, Errf("not_found", "no send %q", c.Args.String("send")).WithParam("send")
		}})
	Register(&Command{Name: "send.remove", Summary: "Remove a send", Mutates: true, UI: []string{"mixer:remove-send"},
		Params: []Param{req(pID("send", "Send id"))},
		Run: func(c *Ctx) (any, error) {
			for _, t := range c.P.AllTracks() {
				for i, s := range t.Sends {
					if s.ID == c.Args.String("send") {
						t.Sends = append(t.Sends[:i], t.Sends[i+1:]...)
						var keep []*model.Lane
						for _, l := range t.Automation {
							if l.Param != "send/"+s.ID+"/level" {
								keep = append(keep, l)
							}
						}
						if keep == nil {
							keep = []*model.Lane{}
						}
						t.Automation = keep
						return map[string]any{"removed": s.ID}, nil
					}
				}
			}
			return nil, Errf("not_found", "no send %q", c.Args.String("send")).WithParam("send")
		}})

	Register(&Command{Name: "automation.set", Summary: "Replace an automation lane's points", Mutates: true, UI: []string{"automation:draw"},
		Params: []Param{req(pID("track", "Track id or master")), req(pStr("param", "gain, pan, inst/<param>, fx/<id>/<param>, fx/<id>/mix or send/<id>/level")),
			req(pJSON("points", `[{"beat":0,"value":0},{"beat":8,"value":-12,"curve":"linear"}]`))},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			param := c.Args.String("param")
			if _, err := c.P.AutomationParam(t, param); err != nil {
				return nil, Errf("invalid", "%v", err).WithParam("param")
			}
			var pts []model.AutoPoint
			if err := c.Args.Decode("points", &pts); err != nil {
				return nil, err
			}
			if len(pts) == 0 {
				return removeLane(t, param), nil
			}
			l := ensureLane(t, c.P, param)
			l.Points = pts
			for i := range l.Points {
				l.Points[i].Beat = r6(l.Points[i].Beat)
			}
			sortPoints(l)
			return l, nil
		}})
	Register(&Command{Name: "automation.add-point", Summary: "Add or move one automation point", Mutates: true, UI: []string{"automation:click-point", "automation:point-form"},
		Params: []Param{req(pID("track", "Track id")), req(pStr("param", "Automated parameter")), req(pBeats("beat", "Beat")), req(pNum("value", "Value", -1e9, 1e9)), pEnum("curve", "Curve to the next point", "linear", "step", "smooth", "exp", "log")},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			param := c.Args.String("param")
			cp, err := c.P.AutomationParam(t, param)
			if err != nil {
				return nil, Errf("invalid", "%v", err).WithParam("param")
			}
			v := c.Args.Float("value")
			if err := cp.Check(v); err != nil {
				return nil, Errf("invalid", "%v", err).WithParam("value")
			}
			l := ensureLane(t, c.P, param)
			b := r6(c.Args.Float("beat"))
			for i := range l.Points {
				if l.Points[i].Beat == b {
					l.Points[i].Value = v
					l.Points[i].Curve = c.Args.String("curve")
					return l, nil
				}
			}
			l.Points = append(l.Points, model.AutoPoint{Beat: b, Value: v, Curve: c.Args.String("curve")})
			sortPoints(l)
			return l, nil
		}})
	Register(&Command{Name: "automation.remove-point", Summary: "Remove the automation point at a beat", Mutates: true, UI: []string{"automation:delete-point"},
		Params: []Param{req(pID("track", "Track id")), req(pStr("param", "Automated parameter")), req(pBeats("beat", "Beat"))},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			for _, l := range t.Automation {
				if l.Param != c.Args.String("param") {
					continue
				}
				b := r6(c.Args.Float("beat"))
				for i, p := range l.Points {
					if p.Beat == b {
						l.Points = append(l.Points[:i], l.Points[i+1:]...)
						if len(l.Points) == 0 {
							removeLane(t, l.Param)
						}
						return l, nil
					}
				}
			}
			return nil, Errf("not_found", "no %s point at beat %g", c.Args.String("param"), c.Args.Float("beat"))
		}})
	Register(&Command{Name: "automation.clear", Summary: "Remove an automation lane", Mutates: true, UI: []string{"automation:clear"},
		Params: []Param{req(pID("track", "Track id")), req(pStr("param", "Automated parameter"))},
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			return removeLane(t, c.Args.String("param")), nil
		}})
}

func removeLane(t *model.Track, param string) map[string]any {
	for i, l := range t.Automation {
		if l.Param == param {
			t.Automation = append(t.Automation[:i], t.Automation[i+1:]...)
			return map[string]any{"removed": l.ID}
		}
	}
	return map[string]any{"removed": nil}
}

func paramSet(c *Ctx) (map[string]float64, error) {
	set := map[string]float64{}
	if c.Args.Has("params") {
		if err := c.Args.Decode("params", &set); err != nil {
			return nil, err
		}
	}
	if c.Args.Has("param") {
		if !c.Args.Has("value") {
			return nil, Errf("invalid", "give --value with --param").WithParam("value")
		}
		set[c.Args.String("param")] = c.Args.Float("value")
	}
	if len(set) == 0 {
		return nil, Errf("invalid", "nothing to set: give --param and --value, or --params")
	}
	return set, nil
}

func cloneTrack(p *model.Project, t *model.Track) *model.Track {
	tmp := &model.Project{Tracks: []*model.Track{t}, Master: &model.Track{}}
	cp := tmp.Clone().Tracks[0]
	cp.ID = p.NewID("t")
	fxMap := map[string]string{}
	for _, e := range cp.Inserts {
		old := e.ID
		e.ID = p.NewID("fx")
		fxMap[old] = e.ID
	}
	sMap := map[string]string{}
	for _, s := range cp.Sends {
		old := s.ID
		s.ID = p.NewID("s")
		sMap[old] = s.ID
	}
	for _, c := range cp.Clips {
		c.ID = p.NewID("c")
		for _, n := range c.Notes {
			n.ID = p.NewID("n")
		}
	}
	for _, l := range cp.Automation {
		l.ID = p.NewID("l")
		for old, nw := range fxMap {
			l.Param = strings.Replace(l.Param, "fx/"+old+"/", "fx/"+nw+"/", 1)
		}
		for old, nw := range sMap {
			l.Param = strings.Replace(l.Param, "send/"+old+"/", "send/"+nw+"/", 1)
		}
	}
	if cp.Instrument != nil {
		for _, z := range cp.Instrument.Zones {
			z.ID = p.NewID("z")
		}
	}
	cp.Solo = false
	return cp
}

func applyInstrumentData(p *model.Project, in *model.Instrument) {
	if in.Type == "sampler" {
		in.ReverseFromEnd = true
	}
	preset, ok := catalog.GetPreset(in.Preset)
	if !ok || preset.Kind != in.Type {
		return
	}
	in.Data = model.DeepCopy(preset.Data)
	for _, m := range preset.Mods {
		in.Mods = append(in.Mods, &model.Mod{ID: p.NewID("m"), Source: m.Source, Target: m.Target, Amount: m.Amount, Via: m.Via})
	}
}
