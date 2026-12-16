package analysis

import (
	"context"
	"fmt"
	"math"
	"testing"
)

type want struct {
	start float64
	pitch int
}

func run(t *testing.T, name string, spec FixtureSpec, exp []want, maxOnsetErr float64) *Result {
	t.Helper()
	b := MakeFixture(spec)
	res, err := Transcribe(context.Background(), b, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range res.Notes {
		got = append(got, fmt.Sprintf("%.3f-%.3f:%d(%.2f)", n.Start, n.End, n.Pitch, n.Confidence))
	}
	if len(res.Notes) != len(exp) {
		t.Fatalf("%s: got %d notes %v, want %d", name, len(res.Notes), got, len(exp))
	}
	var worst float64
	for i, w := range exp {
		n := res.Notes[i]
		if n.Pitch != w.pitch {
			t.Fatalf("%s: note %d pitch %d want %d (%v)", name, i, n.Pitch, w.pitch, got)
		}
		e := math.Abs(n.Start - w.start)
		worst = math.Max(worst, e)
		if e > maxOnsetErr {
			t.Fatalf("%s: note %d onset %.3f want %.3f (%v)", name, i, n.Start, w.start, got)
		}
	}
	t.Logf("%s: %d notes, worst onset error %.1f ms: %v", name, len(exp), worst*1000, got)
	return res
}

const onsetTol = 0.03

func TestSteadyNotes(t *testing.T) {
	run(t, "steady", FixtureSpec{Length: 3, Notes: []FixtureNote{{Start: 0.5, Dur: 0.6, Pitch: 60}, {Start: 1.5, Dur: 0.6, Pitch: 64}, {Start: 2.3, Dur: 0.5, Pitch: 67}}},
		[]want{{0.5, 60}, {1.5, 64}, {2.3, 67}}, onsetTol)
}

func TestLegato(t *testing.T) {
	// no gaps between notes
	run(t, "legato", FixtureSpec{Length: 2.4, Notes: []FixtureNote{{Start: 0.2, Dur: 0.5, Pitch: 57}, {Start: 0.7, Dur: 0.5, Pitch: 59}, {Start: 1.2, Dur: 0.5, Pitch: 60}, {Start: 1.7, Dur: 0.5, Pitch: 62}}},
		[]want{{0.2, 57}, {0.7, 59}, {1.2, 60}, {1.7, 62}}, 0.045)
}

func TestRepeatedPitch(t *testing.T) {
	// the same pitch re-articulated three times with level dips, no silence
	run(t, "repeated", FixtureSpec{Length: 2.2, Notes: []FixtureNote{{Start: 0.3, Dur: 1.5, Pitch: 62, DipAt: 0.5}, {Start: 1.8, Dur: 0.3, Pitch: 62}}},
		[]want{{0.3, 62}, {0.8, 62}, {1.8, 62}}, 0.05)
}

func TestSilenceAndNoiseGiveNothing(t *testing.T) {
	res := run(t, "silence", FixtureSpec{Length: 2}, nil, 0)
	if len(res.Warnings) == 0 {
		t.Fatal("expected a warning for a silent take")
	}
	run(t, "noise", FixtureSpec{Length: 2, NoiseDB: -30, Seed: 3}, nil, 0)
}

func TestBreathIgnored(t *testing.T) {
	run(t, "breath", FixtureSpec{Length: 2.5, Notes: []FixtureNote{{Start: 0.3, Dur: 0.6, Pitch: 65}, {Start: 1.6, Dur: 0.6, Pitch: 67}},
		Breaths: [][2]float64{{1.0, 1.45}}, NoiseDB: -60, Seed: 5},
		[]want{{0.3, 65}, {1.6, 67}}, onsetTol)
}

func TestNoisyTake(t *testing.T) {
	run(t, "noisy", FixtureSpec{Length: 2, Notes: []FixtureNote{{Start: 0.3, Dur: 0.6, Pitch: 55}, {Start: 1.1, Dur: 0.6, Pitch: 58}}, NoiseDB: -38, Seed: 7},
		[]want{{0.3, 55}, {1.1, 58}}, 0.04)
}

func TestVibrato(t *testing.T) {
	// ±60 cents vibrato must stay one note per pitch
	run(t, "vibrato", FixtureSpec{Length: 3, Notes: []FixtureNote{{Start: 0.3, Dur: 1.2, Pitch: 69, VibratoCts: 60}, {Start: 1.7, Dur: 1.0, Pitch: 67, VibratoCts: 60}}},
		[]want{{0.3, 69}, {1.7, 67}}, onsetTol)
}

func TestOctaveJumps(t *testing.T) {
	run(t, "octaves", FixtureSpec{Length: 2.4, Notes: []FixtureNote{{Start: 0.2, Dur: 0.5, Pitch: 48}, {Start: 0.8, Dur: 0.5, Pitch: 60}, {Start: 1.4, Dur: 0.5, Pitch: 72}, {Start: 1.9, Dur: 0.4, Pitch: 60}}},
		[]want{{0.2, 48}, {0.8, 60}, {1.4, 72}, {1.9, 60}}, onsetTol)
}

func TestSlides(t *testing.T) {
	// a glide from 57 into 64 then a held 64: the held target should be one note at 64
	res := run(t, "slide", FixtureSpec{Length: 2, Notes: []FixtureNote{{Start: 0.3, Dur: 0.5, Pitch: 57}, {Start: 0.8, Dur: 0.9, Pitch: 64, SlideFrom: 57, SlideTime: 0.15}}},
		[]want{{0.3, 57}, {0.8, 64}}, 0.17)
	if !res.Notes[1].Slide && res.Notes[1].Start < 0.85 {
		t.Log("slide target detected without slide flag (glide absorbed)")
	}
}

func TestLowRegister(t *testing.T) {
	run(t, "low", FixtureSpec{Length: 1.6, Notes: []FixtureNote{{Start: 0.2, Dur: 0.5, Pitch: 41}, {Start: 0.9, Dur: 0.5, Pitch: 43}}},
		[]want{{0.2, 41}, {0.9, 43}}, onsetTol)
}

func TestMelodyShortGaps(t *testing.T) {
	// a hummed phrase with ~50 ms breaths between notes
	notes := []FixtureNote{{Start: 0.25, Dur: 0.45, Pitch: 62, Amp: 0.5}, {Start: 0.75, Dur: 0.45, Pitch: 65, Amp: 0.5}, {Start: 1.25, Dur: 0.9, Pitch: 69, Amp: 0.5, VibratoCts: 30},
		{Start: 2.25, Dur: 0.45, Pitch: 67, Amp: 0.45}, {Start: 2.75, Dur: 0.4, Pitch: 65, Amp: 0.45}, {Start: 3.25, Dur: 0.7, Pitch: 62, Amp: 0.5}}
	var exp []want
	for _, n := range notes {
		exp = append(exp, want{n.Start, int(n.Pitch)})
	}
	run(t, "short-gaps", FixtureSpec{Rate: 44100, Length: 4.2, Seed: 7, NoiseDB: -55, Notes: notes}, exp, onsetTol)
}
