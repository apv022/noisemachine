package dsp

import (
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/catalog"
)

type tnote struct {
	at, off float64 // seconds
	pitch   int
	vel     float64
	e       Expr
}

func mkInst(t testing.TB, typ string, fs float64, params map[string]float64) (Instrument, Params) {
	t.Helper()
	k, ok := catalog.Instrument(typ)
	if !ok {
		t.Fatalf("no kind %s", typ)
	}
	base := Params(k.Defaults())
	for n, v := range params {
		q, ok := k.Param(n)
		if !ok {
			t.Fatalf("%s has no %s", typ, n)
		}
		if err := q.Check(v); err != nil {
			t.Fatal(err)
		}
		base[n] = v
	}
	in, err := NewInstrument(typ, fs, 7, goldenZones())
	if err != nil {
		t.Fatal(err)
	}
	in.SetParams(base)
	return in, base
}

func play(in Instrument, fs, sec float64, notes []tnote) (l, r []float32) {
	n := int(sec * fs)
	l, r = make([]float32, n), make([]float32, n)
	ctx := Context{FS: fs, Tempo: 120, Playing: true}
	for f := 0; f < n; f += 64 {
		for i, x := range notes {
			if int(x.off*fs)/64*64 == f {
				in.NoteOff(i + 1)
			}
		}
		for i, x := range notes {
			if int(x.at*fs)/64*64 == f {
				if y, ok := in.(ExprInstrument); ok && x.e != (Expr{}) {
					y.NoteOnExpr(i+1, x.pitch, x.vel, x.e)
				} else {
					in.NoteOn(i+1, x.pitch, x.vel)
				}
			}
		}
		if c, ok := in.(ContextUser); ok {
			ctx.Beat = float64(f) / fs * 2
			c.SetContext(&ctx)
		}
		e := min(f+64, n)
		in.Process(l[f:e], r[f:e])
	}
	return
}

func playNote(t testing.TB, typ string, fs, sec float64, pitch int, params map[string]float64) ([]float32, []float32) {
	in, _ := mkInst(t, typ, fs, params)
	return play(in, fs, sec, []tnote{{0, sec + 1, pitch, 0.8, Expr{}}})
}

// spectrumDB returns a Blackman-Harris windowed power spectrum in dB relative to full scale.
func spectrumDB(x []float32) []float64 {
	n := 1
	for n*2 <= len(x) {
		n *= 2
	}
	re, im := make([]float64, n), make([]float64, n)
	for i := range re {
		a := 2 * math.Pi * float64(i) / float64(n)
		re[i] = float64(x[len(x)-n+i]) * (0.35875 - 0.48829*math.Cos(a) + 0.14128*math.Cos(2*a) - 0.01168*math.Cos(3*a))
	}
	instFFT(re, im, false)
	out := make([]float64, n/2)
	for i := range out {
		out[i] = 20 * math.Log10(5.57/float64(n)*math.Hypot(re[i], im[i])+1e-12)
	}
	return out
}

// pitchOf finds the strongest partial near want and returns its error in cents.
func centsOff(x []float32, fs, want float64) float64 {
	db := spectrumDB(x)
	w := fs / float64(2*len(db))
	c := int(want / w)
	best := c
	for i := max(1, int(want*0.94/w)); i <= int(want*1.06/w)+1 && i < len(db)-1; i++ {
		if db[i] > db[best] {
			best = i
		}
	}
	a, b, d := db[best-1], db[best], db[best+1]
	f := (float64(best) + 0.5*(a-d)/(a-2*b+d)) * w
	return 1200 * math.Log2(f/want)
}

func rmsOf(x []float32) float64 {
	s := 0.0
	for _, v := range x {
		s += float64(v) * float64(v)
	}
	return math.Sqrt(s / math.Max(1, float64(len(x))))
}

func peakOf(xs ...[]float32) float64 {
	p := 0.0
	for _, x := range xs {
		for _, v := range x {
			if a := math.Abs(float64(v)); a > p || a != a {
				p = a
			}
		}
	}
	return p
}

// aliasDB is the strongest partial that is not a harmonic of f0, relative to
// the strongest harmonic.
func aliasDB(x []float32, fs, f0 float64) float64 {
	db := spectrumDB(x)
	w := fs / float64(2*len(db))
	top, bad := -200.0, -200.0
	for i := 12; i < len(db); i++ {
		f := float64(i) * w
		h := math.Round(f / f0)
		if h >= 1 && math.Abs(f-h*f0) < 8*w {
			top = math.Max(top, db[i])
		} else if f > f0*0.5 {
			bad = math.Max(bad, db[i])
		}
	}
	return bad - top
}

var newInstruments = append([]string{"wavesynth", "fm6"}, catalog.StudioVoices...)

func fuzzParams(k *catalog.Kind, r *Rand) map[string]float64 {
	m := map[string]float64{}
	for _, p := range k.Params {
		x := r.Float()
		if r.Float() < 0.2 {
			x = math.Round(x)
		}
		v := p.Min + x*(p.Max-p.Min)
		if p.Scale == "log" {
			v = p.Min * math.Pow(p.Max/p.Min, x)
		}
		if p.Scale == "int" || p.Scale == "enum" || p.Scale == "bool" {
			v = math.Round(v)
		}
		m[p.Name] = clamp(v, p.Min, p.Max)
	}
	return m
}

func TestInstrumentsSurviveRandomSettings(t *testing.T) {
	r := NewRand(42)
	for _, typ := range newInstruments {
		k, _ := catalog.Instrument(typ)
		for round := 0; round < 24; round++ {
			fs := []float64{44100, 48000, 96000, 22050}[round%4]
			in, _ := NewInstrument(typ, fs, uint64(round), goldenZones())
			if u, ok := in.(DataUser); ok {
				d := map[string][]float64{}
				for _, n := range k.Data {
					for i := 0; i < 30; i++ {
						d[n] = append(d[n], r.Bipolar()*2)
					}
				}
				u.SetData(d)
			}
			in.SetParams(fuzzParams(k, r))
			if u, ok := in.(ModUser); ok {
				var m []ModRoute
				for i := 0; i < 12; i++ {
					m = append(m, ModRoute{Source: catalog.ModSources[int(r.Float()*28)], Target: k.Params[int(r.Float()*float64(len(k.Params)))].Name, Amount: r.Bipolar()})
				}
				u.SetMods(m)
			}
			l, rr := make([]float32, 64), make([]float32, 64)
			peak := 0.0
			for b := 0; b < 260; b++ {
				if b%9 == 0 && b < 200 {
					in.(ExprInstrument).NoteOnExpr(b, int(r.Float()*128), r.Float(), Expr{Cents: r.Bipolar() * 100, Slide: r.Float() < 0.3, Len: int(r.Float() * 20000)})
				}
				if b%7 == 0 {
					in.NoteOff(b - 20 + int(r.Float()*18))
				}
				if b%20 == 5 {
					in.(Controller).Control(int(r.Float()*4), int(r.Float()*128), r.Float()*2-0.5)
				}
				if b%50 == 49 {
					in.SetParams(fuzzParams(k, r))
				}
				n := 1 + int(r.Float()*64)
				clear(l)
				clear(rr)
				in.Process(l[:n], rr[:n])
				peak = math.Max(peak, peakOf(l[:n], rr[:n]))
				if peak != peak || peak > 60 {
					t.Fatalf("%s round %d block %d: peak %g", typ, round, b, peak)
				}
			}
		}
	}
}

func TestInstrumentsDoNotAllocateWhilePlaying(t *testing.T) {
	for _, typ := range newInstruments {
		in, p := mkInst(t, typ, 48000, nil)
		l, r := make([]float32, 64), make([]float32, 64)
		id := 0
		if n := testing.AllocsPerRun(200, func() {
			id++
			in.NoteOn(id, 40+id%30, 0.8)
			in.NoteOff(id - 5)
			in.SetParams(p)
			in.Process(l, r)
		}); n > 0 {
			t.Errorf("%s allocates %.0f times per block", typ, n)
		}
	}
}

func TestInstrumentsPlayInTuneAndFollowTuning(t *testing.T) {
	for _, typ := range newInstruments {
		if typ == "riser" || typ == "drumkit2" || typ == "modal" || typ == "epiano" || typ == "808" || typ == "chip" {
			continue
		}
		for _, n := range []int{45, 60, 76} {
			l, _ := playNote(t, typ, 48000, 1.6, n, nil)
			if c := centsOff(l, 48000, MidiHz(float64(n))); math.Abs(c) > 6 {
				t.Errorf("%s note %d is %.1f cents off", typ, n, c)
			}
		}
		in, _ := mkInst(t, typ, 48000, nil)
		in.(TuningUser).SetTuning(func(n float64) float64 { return MidiHz(n) * 1.03 })
		l, _ := play(in, 48000, 1.6, []tnote{{0, 9, 60, 0.8, Expr{Cents: 20}}})
		want := MidiHz(60.2) * 1.03
		if c := centsOff(l, 48000, want); math.Abs(c) > 6 {
			t.Errorf("%s under a tuning is %.1f cents off", typ, c)
		}
	}
}

func BenchmarkInstrumentVoice(b *testing.B) {
	for _, typ := range newInstruments {
		b.Run(typ, func(b *testing.B) {
			in, _ := mkInst(b, typ, 48000, nil)
			l, r := make([]float32, 64), make([]float32, 64)
			in.NoteOn(1, 60, 0.8)
			for i := 0; i < b.N; i++ {
				if i%1500 == 0 {
					in.NoteOff(1)
					in.NoteOn(1, 60, 0.8)
				}
				in.Process(l, r)
			}
			// share of one core at 48 kHz
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/(64/48000.0*1e9)*100, "%core")
		})
	}
}
