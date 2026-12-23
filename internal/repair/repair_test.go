package repair

import (
	"context"
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/audio"
)

func sung() *audio.Buffer {
	return analysis.Sing(48000, 3, 0.004, 11, []analysis.SungNote{{Start: 0.2, Dur: 1.1, Pitch: 57, Vowel: 'a', Vibrato: 30, Cons: 0.1}, {Start: 1.5, Dur: 1.2, Pitch: 62, Vowel: 'o', Cons: 0.1}})
}

func snr(ref, x []float32) float64 {
	var s, d float64
	for i := range ref {
		s += float64(ref[i]) * float64(ref[i])
		e := float64(ref[i] - x[i])
		d += e * e
	}
	return 10 * math.Log10(s/(d+1e-20))
}

func TestDeclipRestoresPeaks(t *testing.T) {
	ref := sung()
	x := append([]float32{}, ref.Channels[0]...)
	var pk float32
	for _, v := range x {
		pk = max(pk, v, -v)
	}
	lim := pk * 0.5
	for i, v := range x {
		x[i] = max(-lim, min(lim, v))
	}
	if l, _ := FindClipping(ref.Channels[0]); l != 0 {
		t.Fatal("clean voice reported as clipped")
	}
	out, n, peak, err := Declip(context.Background(), &audio.Buffer{SampleRate: 48000, Channels: [][]float32{x}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, after := snr(ref.Channels[0], x), snr(ref.Channels[0], out.Channels[0])
	t.Logf("%d peaks, SNR %.1f to %.1f dB, peak %.2f of %.2f", n, before, after, peak, pk)
	if after < before+8 {
		t.Fatal("peaks were not restored")
	}
}

func TestClicksAreMendedAndVoiceKept(t *testing.T) {
	ref := sung()
	run := func(x []float32) int {
		ar := NewAR(2048, 160)
		b := make([]float64, 2048)
		n := 0
		for s := 0; s+2048 <= len(x); s += 1024 {
			for i := range b {
				b[i] = float64(x[s+i])
			}
			n += ar.Clicks(b, 512, 1536, ClickOptions{Threshold: 7, MaxLen: 80, Passes: 2})
			for i := 512; i < 1536+100; i++ {
				x[s+i] = float32(b[i])
			}
		}
		return n
	}
	clean := append([]float32{}, ref.Channels[0]...)
	if n := run(clean); snr(ref.Channels[0], clean) < 38 {
		t.Fatalf("clean voice damaged: %d fixes, %.1f dB", n, snr(ref.Channels[0], clean))
	}
	x := append([]float32{}, ref.Channels[0]...)
	made := 0
	for i := 3000; i+30 < len(x); i += 4111 {
		if s := float64(i) / 48000; s > 0.08 && s < 0.21 || s > 1.38 && s < 1.51 {
			continue // hidden by the consonant
		}
		for k := 0; k < 3+made%12; k++ {
			x[i+k] += float32(0.25 * math.Pow(-0.7, float64(k)))
		}
		made++
	}
	before := snr(ref.Channels[0], x)
	n := run(x)
	after := snr(ref.Channels[0], x)
	t.Logf("%d clicks, %d mended, SNR %.1f to %.1f dB", made, n, before, after)
	var worst float64
	for i := range x {
		worst = math.Max(worst, math.Abs(float64(x[i]-ref.Channels[0][i])))
	}
	if after < before+6 || worst > 0.05 {
		t.Fatal("clicks remain")
	}
}

func TestFindHum(t *testing.T) {
	b := sung()
	if h := FindHum(b); h.Hz != 0 {
		t.Fatalf("hum found in a clean voice: %+v", h)
	}
	for i := range b.Channels[0] {
		s := float64(i) / 48000
		for h := 1; h <= 5; h++ {
			b.Channels[0][i] += float32(0.004 / float64(h) * math.Sin(2*math.Pi*49.9*float64(h)*s))
		}
	}
	h := FindHum(b)
	t.Logf("%+v", h)
	if math.Abs(h.Hz-49.9) > 0.15 || h.Harmonics < 3 {
		t.Fatal("missed the hum")
	}
}

func TestLearnMeasuresDensity(t *testing.T) {
	b := audio.NewBuffer(48000, 1, 96000)
	r := uint64(5)
	for i := range b.Channels[0] {
		r ^= r << 13
		r ^= r >> 7
		r ^= r << 17
		b.Channels[0][i] = 0.1 * float32(float64(r>>11)/(1<<53)*2-1)
	}
	want := 10 * math.Log10(0.01/3/24000)
	for _, p := range [][]float64{Learn(b), LearnQuiet(b)} {
		for _, k := range []int{20, 100, 200} {
			if math.Abs(p[k]-want) > 2.5 {
				t.Fatalf("bin %d reads %.1f dB, want %.1f", k, p[k], want)
			}
		}
	}
}
