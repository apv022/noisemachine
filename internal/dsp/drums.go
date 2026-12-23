package dsp

import (
	"math"

	"github.com/apv022/noisemachine/internal/catalog"
)

// Drums is a synthesised drum kit. Notes map to pieces via General MIDI.
type Drums struct {
	studio bool
	fs     float64
	p      Params
	voices []*drumVoice
	seed   uint64
	count  uint64
}

type drumVoice struct {
	piece      string
	t          int
	vel        float64
	tune       float64
	decay      float64
	tone       float64
	level      float64
	pl, pr     float64
	ph         [6]float64
	ph2        float64
	rng        *Rand
	f1, f2, f3 SVF
	hp         Biquad
	bp         Biquad
	done       bool
	choke      float64
}

var metalRatios = [6]float64{1, 1.4836, 1.8015, 2.5476, 2.6326, 3.9013}

// NewDrums creates a kit.
func NewDrums(fs float64, seed uint64) *Drums { return &Drums{fs: fs, seed: seed, p: Params{}} }

// SetParams updates kit parameters.
func (d *Drums) SetParams(p Params) { d.p = p }

// NoteOn triggers a piece.
func (d *Drums) NoteOn(id, pitch int, vel float64) {
	piece := catalog.DrumPieceForNote(pitch)
	if piece == "" {
		return
	}
	d.count++
	p := d.p
	velAmt := p.Get("velocity.amount", 0.8)
	v := &drumVoice{
		piece: piece, vel: 1 - velAmt + velAmt*vel,
		tune: p.Get(piece+".tune", 0), decay: p.Get(piece+".decay", 1),
		tone: p.Get(piece+".tone", 0.5), level: p.Get(piece+".level", 0.8),
		rng:   NewRand(Hash(d.seed, d.count, uint64(pitch))),
		choke: 1,
	}
	if d.studio {
		v.tune += p.Get("scatter", 0) * v.rng.Bipolar()
	}
	v.pl, v.pr = PanGains(p.Get(piece+".pan", 0))
	if piece == "chh" && p.Get("chokeHats", 1) >= 0.5 {
		for _, o := range d.voices {
			if o.piece == "ohh" && !o.done {
				o.choke = 0.999 // fast fade
			}
		}
	}
	fs := d.fs
	switch piece {
	case "chh", "ohh", "crash", "ride":
		f := 7000 + 5000*v.tone
		if piece == "ride" {
			f = 4000 + 4000*v.tone
		}
		v.hp.SetRBJ("hp", f*math.Pow(2, v.tune/24), 0.7, 0, fs)
		v.bp.SetRBJ("peak", 10000*math.Pow(2, v.tune/24), 1.2, 6, fs)
	case "snare":
		v.hp.SetRBJ("hp", 1200+2500*v.tone, 0.7, 0, fs)
	case "clap":
		v.bp.SetRBJ("peak", 1100*math.Pow(2, v.tune/12), 2, 12, fs)
		v.hp.SetRBJ("hp", 700, 0.7, 0, fs)
	case "cowbell":
		v.bp.SetRBJ("peak", 2600, 1.5, 9, fs)
	case "rim":
		v.bp.SetRBJ("peak", 1700*math.Pow(2, v.tune/12), 3, 12, fs)
	}
	// reuse finished voices to bound allocation
	for i, o := range d.voices {
		if o.done {
			d.voices[i] = v
			return
		}
	}
	if len(d.voices) < 64 {
		d.voices = append(d.voices, v)
	} else {
		d.voices[d.count%64] = v
	}
}

// NoteOff is ignored: drum hits are one-shots.
func (d *Drums) NoteOff(id int) {}

// AllOff silences nothing abruptly; hits ring out.
func (d *Drums) AllOff() {}

// Active reports ringing hits.
func (d *Drums) Active() bool {
	for _, v := range d.voices {
		if !v.done {
			return true
		}
	}
	return false
}

// Process renders the kit (adding into l, r).
func (d *Drums) Process(l, r []float32) {
	d.process(l, r, nil)
}

type studioKit struct{ *Drums }

func init() {
	RegisterInstrument("drumkit2", func(fs float64, seed uint64, _ []SampleZone) Instrument {
		d := NewDrums(fs, seed)
		d.studio = true
		return &studioKit{d}
	})
}

func (k *studioKit) ProcessParts(l, r []float32, part func(string) ([]float32, []float32)) {
	k.process(l, r, part)
}

func (d *Drums) process(l, r []float32, part func(string) ([]float32, []float32)) {
	drive := d.p.Get("drive", 0.1)
	lvl := d.p.Get("level", 0.8)
	for _, v := range d.voices {
		if v.done {
			continue
		}
		left, right := l, r
		if part != nil {
			if a, b := part(v.piece); a != nil && b != nil {
				left, right = a, b
			}
		}
		snap, sub := d.p.Get("snap", .15), d.p.Get("sub", .25)
		for i := range l {
			x := d.sample(v)
			if d.studio {
				sec := float64(v.t) / d.fs
				if v.piece == "kick" {
					x += sub * math.Exp(-sec*5/v.decay) * math.Sin(2*math.Pi*48*math.Exp2(v.tune/12)*sec)
				}
				if sec < .04 {
					x += snap * math.Exp(-sec*180) * v.rng.Bipolar()
				}
			}
			if drive > 0 {
				g := 1 + drive*5
				x = SoftClip(x*g) / (1 + drive*1.5)
			}
			x *= v.level * v.vel * lvl * v.choke
			if v.choke < 1 {
				v.choke *= 0.997
				if v.choke < 1e-3 {
					v.done = true
				}
			}
			left[i] += float32(x * v.pl)
			right[i] += float32(x * v.pr)
			v.t++
			if v.done {
				break
			}
		}
	}
}

func (d *Drums) sample(v *drumVoice) float64 {
	fs := d.fs
	t := float64(v.t) / fs
	tuneMul := math.Pow(2, v.tune/12)
	env := func(tau float64) float64 { return math.Exp(-t / (tau * v.decay)) }
	finish := func(tau float64) {
		if t > tau*v.decay*9 {
			v.done = true
		}
	}
	switch v.piece {
	case "kick":
		f0 := 48 * tuneMul
		sweep := 1 + (3+5*v.tone)*math.Exp(-t/0.035)
		v.ph2 += f0 * sweep / fs
		x := math.Sin(2*math.Pi*v.ph2) * env(0.32)
		click := v.rng.Bipolar() * math.Exp(-t/0.0025) * (0.2 + 0.5*v.tone)
		finish(0.32)
		return (x + click) * 1.1
	case "snare":
		f := 185 * tuneMul
		v.ph[0] += f / fs
		v.ph[1] += f * 1.78 / fs
		tone := (math.Sin(2*math.Pi*v.ph[0]) + 0.5*math.Sin(2*math.Pi*v.ph[1])) * math.Exp(-t/(0.07*v.decay))
		noise := v.hp.Process(v.rng.Bipolar()) * env(0.17)
		finish(0.17)
		return 0.55*tone*(1.2-v.tone) + 0.8*noise*(0.4+v.tone)
	case "clap":
		var e float64
		for k := 0; k < 3; k++ {
			tk := t - float64(k)*0.011
			if tk >= 0 {
				e += math.Exp(-tk / 0.006)
			}
		}
		tail := 0.0
		if t > 0.022 {
			tail = math.Exp(-(t - 0.022) / (0.15 * v.decay))
		}
		n := v.hp.Process(v.bp.Process(v.rng.Bipolar()))
		finish(0.15)
		return n * (e*0.7 + tail) * 0.9
	case "chh", "ohh", "crash", "ride":
		base := 320.0 * tuneMul
		if v.piece == "ride" {
			base = 260 * tuneMul
		}
		var m float64
		for k := 0; k < 6; k++ {
			v.ph[k] += base * metalRatios[k] / fs
			v.ph[k] -= math.Floor(v.ph[k])
			if v.ph[k] < 0.5 {
				m += 1
			} else {
				m -= 1
			}
		}
		m /= 6
		noise := v.rng.Bipolar()
		mixN := 0.35
		tau := 0.045
		switch v.piece {
		case "ohh":
			tau = 0.35
		case "crash":
			tau, mixN = 1.1, 0.6
		case "ride":
			tau, mixN = 0.9, 0.2
		}
		x := v.bp.Process(v.hp.Process(m*(1-mixN) + noise*mixN))
		finish(tau)
		return x * env(tau) * 1.3
	case "tomlo", "tommid", "tomhi":
		f := map[string]float64{"tomlo": 95, "tommid": 135, "tomhi": 185}[v.piece] * tuneMul
		sweep := 1 + 0.6*math.Exp(-t/0.05)
		v.ph2 += f * sweep / fs
		x := math.Sin(2*math.Pi*v.ph2) * env(0.28)
		x += v.rng.Bipolar() * math.Exp(-t/0.01) * 0.15 * v.tone
		finish(0.28)
		return x
	case "rim":
		v.ph2 += 480 * tuneMul / fs
		x := math.Sin(2*math.Pi*v.ph2)*math.Exp(-t/(0.012*v.decay)) + v.bp.Process(v.rng.Bipolar())*math.Exp(-t/(0.008*v.decay))
		finish(0.02)
		return x * 0.7
	case "cowbell":
		v.ph[0] += 540 * tuneMul / fs
		v.ph[1] += 800 * tuneMul / fs
		v.ph[0] -= math.Floor(v.ph[0])
		v.ph[1] -= math.Floor(v.ph[1])
		sq := func(p float64) float64 {
			if p < 0.5 {
				return 1
			}
			return -1
		}
		x := v.bp.Process(0.5 * (sq(v.ph[0]) + sq(v.ph[1])))
		finish(0.12)
		return x * env(0.12) * 0.5
	case "perc":
		f := 700 * tuneMul * (1 + 0.8*math.Exp(-t/0.01))
		v.ph2 += f / fs
		v.ph[0] += f * (1.5 + v.tone) / fs
		x := math.Sin(2*math.Pi*v.ph2 + 2*v.tone*math.Sin(2*math.Pi*v.ph[0]))
		finish(0.09)
		return x * env(0.09) * 0.7
	case "zap":
		f := 80*tuneMul + 2400*tuneMul*math.Exp(-t/(0.03+0.06*v.tone))
		v.ph2 += f / fs
		finish(0.12)
		return math.Sin(2*math.Pi*v.ph2) * env(0.12) * 0.6
	}
	v.done = true
	return 0
}
