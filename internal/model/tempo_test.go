package model

import (
	"math"
	"testing"
)

func TestTempoRampRoundTrip(t *testing.T) {
	p := New("t")
	p.TempoPoints = []TempoPoint{{ID: "tp1", Beat: 0, BPM: 60, Ramp: true}, {ID: "tp2", Beat: 8, BPM: 120}, {ID: "tp3", Beat: 16, BPM: 90}}
	m := p.TempoMap()
	// integrate numerically
	sec := 0.0
	const d = 1e-4
	for b := 0.0; b < 8-d/2; b += d {
		sec += d * 60 / m.BPM(b+d/2)
	}
	if math.Abs(sec-m.Seconds(8)) > 1e-3 {
		t.Fatalf("ramp takes %.5f s, integral says %.5f", m.Seconds(8), sec)
	}
	for b := 0.0; b < 24; b += 0.37 {
		if x := m.Beat(m.Seconds(b)); math.Abs(x-b) > 1e-9 {
			t.Fatalf("beat %g came back as %g", b, x)
		}
	}
	if math.Abs(m.BPM(4)-90) > 1e-9 || m.BPM(20) != 90 {
		t.Fatal("wrong tempo")
	}
}

func TestMeterAndTuning(t *testing.T) {
	p := New("t")
	p.Meters = []*MeterPoint{{ID: "mp1", Beat: 8, Num: 3, Den: 4}, {ID: "mp2", Beat: 14, Num: 7, Den: 8}}
	if s, l := p.BarStart(12); s != 11 || l != 3 {
		t.Fatalf("bar %g len %g", s, l)
	}
	if s, l := p.BarStart(18); s != 17.5 || l != 3.5 {
		t.Fatalf("bar %g len %g", s, l)
	}
	et := &Tuning{RefNote: 69, RefHz: 440, Cents: []float64{100, 200, 300, 400, 500, 600, 700, 800, 900, 1000, 1100, 1200}}
	for n := 20.0; n < 110; n += 0.5 {
		want := 440 * math.Pow(2, (n-69)/12)
		if math.Abs(et.Hz(n)/want-1) > 1e-9 {
			t.Fatalf("note %g: %g want %g", n, et.Hz(n), want)
		}
	}
}
