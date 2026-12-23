package core

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/store"
)

// blobExts are the non-audio files a project can hold.
var blobExts = []string{".nam", ".json", ".syx", ".scl", ".kbm", ".jpg", ".jpeg", ".png", ".wt", ".bin"}

func hasString(xs []string, x string) bool {
	for _, s := range xs {
		if s == x {
			return true
		}
	}
	return false
}

// setSlot assigns or clears a file slot on an effect or instrument.
func setSlot(c *Ctx, k *catalog.Kind, refs *map[string]string) error {
	slot, id := c.Args.String("slot"), c.Args.String("asset")
	if !hasString(k.Assets, slot) {
		return Errf("invalid", "%s has no file slot %q", k.Type, slot).WithParam("slot").WithHint("slots: " + strings.Join(k.Assets, ", "))
	}
	if id == "" {
		delete(*refs, slot)
		return nil
	}
	if c.P.Asset(id) == nil {
		return Errf("not_found", "no asset %q", id).WithParam("asset")
	}
	if k.Type == "nam" {
		data, err := c.Store().LoadBlob(c.P, id)
		if err != nil {
			return Errf("invalid", "%v", err)
		}
		if err := dsp.ValidateAmp(data, float64(c.P.SampleRate)); err != nil {
			return Errf("invalid", "%v", err)
		}
	}
	if *refs == nil {
		*refs = map[string]string{}
	}
	(*refs)[slot] = id
	return nil
}

func setData(c *Ctx, k *catalog.Kind, data *map[string][]float64) error {
	name := c.Args.String("name")
	if !hasString(k.Data, name) {
		return Errf("invalid", "%s has no curve %q", k.Type, name).WithParam("name").WithHint("curves: " + strings.Join(k.Data, ", "))
	}
	var xs []float64
	if c.Args.Has("values") {
		if err := c.Args.Decode("values", &xs); err != nil {
			return Errf("invalid", "values must be a list of numbers").WithParam("values")
		}
	}
	if len(xs) == 0 {
		delete(*data, name)
		return nil
	}
	if *data == nil {
		*data = map[string][]float64{}
	}
	(*data)[name] = xs
	return nil
}

func instrumentArg(c *Ctx) (*model.Instrument, *catalog.Kind, error) {
	t, err := track(c, "track")
	if err != nil {
		return nil, nil, err
	}
	if t.Instrument == nil {
		return nil, nil, Errf("invalid", "track %s has no instrument", t.ID).WithParam("track")
	}
	k, _ := catalog.Instrument(t.Instrument.Type)
	return t.Instrument, k, nil
}

func init() {
	Register(&Command{Name: "file.import", UI: []string{"library:nam"}, Group: "asset", Summary: "Import a non-audio file: amp model, tuning, patch bank, wavetable or picture", Mutates: true,
		Params: []Param{req(pPath("path", "File to import: "+strings.Join(blobExts, " "))), pStr("name", "Name"), pStr("license", "License of the file")},
		Run: func(c *Ctx) (any, error) {
			full, err := resolveInput(c, c.Args.String("path"), store.MaxBlobBytes, blobExts...)
			if err != nil {
				return nil, err
			}
			data, err := os.ReadFile(full)
			if err != nil {
				return nil, Errf("io", "%v", err)
			}
			name := c.Args.String("name")
			if name == "" {
				name = filepath.Base(full)
			}
			res, err := c.Store().ImportBlob(c.P, data, name, c.Args.String("license"))
			if err != nil {
				return nil, Errf("invalid", "%v", err).WithParam("path")
			}
			c.Label("Import " + name)
			return map[string]any{"asset": res.Asset, "existed": res.Existed}, nil
		}})
	Register(&Command{Name: "fx.asset", UI: []string{"fx:slot"}, Summary: "Load a file into an effect (impulse response, amp model); no asset clears the slot", Mutates: true,
		Params: []Param{req(pID("effect", "Effect id")), req(pStr("slot", "Slot name")), pID("asset", "Asset id")},
		Run: func(c *Ctx) (any, error) {
			e, _, _, err := effectArg(c, "effect")
			if err != nil {
				return nil, err
			}
			k, _ := catalog.Effect(e.Type)
			return e, setSlot(c, k, &e.Assets)
		}})
	Register(&Command{Name: "fx.data", Summary: "Set a drawn curve or stored profile on an effect; no values clears it", Mutates: true,
		Params: []Param{req(pID("effect", "Effect id")), req(pStr("name", "Curve name")), pJSON("values", "List of numbers")},
		Run: func(c *Ctx) (any, error) {
			e, _, _, err := effectArg(c, "effect")
			if err != nil {
				return nil, err
			}
			k, _ := catalog.Effect(e.Type)
			return e, setData(c, k, &e.Data)
		}})
	Register(&Command{Name: "fx.sidechain", UI: []string{"fx:key-input"}, Summary: "Key an effect from another track (ducking, vocoder carrier); no source clears it", Mutates: true,
		Params: []Param{req(pID("effect", "Effect id")), pID("source", "Track that drives the effect")},
		Run: func(c *Ctx) (any, error) {
			e, _, _, err := effectArg(c, "effect")
			if err != nil {
				return nil, err
			}
			k, _ := catalog.Effect(e.Type)
			if !k.Sidechain && c.Args.String("source") != "" {
				return nil, Errf("invalid", "%s has no sidechain input", e.Type).WithParam("effect")
			}
			e.Sidechain = c.Args.String("source")
			return e, nil
		}})
	Register(&Command{Name: "instrument.asset", Summary: "Load a file into an instrument (patch bank, wavetable); no asset clears the slot", Mutates: true,
		Params: []Param{req(pID("track", "Track id")), req(pStr("slot", "Slot name")), pID("asset", "Asset id")},
		Run: func(c *Ctx) (any, error) {
			in, k, err := instrumentArg(c)
			if err != nil {
				return nil, err
			}
			return in, setSlot(c, k, &in.Assets)
		}})
	Register(&Command{Name: "instrument.data", Summary: "Set a drawn envelope, step pattern or wave on an instrument; no values clears it", Mutates: true,
		Params: []Param{req(pID("track", "Track id")), req(pStr("name", "Curve name")), pJSON("values", "List of numbers")},
		Run: func(c *Ctx) (any, error) {
			in, k, err := instrumentArg(c)
			if err != nil {
				return nil, err
			}
			return in, setData(c, k, &in.Data)
		}})
	Register(&Command{Name: "mod.add", Summary: "Route a modulation source to an instrument parameter", Mutates: true,
		Params: []Param{req(pID("track", "Track id")), req(pStr("source", "Source, e.g. lfo1, env2, velocity, modwheel, macro1")), req(pStr("target", "Parameter name")), def(pNum("amount", "Depth as a share of the parameter's range", -1, 1), 0.25), pStr("via", "Second source that scales the depth")},
		Run: func(c *Ctx) (any, error) {
			in, k, err := instrumentArg(c)
			if err != nil {
				return nil, err
			}
			if !k.Mods {
				return nil, Errf("invalid", "instrument %s has no modulation matrix", in.Type).WithParam("track")
			}
			m := &model.Mod{ID: c.P.NewID("m"), Source: c.Args.String("source"), Target: c.Args.String("target"), Amount: r6(c.Args.Float("amount")), Via: c.Args.String("via")}
			if !catalog.IsModSource(m.Source) {
				return nil, Errf("invalid", "no modulation source %q", m.Source).WithParam("source").WithHint("sources: " + strings.Join(catalog.ModSources, ", "))
			}
			if _, ok := k.Param(m.Target); !ok {
				return nil, Errf("invalid", "%s has no parameter %q", in.Type, m.Target).WithParam("target")
			}
			in.Mods = append(in.Mods, m)
			return m, nil
		}})
	Register(&Command{Name: "mod.set", Summary: "Change a modulation route", Mutates: true,
		Params: []Param{req(pID("mod", "Route id")), pStr("source", "Source"), pStr("target", "Parameter name"), pNum("amount", "Depth", -1, 1), pStr("via", "Second source")},
		Run: func(c *Ctx) (any, error) {
			for _, t := range c.P.Tracks {
				if t.Instrument == nil {
					continue
				}
				for _, m := range t.Instrument.Mods {
					if m.ID != c.Args.String("mod") {
						continue
					}
					if c.Args.Has("source") {
						m.Source = c.Args.String("source")
					}
					if c.Args.Has("target") {
						m.Target = c.Args.String("target")
					}
					if c.Args.Has("amount") {
						m.Amount = r6(c.Args.Float("amount"))
					}
					if c.Args.Has("via") {
						m.Via = c.Args.String("via")
					}
					return m, nil
				}
			}
			return nil, Errf("not_found", "no modulation route %q", c.Args.String("mod")).WithParam("mod")
		}})
	Register(&Command{Name: "mod.remove", Summary: "Remove a modulation route", Mutates: true,
		Params: []Param{req(pID("mod", "Route id"))},
		Run: func(c *Ctx) (any, error) {
			for _, t := range c.P.Tracks {
				if t.Instrument == nil {
					continue
				}
				for i, m := range t.Instrument.Mods {
					if m.ID == c.Args.String("mod") {
						t.Instrument.Mods = append(t.Instrument.Mods[:i], t.Instrument.Mods[i+1:]...)
						return map[string]any{"removed": m.ID}, nil
					}
				}
			}
			return nil, Errf("not_found", "no modulation route %q", c.Args.String("mod")).WithParam("mod")
		}})
}
