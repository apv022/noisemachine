package core

import (
	"strings"

	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	row := req(pID("row", "Launcher row ID"))
	clips := req(pIDs("clips", "One clip ID per participating track"))
	Register(&Command{Name: "launcher.add", Summary: "Save a row of clips for live launch", Mutates: true, UI: []string{"launch:add"}, Params: []Param{req(pStr("name", "Row name")), clips}, Run: func(c *Ctx) (any, error) {
		name := strings.TrimSpace(c.Args.String("name"))
		if name == "" || len(name) > model.MaxNameLen {
			return nil, Errf("invalid", "choose a short name")
		}
		r := &model.LaunchRow{ID: c.P.NewID("row"), Name: name, Cells: map[string]string{}}
		for _, id := range c.Args.IDs("clips") {
			cl, t := c.P.FindClip(id)
			if cl == nil {
				return nil, Errf("not_found", "no clip %s", id)
			}
			if _, ok := r.Cells[t.ID]; ok {
				return nil, Errf("invalid", "choose just one clip per track")
			}
			if len(cl.Comp) > 0 {
				return nil, Errf("invalid", "join comped clips before launching")
			}
			r.Cells[t.ID] = id
		}
		if c.P.Launcher == nil {
			c.P.Launcher = &model.Launcher{}
		}
		c.P.Launcher.Rows = append(c.P.Launcher.Rows, r)
		return r, nil
	}})
	Register(&Command{Name: "launcher.remove", Summary: "Remove a launcher row and keep the original clips", Mutates: true, UI: []string{"launch:remove"}, Params: []Param{row}, Run: func(c *Ctx) (any, error) {
		r, i := launcherRow(c)
		if r == nil {
			return nil, Errf("not_found", "no such row")
		}
		l := c.P.Launcher
		l.Rows = append(l.Rows[:i], l.Rows[i+1:]...)
		return r.ID, nil
	}})
	Register(&Command{Name: "launcher.write", Summary: "Copy a launcher row to the arrangement, repeating each clip", Mutates: true, UI: []string{"launch:write"}, Params: []Param{row, req(pBeats("at", "Start beat")), def(pInt("repeat", "Copies of each clip", 1, 64), 1.)}, Run: func(c *Ctx) (any, error) {
		r, _ := launcherRow(c)
		if r == nil {
			return nil, Errf("not_found", "no such row")
		}
		var ids []string
		for _, track := range c.P.Tracks {
			id := r.Cells[track.ID]
			if id == "" {
				continue
			}
			cl, owner := c.P.FindClip(id)
			if cl == nil || owner != track || track.Locked || track.Frozen != "" {
				return nil, Errf("invalid", "check source and destination on %s", track.ID)
			}
			for i := 0; i < c.Args.Int("repeat"); i++ {
				x := copyClip(c.P, cl)
				x.Start = r6(c.Args.Float("at") + float64(i)*cl.Length)
				x.Muted = false
				x.TakeGroup = ""
				track.Clips = append(track.Clips, x)
				ids = append(ids, x.ID)
			}
			sortClips(track)
		}
		return ids, nil
	}})
}

func launcherRow(c *Ctx) (*model.LaunchRow, int) {
	if l := c.P.Launcher; l != nil {
		for i, r := range l.Rows {
			if r.ID == c.Args.String("row") {
				return r, i
			}
		}
	}
	return nil, -1
}
