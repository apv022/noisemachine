package audio

import "math"

// Resample converts buf to rate.
func Resample(buf *Buffer, rate int) *Buffer {
	if buf.SampleRate == rate || buf.Frames() == 0 {
		return buf
	}
	r := NewResampler(buf.SampleRate, rate, len(buf.Channels))
	out := &Buffer{SampleRate: rate, Channels: make([][]float32, len(buf.Channels))}
	for c := range out.Channels {
		out.Channels[c] = make([]float32, 0, r.OutFrames(buf.Frames()))
	}
	add := func(b [][]float32) {
		for c := range b {
			out.Channels[c] = append(out.Channels[c], b[c]...)
		}
	}
	const n = 8192
	view := make([][]float32, len(buf.Channels))
	for i := 0; i < buf.Frames(); i += n {
		for c, ch := range buf.Channels {
			view[c] = ch[i:min(len(ch), i+n)]
		}
		add(r.Process(view))
	}
	add(r.Flush())
	return out
}

// ResampleSlice resamples one channel.
func ResampleSlice(in []float32, from, to int) []float32 {
	b := Resample(&Buffer{SampleRate: from, Channels: [][]float32{in}}, to)
	if from == to || len(in) == 0 {
		return append([]float32{}, in...)
	}
	return b.Channels[0]
}

// Resampler converts the sample rate of a stream with a linear-phase
// polyphase filter: flat to 0.91 of the lower Nyquist frequency, at least
// 120 dB down from Nyquist on. Output lines up with the input (no delay).
type Resampler struct {
	l, m   int // output/input ratio in lowest terms
	half   int // taps each side
	table  [][]float32
	fine   int // table phases when the ratio is too odd for an exact table
	buf    [][]float32
	base   int // input index of buf[c][0]
	in     int // input frames so far
	out    int // next output frame
	result [][]float32
}

const exactPhases = 1300

// NewResampler prepares a conversion.
func NewResampler(from, to, channels int) *Resampler {
	a, b := from, to
	for b != 0 {
		a, b = b, a%b
	}
	r := &Resampler{l: to / a, m: from / a, buf: make([][]float32, channels), result: make([][]float32, channels)}
	scale := math.Min(1, float64(to)/float64(from)) // of the input rate
	const width, beta = 0.045, 12.6
	taps := (123 - 7.95) / (14.36 * width) / scale
	r.half = int(math.Ceil(taps / 2))
	fc := (1 - width) * scale
	phases := r.l
	if phases > exactPhases {
		phases = 2048
		r.fine = phases
	}
	n := phases
	if r.fine > 0 {
		n++
	}
	r.table = make([][]float32, n)
	for p := range r.table {
		row := make([]float64, 2*r.half)
		var sum float64
		for i := range row {
			x := float64(i-r.half+1) - float64(p)/float64(phases)
			row[i] = sinc(x*fc) * kaiser(x/float64(r.half), beta)
			sum += row[i]
		}
		r.table[p] = make([]float32, len(row))
		for i, v := range row {
			r.table[p][i] = float32(v / sum)
		}
	}
	for c := range r.buf {
		r.buf[c] = make([]float32, r.half, r.half+16384)
	}
	r.base = -r.half
	return r
}

// OutFrames is the output length for n input frames.
func (r *Resampler) OutFrames(n int) int {
	return int((int64(n)*int64(r.l) + int64(r.m) - 1) / int64(r.m))
}

func dot(a, b []float32) float32 {
	b = b[:len(a)]
	var s0, s1, s2, s3 float64
	n := len(a) &^ 3
	for i := 0; i < n; i += 4 {
		s0 += float64(a[i] * b[i])
		s1 += float64(a[i+1] * b[i+1])
		s2 += float64(a[i+2] * b[i+2])
		s3 += float64(a[i+3] * b[i+3])
	}
	for i := n; i < len(a); i++ {
		s0 += float64(a[i] * b[i])
	}
	return float32(s0 + s1 + s2 + s3)
}

func (r *Resampler) run(limit int) [][]float32 {
	avail := r.base + len(r.buf[0])
	start := r.out
	for c := range r.buf {
		r.result[c] = r.result[c][:0]
		buf := r.buf[c]
		j := start
		for ; j < limit; j++ {
			pos := int64(j) * int64(r.m)
			i0, ph := int(pos/int64(r.l)), int(pos%int64(r.l))
			if i0+r.half >= avail {
				break
			}
			w := buf[i0-r.half+1-r.base:][:2*r.half]
			var y float32
			if r.fine > 0 {
				x := float64(ph) / float64(r.l) * float64(r.fine)
				k := int(x)
				f := float32(x - float64(k))
				y = dot(r.table[k], w)*(1-f) + dot(r.table[k+1], w)*f
			} else {
				y = dot(r.table[ph], w)
			}
			r.result[c] = append(r.result[c], y)
		}
		r.out = j
	}
	// Drop input no later output needs.
	keep := int(int64(r.out)*int64(r.m)/int64(r.l)) - r.half - r.base
	if keep > 0 {
		keep = min(keep, len(r.buf[0]))
		for c := range r.buf {
			n := copy(r.buf[c], r.buf[c][keep:])
			r.buf[c] = r.buf[c][:n]
		}
		r.base += keep
	}
	return r.result
}

// Process converts a planar block. The result is valid until the next call.
func (r *Resampler) Process(in [][]float32) [][]float32 {
	for c := range r.buf {
		r.buf[c] = append(r.buf[c], in[c]...)
	}
	r.in += len(in[0])
	return r.run(math.MaxInt)
}

// Flush returns the frames still inside the filter.
func (r *Resampler) Flush() [][]float32 {
	for c := range r.buf {
		r.buf[c] = append(r.buf[c], make([]float32, r.half+1)...)
	}
	return r.run(r.OutFrames(r.in))
}
