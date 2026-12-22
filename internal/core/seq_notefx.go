package core

import (
	"strings"

	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/model"
	_ "github.com/apv022/noisemachine/internal/notefx"
)

const maxNoteFX = 16

func noteFXArg(c *Ctx) (*model.Effect, *model.Track, int, error) {
	id := c.Args.String("effect")
	for _, t := range c.P.Tracks {
		for i, e := range t.NoteFX {
			if e.ID == id {
				return e, t, i, nil
			}
		}
	}
	return nil, nil, 0, Errf("not_found", "no note effect %q", id).WithParam("effect")
}

func noteFXTypes() []string {
	var out []string
	for _, k := range catalog.NoteEffects() {
		out = append(out, k.Type)
	}
	return out
}

// newNoteFX builds a note effect with every parameter filled in.
func newNoteFX(p *model.Project, typ string, set map[string]float64) (*model.Effect, error) {
	k, ok := catalog.NoteEffect(typ)
	if !ok {
		return nil, Errf("invalid", "no note effect %q", typ).WithParam("type")
	}
	e := &model.Effect{ID: p.NewID("nf"), Type: typ, Mix: 1, Params: k.Defaults()}
	for n, v := range set {
		if err := checkParam(k, n, v); err != nil {
			return nil, err
		}
		e.Params[n] = v
	}
	return e, nil
}

func init() {
	idx := func(name, d string) Param { return pInt(name, d, 0, maxNoteFX-1) }
	Register(&Command{Name: "notefx.add", Summary: "Add a note effect such as an arpeggiator, chord or strum before an instrument", Mutates: true,
		Params:  []Param{req(pID("track", "Instrument track id")), req(pEnum("type", "Note effect", noteFXTypes()...)), idx("index", "Position in the chain"), pJSON("params", `Starting settings, e.g. {"rate":9,"octaves":2}`)},
		Example: `noisemachine notefx add --track t1 --type arp --params '{"octaves":2}'`, Returns: "the new note effect",
		Run: func(c *Ctx) (any, error) {
			t, err := track(c, "track")
			if err != nil {
				return nil, err
			}
			if t.Kind != "instrument" {
				return nil, Errf("invalid", "note effects need an instrument track").WithParam("track")
			}
			if len(t.NoteFX) >= maxNoteFX {
				return nil, Errf("invalid", "track %s already has %d note effects (limit)", t.ID, maxNoteFX)
			}
			set := map[string]float64{}
			if c.Args.Has("params") {
				if err := c.Args.Decode("params", &set); err != nil {
					return nil, err
				}
			}
			e, err := newNoteFX(c.P, c.Args.String("type"), set)
			if err != nil {
				return nil, err
			}
			i := len(t.NoteFX)
			if c.Args.Has("index") {
				i = min(i, c.Args.Int("index"))
			}
			t.NoteFX = insertAt(t.NoteFX, i, e)
			c.Label("Add " + e.Type)
			return e, nil
		}})
	Register(&Command{Name: "notefx.remove", Summary: "Remove a note effect", Mutates: true, Example: "noisemachine notefx remove --effect nf1",
		Params: []Param{req(pID("effect", "Note effect id"))},
		Run: func(c *Ctx) (any, error) {
			e, t, i, err := noteFXArg(c)
			if err != nil {
				return nil, err
			}
			t.NoteFX = removeAt(t.NoteFX, i)
			return map[string]any{"removed": e.ID}, nil
		}})
	Register(&Command{Name: "notefx.set", Summary: "Turn a note effect on or off", Mutates: true, Example: "noisemachine notefx set --effect nf1 --bypass true",
		Params: []Param{req(pID("effect", "Note effect id")), req(pBool("bypass", "Skip this effect"))},
		Run: func(c *Ctx) (any, error) {
			e, _, _, err := noteFXArg(c)
			if err != nil {
				return nil, err
			}
			e.Bypass = c.Args.Bool("bypass")
			return e, nil
		}})
	Register(&Command{Name: "notefx.param", Summary: "Change note effect settings", Mutates: true, Example: "noisemachine notefx param --effect nf1 --param gate --value 0.5",
		Params: []Param{req(pID("effect", "Note effect id")), pStr("param", "Setting (see catalog.list)"), pNum("value", "Value", -1e9, 1e9), pJSON("params", "Several at once")},
		Run: func(c *Ctx) (any, error) {
			e, _, _, err := noteFXArg(c)
			if err != nil {
				return nil, err
			}
			set, err := paramSet(c)
			if err != nil {
				return nil, err
			}
			k, _ := catalog.NoteEffect(e.Type)
			for n, v := range set {
				if err := checkParam(k, n, v); err != nil {
					return nil, err
				}
				e.Params[n] = v
			}
			return e, nil
		}})
	Register(&Command{Name: "notefx.move", Summary: "Reorder a note effect in its chain", Mutates: true, Example: "noisemachine notefx move --effect nf2 --index 0",
		Params: []Param{req(pID("effect", "Note effect id")), req(idx("index", "New position"))},
		Run: func(c *Ctx) (any, error) {
			e, t, i, err := noteFXArg(c)
			if err != nil {
				return nil, err
			}
			t.NoteFX = removeAt(t.NoteFX, i)
			t.NoteFX = insertAt(t.NoteFX, min(c.Args.Int("index"), len(t.NoteFX)), e)
			var order []string
			for _, x := range t.NoteFX {
				order = append(order, x.ID)
			}
			return map[string]any{"track": t.ID, "order": order}, nil
		}})
	Register(&Command{Name: "notefx.data", Summary: "Set a step pattern on a note effect, such as arpeggiator levels; no values clears it", Mutates: true,
		Example: `noisemachine notefx data --effect nf1 --name velocity --values '[1,0.4,0,0.7]'`,
		Params:  []Param{req(pID("effect", "Note effect id")), req(pStr("name", "Pattern name: velocity or transpose for the arpeggiator")), pJSON("values", "List of numbers, one per step")},
		Run: func(c *Ctx) (any, error) {
			e, _, _, err := noteFXArg(c)
			if err != nil {
				return nil, err
			}
			k, _ := catalog.NoteEffect(e.Type)
			if len(k.Data) == 0 {
				return nil, Errf("invalid", "%s has no step pattern", strings.ToLower(k.Label)).WithParam("effect")
			}
			return e, setData(c, k, &e.Data)
		}})
}

func insertAt[T any](xs []T, i int, x T) []T {
	xs = append(xs, x)
	copy(xs[i+1:], xs[i:])
	xs[i] = x
	return xs
}

func removeAt[T any](xs []T, i int) []T { return append(xs[:i], xs[i+1:]...) }
