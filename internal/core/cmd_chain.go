package core

import (
	"strings"

	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/model"
)

type chainInfo struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Use   string `json:"use"`
	Count int    `json:"count"`
	User  bool   `json:"user"`
}

func init() {
	strip := req(pID("track", "Track, bus or master"))
	name := req(pStr("name", "Chain name"))
	Register(&Command{Name: "chain.list", Summary: "Show built-in and saved insert chains", UI: []string{"chains:list"}, Run: func(c *Ctx) (any, error) {
		var out []chainInfo
		for _, ch := range catalog.Chains() {
			out = append(out, chainInfo{ch.Name, ch.Label, ch.Use, len(ch.Steps), false})
		}
		for _, pr := range c.P.UserPresets {
			if pr.Kind == "chain" {
				out = append(out, chainInfo{pr.Name, pr.Name, "project", len(pr.Chain), true})
			}
		}
		return out, nil
	}})
	Register(&Command{Name: "chain.apply", Summary: "Append independent editable copies of a chain", Mutates: true, UI: []string{"chains:apply"}, Params: []Param{strip, name}, Run: func(c *Ctx) (any, error) {
		t, err := track(c, "track")
		if err != nil {
			return nil, err
		}
		name := c.Args.String("name")
		if ch, ok := catalog.GetChain(name); ok {
			return appendChain(c, t, ch)
		}
		for _, p := range c.P.UserPresets {
			if p.Kind != "chain" || p.Name != name {
				continue
			}
			if len(p.Chain)+len(t.Inserts) > model.MaxInserts {
				return nil, Errf("invalid", "not enough insert slots")
			}
			var ids []string
			for _, fx := range model.DeepCopy(p.Chain) {
				if fx == nil {
					return nil, Errf("invalid", "empty effect in saved chain")
				}
				fx.ID = c.P.NewID("fx")
				t.Inserts = append(t.Inserts, fx)
				ids = append(ids, fx.ID)
			}
			return ids, nil
		}
		return nil, Errf("not_found", "unknown chain %q", name)
	}})
	Register(&Command{Name: "chain.save", Summary: "Save a copy of the insert stack in this project", Mutates: true, UI: []string{"chains:save"}, Params: []Param{strip, name}, Run: func(c *Ctx) (any, error) {
		t, err := track(c, "track")
		if err != nil {
			return nil, err
		}
		if len(t.Inserts) == 0 {
			return nil, Errf("invalid", "no inserts to save")
		}
		name := c.Args.String("name")
		if strings.TrimSpace(name) == "" || len(name) > model.MaxNameLen {
			return nil, Errf("invalid", "choose a short non-empty name")
		}
		if _, ok := catalog.GetChain(name); ok {
			return nil, Errf("exists", "built-in chain %q exists", name)
		}
		for _, p := range c.P.UserPresets {
			if p.Name == name {
				return nil, Errf("exists", "preset %q already exists", name)
			}
		}
		preset := &model.UserPreset{Name: name, Kind: "chain", Chain: model.DeepCopy(t.Inserts)}
		for _, fx := range preset.Chain {
			fx.ID = ""
		}
		c.P.UserPresets = append(c.P.UserPresets, preset)
		return name, nil
	}})
	Register(&Command{Name: "chain.remove", Summary: "Remove a project chain without changing existing inserts", Mutates: true, UI: []string{"chains:remove"}, Params: []Param{name}, Run: func(c *Ctx) (any, error) {
		for i, p := range c.P.UserPresets {
			if p.Kind == "chain" && p.Name == c.Args.String("name") {
				c.P.UserPresets = append(c.P.UserPresets[:i], c.P.UserPresets[i+1:]...)
				return p.Name, nil
			}
		}
		return nil, Errf("not_found", "choose a saved project chain")
	}})
}
