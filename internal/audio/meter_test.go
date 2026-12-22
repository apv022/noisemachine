package audio

import (
	"bytes"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

func tone(rate int, hz, amp, sec float64) *Buffer {
	b := NewBuffer(rate, 2, int(sec*float64(rate)))
	for i := range b.Channels[0] {
		v := float32(amp * math.Sin(2*math.Pi*hz*float64(i)/float64(rate)))
		b.Channels[0][i], b.Channels[1][i] = v, v
	}
	return b
}

func TestLoudnessKnownValues(t *testing.T) {
	// EBU Tech 3341: a stereo 1 kHz sine at -23 dBFS reads -23 LUFS.
	for _, rate := range []int{44100, 48000, 96000, 22050} {
		for _, lv := range []float64{-23, -33} {
			if got := Loudness(tone(rate, 1000, math.Pow(10, lv/20), 20)); math.Abs(got-lv) > .05 {
				t.Errorf("%d Hz: %g dBFS reads %g LUFS", rate, lv, got)
			}
		}
	}
	// Case 3: gating ignores the quiet ends.
	b := tone(48000, 1000, math.Pow(10, -36./20), 10)
	loud := tone(48000, 1000, math.Pow(10, -23./20), 60)
	for c := range b.Channels {
		tail := b.Channels[c]
		b.Channels[c] = append(append(append([]float32{}, tail...), loud.Channels[c]...), tail...)
	}
	if got := Loudness(b); math.Abs(got+23) > .1 {
		t.Errorf("gated programme reads %g", got)
	}
	// Tech 3342 case 1: 20 s at -20 then 20 s at -30 is 10 LU of range.
	b = tone(48000, 1000, .1, 20)
	q := tone(48000, 1000, math.Pow(10, -30./20), 20)
	for c := range b.Channels {
		b.Channels[c] = append(b.Channels[c], q.Channels[c]...)
	}
	if got := Analyze(b).LRA; math.Abs(got-10) > .5 {
		t.Errorf("range %g LU, want 10", got)
	}
	if got := Loudness(NewBuffer(48000, 2, 48000)); got != -70 {
		t.Errorf("silence reads %g", got)
	}
}

func TestTruePeakBetweenSamples(t *testing.T) {
	// fs/4 at 45 degrees: every sample is 3 dB under the real peak.
	b := NewBuffer(48000, 2, 48000)
	for i := range b.Channels[0] {
		v := float32(.5 * math.Sin(math.Pi/2*float64(i)+math.Pi/4))
		b.Channels[0][i], b.Channels[1][i] = v, v
	}
	st := Analyze(b)
	if math.Abs(st.TruePeakDBFS+6.02) > .1 || math.Abs(st.PeakDBFS+9.03) > .05 {
		t.Errorf("true peak %.2f, sample peak %.2f", st.TruePeakDBFS, st.PeakDBFS)
	}
}

func music(rate int, sec float64, seed int64) *Buffer {
	r := rand.New(rand.NewSource(seed))
	b := NewBuffer(rate, 2, int(sec*float64(rate)))
	lp := [2]float64{}
	for i := range b.Channels[0] {
		t := float64(i) / float64(rate)
		env := .15 + .85*math.Exp(-6*math.Mod(t, .5))
		swell := .2 + .8*math.Pow(math.Sin(math.Pi*t/sec), 2)
		for c := range b.Channels {
			lp[c] += .3 * (r.NormFloat64()*.3 - lp[c])
			x := lp[c]*env + .3*math.Sin(2*math.Pi*110*t) + .1*math.Sin(2*math.Pi*(1760+float64(c)*7)*t)*env
			b.Channels[c][i] = float32(x * swell)
		}
	}
	return b
}

func TestMeterAgainstFFmpeg(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	for _, rate := range []int{44100, 48000, 96000} {
		b := music(rate, 25, 3)
		p := filepath.Join(t.TempDir(), "a.wav")
		var bb bytes.Buffer
		EncodeWAV(&bb, b, EncodeOptions{BitDepth: 32})
		os.WriteFile(p, bb.Bytes(), 0o600)
		out, err := exec.Command(ff, "-hide_banner", "-nostats", "-i", p, "-af", "ebur128=peak=true:framelog=quiet", "-f", "null", "-").CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		get := func(name string) float64 {
			all := regexp.MustCompile(name+`:\s+(-?[\d.]+)`).FindAllSubmatch(out, -1)
			if len(all) == 0 {
				t.Fatalf("no %s in %s", name, out)
			}
			v, _ := strconv.ParseFloat(string(all[len(all)-1][1]), 64)
			return v
		}
		st := Analyze(b)
		t.Logf("%d: ours I %.2f LRA %.2f TP %.2f; ffmpeg I %.1f LRA %.1f TP %.1f", rate, st.LUFS, st.LRA, st.TruePeakDBFS, get("I"), get("LRA"), get("Peak"))
		if math.Abs(st.LUFS-get("I")) > .11 || math.Abs(st.LRA-get("LRA")) > .3 || math.Abs(st.TruePeakDBFS-get("Peak")) > .15 {
			t.Errorf("%d Hz: differs from ffmpeg", rate)
		}
	}
}

func power(xs []float32) float64 {
	var s float64
	for _, v := range xs {
		s += float64(v) * float64(v)
	}
	return s / float64(len(xs))
}

// residual removes the best-fitting sine and returns what is left in dB.
func residual(xs []float32, w float64) float64 {
	var a, b, sc, cc, ss float64
	for i, v := range xs {
		s, c := math.Sincos(w * float64(i))
		a += float64(v) * s
		b += float64(v) * c
		ss += s * s
		cc += c * c
		sc += s * c
	}
	det := ss*cc - sc*sc
	p, q := (a*cc-b*sc)/det, (b*ss-a*sc)/det
	var e float64
	for i, v := range xs {
		s, c := math.Sincos(w * float64(i))
		d := float64(v) - p*s - q*c
		e += d * d
	}
	return 10 * math.Log10(e/float64(len(xs))/power(xs)+1e-20)
}

func TestResamplerQuality(t *testing.T) {
	for _, r := range [][2]int{{48000, 44100}, {44100, 48000}, {96000, 44100}, {44100, 96000}, {48000, 47999}, {22050, 48000}, {192000, 48000}} {
		from, to := r[0], r[1]
		low := float64(min(from, to))
		for _, hz := range []float64{100, 1000, .40 * low, .45 * low} {
			in := tone(from, hz, .5, 1)
			out := Resample(in, to).Channels[0]
			if want := int(math.Ceil(float64(in.Frames()) * float64(to) / float64(from))); len(out) != want {
				t.Fatalf("%d to %d: %d frames, want %d", from, to, len(out), want)
			}
			mid := out[len(out)/4 : len(out)*3/4]
			gain := 10 * math.Log10(power(mid)/.125)
			res := residual(mid, 2*math.Pi*hz/float64(to))
			if math.Abs(gain) > .01 || res > -110 {
				t.Errorf("%d to %d at %g Hz: gain %.3f dB, residue %.1f dB", from, to, hz, gain, res)
			}
			// Phase: the output lines up with the input.
			for _, k := range []int{len(out) / 2, len(out)/2 + 7} {
				want := .5 * math.Sin(2*math.Pi*hz*float64(k)/float64(to))
				if math.Abs(float64(out[k])-want) > 1e-3 {
					t.Errorf("%d to %d at %g Hz: sample %d is %g, want %g", from, to, hz, k, out[k], want)
				}
			}
		}
		if to < from {
			hz := float64(to)/2 + 100
			if hz < float64(from)/2 {
				out := Resample(tone(from, hz, .5, 1), to).Channels[0]
				if lv := 10 * math.Log10(power(out[len(out)/4:len(out)*3/4])/.125); lv > -110 {
					t.Errorf("%d to %d: %g Hz aliases at %.1f dB", from, to, hz, lv)
				}
			}
		}
	}
}

func TestResamplerBlockSizes(t *testing.T) {
	in := music(48000, .3, 9)
	want := Resample(in, 44100)
	r := NewResampler(48000, 44100, 2)
	var got []float32
	rnd := rand.New(rand.NewSource(1))
	for i := 0; i < in.Frames(); {
		n := min(in.Frames()-i, 1+rnd.Intn(700))
		got = append(got, r.Process([][]float32{in.Channels[0][i : i+n], in.Channels[1][i : i+n]})[0]...)
		i += n
	}
	got = append(got, r.Flush()[0]...)
	if len(got) != want.Frames() {
		t.Fatalf("%d frames, want %d", len(got), want.Frames())
	}
	for i := range got {
		if got[i] != want.Channels[0][i] {
			t.Fatalf("sample %d differs", i)
		}
	}
}

func TestPeakLimiter(t *testing.T) {
	for _, rate := range []int{44100, 96000} {
		b := music(rate, 4, 5)
		for c := range b.Channels {
			for i := range b.Channels[c] {
				b.Channels[c][i] *= 3
			}
		}
		l := NewPeakLimiter(rate, 2, -1, 80)
		out := &Buffer{SampleRate: rate, Channels: make([][]float32, 2)}
		rnd := rand.New(rand.NewSource(2))
		add := func(x [][]float32) {
			for c := range x {
				out.Channels[c] = append(out.Channels[c], x[c]...)
			}
		}
		for i := 0; i < b.Frames(); {
			n := min(b.Frames()-i, 1+rnd.Intn(900))
			add(l.Process([][]float32{b.Channels[0][i : i+n], b.Channels[1][i : i+n]}))
			i += n
		}
		add(l.Flush())
		if out.Frames() != b.Frames() {
			t.Fatalf("%d frames, want %d", out.Frames(), b.Frames())
		}
		st := Analyze(out)
		if st.TruePeakDBFS > -.98 || st.TruePeakDBFS < -1.6 {
			t.Errorf("%d Hz: true peak %.3f, want just under -1", rate, st.TruePeakDBFS)
		}
		if Analyze(b).TruePeakDBFS < 3 {
			t.Error("test signal is not hot enough")
		}
	}
	// Quiet audio passes unchanged.
	b := music(48000, 1, 6)
	l := NewPeakLimiter(48000, 2, 20, 80)
	a := append([]float32{}, l.Process(b.Channels)[0]...)
	a = append(a, l.Flush()[0]...)
	for i := range a {
		if a[i] != b.Channels[0][i] {
			t.Fatalf("sample %d changed", i)
		}
	}
}

func BenchmarkMeter(b *testing.B) {
	x := music(48000, 1, 1)
	for i := 0; i < b.N; i++ {
		NewLoudnessMeter(48000, 2).Write(x.Channels)
	}
}

func BenchmarkResample(b *testing.B) {
	x := music(48000, 1, 1)
	for i := 0; i < b.N; i++ {
		Resample(x, 44100)
	}
}

func BenchmarkPeakLimiter(b *testing.B) {
	x := music(48000, 1, 1)
	for i := 0; i < b.N; i++ {
		NewPeakLimiter(48000, 2, -12, 80).Process(x.Channels)
	}
}
