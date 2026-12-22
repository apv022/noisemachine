// Package mp3dec wraps dr_mp3, the MP3 decoder carried inside miniaudio.
package mp3dec

/*
#cgo CFLAGS: -O3 -I${SRCDIR} -w
#cgo LDFLAGS: -lm
#include <stdlib.h>
#include "mp3dec.h"
*/
import "C"

import (
	"errors"
	"unsafe"
)

// Decoder reads one MP3 file held in memory. Encoder delay and padding from
// a LAME header are removed.
type Decoder struct {
	d        *C.nm_mp3
	mem      unsafe.Pointer
	Channels int
	Rate     int
}

// New opens data.
func New(data []byte) (*Decoder, error) {
	if len(data) < 4 {
		return nil, errors.New("mp3: no audio frames found")
	}
	mem := C.CBytes(data)
	d := C.nm_mp3_open(mem, C.size_t(len(data)))
	if d == nil {
		C.free(mem)
		return nil, errors.New("mp3: no audio frames found")
	}
	return &Decoder{d: d, mem: mem, Channels: int(C.nm_mp3_channels(d)), Rate: int(C.nm_mp3_rate(d))}, nil
}

// Read fills interleaved samples and returns frames read, 0 at the end.
func (d *Decoder) Read(pcm []float32) int {
	return int(C.nm_mp3_read(d.d, C.size_t(len(pcm)/d.Channels), (*C.float)(unsafe.Pointer(&pcm[0]))))
}

// Free releases the decoder.
func (d *Decoder) Free() {
	if d.d != nil {
		C.nm_mp3_close(d.d)
		C.free(d.mem)
		d.d, d.mem = nil, nil
	}
}
