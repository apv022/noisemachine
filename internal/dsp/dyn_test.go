package dsp

import (
	"fmt"
	"math"
	"math/cmplx"
	"strconv"
	"testing"

	"github.com/apv022/noisemachine/internal/catalog"
)

var dynTypes = []string{"parameq", "dyneq", "graphiceq", "tilteq", "passiveeq", "bassenhance", "matcheq", "comp2", "multicomp", "ott",
	"leveler", "gate", "transient", "ducker", "deesser", "truepeak", "maximizer", "clipper", "tube", "console", "exciter", "tape", "waveshaper", "imager"}

func dynFX(t testing.TB, typ string, p Params, data map[string][]float64) Effect {
	t.Helper()
	e, err := NewEffect(typ, 48000, 7)
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := e.(DataUser); ok && data != nil {
		d.SetData(data)
	}
	e.SetParams(p, 120)
	return e
}

// runFX processes in blocks of 64 with a context.
func runFX(e Effect, l, r, sl, sr []float32) {
	cu, _ := e.(ContextUser)
	for i := 0; i < len(l); i += 64 {
		j := min(i+64, len(l))
		if cu != nil {
			c := Context{FS: 48000, Tempo: 120, Beat: float64(i) / 24000, Playing: true}
			if sl != nil {
				c.SideL, c.SideR = sl[i:j], sr[i:j]
			}
			cu.SetContext(&c)
		}
		e.Process(l[i:j], r[i:j])
	}
}

func tone(n int, hz, amp float64) []float32 {
	x := make([]float32, n)
	for i := range x {
		x[i] = float32(amp * math.Sin(2*math.Pi*hz*float64(i)/48000))
	}
	return x
}

func clone32(x []float32) []float32 { return append([]float32(nil), x...) }

func noise32(n int, amp float64, seed uint64) []float32 {
	r := NewRand(seed)
	x := make([]float32, n)
	for i := range x {
		x[i] = float32(amp * r.Bipolar())
	}
	return x
}

// goertzel returns the complex amplitude at hz.
func binAt(x []float32, hz, fs float64) complex128 {
	var s complex128
	var w float64
	n := len(x)
	for i, v := range x {
		h := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n))
		s += complex(float64(v)*h, 0) * cmplx.Exp(complex(0, -2*math.Pi*hz*float64(i)/fs))
		w += h
	}
	return s * complex(2/w, 0)
}

func levelAt(x []float32, hz float64) float64 { return dbOf(cmplx.Abs(binAt(x, hz, 48000))) }

func rmsDB(x []float32) float64 {
	var s float64
	for _, v := range x {
		s += float64(v) * float64(v)
	}
	return 10 * math.Log10(s/float64(len(x))+1e-30)
}

func impulseDB(e Effect, hz float64, side bool) float64 {
	n := 48000
	l, r := make([]float32, n), make([]float32, n)
	l[0], r[0] = 0.5, 0.5
	if side {
		r[0] = -0.5
	}
	runFX(e, l, r, nil, nil)
	var s complex128
	for i, v := range l {
		s += complex(float64(v), 0) * cmplx.Exp(complex(0, -2*math.Pi*hz*float64(i)/48000))
	}
	return dbOf(cmplx.Abs(s) / 0.5)
}

func TestMatchedFiltersFollowAnalogue(t *testing.T) {
	const fs = 48000
	check := func(name string, a analog2, f0, tol float64) {
		var q Biquad
		q.matched(a, f0, fs)
		worst, at := 0.0, 0.0
		for f := 20.0; f < 20000; f *= 1.05 {
			want := 10 * math.Log10(a.mag2(f/f0))
			got := dbAbs(q.response(2 * math.Pi * f / fs))
			if want < -40 && got < -40 {
				continue
			}
			if d := math.Abs(got - want); d > worst {
				worst, at = d, f
			}
		}
		if worst > tol {
			t.Errorf("%s at %g Hz: off by %.2f dB at %.0f Hz", name, f0, worst, at)
		}
	}
	for _, f := range []float64{30, 200, 1000, 5000, 10000, 16000} {
		tol := 0.45
		if f > 8000 {
			tol = 1.5
		}
		for _, g := range []float64{-18, -6, 6, 18} {
			check(fmt.Sprint(g, " bell"), protoBell(g, 1), f, tol)
			check(fmt.Sprint(g, " narrow bell"), protoBell(g, 6), f, tol)
			check(fmt.Sprint(g, " low shelf"), protoLowShelf(g, 0.707), f, tol)
			if f < 12000 {
				check(fmt.Sprint(g, " high shelf"), protoHighShelf(g, 0.707), f, tol)
			}
			check("tilt", protoTilt(g/2), f, tol)
		}
		check("low cut", protoHP(0.707), f, tol)
		check("high cut", protoLP(0.707), f, 2.2)
	}
}

func TestEQResponseMatchesSound(t *testing.T) {
	cases := []struct {
		typ  string
		p    Params
		data map[string][]float64
	}{
		{"parameq", Params{"b1.on": 1, "b1.freq": 80, "b1.slope": 3, "b3.gain": -8, "b3.q": 3, "b5.gain": 6, "b6.type": 5, "b6.freq": 5000, "b7.gain": 5, "b8.on": 1, "b8.freq": 15000, "b8.slope": 5, "output": 2}, nil},
		{"parameq", Params{"b3.gain": 9, "b3.ch": 2, "b4.gain": -7, "b4.ch": 1}, nil},
		{"graphiceq", Params{"g2": 6, "g3": -4, "g6": 8, "g9": -9}, nil},
		{"graphiceq", Params{"bands": 1, "g2": 6, "g3": 6, "g4": 6, "g14": -9}, nil},
		{"tilteq", Params{"tilt": 4, "lowcut": 60, "highcut": 12000}, nil},
		{"passiveeq", Params{"lowBoost": 5, "lowCut": 5, "highBoost": 6, "highCut": 3}, nil},
		{"matcheq", nil, map[string][]float64{"curve": {3, 0, -3, 2, 5, -4}}},
		{"dyneq", Params{"b3.gain": 5, "b1.on": 1, "b1.gain": -6, "b3.threshold": 0, "b1.threshold": 0}, nil},
		{"eq", Params{"lowGain": 5, "midGain": -6, "highGain": 3, "lowcut": 50}, nil},
		{"filter", Params{"cutoff": 1500, "resonance": 0.5}, nil},
	}
	freqs := []float64{31.5, 63, 125, 400, 1000, 3000, 8000, 14000}
	for i, c := range cases {
		pts, err := EQResponse(c.typ, c.p, c.data, 48000, freqs)
		if err != nil {
			t.Fatal(err)
		}
		for k, f := range freqs {
			m := impulseDB(dynFX(t, c.typ, c.p, c.data), f, false)
			s := impulseDB(dynFX(t, c.typ, c.p, c.data), f, true)
			if math.Abs(m-pts[k].Mid) > 0.1 || math.Abs(s-pts[k].Side) > 0.1 {
				t.Errorf("case %d %s at %g Hz: sound %.2f/%.2f dB, curve %.2f/%.2f", i, c.typ, f, m, s, pts[k].Mid, pts[k].Side)
			}
		}
	}
}

func TestGraphicAndMatchCurvesHitTheirTargets(t *testing.T) {
	want := []float64{6, 6, 6, 0, -8, 5, 0, 12, -12, 3}
	p := Params{}
	for i, g := range want {
		p[catalogG(i)] = g
	}
	pts, _ := EQResponse("graphiceq", p, nil, 48000, catalog.GraphicBands10)
	for i := range want {
		if math.Abs(pts[i].Mid-want[i]) > 0.3 {
			t.Errorf("slider %d at %g dB gives %.2f", i+1, want[i], pts[i].Mid)
		}
	}
	curve := make([]float64, 31)
	for i := range curve {
		curve[i] = 5*math.Sin(float64(i)/4) + 2*math.Cos(float64(i))
	}
	pts, _ = EQResponse("matcheq", nil, map[string][]float64{"curve": curve}, 48000, catalog.MatchBands)
	for i := range curve[:30] {
		if math.Abs(pts[i].Mid-curve[i]) > 0.3 {
			t.Errorf("match band %g Hz: want %.2f got %.2f", catalog.MatchBands[i], curve[i], pts[i].Mid)
		}
	}
}

func catalogG(i int) string { return "g" + strconv.Itoa(i+1) }

// Effects at rest must not touch the sound.
func TestNeutralIsTransparent(t *testing.T) {
	in := noise32(24000, 0.3, 3)
	inR := noise32(24000, 0.3, 4)
	for typ, p := range map[string]Params{
		"parameq": nil, "graphiceq": nil, "tilteq": nil, "passiveeq": nil, "matcheq": nil, "imager": nil, "transient": nil,
		"dyneq": {"b3.threshold": 0}, "comp2": {"threshold": 0, "knee": 0}, "gate": {"threshold": -80, "range": 60},
		"truepeak": {"ceiling": 0}, "maximizer": {"ceiling": 0, "soft": 0}, "bassenhance": {"harmonics": 0},
		"ducker": {"depth": 0}, "exciter": {"amount": 0}, "leveler": {"maxGain": 0, "maxCut": 0},
	} {
		e := dynFX(t, typ, p, nil)
		l, r := clone32(in), clone32(inR)
		runFX(e, l, r, nil, nil)
		lat := 0
		if x, ok := e.(Latent); ok {
			lat = x.Latency()
		}
		var worst float64
		for i := 6000 + lat; i < len(l); i++ {
			worst = max(worst, math.Abs(float64(l[i]-in[i-lat])), math.Abs(float64(r[i]-inR[i-lat])))
		}
		if worst > 1e-4 {
			t.Errorf("%s changes the sound at neutral settings by %g", typ, worst)
		}
	}
}

// The reported latency is where the sound comes out.
func TestReportedLatency(t *testing.T) {
	for _, typ := range []string{"comp2", "gate", "truepeak", "maximizer", "clipper", "tube", "console", "exciter", "tape", "waveshaper"} {
		p := Params{"lookahead": 5, "wow": 0, "flutter": 0, "threshold": -10}
		if typ == "gate" {
			p["threshold"] = -80
		}
		e := dynFX(t, typ, p, nil)
		n := 16000
		x := noise32(n, 0.02, 9)
		// band-limit so filters do not move the peak
		var q Biquad
		q.SetRBJ("lp", 4000, 0.7, 0, 48000)
		for i := range x {
			x[i] = float32(q.Process(float64(x[i])))
		}
		l, r := clone32(x), clone32(x)
		runFX(e, l, r, nil, nil)
		best, at := -1.0, 0
		for d := 0; d < 1200; d++ {
			var s float64
			for i := 4000; i < 12000; i++ {
				s += float64(l[i+d]) * float64(x[i])
			}
			if s > best {
				best, at = s, d
			}
		}
		if want := e.(Latent).Latency(); at != want {
			t.Errorf("%s reports %d samples, sound arrives after %d", typ, want, at)
		}
	}
}

func TestFuzzDynamicsAndColour(t *testing.T) {
	for _, typ := range dynTypes {
		k, ok := catalog.Effect(typ)
		if !ok {
			t.Fatalf("%s not in the catalog", typ)
		}
		rng := NewRand(uint64(len(typ)) * 977)
		for round := 0; round < 24; round++ {
			for _, fs := range []float64{48000} {
				e, err := NewEffect(typ, fs, 3)
				if err != nil {
					t.Fatal(err)
				}
				roll := func(edge bool) Params {
					p := Params{}
					for _, q := range k.Params {
						v := q.Min + (q.Max-q.Min)*rng.Float()
						if q.Scale == "log" {
							v = q.Min * math.Pow(q.Max/q.Min, rng.Float())
						}
						if edge {
							v = q.Min
							if rng.Float() > 0.5 {
								v = q.Max
							}
						}
						if q.Scale == "int" || q.Scale == "bool" || q.Scale == "enum" {
							v = math.Round(v)
						}
						p[q.Name] = v
					}
					return p
				}
				if d, ok := e.(DataUser); ok {
					m := map[string][]float64{}
					for _, n := range k.Data {
						xs := make([]float64, 2+int(rng.Float()*50))
						for i := range xs {
							xs[i] = rng.Bipolar() * 3
						}
						m[n] = xs
					}
					d.SetData(m)
				}
				e.SetParams(roll(round%3 == 0), 120)
				cu, _ := e.(ContextUser)
				var peak float64
				for blk := 0; blk < 300; blk++ {
					n := 1 + int(rng.Next()%64)
					l, r := make([]float32, n), make([]float32, n)
					switch {
					case blk < 100:
						for i := range l {
							l[i], r[i] = float32(rng.Bipolar()), float32(rng.Bipolar())
						}
					case blk == 150:
						l[0], r[0] = 1, -1
					case blk > 200:
						for i := range l {
							l[i] = float32(4 * math.Sin(float64(blk*64+i)*0.01))
						}
					}
					if blk%37 == 0 { // automation
						e.SetParams(roll(blk%2 == 0), 90)
					}
					if cu != nil {
						c := Context{FS: fs, Tempo: 90, Beat: float64(blk) / 10, Playing: blk%50 != 0}
						if round%2 == 0 {
							c.SideL, c.SideR = r, l
						}
						cu.SetContext(&c)
					}
					e.Process(l, r)
					for i := range l {
						for _, v := range [2]float64{float64(l[i]), float64(r[i])} {
							if math.IsNaN(v) || math.IsInf(v, 0) {
								t.Fatalf("%s round %d block %d: %g", typ, round, blk, v)
							}
							peak = max(peak, math.Abs(v))
						}
					}
				}
				// eight +24 dB bands stack up, so the bound is wide for EQs
				if limit := map[bool]float64{true: 1e9, false: 1e4}[k.Group == "EQ and filter" || typ == "matcheq"]; peak > limit {
					t.Errorf("%s round %d: output reaches %g", typ, round, peak)
				}
				if x, ok := e.(Reporter); ok {
					for n, v := range x.Report() {
						if math.IsNaN(v) || math.IsInf(v, 0) {
							t.Errorf("%s reports %s = %g", typ, n, v)
						}
					}
				}
			}
		}
	}
}

func TestSilenceStaysSilentAndNothingAllocates(t *testing.T) {
	for _, typ := range dynTypes {
		k, _ := catalog.Effect(typ)
		e := dynFX(t, typ, Params(k.Defaults()), nil)
		l, r := noise32(64, 0.5, 1), noise32(64, 0.5, 2)
		sl, sr := clone32(l), clone32(r)
		c := Context{FS: 48000, Tempo: 120, Playing: true, SideL: sl, SideR: sr}
		if n := testing.AllocsPerRun(50, func() {
			if u, ok := e.(ContextUser); ok {
				u.SetContext(&c)
			}
			e.Process(l, r)
		}); n > 0 {
			t.Errorf("%s allocates %g times per block", typ, n)
		}
		p := Params(k.Defaults())
		x := 0.0
		if n := testing.AllocsPerRun(50, func() {
			x += 0.01
			q := k.Params[len(k.Params)-1]
			p[q.Name] = clamp(q.Default+x*(q.Max-q.Min)*0.01, q.Min, q.Max)
			e.SetParams(p, 120)
		}); n > 0 {
			t.Errorf("%s allocates %g times per parameter change", typ, n)
		}
		l, r = make([]float32, 96000), make([]float32, 96000)
		runFX(e, l, r, nil, nil)
		if d := rmsDB(l[90000:]); d > -110 {
			t.Errorf("%s hums at %.0f dB on silence", typ, d)
		}
	}
}

func BenchmarkDyn(b *testing.B) {
	for _, typ := range dynTypes {
		b.Run(typ, func(b *testing.B) {
			k, _ := catalog.Effect(typ)
			p := Params(k.Defaults())
			var data map[string][]float64
			switch typ {
			case "parameq":
				for i := 1; i <= 8; i++ {
					p["b"+string(rune('0'+i))+".gain"], p["b"+string(rune('0'+i))+".on"] = 3, 1
				}
			case "dyneq":
				for i := 1; i <= 4; i++ {
					p["b"+string(rune('0'+i))+".on"] = 1
				}
			case "graphiceq":
				p["bands"] = 1
				for i := 0; i < 15; i++ {
					p[catalogG(i)] = float64(i%5) - 2.5
				}
			case "matcheq":
				data = map[string][]float64{"curve": {5, -5, 3, 1, -2, 4}}
			}
			e := dynFX(b, typ, p, data)
			src := noise32(64, 0.3, 1)
			l, r := make([]float32, 64), make([]float32, 64)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				copy(l, src)
				copy(r, src)
				e.Process(l, r)
			}
			// percent of one core at 48 kHz
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/(64.0/48000*1e9)*100, "%core")
		})
	}
}

func TestFastMath(t *testing.T) {
	last := 0.0
	for x := -6.0; x < 6; x += 0.001 {
		if d := math.Abs(tanhF(x) - math.Tanh(x)); d > 0.002 {
			t.Fatalf("tanhF(%g) off by %g", x, d)
		}
		if y := tanhF(x); x > -6 && y < last-1e-12 {
			t.Fatalf("tanhF falls at %g", x)
		} else {
			last = y
		}
	}
	for db := -150.0; db < 60; db += 0.37 {
		g := math.Pow(10, db/20)
		if math.Abs(gainOf(db)/g-1) > 1e-7 || math.Abs(dbOf(g)-db) > 1e-6 {
			t.Fatalf("%g dB: gain %g want %g, back %g", db, gainOf(db), g, dbOf(g))
		}
	}
}
