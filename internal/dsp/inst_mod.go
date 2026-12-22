package dsp

import (
	"math"
	"strconv"
	"strings"
)

// Modulation sources, in the order of catalog.ModSources.
const (
	srcLFO1  = 0
	srcEnv1  = 4
	srcMSEG1 = 7
	srcStep1 = 9
	srcVel   = 11
	srcRel   = 12
	srcKey   = 13
	srcWheel = 14
	srcBend  = 15
	srcPress = 16
	srcTimb  = 17
	srcRand  = 18
	srcAlt   = 19
	srcMacro = 20
	srcCount = 28
	srcCC    = 100 // + controller number
)

type modRoute struct {
	src, via, dst int
	amt           float64
}

type modTarget struct {
	slot          int
	log, whole    bool
	min, max, sum float64
}

// modMatrix applies routes to a copy of the parameters.
type modMatrix struct {
	routes  []modRoute
	targets []modTarget
}

func modSource(name string, names []string) int {
	for i, n := range names {
		if n == name {
			return i
		}
	}
	if strings.HasPrefix(name, "cc") {
		if n, err := strconv.Atoi(name[2:]); err == nil && n >= 0 && n < 128 {
			return srcCC + n
		}
	}
	return -1
}

func buildMatrix(b *instParams, in []ModRoute, names []string) modMatrix {
	var m modMatrix
	at := map[int]int{}
	for _, r := range in {
		src := modSource(r.Source, names)
		slot, ok := b.idx[r.Target]
		if src < 0 || !ok || r.Amount == 0 {
			continue
		}
		via := -1
		if r.Via != "" {
			if via = modSource(r.Via, names); via < 0 {
				continue
			}
		}
		t, seen := at[slot]
		if !seen {
			q := b.kind.Params[slot]
			t = len(m.targets)
			at[slot] = t
			m.targets = append(m.targets, modTarget{slot: slot, log: q.Scale == "log", whole: q.Scale == "int" || q.Scale == "enum" || q.Scale == "bool", min: q.Min, max: q.Max})
		}
		amt := r.Amount
		if mt := m.targets[t]; mt.log {
			amt *= math.Log2(mt.max / mt.min)
		} else {
			amt *= mt.max - mt.min
		}
		m.routes = append(m.routes, modRoute{src: src, via: via, dst: t, amt: amt})
	}
	return m
}

func (m *modMatrix) apply(v []float64, src *[srcCount]float64, cc *[128]float64) {
	if len(m.routes) == 0 {
		return
	}
	for i := range m.targets {
		m.targets[i].sum = 0
	}
	read := func(i int) float64 {
		if i >= srcCC {
			return cc[i-srcCC]
		}
		return src[i]
	}
	for i := range m.routes {
		r := &m.routes[i]
		x := read(r.src) * r.amt
		if r.via >= 0 {
			x *= read(r.via)
		}
		m.targets[r.dst].sum += x
	}
	for i := range m.targets {
		t := &m.targets[i]
		x := v[t.slot]
		if t.log {
			x *= fexp2(t.sum)
		} else {
			x += t.sum
		}
		if t.whole {
			x = math.Round(x)
		}
		v[t.slot] = clamp(x, t.min, t.max)
	}
}

func hashBi(seed uint64, k int64) float64 {
	h := Hash(seed, uint64(k))
	h ^= h >> 29
	return float64(h>>11)/(1<<52) - 1
}

// lfoAt is the value of an LFO at absolute phase x (cycles). Random shapes are
// a pure function of the cycle number, so free-running LFOs agree everywhere.
func lfoAt(shape int, x, skew float64, seed uint64) float64 {
	n := math.Floor(x)
	p := x - n
	if skew != 0 {
		k := 0.5 + 0.49*skew
		if p < k {
			p = 0.5 * p / k
		} else {
			p = 0.5 + 0.5*(p-k)/(1-k)
		}
	}
	switch shape {
	case 0:
		return fsin(p)
	case 1:
		p = frac(p + 0.25)
		return 1 - 4*math.Abs(p-0.5)
	case 2:
		return 2*p - 1
	case 3:
		return 1 - 2*p
	case 4:
		if p < 0.5 {
			return 1
		}
		return -1
	case 5:
		return hashBi(seed, int64(n))
	case 6:
		a, b := hashBi(seed, int64(n)), hashBi(seed, int64(n)+1)
		return a + (b-a)*p*p*(3-2*p)
	}
	return 0
}

// msegAt reads a drawn envelope of x, y, curve triples at x in 0-1.
func msegAt(d []float64, x float64) float64 {
	n := len(d) / 3
	if n == 0 {
		return 0
	}
	if x <= d[0] {
		return d[1]
	}
	for i := 1; i < n; i++ {
		b := d[3*i:]
		if x < b[0] {
			a := d[3*i-3:]
			return a[1] + (b[1]-a[1])*curveShape((x-a[0])/(b[0]-a[0]), a[2])
		}
	}
	return d[3*n-2]
}

func stepAt(d []float64, x, smooth float64, once bool) float64 {
	n := len(d)
	if n == 0 {
		return 0
	}
	k := int64(math.Floor(x))
	t := x - float64(k)
	at := func(k int64) float64 {
		if once && k >= int64(n) {
			return d[n-1]
		}
		return d[((k%int64(n))+int64(n))%int64(n)]
	}
	a := at(k)
	if smooth > 0 && t > 1-smooth {
		a += (at(k+1) - a) * (t - 1 + smooth) / smooth
	}
	return a
}

// cleanMSEG sorts out bad drawn data: x ascending 0-1, y and curve in -1..1.
func cleanMSEG(d []float64) []float64 {
	var out []float64
	last := -1.0
	for i := 0; i+2 < len(d) && len(out) < 3*256; i += 3 {
		x := clamp(d[i], 0, 1)
		if x <= last {
			continue
		}
		last = x
		out = append(out, x, clamp(d[i+1], -1, 1), clamp(d[i+2], -1, 1))
	}
	return out
}

func cleanSteps(d []float64) []float64 {
	if len(d) > 64 {
		d = d[:64]
	}
	out := make([]float64, len(d))
	for i, x := range d {
		out[i] = clamp(x, -1, 1)
	}
	return out
}
