// Package audio holds sample buffers, WAV encoding/decoding and resampling.
package audio

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
)

// Buffer is planar float32 audio. Channels[c][i] is sample i of channel c.
type Buffer struct {
	SampleRate int
	Channels   [][]float32
}

// NewBuffer allocates a silent buffer.
func NewBuffer(rate, channels, frames int) *Buffer {
	b := &Buffer{SampleRate: rate, Channels: make([][]float32, channels)}
	for c := range b.Channels {
		b.Channels[c] = make([]float32, frames)
	}
	return b
}

// Frames returns the length in frames.
func (b *Buffer) Frames() int {
	if b == nil || len(b.Channels) == 0 {
		return 0
	}
	return len(b.Channels[0])
}

// Duration in seconds.
func (b *Buffer) Duration() float64 {
	if b.SampleRate == 0 {
		return 0
	}
	return float64(b.Frames()) / float64(b.SampleRate)
}

// Mono returns a mono mixdown (average of channels).
func (b *Buffer) Mono() []float32 {
	n := b.Frames()
	out := make([]float32, n)
	if len(b.Channels) == 0 {
		return out
	}
	inv := 1 / float32(len(b.Channels))
	for _, ch := range b.Channels {
		for i, v := range ch {
			out[i] += v * inv
		}
	}
	return out
}

// Stereo returns a 2-channel view/copy of the buffer.
func (b *Buffer) Stereo() *Buffer {
	if len(b.Channels) == 2 {
		return b
	}
	out := NewBuffer(b.SampleRate, 2, b.Frames())
	if len(b.Channels) == 1 {
		copy(out.Channels[0], b.Channels[0])
		copy(out.Channels[1], b.Channels[0])
		return out
	}
	copy(out.Channels[0], b.Channels[0])
	copy(out.Channels[1], b.Channels[1])
	return out
}

// Limits bound decoding of untrusted files.
type Limits struct {
	MaxFrames   int
	MaxChannels int
}

// DefaultLimits allow roughly an hour at 96 kHz stereo.
var DefaultLimits = Limits{MaxFrames: 96000 * 60 * 60, MaxChannels: 8}

// Info describes a decoded WAV header.
type Info struct {
	SampleRate int    `json:"sampleRate"`
	Channels   int    `json:"channels"`
	Frames     int    `json:"frames"`
	BitDepth   int    `json:"bitDepth"`
	Float      bool   `json:"float"`
	Format     string `json:"format"`
	Container  string `json:"container,omitempty"` // WAV, FLAC, MP3 ...
	Lossy      bool   `json:"lossy,omitempty"`
}

var ErrNotWAV = errors.New("not a RIFF/WAVE file")

// DecodeWAV reads a PCM (8/16/24/32-bit int) or IEEE float (32/64-bit) WAV.
func DecodeWAV(r io.Reader, lim Limits) (*Buffer, Info, error) {
	br := bufio.NewReader(r)
	var hdr [12]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		return nil, Info{}, ErrNotWAV
	}
	magic := string(hdr[0:4])
	if magic != "RIFF" && magic != "RF64" && magic != "BW64" || string(hdr[8:12]) != "WAVE" {
		return nil, Info{}, ErrNotWAV
	}
	info := Info{Container: "WAV"}
	var big int64 // data size from a ds64 chunk
	var fmtFound bool
	var format uint16
	var blockAlign int
	for {
		var ch [8]byte
		if _, err := io.ReadFull(br, ch[:]); err != nil {
			return nil, info, errors.New("wav: missing data chunk")
		}
		id := string(ch[0:4])
		size := int64(binary.LittleEndian.Uint32(ch[4:8]))
		switch id {
		case "ds64":
			if size < 24 || size > 1<<16 {
				return nil, info, fmt.Errorf("wav: bad ds64 chunk size %d", size)
			}
			buf := make([]byte, size)
			if _, err := io.ReadFull(br, buf); err != nil {
				return nil, info, err
			}
			big = int64(binary.LittleEndian.Uint64(buf[8:16]))
		case "fmt ":
			if size < 16 || size > 1024 {
				return nil, info, fmt.Errorf("wav: bad fmt chunk size %d", size)
			}
			buf := make([]byte, size)
			if _, err := io.ReadFull(br, buf); err != nil {
				return nil, info, err
			}
			format = binary.LittleEndian.Uint16(buf[0:2])
			info.Channels = int(binary.LittleEndian.Uint16(buf[2:4]))
			info.SampleRate = int(binary.LittleEndian.Uint32(buf[4:8]))
			blockAlign = int(binary.LittleEndian.Uint16(buf[12:14]))
			info.BitDepth = int(binary.LittleEndian.Uint16(buf[14:16]))
			if format == 0xFFFE && size >= 26 {
				format = binary.LittleEndian.Uint16(buf[24:26])
			}
			if size%2 == 1 {
				br.ReadByte()
			}
			fmtFound = true
		case "data":
			if !fmtFound {
				return nil, info, errors.New("wav: data before fmt")
			}
			if size == 0xFFFFFFFF && big > 0 {
				size = big
			}
			return decodeData(br, size, format, blockAlign, info, lim)
		default:
			skip := size + size%2
			if _, err := io.CopyN(io.Discard, br, skip); err != nil {
				return nil, info, errors.New("wav: truncated chunk")
			}
		}
	}
}

func decodeData(br *bufio.Reader, size int64, format uint16, blockAlign int, info Info, lim Limits) (*Buffer, Info, error) {
	if info.Channels < 1 || info.Channels > lim.MaxChannels {
		return nil, info, fmt.Errorf("wav: unsupported channel count %d", info.Channels)
	}
	if info.SampleRate < 4000 || info.SampleRate > 384000 {
		return nil, info, fmt.Errorf("wav: unsupported sample rate %d", info.SampleRate)
	}
	bytesPer := info.BitDepth / 8
	switch {
	case format == 1 && (info.BitDepth == 8 || info.BitDepth == 16 || info.BitDepth == 24 || info.BitDepth == 32):
		info.Format = "pcm"
	case format == 3 && (info.BitDepth == 32 || info.BitDepth == 64):
		info.Format = "float"
		info.Float = true
	default:
		return nil, info, fmt.Errorf("wav: unsupported encoding (format %d, %d-bit); use PCM or float WAV", format, info.BitDepth)
	}
	if blockAlign != bytesPer*info.Channels {
		blockAlign = bytesPer * info.Channels
	}
	// size may be 0 or 0xFFFFFFFF for streamed files; read to EOF then.
	frames := -1
	if size > 0 && (size < 0xFFFFFFF0 || size > 0xFFFFFFFF) {
		if n := size / int64(blockAlign); n > int64(lim.MaxFrames) {
			return nil, info, fmt.Errorf("wav: too long (%d frames, limit %d)", n, lim.MaxFrames)
		}
		frames = int(size / int64(blockAlign))
	}
	out := &Buffer{SampleRate: info.SampleRate, Channels: make([][]float32, info.Channels)}
	// A damaged header must not reserve memory the file cannot fill.
	capHint := frames
	if capHint < 0 || capHint > info.SampleRate*600 {
		capHint = info.SampleRate * 10
	}
	for c := range out.Channels {
		out.Channels[c] = make([]float32, 0, capHint)
	}
	frame := make([]byte, blockAlign)
	n := 0
	for frames < 0 || n < frames {
		if _, err := io.ReadFull(br, frame); err != nil {
			break // tolerate truncated files: keep what we have
		}
		for c := 0; c < info.Channels; c++ {
			s := frame[c*bytesPer : (c+1)*bytesPer]
			out.Channels[c] = append(out.Channels[c], decodeSample(s, info.BitDepth, info.Float))
		}
		n++
		if n > lim.MaxFrames {
			return nil, info, fmt.Errorf("wav: too long (limit %d frames)", lim.MaxFrames)
		}
	}
	info.Frames = n
	return out, info, nil
}

func decodeSample(s []byte, bits int, isFloat bool) float32 {
	switch {
	case isFloat && bits == 32:
		v := math.Float32frombits(binary.LittleEndian.Uint32(s))
		if v != v || math.IsInf(float64(v), 0) {
			return 0
		}
		return v
	case isFloat && bits == 64:
		v := math.Float64frombits(binary.LittleEndian.Uint64(s))
		if v != v || math.IsInf(v, 0) {
			return 0
		}
		return float32(v)
	case bits == 8:
		return (float32(s[0]) - 128) / 128
	case bits == 16:
		return float32(int16(binary.LittleEndian.Uint16(s))) / 32768
	case bits == 24:
		v := int32(uint32(s[0])<<8|uint32(s[1])<<16|uint32(s[2])<<24) >> 8
		return float32(v) / 8388608
	case bits == 32:
		return float32(float64(int32(binary.LittleEndian.Uint32(s))) / 2147483648)
	}
	return 0
}

// EncodeOptions control WAV output.
type EncodeOptions struct {
	BitDepth int   // 16, 24 or 32 (32 = IEEE float)
	Dither   bool  // TPDF dither for 16/24-bit
	Seed     int64 // dither seed for reproducible output
}

// EncodeStats reports what happened while encoding.
type EncodeStats struct {
	ClippedSamples int `json:"clippedSamples"`
}

// EncodeWAV writes buf as an interleaved WAV.
func EncodeWAV(w io.Writer, buf *Buffer, opt EncodeOptions) (EncodeStats, error) {
	var st EncodeStats
	if opt.BitDepth == 0 {
		opt.BitDepth = 24
	}
	if opt.BitDepth != 16 && opt.BitDepth != 24 && opt.BitDepth != 32 {
		return st, fmt.Errorf("wav: bit depth must be 16, 24 or 32 (float), got %d", opt.BitDepth)
	}
	ch := len(buf.Channels)
	if ch == 0 {
		return st, errors.New("wav: no channels")
	}
	frames := buf.Frames()
	bytesPer := opt.BitDepth / 8
	dataSize := frames * ch * bytesPer
	format := uint16(1)
	if opt.BitDepth == 32 {
		format = 3
	}
	bw := bufio.NewWriterSize(w, 1<<16)
	le := binary.LittleEndian
	var h [44]byte
	copy(h[0:], "RIFF")
	le.PutUint32(h[4:], uint32(36+dataSize))
	copy(h[8:], "WAVEfmt ")
	le.PutUint32(h[16:], 16)
	le.PutUint16(h[20:], format)
	le.PutUint16(h[22:], uint16(ch))
	le.PutUint32(h[24:], uint32(buf.SampleRate))
	le.PutUint32(h[28:], uint32(buf.SampleRate*ch*bytesPer))
	le.PutUint16(h[32:], uint16(ch*bytesPer))
	le.PutUint16(h[34:], uint16(opt.BitDepth))
	copy(h[36:], "data")
	le.PutUint32(h[40:], uint32(dataSize))
	if _, err := bw.Write(h[:]); err != nil {
		return st, err
	}
	rng := rand.New(rand.NewSource(opt.Seed))
	var sb [4]byte
	for i := 0; i < frames; i++ {
		for c := 0; c < ch; c++ {
			v := float64(buf.Channels[c][i])
			if v != v {
				v = 0
			}
			switch opt.BitDepth {
			case 32:
				le.PutUint32(sb[:], math.Float32bits(float32(v)))
				bw.Write(sb[:4])
			case 16:
				x := v * 32767
				if opt.Dither {
					x += rng.Float64() - rng.Float64()
				}
				x = math.Round(x)
				if x > 32767 {
					x, st.ClippedSamples = 32767, st.ClippedSamples+1
				} else if x < -32768 {
					x, st.ClippedSamples = -32768, st.ClippedSamples+1
				}
				le.PutUint16(sb[:], uint16(int16(x)))
				bw.Write(sb[:2])
			case 24:
				x := v * 8388607
				if opt.Dither {
					x += rng.Float64() - rng.Float64()
				}
				x = math.Round(x)
				if x > 8388607 {
					x, st.ClippedSamples = 8388607, st.ClippedSamples+1
				} else if x < -8388608 {
					x, st.ClippedSamples = -8388608, st.ClippedSamples+1
				}
				iv := int32(x)
				sb[0], sb[1], sb[2] = byte(iv), byte(iv>>8), byte(iv>>16)
				bw.Write(sb[:3])
			}
		}
	}
	return st, bw.Flush()
}

// DecodePCM reads raw interleaved little-endian PCM (s16le, s24le, s32le, f32le).
func DecodePCM(r io.Reader, format string, rate, channels int, lim Limits) (*Buffer, error) {
	bits, isFloat := 0, false
	switch format {
	case "s16le":
		bits = 16
	case "s24le":
		bits = 24
	case "s32le":
		bits = 32
	case "f32le":
		bits, isFloat = 32, true
	default:
		return nil, fmt.Errorf("pcm: unsupported format %q (use s16le, s24le, s32le or f32le)", format)
	}
	if channels < 1 || channels > lim.MaxChannels {
		return nil, fmt.Errorf("pcm: bad channel count %d", channels)
	}
	if rate < 4000 || rate > 384000 {
		return nil, fmt.Errorf("pcm: bad sample rate %d", rate)
	}
	bytesPer := bits / 8
	out := &Buffer{SampleRate: rate, Channels: make([][]float32, channels)}
	br := bufio.NewReaderSize(r, 1<<16)
	frame := make([]byte, bytesPer*channels)
	n := 0
	for {
		if _, err := io.ReadFull(br, frame); err != nil {
			break
		}
		for c := 0; c < channels; c++ {
			out.Channels[c] = append(out.Channels[c], decodeSample(frame[c*bytesPer:(c+1)*bytesPer], bits, isFloat))
		}
		n++
		if n > lim.MaxFrames {
			return nil, fmt.Errorf("pcm: input too long (limit %d frames)", lim.MaxFrames)
		}
	}
	return out, nil
}
