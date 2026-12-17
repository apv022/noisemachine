package core

import (
	"math"

	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	Register(&Command{Name: "clip.move-hit", Summary: "Move one isolated hit in an audio clip without changing pitch or duration", Mutates: true,
		UI:     []string{"clip:move-hit", "clip:clear-hit"},
		Params: []Param{req(pID("clip", "Audio clip")), pInt("fromMs", "Original start from clip start (ms)", 0, 36000000), pInt("toMs", "Original end from clip start (ms)", 0, 36000000), req(pInt("shiftMs", "Signed shift in ms (0 clears the move)", -2000, 2000))},
		Run:    moveHit})
}

func moveHit(c *Ctx) (any, error) {
	cl, _, err := clipArg(c, "clip")
	if err != nil {
		return nil, err
	}
	if cl.Kind != "audio" {
		return nil, Errf("invalid", "select an audio clip")
	}
	shift := c.Args.Int("shiftMs")
	if shift == 0 {
		cl.HitMove = nil
		return cl, nil
	}
	if !c.Args.Has("fromMs") || !c.Args.Has("toMs") {
		return nil, Errf("invalid", "provide both fromMs and toMs")
	}
	m := &model.HitMove{FromMs: c.Args.Int("fromMs"), ToMs: c.Args.Int("toMs"), ShiftMs: shift}
	cl.HitMove = m
	if err := c.P.Validate(); err != nil {
		return nil, Errf("invalid", "%v", err)
	}
	b, err := c.Store().LoadAsset(c.P, cl.Asset)
	if err != nil {
		return nil, err
	}
	// Guard both cuts and the full gap traversed by the move, on every
	// channel. Scan only the gap and short handles, never the whole clip.
	lo, hi := m.Bounds()
	if b.SampleRate <= 0 || float64(hi)/1000+cl.Offset > float64(b.Frames())/float64(b.SampleRate)+1e-9 {
		return nil, Errf("invalid", "hit move exceeds source audio")
	}
	frame := func(ms int) int { return int(math.Round((cl.Offset + float64(ms)/1000) * float64(b.SampleRate))) }
	for _, span := range [][2]int{{lo - 2, m.FromMs + 2}, {m.ToMs - 2, hi + 2}} {
		start, end := frame(max(0, span[0])), min(b.Frames(), frame(span[1]))
		for _, ch := range b.Channels {
			for _, v := range ch[start:end] {
				if math.Abs(float64(v)) > .001 {
					return nil, Errf("invalid", "choose quiet cuts and a clear gap (2 ms margins, below -60 dBFS)")
				}
			}
		}
	}
	return cl, nil
}
