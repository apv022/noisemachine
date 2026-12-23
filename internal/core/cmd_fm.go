package core

import (
	"fmt"
	"os"

	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	Register(&Command{Name: "fm.import", Summary: "Import DX7 .syx voices as editable FM synth presets", Mutates: true, UI: []string{"library:fm"}, Params: []Param{req(pPath("path", "Single voice or bank file"))}, Run: func(c *Ctx) (any, error) {
		file, err := resolveInput(c, c.Args.String("path"), 65536, ".syx")
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		voices, err := dsp.ParseFMBank(data)
		if err != nil {
			return nil, Errf("invalid", "%v", err)
		}
		if len(voices) > 128 {
			return nil, Errf("invalid", "import at most 128 programs")
		}
		kind, _ := catalog.Instrument("fm6")
		used := map[string]bool{}
		for _, u := range c.P.UserPresets {
			used[u.Name] = true
		}
		var names []string
		for i, v := range voices {
			base := fmt.Sprintf("user/fm6/%02d-%s", i+1, fileSlug(v.Name))
			name := base
			for j := 2; used[name]; j++ {
				name = fmt.Sprintf("%s-%d", base, j)
			}
			used[name] = true
			params := kind.Defaults()
			for k, x := range v.Params {
				q, ok := kind.Param(k)
				if !ok || q.Check(x) != nil {
					return nil, Errf("invalid", "invalid value for %s on voice %d", k, i+1)
				}
				params[k] = x
			}
			c.P.UserPresets = append(c.P.UserPresets, &model.UserPreset{Name: name, Kind: "fm6", Params: params})
			names = append(names, name)
		}
		return names, nil
	}})
}
