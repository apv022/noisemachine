// Package vorbis wraps the vendored libvorbis 1.3.7 (codec only; Ogg paging is
// done in Go).
package vorbis

/*
#cgo CFLAGS: -O3 -I${SRCDIR} -I${SRCDIR}/include -w
#cgo LDFLAGS: -lm
#include <stdlib.h>
#include <string.h>
#include <vorbis/codec.h>
#include <vorbis/vorbisenc.h>

typedef struct {
	vorbis_info vi;
	vorbis_comment vc;
	vorbis_dsp_state vd;
	vorbis_block vb;
	int ready, seq;
} nm_vorbis;

static nm_vorbis *nm_enc_open(long ch, long rate, float q, long nominal) {
	nm_vorbis *v = calloc(1, sizeof *v);
	int r;
	if (!v) return NULL;
	vorbis_info_init(&v->vi);
	vorbis_comment_init(&v->vc);
	if (nominal > 0) r = vorbis_encode_init(&v->vi, ch, rate, -1, nominal, -1);
	else r = vorbis_encode_init_vbr(&v->vi, ch, rate, q);
	if (r || vorbis_analysis_init(&v->vd, &v->vi)) {
		vorbis_info_clear(&v->vi);
		free(v);
		return NULL;
	}
	vorbis_block_init(&v->vd, &v->vb);
	v->ready = 1;
	return v;
}
static int nm_enc_headers(nm_vorbis *v, ogg_packet *a, ogg_packet *b, ogg_packet *c) {
	return vorbis_analysis_headerout(&v->vd, &v->vc, a, b, c);
}
static void nm_enc_write(nm_vorbis *v, const float *l, const float *r, int n) {
	if (n > 0) {
		float **p = vorbis_analysis_buffer(&v->vd, n);
		memcpy(p[0], l, n * sizeof(float));
		if (v->vi.channels > 1) memcpy(p[1], r, n * sizeof(float));
	}
	vorbis_analysis_wrote(&v->vd, n);
}
static int nm_enc_packet(nm_vorbis *v, ogg_packet *op) {
	for (;;) {
		if (vorbis_bitrate_flushpacket(&v->vd, op) == 1) return 1;
		if (vorbis_analysis_blockout(&v->vd, &v->vb) != 1) return 0;
		vorbis_analysis(&v->vb, NULL);
		vorbis_bitrate_addblock(&v->vb);
	}
}
static nm_vorbis *nm_dec_open(void) {
	nm_vorbis *v = calloc(1, sizeof *v);
	if (!v) return NULL;
	vorbis_info_init(&v->vi);
	vorbis_comment_init(&v->vc);
	return v;
}
static void nm_fill(ogg_packet *op, void *data, long n, int bos, int seq) {
	memset(op, 0, sizeof *op);
	op->packet = data;
	op->bytes = n;
	op->b_o_s = bos;
	op->granulepos = -1;
	op->packetno = seq;
}
static int nm_dec_header(nm_vorbis *v, void *data, long n) {
	ogg_packet op;
	int r;
	nm_fill(&op, data, n, v->seq == 0, v->seq);
	r = vorbis_synthesis_headerin(&v->vi, &v->vc, &op);
	if (r) return r;
	if (++v->seq == 3) {
		if (vorbis_synthesis_init(&v->vd, &v->vi)) return -1;
		vorbis_block_init(&v->vd, &v->vb);
		v->ready = 1;
	}
	return 0;
}
static int nm_dec_packet(nm_vorbis *v, void *data, long n) {
	ogg_packet op;
	int r;
	nm_fill(&op, data, n, 0, v->seq++);
	r = vorbis_synthesis(&v->vb, &op);
	if (r) return r;
	vorbis_synthesis_blockin(&v->vd, &v->vb);
	return 0;
}
// Copies up to max frames, interleaved.
static int nm_dec_out(nm_vorbis *v, float *out, int max) {
	float **pcm;
	int c, i, ch = v->vi.channels, n = vorbis_synthesis_pcmout(&v->vd, &pcm);
	if (n > max) n = max;
	for (c = 0; c < ch; c++)
		for (i = 0; i < n; i++) out[i * ch + c] = pcm[c][i];
	if (n > 0) vorbis_synthesis_read(&v->vd, n);
	return n;
}
static void nm_close(nm_vorbis *v) {
	if (v->ready) {
		vorbis_block_clear(&v->vb);
		vorbis_dsp_clear(&v->vd);
	}
	vorbis_comment_clear(&v->vc);
	vorbis_info_clear(&v->vi);
	free(v);
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

// Version of the library.
func Version() string { return C.GoString(C.vorbis_version_string()) }

// Packet is one encoded packet.
type Packet struct {
	Data    []byte
	Granule int64
	Last    bool
}

func pkt(op *C.ogg_packet) Packet {
	return Packet{Data: C.GoBytes(unsafe.Pointer(op.packet), C.int(op.bytes)), Granule: int64(op.granulepos), Last: op.e_o_s != 0}
}

// Encoder is one mono or stereo stream.
type Encoder struct{ v *C.nm_vorbis }

// NewEncoder starts an encoder at a quality from -0.1 to 1, or at a nominal
// bitrate in bit/s when that is above zero.
func NewEncoder(channels, rate int, quality float64, nominal int) (*Encoder, error) {
	v := C.nm_enc_open(C.long(channels), C.long(rate), C.float(quality), C.long(nominal))
	if v == nil {
		return nil, errors.New("vorbis: the encoder does not support this sample rate and quality")
	}
	return &Encoder{v}, nil
}

// Headers returns the three header packets.
func (e *Encoder) Headers() ([3]Packet, error) {
	var a, b, c C.ogg_packet
	if C.nm_enc_headers(e.v, &a, &b, &c) != 0 {
		return [3]Packet{}, errors.New("vorbis: could not write the headers")
	}
	return [3]Packet{pkt(&a), pkt(&b), pkt(&c)}, nil
}

// Write feeds samples (none = end of stream) and returns finished packets.
func (e *Encoder) Write(l, r []float32) []Packet {
	var pl, pr *C.float
	if len(l) > 0 {
		pl = (*C.float)(unsafe.Pointer(&l[0]))
		pr = pl
		if len(r) > 0 {
			pr = (*C.float)(unsafe.Pointer(&r[0]))
		}
	}
	C.nm_enc_write(e.v, pl, pr, C.int(len(l)))
	var out []Packet
	var op C.ogg_packet
	for C.nm_enc_packet(e.v, &op) == 1 {
		out = append(out, pkt(&op))
	}
	return out
}

// Free releases the encoder.
func (e *Encoder) Free() {
	if e.v != nil {
		C.nm_close(e.v)
		e.v = nil
	}
}

// Decoder decodes packets.
type Decoder struct {
	v       *C.nm_vorbis
	headers int
}

// NewDecoder starts a decoder.
func NewDecoder() *Decoder { return &Decoder{v: C.nm_dec_open()} }

// Header feeds one of the three header packets.
func (d *Decoder) Header(p []byte) error {
	if len(p) == 0 || d.headers >= 3 {
		return errors.New("vorbis: bad header")
	}
	mem := C.CBytes(p)
	defer C.free(mem)
	if C.nm_dec_header(d.v, mem, C.long(len(p))) != 0 {
		return errors.New("vorbis: bad header")
	}
	d.headers++
	return nil
}

// Info returns the stream's channels and rate after the first header.
func (d *Decoder) Info() (channels, rate int) { return int(d.v.vi.channels), int(d.v.vi.rate) }

// Packet decodes one audio packet; damaged packets are reported and skipped.
func (d *Decoder) Packet(p []byte) error {
	if d.headers != 3 {
		return errors.New("vorbis: audio before headers")
	}
	if len(p) == 0 {
		return errors.New("vorbis: empty packet")
	}
	if C.nm_dec_packet(d.v, unsafe.Pointer(&p[0]), C.long(len(p))) != 0 {
		return errors.New("vorbis: damaged packet")
	}
	return nil
}

// Read takes decoded interleaved samples and returns frames.
func (d *Decoder) Read(out []float32) int {
	if d.headers != 3 {
		return 0
	}
	ch, _ := d.Info()
	return int(C.nm_dec_out(d.v, (*C.float)(unsafe.Pointer(&out[0])), C.int(len(out)/ch)))
}

// Free releases the decoder.
func (d *Decoder) Free() {
	if d.v != nil {
		C.nm_close(d.v)
		d.v = nil
	}
}
