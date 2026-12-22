package dsp

import (
	"math"
	"testing"
	"time"

	"github.com/apv022/noisemachine/internal/catalog"
)

var plainWave = map[string]float64{"filter1.type": 0, "drift": 0, "env1.sustain": 1, "osc1.random": 0}

func with(base map[string]float64, kv ...any) map[string]float64 {
	m := map[string]float64{}
	for k, v := range base {
		m[k] = v
	}
	for i := 0; i < len(kv); i += 2 {
		switch v := kv[i+1].(type) {
		case int:
			m[kv[i].(string)] = float64(v)
		case float64:
			m[kv[i].(string)] = v
		}
	}
	return m
}

func TestWaveSynthOscillatorsAreClean(t *testing.T) {
	for _, c := range []struct {
		name string
		p    map[string]float64
		max  float64
	}{
		{"saw", with(plainWave), -74},
		{"pulse", with(plainWave, "osc1.wave", 3, "osc1.shape", 0.4), -75},
		{"triangle", with(plainWave, "osc1.wave", 1), -75},
		{"table", with(plainWave, "osc1.type", 1, "osc1.table", 16, "osc1.position", 0.5), -68},
		{"synced saw", with(plainWave, "osc1.sync", 7), -45},
		{"FM", with(plainWave, "osc1.type", 2, "osc1.ratio", 2, "osc1.index", 0.4), -55},
		{"osc 2 to 1", with(plainWave, "osc1.wave", 0, "osc2.wave", 0, "fm21", 0.4), -50},
	} {
		note := 96
		if c.p["osc1.sync"] > 0 {
			note = 72
		}
		l, _ := playNote(t, "wavesynth", 48000, 1.6, note, c.p)
		a := aliasDB(l, 48000, MidiHz(float64(note)))
		t.Logf("%s: %.0f dB", c.name, a)
		if a > c.max {
			t.Errorf("%s: strongest alias %.1f dB, want below %.0f", c.name, a, c.max)
		}
	}
}

func TestWaveTablesAreAllDifferentAndHealthy(t *testing.T) {
	if len(catalog.WaveTables) != len(tableGen)+2 {
		t.Fatalf("%d table names for %d tables", len(catalog.WaveTables), len(tableGen))
	}
	start := time.Now()
	for i := range tableGen {
		builtinTable(i)
	}
	t.Logf("built %d tables in %v", len(tableGen), time.Since(start))
	seen := map[int64]int{}
	for i := range tableGen {
		tab := builtinTable(i)
		var h float64
		moved := 0.0
		for f := 0; f < tab.frames; f++ {
			v := tab.view(float64(f)/float64(tab.frames-1), 0.002)
			w := tab.view(0, 0.002)
			s, d := 0.0, 0.0
			for k := 0; k < 256; k++ {
				x := v.at(float64(k) / 256)
				s += x * x
				d += (x - w.at(float64(k)/256)) * (x - w.at(float64(k)/256))
				h += x * float64(k*f+k+1)
			}
			moved = math.Max(moved, math.Sqrt(d/256))
			if r := math.Sqrt(s / 256); r < 0.1 || r > 1 || r != r {
				t.Errorf("table %q frame %d has rms %.3f", catalog.WaveTables[i+2], f, r)
			}
		}
		if moved < 0.1 {
			t.Errorf("table %q barely changes with position (%.3f)", catalog.WaveTables[i+2], moved)
		}
		key := int64(h * 1e3)
		if j, dup := seen[key]; dup {
			t.Errorf("tables %d and %d are the same", i, j)
		}
		seen[key] = i
	}
}

// response measures one synth filter with an impulse.
func fltResponse(typ int, cutoff, res, hz float64) float64 {
	const fs, n = 48000.0, 8192
	var c fltSet
	st := fltState{line: make([]float32, fltLine)}
	x := make([]float64, n)
	x[0] = 0.01
	for i := 0; i < n; i += tickN {
		c.set(typ, cutoff, res, 0, fs, tickN)
		st.run(&c, x[i:i+tickN])
		c.advance(tickN)
	}
	var re, im float64
	for i, v := range x {
		s, k := math.Sincos(2 * math.Pi * hz * float64(i) / fs)
		re += v * k
		im += v * s
	}
	return 20 * math.Log10(math.Hypot(re, im)/0.01+1e-9)
}

func TestSynthFilterResponses(t *testing.T) {
	near := func(name string, got, want, tol float64) {
		t.Helper()
		if math.Abs(got-want) > tol {
			t.Errorf("%s: %.1f dB, want %.1f", name, got, want)
		}
	}
	// slopes two octaves into the stop band
	near("low 12", fltResponse(fltLow12, 1000, 0, 4000)-fltResponse(fltLow12, 1000, 0, 2000), -12.5, 1.5)
	near("low 24", fltResponse(fltLow24, 1000, 0, 4000)-fltResponse(fltLow24, 1000, 0, 2000), -25, 2)
	near("high 24", fltResponse(fltHigh24, 4000, 0, 1000)-fltResponse(fltHigh24, 4000, 0, 500), 24, 2)
	near("ladder 24", fltResponse(fltLadder24, 500, 0, 8000)-fltResponse(fltLadder24, 500, 0, 4000), -24.5, 2)
	near("ladder 12", fltResponse(fltLadder12, 500, 0, 8000)-fltResponse(fltLadder12, 500, 0, 4000), -12.5, 2)
	near("diode", fltResponse(fltDiode, 500, 0, 8000)-fltResponse(fltDiode, 500, 0, 4000), -24, 3.5)
	near("K35 low", fltResponse(fltK35Low, 500, 0, 8000)-fltResponse(fltK35Low, 500, 0, 4000), -12, 2)
	near("K35 high", fltResponse(fltK35High, 4000, 0, 500)-fltResponse(fltK35High, 4000, 0, 250), 6, 6.5)
	if g := fltResponse(fltNotch, 1000, 0, 1000); g > -40 {
		t.Errorf("notch is only %.0f dB deep", g)
	}
	for _, f := range []int{fltLow12, fltLow24, fltLadder24, fltDiode, fltK35Low} {
		near("passband", fltResponse(f, 5000, 0, 60), 0, 3)
	}
	// resonance peaks at the cutoff
	for _, f := range []int{fltLow12, fltLow24, fltLadder24, fltDiode, fltK35Low, fltK35High, fltHigh12, fltHigh24} {
		best, at := -200.0, 0.0
		for hz := 500.0; hz < 2000; hz *= 1.01 {
			if g := fltResponse(f, 1000, 0.85, hz); g > best {
				best, at = g, hz
			}
		}
		if at < 930 || at > 1080 {
			t.Errorf("filter %d resonates at %.0f Hz with the cutoff at 1000", f, at)
		}
		if g := best - fltResponse(f, 1000, 0, 1000); g < 6 {
			t.Errorf("filter %d gains only %.1f dB from resonance", f, g)
		}
	}
	// comb peaks sit on multiples of the cutoff, or halfway for the inverted one
	if a, b := fltResponse(fltCombPlus, 500, 0.8, 1000), fltResponse(fltCombPlus, 500, 0.8, 750); a < b+15 {
		t.Errorf("comb +: %.1f against %.1f dB", a, b)
	}
	if a, b := fltResponse(fltCombMinus, 500, 0.8, 1000), fltResponse(fltCombMinus, 500, 0.8, 750); b < a+15 {
		t.Errorf("comb -: %.1f against %.1f dB", a, b)
	}
}

func TestFilterDriveAndSelfOscillationStayBounded(t *testing.T) {
	r := NewRand(3)
	for typ := range catalog.SynthFilters {
		var c fltSet
		st := fltState{line: make([]float32, fltLine)}
		var x [tickN]float64
		for i := 0; i < 6000; i++ {
			for j := range x {
				x[j] = 2 * r.Bipolar()
			}
			c.set(typ, 20*math.Pow(1000, r.Float()), 1, r.Float(), 48000, tickN)
			st.run(&c, x[:])
			c.advance(tickN)
			for _, v := range x {
				if !(math.Abs(v) < 60) {
					t.Fatalf("filter %s reached %g", catalog.SynthFilters[typ], v)
				}
			}
		}
	}
}

func envelopeOf(x []float32, win int) []float64 {
	var out []float64
	for i := 0; i+win <= len(x); i += win {
		out = append(out, rmsOf(x[i:i+win]))
	}
	return out
}

func TestModulationMatrix(t *testing.T) {
	// a synced square LFO on the level gates the sound in time with the song
	in, _ := mkInst(t, "wavesynth", 48000, with(plainWave, "osc1.level", 0.5, "lfo1.shape", 4, "lfo1.sync", 9, "lfo1.mode", 1))
	in.(ModUser).SetMods([]ModRoute{{Source: "lfo1", Target: "osc1.level", Amount: 0.5}})
	l, _ := play(in, 48000, 2, []tnote{{0, 9, 48, 0.8, Expr{}}})
	on, off := rmsOf(l[2000:11000]), rmsOf(l[13000:23000]) // 120 BPM: on for half a beat (12000 frames)
	if on < 0.05 || off > on/50 {
		t.Errorf("synced gate: on %.3f off %.3f", on, off)
	}
	// a log parameter moves in octaves: full range of 20-20000 Hz is 9.97 octaves
	in, _ = mkInst(t, "wavesynth", 48000, with(plainWave, "osc1.type", 4, "filter1.type", 6, "filter1.resonance", 0.9, "filter1.cutoff", 500, "filter1.keytrack", 0))
	in.(ModUser).SetMods([]ModRoute{{Source: "macro1", Target: "filter1.cutoff", Amount: 1 / 9.9658 * 2}})
	in.SetParams(Params(with(plainWave, "osc1.type", 4, "filter1.type", 6, "filter1.resonance", 0.9, "filter1.cutoff", 500, "filter1.keytrack", 0, "macro1", 1)))
	l, _ = play(in, 48000, 3, []tnote{{0, 9, 60, 1, Expr{}}})
	db := spectrumDB(l)
	best := 0
	for i := range db {
		if db[i] > db[best] {
			best = i
		}
	}
	if hz := float64(best) * 48000 / float64(2*len(db)); hz < 1850 || hz > 2150 {
		t.Errorf("two octaves above 500 Hz landed on %.0f Hz", hz)
	}
	// via scales the depth: with the wheel down nothing moves
	for _, wheel := range []float64{0, 1} {
		in, _ = mkInst(t, "wavesynth", 48000, with(plainWave, "vibrato", 0))
		in.(ModUser).SetMods([]ModRoute{{Source: "velocity", Target: "osc1.semi", Amount: 0.25, Via: "modwheel"}})
		in.(Controller).Control(CtlCC, 1, wheel)
		l, _ = play(in, 48000, 1.6, []tnote{{0, 9, 60, 1, Expr{}}})
		if c := centsOff(l, 48000, MidiHz(60+12*wheel)); math.Abs(c) > 10 {
			t.Errorf("wheel %.0f: %.0f cents off", wheel, c)
		}
	}
}

func TestDrawnEnvelopeAndSteps(t *testing.T) {
	in, _ := mkInst(t, "wavesynth", 48000, with(plainWave, "osc1.level", 0.0, "mseg1.time", 1))
	in.(DataUser).SetData(map[string][]float64{"mseg1": {0, 0, 0, 0.25, 1, 0, 0.5, 0, 0, 1, 0, 0}})
	in.SetParams(Params(with(plainWave, "osc1.level", 0, "mseg1.time", 1)))
	in.(ModUser).SetMods([]ModRoute{{Source: "mseg1", Target: "osc1.level", Amount: 1}})
	l, _ := play(in, 48000, 1, []tnote{{0, 9, 60, 1, Expr{}}})
	e := envelopeOf(l, 2400)
	if !(e[4] > 0.8*e[5] && e[5] > 5*e[12] && e[2] > 0.3*e[5] && e[2] < 0.7*e[5]) {
		t.Errorf("drawn envelope shape: %.3f", e)
	}
	in, _ = mkInst(t, "wavesynth", 48000, with(plainWave, "osc1.level", 0, "step1.sync", 6))
	in.(DataUser).SetData(map[string][]float64{"step1": {1, 0, 0.5, 0}})
	in.(ModUser).SetMods([]ModRoute{{Source: "step1", Target: "osc1.level", Amount: 1}})
	l, _ = play(in, 48000, 1, []tnote{{0, 9, 60, 1, Expr{}}})
	e = envelopeOf(l, 6000) // eighth notes at 120 BPM are 12000 frames
	if !(e[1] > 0.05 && e[3] < e[1]/100 && math.Abs(e[5]/e[1]-0.5) < 0.05 && e[7] < e[1]/100) {
		t.Errorf("step pattern: %.3f", e)
	}
}

func TestMonoLegatoAndGlide(t *testing.T) {
	p := with(plainWave, "mode", 2, "glide", 0.2, "osc1.wave", 0)
	in, _ := mkInst(t, "wavesynth", 48000, p)
	l, _ := play(in, 48000, 3, []tnote{{0, 9, 48, 0.8, Expr{}}, {1, 9, 60, 0.8, Expr{}}})
	if c := centsOff(l[:44000], 48000, MidiHz(48)); math.Abs(c) > 6 {
		t.Errorf("first note %.0f cents off", c)
	}
	if c := centsOff(l[80000:], 48000, MidiHz(60)); math.Abs(c) > 6 {
		t.Errorf("second note %.0f cents off", c)
	}
	mid := l[48000+4000 : 48000+5200] // half way through the glide: about F#3
	zc := 0
	for i := 1; i < len(mid); i++ {
		if mid[i-1] < 0 && mid[i] >= 0 {
			zc++
		}
	}
	if f := float64(zc) / 0.025; f < 150 || f > 230 {
		t.Errorf("mid-glide frequency about %.0f Hz", f)
	}
	// releasing the second note returns to the first
	in, _ = mkInst(t, "wavesynth", 48000, with(p, "glide", 0.001))
	l, _ = play(in, 48000, 3, []tnote{{0, 9, 48, 0.8, Expr{}}, {0.5, 1, 60, 0.8, Expr{}}})
	if c := centsOff(l[96000:], 48000, MidiHz(48)); math.Abs(c) > 6 {
		t.Errorf("after release %.0f cents off", c)
	}
}

func TestVoiceStealingAndNoteEdgesDoNotClick(t *testing.T) {
	p := with(plainWave, "osc1.wave", 0, "polyphony", 1, "env1.attack", 0.005, "env1.release", 0.02)
	in, _ := mkInst(t, "wavesynth", 48000, p)
	l, _ := play(in, 48000, 1, []tnote{{0, 9, 60, 1, Expr{}}, {0.3, 9, 67, 1, Expr{}}, {0.5, 0.7, 55, 1, Expr{}}})
	for i := 2; i < len(l); i++ {
		// second difference of a sine at this level stays far below this
		if d := math.Abs(float64(l[i] - 2*l[i-1] + l[i-2])); d > 0.02 {
			t.Fatalf("click of %.3f at frame %d", d, i)
		}
	}
}

func TestUserWavetables(t *testing.T) {
	// a table of two frames: sine, then its third harmonic
	c := [][]float64{make([]float64, 2048), make([]float64, 2048)}
	for i := range c[0] {
		c[0][i] = sin1(float64(i) / 2048)
		c[1][i] = sin1(3 * float64(i) / 2048)
	}
	for pos, h := range map[float64]float64{0: 1, 1: 3} {
		in, _ := mkInst(t, "wavesynth", 48000, nil)
		if err := in.(AssetUser).SetAssets(nil, map[string][]byte{"table": EncodeWavetable(c)}); err != nil {
			t.Fatal(err)
		}
		in.SetParams(Params(with(plainWave, "osc1.type", 1, "osc1.table", 0, "osc1.position", pos)))
		l, _ := play(in, 48000, 1.6, []tnote{{0, 9, 60, 1, Expr{}}})
		if c := centsOff(l, 48000, h*MidiHz(60)); math.Abs(c) > 5 {
			t.Errorf("position %.0f: harmonic %.0f is %.0f cents off", pos, h, c)
		}
		if a := aliasDB(l, 48000, h*MidiHz(60)); a > -70 {
			t.Errorf("position %.0f is not a pure tone: %.0f dB", pos, a)
		}
	}
	// resynthesis of a pitched recording keeps its spectrum
	rec := make([]float32, 48000)
	for i := range rec {
		x := float64(i) / 48000 * 137
		rec[i] = float32(0.5*sin1(x) + 0.25*sin1(2*x+0.2) + 0.1*sin1(5*x+0.7))
	}
	cyc := CyclesFromAudio(rec, 48000, 0, 8)
	if len(cyc) != 8 {
		t.Fatalf("%d frames", len(cyc))
	}
	s := analyseCycle(cyc[3])
	mag := func(h int) float64 { return 2 * math.Hypot(s.re[h], s.im[h]) }
	for h, want := range map[int]float64{1: 0.5, 2: 0.25, 3: 0, 5: 0.1} {
		if g := mag(h); math.Abs(g-want) > 0.02 {
			t.Errorf("harmonic %d: %.3f, want %.3f", h, g, want)
		}
	}
	if _, err := ParseWavetable([]byte("not a table at all")); err == nil {
		t.Error("junk was accepted")
	}
}

func BenchmarkWaveSynthHeavy(b *testing.B) {
	p := map[string]float64{"osc1.unison": 7, "osc2.level": 0.5, "osc2.unison": 7, "osc3.level": 0.5, "osc3.unison": 7, "filter2.type": 8}
	in, _ := mkInst(b, "wavesynth", 48000, p)
	l, r := make([]float32, 64), make([]float32, 64)
	in.NoteOn(1, 60, 0.8)
	for i := 0; i < b.N; i++ {
		in.Process(l, r)
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/(64/48000.0*1e9)*100, "%core")
}
