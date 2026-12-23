package dsp

import (
	"github.com/apv022/noisemachine/internal/audio"
	"math"
)

func init() {
	for _, typ := range []string{"overdrive", "distortion", "fuzz", "octavefuzz", "booster", "amp"} {
		RegisterEffect(typ, func(fs float64, _ uint64) Effect {
			return &driveFX{typ: typ, fs: fs, os: [2]*Oversampler{NewOversampler(2), NewOversampler(2)}}
		})
	}
	for _, typ := range []string{"wah", "autowah"} {
		RegisterEffect(typ, func(fs float64, _ uint64) Effect { return &wahFX{fs: fs, auto: typ == "autowah"} })
	}
	RegisterEffect("cabinet", func(fs float64, _ uint64) Effect { return &cabFX{fs: fs} })
}

type driveFX struct {
	typ                           string
	fs, drive, level, lo, hi, mid float64
	os                            [2]*Oversampler
	coef                          [4]SVFCoef
	f                             [2][4]SVF
}

func (e *driveFX) Latency() int  { return e.os[0].Latency() }
func (e *driveFX) Tail() float64 { return .15 }
func (e *driveFX) SetParams(p Params, _ float64) {
	e.drive = DBToGain(p.Get("drive", 12))
	e.level = DBToGain(p.Get("level", -9))
	low, high := 65., p.Get("tone", 5500)
	if e.typ == "amp" {
		mode := int(p.Get("model", 1))
		low = [4]float64{65, 120, 170, 35}[mode]
		high = [4]float64{9500, 6300, 5100, 4200}[mode]
		e.drive *= [4]float64{.35, 1.5, 5, .7}[mode]
		e.lo = DBToGain(p.Get("bass", 0))
		e.hi = DBToGain(p.Get("treble", 0))
		e.mid = DBToGain(p.Get("middle", 0))
	}
	for i, hz := range []float64{low, high, 240, 1800} {
		e.coef[i] = NewSVFCoef(hz, .28, e.fs)
	}
}
func (e *driveFX) Process(l, r []float32) {
	for ch, x := range [2][]float32{l, r} {
		f := &e.f[ch]
		var samples [8]float64
		for i, v := range x {
			e.os[ch].Up(float64(v), &samples)
			for j := 0; j < 2; j++ {
				a := samples[j] * e.drive
				switch e.typ {
				case "distortion":
					a = clamp(a, -.85, .85)
				case "overdrive":
					a = spcTanh(a+.23) - spcTanh(.23)
				case "fuzz":
					a = spcTanh(a * 12)
				case "octavefuzz":
					a = spcTanh(math.Abs(a) * 4)
				case "amp":
					a = spcTanh(1.8*spcTanh(a+.12) - 1.8*spcTanh(.12))
				default:
					a = 2 * spcTanh(a*.5)
				}
				samples[j] = a
			}
			y := f[0].Process(e.os[ch].Down(&samples), e.coef[0], 2)
			y = f[1].Process(y, e.coef[1], 1)
			if e.typ == "amp" {
				lo := f[2].Process(y, e.coef[2], 1)
				hi := f[3].Process(y, e.coef[3], 2)
				y = lo*e.lo + (y-lo-hi)*e.mid + hi*e.hi
			}
			x[i] = float32(y * e.level)
		}
	}
}

type wahFX struct {
	auto                    bool
	fs, res, pos, sens, env float64
	filter                  [2]SVF
	coef                    SVFCoef
	tick                    int
}

func (e *wahFX) SetParams(p Params, _ float64) {
	e.res = .55 + .42*p.Get("resonance", .75)
	e.pos = p.Get("position", .5)
	e.sens = p.Get("sensitivity", .7)
	e.tick = 0
}
func (e *wahFX) Tail() float64 { return .1 }
func (e *wahFX) Process(l, r []float32) {
	decay := spcPole(3, e.fs)
	for i := range l {
		if e.auto {
			e.env = math.Max(e.env*decay, math.Max(math.Abs(float64(l[i])), math.Abs(float64(r[i]))))
			e.pos = clamp(e.env*4*e.sens, 0, 1)
		}
		if e.tick == 0 {
			e.coef = NewSVFCoef(310*math.Exp2(e.pos*3), e.res, e.fs)
		}
		e.tick = (e.tick + 1) % 8
		for ch, x := range [2][]float32{l, r} {
			x[i] = float32(e.filter[ch].Process(float64(x[i]), e.coef, 3) * e.coef.k)
		}
	}
}

type cabFX struct {
	fs        float64
	ir        *spcConvFX
	high, low SVFCoef
	f         [2][2]SVF
}

func (e *cabFX) SetAssets(a map[string]*audio.Buffer, b map[string][]byte) error {
	if a["ir"] != nil {
		e.ir = newSpcConvFX(e.fs)
		return e.ir.SetAssets(a, b)
	}
	e.ir = nil
	return nil
}
func (e *cabFX) SetParams(p Params, tempo float64) {
	if e.ir != nil {
		e.ir.SetParams(nil, tempo)
	}
	e.high = NewSVFCoef(p.Get("lowcut", 85), .28+.48*p.Get("resonance", .4), e.fs)
	e.low = NewSVFCoef(p.Get("highcut", 5100), .3, e.fs)
}
func (e *cabFX) Tail() float64 {
	if e.ir != nil {
		return e.ir.Tail()
	}
	return .15
}
func (e *cabFX) Process(l, r []float32) {
	if e.ir != nil {
		e.ir.Process(l, r)
	}
	for ch, x := range [2][]float32{l, r} {
		for i, v := range x {
			x[i] = float32(e.f[ch][1].Process(e.f[ch][0].Process(float64(v), e.high, 2), e.low, 1))
		}
	}
}
