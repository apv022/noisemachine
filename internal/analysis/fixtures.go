package analysis

import (
	"math"

	"github.com/apv022/noisemachine/internal/audio"
)

// FixtureNote describes one sung/hummed note for synthetic test takes.
type FixtureNote struct {
	Start, Dur  float64
	Pitch       float64 // MIDI, may be fractional
	SlideFrom   float64 // MIDI pitch the note glides in from (0 = none)
	SlideTime   float64 // seconds of glide
	VibratoCts  float64 // vibrato depth in cents
	Amp         float64
	DipAt       float64 // seconds into the note where the level dips (re-articulation), 0 = none
}

// FixtureSpec builds a hum-like take: harmonic voice with formant tilt, soft attack,
// optional breath noise, background noise and silence.
type FixtureSpec struct {
	Rate     int
	Length   float64
	Notes    []FixtureNote
	NoiseDB  float64 // background noise level (dBFS), 0 = none
	Breaths  [][2]float64
	Seed     uint64
}

// MakeFixture renders a synthetic take.
func MakeFixture(s FixtureSpec) *audio.Buffer {
	if s.Rate == 0 {
		s.Rate = 48000
	}
	fs := float64(s.Rate)
	n := int(s.Length * fs)
	b := audio.NewBuffer(s.Rate, 1, n)
	out := b.Channels[0]
	rng := s.Seed*2654435761 + 1
	rnd := func() float64 {
		rng ^= rng << 13
		rng ^= rng >> 7
		rng ^= rng << 17
		return float64(rng>>11)/float64(1<<53)*2 - 1
	}
	for _, nt := range s.Notes {
		amp := nt.Amp
		if amp == 0 {
			amp = 0.3
		}
		i0 := int(nt.Start * fs)
		i1 := int((nt.Start + nt.Dur) * fs)
		var ph float64
		for i := i0; i < i1 && i < n; i++ {
			t := float64(i-i0) / fs
			p := nt.Pitch
			if nt.SlideFrom > 0 && t < nt.SlideTime {
				p = nt.SlideFrom + (nt.Pitch-nt.SlideFrom)*(t/nt.SlideTime)
			}
			if nt.VibratoCts > 0 {
				p += nt.VibratoCts / 100 * math.Sin(2*math.Pi*5.5*t) * math.Min(1, t/0.15)
			}
			f := 440 * math.Pow(2, (p-69)/12)
			ph += 2 * math.Pi * f / fs
			// voice-ish spectrum: harmonics with 1/k^1.3 roll-off and a formant bump
			var v float64
			for k := 1; k <= 12; k++ {
				fk := f * float64(k)
				if fk > fs/2-1000 {
					break
				}
				g := math.Pow(float64(k), -1.3)
				g *= 1 + 1.5*math.Exp(-math.Pow((fk-700)/300, 2))
				v += g * math.Sin(float64(k)*ph)
			}
			env := math.Min(1, t/0.03) * math.Min(1, (nt.Dur-t)/0.04)
			if nt.DipAt > 0 {
				d := math.Abs(t - nt.DipAt)
				if d < 0.05 {
					env *= 0.15 + 0.85*(d/0.05)
				}
			}
			out[i] += float32(amp * 0.5 * env * v)
		}
	}
	for _, br := range s.Breaths {
		i0, i1 := int(br[0]*fs), int(br[1]*fs)
		var lp float64
		for i := i0; i < i1 && i < n; i++ {
			t := float64(i-i0) / float64(i1-i0)
			lp += 0.3 * (rnd() - lp)
			out[i] += float32(0.08 * math.Sin(math.Pi*t) * lp)
		}
	}
	if s.NoiseDB != 0 {
		g := math.Pow(10, s.NoiseDB/20)
		for i := range out {
			out[i] += float32(g * rnd())
		}
	}
	return b
}
