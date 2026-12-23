package dsp

import (
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/repair"
)

func vocNoise(b *audio.Buffer, level float64, seed uint64) *audio.Buffer {
	r := NewRand(seed)
	out := audio.NewBuffer(b.SampleRate, 1, b.Frames())
	lp := 0.0
	for i := range out.Channels[0] {
		w := r.Bipolar()
		lp += 0.2 * (w - lp)
		out.Channels[0][i] = float32(level * (0.4*w + lp))
	}
	return out
}

func mixBuf(a, b *audio.Buffer) *audio.Buffer {
	out := audio.NewBuffer(a.SampleRate, 1, a.Frames())
	for i := range out.Channels[0] {
		out.Channels[0][i] = a.Channels[0][i] + b.Channels[0][i]
	}
	return out
}

func vocRMSDB(b *audio.Buffer, from, to float64) float64 {
	var s, n float64
	for i := int(from * float64(b.SampleRate)); i < int(to*float64(b.SampleRate)) && i < b.Frames(); i++ {
		s += float64(b.Channels[0][i]) * float64(b.Channels[0][i])
		n++
	}
	return 10 * math.Log10(s/n+1e-20)
}

func fxOf(t *testing.T, typ string, fs float64) Effect {
	fx, err := NewEffect(typ, fs, 1)
	if err != nil {
		t.Fatal(err)
	}
	return fx
}

func takeWithGaps(fs int) *audio.Buffer {
	return analysis.Sing(fs, 5, 0.004, 21, []analysis.SungNote{{Start: 1.5, Dur: 1.2, Pitch: 57, Vowel: 'a', Vibrato: 30, Cons: 0.1}, {Start: 3.3, Dur: 1.2, Pitch: 62, Vowel: 'e', Cons: 0.1}})
}

func TestDenoiseProfileAndListening(t *testing.T) {
	voice := takeWithGaps(48000)
	noisy := mixBuf(voice, vocNoise(voice, 0.01, 4))
	head := &audio.Buffer{SampleRate: 48000, Channels: [][]float32{noisy.Channels[0][:48000]}}
	for _, learned := range []bool{true, false} {
		fx := NewDenoise(48000)
		p := vocParams("denoise", map[string]float64{"reduction": 24})
		if learned {
			fx.SetData(map[string][]float64{"profile": repair.Learn(head)})
		} else {
			p["mode"] = 1
		}
		out := vocRun(fx, p, nil, noisy)
		gap := vocRMSDB(noisy, 2.85, 3.1) - vocRMSDB(out, 2.85, 3.1)
		level := vocRMSDB(out, 1.6, 2.6) - vocRMSDB(voice, 1.6, 2.6)
		s0, s1 := -nullDB(voice, noisy, 1.6, 2.6), -nullDB(voice, out, 1.6, 2.6)
		t.Logf("learned %v: noise in gaps falls %.1f dB, voice level %+.2f dB, voice SNR %.1f to %.1f dB", learned, gap, level, s0, s1)
		if gap < 17 || math.Abs(level) > 0.6 || s1 < s0+2 {
			t.Fatal("poor noise reduction")
		}
	}
	// no noise to remove: a clean voice comes through
	fx := NewDenoise(48000)
	out := vocRun(fx, vocParams("denoise", map[string]float64{"reduction": 0}), nil, voice)
	if db := nullDB(voice, out, 0.2, 4.8); db > -110 {
		t.Fatalf("zero reduction changes the sound: %.0f dB", db)
	}
}

func TestVoiceDenoise(t *testing.T) {
	for _, fs := range []int{48000, 44100, 96000} {
		voice := takeWithGaps(fs)
		fx := NewVoiceDenoise(float64(fs))
		// delay is right when the dry path and the wet path line up
		wet := vocRun(NewVoiceDenoise(float64(fs)), vocParams("voicedenoise", nil), nil, voice)
		best, at := -1.0, 0
		for d := -40; d <= 40; d++ {
			var xy float64
			for i := fs * 16 / 10; i < fs*26/10; i++ {
				xy += float64(voice.Channels[0][i]) * float64(wet.Channels[0][i+d])
			}
			if xy > best {
				best, at = xy, d
			}
		}
		noisy := mixBuf(voice, vocNoise(voice, 0.01, 4))
		out := vocRun(fx, vocParams("voicedenoise", nil), nil, noisy)
		gap := vocRMSDB(noisy, 0.6, 1.3) - vocRMSDB(out, 0.6, 1.3)
		loss := vocRMSDB(voice, 1.7, 2.6) - vocRMSDB(out, 1.7, 2.6)
		t.Logf("%d Hz: latency %d, misaligned by %d samples, noise falls %.1f dB, voice loses %.1f dB", fs, fx.Latency(), at, gap, loss)
		if at < -2 || at > 2 || gap < 18 || loss > 4 {
			t.Error("voice denoise is off")
		}
		dry := vocRun(NewVoiceDenoise(float64(fs)), vocParams("voicedenoise", map[string]float64{"amount": 0}), nil, noisy)
		if db := nullDB(noisy, dry, 0, 4.9); db > -130 {
			t.Errorf("amount 0 changes the sound: %.0f dB", db)
		}
	}
}

func TestDehumNotches(t *testing.T) {
	fx := &Dehum{fs: 48000}
	b := audio.NewBuffer(48000, 1, 48000*4)
	tone := func(hz float64) float64 {
		for i := range b.Channels[0] {
			b.Channels[0][i] = float32(0.2 * math.Sin(2*math.Pi*hz*float64(i)/48000))
		}
		fx = &Dehum{fs: 48000}
		return vocRMSDB(vocRun(fx, vocParams("dehum", nil), nil, b), 3, 4) - vocRMSDB(b, 3, 4)
	}
	for _, c := range []struct{ hz, lo, hi float64 }{{50, -60, -35}, {150, -60, -35}, {400, -60, -35}, {75, -1, 0.1}, {220, -1, 0.1}, {1000, -0.1, 0.1}} {
		g := tone(c.hz)
		t.Logf("%g Hz: %.1f dB", c.hz, g)
		if g < c.lo || g > c.hi {
			t.Errorf("%g Hz out of range", c.hz)
		}
	}
}

func TestDeclickLive(t *testing.T) {
	voice := takeWithGaps(48000)
	x := mixBuf(voice, audio.NewBuffer(48000, 1, voice.Frames()))
	n := 0
	for i := 5000; i+20 < x.Frames(); i += 6007 {
		if s := float64(i) / 48000; s > 1.38 && s < 1.52 || s > 3.18 && s < 3.32 {
			continue
		}
		for k := 0; k < 6; k++ {
			x.Channels[0][i+k] += float32(0.3 * math.Pow(-0.6, float64(k)))
		}
		n++
	}
	fx := NewDeclick(48000)
	out := vocRun(fx, vocParams("declick", nil), nil, x)
	a, b := -nullDB(voice, x, 0, 4.9), -nullDB(voice, out, 0, 4.9)
	t.Logf("%d clicks, %g mended (both channels), SNR %.1f to %.1f dB", n, fx.Report()["count"], a, b)
	if b < a+15 {
		t.Fatal("clicks remain")
	}
	clean := vocRun(NewDeclick(48000), vocParams("declick", nil), nil, voice)
	if db := nullDB(voice, clean, 0, 4.9); db > -45 {
		t.Fatalf("clean voice changed: %.1f dB", db)
	}
}

func TestDereverbShortensTail(t *testing.T) {
	voice := takeWithGaps(48000)
	// exponential noise room, 0.8 s
	r := NewRand(3)
	ir := make([]float64, 48000*8/10)
	for i := range ir {
		ir[i] = r.Bipolar() * 0.02 * math.Exp(-6.9*float64(i)/48000/0.8)
	}
	n := 48000 * 5
	fft := newConv(ir, voice.Channels[0][:n])
	wet := audio.NewBuffer(48000, 1, n)
	for i := range wet.Channels[0] {
		wet.Channels[0][i] = voice.Channels[0][i] + float32(fft[i])
	}
	out := vocRun(NewDereverb(48000), vocParams("dereverb", map[string]float64{"decay": 0.8}), nil, wet)
	tail := vocRMSDB(wet, 2.8, 3.1) - vocRMSDB(out, 2.8, 3.1)
	loss := vocRMSDB(wet, 1.6, 2.6) - vocRMSDB(out, 1.6, 2.6)
	t.Logf("tail falls %.1f dB, voice %.1f dB", tail, loss)
	if tail < 10 || loss > 2.5 {
		t.Fatal("dereverb is weak or eats the voice")
	}
}

func newConv(h []float64, x []float32) []float64 {
	out := make([]float64, len(x))
	// plain sparse convolution is enough for a test: every 7th tap
	for k := 0; k < len(h); k += 7 {
		g := h[k] * math.Sqrt(7)
		for i := k; i < len(x); i++ {
			out[i] += g * float64(x[i-k])
		}
	}
	return out
}

func TestDebreathFindsBreathsOnly(t *testing.T) {
	voice := takeWithGaps(48000)
	x := mixBuf(voice, audio.NewBuffer(48000, 1, voice.Frames()))
	r := NewRand(8)
	var lp, hp SVF
	c1, c2 := NewSVFCoef(3500, 0, 48000), NewSVFCoef(700, 0, 48000)
	for i := 0; i < 48000*32/100; i++ { // 0.32 s breath from 2.8 s
		w := hp.Process(lp.Process(r.Bipolar(), c1, 1), c2, 2)
		x.Channels[0][48000*28/10+i] += float32(0.02 * math.Sin(math.Pi*float64(i)/(48000*0.32)) * w)
	}
	out := vocRun(NewDebreath(48000), vocParams("debreath", nil), nil, x)
	br := vocRMSDB(x, 2.86, 3.06) - vocRMSDB(out, 2.86, 3.06)
	cons := vocRMSDB(x, 3.22, 3.29) - vocRMSDB(out, 3.22, 3.29)
	v := nullDB(x, out, 1.45, 2.65)
	t.Logf("breath falls %.1f dB, consonant %.1f dB, voice null %.0f dB", br, cons, v)
	if br < 12 || cons > 1 || v > -60 {
		t.Fatal("breath control hits the wrong thing")
	}
}

func TestDeplosive(t *testing.T) {
	voice := takeWithGaps(48000)
	x := mixBuf(voice, audio.NewBuffer(48000, 1, voice.Frames()))
	for i := 0; i < 48000*7/100; i++ {
		s := float64(i) / 48000
		x.Channels[0][48000*143/100+i] += float32(0.5 * math.Sin(2*math.Pi*45*s) * math.Exp(-s/0.025))
	}
	out := vocRun(NewDeplosive(48000), vocParams("deplosive", nil), nil, x)
	pop := vocRMSDB(x, 1.43, 1.5) - vocRMSDB(out, 1.43, 1.5)
	v := nullDB(x, out, 1.75, 2.65)
	t.Logf("pop falls %.1f dB, voice null %.0f dB", pop, v)
	if pop < 9 || v > -90 {
		t.Fatal("pop removal is off")
	}
}

func BenchmarkDenoise(b *testing.B)      { benchVoc(b, "denoise", nil) }
func BenchmarkVoiceDenoise(b *testing.B) { benchVoc(b, "voicedenoise", nil) }
func BenchmarkDereverb(b *testing.B)     { benchVoc(b, "dereverb", nil) }
func BenchmarkDehum(b *testing.B)        { benchVoc(b, "dehum", nil) }
func BenchmarkDeclick(b *testing.B)      { benchVoc(b, "declick", nil) }
func BenchmarkDebreath(b *testing.B)     { benchVoc(b, "debreath", nil) }
func BenchmarkDeplosive(b *testing.B)    { benchVoc(b, "deplosive", nil) }
