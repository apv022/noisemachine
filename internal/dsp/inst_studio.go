package dsp

import (
	"github.com/apv022/noisemachine/internal/catalog"
	"math"
)

type studioSynth struct {
	polyBase
	kind                                           string
	params                                         *instParams
	tone, color, motion, transpose, velocity, wave float64
	bars                                           [9]float64
	env                                            envDef
}

type studioVoice struct {
	voiceBase
	synth      *studioSynth
	phase      [25]float64
	amp        envGen
	stringLine ksString
	clockNoise float64
}

func init() {
	for _, kind := range catalog.StudioVoices {
		RegisterInstrument(kind, func(fs float64, seed uint64, _ []SampleZone) Instrument {
			s := &studioSynth{kind: kind, params: bindParams(kind)}
			pool := make([]voiceImpl, 24)
			for i := range pool {
				v := &studioVoice{synth: s}
				if kind == "pluck" {
					v.stringLine.alloc()
				}
				pool[i] = v
			}
			s.init(fs, seed, pool)
			s.SetParams(nil)
			return s
		})
	}
}

func (s *studioSynth) SetParams(p Params) {
	s.params.load(p)
	g := s.params.get
	s.setVoicing(g("mode"), g("polyphony"), g("glide"), g("level"))
	s.transpose = g("tune") + g("fine")*.01
	s.velocity = g("velocity")
	s.tone, s.color, s.motion = g("tone"), g("color"), g("motion")
	s.env = envDef{attack: g("attack"), decay: g("decay"), sustain: g("sustain"), release: g("release"), cd: .65, cr: .5}
	if s.kind == "organ" {
		for i, name := range [...]string{"bar1", "bar2", "bar3", "bar4", "bar5", "bar6", "bar7", "bar8", "bar9"} {
			s.bars[i] = g(name) / 8
		}
	}
	if s.kind == "chip" {
		s.wave = g("wave")
	}
}

func (v *studioVoice) start(legato bool) {
	if legato {
		return
	}
	v.phase = [25]float64{}
	v.amp.reset()
	v.amp.gate()
	s := v.synth
	if s.kind == "pluck" {
		v.stringLine.pluck(max(4., s.fs/v.freq()), .2+.79*s.tone, .06+.4*s.color, .85, &v.rng, 0)
	}
	v.clockNoise = v.rng.Bipolar()
}
func (v *studioVoice) release() { v.amp.release() }
func (v *studioVoice) freq() float64 {
	s := v.synth
	return min(s.fs*.43, max(10., 440*math.Exp2((v.pitch+s.transpose+s.bend-69)/12)))
}
func (v *studioVoice) step(i int, dt float64) float64 {
	p := v.phase[i]
	v.phase[i] = p + dt - math.Floor(p+dt)
	return p
}
func (v *studioVoice) sine(i int, dt float64) float64 {
	if dt >= .49 {
		return 0
	}
	return math.Sin(2 * math.Pi * v.step(i, dt))
}
func (v *studioVoice) saw(i int, dt float64) float64 {
	p := v.step(i, dt)
	return 2*p - 1 - polyBLEP(p, dt)
}

func (v *studioVoice) render(l, r []float64, tick bool) bool {
	s := v.synth
	f := v.freq()
	dt := 1 / s.fs
	tone, color, motion := s.tone, s.color, min(1., s.motion+s.wheel*.45)
	gain := velGain(v.vel, s.velocity) * .42
	for j := range l {
		time := float64(v.age+j) * dt
		wobble := math.Sin(2*math.Pi*(3.9+color*2)*time) * motion
		d := f * dt * (1 + .004*wobble)
		x, side := 0., 0.
		switch s.kind {
		case "organ":
			for i, ratio := range [9]float64{.5, 1.5, 1, 2, 3, 4, 5, 6, 8} {
				x += s.bars[i] * v.sine(i, d*ratio) * (.6 + tone*.6*float64(i)/8)
			}
			x = math.Tanh(x*(.7+.7*color)) * (1 + .18*wobble)
			side = x * .32 * wobble
		case "epiano":
			mod := v.sine(1, d*(2+math.Round(5*color)))
			body := math.Sin(2*math.Pi*v.step(0, d) + mod*4*tone*v.vel*math.Exp(-time*6))
			x = .85*body + .22*tone*v.sine(2, d*2.003)*math.Exp(-time*2)
			x *= 1 + wobble*.28
		case "pluck":
			x = v.stringLine.next(1/d, .991+.0085*motion, .95-.88*tone, 0)
		case "bell", "mallet":
			ratios := [6]float64{1, 2.01, 2.72, 4.08, 5.43, 6.79}
			if s.kind == "mallet" {
				ratios = [6]float64{1, 3.99, 9.19, 14.4, 21, 28}
				x = .14 * v.rng.Bipolar() * math.Exp(-time*130)
			}
			for i, h := range ratios {
				k := float64(i)
				if i > 0 {
					h *= 1 + (color-.5)*.084/k
				}
				a := 1.
				if i > 0 {
					a = tone * 1.2 / k
				}
				x += v.sine(i, d*h) * a * math.Exp(-time*(.32+k*(.38+motion)))
			}
			x *= .8
		case "strings":
			a, b := v.saw(0, d*(.997-.009*color)), v.saw(1, d*(1.003+.009*color))
			x = (v.saw(2, d) + a + b) * .46
			x = x*tone + v.sine(3, d)*(1-tone)
			side = (a - b) * motion * .36
		case "brass":
			d *= 1 - .025*color*math.Exp(-time*24)
			for i := 1; i <= 10; i++ {
				x += v.sine(i, d*float64(i)) * math.Exp(-float64(i-1)*(.55-.52*tone+color*math.Exp(-time*18))) / float64(i)
			}
		case "choir":
			for i := 1; i <= 24; i++ {
				hz := f * float64(i)
				if hz > s.fs*.45 {
					break
				}
				a := (hz - 300 - 520*color - 35*wobble) / 130
				b := (hz - 2200 + 1100*color) / 195
				strength := .82/(1+a*a) + tone*.66/(1+b*b)
				if i == 1 {
					strength += .44
				}
				x += strength * v.sine(i, d*float64(i))
			}
			x *= .74
		case "chip":
			p := v.step(0, d)
			switch s.wave {
			case 0:
				width := .1 + .4*tone
				q := p + 1 - width
				q -= math.Floor(q)
				x = polyBLEP(p, d) - polyBLEP(q, d) - 2*width
				if p < width {
					x += 2
				}
				x *= .72
			case 1:
				x = 4*math.Abs(p-.5) - 1
			default:
				if v.step(1, min(.48, d*(1+color*30))) < min(.48, d*(1+color*30)) {
					v.clockNoise = v.rng.Bipolar()
				}
				x = v.clockNoise
			}
		case "sub808":
			sweep := math.Exp(-time * (22 + motion*90))
			x = v.sine(0, min(.47, d*(1+color*4*sweep)))
			x = math.Tanh((1+tone*3)*x) * math.Exp(-time*.4)
		}
		amp := gain * v.amp.next(&s.env, dt)
		l[j], r[j] = (x+side)*amp, (x-side)*amp
	}
	return !v.amp.idle()
}
