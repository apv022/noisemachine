package core

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/apv022/noisemachine/internal/model"
)

// groove shifts and accents the steps of a repeating grid.
type groove struct {
	Name   string    `json:"name"`
	Label  string    `json:"label,omitempty"`
	Step   float64   `json:"step"`   // grid in beats
	Offset []float64 `json:"offset"` // beats per step
	Level  []float64 `json:"level"`  // velocity factor per step
}

// at returns the shift for a straight position.
func (g *groove) at(beat float64) float64 {
	k := int(math.Round(beat/g.Step)) % len(g.Offset)
	return g.Offset[k]
}

func sixteenths(name, label string, off, lvl []float64) *groove {
	return &groove{Name: name, Label: label, Step: 0.25, Offset: off, Level: lvl}
}

var grooves = builtinGrooves()

func builtinGrooves() []*groove {
	var out []*groove
	flat := []float64{1, 0.85, 0.95, 0.85}
	// drum-machine swing: the second 16th of each pair falls at pct of the pair
	for _, pct := range []int{54, 57, 60, 62, 66, 71, 75} {
		late := r6(0.5*float64(pct)/100 - 0.25)
		out = append(out, sixteenths(fmt.Sprintf("mpc-%d", pct), fmt.Sprintf("Drum machine swing %d%%", pct), []float64{0, late, 0, late}, flat))
	}
	out = append(out,
		&groove{Name: "shuffle", Label: "Eighth-note shuffle", Step: 0.5, Offset: []float64{0, 0.166667}, Level: []float64{1, 0.8}},
		&groove{Name: "swing-light", Label: "Light eighth-note swing", Step: 0.5, Offset: []float64{0, 0.083333}, Level: []float64{1, 0.85}},
		sixteenths("laid-back", "Laid back", []float64{0, 0.02, 0.015, 0.025, 0.035, 0.03, 0.02, 0.03, 0.005, 0.02, 0.015, 0.03, 0.04, 0.03, 0.02, 0.035}, []float64{1, 0.75, 0.85, 0.75}),
		sixteenths("pushed", "Pushed", []float64{0, -0.01, -0.015, -0.01, -0.012, -0.012, -0.02, -0.012}, []float64{1, 0.85, 0.95, 0.88}),
		sixteenths("drunk", "Drunk", []float64{0, 0.07, 0.03, 0.05, 0.045, 0.08, -0.01, 0.06, 0.01, 0.055, 0.04, 0.075, 0.055, 0.065, 0.005, 0.08}, []float64{1, 0.6, 0.85, 0.7, 0.95, 0.55, 0.9, 0.75}),
		sixteenths("late-snare", "Late snare", []float64{0, 0.01, 0, 0.01, 0.045, 0.01, 0, 0.01, 0, 0.01, 0, 0.01, 0.05, 0.01, 0, 0.01}, []float64{1, 0.8, 0.9, 0.8}),
		sixteenths("samba", "Samba", []float64{0, -0.02, 0.02, 0.03}, []float64{0.85, 0.7, 0.75, 1}),
	)
	return out
}

func savedGrooves(p *model.Project) []*groove {
	var out []*groove
	for _, u := range p.UserPresets {
		if u.Kind != "groove" {
			continue
		}
		n := int(u.Params["steps"])
		if n < 1 || n > 1024 || u.Params["step"] <= 0 {
			continue
		}
		g := &groove{Name: strings.TrimPrefix(u.Name, "user/groove/"), Step: u.Params["step"], Offset: make([]float64, n), Level: make([]float64, n)}
		for i := range g.Offset {
			g.Offset[i], g.Level[i] = u.Params[fmt.Sprintf("offset%d", i)], u.Params[fmt.Sprintf("level%d", i)]
		}
		out = append(out, g)
	}
	return out
}

// findGroove accepts a built-in or saved name, or a clip id to copy the feel from.
func findGroove(c *Ctx, name string) (*groove, error) {
	all := append(savedGrooves(c.P), grooves...)
	var names []string
	for _, g := range all {
		if g.Name == name {
			return g, nil
		}
		names = append(names, g.Name)
	}
	if cl, _ := c.P.FindClip(name); cl != nil && cl.Kind == "midi" {
		return extractGroove(cl, 0.25, 0)
	}
	return nil, Errf("not_found", "no groove %q", name).WithParam("groove").WithHint("use a MIDI clip id or one of: " + strings.Join(names, ", "))
}

// extractGroove measures how far a clip's notes sit from the grid on average.
func extractGroove(cl *model.Clip, step, length float64) (*groove, error) {
	if length <= 0 {
		length = cl.Length
		if cl.LoopLength > 0 {
			length = cl.LoopLength
		}
		length = clampF(math.Ceil(length/4-1e-9)*4, 4, 16)
	}
	n := max(1, int(math.Round(length/step)))
	off, lvl, cnt := make([]float64, n), make([]float64, n), make([]float64, n)
	mean, total := 0.0, 0.0
	for _, x := range cl.Notes {
		k := math.Round(x.Start / step)
		i := int(k) % n
		off[i] += x.Start + x.Micro - k*step
		lvl[i] += x.Velocity
		cnt[i]++
		mean += x.Velocity
		total++
	}
	if total == 0 {
		return nil, Errf("invalid", "clip %s has no notes to take a groove from", cl.ID).WithParam("clip")
	}
	mean /= total
	g := &groove{Name: cl.ID, Step: step, Offset: off, Level: lvl}
	defer fillGroove(g, cnt)
	for i := range off {
		if cnt[i] == 0 {
			lvl[i] = 1
			continue
		}
		off[i] = r6(off[i] / cnt[i])
		lvl[i] = r6(lvl[i] / cnt[i] / math.Max(0.01, mean))
	}
	return g, nil
}

// fillGroove gives steps without notes the feel of the same place in other beats.
func fillGroove(g *groove, cnt []float64) {
	per := max(1, int(math.Round(1/g.Step)))
	for i := range cnt {
		o, l, k := 0.0, 0.0, 0.0
		for j := i % per; j < len(cnt); j += per {
			if cnt[j] > 0 {
				o, l, k = o+g.Offset[j], l+g.Level[j], k+1
			}
		}
		if cnt[i] == 0 && k > 0 {
			g.Offset[i], g.Level[i] = r6(o/k), r6(l/k)
		}
	}
}

func init() {
	Register(&Command{Name: "groove.list", Summary: "List grooves: drum machine swings, shuffles, feels and ones saved from clips", Example: "noisemachine groove list",
		Run: func(c *Ctx) (any, error) {
			return map[string]any{"builtin": grooves, "saved": savedGrooves(c.P)}, nil
		}})
	Register(&Command{Name: "groove.extract", Summary: "Take the timing and accents of a clip as a groove, and save it when named", Mutates: true,
		Example: "noisemachine groove extract --clip c1 --name my-swing",
		Params: []Param{req(pID("clip", "MIDI clip to measure")), def(pNum("grid", "Grid in beats", 0.0625, 1), 0.25), pNum("length", "Length of the repeating groove in beats (default: whole bars of the clip)", 1, 64),
			pStr("name", "Save under this name (lowercase letters, digits and -)")},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			g, err := extractGroove(cl, c.Args.Float("grid"), c.Args.Float("length"))
			if err != nil {
				return nil, err
			}
			name := c.Args.String("name")
			if name == "" {
				return g, nil
			}
			if !plainName(name) {
				return nil, Errf("invalid", "use lowercase letters, digits and -").WithParam("name")
			}
			g.Name = name
			u := &model.UserPreset{Name: "user/groove/" + name, Kind: "groove", Params: map[string]float64{"step": g.Step, "steps": float64(len(g.Offset))}}
			for i := range g.Offset {
				u.Params[fmt.Sprintf("offset%d", i)], u.Params[fmt.Sprintf("level%d", i)] = g.Offset[i], g.Level[i]
			}
			putPreset(c.P, u)
			c.Label("Save groove " + name)
			return g, nil
		}})
	Register(&Command{Name: "groove.apply", Summary: "Give clips the feel of a groove", Mutates: true,
		Example: "noisemachine groove apply --clips c1,c2 --groove mpc-62 --timing 0.8",
		Params: []Param{req(pIDs("clips", "MIDI clips")), req(pStr("groove", "Groove name, or a MIDI clip id to copy from")), def(pNum("timing", "How much of the timing", 0, 1), 1.0),
			def(pNum("velocity", "How much of the accents", 0, 1), 0.5), pBool("micro", "Store the shift as micro-timing so quantising keeps it")},
		Run: func(c *Ctx) (any, error) {
			g, err := findGroove(c, c.Args.String("groove"))
			if err != nil {
				return nil, err
			}
			changed := 0
			for _, id := range c.Args.IDs("clips") {
				cl, _ := c.P.FindClip(id)
				if cl == nil || cl.Kind != "midi" {
					return nil, Errf("not_found", "no MIDI clip %q", id).WithParam("clips")
				}
				for _, n := range cl.Notes {
					k := math.Round(n.Start / g.Step)
					i := int(k) % len(g.Offset)
					target := k*g.Step + g.Offset[i]
					if c.Args.Bool("micro") {
						n.Micro = r6(g.Offset[i] * c.Args.Float("timing"))
					} else {
						n.Start = r6(math.Max(0, n.Start+(target-n.Start)*c.Args.Float("timing")))
					}
					n.Velocity = r6(clampF(n.Velocity*(1+(g.Level[int(k)%len(g.Level)]-1)*c.Args.Float("velocity")), 0.01, 1))
					changed++
				}
				cl.SortNotes()
			}
			c.Label("Apply groove " + g.Name)
			return map[string]any{"groove": g.Name, "notes": changed}, nil
		}})
}

func plainName(s string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return s != "" && len(s) <= 64
}

// putPreset adds or replaces a project preset by name.
func putPreset(p *model.Project, u *model.UserPreset) {
	for i, x := range p.UserPresets {
		if x.Name == u.Name {
			p.UserPresets[i] = u
			return
		}
	}
	p.UserPresets = append(p.UserPresets, u)
	sort.SliceStable(p.UserPresets, func(i, j int) bool { return p.UserPresets[i].Name < p.UserPresets[j].Name })
}
