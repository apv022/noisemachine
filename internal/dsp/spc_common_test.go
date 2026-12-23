package dsp

import (
	"github.com/apv022/noisemachine/internal/vfft"
	"math"
	"math/rand"
	"testing"
	"time"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/catalog"
)

const spcFS = 48000.0

func spcKind(t testing.TB, typ string) *catalog.Kind {
	t.Helper()
	k, ok := catalog.Effect(typ)
	if !ok {
		t.Fatalf("no catalog entry for %q", typ)
	}
	return k
}

// spcMake builds an effect with catalog defaults plus overrides.
func spcMake(t testing.TB, typ string, over Params) Effect {
	t.Helper()
	e, err := NewEffect(typ, spcFS, 7)
	if err != nil {
		t.Fatal(err)
	}
	e.SetParams(spcParams(t, typ, over), 120)
	return e
}

func spcParams(t testing.TB, typ string, over Params) Params {
	k := spcKind(t, typ)
	p := Params(k.Defaults())
	for n, v := range over {
		q, ok := k.Param(n)
		if !ok {
			t.Fatalf("%s has no parameter %q", typ, n)
		}
		if err := q.Check(v); err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		p[n] = v
	}
	return p
}

// spcRun feeds blocks the way the engine does, with a running song position.
func spcRun(e Effect, l, r []float32, block int) {
	cu, _ := e.(ContextUser)
	for i := 0; i < len(l); i += block {
		j := min(i+block, len(l))
		if cu != nil {
			cu.SetContext(&Context{FS: spcFS, Tempo: 120, Beat: float64(i) / spcFS * 2, Playing: true, KeyRoot: 0, Scale: []int{0, 2, 4, 5, 7, 9, 11}})
		}
		e.Process(l[i:j], r[i:j])
	}
}

func spcSine(hz, amp float64, n int) []float32 {
	x := make([]float32, n)
	for i := range x {
		x[i] = float32(amp * math.Sin(2*math.Pi*hz*float64(i)/spcFS))
	}
	return x
}

func spcNoise(seed uint64, amp float64, n int) []float32 {
	rng := NewRand(seed)
	x := make([]float32, n)
	for i := range x {
		x[i] = float32(amp * rng.Bipolar())
	}
	return x
}

func spcRMS(x []float32) float64 {
	var s float64
	for _, v := range x {
		s += float64(v) * float64(v)
	}
	return math.Sqrt(s / float64(max(1, len(x))))
}

func spcDB(x float64) float64 { return 20 * math.Log10(x+1e-12) }

func spcCopy(x []float32) []float32 { return append([]float32(nil), x...) }

// spcAmpAt measures the amplitude of one frequency with a Hann window.
func spcAmpAt(x []float32, hz float64) float64 {
	var a, b float64
	n := float64(len(x))
	for i, v := range x {
		w := 1 - math.Cos(2*math.Pi*float64(i)/n)
		s, c := math.Sincos(2 * math.Pi * hz * float64(i) / spcFS)
		a += float64(v) * w * c
		b += float64(v) * w * s
	}
	return 2 * math.Hypot(a, b) / n
}

// spcPeakHz finds the strongest frequency between lo and hi.
func spcPeakHz(x []float32, lo, hi float64) float64 {
	n := 1
	for n*2 <= len(x) {
		n *= 2
	}
	f := newSpcFFT(n / 2)
	w := vfft.Hann(n)
	y := make([]float32, n)
	for i := range y {
		y[i] = x[i] * float32(w[i])
	}
	re, im := make([]float32, n/2+1), make([]float32, n/2+1)
	f.real(y, re, im)
	m := func(k int) float64 { return math.Log(math.Hypot(float64(re[k]), float64(im[k])) + 1e-12) }
	best, bk := math.Inf(-1), 1
	for k := max(1, int(lo*float64(n)/spcFS)); k <= min(n/2-1, int(hi*float64(n)/spcFS)+1); k++ {
		if v := m(k); v > best {
			best, bk = v, k
		}
	}
	a, b, c := m(bk-1), m(bk), m(bk+1)
	return (float64(bk) + 0.5*(a-c)/(a-2*b+c)) * spcFS / float64(n)
}

func spcCents(a, b float64) float64 { return 1200 * math.Log2(a/b) }

// spcFinite checks every sample and returns the peak.
func spcFinite(t testing.TB, what string, xs ...[]float32) float64 {
	t.Helper()
	pk := 0.0
	for _, x := range xs {
		for i, v := range x {
			a := math.Abs(float64(v))
			if math.IsNaN(a) || math.IsInf(a, 0) {
				t.Fatalf("%s: sample %d is %v", what, i, v)
			}
			pk = math.Max(pk, a)
		}
	}
	return pk
}

// spcMine lists the effect types defined by this area.
func spcMine() []string {
	var out []string
	for _, k := range catalog.Effects() {
		if spcOwned[k.Type] {
			out = append(out, k.Type)
		}
	}
	return out
}

var spcOwned = map[string]bool{}

func init() {
	for _, k := range catalog.SpaceEffectTypes() {
		spcOwned[k] = true
	}
}

// Random settings, random blocks and nasty inputs must stay finite and bounded.
func TestSpaceFuzz(t *testing.T) {
	impulse := make([]float32, 512)
	impulse[3] = 1
	impulse[200] = -0.7
	for _, typ := range spcMine() {
		t.Run(typ, func(t *testing.T) {
			k := spcKind(t, typ)
			rng := rand.New(rand.NewSource(int64(len(typ)) * 77))
			for round := 0; round < 14; round++ {
				fs := []float64{48000, 44100, 96000}[round%3]
				e, err := NewEffect(typ, fs, uint64(round+1))
				if err != nil {
					t.Fatal(err)
				}
				if round == 5 && len(k.Assets) > 0 {
					if u, ok := e.(AssetUser); ok && k.Assets[0] == "ir" {
						u.SetAssets(map[string]*audio.Buffer{"ir": {SampleRate: int(fs), Channels: [][]float32{impulse}}}, nil)
					}
				}
				if u, ok := e.(DataUser); ok && round == 6 {
					d := map[string][]float64{}
					for _, n := range k.Data {
						for i := 0; i < 16; i++ {
							d[n] = append(d[n], rng.Float64()*2-0.5)
						}
					}
					u.SetData(d)
				}
				p := Params(k.Defaults())
				set := func() {
					for _, q := range k.Params {
						v := q.Min + rng.Float64()*(q.Max-q.Min)
						switch rng.Intn(6) {
						case 0:
							v = q.Min
						case 1:
							v = q.Max
						case 2:
							v = q.Default
						}
						if q.Scale == "int" || q.Scale == "enum" || q.Scale == "bool" {
							v = math.Round(v)
						}
						p[q.Name] = v
					}
				}
				set()
				e.SetParams(p, 120)
				n := int(fs * 0.7)
				l, r := make([]float32, n), make([]float32, n)
				for i := range l {
					switch round % 4 {
					case 0:
						l[i], r[i] = float32(rng.Float64()*2-1), float32(rng.Float64()*2-1)
					case 1:
						if i%9000 == 10 {
							l[i], r[i] = 1, -1
						}
					case 2:
						v := float32(math.Sin(float64(i) * 2 * math.Pi * 110 / fs))
						l[i], r[i] = v, v*0.5
						if i > n/2 {
							l[i], r[i] = 0, 0
						}
					}
				}
				in := math.Max(spcFinite(t, "input", l), spcFinite(t, "input", r))
				cu, _ := e.(ContextUser)
				sl, sr := spcNoise(5, 0.5, 64), spcNoise(6, 0.5, 64)
				for i := 0; i < n; {
					j := min(n, i+1+rng.Intn(64))
					if cu != nil {
						c := &Context{FS: fs, Tempo: 60 + 140*rng.Float64(), Beat: float64(i) / fs * 2, Playing: round%5 != 0, KeyRoot: 3, Scale: []int{0, 2, 3, 5, 7, 8, 10}}
						if round%2 == 0 && k.Sidechain {
							c.SideL, c.SideR = sl[:j-i], sr[:j-i]
						}
						cu.SetContext(c)
					}
					if rng.Intn(160) == 0 {
						set()
						e.SetParams(p, 120)
					}
					e.Process(l[i:j], r[i:j])
					i = j
				}
				pk := spcFinite(t, typ, l, r)
				if limit := 24 * math.Max(in, 0.2); pk > limit {
					t.Errorf("round %d: peak %.1f from input %.1f with %v", round, pk, in, p)
				}
				if e.Tail() < 0 || math.IsNaN(e.Tail()) || e.Tail() > 60 {
					t.Errorf("tail %v", e.Tail())
				}
				if rp, ok := e.(Reporter); ok {
					for n, v := range rp.Report() {
						if math.IsNaN(v) || math.IsInf(v, 0) {
							t.Errorf("report %s = %v", n, v)
						}
					}
				}
			}
		})
	}
}

// Every effect must sit well inside one core. Heavy ones are listed.
func TestSpaceCPU(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	heavy := map[string]float64{}
	for _, typ := range spcMine() {
		e := spcMake(t, typ, nil)
		n := 48000
		l, r := spcNoise(1, 0.3, n), spcNoise(2, 0.3, n)
		for i := range l {
			g := float32(0.5 + 0.5*math.Sin(float64(i)/9000))
			l[i] = l[i]*0.2 + g*float32(0.4*math.Sin(float64(i)*0.03))
			r[i] *= g
		}
		spcRun(e, spcCopy(l), spcCopy(r), 64)
		best := math.Inf(1)
		for k := 0; k < 3; k++ {
			a, b := spcCopy(l), spcCopy(r)
			t0 := time.Now()
			spcRun(e, a, b, 64)
			best = math.Min(best, time.Since(t0).Seconds())
		}
		t.Logf("%-14s %5.2f%%", typ, best*100)
		lim := 6.0 // generous: the machine is shared
		if h := heavy[typ]; h > 0 {
			lim = h
		}
		if best*100 > lim {
			t.Errorf("%s uses %.1f%% of a core", typ, best*100)
		}
	}
}

// Switching settings while audio runs must not allocate in Process.
func TestSpaceProcessDoesNotAllocate(t *testing.T) {
	for _, typ := range spcMine() {
		e := spcMake(t, typ, nil)
		l, r := spcNoise(1, 0.3, 64), spcNoise(2, 0.3, 64)
		a, b := make([]float32, 64), make([]float32, 64)
		cu, _ := e.(ContextUser)
		ctx := &Context{FS: spcFS, Tempo: 120, Playing: true, Scale: []int{0, 4, 7}}
		if n := testing.AllocsPerRun(1500, func() {
			copy(a, l)
			copy(b, r)
			if cu != nil {
				ctx.Beat += 128 / spcFS
				cu.SetContext(ctx)
			}
			e.Process(a, b)
		}); n > 0 {
			t.Errorf("%s allocates %v times per block", typ, n)
		}
	}
}
