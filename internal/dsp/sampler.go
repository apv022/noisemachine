package dsp

import (
	"math"

	"github.com/apv022/noisemachine/internal/audio"
)

// SampleZone is a resolved sampler zone with audio at the render rate.
type SampleZone struct {
	Buf                *audio.Buffer
	Root, Low, High    int
	Start, End         int // frames
	LoopStart, LoopEnd int // frames (LoopEnd 0 = no loop points)
	Gain               float64

	VelLow, VelHigh   float64 // 0-1, VelHigh 0 = 1
	Seq, SeqLen       int     // round robin, 1-based
	RandLow, RandHigh float64 // random layer, 0-0 = always
	Choke             int
	Tune              float64 // cents
	Pan               float64
	Crossfade         int // loop crossfade in frames
	OneShot, Release  bool
	KeyTrack          float64 // cents per key
	Env               map[string]float64
}

// Sampler plays zones with envelopes, filter, reverse, loop and granular mode.
type Sampler struct {
	ReverseFromEnd bool // include final frame on new reverse instruments
	steps          [128]uint64
	held           map[int]heldSample
	releaseZones   bool

	fs     float64
	p      Params
	zones  []SampleZone
	voices []*sampVoice
	seed   uint64
	count  uint64
}

type heldSample struct {
	pitch  int
	vel    float64
	step   uint64
	random float64
}

type grain struct {
	pos, inc    float64
	age, length int
	pl, pr      float64
	active      bool
}

type sampVoice struct {
	id       int
	zone     *SampleZone
	pos      float64
	inc      float64
	vel      float64
	amp      ADSR
	fl, fr   SVF
	active   bool
	released bool
	choked   bool
	rng      *Rand
	grains   []grain
	nextGr   float64
	t        int
	order    uint64
}

// NewSampler creates a sampler with zones.
func NewSampler(fs float64, seed uint64, zones []SampleZone) *Sampler {
	s := &Sampler{fs: fs, seed: seed, zones: zones, p: Params{}}
	for _, z := range zones {
		if z.Release {
			s.releaseZones = true
			s.held = make(map[int]heldSample)
			break
		}
	}
	return s
}

// SetParams updates parameters.
func (s *Sampler) SetParams(p Params) { s.p = p }

// NoteOn starts a voice on the zone that covers pitch.
func (s *Sampler) NoteOn(id, pitch int, vel float64) {
	if pitch < 0 || pitch > 127 {
		return
	}
	step := s.steps[pitch]
	s.steps[pitch]++
	rng := NewRand(Hash(s.seed, step, uint64(pitch)))
	h := heldSample{pitch, vel, step, rng.Float()}
	if s.releaseZones {
		if len(s.held) >= 1024 {
			clear(s.held)
		}
		s.held[id] = h
	}
	s.trigger(id, h, false)
}

func (s *Sampler) trigger(id int, h heldSample, release bool) {
	for i := range s.zones {
		z := &s.zones[i]
		if h.pitch < z.Low || h.pitch > z.High || release != z.Release || h.vel < z.VelLow || z.VelHigh > 0 && h.vel > z.VelHigh {
			continue
		}
		if z.SeqLen > 0 && z.Seq > 0 && int(h.step%uint64(z.SeqLen))+1 != z.Seq {
			continue
		}
		if h.random < z.RandLow || z.RandHigh > 0 && h.random >= z.RandHigh {
			continue
		}
		if z.Choke > 0 {
			for _, v := range s.voices {
				if v.active && v.zone.Choke == z.Choke {
					v.released = true
					v.choked = true
					v.amp.Release()
				}
			}
		}
		s.startVoice(id, h.pitch, h.vel, z)
		return // preserve the first matching zone in older projects
	}
}

func (s *Sampler) startVoice(id, pitch int, vel float64, z *SampleZone) {
	if z == nil || z.Buf == nil || z.Buf.Frames() == 0 {
		return
	}
	s.count++
	poly := int(s.p.Get("polyphony", 16))
	var v *sampVoice
	for _, x := range s.voices {
		if !x.active {
			v = x
			break
		}
	}
	if v == nil {
		if len(s.voices) < poly {
			v = &sampVoice{}
			s.voices = append(s.voices, v)
		} else {
			v = s.voices[0]
			for _, x := range s.voices {
				if x.order < v.order {
					v = x
				}
			}
		}
	}
	semis := float64(pitch-z.Root)*z.KeyTrack/100 + z.Tune/100 + s.p.Get("tune", 0) + s.p.Get("fine", 0)/100
	*v = sampVoice{id: id, zone: z, vel: vel, active: true, rng: NewRand(Hash(s.seed, s.count, uint64(pitch))), order: s.count}
	v.inc = math.Pow(2, semis/12) * float64(z.Buf.SampleRate) / s.fs
	end := z.End
	if end <= 0 || end > z.Buf.Frames() {
		end = z.Buf.Frames()
	}
	start := z.Start + int(s.p.Get("start", 0)*float64(end-z.Start))
	if s.p.Get("reverse", 0) >= 0.5 {
		v.pos = float64(end - 1)
		v.inc = -v.inc
		_ = start
	} else {
		v.pos = float64(start)
	}
	v.amp.Gate()
}

// NoteOff releases (unless one-shot).
func (s *Sampler) NoteOff(id int) {
	if h, ok := s.held[id]; ok {
		delete(s.held, id)
		s.trigger(id, h, true)
	}
	if s.p.Get("oneShot", 0) >= 0.5 && s.p.Get("grain.enabled", 0) < 0.5 {
		return
	}
	for _, v := range s.voices {
		if v.active && v.id == id && !v.released && !v.zone.OneShot && !v.zone.Release {
			v.released = true
			v.amp.Release()
		}
	}
}

// AllOff releases all voices.
func (s *Sampler) AllOff() {
	clear(s.held)
	for _, v := range s.voices {
		if v.active {
			v.released = true
			v.amp.Release()
		}
	}
}

// Active reports sounding voices.
func (s *Sampler) Active() bool {
	for _, v := range s.voices {
		if v.active {
			return true
		}
	}
	return false
}

func cubic(ch []float32, pos float64) float64 {
	n := len(ch)
	i := int(math.Floor(pos))
	f := pos - float64(i)
	at := func(k int) float64 {
		if k < 0 || k >= n {
			return 0
		}
		return float64(ch[k])
	}
	y0, y1, y2, y3 := at(i-1), at(i), at(i+1), at(i+2)
	c0 := y1
	c1 := 0.5 * (y2 - y0)
	c2 := y0 - 2.5*y1 + 2*y2 - 0.5*y3
	c3 := 0.5*(y3-y0) + 1.5*(y1-y2)
	return ((c3*f+c2)*f+c1)*f + c0
}

// Process renders voices (adding into l, r).
func (s *Sampler) Process(l, r []float32) {
	p := s.p
	fs := s.fs
	a, d, su, rel := p.Get("amp.attack", 0.002), p.Get("amp.decay", 0.2), p.Get("amp.sustain", 1), p.Get("amp.release", 0.2)
	ftype := int(p.Get("filter.type", 0))
	coef := NewSVFCoef(p.Get("filter.cutoff", 12000), p.Get("filter.resonance", 0.1), fs)
	velAmt := p.Get("velocity.amount", 0.7)
	level := p.Get("level", 0.8)
	loop := p.Get("loop", 0) >= 0.5
	gran := p.Get("grain.enabled", 0) >= 0.5
	for _, v := range s.voices {
		if !v.active {
			continue
		}
		z := v.zone
		buf := z.Buf
		chL := buf.Channels[0]
		chR := chL
		if len(buf.Channels) > 1 {
			chR = buf.Channels[1]
		}
		end := z.End
		if end <= 0 || end > buf.Frames() {
			end = buf.Frames()
		}
		za, zd, zs, zr := a, d, su, rel
		if z.Env != nil {
			e := Params(z.Env)
			za, zd, zs, zr = e.Get("attack", a), e.Get("decay", d), e.Get("sustain", su), e.Get("release", rel)
		}
		if v.choked {
			zr = .004
		}
		panL, panR := 1., 1.
		if z.Pan != 0 {
			panL, panR = PanGains(z.Pan)
		}
		cross := min(z.Crossfade, (z.LoopEnd-z.LoopStart)/2)
		g0 := DBToGain(z.Gain) * (1 - velAmt + velAmt*v.vel) * level
		for i := range l {
			env := v.amp.Tick(za, zd, zs, zr, fs)
			var xl, xr float64
			if gran {
				xl, xr = s.grainSample(v, chL, chR, z.Start, end)
			} else {
				if loop && cross > 0 && !v.released && v.inc > 0 && v.pos >= float64(z.LoopEnd) {
					v.pos = float64(z.LoopStart+cross) + math.Mod(v.pos-float64(z.LoopEnd), float64(z.LoopEnd-z.LoopStart-cross))
				}
				if v.pos < float64(z.Start) || v.pos >= float64(end-1) && !(s.ReverseFromEnd && v.inc < 0 && v.pos < float64(end)) {
					if loop && z.LoopEnd > z.LoopStart && !v.released {
						if v.inc > 0 {
							v.pos = float64(z.LoopStart)
						} else {
							v.pos = float64(z.LoopEnd - 1)
						}
					} else {
						v.active = false
						break
					}
				}
				if loop && z.LoopEnd > z.LoopStart && !v.released && v.inc > 0 && v.pos >= float64(z.LoopEnd) {
					v.pos -= float64(z.LoopEnd - z.LoopStart - max(0, cross))
				}
				xl = cubic(chL, v.pos)
				xr = cubic(chR, v.pos)
				if loop && cross > 0 && !v.released && v.inc > 0 && v.pos >= float64(z.LoopEnd-cross) && v.pos < float64(z.LoopEnd) {
					offset := v.pos - float64(z.LoopEnd-cross)
					weight := offset / float64(cross)
					alt := float64(z.LoopStart) + offset
					xl += weight * (cubic(chL, alt) - xl)
					xr += weight * (cubic(chR, alt) - xr)
				}
				v.pos += v.inc
			}
			if ftype > 0 {
				xl = v.fl.Process(xl, coef, ftype)
				xr = v.fr.Process(xr, coef, ftype)
			}
			g := env * g0
			l[i] += float32(xl * g * panL)
			r[i] += float32(xr * g * panR)
			v.t++
			if v.amp.Idle() {
				v.active = false
				break
			}
		}
	}
}

func (s *Sampler) grainSample(v *sampVoice, chL, chR []float32, start, end int) (float64, float64) {
	p := s.p
	fs := s.fs
	size := int(p.Get("grain.size", 0.08) * fs)
	if size < 16 {
		size = 16
	}
	density := p.Get("grain.density", 30)
	v.nextGr -= 1
	if v.nextGr <= 0 {
		v.nextGr += fs / density
		span := float64(end - start)
		t := float64(v.t) / fs
		pos := p.Get("grain.position", 0.2) + p.Get("grain.scan", 0.1)*t*fs/span + p.Get("grain.spray", 0.1)*v.rng.Bipolar()*0.5
		pos -= math.Floor(pos)
		inc := math.Abs(v.inc) * math.Pow(2, p.Get("grain.pitchJitter", 0)*v.rng.Bipolar()/12)
		if v.rng.Float() < p.Get("grain.reverse", 0) {
			inc = -inc
		}
		pl, pr := PanGains(v.rng.Bipolar() * p.Get("grain.stereo", 0.5))
		g := grain{pos: float64(start) + pos*span, inc: inc, length: size, pl: pl, pr: pr, active: true}
		placed := false
		for k := range v.grains {
			if !v.grains[k].active {
				v.grains[k] = g
				placed = true
				break
			}
		}
		if !placed && len(v.grains) < 96 {
			v.grains = append(v.grains, g)
		}
	}
	var xl, xr float64
	n := 0
	for k := range v.grains {
		gr := &v.grains[k]
		if !gr.active {
			continue
		}
		w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(gr.age)/float64(gr.length))
		pos := gr.pos
		if pos < float64(start) {
			pos += float64(end - start)
		}
		if pos >= float64(end) {
			pos -= float64(end - start)
		}
		xl += cubic(chL, pos) * w * gr.pl
		xr += cubic(chR, pos) * w * gr.pr
		gr.pos = pos + gr.inc
		gr.age++
		n++
		if gr.age >= gr.length {
			gr.active = false
		}
	}
	norm := 1 / math.Sqrt(math.Max(1, density*float64(size)/fs))
	return xl * norm, xr * norm
}
