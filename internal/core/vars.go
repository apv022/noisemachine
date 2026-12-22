package core

import "github.com/apv022/noisemachine/internal/catalog"

// instTypes lists every registered instrument, original ones first.
var instTypes = func() []string {
	out := []string{"drums", "keys", "bass", "lead", "pad", "sampler"}
	for _, k := range catalog.Instruments() {
		if !hasString(out, k.Type) {
			out = append(out, k.Type)
		}
	}
	return out
}()
