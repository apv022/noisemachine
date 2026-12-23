package codec

import (
	"bufio"
	"encoding/binary"
	"io"
	"math"

	"github.com/apv022/noisemachine/internal/codec/lame"
	"github.com/apv022/noisemachine/internal/codec/ogg"
	"github.com/apv022/noisemachine/internal/codec/opus"
	"github.com/apv022/noisemachine/internal/codec/vorbis"
)

// Vendor is written into the comment header of our Ogg and FLAC files.
const Vendor = "Noise Machine"

type mp3Writer struct {
	w     io.WriteSeeker
	bw    *bufio.Writer
	e     *lame.Encoder
	start int64
}

func newMP3(w io.WriteSeeker, rate, ch int, o Options) (Encoder, error) {
	if len(o.ID3) > 0 {
		if _, err := w.Write(o.ID3); err != nil {
			return nil, err
		}
	}
	at, err := w.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	br := o.Bitrate
	if rate < 16000 {
		br = min(br, 64)
	} else if rate < 32000 {
		br = min(br, 160)
	}
	e, err := lame.New(lame.Config{SampleRate: rate, Channels: ch, Mode: o.Mode, Bitrate: br, Quality: o.Quality, Effort: 2, Frames: uint64(max(0, o.Frames))})
	if err != nil {
		return nil, err
	}
	return &mp3Writer{w: w, bw: bufio.NewWriterSize(w, 1<<16), e: e, start: at}, nil
}

func (m *mp3Writer) Write(ch [][]float32) error {
	for i := 0; i < len(ch[0]); i += 8192 {
		e := min(len(ch[0]), i+8192)
		var r []float32
		if len(ch) > 1 {
			r = ch[1][i:e]
		}
		b, err := m.e.Encode(ch[0][i:e], r)
		if err != nil {
			return err
		}
		if _, err := m.bw.Write(b); err != nil {
			return err
		}
	}
	return nil
}

func (m *mp3Writer) Close() error {
	defer m.e.Free()
	b, err := m.e.Flush()
	if err != nil {
		return err
	}
	m.bw.Write(b)
	if err := m.bw.Flush(); err != nil {
		return err
	}
	end, err := m.w.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	// The first frame was a placeholder for the finished Xing/LAME header.
	if t := m.e.InfoTag(); t != nil {
		if _, err := m.w.Seek(m.start, io.SeekStart); err != nil {
			return err
		}
		if _, err := m.w.Write(t); err != nil {
			return err
		}
	}
	_, err = m.w.Seek(end, io.SeekStart)
	return err
}

func (m *mp3Writer) Clipped() int { return 0 }

// CommentHeader builds a Vorbis comment block without framing.
func CommentHeader(vendor string, comments []string) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(vendor)))
	b = append(b, vendor...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(comments)))
	for _, c := range comments {
		b = binary.LittleEndian.AppendUint32(b, uint32(len(c)))
		b = append(b, c...)
	}
	return b
}

func serial(seed uint64) uint32 { return uint32((seed + 0x4e4d) * 0x9e3779b97f4a7c15 >> 32) }

const opusFrame = 960 // 20 ms

type opusWriter struct {
	bw    *bufio.Writer
	og    *ogg.Writer
	e     *opus.Encoder
	ch    int
	buf   []float32
	total int64 // frames given to us
	coded int64 // frames encoded
	skip  int
	held  []byte // one packet waits so the last one can be marked
	any   bool
}

func newOpus(w io.Writer, ch int, o Options) (Encoder, error) {
	e, err := opus.NewEncoder(ch, o.Bitrate*1000, o.Mode != "cbr", o.Mode == "cvbr", 10)
	if err != nil {
		return nil, err
	}
	p := &opusWriter{bw: bufio.NewWriterSize(w, 1<<16), e: e, ch: ch, skip: e.Lookahead()}
	p.og = ogg.NewWriter(p.bw, serial(o.Seed))
	h := []byte("OpusHead\x01")
	h = append(h, byte(ch))
	h = binary.LittleEndian.AppendUint16(h, uint16(p.skip))
	h = binary.LittleEndian.AppendUint32(h, opus.Rate)
	h = append(h, 0, 0, 0)
	p.og.Write(h, 0, false)
	p.og.Flush()
	p.og.Write(append([]byte("OpusTags"), CommentHeader(opus.Version(), append([]string{"ENCODER=" + Vendor}, o.Comments...))...), 0, false)
	return p, p.og.Flush()
}

func (p *opusWriter) frame() error {
	pkt, err := p.e.Encode(p.buf[:opusFrame*p.ch], opusFrame)
	if err != nil {
		return err
	}
	if p.any {
		if err := p.og.Write(p.held, p.coded, false); err != nil {
			return err
		}
	}
	p.held, p.any = append(p.held[:0], pkt...), true
	p.coded += opusFrame
	n := copy(p.buf, p.buf[opusFrame*p.ch:])
	p.buf = p.buf[:n]
	return nil
}

func (p *opusWriter) Write(ch [][]float32) error {
	for i := range ch[0] {
		for c := 0; c < p.ch; c++ {
			v := ch[c][i]
			if v != v || v > 8 || v < -8 {
				v = float32(math.Max(-1, math.Min(1, float64(v))))
			}
			p.buf = append(p.buf, v)
		}
		if len(p.buf) == opusFrame*p.ch {
			if err := p.frame(); err != nil {
				return err
			}
		}
	}
	p.total += int64(len(ch[0]))
	return nil
}

func (p *opusWriter) Close() error {
	defer p.e.Free()
	end := p.total + int64(p.skip)
	for p.coded < end || !p.any {
		p.buf = append(p.buf, make([]float32, opusFrame*p.ch-len(p.buf))...)
		if err := p.frame(); err != nil {
			return err
		}
	}
	if err := p.og.Write(p.held, end, true); err != nil {
		return err
	}
	return p.bw.Flush()
}

func (p *opusWriter) Clipped() int { return 0 }

type vorbisWriter struct {
	bw   *bufio.Writer
	og   *ogg.Writer
	e    *vorbis.Encoder
	ch   int
	held *vorbis.Packet
}

func newVorbis(w io.Writer, rate, ch int, o Options) (Encoder, error) {
	nominal := 0
	if o.Mode == "abr" {
		nominal = o.Bitrate * 1000
	}
	e, err := vorbis.NewEncoder(ch, rate, o.Quality/10, nominal)
	if err != nil {
		return nil, err
	}
	v := &vorbisWriter{bw: bufio.NewWriterSize(w, 1<<16), e: e, ch: ch}
	v.og = ogg.NewWriter(v.bw, serial(o.Seed))
	hs, err := e.Headers()
	if err != nil {
		e.Free()
		return nil, err
	}
	hs[1].Data = append(append([]byte("\x03vorbis"), CommentHeader(vorbis.Version(), append([]string{"ENCODER=" + Vendor}, o.Comments...))...), 1)
	for i, h := range hs {
		v.og.Write(h.Data, 0, false)
		if i != 1 { // the first header has its own page, audio starts on a new one
			v.og.Flush()
		}
	}
	return v, nil
}

func (v *vorbisWriter) put(ps []vorbis.Packet) error {
	for i := range ps {
		if v.held != nil {
			if err := v.og.Write(v.held.Data, v.held.Granule, false); err != nil {
				return err
			}
		}
		v.held = &ps[i]
	}
	return nil
}

func (v *vorbisWriter) Write(ch [][]float32) error {
	for i := 0; i < len(ch[0]); i += 4096 {
		e := min(len(ch[0]), i+4096)
		var r []float32
		if v.ch > 1 {
			r = ch[1][i:e]
		}
		if err := v.put(v.e.Write(ch[0][i:e], r)); err != nil {
			return err
		}
	}
	return nil
}

func (v *vorbisWriter) Close() error {
	defer v.e.Free()
	if err := v.put(v.e.Write(nil, nil)); err != nil {
		return err
	}
	if v.held != nil {
		if err := v.og.Write(v.held.Data, v.held.Granule, true); err != nil {
			return err
		}
	}
	return v.bw.Flush()
}

func (v *vorbisWriter) Clipped() int { return 0 }
