package dsp

import "github.com/apv022/noisemachine/internal/vfft"

// vocSTFT runs a spectral effect on a stereo stream: Hann windows, 75%
// overlap, delay of one frame. frame changes the two spectra in place.
type vocSTFT struct {
	n, hop int
	pos    int // write position in the current hop
	fft    *vfft.Real
	win    []float64
	in     [2][]float64
	out    [2][]float64
	x      []float64
	spec   [2][]complex128
	frame  func(l, r []complex128)
}

func newVocSTFT(n int, frame func(l, r []complex128)) *vocSTFT {
	s := &vocSTFT{n: n, hop: n / 4, fft: vfft.New(n), win: vfft.Hann(n), x: make([]float64, n), frame: frame}
	for c := range s.in {
		s.in[c], s.out[c] = make([]float64, n), make([]float64, n)
		s.spec[c] = make([]complex128, s.fft.Bins())
	}
	return s
}

func (s *vocSTFT) process(l, r []float32) {
	for i := range l {
		k := s.n - s.hop + s.pos
		s.in[0][k], s.in[1][k] = float64(l[i]), float64(r[i])
		l[i], r[i] = float32(s.out[0][s.pos]), float32(s.out[1][s.pos])
		s.pos++
		if s.pos < s.hop {
			continue
		}
		s.pos = 0
		for c := range s.in {
			in, out := s.in[c], s.out[c]
			for j, w := range s.win {
				s.x[j] = in[j] * w
			}
			s.fft.Forward(s.x, s.spec[c])
			copy(in, in[s.hop:])
			copy(out, out[s.hop:])
			clear(out[s.n-s.hop:])
		}
		s.frame(s.spec[0], s.spec[1])
		for c := range s.in {
			s.fft.Inverse(s.spec[c], s.x)
			out := s.out[c]
			for j, w := range s.win {
				out[j] += s.x[j] * w * (1 / 1.5)
			}
		}
	}
}

// vocFrameSize picks about 43 ms at any rate.
func vocFrameSize(fs float64) int { return vfft.Size(int(fs * 0.03)) }
