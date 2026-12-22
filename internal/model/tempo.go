package model

import (
	"math"
	"sort"
)

// TempoMap is a compiled, immutable view of the project's tempo.
type TempoMap struct{ segs []tempoSeg }

type tempoSeg struct {
	beat, sec float64
	bpm       float64
	slope     float64 // BPM per beat inside the segment (0 = constant)
	endBeat   float64
}

// TempoMap compiles the tempo points. Hold on to the result in loops.
func (p *Project) TempoMap() *TempoMap {
	if len(p.TempoPoints) == 0 {
		return &TempoMap{segs: []tempoSeg{{bpm: p.Tempo, endBeat: math.Inf(1)}}}
	}
	pts := append([]TempoPoint{}, p.TempoPoints...)
	sort.SliceStable(pts, func(i, j int) bool { return pts[i].Beat < pts[j].Beat })
	segs := []tempoSeg{{bpm: p.Tempo}}
	ramps := []bool{false}
	for _, tp := range pts {
		if tp.Beat <= segs[len(segs)-1].beat {
			segs[len(segs)-1].bpm = tp.BPM
			ramps[len(ramps)-1] = tp.Ramp
			continue
		}
		segs = append(segs, tempoSeg{beat: tp.Beat, bpm: tp.BPM})
		ramps = append(ramps, tp.Ramp)
	}
	for i := range segs {
		s := &segs[i]
		s.endBeat = math.Inf(1)
		if i+1 < len(segs) {
			s.endBeat = segs[i+1].beat
			if ramps[i] {
				s.slope = (segs[i+1].bpm - s.bpm) / (s.endBeat - s.beat)
			}
			segs[i+1].sec = s.sec + s.dur(s.endBeat-s.beat)
		}
	}
	return &TempoMap{segs: segs}
}

// dur is the time in seconds taken by the first x beats of the segment.
func (s *tempoSeg) dur(x float64) float64 {
	if math.Abs(s.slope) < 1e-9 {
		return x * 60 / s.bpm
	}
	return 60 / s.slope * math.Log((s.bpm+s.slope*x)/s.bpm)
}

func (s *tempoSeg) beats(sec float64) float64 {
	if math.Abs(s.slope) < 1e-9 {
		return sec * s.bpm / 60
	}
	return s.bpm * (math.Exp(sec*s.slope/60) - 1) / s.slope
}

func (m *TempoMap) at(b float64) *tempoSeg {
	i := len(m.segs) - 1
	for i > 0 && m.segs[i].beat > b+1e-9 {
		i--
	}
	return &m.segs[i]
}

// BPM returns the tempo at a beat.
func (m *TempoMap) BPM(b float64) float64 {
	s := m.at(b)
	if s.slope == 0 {
		return s.bpm
	}
	return s.bpm + s.slope*math.Max(0, b-s.beat)
}

// Seconds converts beats to seconds.
func (m *TempoMap) Seconds(b float64) float64 {
	s := m.at(b)
	return s.sec + s.dur(b-s.beat)
}

// Beat converts seconds to beats.
func (m *TempoMap) Beat(sec float64) float64 {
	i := len(m.segs) - 1
	for i > 0 && m.segs[i].sec > sec {
		i--
	}
	s := &m.segs[i]
	return s.beat + s.beats(sec-s.sec)
}

// MeterAt returns the time signature at a beat and the beat its first bar starts.
func (p *Project) MeterAt(b float64) (num, den int, from float64) {
	num, den = p.TimeSigNum, p.TimeSigDen
	for _, m := range p.Meters {
		if m.Beat <= b+1e-9 && m.Beat >= from {
			num, den, from = m.Num, m.Den, m.Beat
		}
	}
	return
}

// BarStart returns the start beat of the bar containing b, and the bar length.
func (p *Project) BarStart(b float64) (start, length float64) {
	n, d, from := p.MeterAt(b)
	length = float64(n) * 4 / float64(d)
	return from + math.Floor((b-from)/length+1e-9)*length, length
}
