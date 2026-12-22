package catalog

import "sort"

// ChainStep is one effect of a chain. Params left out keep their defaults.
// Mix 0 means the effect's usual mix.
type ChainStep struct {
	Type   string             `json:"type"`
	Mix    float64            `json:"mix,omitempty"`
	Params map[string]float64 `json:"params,omitempty"`
}

// ChainUses are the kinds of track a chain is made for.
var ChainUses = []string{"vocal", "drums", "bass", "guitar", "keys", "bus", "master"}

// Chain is a named series of effects.
type Chain struct {
	Name  string      `json:"name"`
	Label string      `json:"label"`
	Desc  string      `json:"desc,omitempty"`
	Use   string      `json:"use"` // see ChainUses
	Tags  []string    `json:"tags,omitempty"`
	Steps []ChainStep `json:"steps"`
}

var chains = map[string]*Chain{}

// AddChain registers a built-in chain.
func AddChain(c *Chain) {
	if _, dup := chains[c.Name]; dup {
		panic("catalog: duplicate chain " + c.Name)
	}
	chains[c.Name] = c
}

// Chains returns every built-in chain sorted by name.
func Chains() []*Chain {
	out := make([]*Chain, 0, len(chains))
	for _, c := range chains {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// GetChain finds a built-in chain.
func GetChain(name string) (*Chain, bool) { c, ok := chains[name]; return c, ok }
