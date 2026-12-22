package dsp

import (
	"math"
	"testing"
)

// spcEchoes returns the sample positions where an impulse response peaks.
func spcFirst(x []float32, from int, over float64) int {
	for i := from; i < len(x); i++ {
		if math.Abs(float64(x[i])) > over {
			return i
		}
	}
	return -1
}

func TestDelayTimes(t *testing.T) {
	// 120 bpm: an eighth is 250 ms, a quarter 500 ms, a dotted eighth 375 ms
	for _, c := range []struct {
		typ string
		p   Params
		ms  float64
	}{
		{"duckdelay", Params{"sync": 9, "duck": 0}, 500},
		{"duckdelay", Params{"sync": 0, "time": 123, "duck": 0}, 123},
		{"dubdelay", Params{"sync": 7, "wow": 0, "lfoDepth": 0, "cutoff": 12000}, 375},
		{"multitap", Params{"sync": 6, "taps": 1, "feedback": 0}, 250},
	} {
		e := spcMake(t, c.typ, c.p)
		n := 60000
		l, r := make([]float32, n), make([]float32, n)
		l[0], r[0] = 1, 1
		spcRun(e, l, r, 64)
		at := float64(spcFirst(l, 0, 0.08)) / 48
		if math.Abs(at-c.ms) > 0.1 {
			t.Errorf("%s %v: first echo at %.2f ms, want %.0f", c.typ, c.p, at, c.ms)
		}
	}
}

func TestMultitapPattern(t *testing.T) {
	e := spcMake(t, "multitap", Params{"sync": 0, "time": 50, "taps": 4, "shape": 5, "spread": 0, "feedback": 0, "tone": 20000})
	e.(DataUser).SetData(map[string][]float64{"levels": {1, 0, 0.5, 0.25}})
	e.(*spcMultitap).layout()
	spcRun(e, make([]float32, 9600), make([]float32, 9600), 64) // let the ramps settle
	n := 12000
	l, r := make([]float32, n), make([]float32, n)
	l[0], r[0] = 1, 1
	spcRun(e, l, r, 64)
	var lv [4]float64
	for i := range lv {
		lv[i] = spcRMS(l[2400*(i+1)-20 : 2400*(i+1)+100])
	}
	if lv[1] > lv[0]*0.01 || math.Abs(lv[2]/lv[0]-0.5) > 0.03 || math.Abs(lv[3]/lv[0]-0.25) > 0.03 {
		t.Errorf("tap levels %v, want 1 0 0.5 0.25", lv)
	}
}

func TestReverseDelayPlaysBackwards(t *testing.T) {
	e := spcMake(t, "revdelay", Params{"sync": 9, "feedback": 0, "smooth": 0.1, "tone": 20000, "lowcut": 10})
	// a rising sweep must come back falling
	n := 72000
	l := make([]float32, n)
	ph := 0.0
	for i := range l {
		f := 300 + 1200*spcFrac(float64(i)/24000)
		ph += f / spcFS
		l[i] = float32(0.5 * math.Sin(2*math.Pi*ph))
	}
	r := spcCopy(l)
	spcRun(e, l, r, 64)
	a := spcPeakHz(l[48000+4000:48000+4000+4096], 200, 2000)
	b := spcPeakHz(l[48000+16000:48000+16000+4096], 200, 2000)
	t.Logf("early %.0f Hz, late %.0f Hz", a, b)
	if a < b+300 {
		t.Errorf("chunk does not play backwards: %.0f then %.0f Hz", a, b)
	}
}

func TestDuckingDelayDucks(t *testing.T) {
	level := func(duck float64) float64 {
		e := spcMake(t, "duckdelay", Params{"duck": duck, "sync": 9})
		n := 96000
		l, r := spcSine(300, 0.5, n), spcSine(300, 0.5, n)
		spcRun(e, l, r, 64)
		return spcRMS(l[48000:])
	}
	if d := spcDB(level(0.9) / level(0)); d > -15 || d < -22 {
		t.Errorf("90%% duck lowers echoes by %.1f dB, want about -20", d)
	}
}

func TestDubDelayRunaway(t *testing.T) {
	e := spcMake(t, "dubdelay", Params{"feedback": 1.2, "resonance": 1, "drive": 1})
	n := int(20 * spcFS)
	l, r := make([]float32, n), make([]float32, n)
	copy(l, spcSine(440, 0.8, 9600))
	copy(r, l)
	spcRun(e, l, r, 64)
	pk := spcFinite(t, "dub", l, r)
	if end := spcRMS(l[n-48000:]); pk > 4 || end < 0.01 {
		t.Errorf("self-oscillation peak %.2f, level after 20 s %.3f", pk, end)
	}
}

// spcEnvelope follows the level in 5 ms steps.
func spcEnvelope(x []float32) []float64 {
	var out []float64
	for i := 0; i+240 <= len(x); i += 240 {
		out = append(out, spcRMS(x[i:i+240]))
	}
	return out
}

func spcRate(env []float64) float64 {
	m := 0.0
	for _, v := range env {
		m += v / float64(len(env))
	}
	n := 0
	first, last := -1, 0
	for i := 1; i < len(env); i++ {
		if env[i-1] < m && env[i] >= m {
			if first < 0 {
				first = i
			} else {
				n++
			}
			last = i
		}
	}
	return float64(n) / (float64(last-first) * 0.005)
}

func TestTremoloRateDepth(t *testing.T) {
	e := spcMake(t, "tremolo", Params{"rate": 4, "depth": 0.5, "smooth": 0})
	n := 96000
	l, r := spcSine(1000, 0.5, n), spcSine(1000, 0.5, n)
	spcRun(e, l, r, 64)
	env := spcEnvelope(l[4800:])
	lo, hi := 9.0, 0.0
	for _, v := range env {
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	if f := spcRate(env); math.Abs(f-4) > 0.1 {
		t.Errorf("rate %.2f Hz, want 4", f)
	}
	if d := lo / hi; math.Abs(d-0.5) > 0.02 {
		t.Errorf("dips to %.2f, want 0.5", d)
	}
	// synced to eighths at 120 bpm is 4 Hz and starts loud on the beat
	e = spcMake(t, "tremolo", Params{"sync": 6, "depth": 1, "shape": 4, "smooth": 0})
	l, r = spcSine(1000, 0.5, n), spcSine(1000, 0.5, n)
	spcRun(e, l, r, 64)
	if a, b := spcRMS(l[48000+600:48000+5400]), spcRMS(l[48000+6600:48000+11400]); a < 0.3 || b > 0.01 {
		t.Errorf("square tremolo on the beat: first half %.3f, second half %.3f", a, b)
	}
}

func TestAutopanKeepsPower(t *testing.T) {
	e := spcMake(t, "autopan", Params{"sync": 0, "rate": 1, "depth": 1, "smooth": 0})
	n := 96000
	l, r := spcSine(1000, 0.5, n), spcSine(1000, 0.5, n)
	spcRun(e, l, r, 64)
	el, er := spcEnvelope(l), spcEnvelope(r)
	maxR := 0.0
	for i := range el {
		p := math.Sqrt(el[i]*el[i] + er[i]*er[i])
		if math.Abs(spcDB(p/0.5)) > 0.2 {
			t.Fatalf("power moves to %.2f dB", spcDB(p/0.5))
		}
		maxR = math.Max(maxR, el[i]/(er[i]+1e-9))
	}
	if maxR < 20 {
		t.Errorf("only reaches %.1f times louder on the left", maxR)
	}
}

// spcInstHz tracks frequency from zero crossings.
func spcInstHz(x []float32, win int) (lo, hi float64) {
	lo, hi = 1e9, 0
	var z []float64
	for i := 1; i < len(x); i++ {
		if x[i-1] < 0 && x[i] >= 0 {
			z = append(z, float64(i-1)+float64(-x[i-1])/float64(x[i]-x[i-1]))
		}
	}
	for i := win; i < len(z); i++ {
		f := float64(win) * spcFS / (z[i] - z[i-win])
		lo, hi = math.Min(lo, f), math.Max(hi, f)
	}
	return
}

func TestVibratoDepth(t *testing.T) {
	for _, c := range []struct{ rate, cents float64 }{{5, 50}, {6, 20}, {2, 100}} {
		e := spcMake(t, "vibrato", Params{"rate": c.rate, "depth": c.cents})
		n := 96000
		l, r := spcSine(1000, 0.5, n), spcSine(1000, 0.5, n)
		spcRun(e, l, r, 64)
		lo, hi := spcInstHz(l[24000:], 8)
		up, dn := spcCents(hi, 1000), spcCents(1000, lo)
		t.Logf("%v: +%.1f -%.1f cents", c, up, dn)
		if math.Abs(up-c.cents) > 2+c.cents*0.05 || math.Abs(dn-c.cents) > 2+c.cents*0.08 {
			t.Errorf("%.0f cent vibrato swings +%.1f -%.1f", c.cents, up, dn)
		}
	}
}

func TestFrequencyShifter(t *testing.T) {
	for _, shift := range []float64{100, -250, 3} {
		e := spcMake(t, "freqshift", Params{"shift": shift})
		n := 96000
		l, r := spcSine(1000, 0.5, n), spcSine(1000, 0.5, n)
		spcRun(e, l, r, 64)
		x := l[n/2:]
		want := spcAmpAt(x, 1000+shift)
		img := spcAmpAt(x, 1000-shift)
		if math.Abs(spcDB(want/0.5)) > 0.2 || (math.Abs(shift) > 50 && spcDB(img/want) < -45) == false && math.Abs(shift) > 50 {
			t.Errorf("shift %v: level %.2f dB, image %.1f dB", shift, spcDB(want/0.5), spcDB(img/want))
		}
	}
}

func TestRingModulator(t *testing.T) {
	e := spcMake(t, "ringmod", Params{"freq": 300})
	n := 48000
	l, r := spcSine(1000, 0.5, n), spcSine(1000, 0.5, n)
	spcRun(e, l, r, 64)
	x := l[n/2:]
	if a, b, c := spcAmpAt(x, 700), spcAmpAt(x, 1300), spcAmpAt(x, 1000); math.Abs(a-0.25) > 0.01 || math.Abs(b-0.25) > 0.01 || c > 0.002 {
		t.Errorf("sidebands %.3f %.3f carrier %.4f", a, b, c)
	}
}

func TestRotarySpeedsUp(t *testing.T) {
	e := spcMake(t, "rotary", Params{"speed": 1, "drive": 0})
	n := 4 * 48000
	l, r := spcSine(2000, 0.4, n), spcSine(2000, 0.4, n)
	spcRun(e, l, r, 64)
	slow := spcRate(spcEnvelope(l[48000:]))
	e.SetParams(spcParams(t, "rotary", Params{"speed": 2, "drive": 0}), 120)
	l, r = spcSine(2000, 0.4, n), spcSine(2000, 0.4, n)
	spcRun(e, l, r, 64)
	fast := spcRate(spcEnvelope(l[2*48000:]))
	t.Logf("slow %.2f Hz, fast %.2f Hz", slow, fast)
	if math.Abs(slow-0.8) > 0.1 || math.Abs(fast-6.7) > 0.4 {
		t.Errorf("horn turns at %.2f and %.2f Hz, want 0.8 and 6.7", slow, fast)
	}
}

// With the sweep parked on the dry head, inverted through-zero flanging cancels.
func TestFlangerThroughZero(t *testing.T) {
	e := spcMake(t, "flanger", Params{"depth": 0, "invert": 1, "feedback": 0, "blend": 1})
	n := 24000
	l, r := spcNoise(1, 0.5, n), spcNoise(2, 0.5, n)
	in := spcRMS(l)
	spcRun(e, l, r, 64)
	if d := spcDB(spcRMS(l[4000:]) / in); d > -60 {
		t.Errorf("cancels to only %.1f dB", d)
	}
	e = spcMake(t, "flanger", Params{"depth": 0, "blend": 0, "feedback": 0})
	l, r = make([]float32, 2000), make([]float32, 2000)
	l[100] = 1
	spcRun(e, l, r, 64)
	if at := spcFirst(l, 0, 0.5); at-100 != e.(Latent).Latency() {
		t.Errorf("dry path is %d samples late, reported %d", at-100, e.(Latent).Latency())
	}
}

func TestWideningEffects(t *testing.T) {
	for _, typ := range []string{"ensemble", "dimension"} {
		e := spcMake(t, typ, nil)
		n := 96000
		l, r := spcNoise(1, 0.3, n), spcNoise(1, 0.3, n)
		in := spcRMS(l)
		spcRun(e, l, r, 64)
		s := make([]float32, n)
		m := make([]float32, n)
		for i := range s {
			s[i], m[i] = (l[i]-r[i])/2, (l[i]+r[i])/2
		}
		side, lvl := spcDB(spcRMS(s[9600:])/spcRMS(m[9600:])), spcDB(spcRMS(l[9600:])/in)
		t.Logf("%s side %.1f dB, level %.1f dB", typ, side, lvl)
		if side < -12 || math.Abs(lvl) > 4 {
			t.Errorf("%s: side %.1f dB, level %.1f dB", typ, side, lvl)
		}
	}
}

func TestUnivibeSweeps(t *testing.T) {
	e := spcMake(t, "univibe", Params{"rate": 1, "intensity": 1})
	n := 96000
	l, r := spcSine(700, 0.4, n), spcSine(700, 0.4, n)
	spcRun(e, l, r, 64)
	env := spcEnvelope(l[24000:])
	lo, hi := 9.0, 0.0
	for _, v := range env {
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	if f := spcRate(env); spcDB(hi/lo) < 6 || f < 0.9 || f > 4.2 {
		t.Errorf("throb %.1f dB deep at %.2f Hz", spcDB(hi/lo), f)
	}
}
