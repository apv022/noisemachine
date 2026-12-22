// Package lame wraps the vendored libmp3lame 3.100 encoder.
package lame

/*
#cgo CFLAGS: -O3 -I${SRCDIR} -DHAVE_CONFIG_H -w
#cgo LDFLAGS: -lm
#include <stdlib.h>
#include <stdarg.h>
#include <lame.h>

static void quiet(const char *f, va_list a) { (void)f; (void)a; }
static void nm_quiet(lame_t g) {
	lame_set_errorf(g, quiet);
	lame_set_debugf(g, quiet);
	lame_set_msgf(g, quiet);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

// Config selects the encoding mode.
type Config struct {
	SampleRate int
	Channels   int
	Mode       string  // cbr, vbr or abr
	Bitrate    int     // kbit/s for cbr and abr
	Quality    float64 // 0 (best) to 9.999 for vbr
	Effort     int     // 0 (best) to 9 (fastest)
	Lowpass    int     // Hz, 0 = automatic
	Frames     uint64  // total frames when known
}

// Encoder is one MP3 stream.
type Encoder struct {
	g    C.lame_t
	ch   int
	out  []byte
	done bool
}

// Version of the library.
func Version() string { return C.GoString(C.get_lame_version()) }

// New starts an encoder.
func New(c Config) (*Encoder, error) {
	g := C.lame_init()
	if g == nil {
		return nil, errors.New("mp3: out of memory")
	}
	e := &Encoder{g: g, ch: c.Channels}
	C.nm_quiet(g)
	C.lame_set_in_samplerate(g, C.int(c.SampleRate))
	C.lame_set_out_samplerate(g, C.int(c.SampleRate))
	C.lame_set_num_channels(g, C.int(c.Channels))
	if c.Frames > 0 {
		C.lame_set_num_samples(g, C.ulong(c.Frames))
	}
	if c.Channels == 1 {
		C.lame_set_mode(g, C.MONO)
	} else {
		C.lame_set_mode(g, C.JOINT_STEREO)
	}
	C.lame_set_bWriteVbrTag(g, 1)
	C.lame_set_write_id3tag_automatic(g, 0)
	C.lame_set_quality(g, C.int(c.Effort))
	if c.Lowpass > 0 {
		C.lame_set_lowpassfreq(g, C.int(c.Lowpass))
	}
	switch c.Mode {
	case "cbr":
		C.lame_set_VBR(g, C.vbr_off)
		C.lame_set_brate(g, C.int(c.Bitrate))
	case "abr":
		C.lame_set_VBR(g, C.vbr_abr)
		C.lame_set_VBR_mean_bitrate_kbps(g, C.int(c.Bitrate))
	default:
		C.lame_set_VBR(g, C.vbr_mtrh)
		C.lame_set_VBR_quality(g, C.float(c.Quality))
	}
	if r := C.lame_init_params(g); r < 0 {
		e.Free()
		return nil, fmt.Errorf("mp3: the encoder refused these settings (%d)", int(r))
	}
	return e, nil
}

// Encode takes one block of planar samples and returns MP3 bytes, valid until the next call.
func (e *Encoder) Encode(l, r []float32) ([]byte, error) {
	if len(l) == 0 {
		return nil, nil
	}
	if need := len(l)*5/4 + 7200; len(e.out) < need {
		e.out = make([]byte, need)
	}
	if e.ch == 1 || r == nil {
		r = l
	}
	n := C.lame_encode_buffer_ieee_float(e.g, (*C.float)(unsafe.Pointer(&l[0])), (*C.float)(unsafe.Pointer(&r[0])), C.int(len(l)),
		(*C.uchar)(unsafe.Pointer(&e.out[0])), C.int(len(e.out)))
	if n < 0 {
		return nil, fmt.Errorf("mp3: encoder error %d", int(n))
	}
	return e.out[:n], nil
}

// Flush returns the last frames.
func (e *Encoder) Flush() ([]byte, error) {
	if len(e.out) < 7200 {
		e.out = make([]byte, 7200)
	}
	n := C.lame_encode_flush(e.g, (*C.uchar)(unsafe.Pointer(&e.out[0])), C.int(len(e.out)))
	if n < 0 {
		return nil, fmt.Errorf("mp3: encoder error %d", int(n))
	}
	return e.out[:n], nil
}

// InfoTag returns the finished Xing/LAME frame that replaces the first frame.
func (e *Encoder) InfoTag() []byte {
	b := make([]byte, 2880)
	n := C.lame_get_lametag_frame(e.g, (*C.uchar)(unsafe.Pointer(&b[0])), C.size_t(len(b)))
	if n == 0 || int(n) > len(b) {
		return nil
	}
	return b[:n]
}

// Free releases the encoder.
func (e *Encoder) Free() {
	if e.g != nil {
		C.lame_close(e.g)
		e.g = nil
	}
}
