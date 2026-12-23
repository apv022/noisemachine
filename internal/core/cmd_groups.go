package core

import (
	"strings"

	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	members := pIDs("tracks", "Member track IDs")
	name := req(pStr("name", "Name"))
	id := req(pID("group", "Group ID"))
	Register(&Command{Name: "group.add", Summary: "Link tracks to a VCA group", Mutates: true, UI: []string{"group:add"}, Params: []Param{name, req(members)}, Run: func(c *Ctx) (any, error) {
		g := &model.Group{ID: c.P.NewID("g"), Name: strings.TrimSpace(c.Args.String("name")), Color: nextColor(c.P)}
		if g.Name == "" {
			return nil, Errf("invalid", "choose a group name")
		}
		c.P.Groups = append(c.P.Groups, g)
		return assignMembers(c, g)
	}})
	Register(&Command{Name: "group.set", Summary: "Adjust a VCA fader or replace its members", Mutates: true, UI: []string{"group:set"}, Params: []Param{id, members, pNum("gain", "Group gain in dB", -70, 12), pBool("mute", "Mute members"), pBool("solo", "Solo members")}, Run: func(c *Ctx) (any, error) {
		for _, g := range c.P.Groups {
			if g.ID != c.Args.String("group") {
				continue
			}
			if c.Args.Has("gain") {
				g.Gain = c.Args.Float("gain")
			}
			if c.Args.Has("mute") {
				g.Mute = c.Args.Bool("mute")
			}
			if c.Args.Has("solo") {
				g.Solo = c.Args.Bool("solo")
			}
			if c.Args.Has("tracks") {
				return assignMembers(c, g)
			}
			return g, nil
		}
		return nil, Errf("not_found", "unknown group")
	}})
	Register(&Command{Name: "group.remove", Summary: "Unlink the members and remove a VCA group", Mutates: true, UI: []string{"group:remove"}, Params: []Param{id}, Run: func(c *Ctx) (any, error) {
		for i, g := range c.P.Groups {
			if g.ID != c.Args.String("group") {
				continue
			}
			for _, t := range c.P.Tracks {
				if t.Group == g.ID {
					t.Group = ""
				}
			}
			c.P.Groups = append(c.P.Groups[:i], c.P.Groups[i+1:]...)
			return g.ID, nil
		}
		return nil, Errf("not_found", "unknown group")
	}})
	scene := req(pID("scene", "Scene ID"))
	Register(&Command{Name: "scene.save", Summary: "Save channel levels, pan, trim, width, polarity, mute, solo, inserts and sends", Mutates: true, UI: []string{"scene:save"}, Params: []Param{name}, Run: func(c *Ctx) (any, error) {
		s := &model.Scene{ID: c.P.NewID("sc"), Name: strings.TrimSpace(c.Args.String("name")), Tracks: map[string]*model.Track{}}
		if s.Name == "" || len(s.Name) > model.MaxNameLen {
			return nil, Errf("invalid", "choose a short name")
		}
		for _, t := range c.P.AllTracks() {
			x := &model.Track{ID: t.ID}
			copyMix(x, t)
			s.Tracks[t.ID] = x
		}
		c.P.Scenes = append(c.P.Scenes, s)
		return s.ID, nil
	}})
	Register(&Command{Name: "scene.recall", Summary: "Recall a mixer scene on surviving tracks", Mutates: true, UI: []string{"scene:recall"}, Params: []Param{scene}, Run: func(c *Ctx) (any, error) {
		for _, s := range c.P.Scenes {
			if s.ID != c.Args.String("scene") {
				continue
			}
			count := 0
			for _, t := range c.P.AllTracks() {
				if x := s.Tracks[t.ID]; x != nil {
					copyMix(t, x)
					count++
				}
			}
			if count < len(s.Tracks) {
				c.Warn("Skipped %d missing channels", len(s.Tracks)-count)
			}
			return count, nil
		}
		return nil, Errf("not_found", "unknown scene")
	}})
	Register(&Command{Name: "scene.remove", Summary: "Delete a saved mixer scene", Mutates: true, UI: []string{"scene:remove"}, Params: []Param{scene}, Run: func(c *Ctx) (any, error) {
		for i, s := range c.P.Scenes {
			if s.ID == c.Args.String("scene") {
				c.P.Scenes = append(c.P.Scenes[:i], c.P.Scenes[i+1:]...)
				return s.ID, nil
			}
		}
		return nil, Errf("not_found", "unknown scene")
	}})
}

func assignMembers(c *Ctx, g *model.Group) (any, error) {
	for _, t := range c.P.Tracks {
		if t.Group == g.ID {
			t.Group = ""
		}
	}
	for _, id := range c.Args.IDs("tracks") {
		t := c.P.Track(id)
		if t == nil || t.Kind == "master" {
			return nil, Errf("invalid", "choose a track or bus for group membership")
		}
		if t.Group != "" && t.Group != g.ID {
			return nil, Errf("invalid", "track %s already belongs to group %s", id, t.Group)
		}
		t.Group = g.ID
	}
	return g, nil
}

func copyMix(dst, src *model.Track) {
	dst.Gain, dst.Pan, dst.Trim = src.Gain, src.Pan, src.Trim
	dst.Polarity, dst.Mute, dst.Solo = src.Polarity, src.Mute, src.Solo
	dst.Width = model.DeepCopy(src.Width)
	dst.Inserts = model.DeepCopy(src.Inserts)
	dst.Sends = model.DeepCopy(src.Sends)
}
