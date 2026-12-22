// Package rnnoise wraps the vendored RNNoise speech denoiser (v0.1.1, the last
// release with its trained weights in the source).
package rnnoise

/*
#cgo CFLAGS: -O3 -I${SRCDIR}/src -w
#cgo LDFLAGS: -lm
#include "prefix.h"
#include "src/rnnoise.h"
*/
import "C"

import (
	"runtime"
	"unsafe"
)

// Frame is the number of samples Process handles, 10 ms at 48 kHz.
const Frame = 480

// Rate is the only sample rate the network understands.
const Rate = 48000

// State denoises one channel.
type State struct {
	st  *C.DenoiseState
	buf [Frame]C.float
}

// New allocates a denoiser.
func New() *State {
	s := &State{st: C.rnnoise_create(nil)}
	runtime.SetFinalizer(s, func(s *State) { C.rnnoise_destroy(s.st) })
	return s
}

// Process denoises one frame in place and returns the chance that it holds a
// voice. Samples are ±1; the result is one frame late.
func (s *State) Process(x []float32) float64 {
	_ = x[Frame-1]
	for i := range s.buf {
		s.buf[i] = C.float(x[i] * 32768)
	}
	p := (*C.float)(unsafe.Pointer(&s.buf[0]))
	v := C.rnnoise_process_frame(s.st, p, p)
	for i := range s.buf {
		x[i] = float32(s.buf[i]) / 32768
	}
	runtime.KeepAlive(s)
	return float64(v)
}
