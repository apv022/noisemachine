package core

import (
	"math"
	"strings"

	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	clip := req(pID("clip", "Audio clip"))
	Register(&Command{Name: "vocal.harmony", Summary: "Add a harmony track in the project scale from detected notes", UI: []string{"vocal:harmony"}, Example: "noisemachine vocal harmony --clip c1 --steps 2", Mutates: true, Params: []Param{clip, def(pInt("steps", "Steps through the project scale", -12, 12), 2.0)}, Run: func(c *Ctx) (any, error) { return vocalLayer(c, true) }})
	Register(&Command{Name: "vocal.double", Summary: "Add a detuned, delayed copy on its own track", UI: []string{"vocal:double"}, Example: "noisemachine vocal double --clip c1", Mutates: true, Params: []Param{clip, def(pNum("cents", "Added pitch offset", -100, 100), -7.0), def(pNum("delay", "Delay in milliseconds", 0, 150), 18.0)}, Run: func(c *Ctx) (any, error) { return vocalLayer(c, false) }})
	Register(&Command{Name: "vocal.align", Summary: "Match detected note onsets to a guide clip in order", UI: []string{"vocal:align"}, Example: "noisemachine vocal align --clip c2 --guide c1", Mutates: true, Params: []Param{clip, req(pID("guide", "Guide audio clip")), def(pNum("strength", "Fraction of timing adjustment", 0, 1), 1.0)}, Run: alignVocal})
	var names []string
	for _, ch := range catalog.Chains() {
		if ch.Use == "vocal" {
			names = append(names, ch.Name)
		}
	}
	Register(&Command{Name: "vocal.chain", Summary: "Append a built-in vocal chain as editable inserts", UI: []string{"vocal:chain"}, Example: "noisemachine vocal chain --track t1 --name pop", Mutates: true, Params: []Param{req(pID("track", "Audio track")), req(pEnum("name", "Vocal sound", names...))}, Run: applyVocalChain})
}

func vocalLayer(c *Ctx, harmony bool) (any, error) {
	cl, src, err := clipArg(c, "clip")
	if err != nil {
		return nil, err
	}
	if cl.Kind != "audio" || cl.Pitch != 0 || cl.Reverse || cl.HitMove != nil || len(cl.Comp) > 0 {
		return nil, Errf("invalid", "layer a forward, uncomped take without hit moves or varispeed")
	}
	p := c.P
	if len(p.Tracks) >= model.MaxTracks {
		return nil, Errf("invalid", "track limit reached")
	}
	layer := copyClip(p, cl)
	layer.Muted, layer.TakeGroup = false, ""
	name := "Double"
	pan := .32
	if harmony {
		if len(layer.PitchEdits) == 0 {
			return nil, Errf("invalid", "detect vocal notes first")
		}
		name, pan = "Harmony", -.32
		layer.PitchAmount = 0
		for _, n := range layer.PitchEdits {
			scale := model.Scales[p.Scale]
			target := nearestTone(int(math.Round(n.Target)), p.KeyRoot, scale)
			steps := c.Args.Int("steps")
			direction := 1
			if steps < 0 {
				direction = -1
			}
			for steps != 0 {
				target += direction
				if target < 0 || target > 127 {
					return nil, Errf("invalid", "harmony exceeds MIDI range")
				}
				if nearestTone(target, p.KeyRoot, scale) == target {
					steps -= direction
				}
			}
			n.Target = float64(target)
		}
	} else {
		layer.Start = r6(p.Beat(p.Seconds(cl.Start) + c.Args.Float("delay")/1000))
		layer.Length = r6(p.Beat(p.Seconds(layer.Start)+p.Seconds(cl.End())-p.Seconds(cl.Start)) - layer.Start)
		layer.Semitones += c.Args.Float("cents") / 100
		layer.StretchMode = "vocal"
	}
	layer.Name = name
	t := &model.Track{ID: p.NewID("t"), Kind: "audio", Name: name, Output: src.Output, Gain: max(-70., src.Gain-9), Pan: pan, Clips: []*model.Clip{layer}, Color: nextColor(p), Inserts: []*model.Effect{}, Sends: []*model.Send{}, Automation: []*model.Lane{}}
	p.Tracks = append(p.Tracks, t)
	c.Label("Add " + name)
	return t, nil
}

func alignVocal(c *Ctx) (any, error) {
	cl, _, err := clipArg(c, "clip")
	if err != nil {
		return nil, err
	}
	guide, _, err := clipArg(c, "guide")
	if err != nil {
		return nil, err
	}
	if cl == guide || len(cl.PitchEdits) == 0 || len(cl.PitchEdits) != len(guide.PitchEdits) {
		return nil, Errf("invalid", "choose different clips with the same number of detected notes")
	}
	for _, x := range []*model.Clip{cl, guide} {
		if len(x.Warps) > 0 || x.Stretch != 0 && x.Stretch != 1 {
			return nil, Errf("invalid", "align before stretching or warping")
		}
	}
	delta := c.P.Seconds(guide.Start) - c.P.Seconds(cl.Start) + cl.Offset - guide.Offset
	for i, n := range cl.PitchEdits {
		g := guide.PitchEdits[i]
		want := delta + g.Start + g.Shift - n.Start
		n.Shift += (want - n.Shift) * c.Args.Float("strength")
		if n.Start+n.Shift < cl.Offset || n.Start+n.Shift >= cl.Offset+c.P.Seconds(cl.End())-c.P.Seconds(cl.Start) {
			return nil, Errf("invalid", "aligned onset falls outside the destination clip")
		}
	}
	return cl.PitchEdits, nil
}

func applyVocalChain(c *Ctx) (any, error) {
	t, err := track(c, "track")
	if err != nil {
		return nil, err
	}
	chain, ok := catalog.GetChain(c.Args.String("name"))
	if !ok || chain.Use != "vocal" || t.Kind != "audio" {
		return nil, Errf("invalid", "choose a vocal chain and audio track")
	}
	return appendChain(c, t, chain)
}

func appendChain(c *Ctx, t *model.Track, chain *catalog.Chain) (any, error) {
	if len(t.Inserts)+len(chain.Steps) > model.MaxInserts {
		return nil, Errf("invalid", "not enough insert slots")
	}
	var ids []string
	for _, step := range chain.Steps {
		k, ok := catalog.Effect(step.Type)
		if !ok {
			return nil, Errf("invalid", "missing effect %s", step.Type)
		}
		mix := step.Mix
		if mix == 0 {
			mix = k.DefaultMix
			if mix == 0 {
				mix = 1
			}
		}
		fx := &model.Effect{ID: c.P.NewID("fx"), Type: step.Type, Params: k.Defaults(), Mix: mix}
		for key, v := range step.Params {
			fx.Params[key] = v
		}
		t.Inserts = append(t.Inserts, fx)
		ids = append(ids, fx.ID)
	}
	c.Label("Apply " + strings.ToLower(chain.Label) + " chain")
	return ids, nil
}
