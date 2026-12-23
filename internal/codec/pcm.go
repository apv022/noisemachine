package codec

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// Chunk is one RIFF or AIFF chunk.
type Chunk struct {
	ID   string
	Data []byte
}

type pcmWriter struct {
	w      io.WriteSeeker
	bw     *bufio.Writer
	start  int64
	rate   int
	ch     int
	bits   int
	order  binary.ByteOrder
	q      *Quantizer
	ints   [][]int32
	out    []byte
	frames int64
	limit  int64 // most data bytes the container can hold
	finish func(data int64) error
}

func newPCM(w io.WriteSeeker, rate, ch int, o Options, order binary.ByteOrder) (*pcmWriter, error) {
	at, err := w.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	p := &pcmWriter{w: w, bw: bufio.NewWriterSize(w, 1<<17), start: at, rate: rate, ch: ch, bits: o.Bits, order: order, ints: make([][]int32, ch)}
	if o.Bits < 32 {
		if p.q, err = NewQuantizer(o.Bits, o.Dither, rate, ch, o.Seed); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func (p *pcmWriter) Clipped() int {
	if p.q == nil {
		return 0
	}
	return p.q.Clipped()
}

func (p *pcmWriter) Write(ch [][]float32) error {
	if len(ch) != p.ch {
		return errors.New("codec: wrong channel count")
	}
	n := len(ch[0])
	bps := p.bits / 8
	size := n * p.ch * bps
	if p.limit > 0 && (p.frames+int64(n))*int64(p.ch*bps) > p.limit {
		return errors.New("the file would pass the 4 GB limit of this format; use WAV or FLAC")
	}
	if cap(p.out) < size {
		p.out = make([]byte, size)
	}
	out := p.out[:size]
	step := p.ch * bps
	for c, x := range ch {
		if p.q == nil {
			for i, v := range x {
				p.order.PutUint32(out[i*step+c*4:], math.Float32bits(v))
			}
			continue
		}
		if cap(p.ints[c]) < n {
			p.ints[c] = make([]int32, n)
		}
		v := p.ints[c][:n]
		p.q.Quantize(c, x, v)
		little := p.order == binary.ByteOrder(binary.LittleEndian)
		for i, s := range v {
			b := out[i*step+c*bps:]
			switch {
			case bps == 2:
				p.order.PutUint16(b, uint16(s))
			case little:
				b[0], b[1], b[2] = byte(s), byte(s>>8), byte(s>>16)
			default:
				b[2], b[1], b[0] = byte(s), byte(s>>8), byte(s>>16)
			}
		}
	}
	p.frames += int64(n)
	_, err := p.bw.Write(out)
	return err
}

func (p *pcmWriter) Close() error {
	data := p.frames * int64(p.ch*p.bits/8)
	if data%2 == 1 {
		p.bw.WriteByte(0)
	}
	if err := p.bw.Flush(); err != nil {
		return err
	}
	end, err := p.w.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if err := p.finish(data); err != nil {
		return err
	}
	_, err = p.w.Seek(end, io.SeekStart)
	return err
}

func (p *pcmWriter) put(at int64, b []byte) error {
	if _, err := p.w.Seek(p.start+at, io.SeekStart); err != nil {
		return err
	}
	_, err := p.w.Write(b)
	return err
}

const riffMax = 1<<32 - 1<<16

func newWAV(w io.WriteSeeker, rate, ch int, o Options) (Encoder, error) {
	p, err := newPCM(w, rate, ch, o, binary.LittleEndian)
	if err != nil {
		return nil, err
	}
	bps := o.Bits / 8
	extra := int64(0)
	for _, c := range o.Chunks {
		if len(c.ID) != 4 {
			return nil, fmt.Errorf("wav: bad chunk id %q", c.ID)
		}
		extra += 8 + int64(len(c.Data)+len(c.Data)%2)
	}
	// Room for a ds64 chunk is only kept when the file might need RF64.
	big := o.Frames <= 0 || o.Frames*int64(ch*bps)+extra+200 > riffMax
	h := []byte("RIFF\x00\x00\x00\x00WAVE")
	le := binary.LittleEndian
	if big {
		h = append(h, "JUNK"...)
		h = le.AppendUint32(h, 28)
		h = append(h, make([]byte, 28)...)
	}
	format := uint16(1)
	if o.Bits == 32 {
		format = 3
	}
	size := uint32(16)
	if ch > 2 {
		size = 40
	}
	h = append(h, "fmt "...)
	h = le.AppendUint32(h, size)
	if ch > 2 {
		h = le.AppendUint16(h, 0xFFFE)
	} else {
		h = le.AppendUint16(h, format)
	}
	h = le.AppendUint16(h, uint16(ch))
	h = le.AppendUint32(h, uint32(rate))
	h = le.AppendUint32(h, uint32(rate*ch*bps))
	h = le.AppendUint16(h, uint16(ch*bps))
	h = le.AppendUint16(h, uint16(o.Bits))
	if ch > 2 {
		h = le.AppendUint16(h, 22)
		h = le.AppendUint16(h, uint16(o.Bits))
		h = le.AppendUint32(h, 0)
		h = le.AppendUint16(h, format)
		h = append(h, "\x00\x00\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71"...)
	}
	for _, c := range o.Chunks {
		h = append(h, c.ID...)
		h = le.AppendUint32(h, uint32(len(c.Data)))
		h = append(h, c.Data...)
		if len(c.Data)%2 == 1 {
			h = append(h, 0)
		}
	}
	h = append(h, "data\x00\x00\x00\x00"...)
	if !big {
		p.limit = riffMax - int64(len(h))
	}
	head := int64(len(h))
	p.finish = func(data int64) error {
		riff := head - 8 + data + data%2
		if riff <= riffMax {
			var b [4]byte
			le.PutUint32(b[:], uint32(riff))
			if err := p.put(4, b[:]); err != nil {
				return err
			}
			le.PutUint32(b[:], uint32(data))
			return p.put(head-4, b[:])
		}
		b := []byte("RF64\xff\xff\xff\xffWAVEds64")
		b = le.AppendUint32(b, 28)
		b = le.AppendUint64(b, uint64(riff))
		b = le.AppendUint64(b, uint64(data))
		b = le.AppendUint64(b, uint64(p.frames))
		b = le.AppendUint32(b, 0)
		if err := p.put(0, b); err != nil {
			return err
		}
		return p.put(head-4, []byte{0xff, 0xff, 0xff, 0xff})
	}
	_, err = p.bw.Write(h)
	return p, err
}

// extended is the 80-bit float AIFF uses for the sample rate.
func extended(x float64) (b [10]byte) {
	if x <= 0 {
		return
	}
	m, e := math.Frexp(x)
	binary.BigEndian.PutUint16(b[:], uint16(e+16382))
	binary.BigEndian.PutUint64(b[2:], uint64(math.Ldexp(m, 64)))
	return
}

func fromExtended(b []byte) float64 {
	e := int(binary.BigEndian.Uint16(b)&0x7fff) - 16383 - 63
	return math.Ldexp(float64(binary.BigEndian.Uint64(b[2:])), e)
}

func newAIFF(w io.WriteSeeker, rate, ch int, o Options) (Encoder, error) {
	p, err := newPCM(w, rate, ch, o, binary.BigEndian)
	if err != nil {
		return nil, err
	}
	be := binary.BigEndian
	x := extended(float64(rate))
	h := []byte("FORM\x00\x00\x00\x00AIFF")
	comm := be.AppendUint16(nil, uint16(ch))
	comm = be.AppendUint32(comm, 0)
	comm = be.AppendUint16(comm, uint16(o.Bits))
	comm = append(comm, x[:]...)
	if o.Bits == 32 {
		copy(h[8:], "AIFC")
		h = append(h, "FVER\x00\x00\x00\x04\xa2\x80\x51\x40"...)
		comm = append(comm, "fl32\x0c32-bit float\x00"...)
	}
	h = append(h, "COMM"...)
	h = be.AppendUint32(h, uint32(len(comm)))
	at := int64(len(h))
	h = append(h, comm...)
	for _, c := range o.Chunks {
		if len(c.ID) != 4 {
			return nil, fmt.Errorf("aiff: bad chunk id %q", c.ID)
		}
		h = append(h, c.ID...)
		h = be.AppendUint32(h, uint32(len(c.Data)))
		h = append(h, c.Data...)
		if len(c.Data)%2 != 0 {
			h = append(h, 0)
		}
	}
	h = append(h, "SSND\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"...)
	head := int64(len(h))
	p.limit = riffMax - head
	p.finish = func(data int64) error {
		var b [4]byte
		be.PutUint32(b[:], uint32(head-8+data+data%2))
		if err := p.put(4, b[:]); err != nil {
			return err
		}
		be.PutUint32(b[:], uint32(p.frames))
		if err := p.put(at+2, b[:]); err != nil {
			return err
		}
		be.PutUint32(b[:], uint32(data+8))
		return p.put(head-12, b[:])
	}
	_, err = p.bw.Write(h)
	return p, err
}
