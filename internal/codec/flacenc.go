package codec

import (
	"bufio"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"hash"
	"io"
	"math"
	"math/bits"
	"runtime"
	"sync"
)

// bitWriter packs big-endian bits.
type bitWriter struct {
	b   []byte
	acc uint64
	n   uint
}

func (w *bitWriter) put(v uint64, n uint) {
	if n > 32 {
		w.put(v>>32, n-32)
		n = 32
	}
	v &= 1<<n - 1
	w.acc = w.acc<<n | v
	w.n += n
	for w.n >= 8 {
		w.n -= 8
		w.b = append(w.b, byte(w.acc>>w.n))
	}
}

func (w *bitWriter) signed(v int64, n uint) { w.put(uint64(v), n) }

func (w *bitWriter) unary(n uint32) {
	for n >= 32 {
		w.put(0, 32)
		n -= 32
	}
	w.put(1, uint(n)+1)
}

func (w *bitWriter) align() {
	if w.n > 0 {
		w.put(0, 8-w.n)
	}
}

var crc8Table, crc16Table = func() (a [256]byte, b [256]uint16) {
	for i := range a {
		c := byte(i)
		d := uint16(i) << 8
		for k := 0; k < 8; k++ {
			if c&0x80 != 0 {
				c = c<<1 ^ 0x07
			} else {
				c <<= 1
			}
			if d&0x8000 != 0 {
				d = d<<1 ^ 0x8005
			} else {
				d <<= 1
			}
		}
		a[i], b[i] = c, d
	}
	return
}()

func crc8(b []byte) (c byte) {
	for _, x := range b {
		c = crc8Table[c^x]
	}
	return
}

func crc16(b []byte) (c uint16) {
	for _, x := range b {
		c = c<<8 ^ crc16Table[byte(c>>8)^x]
	}
	return
}

// flacEffort is what one compression level tries.
type flacEffort struct {
	lpc       int // highest LPC order, 0 = fixed predictors only
	windows   int // analysis windows tried
	partition int // highest Rice partition order
	midSide   bool
	orders    int // LPC orders tried around the estimated best
}

var flacLevels = [9]flacEffort{
	{0, 0, 3, false, 0},
	{0, 0, 3, true, 0},
	{4, 1, 4, true, 1},
	{6, 1, 4, true, 1},
	{8, 1, 5, true, 1},
	{8, 1, 5, true, 2},
	{8, 3, 6, true, 2},
	{12, 3, 6, true, 2},
	{12, 5, 6, true, 3},
}

const flacBlock = 4096

type flacWriter struct {
	w        io.WriteSeeker
	bw       *bufio.Writer
	start    int64
	rate     int
	ch, bits int
	effort   flacEffort
	q        *Quantizer
	pend     [][]int32
	pendN    int
	batch    int
	encs     []*flacFrame
	out      [][]byte
	sum      hash.Hash
	raw      []byte
	frame    uint64
	total    int64
	audio    int64 // bytes of frames written
	minF     int
	maxF     int
	seekAt   int64
	seekN    int
	points   [][3]uint64
	interval int64
}

func newFLAC(w io.WriteSeeker, rate, ch int, o Options) (Encoder, error) {
	at, err := w.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	f := &flacWriter{w: w, bw: bufio.NewWriterSize(w, 1<<17), start: at, rate: rate, ch: ch, bits: o.Bits, effort: flacLevels[o.Level], sum: md5.New(), minF: 1 << 30}
	if f.q, err = NewQuantizer(o.Bits, o.Dither, rate, ch, o.Seed); err != nil {
		return nil, err
	}
	f.batch = max(1, runtime.GOMAXPROCS(0)) * 2
	f.pend = make([][]int32, ch)
	for c := range f.pend {
		f.pend[c] = make([]int32, f.batch*flacBlock)
	}
	f.encs, f.out = make([]*flacFrame, f.batch), make([][]byte, f.batch)
	// One seek point every ten seconds, or up to 100 when the length is unknown.
	f.interval = int64(rate) * 10
	f.seekN = 100
	if o.Frames > 0 {
		f.seekN = int(min(2000, o.Frames/f.interval+1))
		f.interval = max(f.interval, o.Frames/2000)
	}
	head := append([]byte("fLaC"), make([]byte, 38)...)
	head = append(head, 3, byte(f.seekN*18>>16), byte(f.seekN*18>>8), byte(f.seekN*18))
	f.seekAt = int64(len(head))
	head = append(head, make([]byte, f.seekN*18)...)
	if n := len(o.Picture); n > 0 {
		head = append(head, 6, byte(n>>16), byte(n>>8), byte(n))
		head = append(head, o.Picture...)
	}
	c := CommentHeader(Vendor, o.Comments)
	head = append(head, 0x84, byte(len(c)>>16), byte(len(c)>>8), byte(len(c)))
	head = append(head, c...)
	_, err = f.bw.Write(head)
	return f, err
}

func (f *flacWriter) Clipped() int { return f.q.Clipped() }

func (f *flacWriter) Write(ch [][]float32) error {
	if len(ch) != f.ch {
		return errors.New("codec: wrong channel count")
	}
	for at := 0; at < len(ch[0]); {
		n := min(len(ch[0])-at, f.batch*flacBlock-f.pendN)
		for c := range ch {
			f.q.Quantize(c, ch[c][at:at+n], f.pend[c][f.pendN:f.pendN+n])
		}
		at += n
		f.pendN += n
		if f.pendN == f.batch*flacBlock {
			if err := f.flush(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (f *flacWriter) flush() error {
	n := f.pendN
	if n == 0 {
		return nil
	}
	bps := f.bits / 8
	if len(f.raw) < n*f.ch*bps {
		f.raw = make([]byte, n*f.ch*bps)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		k := 0
		for i := 0; i < n; i++ {
			for c := 0; c < f.ch; c++ {
				s := f.pend[c][i]
				f.raw[k], f.raw[k+1] = byte(s), byte(s>>8)
				if bps == 3 {
					f.raw[k+2] = byte(s >> 16)
				}
				k += bps
			}
		}
		f.sum.Write(f.raw[:k])
	}()
	blocks := (n + flacBlock - 1) / flacBlock
	for b := 0; b < blocks; b++ {
		if f.encs[b] == nil {
			f.encs[b] = &flacFrame{}
		}
		wg.Add(1)
		go func(b int) {
			defer wg.Done()
			x := make([][]int32, f.ch)
			for c := range x {
				x[c] = f.pend[c][b*flacBlock : min(n, (b+1)*flacBlock)]
			}
			f.out[b] = f.encs[b].encode(x, f.bits, f.rate, f.frame+uint64(b), f.effort)
		}(b)
	}
	wg.Wait()
	for b := 0; b < blocks; b++ {
		size := min(flacBlock, n-b*flacBlock)
		if len(f.points) < f.seekN && f.total >= int64(len(f.points))*f.interval {
			f.points = append(f.points, [3]uint64{uint64(f.total), uint64(f.audio), uint64(size)})
		}
		if _, err := f.bw.Write(f.out[b]); err != nil {
			return err
		}
		f.audio += int64(len(f.out[b]))
		f.minF, f.maxF = min(f.minF, len(f.out[b])), max(f.maxF, len(f.out[b]))
		f.total += int64(size)
	}
	f.frame += uint64(blocks)
	f.pendN = 0
	return nil
}

func (f *flacWriter) Close() error {
	if err := f.flush(); err != nil {
		return err
	}
	if err := f.bw.Flush(); err != nil {
		return err
	}
	end, err := f.w.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if f.total == 0 {
		f.minF = 0
	}
	var w bitWriter
	w.put(34, 32) // STREAMINFO, 34 bytes
	w.put(flacBlock, 16)
	w.put(flacBlock, 16)
	w.put(uint64(f.minF), 24)
	w.put(uint64(f.maxF), 24)
	w.put(uint64(f.rate), 20)
	w.put(uint64(f.ch-1), 3)
	w.put(uint64(f.bits-1), 5)
	w.put(uint64(f.total), 36)
	info := append(w.b, f.sum.Sum(nil)...)
	seek := make([]byte, 0, f.seekN*18)
	for i := 0; i < f.seekN; i++ {
		p := [3]uint64{math.MaxUint64, 0, 0}
		if i < len(f.points) {
			p = f.points[i]
		}
		seek = binary.BigEndian.AppendUint64(seek, p[0])
		seek = binary.BigEndian.AppendUint64(seek, p[1])
		seek = binary.BigEndian.AppendUint16(seek, uint16(p[2]))
	}
	for _, x := range []struct {
		at int64
		b  []byte
	}{{4, info}, {f.seekAt, seek}} {
		if _, err := f.w.Seek(f.start+x.at, io.SeekStart); err != nil {
			return err
		}
		if _, err := f.w.Write(x.b); err != nil {
			return err
		}
	}
	_, err = f.w.Seek(end, io.SeekStart)
	return err
}

// flacFrame encodes one block; it keeps its scratch memory between calls.
type flacFrame struct {
	mid, side []int32
	sub       [4]flacSub
	w         bitWriter
	win       []float64
	winN      int
}

func (e *flacFrame) encode(x [][]int32, bps, rate int, num uint64, ef flacEffort) []byte {
	n := len(x[0])
	assign := len(x) - 1
	use := []*flacSub{}
	if len(x) == 2 && ef.midSide {
		if cap(e.mid) < n {
			e.mid, e.side = make([]int32, flacBlock), make([]int32, flacBlock)
		}
		m, s := e.mid[:n], e.side[:n]
		for i := range m {
			l, r := x[0][i], x[1][i]
			m[i], s[i] = (l+r)>>1, l-r
		}
		cost := [4]int{e.plan(0, x[0], bps, ef), e.plan(1, x[1], bps, ef), e.plan(2, m, bps, ef), e.plan(3, s, bps+1, ef)}
		best := cost[0] + cost[1]
		pick := [2]int{0, 1}
		for _, o := range []struct{ assign, a, b int }{{8, 0, 3}, {9, 3, 1}, {10, 2, 3}} {
			if c := cost[o.a] + cost[o.b]; c < best {
				best, assign, pick = c, o.assign, [2]int{o.a, o.b}
			}
		}
		use = append(use, &e.sub[pick[0]], &e.sub[pick[1]])
	}
	w := &e.w
	w.b, w.acc, w.n = w.b[:0], 0, 0
	w.put(0xFFF8, 16)
	size, rateBits := uint64(7), uint64(0)
	if n == flacBlock {
		size = 12
	}
	switch rate {
	case 88200:
		rateBits = 1
	case 176400:
		rateBits = 2
	case 192000:
		rateBits = 3
	case 8000:
		rateBits = 4
	case 16000:
		rateBits = 5
	case 22050:
		rateBits = 6
	case 24000:
		rateBits = 7
	case 32000:
		rateBits = 8
	case 44100:
		rateBits = 9
	case 48000:
		rateBits = 10
	case 96000:
		rateBits = 11
	}
	w.put(size, 4)
	w.put(rateBits, 4)
	w.put(uint64(assign), 4)
	w.put(map[int]uint64{16: 4, 24: 6}[bps], 3)
	w.put(0, 1)
	// frame number, UTF-8 style
	if num < 0x80 {
		w.put(num, 8)
	} else {
		k := uint(1)
		for num >= 1<<(5*k+6) {
			k++
		}
		w.put(uint64(0xff<<(7-k-0)&0xff)&^(1<<(6-k))|num>>(6*k), 8)
		for k > 0 {
			k--
			w.put(0x80|num>>(6*k)&0x3f, 8)
		}
	}
	if n != flacBlock {
		w.put(uint64(n-1), 16)
	}
	w.put(uint64(crc8(w.b)), 8)
	if len(use) == 2 {
		use[0].write(w)
		use[1].write(w)
	} else {
		for _, c := range x {
			e.plan(0, c, bps, ef)
			e.sub[0].write(w)
		}
	}
	w.align()
	w.put(uint64(crc16(w.b)), 16)
	return w.b
}

type flacSub struct {
	kind   int // 0 constant, 1 verbatim, 2 fixed, 3 lpc
	bps    int
	wasted uint
	x      []int32
	xbuf   []int32
	order  int
	coef   [32]int32
	prec   int
	shift  int
	res    []int32
	try    []int32
	rice   ricePlan
	cost   int
}

func (e *flacFrame) plan(slot int, in []int32, bps int, ef flacEffort) int {
	s := &e.sub[slot]
	s.bps, s.wasted, s.x = bps, 0, in
	n := len(in)
	var or int32
	same := true
	for _, v := range in {
		or |= v
		same = same && v == in[0]
	}
	if same {
		s.kind, s.cost = 0, 8+bps
		return s.cost
	}
	if tz := uint(bits.TrailingZeros32(uint32(or))); tz > 0 {
		s.wasted = tz
		s.bps -= int(tz)
		s.xbuf = append(s.xbuf[:0], in...)
		for i := range s.xbuf {
			s.xbuf[i] >>= tz
		}
		s.x = s.xbuf
	}
	x := s.x
	if cap(s.res) < n {
		s.res, s.try = make([]int32, flacBlock), make([]int32, flacBlock)
	}
	s.kind, s.cost = 1, 8+int(s.wasted)+n*s.bps
	// Fixed predictors: pick the order with the smallest residual.
	if n > 4 {
		var sum [5]uint64
		d := [4]int64{}
		for i, v := range x {
			a := int64(v)
			for k := 0; k < 5; k++ {
				if i >= 4 {
					if a < 0 {
						sum[k] += uint64(-a)
					} else {
						sum[k] += uint64(a)
					}
				}
				if k < 4 {
					a, d[k] = a-d[k], a
				}
			}
		}
		o := 0
		for k := 1; k < 5; k++ {
			if sum[k] < sum[o] {
				o = k
			}
		}
		if ok := fixedResidual(x, o, s.try[:n-o]); ok {
			s.consider(2, o, ef, 8+int(s.wasted)+o*s.bps)
		}
	}
	if ef.lpc > 0 && n > 64 {
		e.planLPC(s, ef)
	}
	return s.cost
}

// consider keeps s.try as the residual when it is the cheapest so far.
func (s *flacSub) consider(kind, order int, ef flacEffort, head int) bool {
	n := len(s.x)
	r := planRice(s.try[:n-order], n, order, ef.partition)
	if c := head + r.bits; c < s.cost {
		s.kind, s.order, s.rice, s.cost = kind, order, r, c
		s.res, s.try = s.try, s.res
		return true
	}
	return false
}

func fixedResidual(x []int32, o int, out []int32) bool {
	big := int64(0)
	for i := o; i < len(x); i++ {
		var v int64
		switch o {
		case 0:
			v = int64(x[i])
		case 1:
			v = int64(x[i]) - int64(x[i-1])
		case 2:
			v = int64(x[i]) - 2*int64(x[i-1]) + int64(x[i-2])
		case 3:
			v = int64(x[i]) - 3*int64(x[i-1]) + 3*int64(x[i-2]) - int64(x[i-3])
		case 4:
			v = int64(x[i]) - 4*int64(x[i-1]) + 6*int64(x[i-2]) - 4*int64(x[i-3]) + int64(x[i-4])
		}
		out[i-o] = int32(v)
		if v < 0 {
			v = -v
		}
		big |= v
	}
	return big < 1<<30
}

// window fills e.win: a Tukey window over part of the block.
func (e *flacFrame) window(k, n int) []float64 {
	if e.winN != n || e.win == nil {
		e.win, e.winN = make([]float64, 5*n), n
		for i := range [5]int{} {
			from, to, taper := 0., 1., .5
			switch i {
			case 1:
				from, to, taper = 0, .5, .2
			case 2:
				from, to, taper = .5, 1, .2
			case 3:
				from, to, taper = .25, .75, .3
			case 4:
				taper = 1
			}
			w := e.win[i*n : (i+1)*n]
			a, b := from*float64(n), to*float64(n)
			edge := taper * (b - a) / 2
			for j := range w {
				t := float64(j) + .5
				switch {
				case t < a || t > b:
				case t < a+edge:
					w[j] = .5 - .5*math.Cos(math.Pi*(t-a)/edge)
				case t > b-edge:
					w[j] = .5 - .5*math.Cos(math.Pi*(b-t)/edge)
				default:
					w[j] = 1
				}
			}
		}
	}
	return e.win[k*n : (k+1)*n]
}

func (e *flacFrame) planLPC(s *flacSub, ef flacEffort) {
	n := len(s.x)
	var buf [flacBlock]float64
	prec := 12
	if n < 1024 {
		prec = 10
	}
	if s.bps > 17 {
		prec = 14
	}
	for k := 0; k < ef.windows; k++ {
		win := e.window(k, n)
		d := buf[:n]
		for i, v := range s.x {
			d[i] = float64(v) * win[i]
		}
		var ac [33]float64
		for lag := 0; lag <= ef.lpc; lag++ {
			var a0, a1, a2, a3 float64
			u, v := d[lag:], d[:n-lag]
			m := len(u) &^ 3
			for i := 0; i < m; i += 4 {
				a0 += u[i] * v[i]
				a1 += u[i+1] * v[i+1]
				a2 += u[i+2] * v[i+2]
				a3 += u[i+3] * v[i+3]
			}
			for i := m; i < len(u); i++ {
				a0 += u[i] * v[i]
			}
			ac[lag] = a0 + a1 + a2 + a3
		}
		if ac[0] <= 0 {
			continue
		}
		// Levinson-Durbin, keeping the predictor of every order.
		var lpc [33][32]float64
		var guess [33]float64
		var a [32]float64
		errp := ac[0]
		last := 0
		for o := 1; o <= ef.lpc; o++ {
			r := ac[o]
			for j := 0; j < o-1; j++ {
				r -= a[j] * ac[o-1-j]
			}
			r /= errp
			var b [32]float64
			copy(b[:], a[:])
			for j := 0; j < o-1; j++ {
				a[j] = b[j] - r*b[o-2-j]
			}
			a[o-1] = r
			errp *= 1 - r*r
			lpc[o] = a
			last = o
			if errp <= 0 {
				guess[o] = float64(o * (s.bps + prec))
				break
			}
			// Bits a Laplacian residual of this energy needs, plus the header.
			per := math.Max(0, .5*math.Log2(2*math.E*math.E*errp/float64(n)))
			guess[o] = per*float64(n-o) + float64(o*(s.bps+prec))
		}
		tried := 0
		var done [33]bool
		for tried < ef.orders {
			best := 0
			for o := 1; o <= last; o++ {
				if !done[o] && (best == 0 || guess[o] < guess[best]) {
					best = o
				}
			}
			if best == 0 {
				break
			}
			done[best] = true
			tried++
			var q [32]int32
			shift, ok := quantizeLPC(lpc[best][:best], prec, q[:])
			if !ok || !lpcResidual(s.x, q[:best], shift, s.try) {
				continue
			}
			if s.consider(3, best, ef, 8+int(s.wasted)+best*s.bps+9+best*prec) {
				s.coef, s.shift, s.prec = q, shift, prec
			}
		}
	}
}

func quantizeLPC(c []float64, prec int, q []int32) (int, bool) {
	m := 0.
	for _, v := range c {
		m = math.Max(m, math.Abs(v))
	}
	if m <= 0 || m != m {
		return 0, false
	}
	_, e := math.Frexp(m)
	shift := prec - 1 - e
	if shift > 15 {
		shift = 15
	}
	if shift < 0 {
		return 0, false
	}
	top := float64(int(1)<<(prec-1) - 1)
	scale := float64(int(1) << shift)
	carry := 0.
	for i, v := range c {
		carry += v * scale
		r := math.Max(-top-1, math.Min(top, math.Round(carry)))
		carry -= r
		q[i] = int32(r)
	}
	return shift, true
}

func lpcResidual(x, q []int32, shift int, out []int32) bool {
	o := len(q)
	var big int64
	// The two common orders are unrolled; the rest take the loop.
	if o == 8 {
		c0, c1, c2, c3, c4, c5, c6, c7 := int64(q[0]), int64(q[1]), int64(q[2]), int64(q[3]), int64(q[4]), int64(q[5]), int64(q[6]), int64(q[7])
		for i := 8; i < len(x); i++ {
			h := x[i-8 : i+1 : i+1]
			p := c0*int64(h[7]) + c1*int64(h[6]) + c2*int64(h[5]) + c3*int64(h[4]) + c4*int64(h[3]) + c5*int64(h[2]) + c6*int64(h[1]) + c7*int64(h[0])
			v := int64(h[8]) - p>>shift
			out[i-8] = int32(v)
			big |= v ^ v>>63
		}
		return big < 1<<30
	}
	for i := o; i < len(x); i++ {
		var p int64
		h := x[i-o : i]
		for j, c := range q {
			p += int64(c) * int64(h[o-1-j])
		}
		v := int64(x[i]) - p>>shift
		out[i-o] = int32(v)
		big |= v ^ v>>63
	}
	return big < 1<<30
}

type ricePlan struct {
	order int
	k     [64]uint8
	wide  bool // 5-bit parameters
	bits  int
}

func zigzag(v int32) uint32 { return uint32(v<<1) ^ uint32(v>>31) }

// riceGuess estimates the best parameter and its cost for count values that
// sum to sum after zigzag mapping.
func riceGuess(sum uint64, count int) (k uint8, cost int) {
	if count == 0 {
		return 0, 0
	}
	est := func(k uint8) int {
		q := (float64(sum) - float64(count)*(float64(uint64(1)<<k)-1)/2) / float64(uint64(1)<<k)
		return count*(1+int(k)) + int(math.Max(0, q))
	}
	m := sum / uint64(count)
	k = uint8(max(0, bits.Len64(m)-1))
	cost = est(k)
	for _, j := range []int{int(k) - 1, int(k) + 1} {
		if j >= 0 && j <= 30 {
			if c := est(uint8(j)); c < cost {
				k, cost = uint8(j), c
			}
		}
	}
	return min(k, 30), cost
}

func riceExact(r []int32, k uint8) int {
	s := len(r) * (1 + int(k))
	for _, v := range r {
		s += int(zigzag(v) >> k)
	}
	return s
}

func planRice(r []int32, n, order, maxPart int) ricePlan {
	po := 0
	for po < maxPart && n%(2<<po) == 0 && n>>(po+1) > order {
		po++
	}
	var sums [7][64]uint64
	size := n >> po
	at := 0
	for p := 0; p < 1<<po; p++ {
		c := size
		if p == 0 {
			c -= order
		}
		var s uint64
		for _, v := range r[at : at+c] {
			s += uint64(zigzag(v))
		}
		sums[po][p] = s
		at += c
	}
	for o := po - 1; o >= 0; o-- {
		for p := 0; p < 1<<o; p++ {
			sums[o][p] = sums[o+1][2*p] + sums[o+1][2*p+1]
		}
	}
	best := ricePlan{bits: math.MaxInt}
	for o := po; o >= 0; o-- {
		pl := ricePlan{order: o}
		for p := 0; p < 1<<o; p++ {
			c := n >> o
			if p == 0 {
				c -= order
			}
			k, cost := riceGuess(sums[o][p], c)
			pl.k[p] = k
			pl.wide = pl.wide || k > 14
			pl.bits += cost + 4
		}
		if pl.wide {
			pl.bits += 1 << o
		}
		if pl.bits < best.bits {
			best = pl
		}
	}
	// Exact cost and final parameter choice for the winner.
	total, at := 6, 0
	best.wide = false
	for p := 0; p < 1<<best.order; p++ {
		c := n >> best.order
		if p == 0 {
			c -= order
		}
		part := r[at : at+c]
		at += c
		k := best.k[p]
		cost := riceExact(part, k)
		for k > 0 {
			d := riceExact(part, k-1)
			if d >= cost {
				break
			}
			k, cost = k-1, d
		}
		if k == best.k[p] {
			for k < 30 {
				d := riceExact(part, k+1)
				if d >= cost {
					break
				}
				k, cost = k+1, d
			}
		}
		best.k[p] = k
		best.wide = best.wide || k > 14
		total += cost
	}
	per := 4
	if best.wide {
		per = 5
	}
	best.bits = total + per<<best.order
	return best
}

func (s *flacSub) write(w *bitWriter) {
	n := len(s.x)
	head := [4]uint64{0, 1, 8 | uint64(s.order), 32 | uint64(s.order-1)&31}[s.kind]
	w.put(head, 7)
	if s.wasted > 0 && s.kind != 0 {
		w.put(1, 1)
		w.unary(uint32(s.wasted - 1))
	} else {
		w.put(0, 1)
	}
	b := uint(s.bps)
	switch s.kind {
	case 0:
		w.signed(int64(s.x[0]), b)
		return
	case 1:
		for _, v := range s.x {
			w.signed(int64(v), b)
		}
		return
	}
	for _, v := range s.x[:s.order] {
		w.signed(int64(v), b)
	}
	if s.kind == 3 {
		w.put(uint64(s.prec-1), 4)
		w.signed(int64(s.shift), 5)
		for _, c := range s.coef[:s.order] {
			w.signed(int64(c), uint(s.prec))
		}
	}
	per := uint(4)
	if s.rice.wide {
		w.put(1, 2)
		per = 5
	} else {
		w.put(0, 2)
	}
	w.put(uint64(s.rice.order), 4)
	at := 0
	for p := 0; p < 1<<s.rice.order; p++ {
		c := n >> s.rice.order
		if p == 0 {
			c -= s.order
		}
		k := uint(s.rice.k[p])
		w.put(uint64(k), per)
		for _, v := range s.res[at : at+c] {
			u := zigzag(v)
			q := u >> k
			if q+uint32(k) < 32 {
				w.put(1<<k|uint64(u)&(1<<k-1), uint(q)+1+k)
			} else {
				w.unary(q)
				w.put(uint64(u), k)
			}
		}
		at += c
	}
}
