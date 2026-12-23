package meter

import (
	"github.com/apv022/noisemachine/internal/audio"
	"math"
	"testing"
)

func TestStereoMeter(t *testing.T) {
	const rate = 48000
	b := audio.NewBuffer(rate, 2, 4*rate)
	for i := range b.Channels[0] {
		x := float32(math.Pow(10, -18./20) * math.Sin(2*math.Pi*1500*float64(i)/rate))
		b.Channels[0][i], b.Channels[1][i] = x, -x
	}
	m := New(rate, b.Frames())
	for i := 0; i < b.Frames(); i += 512 {
		m.Write(b.Channels[0][i:i+512], b.Channels[1][i:i+512])
	}
	f, s := m.Read(), m.Summary()
	a := audio.Analyze(b)
	if math.Abs(s.Integrated-a.LUFS) > .02 || math.Abs(s.TruePeak-a.TruePeakDBFS) > .01 || math.Abs(s.Range-a.LRA) > .02 || math.Abs(f.ShortTerm-s.Integrated) > .02 || math.Abs(f.Momentary-s.Integrated) > .02 {
		t.Fatal(f, s, a)
	}
	if math.Abs(f.K14+4) > .1 || math.Abs(f.VU) > .1 || f.Correlation > -.999 || f.Spectrum[38] != -18 {
		t.Fatal(f)
	}
}

func TestMeterWriteAllocations(t *testing.T) {
	m := New(48000, 48000*3)
	b := make([]float32, 1024)
	if n := testing.AllocsPerRun(100, func() { m.Write(b, b); m.Read() }); n != 0 {
		t.Fatal(n)
	}
}
