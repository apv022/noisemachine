package core

import (
	"strings"

	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/render"
)

func init() {
	t := req(pID("track", "Audio or instrument track"))
	Register(&Command{Name: "track.freeze", Summary: "Render the source and inserts to a reusable project asset", Mutates: true, Long: true, UI: []string{"track:freeze"}, Params: []Param{t}, Run: printTrack("freeze")})
	Register(&Command{Name: "track.unfreeze", Summary: "Resume using the editable clips and inserts", Mutates: true, UI: []string{"track:unfreeze"}, Params: []Param{t}, Run: func(c *Ctx) (any, error) {
		t, err := track(c, "track")
		if err != nil {
			return nil, err
		}
		if t.Frozen == "" {
			return nil, Errf("invalid", "track is not frozen")
		}
		t.Frozen = ""
		return t.ID, nil
	}})
	Register(&Command{Name: "track.bounce", Summary: "Print a track through its inserts to a new audio track and mute the source", Mutates: true, Long: true, UI: []string{"track:bounce"}, Params: []Param{t}, Run: printTrack("bounce")})
	Register(&Command{Name: "clip.join", Summary: "Consolidate all audio clips on a track before inserts", Mutates: true, Long: true, UI: []string{"track:join"}, Params: []Param{t}, Run: printTrack("join")})
}

func printTrack(mode string) func(*Ctx) (any, error) {
	return func(c *Ctx) (any, error) {
		t, err := track(c, "track")
		if err != nil {
			return nil, err
		}
		if t.Kind != "instrument" && t.Kind != "audio" || len(t.Clips) == 0 || t.Frozen != "" {
			return nil, Errf("invalid", "choose an unfrozen audio or instrument track with clips")
		}
		join := mode == "join"
		bounce := mode == "bounce"
		if join && t.Kind != "audio" {
			return nil, Errf("invalid", "join needs an audio track")
		}
		if len(t.Outputs) > 0 || t.Group != "" || t.Locked {
			return nil, Errf("invalid", "ungroup, unlock and use one output before printing")
		}
		if !join {
			for _, fx := range t.Inserts {
				if fx.Sidechain != "" {
					return nil, Errf("invalid", "cannot isolate sidechained inserts")
				}
			}
		}
		p := c.P.Clone()
		src := p.Track(t.ID)
		p.Tracks = []*model.Track{src}
		p.Master = &model.Track{ID: "master", Kind: "master"}
		src.Output = "master"
		src.Sends = nil
		src.Gain = 0
		src.Pan = 0
		src.Mute = false
		src.Solo = false
		src.Width = nil
		if join {
			src.Trim = 0
			src.Polarity = false
		}
		src.Automation = nil
		start, end := 0., p.SongEnd()
		tail := "auto"
		if join {
			src.Inserts = nil
			start, end = t.Clips[0].Start, t.Clips[0].End()
			for _, b := range t.Clips {
				start = min(start, b.Start)
				end = max(end, b.End())
			}
			tail = "none"
		} else {
			for _, lane := range t.Automation {
				if strings.HasPrefix(lane.Param, "fx/") || strings.HasPrefix(lane.Param, "inst/") {
					src.Automation = append(src.Automation, lane)
				}
			}
		}
		s := render.NewMemorySink(p.SampleRate)
		s.MaxFrames = MaxPreviewSeconds * p.SampleRate
		opt := render.Options{StartBeat: start, EndBeat: end, SampleRate: p.SampleRate, TailMode: tail, TailSeconds: 10, Blob: c.blobs()}
		result, err := render.Render(c.Context, p, c.loader(), opt, s)
		if err != nil {
			return nil, renderErr(err)
		}
		for _, warning := range result.Warnings {
			c.Warn("%s", warning)
		}
		a, err := c.Store().ImportBuffer(c.P, s.Mix, t.Name+" print", "generated", "")
		if err != nil {
			return nil, Errf("io", "%v", err)
		}
		if !bounce && !join {
			t.Frozen = a.Asset.ID
			return t.Frozen, nil
		}
		if bounce {
			dst := cloneTrack(c.P, t)
			dst.Name = t.Name + " print"
			dst.Kind = "audio"
			dst.Instrument = nil
			dst.NoteFX = nil
			dst.Inserts = []*model.Effect{}
			dst.Armed = false
			dst.Trim = 0
			dst.Polarity = false
			lanes := dst.Automation
			dst.Automation = nil
			for _, lane := range lanes {
				if lane.Param == "gain" || lane.Param == "pan" || strings.HasPrefix(lane.Param, "send/") {
					dst.Automation = append(dst.Automation, lane)
				}
			}
			c.P.Tracks = append(c.P.Tracks, dst)
			t.Mute = true
			t.Solo = false
			t = dst
			end = p.Beat(s.Mix.Duration())
		}
		t.Clips = []*model.Clip{{ID: c.P.NewID("c"), Kind: "audio", Name: t.Name, Start: start, Length: end - start, Asset: a.Asset.ID}}
		return t.ID, nil
	}
}
