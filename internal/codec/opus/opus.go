// Package opus wraps the vendored libopus 1.4.
package opus

/*
#cgo CFLAGS: -O3 -I${SRCDIR} -I${SRCDIR}/float -DHAVE_CONFIG_H -w
#cgo LDFLAGS: -lm
#include "opus.h"
#include "opus_multistream.h"

static int nm_enc_set(OpusEncoder *e, int bitrate, int vbr, int cvbr, int complexity) {
	int r = opus_encoder_ctl(e, OPUS_SET_BITRATE(bitrate));
	if (r == OPUS_OK) r = opus_encoder_ctl(e, OPUS_SET_VBR(vbr));
	if (r == OPUS_OK) r = opus_encoder_ctl(e, OPUS_SET_VBR_CONSTRAINT(cvbr));
	if (r == OPUS_OK) r = opus_encoder_ctl(e, OPUS_SET_COMPLEXITY(complexity));
	if (r == OPUS_OK) r = opus_encoder_ctl(e, OPUS_SET_SIGNAL(OPUS_SIGNAL_MUSIC));
	return r;
}
static int nm_enc_lookahead(OpusEncoder *e) {
	opus_int32 n = 0;
	opus_encoder_ctl(e, OPUS_GET_LOOKAHEAD(&n));
	return n;
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

// Rate is the only rate this package uses.
const Rate = 48000

func check(r C.int) error {
	if r < 0 {
		return errors.New("opus: " + C.GoString(C.opus_strerror(r)))
	}
	return nil
}

// Version of the library.
func Version() string { return C.GoString(C.opus_get_version_string()) }

// Encoder is one mono or stereo stream.
type Encoder struct {
	e   *C.OpusEncoder
	out [4000]byte
}

// NewEncoder starts an encoder. bitrate is in bit/s.
func NewEncoder(channels, bitrate int, vbr, constrained bool, complexity int) (*Encoder, error) {
	var r C.int
	e := C.opus_encoder_create(Rate, C.int(channels), C.OPUS_APPLICATION_AUDIO, &r)
	if err := check(r); err != nil {
		return nil, err
	}
	b := func(x bool) C.int {
		if x {
			return 1
		}
		return 0
	}
	if err := check(C.nm_enc_set(e, C.int(bitrate), b(vbr), b(constrained), C.int(complexity))); err != nil {
		C.opus_encoder_destroy(e)
		return nil, err
	}
	return &Encoder{e: e}, nil
}

// Lookahead is the encoder delay in samples.
func (e *Encoder) Lookahead() int { return int(C.nm_enc_lookahead(e.e)) }

// Encode packs one interleaved frame. The result is valid until the next call.
func (e *Encoder) Encode(pcm []float32, frames int) ([]byte, error) {
	n := C.opus_encode_float(e.e, (*C.float)(unsafe.Pointer(&pcm[0])), C.int(frames), (*C.uchar)(unsafe.Pointer(&e.out[0])), C.opus_int32(len(e.out)))
	if err := check(C.int(n)); err != nil {
		return nil, err
	}
	return e.out[:n], nil
}

// Free releases the encoder.
func (e *Encoder) Free() {
	if e.e != nil {
		C.opus_encoder_destroy(e.e)
		e.e = nil
	}
}

// Decoder decodes one multistream packet sequence.
type Decoder struct {
	d  *C.OpusMSDecoder
	ch int
}

// NewDecoder starts a decoder. mapping has one entry per output channel.
func NewDecoder(channels, streams, coupled int, mapping []byte) (*Decoder, error) {
	if channels < 1 || channels > 8 || len(mapping) < channels || streams < 1 || coupled < 0 || coupled > streams || streams+coupled > 255 {
		return nil, errors.New("opus: bad channel mapping")
	}
	var r C.int
	d := C.opus_multistream_decoder_create(Rate, C.int(channels), C.int(streams), C.int(coupled), (*C.uchar)(unsafe.Pointer(&mapping[0])), &r)
	if err := check(r); err != nil {
		return nil, err
	}
	return &Decoder{d: d, ch: channels}, nil
}

// Decode unpacks a packet into interleaved pcm and returns the frames per
// channel. A nil packet conceals a lost one.
func (d *Decoder) Decode(pkt []byte, pcm []float32) (int, error) {
	var p *C.uchar
	if len(pkt) > 0 {
		p = (*C.uchar)(unsafe.Pointer(&pkt[0]))
	}
	n := C.opus_multistream_decode_float(d.d, p, C.opus_int32(len(pkt)), (*C.float)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)/d.ch), 0)
	if err := check(n); err != nil {
		return 0, err
	}
	return int(n), nil
}

// Free releases the decoder.
func (d *Decoder) Free() {
	if d.d != nil {
		C.opus_multistream_decoder_destroy(d.d)
		d.d = nil
	}
}
