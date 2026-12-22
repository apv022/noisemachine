// Package repair finds and mends damage in recordings: clicks, crackle, mouth
// noise, clipping, hum and steady noise. The interpolation is the published
// least-squares autoregressive method (Janssen, Veldhuis and Vries; Godsill and
// Rayner): model the sound around a gap, then solve for the samples that the
// model finds least surprising.
package repair

import "math"

// Order of the autoregressive model.
const Order = 32

// AR repairs one block at a time. It allocates only in NewAR.
type AR struct {
	n      int // largest block
	maxGap int
	win    []float64
	w      []float64
	r      [Order + 1]float64
	a      [Order + 1]float64 // prediction error filter, a[0] = 1
	b      [Order + 1]float64 // autocorrelation of a
	res    []float64
	srt    []float64
	bad    []bool
	mat    []float64
	rhs    []float64
}

// NewAR handles blocks of up to n samples and gaps of up to maxGap samples.
func NewAR(n, maxGap int) *AR {
	return &AR{n: n, maxGap: maxGap, w: make([]float64, n), res: make([]float64, n), srt: make([]float64, n), bad: make([]bool, n),
		mat: make([]float64, maxGap*maxGap), rhs: make([]float64, maxGap)}
}

// fit estimates the model of x by the autocorrelation method.
func (m *AR) fit(x []float64) bool {
	n := len(x)
	if len(m.win) != n {
		if cap(m.win) < n {
			m.win = make([]float64, m.n)
		}
		m.win = m.win[:n]
		for i := range m.win {
			m.win[i] = 0.5 - 0.5*math.Cos(2*math.Pi*(float64(i)+0.5)/float64(n))
		}
	}
	w := m.w[:n]
	for i, v := range x {
		w[i] = v * m.win[i]
	}
	for k := 0; k <= Order; k++ {
		s := 0.0
		for i := k; i < n; i++ {
			s += w[i] * w[i-k]
		}
		m.r[k] = s
	}
	if m.r[0] < 1e-12 {
		return false
	}
	m.r[0] *= 1 + 1e-9
	m.r[0] += 1e-13
	e := m.r[0]
	m.a = [Order + 1]float64{1}
	for k := 1; k <= Order; k++ {
		s := m.r[k]
		for i := 1; i < k; i++ {
			s += m.a[i] * m.r[k-i]
		}
		g := -s / e
		for i := 1; i <= k/2; i++ {
			p, q := m.a[i], m.a[k-i]
			m.a[i], m.a[k-i] = p+g*q, q+g*p
		}
		m.a[k] = g
		e *= 1 - g*g
		if e <= 0 {
			return false
		}
	}
	for l := 0; l <= Order; l++ {
		s := 0.0
		for i := 0; i+l <= Order; i++ {
			s += m.a[i] * m.a[i+l]
		}
		m.b[l] = s
	}
	return true
}

// fill solves for x[a:b] from the samples around it. It needs Order good
// samples on both sides.
func (m *AR) fill(x []float64, a, b int) bool {
	n := b - a
	if n <= 0 || n > m.maxGap || a < Order || b+Order > len(x) {
		return false
	}
	A, y := m.mat[:n*n], m.rhs[:n]
	for i := 0; i < n; i++ {
		s := 0.0
		for k := -Order; k <= Order; k++ {
			if j := a + i + k; j < a || j >= b {
				l := k
				if l < 0 {
					l = -l
				}
				s -= m.b[l] * x[j]
			}
		}
		y[i] = s
		for j := 0; j < n; j++ {
			l := i - j
			if l < 0 {
				l = -l
			}
			if l <= Order {
				A[i*n+j] = m.b[l]
			} else {
				A[i*n+j] = 0
			}
		}
		A[i*n+i] *= 1 + 1e-9
	}
	if !cholesky(A, y, n) {
		return false
	}
	copy(x[a:b], y)
	return true
}

// cholesky solves A y = y for a symmetric positive banded matrix in place.
func cholesky(A, y []float64, n int) bool {
	for j := 0; j < n; j++ {
		lo := max(0, j-Order)
		d := A[j*n+j]
		for k := lo; k < j; k++ {
			d -= A[j*n+k] * A[j*n+k]
		}
		if d <= 0 {
			return false
		}
		d = math.Sqrt(d)
		A[j*n+j] = d
		for i := j + 1; i < min(n, j+Order+1); i++ {
			s := A[i*n+j]
			for k := max(lo, i-Order); k < j; k++ {
				s -= A[i*n+k] * A[j*n+k]
			}
			A[i*n+j] = s / d
		}
	}
	for i := 0; i < n; i++ {
		s := y[i]
		for k := max(0, i-Order); k < i; k++ {
			s -= A[i*n+k] * y[k]
		}
		y[i] = s / A[i*n+i]
	}
	for i := n - 1; i >= 0; i-- {
		s := y[i]
		for k := i + 1; k < min(n, i+Order+1); k++ {
			s -= A[k*n+i] * y[k]
		}
		y[i] = s / A[i*n+i]
	}
	return true
}

// ClickOptions steer Clicks.
type ClickOptions struct {
	Threshold float64 // how many times the normal prediction error counts as a click
	MaxLen    int     // longest click in samples
	Passes    int     // 1-4
	HighOnly  bool    // judge only what a first-difference sees (mouth clicks)
}

// Clicks mends clicks that start in x[from:to] and returns how many there were.
// x needs a margin around that range for the model.
func (m *AR) Clicks(x []float64, from, to int, o ClickOptions) int {
	n := len(x)
	count := 0
	for pass := 0; pass < max(1, o.Passes); pass++ {
		if !m.fit(x) {
			return count
		}
		// A click disturbs the forward prediction from its first sample to a
		// model length past its end, and the backward one the other way round.
		// Only the click itself disturbs both.
		res := m.res[:n]
		clear(res[:Order])
		clear(res[n-Order:])
		for i := Order; i < n-Order; i++ {
			f, b := x[i], x[i]
			for k := 1; k <= Order; k++ {
				f += m.a[k] * x[i-k]
				b += m.a[k] * x[i+k]
			}
			res[i] = math.Min(math.Abs(f), math.Abs(b))
		}
		if o.HighOnly {
			// favour ticks: compare with the residual envelope close by
			p := 0.0
			for i := Order; i < n; i++ {
				p += 0.004 * (res[i] - p)
				res[i] = math.Max(0, res[i]-1.5*p)
			}
		}
		s := m.srt[:n-2*Order]
		copy(s, res[Order:n-Order])
		hi := selectK(s, int(float64(len(s))*0.97))
		sigma := selectK(s, len(s)/2) / 0.4
		// vowels have a spiky residual of their own: stay above it
		thr := math.Max(o.Threshold*sigma, 0.3*o.Threshold*hi)
		thr = math.Max(thr, 1e-6)
		found := 0
		for i := max(from, 2*Order); i < min(to, n-2*Order); i++ {
			if res[i] < thr {
				continue
			}
			a, b := i, i+1
			quiet := 0
			low := math.Max(thr*0.35, 2.5*sigma)
			for j := i + 1; j < min(n-Order, i+o.MaxLen+8) && quiet < 6; j++ {
				if res[j] > low {
					b, quiet = j+1, 0
				} else {
					quiet++
				}
			}
			a = max(Order, a-2)
			b = min(n-Order, b+1)
			if b-a > m.maxGap || b-a > o.MaxLen+4 {
				i = b
				continue // too long to be a click: leave it
			}
			if m.fill(x, a, b) {
				found++
			}
			i = b
		}
		count += found
		if found == 0 {
			break
		}
	}
	return count
}

// selectK returns the k-th smallest value, reordering x.
func selectK(x []float64, k int) float64 {
	lo, hi := 0, len(x)-1
	for lo < hi {
		p := x[(lo+hi)/2]
		i, j := lo, hi
		for i <= j {
			for x[i] < p {
				i++
			}
			for x[j] > p {
				j--
			}
			if i <= j {
				x[i], x[j] = x[j], x[i]
				i++
				j--
			}
		}
		if k <= j {
			hi = j
		} else if k >= i {
			lo = i
		} else {
			return x[k]
		}
	}
	return x[k]
}
