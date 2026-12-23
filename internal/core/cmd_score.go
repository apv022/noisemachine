package core

import (
	"github.com/apv022/noisemachine/internal/score"
	"os"
)

func init() {
	param := req(pID("track", "Instrument track"))
	Register(&Command{Name: "score.view", Summary: "Read the expanded score for one instrument", UI: []string{"score:view"}, Params: []Param{param}, Run: func(c *Ctx) (any, error) {
		t, err := track(c, "track")
		if err != nil {
			return nil, err
		}
		return score.Build(c.P, t)
	}})
	Register(&Command{Name: "score.export", Summary: "Write MusicXML or LilyPond under renders/", UI: []string{"score:export"}, Params: []Param{param, req(pEnum("format", "Notation", "musicxml", "ly")), req(pStr("name", "Output file stem"))}, Run: func(c *Ctx) (any, error) {
		t, err := track(c, "track")
		if err != nil {
			return nil, err
		}
		s, err := score.Build(c.P, t)
		if err != nil {
			return nil, err
		}
		ext := c.Args.String("format")
		path, err := c.Store().RenderPath(c.Args.String("name") + "." + ext)
		if err != nil {
			return nil, err
		}
		var body string
		if ext == "musicxml" {
			body = s.MusicXML()
		} else {
			body = s.LilyPond()
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
		if err != nil {
			return nil, err
		}
		_, err = f.WriteString(body)
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			os.Remove(path)
			return nil, err
		}
		return rel(c, path), nil
	}})
}
