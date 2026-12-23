package core

import (
	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/samplebank"
	"os"
	"path"
)

func init() {
	Register(&Command{Name: "sampler.import", Summary: "Create a sampler from zipped SFZ, Hydrogen kit or first SF2 instrument", Mutates: true, UI: []string{"library:bank"}, Params: []Param{req(pPath("path", "A .zip, .h2drumkit or .sf2 file"))}, Run: func(c *Ctx) (any, error) {
		file, err := resolveInput(c, c.Args.String("path"), samplebank.MaxBytes, ".zip", ".h2drumkit", ".sf2")
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		b, err := samplebank.Parse(data)
		if err != nil {
			return nil, Errf("invalid", "%v", err)
		}
		if b.Name == "" {
			b.Name = "Imported sampler"
		}
		ids := map[string]string{}
		for _, z := range b.Zones {
			if ids[z.Asset] == "" {
				res, err := c.Store().ImportAudio(c.P, b.Files[z.Asset], path.Base(z.Asset), "imported", b.License)
				if err != nil {
					return nil, Errf("invalid_audio", "%s: %v", z.Asset, err)
				}
				ids[z.Asset] = res.Asset.ID
			}
			z.Asset = ids[z.Asset]
		}
		c.Warn("Imported sample regions only. Check the source licence before sharing. Unsupported effects and modulation are omitted.")
		return sampleTrack(c.P, b.Name, b.Zones), nil
	}})
	Register(&Command{Name: "sampler.slice", Summary: "Map equal slices of an asset onto consecutive sampler keys", Mutates: true, UI: []string{"library:slice"}, Params: []Param{req(pID("asset", "Audio asset")), def(pInt("count", "Number of slices", 2, 128), 16.0), def(pPitch("root", "First slice"), 36.0)}, Run: func(c *Ctx) (any, error) {
		a := c.P.Asset(c.Args.String("asset"))
		n, key := c.Args.Int("count"), c.Args.Int("root")
		if a == nil || a.Frames < n || n+key > 128 {
			return nil, Errf("invalid", "check audio asset, slice length and key range")
		}
		zones := make([]*model.Zone, n)
		for i := range zones {
			zones[i] = &model.Zone{Asset: a.ID, Root: key + i, Low: key + i, High: key + i, Start: float64(i) * a.Duration / float64(n), End: float64(i+1) * a.Duration / float64(n), OneShot: true, Choke: 1}
		}
		return sampleTrack(c.P, "Slices", zones), nil
	}})
}
func sampleTrack(p *model.Project, name string, zones []*model.Zone) *model.Track {
	k, _ := catalog.Instrument("sampler")
	in := &model.Instrument{Type: "sampler", ReverseFromEnd: true, Preset: "sampler/basic", Params: k.Defaults(), Zones: zones}
	for _, z := range zones {
		z.ID = p.NewID("z")
		if z.LoopEnd > 0 {
			in.Params["loop"] = 1
		}
	}
	t := &model.Track{ID: p.NewID("t"), Kind: "instrument", Name: name, Output: "master", Instrument: in, Color: nextColor(p), Clips: []*model.Clip{}, Automation: []*model.Lane{}, Inserts: []*model.Effect{}, Sends: []*model.Send{}}
	p.Tracks = append(p.Tracks, t)
	return t
}
