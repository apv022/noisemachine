package analysis

import (
	"context"
	"errors"
	"math"
	"runtime"
	"sort"
	"sync"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/vfft"
)

// PitchTrack is an offline pitch curve: autocorrelation candidates per frame
// joined by the cheapest path (the method published by Boersma), which keeps
// octave errors out.
type PitchTrack struct {
	Hop      float64 // seconds between frames; frame i sits at i*Hop
	Midi     []float64
	Strength []float64 // 0-1 periodicity
	DB       []float64 // level
	GateDB   float64
}

// TrackOptions tune TrackPitch.
type TrackOptions struct {
	MinHz, MaxHz float64 // default 60-1100
	Voicing      float64 // 0-1, higher asks for clearer pitch (default 0.45)
}

const trackRate = 16000
const trackHop = 80 // 5 ms

type cand struct{ tau, str float64 }

// Voiced reports whether frame i has a pitch.
func (p *PitchTrack) Voiced(i int) bool { return i >= 0 && i < len(p.Midi) && p.Midi[i] > 0 }

// At returns the pitch at a time in MIDI notes, 0 when unvoiced.
func (p *PitchTrack) At(sec float64) float64 {
	x := sec / p.Hop
	i := int(math.Floor(x))
	f := x - float64(i)
	a, b := p.Voiced(i), p.Voiced(i+1)
	switch {
	case a && b:
		return p.Midi[i] + f*(p.Midi[i+1]-p.Midi[i])
	case a && f <= 0.5:
		return p.Midi[i]
	case b && f > 0.5:
		return p.Midi[i+1]
	}
	return 0
}

// TrackPitch measures the pitch curve of a voice or a solo instrument.
func TrackPitch(ctx context.Context, b *audio.Buffer, o TrackOptions) (*PitchTrack, error) {
	if b == nil || b.Frames() == 0 {
		return nil, errors.New("no audio to analyse")
	}
	if o.MinHz <= 0 {
		o.MinHz = 60
	}
	if o.MaxHz <= 0 {
		o.MaxHz = 1100
	}
	if o.Voicing <= 0 {
		o.Voicing = 0.45
	}
	const fs = trackRate
	x32 := audio.ResampleSlice(b.Mono(), b.SampleRate, fs)
	x := make([]float64, len(x32))
	hp := highpass(o.MinHz*0.6, 0.7071, fs)
	lp := lowpass(math.Max(3000, 3*o.MaxHz), 0.7071, fs)
	for i, v := range x32 {
		x[i] = lp.run(hp.run(float64(v)))
	}
	maxTau, minTau := int(math.Ceil(fs/o.MinHz)), max(3, int(fs/o.MaxHz))
	win := 3 * maxTau
	n := len(x)/trackHop + 1
	pt := &PitchTrack{Hop: trackHop / float64(fs), Midi: make([]float64, n), Strength: make([]float64, n), DB: make([]float64, n)}
	cands := make([][]cand, n)
	// The window's own autocorrelation, divided out of every frame.
	w := vfft.Hann(win)
	size := vfft.Size(win + maxTau + 2)
	wacf := make([]float64, size)
	{
		f := vfft.New(size)
		buf, sp := make([]float64, size), make([]complex128, f.Bins())
		copy(buf, w)
		f.Forward(buf, sp)
		for i, c := range sp {
			sp[i] = complex(vfft.Pow2(c), 0)
		}
		f.Inverse(sp, wacf)
		for i := size - 1; i >= 0; i-- {
			wacf[i] /= wacf[0]
		}
	}
	var wg sync.WaitGroup
	workers := max(1, min(runtime.GOMAXPROCS(0), n/200+1))
	for k := 0; k < workers; k++ {
		wg.Add(1)
		go func(a, e int) {
			defer wg.Done()
			f := vfft.New(size)
			buf, sp, ac := make([]float64, size), make([]complex128, f.Bins()), make([]float64, size)
			for i := a; i < e; i++ {
				if i%64 == 0 && ctx.Err() != nil {
					return
				}
				s := i*trackHop - win/2
				clear(buf)
				var mean, cnt float64
				for j := 0; j < win; j++ {
					if q := s + j; q >= 0 && q < len(x) {
						mean += x[q]
						cnt++
					}
				}
				if cnt == 0 {
					pt.DB[i] = -120
					continue
				}
				mean /= cnt
				var lvl, lw float64
				for j := 0; j < win; j++ {
					if q := s + j; q >= 0 && q < len(x) {
						v := (x[q] - mean) * w[j]
						buf[j] = v
						lvl += v * v
						lw += w[j] * w[j]
					}
				}
				pt.DB[i] = 10 * math.Log10(lvl/lw+1e-12)
				if pt.DB[i] < -80 {
					continue
				}
				f.Forward(buf, sp)
				for j, c := range sp {
					sp[j] = complex(vfft.Pow2(c), 0)
				}
				f.Inverse(sp, ac)
				r0 := ac[0]
				at := func(t int) float64 { return ac[t] / r0 / wacf[t] }
				var cs []cand
				for t := minTau; t < maxTau; t++ {
					b := at(t)
					if b < 0.25 {
						continue
					}
					a, c := at(t-1), at(t+1)
					if b < a || b <= c {
						continue
					}
					d, den := 0.0, a-2*b+c
					if den < 0 {
						d = 0.5 * (a - c) / den
						b -= 0.25 * (a - c) * d
					}
					if b > 1 {
						b = 1 / b
					}
					cs = append(cs, cand{float64(t) + d, b})
				}
				sort.Slice(cs, func(p, q int) bool {
					return cs[p].str-0.02*math.Log2(cs[p].tau) > cs[q].str-0.02*math.Log2(cs[q].tau)
				})
				if len(cs) > 10 {
					cs = cs[:10]
				}
				cands[i] = cs
			}
		}(n*k/workers, n*(k+1)/workers)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	dbs := append([]float64{}, pt.DB...)
	sort.Float64s(dbs)
	peak, floor := dbs[int(float64(len(dbs)-1)*0.98)], dbs[len(dbs)/20]
	gate := math.Max(math.Max(peak-48, -66), math.Min(floor+8, peak-25))
	pt.GateDB = gate

	// Cheapest path. State 0 is unvoiced.
	const jumpCost, vuvCost, octCost = 0.5, 0.16, 0.012
	type node struct {
		cost float64
		from int8
	}
	path := make([][]node, n)
	prev := []node{{}}
	prevC := []cand{{}}
	for i := 0; i < n; i++ {
		cs := append([]cand{{}}, cands[i]...)
		cur := make([]node, len(cs))
		quiet := clampF((gate-pt.DB[i])/12, 0, 1)
		for j, c := range cs {
			local := -(o.Voicing + quiet)
			if j > 0 {
				local = -(c.str - octCost*math.Log2(c.tau*o.MinHz/fs+1e-9))
			}
			best, from := math.Inf(1), 0
			for k, pc := range prevC {
				t := 0.0
				switch {
				case j == 0 && k == 0:
				case j == 0 || k == 0:
					t = vuvCost
				default:
					t = jumpCost * math.Abs(math.Log2(c.tau/pc.tau)) * 2
				}
				if v := prev[k].cost + t; v < best {
					best, from = v, k
				}
			}
			cur[j] = node{best + local, int8(from)}
		}
		path[i], prev, prevC = cur, cur, cs
	}
	if n > 0 {
		s := 0
		for j := range path[n-1] {
			if path[n-1][j].cost < path[n-1][s].cost {
				s = j
			}
		}
		for i := n - 1; i >= 0; i-- {
			if s > 0 {
				c := cands[i][s-1]
				pt.Midi[i] = 69 + 12*math.Log2(fs/c.tau/440)
				pt.Strength[i] = c.str
			}
			s = int(path[i][s].from)
		}
	}
	// drop voiced runs too short to be a sung note
	for i := 0; i < n; {
		if pt.Midi[i] == 0 {
			i++
			continue
		}
		j := i
		for j < n && pt.Midi[j] > 0 {
			j++
		}
		if j-i < 5 {
			for k := i; k < j; k++ {
				pt.Midi[k], pt.Strength[k] = 0, 0
			}
		}
		i = j
	}
	return pt, nil
}

// NoteSeg is one sung note in a pitch curve.
type NoteSeg struct {
	Start, End float64 // seconds
	Pitch      float64 // centre, MIDI with cents
	DB         float64
}

// Notes cuts the curve into notes. A hidden-state path over semitones keeps
// vibrato and drift inside one note; clear dips in level split repeated notes.
func (p *PitchTrack) Notes(minSec float64) []NoteSeg {
	if minSec <= 0 {
		minSec = 0.06
	}
	n := len(p.Midi)
	// Tuning offset of the singer, so notes near a semitone edge don't flicker.
	var sx, cx float64
	for i, m := range p.Midi {
		if m > 0 && p.Strength[i] > 0.7 {
			s, c := math.Sincos(2 * math.Pi * m)
			sx, cx = sx+s, cx+c
		}
	}
	tune := math.Atan2(sx, cx) / (2 * math.Pi)
	var out []NoteSeg
	for i := 0; i < n; {
		if p.Midi[i] == 0 {
			i++
			continue
		}
		j := i
		for j < n && (p.Midi[j] > 0 || j+2 < n && p.Midi[j+1] > 0 && p.Midi[j+2] > 0) {
			j++
		}
		out = append(out, p.runNotes(i, j, tune, minSec)...)
		i = j
	}
	return out
}

func (p *PitchTrack) runNotes(a, e int, tune, minSec float64) []NoteSeg {
	n := e - a
	m := make([]float64, n)
	lo, hi := 200.0, 0.0
	last := 0.0
	for i := range m {
		if v := p.Midi[a+i]; v > 0 {
			last = v
		}
		m[i] = last
		lo, hi = math.Min(lo, last), math.Max(hi, last)
	}
	base := int(math.Floor(lo-tune)) - 1
	states := int(math.Ceil(hi-tune)) + 2 - base
	const stay, move = 0.0, 7.0
	cost := make([]float64, states)
	next := make([]float64, states)
	from := make([][]int16, n)
	obs := func(i, s int) float64 {
		d := math.Abs(m[i] - tune - float64(base+s))
		return math.Min(d*d*1.6, 4) // wide enough for a semitone of vibrato
	}
	for i := 0; i < n; i++ {
		from[i] = make([]int16, states)
		bs, bc := 0, math.Inf(1)
		for s, c := range cost {
			if c < bc {
				bs, bc = s, c
			}
		}
		for s := range next {
			c, f := cost[s]+stay, s
			if v := bc + move + 0.15*math.Abs(float64(s-bs)); v < c {
				c, f = v, bs
			}
			next[s] = c + obs(i, s)
			from[i][s] = int16(f)
		}
		cost, next = next, cost
	}
	st := make([]int, n)
	s := 0
	for k := range cost {
		if cost[k] < cost[s] {
			s = k
		}
	}
	for i := n - 1; i >= 0; i-- {
		st[i] = s
		s = int(from[i][s])
	}
	cuts := []int{0}
	for i := 1; i < n; i++ {
		if st[i] != st[i-1] {
			cuts = append(cuts, i)
			continue
		}
		// a dip of 6 dB that recovers starts the same pitch again
		d := p.DB[a+i]
		if i-cuts[len(cuts)-1] < 12 || i > n-12 || d > p.DB[a+i-1] || d > p.DB[a+i+1] {
			continue
		}
		l, r := -200.0, -200.0
		for k := 1; k <= 24; k++ {
			if i-k >= 0 {
				l = math.Max(l, p.DB[a+i-k])
			}
			if i+k < n {
				r = math.Max(r, p.DB[a+i+k])
			}
		}
		if l-d > 6 && r-d > 4.5 {
			cuts = append(cuts, i)
		}
	}
	cuts = append(cuts, n)
	// fold slivers into the closer neighbour
	minF := max(2, int(minSec/p.Hop))
	for k := 1; k+1 < len(cuts); {
		if cuts[k+1]-cuts[k] < minF {
			if k+2 < len(cuts) {
				cuts = append(cuts[:k+1], cuts[k+2:]...)
			} else {
				cuts = append(cuts[:k], cuts[k+1:]...)
			}
			continue
		}
		if cuts[k]-cuts[k-1] < minF && len(cuts) > 2 {
			cuts = append(cuts[:k], cuts[k+1:]...)
			continue
		}
		k++
	}
	var out []NoteSeg
	for k := 0; k+1 < len(cuts); k++ {
		c0, c1 := cuts[k], cuts[k+1]
		if c1-c0 < minF {
			continue
		}
		out = append(out, NoteSeg{Start: float64(a+c0) * p.Hop, End: float64(a+c1) * p.Hop, Pitch: centre(m[c0:c1]), DB: maxOf(p.DB[a+c0 : a+c1])})
	}
	return out
}

// centre is the pitch a listener hears: the mean over the settled part.
func centre(m []float64) float64 {
	t := len(m) / 5
	x := m[t : len(m)-t]
	med := median(x)
	var s, w float64
	for i, v := range x {
		if math.Abs(v-med) < 1.2 {
			g := math.Sin(math.Pi * (float64(i) + 0.5) / float64(len(x)))
			s += v * g
			w += g
		}
	}
	if w == 0 {
		return med
	}
	return s / w
}

func maxOf(x []float64) float64 {
	m := math.Inf(-1)
	for _, v := range x {
		m = math.Max(m, v)
	}
	return m
}
