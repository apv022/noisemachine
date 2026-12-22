package codec

import (
	"errors"
	"math/bits"

	"github.com/apv022/noisemachine/internal/audio"
)

type bitReader struct {
	b   []byte
	pos int // next byte
	acc uint64
	n   uint
	bad bool
}

func (r *bitReader) fill() {
	for r.n <= 56 && r.pos < len(r.b) {
		r.acc |= uint64(r.b[r.pos]) << (56 - r.n)
		r.pos++
		r.n += 8
	}
}

func (r *bitReader) get(n uint) uint64 {
	if n == 0 {
		return 0
	}
	if n > 32 {
		h := r.get(n - 32)
		return h<<32 | r.get(32)
	}
	if r.n < n {
		r.fill()
		if r.n < n {
			r.bad = true
			return 0
		}
	}
	v := r.acc >> (64 - n)
	r.acc <<= n
	r.n -= n
	return v
}

func (r *bitReader) signed(n uint) int64 {
	if n == 0 {
		return 0
	}
	return int64(r.get(n)<<(64-n)) >> (64 - n)
}

func (r *bitReader) unary() uint32 {
	var c uint32
	for {
		if r.n == 0 {
			r.fill()
			if r.n == 0 {
				r.bad = true
				return 0
			}
		}
		if z := uint(bits.LeadingZeros64(r.acc)); z < r.n {
			r.acc <<= z + 1
			r.n -= z + 1
			return c + uint32(z)
		}
		c += uint32(r.n)
		r.acc, r.n = 0, 0
	}
}

func (r *bitReader) align() { r.acc <<= r.n % 8; r.n -= r.n % 8 }

// at is the byte position; only valid when aligned.
func (r *bitReader) at() int { return r.pos - int(r.n/8) }

type flacInfo struct {
	rate, ch, bits int
	total          int64
	block          int
}

var errFLAC = errors.New("flac: damaged frame")

func decodeFLAC(data []byte, lim audio.Limits) (*audio.Buffer, audio.Info, error) {
	info := audio.Info{Container: "FLAC", Format: "pcm"}
	at := skipID3(data)
	if len(data) < at+42 || string(data[at:at+4]) != "fLaC" {
		return nil, info, errors.New("not a FLAC file")
	}
	at += 4
	var si flacInfo
	for {
		if at+4 > len(data) {
			return nil, info, errors.New("flac: truncated header")
		}
		t, n := data[at], int(data[at+1])<<16|int(data[at+2])<<8|int(data[at+3])
		at += 4
		if at+n > len(data) {
			return nil, info, errors.New("flac: truncated header")
		}
		if t&0x7f == 0 && n >= 34 {
			r := bitReader{b: data[at : at+n]}
			r.get(16)
			si.block = int(r.get(16))
			r.get(48)
			si.rate, si.ch, si.bits, si.total = int(r.get(20)), int(r.get(3))+1, int(r.get(5))+1, int64(r.get(36))
		}
		at += n
		if t&0x80 != 0 {
			break
		}
	}
	info.SampleRate, info.Channels, info.BitDepth = si.rate, si.ch, si.bits
	if si.rate < 4000 || si.rate > 384000 || si.bits < 4 {
		return nil, info, errors.New("flac: unsupported stream")
	}
	if si.ch > lim.MaxChannels {
		return nil, info, errTooMany(si.ch)
	}
	if si.total > int64(lim.MaxFrames) {
		return nil, info, errTooLong(lim)
	}
	out := &audio.Buffer{SampleRate: si.rate, Channels: make([][]float32, si.ch)}
	// Trust the header for memory only as far as the file size makes likely.
	hint := int(min(si.total, int64(len(data))*4))
	for c := range out.Channels {
		out.Channels[c] = make([]float32, 0, hint)
	}
	var work [8][]int32
	scale := float32(1) / float32(int64(1)<<(si.bits-1))
	for at+10 < len(data) {
		if data[at] != 0xff || data[at+1]&0xfe != 0xf8 {
			at++
			continue
		}
		n, start, used, err := decodeFrame(data[at:], &si, &work)
		if err != nil {
			at++
			continue
		}
		at += used
		have := out.Frames()
		// Fill the hole left by damaged frames so later audio stays in time.
		if start > int64(have) && start < int64(lim.MaxFrames) && (si.total == 0 || start < si.total) && start-int64(have) < int64(si.rate)*60 {
			for c := range out.Channels {
				out.Channels[c] = append(out.Channels[c], make([]float32, start-int64(have))...)
			}
		}
		if out.Frames()+n > lim.MaxFrames {
			return nil, info, errTooLong(lim)
		}
		for c := range out.Channels {
			for _, v := range work[c][:n] {
				out.Channels[c] = append(out.Channels[c], float32(v)*scale)
			}
		}
	}
	if out.Frames() == 0 {
		return nil, info, errors.New("flac: no audio frames could be read")
	}
	if si.total > 0 && int64(out.Frames()) > si.total {
		for c := range out.Channels {
			out.Channels[c] = out.Channels[c][:si.total]
		}
	}
	info.Frames = out.Frames()
	return out, info, nil
}

func decodeFrame(b []byte, si *flacInfo, work *[8][]int32) (n int, start int64, used int, err error) {
	r := bitReader{b: b}
	r.get(15)
	variable := r.get(1) == 1
	bs, sr, ca, ss := r.get(4), r.get(4), int(r.get(4)), r.get(3)
	if r.get(1) != 0 || bs == 0 || sr == 15 || ca > 10 || ss == 3 {
		return 0, 0, 0, errFLAC
	}
	first := r.get(8)
	num := first
	if first >= 0x80 {
		k := bits.LeadingZeros8(^uint8(first))
		if k < 2 || k > 7 {
			return 0, 0, 0, errFLAC
		}
		num = first & (1<<(7-k) - 1)
		for i := 1; i < k; i++ {
			c := r.get(8)
			if c&0xc0 != 0x80 {
				return 0, 0, 0, errFLAC
			}
			num = num<<6 | c&0x3f
		}
	}
	switch {
	case bs == 1:
		n = 192
	case bs <= 5:
		n = 576 << (bs - 2)
	case bs == 6:
		n = int(r.get(8)) + 1
	case bs == 7:
		n = int(r.get(16)) + 1
	default:
		n = 256 << (bs - 8)
	}
	switch sr {
	case 12:
		r.get(8)
	case 13, 14:
		r.get(16)
	}
	h := r.at()
	if r.bad || h >= len(b) || crc8(b[:h]) != b[h] {
		return 0, 0, 0, errFLAC
	}
	r.get(8)
	bps := [8]int{si.bits, 8, 12, 0, 16, 20, 24, 32}[ss]
	ch := ca + 1
	if ca >= 8 {
		ch = 2
	}
	if bps != si.bits || ch != si.ch {
		return 0, 0, 0, errFLAC
	}
	start = int64(num)
	if !variable {
		start *= int64(si.block)
	}
	for c := 0; c < ch; c++ {
		if cap(work[c]) < n {
			work[c] = make([]int32, n)
		}
		work[c] = work[c][:n]
		b := uint(bps)
		if ca == 8 && c == 1 || ca == 9 && c == 0 || ca == 10 && c == 1 {
			b++
		}
		if b > 32 || !decodeSub(&r, work[c], b) || r.bad {
			return 0, 0, 0, errFLAC
		}
	}
	r.align()
	end := r.at()
	if r.bad || end+2 > len(b) || crc16(b[:end]) != uint16(b[end])<<8|uint16(b[end+1]) {
		return 0, 0, 0, errFLAC
	}
	x, y := work[0], work[1]
	switch ca {
	case 8:
		for i := range x {
			y[i] = x[i] - y[i]
		}
	case 9:
		for i := range x {
			x[i] += y[i]
		}
	case 10:
		for i := range x {
			m := int64(x[i])<<1 | int64(y[i])&1
			x[i], y[i] = int32((m+int64(y[i]))>>1), int32((m-int64(y[i]))>>1)
		}
	}
	return n, start, end + 2, nil
}

func decodeSub(r *bitReader, x []int32, bps uint) bool {
	if r.get(1) != 0 {
		return false
	}
	t := r.get(6)
	wasted := uint(0)
	if r.get(1) == 1 {
		wasted = uint(r.unary()) + 1
		if wasted >= bps {
			return false
		}
		bps -= wasted
	}
	switch {
	case t == 0:
		v := int32(r.signed(bps))
		for i := range x {
			x[i] = v
		}
	case t == 1:
		for i := range x {
			x[i] = int32(r.signed(bps))
		}
	case t >= 8 && t <= 12:
		o := int(t - 8)
		if !warmAndResidual(r, x, bps, o, nil, nil) {
			return false
		}
		for i := o; i < len(x); i++ {
			switch o {
			case 1:
				x[i] += x[i-1]
			case 2:
				x[i] += 2*x[i-1] - x[i-2]
			case 3:
				x[i] += 3*x[i-1] - 3*x[i-2] + x[i-3]
			case 4:
				x[i] += 4*x[i-1] - 6*x[i-2] + 4*x[i-3] - x[i-4]
			}
		}
	case t >= 32:
		o := int(t-32) + 1
		var q [32]int64
		shift := 0
		if !warmAndResidual(r, x, bps, o, q[:o], &shift) {
			return false
		}
		for i := o; i < len(x); i++ {
			var p int64
			h := x[i-o : i]
			for j, c := range q[:o] {
				p += c * int64(h[o-1-j])
			}
			x[i] += int32(p >> shift)
		}
	default:
		return false
	}
	if wasted > 0 {
		for i := range x {
			x[i] <<= wasted
		}
	}
	return true
}

func warmAndResidual(r *bitReader, x []int32, bps uint, o int, q []int64, shift *int) bool {
	if o > len(x) {
		return false
	}
	for i := 0; i < o; i++ {
		x[i] = int32(r.signed(bps))
	}
	if q != nil {
		p := uint(r.get(4)) + 1
		*shift = int(r.signed(5))
		if p == 16 || *shift < 0 {
			return false
		}
		for i := range q {
			q[i] = r.signed(p)
		}
	}
	m := r.get(2)
	if m > 1 {
		return false
	}
	per, esc := uint(4), uint64(15)
	if m == 1 {
		per, esc = 5, 31
	}
	po := r.get(4)
	size := len(x) >> po
	if size<<po != len(x) || size < o {
		return false
	}
	at := o
	for p := 0; p < 1<<po; p++ {
		k := r.get(per)
		end := (p + 1) * size
		if k == esc {
			b := uint(r.get(5))
			for ; at < end; at++ {
				x[at] = int32(r.signed(b))
			}
		} else {
			for ; at < end; at++ {
				u := r.unary()<<k | uint32(r.get(uint(k)))
				x[at] = int32(u>>1) ^ -int32(u&1)
			}
		}
		if r.bad {
			return false
		}
	}
	return true
}
