package analysis

import (
	"context"
	"math"
	"testing"
)

func voice() []SungNote {
	return []SungNote{
		{Start: 0.3, Dur: 0.8, Pitch: 57.3, Vowel: 'a', Vibrato: 40, Cons: 0.12},
		{Start: 1.25, Dur: 0.5, Pitch: 60.2, Vowel: 'e', Scoop: 1},
		{Start: 1.75, Dur: 0.7, Pitch: 64.1, Vowel: 'o', Drift: 40},
		{Start: 2.6, Dur: 1.0, Pitch: 62, Vowel: 'i', Vibrato: 70, Cons: 0.1},
		{Start: 3.8, Dur: 0.6, Pitch: 69.4, Vowel: 'u'},
		{Start: 4.5, Dur: 0.6, Pitch: 45.0, Vowel: 'a'},
	}
}

func TestTrackAndNotes(t *testing.T) {
	ns := voice()
	b := Sing(48000, 5.3, 0.01, 3, ns)
	pt, err := TrackPitch(context.Background(), b, TrackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range ns {
		var worst float64
		for s := n.Start + 0.1; s < n.Start+n.Dur-0.06; s += 0.005 {
			x := s - n.Start
			want := n.Pitch + n.Drift/100*(x/n.Dur-0.5) + n.Vibrato/100*math.Sin(2*math.Pi*5.5*x)*math.Min(1, x/0.2) - n.Scoop*math.Exp(-x/0.04)
			worst = math.Max(worst, math.Abs(pt.At(s)-want))
		}
		if worst > 0.25 {
			t.Errorf("note %.1f: pitch off by %.0f cents", n.Pitch, worst*100)
		}
	}
	if pt.At(0.22) != 0 || pt.At(1.17) != 0 || pt.At(5.2) != 0 {
		t.Error("consonant or silence was given a pitch")
	}
	segs := pt.Notes(0)
	if len(segs) != len(ns) {
		t.Fatalf("found %d notes: %+v", len(segs), segs)
	}
	for i, s := range segs {
		if math.Abs(s.Pitch-ns[i].Pitch) > 0.15 || math.Abs(s.Start-ns[i].Start) > 0.05 || math.Abs(s.End-ns[i].Start-ns[i].Dur) > 0.06 {
			t.Errorf("note %d: %+v want %+v", i, s, ns[i])
		}
	}
}

func TestDetector(t *testing.T) {
	ns := voice()
	b := Sing(48000, 5.3, 0.01, 3, ns)
	d := NewDetector(48000, 70, 1100)
	bad, total := 0, 0
	for i, v := range b.Channels[0] {
		if !d.Push(float64(v)) {
			continue
		}
		at := float64(i-d.Centre) / 48000
		for _, n := range ns {
			x := at - n.Start
			if x < 0.08 || x > n.Dur-0.05 {
				continue
			}
			want := n.Pitch + n.Drift/100*(x/n.Dur-0.5) + n.Vibrato/100*math.Sin(2*math.Pi*5.5*x)*math.Min(1, x/0.2) - n.Scoop*math.Exp(-x/0.04)
			total++
			if d.Hz == 0 || math.Abs(69+12*math.Log2(d.Hz/440)-want) > 0.2 {
				bad++
				if bad%8 == 0 {
					t.Logf("%.3f want %.2f got %.2f cl %.2f", at, want, 69+12*math.Log2(d.Hz/440), d.Clarity)
				}
			}
		}
	}
	t.Logf("%d of %d live readings off by more than 20 cents, latency %d", bad, total, d.Centre)
	if bad*50 > total {
		t.Fatal("live detector is not reliable")
	}
	if n := testing.AllocsPerRun(2000, func() { d.Push(0.1) }); n != 0 {
		t.Fatalf("Push allocates %g", n)
	}
}

func BenchmarkDetector(b *testing.B) {
	d := NewDetector(48000, 70, 1100)
	x := Sing(48000, 1, 0.01, 3, []SungNote{{Dur: 1, Pitch: 60, Vowel: 'a'}}).Channels[0]
	for i := 0; i < b.N; i++ {
		for _, v := range x {
			d.Push(float64(v))
		}
	}
}
