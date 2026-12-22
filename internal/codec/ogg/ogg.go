// Package ogg reads and writes Ogg pages and packets.
package ogg

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
)

var crcTable = func() (t [256]uint32) {
	for i := range t {
		c := uint32(i) << 24
		for k := 0; k < 8; k++ {
			if c&0x80000000 != 0 {
				c = c<<1 ^ 0x04c11db7
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return
}()

func crc(b []byte) uint32 {
	var c uint32
	for _, x := range b {
		c = c<<8 ^ crcTable[byte(c>>24)^x]
	}
	return c
}

// Page flags.
const (
	Continued = 1
	First     = 2
	Last      = 4
)

// Page is one Ogg page.
type Page struct {
	Flags   byte
	Granule int64
	Serial  uint32
	Seq     uint32
	Lacing  []byte
	Body    []byte
}

// Bytes serialises the page with a fresh checksum.
func (p *Page) Bytes() []byte {
	b := make([]byte, 27, 27+len(p.Lacing)+len(p.Body))
	copy(b, "OggS")
	b[5] = p.Flags
	binary.LittleEndian.PutUint64(b[6:], uint64(p.Granule))
	binary.LittleEndian.PutUint32(b[14:], p.Serial)
	binary.LittleEndian.PutUint32(b[18:], p.Seq)
	b[26] = byte(len(p.Lacing))
	b = append(append(b, p.Lacing...), p.Body...)
	binary.LittleEndian.PutUint32(b[22:], crc(b))
	return b
}

// Reader reads pages, skipping damaged data.
type Reader struct {
	r       *bufio.Reader
	Skipped int64 // bytes that were not part of a valid page
}

// NewReader wraps r.
func NewReader(r io.Reader) *Reader { return &Reader{r: bufio.NewReaderSize(r, 1<<17)} }

// ErrNotOgg is returned when no page is found near the start.
var ErrNotOgg = errors.New("ogg: no pages found")

// Next returns the next valid page or io.EOF.
func (r *Reader) Next() (*Page, error) {
	for {
		h, err := r.r.Peek(27)
		if err != nil {
			return nil, io.EOF
		}
		if string(h[:4]) != "OggS" || h[4] != 0 {
			r.r.Discard(1)
			r.Skipped++
			continue
		}
		n := int(h[26])
		h, err = r.r.Peek(27 + n)
		if err != nil {
			return nil, io.EOF
		}
		size := 27 + n
		for _, l := range h[27:] {
			size += int(l)
		}
		full, err := r.r.Peek(size)
		if err != nil {
			// A truncated or damaged page: look for another one inside it.
			r.r.Discard(1)
			r.Skipped++
			continue
		}
		b := append([]byte{}, full...)
		want := binary.LittleEndian.Uint32(b[22:])
		b[22], b[23], b[24], b[25] = 0, 0, 0, 0
		if crc(b) != want {
			r.r.Discard(1)
			r.Skipped++
			continue
		}
		r.r.Discard(size)
		return &Page{Flags: b[5], Granule: int64(binary.LittleEndian.Uint64(b[6:])), Serial: binary.LittleEndian.Uint32(b[14:]),
			Seq: binary.LittleEndian.Uint32(b[18:]), Lacing: b[27 : 27+n], Body: b[27+n:]}, nil
	}
}

// Packet is a complete packet. Granule is -1 unless it is the last packet
// that ends on its page.
type Packet struct {
	Data    []byte
	Granule int64
	Last    bool // last packet of the stream
	Lost    bool // data was missing before this packet
}

// Packets splits the pages of one logical stream into packets.
type Packets struct {
	MaxPacket int
	part      []byte
	open      bool
	seq       uint32
	started   bool
}

// Add returns the packets that finish on p.
func (a *Packets) Add(p *Page) ([]Packet, error) {
	lost := a.started && p.Seq != a.seq+1
	a.started, a.seq = true, p.Seq
	if lost {
		a.part, a.open = nil, false
	}
	skip := p.Flags&Continued != 0 && !a.open // tail of a packet we do not have
	if p.Flags&Continued == 0 && a.open {
		a.part, a.open, lost = nil, false, true
	}
	var out []Packet
	at := 0
	for _, l := range p.Lacing {
		n := int(l)
		if !skip {
			a.part = append(a.part, p.Body[at:at+n]...)
			a.open = true
			if a.MaxPacket > 0 && len(a.part) > a.MaxPacket {
				return out, errors.New("ogg: packet too large")
			}
		}
		at += n
		if n < 255 {
			if !skip {
				out = append(out, Packet{Data: a.part, Granule: -1, Lost: lost})
				lost = false
			}
			a.part, a.open, skip = nil, false, false
		}
	}
	if len(out) > 0 {
		out[len(out)-1].Granule = p.Granule
		out[len(out)-1].Last = p.Flags&Last != 0
	}
	return out, nil
}

// Writer packs packets into pages.
type Writer struct {
	w       io.Writer
	Serial  uint32
	Seq     uint32
	Target  int // body size that ends a page, 0 = 4096
	page    Page
	started bool
	fresh   bool // the page holds no packet end yet
}

// NewWriter returns a writer for one logical stream.
func NewWriter(w io.Writer, serial uint32) *Writer {
	return &Writer{w: w, Serial: serial, page: Page{Granule: -1}}
}

// Write adds a packet. granule is the position at its end.
func (w *Writer) Write(data []byte, granule int64, last bool) error {
	for {
		if len(w.page.Lacing) == 255 {
			if err := w.emit(false); err != nil {
				return err
			}
			if data != nil && w.fresh {
				w.page.Flags |= Continued
			}
		}
		n := min(255, len(data))
		w.page.Lacing = append(w.page.Lacing, byte(n))
		w.page.Body = append(w.page.Body, data[:n]...)
		data = data[n:]
		if n < 255 {
			break
		}
		w.fresh = true
	}
	w.fresh = false
	w.page.Granule = granule
	target := w.Target
	if target == 0 {
		target = 4096
	}
	if last || len(w.page.Body) >= target {
		return w.emit(last)
	}
	return nil
}

// Flush ends the current page.
func (w *Writer) Flush() error {
	if len(w.page.Lacing) == 0 {
		return nil
	}
	return w.emit(false)
}

func (w *Writer) emit(last bool) error {
	p := &w.page
	p.Serial, p.Seq = w.Serial, w.Seq
	if !w.started {
		p.Flags |= First
		w.started = true
	}
	if last {
		p.Flags |= Last
	}
	w.Seq++
	_, err := w.w.Write(p.Bytes())
	w.page = Page{Granule: -1}
	return err
}
