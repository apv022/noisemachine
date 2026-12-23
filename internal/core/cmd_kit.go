package core

import "github.com/apv022/noisemachine/internal/catalog"

func init() {
	var names []string
	for _, d := range catalog.DrumPieces {
		names = append(names, d.Name)
	}
	Register(&Command{Name: "drum.output", Summary: "Send one kit piece to a bus or return it to the kit", Mutates: true, UI: []string{"kit:output"}, Params: []Param{req(pID("track", "Studio drum kit track")), req(pEnum("part", "Piece", names...)), pID("bus", "Destination bus, omit to restore main output")}, Run: func(c *Ctx) (any, error) {
		t, err := track(c, "track")
		if err != nil {
			return nil, err
		}
		if t.Instrument == nil || t.Instrument.Type != "drumkit2" {
			return nil, Errf("invalid", "choose a studio drum kit")
		}
		part := c.Args.String("part")
		if !c.Args.Has("bus") {
			delete(t.Outputs, part)
			return t.Outputs, nil
		}
		b, err := track(c, "bus")
		if err != nil {
			return nil, err
		}
		if b.Kind != "bus" {
			return nil, Errf("invalid", "choose a bus")
		}
		if t.Outputs == nil {
			t.Outputs = map[string]string{}
		}
		t.Outputs[part] = b.ID
		return t.Outputs, nil
	}})
}
