package analysis

import (
	"math"

	"github.com/apv022/noisemachine/internal/audio"
)

// SungNote is one note of a synthetic singer.
type SungNote struct {
	Start, Dur float64
	Pitch      float64 // MIDI
	Vowel      byte    // a e i o u
	Vibrato    float64 // cents peak
	Rate       float64 // Hz, default 5.5
	Drift      float64 // cents moved over the note
	Scoop      float64 // semitones below at the attack
	Cons       float64 // seconds of noise ("s") before the vowel
	Amp        float64
}

var vowels = map[byte][5][2]float64{ // formant frequency and bandwidth
	'a': {{730, 80}, {1090, 90}, {2440, 120}, {3400, 180}, {4500, 250}},
	'e': {{530, 60}, {1840, 100}, {2480, 120}, {3500, 180}, {4500, 250}},
	'i': {{270, 60}, {2290, 100}, {3010, 130}, {3600, 180}, {4500, 250}},
	'o': {{570, 70}, {840, 80}, {2410, 120}, {3400, 180}, {4500, 250}},
	'u': {{300, 60}, {870, 80}, {2240, 120}, {3400, 180}, {4500, 250}},
}

// Sing renders a glottal pulse train through vowel resonances, with breath,
// jitter, vibrato, drift and unvoiced consonants. It is the test voice.
func Sing(fs int, length float64, breath float64, seed uint64, notes []SungNote) *audio.Buffer {
	b := audio.NewBuffer(fs, 1, int(length*float64(fs)))
	out := b.Channels[0]
	r := seed*2654435761 + 88172645463325252
	rnd := func() float64 {
		r ^= r << 13
		r ^= r >> 7
		r ^= r << 17
		return float64(r>>11)/float64(1<<53)*2 - 1
	}
	const over = 4
	F := float64(fs)
	for _, nt := range notes {
		amp := nt.Amp
		if amp == 0 {
			amp = 0.25
		}
		rate := nt.Rate
		if rate == 0 {
			rate = 5.5
		}
		if nt.Cons > 0 {
			hp := highpass(4500, 0.8, F)
			i0, n := int((nt.Start-nt.Cons)*F), int(nt.Cons*F)
			for i := 0; i < n; i++ {
				if k := i0 + i; k >= 0 && k < len(out) {
					out[k] += float32(0.35 * amp * math.Sin(math.Pi*float64(i)/float64(n)) * hp.run(rnd()))
				}
			}
		}
		fm, ok := vowels[nt.Vowel]
		if !ok {
			fm = vowels['a']
		}
		type res struct{ a, b, c, y1, y2 float64 }
		var rs [5]res
		for i, f := range fm {
			g := math.Exp(-math.Pi * f[1] / (F * over))
			c := -g * g
			bb := 2 * g * math.Cos(2*math.Pi*f[0]/(F*over))
			rs[i] = res{a: 1 - bb - c, b: bb, c: c}
		}
		var ph, jit, last, dc float64
		i0, n := int(nt.Start*F), int(nt.Dur*F)
		// decimating average chain is enough: the source has little above 6 kHz
		for i := 0; i < n; i++ {
			t := float64(i) / F
			p := nt.Pitch + nt.Drift/100*(t/nt.Dur-0.5)
			p += nt.Vibrato / 100 * math.Sin(2*math.Pi*rate*t) * math.Min(1, t/0.2)
			p -= nt.Scoop * math.Exp(-t/0.04)
			f := 440 * math.Exp2((p-69)/12) * (1 + jit)
			var acc float64
			for o := 0; o < over; o++ {
				ph += f / (F * over)
				if ph >= 1 {
					ph--
					jit = 0.0015 * rnd()
				}
				// Rosenberg pulse: open 40%, closing 16%
				g := 0.0
				if ph < 0.4 {
					g = 0.5 * (1 - math.Cos(math.Pi*ph/0.4))
				} else if ph < 0.56 {
					g = math.Cos(math.Pi / 2 * (ph - 0.4) / 0.16)
				}
				d := (g - last) * F * over / f * 0.05
				last = g
				d += breath * rnd() * 0.3
				for q := range rs {
					s := &rs[q]
					y := s.a*d + s.b*s.y1 + s.c*s.y2
					s.y2, s.y1 = s.y1, y
					d = y
				}
				acc += d
			}
			v := acc / over
			dc += 0.001 * (v - dc)
			env := math.Min(1, t/0.03) * math.Min(1, (nt.Dur-t)/0.05)
			if k := i0 + i; k >= 0 && k < len(out) {
				out[k] += float32(amp * env * (v - dc))
			}
		}
	}
	return b
}
