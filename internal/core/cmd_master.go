package core

import (
	"math"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/render"
)

var deliveryTargets = map[string]float64{"streaming": -14, "club": -8, "loud": -9, "cd": -10, "podcast": -16}

func init() {
	ceiling := def(pNum("ceiling", "Maximum true peak in dBTP", -10, 0), -1.0)
	Register(&Command{Name: "master.analyze", Summary: "Measure the mix and check for delivery problems", Long: true, UI: []string{"master:analyze"}, Run: func(c *Ctx) (any, error) { return measureMaster(c) }})
	Register(&Command{Name: "master.auto", Summary: "Append an editable limiter and measure the result at the chosen loudness", Mutates: true, Long: true, UI: []string{"master:auto"}, Params: []Param{def(pEnum("target", "Delivery target", "streaming", "club", "loud", "cd", "podcast"), "streaming"), pNum("lufs", "Custom integrated loudness", -36, -7), ceiling}, Run: func(c *Ctx) (any, error) {
		target := deliveryTargets[c.Args.String("target")]
		if c.Args.Has("lufs") {
			target = c.Args.Float("lufs")
		}
		return masterTo(c, target)
	}})
}

type mixReport struct {
	Bass        float64     `json:"bassDb"`
	Treble      float64     `json:"trebleDb"`
	Stats       audio.Stats `json:"stats"`
	Findings    []string    `json:"findings"`
	Correlation float64     `json:"correlation"`
	DC          float64     `json:"dc"`
}

func inspectMix(b *audio.Buffer) mixReport {
	r := mixReport{Stats: audio.Analyze(b), Findings: []string{}}
	r.Bass, r.Treble = bandBalance(b)
	var l, rgt, lr, ll, rr float64
	for i, x := range b.Channels[0] {
		a, z := float64(x), float64(b.Channels[len(b.Channels)-1][i])
		l += a
		rgt += z
		ll += a * a
		rr += z * z
		lr += a * z
	}
	if ll*rr > 0 {
		r.Correlation = lr / math.Sqrt(ll*rr)
	}
	r.DC = max(math.Abs(l), math.Abs(rgt)) / float64(max(b.Frames(), 1))
	note := func(s string) { r.Findings = append(r.Findings, s) }
	if r.Stats.ClippedFrames > 0 {
		note("Peaks reach full scale. Lower the mix before encoding.")
	}
	if r.Stats.TruePeakDBFS > -1 {
		note("Leave at least 1 dB of true peak headroom for encoding.")
	}
	if len(r.Stats.SilentChannel) > 0 {
		note("A channel is silent. Check pan and routing.")
	}
	if r.Stats.LUFS <= -70 {
		note("Too little audible material for integrated loudness.")
	}
	if r.Correlation < 0 {
		note("Stereo channels may cancel in mono. Check polarity.")
	}
	if r.DC > .01 {
		note("DC offset exceeds one percent. Check the source recordings.")
	}
	return r
}

func measureMaster(c *Ctx) (mixReport, error) {
	opt, err := renderOptions(c)
	if err != nil {
		return mixReport{}, err
	}
	s := render.NewMemorySink(opt.SampleRate)
	s.MaxFrames = MaxPreviewSeconds * opt.SampleRate
	if _, err := render.Render(c.Context, c.P, c.loader(), opt, s); err != nil {
		return mixReport{}, renderErr(err)
	}
	return inspectMix(s.Mix), nil
}

func appendProcessor(c *Ctx, t *model.Track, kind string, settings map[string]float64) (*model.Effect, error) {
	if len(t.Inserts) >= model.MaxInserts {
		return nil, Errf("invalid", "no insert slots left on %s", t.ID)
	}
	params, _, err := applyPresetParams(kind, "", c.P.UserPresets)
	if err != nil {
		return nil, err
	}
	for k, v := range settings {
		params[k] = v
	}
	fx := &model.Effect{ID: c.P.NewID("fx"), Type: kind, Mix: 1, Params: params}
	t.Inserts = append(t.Inserts, fx)
	return fx, nil
}

// Re-render the actual chain, including automation, tails and master fader.
// Engine.Exec discards the draft if no safe setting converges.
func masterTo(c *Ctx, target float64) (any, error) {
	before, err := measureMaster(c)
	if err != nil {
		return nil, err
	}
	if before.Stats.LUFS <= -70 || before.Stats.DurationSec < .4 {
		return nil, Errf("invalid", "need at least 400 ms of audible material")
	}
	fx, err := appendProcessor(c, c.P.Master, "truepeak", nil)
	if err != nil {
		return nil, err
	}
	gain := target - before.Stats.LUFS
	ceiling := c.Args.Float("ceiling")
	limit := ceiling - .15
	for i := 0; i < 8; i++ {
		fx.Params["gain"] = max(-24., min(24., gain))
		fx.Params["ceiling"] = max(-12., limit)
		after, err := measureMaster(c)
		if err != nil {
			return nil, err
		}
		delta := target - after.Stats.LUFS
		excess := after.Stats.TruePeakDBFS - ceiling
		if excess > 0 {
			limit -= excess + .1
		} else if math.Abs(delta) <= .18 {
			return map[string]any{"before": before, "after": after, "target": target, "limiter": fx.ID}, nil
		}
		gain = fx.Params["gain"] + delta
	}
	return nil, Errf("invalid", "cannot reach %.1f LUFS below %.1f dBTP. Check master fader and dynamics or choose another target", target, ceiling)
}

func init() {
	Register(&Command{Name: "master.chain", Summary: "Append editable master EQ, compression and limiting", Mutates: true, UI: []string{"master:chain"}, Params: []Param{req(pEnum("style", "Chain style", "warm", "open", "punch"))}, Run: func(c *Ctx) (any, error) {
		low, high, ratio, attack := 0., 0., 1.5, 20.
		switch c.Args.String("style") {
		case "warm":
			low, high = 1.5, -.6
		case "open":
			low, high = -.5, 1.5
		case "punch":
			ratio, attack = 2.5, 35
		}
		t := c.P.Master
		if _, err := appendProcessor(c, t, "eq", map[string]float64{"lowGain": low, "highGain": high}); err != nil {
			return nil, err
		}
		if _, err := appendProcessor(c, t, "comp2", map[string]float64{"ratio": ratio, "attack": attack, "threshold": -16}); err != nil {
			return nil, err
		}
		if _, err := appendProcessor(c, t, "truepeak", map[string]float64{"ceiling": -1.2}); err != nil {
			return nil, err
		}
		return t.Inserts[len(t.Inserts)-3:], nil
	}})
	ref := req(pID("asset", "Imported reference audio"))
	Register(&Command{Name: "master.reference", Summary: "Measure an imported reference", UI: []string{"master:reference"}, Params: []Param{ref}, Run: func(c *Ctx) (any, error) {
		b, err := c.loader()(c.Args.String("asset"))
		if err != nil {
			return nil, Errf("invalid", "reference: %v", err)
		}
		return inspectMix(b), nil
	}})
	Register(&Command{Name: "master.match", Summary: "Match reference bass, treble and integrated loudness with editable shelves and limiting", Long: true, Mutates: true, UI: []string{"master:match"}, Params: []Param{ref, def(pNum("ceiling", "True peak ceiling", -10, 0), -1.)}, Run: func(c *Ctx) (any, error) {
		b, err := c.loader()(c.Args.String("asset"))
		if err != nil {
			return nil, Errf("invalid", "reference: %v", err)
		}
		ref := inspectMix(b)
		if ref.Stats.LUFS < -36 || ref.Stats.LUFS > -7 {
			return nil, Errf("invalid", "reference must measure between -36 and -7 LUFS")
		}
		mix, err := measureMaster(c)
		if err != nil {
			return nil, err
		}
		shelf := func(d float64) float64 { return min(4., max(-4., d)) }
		if _, err = appendProcessor(c, c.P.Master, "eq", map[string]float64{"lowGain": shelf(ref.Bass - mix.Bass), "highGain": shelf(ref.Treble - mix.Treble), "lowFreq": 160, "highFreq": 5000}); err != nil {
			return nil, err
		}
		return masterTo(c, ref.Stats.LUFS)
	}})
}

// Compare broad bands relative to full-band RMS, independent of source level.
// A one-pole low pass and the residual of a second low pass approximate shelves.
func bandBalance(b *audio.Buffer) (float64, float64) {
	coeff := func(hz float64) float64 { return 1 - math.Exp(-2*math.Pi*hz/float64(b.SampleRate)) }
	a, z := coeff(160), coeff(5000)
	var bass, treble, total float64
	for _, ch := range b.Channels {
		var lo, hi float64
		for _, v := range ch {
			x := float64(v)
			lo += a * (x - lo)
			hi += z * (x - hi)
			bass += lo * lo
			treble += (x - hi) * (x - hi)
			total += x * x
		}
	}
	if total == 0 {
		return 0, 0
	}
	return audio.DB(math.Sqrt(bass / total)), audio.DB(math.Sqrt(treble / total))
}

type stripPower struct {
	sum, peak float64
	count     int
}
type stripMeters map[string]*stripPower

func (m stripMeters) Write(kind, id string, l, r []float32) error {
	if kind != "stem" {
		return nil
	}
	v := m[id]
	if v == nil {
		v = &stripPower{}
		m[id] = v
	}
	for i, x := range l {
		a, b := float64(x), float64(r[i])
		v.sum += a*a + b*b
		v.peak = max(v.peak, math.Abs(a), math.Abs(b))
	}
	v.count += 2 * len(l)
	return nil
}

func init() {
	Register(&Command{Name: "mix.auto", Summary: "Balance direct mixer outputs by RMS, with a peak cap and bounded fader moves", Mutates: true, Long: true, UI: []string{"mix:auto"}, Params: []Param{def(pNum("rms", "Per-strip target dBFS", -48, -12), -24.)}, Run: func(c *Ctx) (any, error) {
		opt, err := renderOptions(c)
		if err != nil {
			return nil, err
		}
		opt.Stems = "processed"
		meters := stripMeters{}
		if _, err := render.Render(c.Context, c.P, c.loader(), opt, meters); err != nil {
			return nil, renderErr(err)
		}
		gains := map[string]float64{}
		for _, t := range c.P.Tracks {
			m := meters[t.ID]
			if m == nil || m.count == 0 || m.peak < .0001 || t.Locked || t.Output != "master" || t.Group != "" {
				continue
			}
			automated := false
			for _, lane := range t.Automation {
				if lane.Param == "gain" {
					automated = true
				}
			}
			if automated {
				continue
			}
			delta := min(c.Args.Float("rms")-audio.DB(math.Sqrt(m.sum/float64(m.count))), -6-audio.DB(m.peak))
			t.Gain = min(12., max(-70., t.Gain+min(6., max(-12., delta))))
			gains[t.ID] = t.Gain
		}
		if len(gains) == 0 {
			return nil, Errf("invalid", "no audible unlocked direct outputs without gain automation")
		}
		after, err := measureMaster(c)
		if err != nil {
			return nil, err
		}
		if after.Stats.TruePeakDBFS > 0 {
			c.Warn("The sum exceeds full scale. Lower the master.")
		}
		return map[string]any{"gains": gains, "after": after}, nil
	}})
}
