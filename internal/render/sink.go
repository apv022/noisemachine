package render

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/apv022/noisemachine/internal/audio"
)

// MemorySink collects everything in memory (previews, tests).
type MemorySink struct {
	SampleRate int
	Mix        *audio.Buffer
	Stems      map[string]*audio.Buffer
	Dry        map[string]*audio.Buffer
	MaxFrames  int // 0 = unlimited
}

// NewMemorySink returns an empty sink.
func NewMemorySink(rate int) *MemorySink {
	return &MemorySink{SampleRate: rate, Mix: audio.NewBuffer(rate, 2, 0), Stems: map[string]*audio.Buffer{}, Dry: map[string]*audio.Buffer{}}
}

func appendBuf(b *audio.Buffer, l, r []float32) {
	b.Channels[0] = append(b.Channels[0], l...)
	b.Channels[1] = append(b.Channels[1], r...)
}

// Write implements Sink.
func (m *MemorySink) Write(kind, id string, l, r []float32) error {
	var dst *audio.Buffer
	switch kind {
	case "mix":
		dst = m.Mix
		if m.MaxFrames > 0 && dst.Frames()+len(l) > m.MaxFrames {
			return fmt.Errorf("render exceeds the %d-frame preview limit", m.MaxFrames)
		}
	case "stem", "dry":
		mp := m.Stems
		if kind == "dry" {
			mp = m.Dry
		}
		if mp[id] == nil {
			mp[id] = audio.NewBuffer(m.SampleRate, 2, 0)
		}
		dst = mp[id]
	default:
		return nil
	}
	appendBuf(dst, l, r)
	return nil
}

// Pad pads stems to the mix length.
func (m *MemorySink) Pad(frames int) error {
	for _, mp := range []map[string]*audio.Buffer{m.Stems, m.Dry} {
		for _, b := range mp {
			for c := range b.Channels {
				if len(b.Channels[c]) < frames {
					b.Channels[c] = append(b.Channels[c], make([]float32, frames-len(b.Channels[c]))...)
				} else {
					b.Channels[c] = b.Channels[c][:frames]
				}
			}
		}
	}
	return nil
}

// WAVWriter streams interleaved PCM to a temp file and renames it on Close.
type WAVWriter struct {
	path, tmp string
	f         *os.File
	w         *bufio.Writer
	rate      int
	bits      int
	frames    int
	clipped   int
	peak      float64
	rng       uint64
	dither    bool
}

// CreateWAV opens a streaming writer. bits: 16, 24 or 32 (float).
func CreateWAV(path string, rate, bits int, dither bool) (*WAVWriter, error) {
	if bits != 16 && bits != 24 && bits != 32 {
		return nil, fmt.Errorf("unsupported bit depth %d (use 16, 24 or 32)", bits)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return nil, err
	}
	w := &WAVWriter{path: path, tmp: tmp.Name(), f: tmp, w: bufio.NewWriterSize(tmp, 1<<16), rate: rate, bits: bits, rng: 0x9e3779b97f4a7c15, dither: dither && bits < 32}
	if _, err := w.w.Write(make([]byte, 44)); err != nil {
		w.Abort()
		return nil, err
	}
	return w, nil
}

func (w *WAVWriter) rnd() float64 {
	w.rng ^= w.rng << 13
	w.rng ^= w.rng >> 7
	w.rng ^= w.rng << 17
	return float64(w.rng>>11) / float64(1<<53)
}

// WriteFrames appends a stereo block.
func (w *WAVWriter) WriteFrames(l, r []float32) error {
	var b [8]byte
	for i := range l {
		for _, x := range [2]float32{l[i], r[i]} {
			v := float64(x)
			if a := math.Abs(v); a > w.peak {
				w.peak = a
			}
			switch w.bits {
			case 32:
				binary.LittleEndian.PutUint32(b[:4], math.Float32bits(x))
				w.w.Write(b[:4])
			case 16, 24:
				full := float64(int(1)<<(w.bits-1)) - 1
				s := v * full
				if w.dither {
					s += w.rnd() - w.rnd()
				}
				s = math.Round(s)
				if s > full {
					s = full
					w.clipped++
				} else if s < -full-1 {
					s = -full - 1
					w.clipped++
				}
				iv := int32(s)
				if w.bits == 16 {
					binary.LittleEndian.PutUint16(b[:2], uint16(int16(iv)))
					w.w.Write(b[:2])
				} else {
					b[0], b[1], b[2] = byte(iv), byte(iv>>8), byte(iv>>16)
					w.w.Write(b[:3])
				}
			}
		}
		w.frames++
	}
	return nil
}

// Close finalises the header and atomically renames the file into place.
func (w *WAVWriter) Close() error {
	if err := w.w.Flush(); err != nil {
		w.Abort()
		return err
	}
	bps := w.bits / 8
	data := w.frames * 2 * bps
	h := make([]byte, 44)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+data))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	format := uint16(1)
	if w.bits == 32 {
		format = 3
	}
	binary.LittleEndian.PutUint16(h[20:], format)
	binary.LittleEndian.PutUint16(h[22:], 2)
	binary.LittleEndian.PutUint32(h[24:], uint32(w.rate))
	binary.LittleEndian.PutUint32(h[28:], uint32(w.rate*2*bps))
	binary.LittleEndian.PutUint16(h[32:], uint16(2*bps))
	binary.LittleEndian.PutUint16(h[34:], uint16(w.bits))
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(data))
	if _, err := w.f.WriteAt(h, 0); err != nil {
		w.Abort()
		return err
	}
	if err := w.f.Sync(); err != nil {
		w.Abort()
		return err
	}
	if err := w.f.Close(); err != nil {
		os.Remove(w.tmp)
		return err
	}
	return os.Rename(w.tmp, w.path)
}

// Abort removes the temp file.
func (w *WAVWriter) Abort() {
	w.f.Close()
	os.Remove(w.tmp)
}

// Frames written so far; Clipped counts integer-clipped samples; Peak is the max |sample|.
func (w *WAVWriter) Frames() int   { return w.frames }
func (w *WAVWriter) Clipped() int  { return w.clipped }
func (w *WAVWriter) Peak() float64 { return w.peak }
func (w *WAVWriter) Path() string  { return w.path }

// FileSink writes the mix and stems to WAV files as they render.
type FileSink struct {
	Mix   *WAVWriter
	Stems map[string]*WAVWriter // kind/id -> writer
	open  func(kind, id string) (*WAVWriter, error)
}

// NewFileSink builds a sink. open returns a writer for a stem (nil to skip).
func NewFileSink(mix *WAVWriter, open func(kind, id string) (*WAVWriter, error)) *FileSink {
	return &FileSink{Mix: mix, Stems: map[string]*WAVWriter{}, open: open}
}

// Write implements Sink.
func (s *FileSink) Write(kind, id string, l, r []float32) error {
	if kind == "mix" {
		if s.Mix == nil {
			return nil
		}
		return s.Mix.WriteFrames(l, r)
	}
	key := kind + "/" + id
	w, ok := s.Stems[key]
	if !ok {
		if s.open == nil {
			s.Stems[key] = nil
			return nil
		}
		var err error
		w, err = s.open(kind, id)
		if err != nil {
			return err
		}
		s.Stems[key] = w
	}
	if w == nil {
		return nil
	}
	return w.WriteFrames(l, r)
}

// Pad pads stems with silence to frames.
func (s *FileSink) Pad(frames int) error {
	for _, w := range s.Stems {
		if w == nil {
			continue
		}
		if d := frames - w.frames; d > 0 {
			z := make([]float32, d)
			if err := w.WriteFrames(z, z); err != nil {
				return err
			}
		}
	}
	return nil
}

// Close closes every writer.
func (s *FileSink) Close() error {
	var first error
	if s.Mix != nil {
		if err := s.Mix.Close(); err != nil && first == nil {
			first = err
		}
	}
	for _, w := range s.Stems {
		if w != nil {
			if err := w.Close(); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

// Abort removes temp files.
func (s *FileSink) Abort() {
	if s.Mix != nil {
		s.Mix.Abort()
	}
	for _, w := range s.Stems {
		if w != nil {
			w.Abort()
		}
	}
}
