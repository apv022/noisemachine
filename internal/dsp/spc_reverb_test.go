package dsp

import (
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/catalog"
)

// spcRT measures a 60 dB decay time from an impulse, optionally band-limited.
func spcRT(t testing.TB, e Effect, secs, band float64) float64 {
	t.Helper()
	n := int(secs * spcFS)
	l, r := make([]float32, n), make([]float32, n)
	l[0], r[0] = 1, 1
	spcRun(e, l, r, 64)
	spcFinite(t, "rt", l, r)
	if band > 0 {
		var a, b Biquad
		a.SetRBJ("lp", band*1.3, 0.7, 0, spcFS)
		b.SetRBJ("hp", band/1.3, 0.7, 0, spcFS)
		for i := range l {
			l[i] = float32(b.Process(a.Process(float64(l[i]))))
		}
	}
	return newSpcImpulse(l, l, spcFS).rt
}

func TestReverbDecayTimes(t *testing.T) {
	for _, c := range []struct {
		typ  string
		p    Params
		want float64
	}{
		{"hall", Params{"decay": 2, "lowMult": 1, "highMult": 1}, 2},
		{"hall", Params{"decay": 5, "lowMult": 1, "highMult": 1, "size": 50}, 5},
		{"room", Params{"decay": 0.8, "damping": 20000, "early": 0}, 0.8},
		{"plate", Params{"decay": 1.8, "damping": 20000}, 1.8},
		{"plate", Params{"decay": 4, "damping": 20000}, 4},
		{"freeze", Params{"decay": 6}, 6},
		{"spring", Params{"decay": 2.2}, 2.2},
	} {
		got := spcRT(t, spcMake(t, c.typ, c.p), c.want*1.3+0.5, 1000)
		t.Logf("%s %v: %.2f s", c.typ, c.p, got)
		if got < c.want*0.75 || got > c.want*1.3 {
			t.Errorf("%s %v decays in %.2f s, want about %.2f", c.typ, c.p, got, c.want)
		}
	}
	// frequency-dependent decay
	lo := spcRT(t, spcMake(t, "hall", Params{"decay": 2, "lowMult": 2, "highMult": 0.3}), 5, 120)
	hi := spcRT(t, spcMake(t, "hall", Params{"decay": 2, "lowMult": 2, "highMult": 0.3, "highcut": 20000}), 5, 10000)
	if lo < 3 || hi > 1.1 {
		t.Errorf("hall lows decay in %.2f s and highs in %.2f s, want about 4 and 0.6", lo, hi)
	}
}

func TestReverbLevelsAndStereo(t *testing.T) {
	for _, typ := range []string{"hall", "room", "plate", "earlyref", "spring", "shimmer", "gatedverb", "reverseverb", "freeze", "convolution"} {
		e := spcMake(t, typ, nil)
		n := int(4 * spcFS)
		l := spcNoise(3, 0.3, n)
		r := spcCopy(l)
		in := spcRMS(l)
		spcRun(e, l, r, 64)
		out := spcDB(spcRMS(l[n/2:]) / in)
		var c, a, b float64
		for i := n / 2; i < n; i++ {
			c += float64(l[i]) * float64(r[i])
			a += float64(l[i]) * float64(l[i])
			b += float64(r[i]) * float64(r[i])
		}
		corr := c / math.Sqrt(a*b)
		bal := 10 * math.Log10(a/b)
		t.Logf("%-12s level %5.1f dB  correlation %5.2f  balance %4.1f dB", typ, out, corr, bal)
		if out < -14 || out > 5 {
			t.Errorf("%s wet level is %.1f dB", typ, out)
		}
		if corr > 0.75 {
			t.Errorf("%s: a mono input stays almost mono (correlation %.2f)", typ, corr)
		}
		if math.Abs(bal) > 2 {
			t.Errorf("%s leans %.1f dB to one side", typ, bal)
		}
	}
}

func TestGatedReverbStops(t *testing.T) {
	e := spcMake(t, "gatedverb", Params{"hold": 200, "release": 20})
	n := int(spcFS)
	l, r := make([]float32, n), make([]float32, n)
	copy(l, spcNoise(1, 0.9, 480))
	copy(r, l)
	spcRun(e, l, r, 64)
	during := spcRMS(l[4800:9000])
	after := spcRMS(l[16000:20000])
	if spcDB(after/during) > -50 {
		t.Errorf("gate leaves %.1f dB after closing", spcDB(after/during))
	}
	// flat while open
	if d := spcDB(spcRMS(l[7500:9000]) / spcRMS(l[2400:4800])); d < -9 {
		t.Errorf("tail drops %.1f dB while the gate is open", d)
	}
}

func TestReverseReverbSwells(t *testing.T) {
	e := spcMake(t, "reverseverb", Params{"sync": 0, "time": 500})
	n := int(spcFS)
	l, r := make([]float32, n), make([]float32, n)
	l[0], r[0] = 1, 1
	spcRun(e, l, r, 64)
	prev := 0.0
	for i := 0; i < 4; i++ {
		v := spcRMS(l[i*6000 : (i+1)*6000])
		if v <= prev {
			t.Fatalf("part %d is not louder than the one before", i)
		}
		prev = v
	}
	if spcRMS(l[26000:]) > prev*0.01 {
		t.Error("reverse tail does not stop")
	}
}

func TestFreezeHolds(t *testing.T) {
	e := spcMake(t, "freeze", Params{"drift": 0})
	n := int(3 * spcFS)
	l, r := spcNoise(8, 0.3, n), spcNoise(9, 0.3, n)
	spcRun(e, l, r, 64)
	e.SetParams(spcParams(t, "freeze", Params{"drift": 0, "freeze": 1}), 120)
	n = int(22 * spcFS)
	l, r = spcSine(777, 0.4, n), spcSine(777, 0.4, n)
	clear(l[:24000])
	clear(r[:24000])
	spcRun(e, l, r, 64)
	a, b := spcRMS(l[2*48000:4*48000]), spcRMS(l[20*48000:])
	if d := spcDB(b / a); math.Abs(d) > 0.5 {
		t.Errorf("held level moved %.2f dB in 18 s", d)
	}
	if x := spcAmpAt(l[20*48000:], 777) / a; x > 0.05 {
		t.Errorf("new sound leaks into the frozen tail: %.3f", x)
	}
}

// spcBand is the RMS of a narrow band around hz.
func spcBand(x []float32, hz, q float64) float64 {
	var c SVF
	k := NewSVFCoef(hz, 1-1/(1.96*q), spcFS)
	y := make([]float32, len(x))
	for i, v := range x {
		y[i] = float32(c.Process(float64(v), k, 3) * k.k)
	}
	return spcRMS(y[len(y)/4:])
}

func TestShimmerClimbs(t *testing.T) {
	x := map[float64][]float32{}
	for _, amt := range []float64{0, 0.8} {
		e := spcMake(t, "shimmer", Params{"shimmer": amt, "modulation": 0})
		n := int(5 * spcFS)
		l, r := spcSine(440, 0.3, n), spcSine(440, 0.3, n)
		spcRun(e, l, r, 64)
		x[amt] = l[n/2:]
	}
	oct, dry := spcBand(x[0.8], 880, 12), spcBand(x[0], 880, 12)
	two := spcBand(x[0.8], 1760, 12)
	t.Logf("octave up %.1f dB, two octaves %.1f dB, without shimmer %.1f dB (440: %.1f)", spcDB(oct), spcDB(two), spcDB(dry), spcDB(spcBand(x[0.8], 440, 12)))
	if spcDB(oct/dry) < 12 || two < oct*0.05 {
		t.Error("tail does not climb")
	}
	// full shimmer and decay must not run away
	e := spcMake(t, "shimmer", Params{"shimmer": 1, "decay": 20, "size": 1})
	n := int(30 * spcFS)
	l, r := spcSine(220, 0.5, n), spcSine(220, 0.5, n)
	spcRun(e, l, r, 64)
	if pk := spcFinite(t, "shimmer", l, r); pk > 4 {
		t.Errorf("runs away to %.1f", pk)
	}
}

// The partitioned engine must equal direct convolution, with no latency.
func TestConvolutionMatchesDirect(t *testing.T) {
	for _, n := range []int{1, 50, 64, 65, 700, 1024, 3000, 8192, 13000, 30000} {
		h := [2][]float32{spcNoise(uint64(n), 1, n), spcNoise(uint64(n)+1, 1, n)}
		c := newSpcConvCore(n, func(ch, from int, d []float32) { copy(d, h[ch][from:]) })
		for !c.loadStep() {
		}
		// sparse input keeps the direct sum cheap
		N := 60000
		l, r := make([]float32, N), make([]float32, N)
		at := []int{0, 1, 63, 64, 511, 513, 4095, 4097, 9000, 20011, 40960}
		for i, k := range at {
			l[k], r[k] = float32(i)-3.5, 2-float32(i)
		}
		ol, or := make([]float32, N), make([]float32, N)
		rng := NewRand(9)
		for i := 0; i < N; {
			j := min(N, i+1+int(rng.Next()%64))
			c.process(l[i:j], r[i:j], ol[i:j], or[i:j])
			i = j
		}
		for i := 0; i < N; i++ {
			var wl, wr float64
			for _, k := range at {
				if i >= k && i-k < n {
					wl += float64(l[k]) * float64(h[0][i-k])
					wr += float64(r[k]) * float64(h[1][i-k])
				}
			}
			if math.Abs(wl-float64(ol[i])) > 2e-4 || math.Abs(wr-float64(or[i])) > 2e-4 {
				t.Fatalf("length %d sample %d: %g %g want %g %g", n, i, ol[i], or[i], wl, wr)
			}
		}
	}
}

func TestBuiltinImpulses(t *testing.T) {
	names, _ := spcKind(t, "convolution").Param("ir")
	if len(names.Options) != len(spcRooms) {
		t.Fatalf("catalog lists %d spaces, engine has %d", len(names.Options), len(spcRooms))
	}
	seen := map[int]bool{}
	for i := range spcRooms {
		im := spcBuiltinIR(i, spcFS)
		spcFinite(t, spcRooms[i].name, im.l, im.r)
		t.Logf("%-17s %6.2f s long, decay %5.2f s", spcRooms[i].name, float64(len(im.l))/spcFS, im.rt)
		if e := spcRMS(im.l); e == 0 {
			t.Errorf("%s is silent", spcRooms[i].name)
		}
		if want := spcRooms[i].rt[2]; want > 0.5 && spcRooms[i].special != "canyon" && (im.rt < want*0.6 || im.rt > want*1.6) {
			t.Errorf("%s decays in %.2f s, designed for %.2f", spcRooms[i].name, im.rt, want)
		}
		seen[len(im.l)] = true
	}
	if len(seen) < 12 {
		t.Error("spaces are not distinct")
	}
}

func TestConvolutionControls(t *testing.T) {
	run := func(p Params, u *audio.Buffer) []float32 {
		e := newSpcConvFX(spcFS)
		if u != nil {
			e.SetAssets(map[string]*audio.Buffer{"ir": u}, nil)
		}
		e.SetParams(spcParams(t, "convolution", p), 120)
		n := int(5 * spcFS)
		l, r := make([]float32, n), make([]float32, n)
		l[0], r[0] = 1, 1
		spcRun(e, l, r, 64)
		return l
	}
	// your own impulse comes back unchanged apart from the level match
	u := audio.NewBuffer(48000, 1, 3000)
	copy(u.Channels[0], spcNoise(4, 0.5, 3000))
	x := run(nil, u)
	g := float64(x[0]) / float64(u.Channels[0][0])
	for i, v := range u.Channels[0] {
		if math.Abs(float64(v)*g-float64(x[i])) > 1e-4 {
			t.Fatalf("sample %d differs: %g want %g", i, x[i], float64(v)*g)
		}
	}
	rt := func(p Params) float64 { x := run(p, nil); return newSpcImpulse(x, x, spcFS).rt }
	full, half := rt(nil), rt(Params{"decay": 0.5})
	if half > full*0.62 || half < full*0.35 {
		t.Errorf("decay 0.5 gives %.2f s from %.2f s", half, full)
	}
	short := run(Params{"length": 0.1}, nil)
	if e := spcRMS(short[48000:]); e > 1e-6 {
		t.Errorf("trimmed impulse still sounds after a second: %g", e)
	}
	pre := run(Params{"predelay": 100}, nil)
	if spcRMS(pre[:4700]) > 1e-6 || spcRMS(pre[4800:9600]) < 1e-4 {
		t.Error("pre-delay is not 100 ms")
	}
}

// Changing the space while sound runs must not click.
func TestConvolutionSwapIsSmooth(t *testing.T) {
	e := spcMake(t, "convolution", Params{"ir": 0})
	n := 48000
	l, r := spcSine(200, 0.4, n), spcSine(200, 0.4, n)
	spcRun(e, l[:n/2], r[:n/2], 64)
	e.SetParams(spcParams(t, "convolution", Params{"ir": 1, "decay": 0.5}), 120)
	spcRun(e, l[n/2:], r[n/2:], 64)
	worst := 0.0
	for i := 4000; i < n; i++ {
		worst = math.Max(worst, math.Abs(float64(l[i]-l[i-1])))
	}
	if limit := 2 * math.Pi * 200 / spcFS * 1.6; worst > limit {
		t.Errorf("step of %.3f, a clean tone moves %.3f at most", worst, limit)
	}
}

var _ = catalog.Effects

func BenchmarkSpaceFX(b *testing.B) {
	for _, typ := range spcMine() {
		b.Run(typ, func(b *testing.B) {
			e := spcMake(b, typ, nil)
			l, r := spcNoise(1, 0.3, 4800), spcNoise(2, 0.3, 4800)
			x, y := make([]float32, 4800), make([]float32, 4800)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				copy(x, l)
				copy(y, r)
				spcRun(e, x, y, 64)
			}
			b.ReportMetric(float64(b.Elapsed().Seconds())/float64(b.N)/0.1*100, "%core")
		})
	}
}
