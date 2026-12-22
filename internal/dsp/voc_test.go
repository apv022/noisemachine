package dsp

import (
	"context"
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/model"
)

func vocParams(typ string, over map[string]float64) Params {
	k, _ := catalog.Effect(typ)
	p := Params(k.Defaults())
	for n, v := range over {
		if _, ok := k.Param(n); !ok {
			panic("no param " + n)
		}
		p[n] = v
	}
	return p
}

// vocRun processes a buffer in mixed block sizes and trims the latency.
func vocRun(fx Effect, p Params, ctx *Context, b *audio.Buffer) *audio.Buffer {
	fx.SetParams(p, 120)
	lat := 0
	if x, ok := fx.(Latent); ok {
		lat = x.Latency()
	}
	s := b.Stereo()
	n := s.Frames()
	l, r := make([]float32, n+lat), make([]float32, n+lat)
	copy(l, s.Channels[0])
	copy(r, s.Channels[1])
	sizes := []int{64, 64, 17, 64, 1, 33, 64}
	for i, k := 0, 0; i < n+lat; k++ {
		e := min(n+lat, i+sizes[k%len(sizes)])
		if cu, ok := fx.(ContextUser); ok && ctx != nil {
			c := *ctx
			if ctx.SideL != nil {
				c.SideL, c.SideR = make([]float32, e-i), make([]float32, e-i)
				if i < len(ctx.SideL) {
					copy(c.SideL, ctx.SideL[i:min(e, len(ctx.SideL))])
					copy(c.SideR, ctx.SideR[i:min(e, len(ctx.SideR))])
				}
			}
			cu.SetContext(&c)
		}
		fx.SetParams(p, 120)
		fx.Process(l[i:e], r[i:e])
		i = e
	}
	return &audio.Buffer{SampleRate: b.SampleRate, Channels: [][]float32{l[lat:], r[lat:]}}
}

func trackOf(t *testing.T, b *audio.Buffer) *analysis.PitchTrack {
	t.Helper()
	pt, err := analysis.TrackPitch(context.Background(), b, analysis.TrackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return pt
}

func TestVoiceScalesMatchModel(t *testing.T) {
	if len(vocScales) != len(catalog.VoiceScales) || len(vocScales) != len(model.Scales) {
		t.Fatal("scale lists differ in length")
	}
	for i, n := range catalog.VoiceScales {
		m := model.Scales[n]
		if len(m) != len(vocScales[i]) {
			t.Fatalf("%s differs", n)
		}
		for j := range m {
			if m[j] != vocScales[i][j] {
				t.Fatalf("%s differs", n)
			}
		}
	}
	if len(vocRanges) != len(catalog.VoiceRanges) || len(vocFast) != len(vocRanges) {
		t.Fatal("voice range lists differ")
	}
}

var cMajor = &Context{FS: 48000, Tempo: 120, KeyRoot: 0, Scale: []int{0, 2, 4, 5, 7, 9, 11}}

func TestAutotuneHardSnap(t *testing.T) {
	notes := []analysis.SungNote{
		{Start: 0.3, Dur: 0.8, Pitch: 57.35, Vowel: 'a', Vibrato: 30, Cons: 0.12, Drift: 30},
		{Start: 1.3, Dur: 0.6, Pitch: 59.7, Vowel: 'e'},
		{Start: 2.1, Dur: 0.8, Pitch: 64.25, Vowel: 'o', Vibrato: 20, Cons: 0.1},
		{Start: 3.1, Dur: 0.8, Pitch: 66.8, Vowel: 'i'},
		{Start: 4.1, Dur: 0.7, Pitch: 48.3, Vowel: 'u'},
	}
	want := []float64{57, 60, 64, 67, 48}
	b := analysis.Sing(48000, 5, 0.01, 5, notes)
	for _, fast := range []float64{0, 1} {
		fx := NewAutotune(48000)
		out := vocRun(fx, vocParams("autotune", map[string]float64{"speed": 0, "fast": fast}), cMajor, b)
		t.Logf("fast %g: latency %d frames (%.1f ms)", fast, fx.Latency(), float64(fx.Latency())/48)
		pt := trackOf(t, out)
		for i, n := range notes {
			var sum, cnt, dev float64
			for s := n.Start + 0.12; s < n.Start+n.Dur-0.08; s += 0.005 {
				m := pt.At(s)
				if m == 0 {
					t.Fatalf("note %d lost its pitch at %.2f", i, s)
				}
				sum += m
				cnt++
				dev = math.Max(dev, math.Abs(m-want[i]))
			}
			t.Logf("  note %d mean %+.1f cents, worst %.1f", i, 100*(sum/cnt-want[i]), dev*100)
			if e := math.Abs(sum/cnt-want[i]) * 100; e > 5 || dev > 0.12 {
				t.Errorf("fast %g note %d: mean %.1f cents off, worst %.0f", fast, i, e, dev*100)
			}
		}
		// consonants and silence are an exact copy
		for _, span := range [][2]float64{{0, 0.27}, {1.98, 2.08}} {
			for i := int(span[0] * 48000); i < int(span[1]*48000); i++ {
				if math.Abs(float64(out.Channels[0][i]-b.Channels[0][i])) > 1e-6 {
					t.Fatalf("unvoiced sample %d changed", i)
				}
			}
		}
	}
}

func TestAutotuneTransparentWhenIdle(t *testing.T) {
	b := analysis.Sing(48000, 2, 0.01, 5, []analysis.SungNote{{Start: 0.2, Dur: 1.5, Pitch: 58.4, Vibrato: 60, Vowel: 'a', Cons: 0.1}})
	out := vocRun(NewAutotune(48000), vocParams("autotune", map[string]float64{"amount": 0}), cMajor, b)
	if db := nullDB(b, out, 0, 1.95); db > -100 {
		t.Fatalf("idle autotune leaves %.1f dB of difference", db)
	}
}

func nullDB(a, b *audio.Buffer, from, to float64) float64 {
	var d, s float64
	for i := int(from * float64(a.SampleRate)); i < int(to*float64(a.SampleRate)); i++ {
		x, y := float64(a.Channels[0][i]), float64(b.Channels[0][i])
		d += (x - y) * (x - y)
		s += x * x
	}
	return 10 * math.Log10(d/s+1e-20)
}

func TestAutotuneKeepsVibratoWhenSlow(t *testing.T) {
	b := analysis.Sing(48000, 3, 0.005, 5, []analysis.SungNote{{Start: 0.2, Dur: 2.6, Pitch: 60.3, Vibrato: 50, Vowel: 'a'}})
	depth := func(speed float64) (d, mean float64) {
		pt := trackOf(t, vocRun(NewAutotune(48000), vocParams("autotune", map[string]float64{"speed": speed}), cMajor, b))
		lo, hi := 200.0, 0.0
		var s, c float64
		for x := 1.2; x < 2.6; x += 0.005 {
			m := pt.At(x)
			lo, hi = math.Min(lo, m), math.Max(hi, m)
			s += m
			c++
		}
		return (hi - lo) * 50, s / c
	}
	d0, m0 := depth(0)
	d1, m1 := depth(300)
	t.Logf("vibrato ±%.0f cents at speed 0, ±%.0f at 300; means %.2f %.2f", d0, d1, m0, m1)
	if d0 > 10 || d1 < 38 || math.Abs(m0-60) > 0.05 || math.Abs(m1-60) > 0.08 {
		t.Fatal("retune speed does not separate vibrato from intonation")
	}
}

// harmonicity is the share of energy that sits on multiples of hz.
func harmonicity(x []float32, fs, hz float64) float64 {
	n := int(math.Round(8 * fs / hz))
	period := fs / hz
	var on, tot float64
	at := func(p float64) float64 {
		i := int(p)
		f := p - float64(i)
		return float64(x[i])*(1-f) + float64(x[i+1])*f
	}
	for i := 0; i+n+int(period)+2 < len(x); i++ {
		a, b := float64(x[i]), at(float64(i)+period)
		on += (a - b) * (a - b)
		tot += a*a + b*b
	}
	return 10 * math.Log10(on/tot+1e-20)
}

func TestAutotunePeriodicityAndFormants(t *testing.T) {
	// breathless steady vowel: whatever is not periodic after tuning is artefact
	b := analysis.Sing(48000, 1.6, 0, 9, []analysis.SungNote{{Start: 0.1, Dur: 1.4, Pitch: 57.4, Vowel: 'a'}})
	out := vocRun(NewAutotune(48000), vocParams("autotune", map[string]float64{"speed": 0}), cMajor, b)
	hz := MidiHz(57)
	h := harmonicity(out.Channels[0][24000:60000], 48000, hz)
	hin := harmonicity(b.Channels[0][24000:60000], 48000, MidiHz(57.4))
	t.Logf("non-periodic part: in %.1f dB, out %.1f dB", hin, h)
	if h > -28 {
		t.Fatal("tuned vowel is not clean")
	}
	// formant shift moves the spectral centre, pitch stays
	up := vocRun(NewAutotune(48000), vocParams("autotune", map[string]float64{"speed": 0, "formant": 5}), cMajor, b)
	c0, c1 := centroid(out.Channels[0][24000:60000]), centroid(up.Channels[0][24000:60000])
	p := trackOf(t, up).At(0.8)
	t.Logf("spectral centre %.0f to %.0f Hz, pitch %.2f", c0, c1, p)
	if c1 < c0*1.18 || math.Abs(p-57) > 0.06 {
		t.Fatal("throat shift wrong")
	}
	// transposing keeps the spectral centre far closer than resampling would
	tr := vocRun(NewAutotune(48000), vocParams("autotune", map[string]float64{"speed": 0, "transpose": 7}), cMajor, b)
	c2, p2 := centroid(tr.Channels[0][24000:60000]), trackOf(t, tr).At(0.8)
	t.Logf("up a fifth: centre %.0f Hz, pitch %.2f", c2, p2)
	if math.Abs(p2-64) > 0.06 || c2 > c0*1.25 {
		t.Fatal("transpose moved the formants")
	}
}

func centroid(x []float32) float64 {
	var num, den float64
	// second moment through the first difference: cheap and window free
	for i := 1; i < len(x); i++ {
		d := float64(x[i] - x[i-1])
		num += d * d
		den += float64(x[i]) * float64(x[i])
	}
	return math.Sqrt(num/den) * 48000 / (2 * math.Pi)
}

func TestAutotuneFollowsKeyInput(t *testing.T) {
	b := analysis.Sing(48000, 2.2, 0.01, 5, []analysis.SungNote{{Start: 0.2, Dur: 1.8, Pitch: 60, Vowel: 'a'}})
	side := make([]float32, b.Frames())
	for i := range side {
		f := MidiHz(74) // D, an octave up
		if i > 52800 {
			f = MidiHz(64)
		}
		side[i] = float32(0.3 * math.Sin(2*math.Pi*f*float64(i)/48000))
	}
	c := *cMajor
	c.SideL, c.SideR = side, side
	pt := trackOf(t, vocRun(NewAutotune(48000), vocParams("autotune", map[string]float64{"speed": 0, "follow": 1}), &c, b))
	if a, e := pt.At(0.8), pt.At(1.7); math.Abs(a-62) > 0.08 || math.Abs(e-64) > 0.08 {
		t.Fatalf("sang %.2f then %.2f, want 62 then 64", a, e)
	}
}

func benchVoc(b *testing.B, typ string, over map[string]float64) {
	x := analysis.Sing(48000, 1, 0.01, 3, []analysis.SungNote{{Dur: 1, Pitch: 57.3, Vowel: 'a', Vibrato: 30}}).Channels[0]
	fx, err := NewEffect(typ, 48000, 1)
	if err != nil {
		b.Fatal(err)
	}
	p := vocParams(typ, over)
	l, r := make([]float32, 64), make([]float32, 64)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for k := 0; k+64 <= len(x); k += 64 {
			copy(l, x[k:])
			copy(r, x[k:])
			fx.SetParams(p, 120)
			fx.Process(l, r)
		}
	}
	b.ReportMetric(float64(b.Elapsed().Milliseconds())/float64(b.N)/10, "%core")
}

func BenchmarkAutotune(b *testing.B) { benchVoc(b, "autotune", map[string]float64{"speed": 0}) }

func TestHarmoniserSingsInKey(t *testing.T) {
	b := analysis.Sing(48000, 3, 0.01, 5, []analysis.SungNote{{Start: 0.2, Dur: 1.2, Pitch: 60.1, Vowel: 'a', Cons: 0.1}, {Start: 1.5, Dur: 1.2, Pitch: 62, Vowel: 'o'}})
	p := vocParams("harmoniser", map[string]float64{"dry": -70, "v2.step": 0, "humanise": 0, "tune": 1, "v1.pan": 0})
	fx, _ := NewEffect("harmoniser", 48000, 1)
	pt := trackOf(t, vocRun(fx, p, cMajor, b))
	// a third above C is E (4), above D is F (3)
	if a, e := pt.At(0.8), pt.At(2.1); math.Abs(a-64) > 0.06 || math.Abs(e-65) > 0.06 {
		t.Fatalf("harmony sang %.2f and %.2f, want 64 and 65", a, e)
	}
	// no parts: the lead passes untouched
	fx, _ = NewEffect("harmoniser", 48000, 1)
	out := vocRun(fx, vocParams("harmoniser", map[string]float64{"v1.step": 0, "v2.step": 0}), cMajor, b)
	if db := nullDB(b, out, 0, 2.9); db > -120 {
		t.Fatalf("lead changed: %.1f dB", db)
	}
}

func BenchmarkHarmoniser(b *testing.B) { benchVoc(b, "harmoniser", nil) }

// vocFuzz feeds hostile input at random settings to every effect of this area.
func TestVoiceEffectsFuzz(t *testing.T) {
	for _, typ := range []string{"autotune", "harmoniser", "denoise", "voicedenoise", "dereverb", "dehum", "declick", "debreath", "deplosive"} {
		k, _ := catalog.Effect(typ)
		for seed := uint64(1); seed <= 12; seed++ {
			r := NewRand(seed * 7919)
			fs := []float64{44100, 48000, 96000}[seed%3]
			fx, err := NewEffect(typ, fs, seed)
			if err != nil {
				t.Fatal(err)
			}
			p := Params{}
			roll := func() {
				for _, q := range k.Params {
					v := q.Min + r.Float()*(q.Max-q.Min)
					if q.Scale == "log" {
						v = q.Min * math.Pow(q.Max/q.Min, r.Float())
					}
					if q.Scale == "int" || q.Scale == "bool" || q.Scale == "enum" {
						v = math.Round(v)
					}
					p[q.Name] = v
				}
			}
			roll()
			fx.SetParams(p, 120)
			l, rr := make([]float32, 64), make([]float32, 64)
			ph := 0.0
			for b := 0; b < 1500; b++ {
				if b%250 == 249 {
					roll()
				}
				fx.SetParams(p, 120)
				n := 1 + int(r.Next()%64)
				for i := 0; i < n; i++ {
					ph += 180 / fs * (1 + 0.3*math.Sin(float64(b)/40))
					switch (b / 100) % 5 {
					case 0:
						l[i], rr[i] = float32(r.Bipolar()), float32(r.Bipolar())
					case 1:
						l[i], rr[i] = 0, 0
					case 2:
						l[i], rr[i] = 0, 0
						if i == 0 {
							l[i], rr[i] = 1, -1
						}
					default:
						v := float32(2*(ph-math.Floor(ph)) - 1)
						l[i], rr[i] = v, v
					}
				}
				if cu, ok := fx.(ContextUser); ok {
					c := *cMajor
					c.SideL, c.SideR = l[:n], rr[:n]
					cu.SetContext(&c)
				}
				fx.Process(l[:n], rr[:n])
				for i := 0; i < n; i++ {
					if a := math.Max(math.Abs(float64(l[i])), math.Abs(float64(rr[i]))); !(a < 64) {
						t.Fatalf("%s seed %d block %d: output %g", typ, seed, b, a)
					}
				}
			}
		}
	}
}
