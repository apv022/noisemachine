package audio

import "math"

// PeakLimiter is a look-ahead true-peak limiter for finished audio.
type PeakLimiter struct {
	ceiling float32
	win     int // look-ahead in frames
	release float64
	hist    [][]float32
	need    []float64 // gain each frame needs, sliding minimum over win
	idx     []int
	env     float64
	box     [2][]float64 // two moving averages make the gain curve smooth
	boxSum  [2]float64
	boxPos  [2]int
	n       int
	fed     int
	out     [][]float32
	MinGain float64 // lowest gain applied
}

// NewPeakLimiter returns a limiter with a ceiling in dBTP.
func NewPeakLimiter(rate, channels int, ceilingDB, releaseMs float64) *PeakLimiter {
	w := max(8, int(0.002*float64(rate)))
	l := &PeakLimiter{ceiling: float32(math.Pow(10, (ceilingDB-0.05)/20)), win: w, env: 1, MinGain: 1,
		release: 1 - math.Exp(-1/(releaseMs/1000*float64(rate))), hist: make([][]float32, channels), out: make([][]float32, channels)}
	for c := range l.hist {
		l.hist[c] = make([]float32, tpTaps/2-1)
	}
	for i := range l.box {
		l.box[i] = make([]float64, w/2)
		for k := range l.box[i] {
			l.box[i][k] = 1
		}
		l.boxSum[i] = float64(w / 2)
	}
	return l
}

func (l *PeakLimiter) delay() int { return l.win - 1 }

// Process limits a planar block. Output is delayed; Flush returns the rest,
// so that total output equals total input and nothing shifts.
func (l *PeakLimiter) Process(in [][]float32) [][]float32 {
	l.fed += len(in[0])
	return l.run(in)
}

// Flush returns the frames still held back.
func (l *PeakLimiter) Flush() [][]float32 {
	z := make([][]float32, len(l.hist))
	for c := range z {
		z[c] = make([]float32, tpTaps/2+l.delay())
	}
	return l.run(z)
}

func (l *PeakLimiter) run(in [][]float32) [][]float32 {
	for c := range l.hist {
		l.hist[c] = append(l.hist[c], in[c]...)
		l.out[c] = l.out[c][:0]
	}
	d := l.delay()
	pre := tpTaps/2 - 1
	// hist[pre+k] is the frame analysed at step k; hist keeps d older frames
	// once the stream is running.
	old := min(l.n, d)
	count := len(l.hist[0]) - tpTaps + 1 - old
	for k := 0; k < count; k++ {
		at := old + k
		var pk float32
		for c := range l.hist {
			w := l.hist[c][at : at+tpTaps]
			a := w[pre]
			if a < 0 {
				a = -a
			}
			var near float32
			for _, v := range w[pre-3 : pre+5] {
				near = max(near, v, -v)
			}
			pk = max(pk, a)
			if near > l.ceiling*0.5 {
				pk = max(pk, interSample(w))
			}
		}
		g := 1.0
		if pk > l.ceiling {
			g = float64(l.ceiling / pk)
		}
		for len(l.need) > 0 && l.need[len(l.need)-1] >= g {
			l.need, l.idx = l.need[:len(l.need)-1], l.idx[:len(l.idx)-1]
		}
		l.need, l.idx = append(l.need, g), append(l.idx, l.n)
		if l.idx[0] <= l.n-l.win {
			l.need, l.idx = l.need[1:], l.idx[1:]
		}
		l.env = min(l.need[0], l.env+(1-l.env)*l.release)
		x := l.env
		for i := range l.box {
			b := l.box[i]
			l.boxSum[i] += x - b[l.boxPos[i]]
			b[l.boxPos[i]] = x
			l.boxPos[i] = (l.boxPos[i] + 1) % len(b)
			x = min(1, l.boxSum[i]/float64(len(b)))
		}
		l.MinGain = min(l.MinGain, x)
		if l.n >= d && l.n-d < l.fed {
			for c := range l.hist {
				l.out[c] = append(l.out[c], l.hist[c][at+pre-d]*float32(x))
			}
		}
		l.n++
	}
	// Keep pre+d frames of history ahead of the next one.
	drop := len(l.hist[0]) - (tpTaps - 1) - min(l.n, d)
	if drop > 0 {
		for c := range l.hist {
			n := copy(l.hist[c], l.hist[c][drop:])
			l.hist[c] = l.hist[c][:n]
		}
	}
	return l.out
}
