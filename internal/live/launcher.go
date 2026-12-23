package live

import (
	"context"
	"github.com/apv022/noisemachine/internal/core"
	"github.com/apv022/noisemachine/internal/model"
)

// Prepare all assets outside the render goroutine. Commit the complete row
// on a common grid boundary. Non-participating tracks keep the arrangement.
func (s *sessionDevice) launch(ctx context.Context, a core.Args) error {
	pr := s.current.Project()
	var row *model.LaunchRow
	if !a.Bool("back") {
		if pr.Launcher != nil {
			for _, r := range pr.Launcher.Rows {
				if r.ID == a.String("row") {
					row = r
				}
			}
		}
		if row == nil {
			return core.Errf("not_found", "choose a launcher row")
		}
	}
	var beat float64
	s.do(func(p *player) { beat = p.s.BeatAt(p.s.Frame()) })
	bpm := pr.TempoMap().BPM(beat)
	var requests []launchReq
	for _, t := range pr.Tracks {
		if t.Kind == "bus" {
			continue
		}
		q := launchReq{track: t.ID, back: true}
		if row != nil && row.Cells[t.ID] != "" {
			id := row.Cells[t.ID]
			cl, owner := pr.FindClip(id)
			if cl == nil || owner != t || t.Frozen != "" {
				return core.Errf("invalid", "check launch source on %s", t.ID)
			}
			l, err := s.current.PrepareLaunch(ctx, t.ID, id, bpm)
			if err != nil {
				return err
			}
			if l == nil {
				return core.Errf("invalid", "cannot launch clip %s", id)
			}
			q.l, q.back, q.row = l, false, row.ID
		}
		requests = append(requests, q)
	}
	s.do(func(p *player) {
		if row != nil && !p.playing {
			p.play(p.s.Frame())
		}
		at := p.gridAfter(a.Float("grid"))
		for _, q := range requests {
			q.at = at
			p.queueLaunch(q)
		}
	})
	return nil
}
