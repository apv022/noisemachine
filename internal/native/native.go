// Package native talks to the sound card, MIDI ports and the kernel's
// real-time settings. The device callbacks stay in C and share lock-free ring
// buffers with one Go goroutine, so the Go scheduler is never entered from an
// audio thread. PulseAudio, JACK and ALSA are opened at run time.
package native

/*
#cgo CFLAGS: -O2 -std=gnu11 -Wno-unused-function
#cgo LDFLAGS: -ldl -lpthread -lm
#include <stdlib.h>
#include "device.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"
)

// Backend names used in settings and device ids.
const (
	Auto  = "auto"
	Pulse = "pulse"
	JACK  = "jack"
	ALSA  = "alsa"
	Null  = "null"
)

var backends = map[string]C.int{Auto: 0, Pulse: C.NM_PULSE, JACK: C.NM_JACK, ALSA: C.NM_ALSA, Null: C.NM_NULL}

func backendName(b C.int) string {
	for n, v := range backends {
		if v == b {
			return n
		}
	}
	return ""
}

// Config asks for a device. Zero values mean a sensible default.
type Config struct {
	Backend     string
	Playback    string // device id, "" default, "-" none
	Capture     string
	Rate        int
	Period      int
	Periods     int
	OutChannels int
	InChannels  int // 0 = no capture
	Exclusive   bool
	Ring        int
}

// Info is what was opened.
type Info struct {
	Backend     string `json:"backend"`
	HasOut      bool   `json:"hasOut"`
	HasIn       bool   `json:"hasIn"`
	Rate        int    `json:"rate"`
	OutChannels int    `json:"outChannels"`
	InChannels  int    `json:"inChannels"`
	OutRate     int    `json:"outRate"`
	InRate      int    `json:"inRate"`
	OutPeriod   int    `json:"outPeriod"`
	OutPeriods  int    `json:"outPeriods"`
	InPeriod    int    `json:"inPeriod"`
	InPeriods   int    `json:"inPeriods"`
	OutName     string `json:"outName"`
	InName      string `json:"inName"`
}

// Stats counts frames and dropouts since the device opened.
type Stats struct {
	Played, Silence, Captured, Lost uint64
	Underruns, Overruns             uint64
	MaxRequest                      int
	Stopped, Rerouted               bool
	OutTID, InTID                   int
}

// Device is an open sound device. Read, Write, Fill and Wait belong to one
// goroutine.
type Device struct {
	c    *C.nm_dev
	Info Info
}

// Open prepares a device; call Start to run it.
func Open(cfg Config) (*Device, error) {
	if cfg.OutChannels == 0 {
		cfg.OutChannels = 2
	}
	if cfg.Period == 0 {
		cfg.Period = 256
	}
	if cfg.Periods == 0 {
		cfg.Periods = 2
	}
	if cfg.Ring == 0 {
		cfg.Ring = 32768
	}
	order := []string{cfg.Backend}
	if cfg.Backend == "" || cfg.Backend == Auto {
		order = []string{Pulse, ALSA}
	}
	var errs []string
	for _, b := range order {
		d, err := open(b, cfg)
		if err == nil {
			return d, nil
		}
		errs = append(errs, b+": "+err.Error())
	}
	return nil, errors.New(strings.Join(errs, "; "))
}

func open(backend string, cfg Config) (*Device, error) {
	b, ok := backends[backend]
	if !ok || b == 0 {
		return nil, fmt.Errorf("unknown sound system %q", backend)
	}
	c := C.nm_config{backend: b, rate: C.int(cfg.Rate), period: C.int(cfg.Period), periods: C.int(cfg.Periods),
		out_channels: C.int(cfg.OutChannels), in_channels: C.int(cfg.InChannels), ring: C.int(cfg.Ring)}
	if cfg.Exclusive {
		c.exclusive = 1
	}
	if cfg.Playback != "" {
		c.playback = C.CString(cfg.Playback)
		defer C.free(unsafe.Pointer(c.playback))
	}
	if cfg.Capture != "" {
		c.capture = C.CString(cfg.Capture)
		defer C.free(unsafe.Pointer(c.capture))
	}
	var info C.nm_info
	var buf [256]C.char
	d := C.nm_open(&c, &info, &buf[0], 256)
	if d == nil {
		return nil, errors.New(C.GoString(&buf[0]))
	}
	return &Device{c: d, Info: Info{Backend: backendName(info.backend), HasOut: info.has_out != 0, HasIn: info.has_in != 0,
		Rate: int(info.rate), OutChannels: int(info.out_channels), InChannels: int(info.in_channels),
		OutRate: int(info.out_rate), InRate: int(info.in_rate), OutPeriod: int(info.out_period), OutPeriods: int(info.out_periods),
		InPeriod: int(info.in_period), InPeriods: int(info.in_periods), OutName: C.GoString(&info.out_name[0]), InName: C.GoString(&info.in_name[0])}}, nil
}

// Start runs the device callbacks.
func (d *Device) Start() error {
	if r := C.nm_start(d.c); r != 0 {
		return fmt.Errorf("the device did not start (error %d)", int(r))
	}
	return nil
}

// Close stops the callbacks and frees the device.
func (d *Device) Close() {
	if d.c != nil {
		C.nm_close(d.c)
		d.c = nil
	}
}

// Wait blocks until the device moved on by a period, or ms passed.
func (d *Device) Wait(ms int) bool { return C.nm_wait(d.c, C.int(ms)) != 0 }

// Wake ends a Wait from another goroutine.
func (d *Device) Wake() { C.nm_wake(d.c) }

// FillOut is the number of frames waiting to be played.
func (d *Device) FillOut() int { return int(C.nm_fill_out(d.c)) }

// FillIn is the number of captured frames waiting to be read.
func (d *Device) FillIn() int { return int(C.nm_fill_in(d.c)) }

// Write queues interleaved frames and returns how many fitted.
func (d *Device) Write(x []float32) int {
	n := len(x) / d.Info.OutChannels
	if n == 0 {
		return 0
	}
	return int(C.nm_write(d.c, (*C.float)(&x[0]), C.uint32_t(n)))
}

// Read takes captured interleaved frames.
func (d *Device) Read(x []float32) int {
	if d.Info.InChannels == 0 || len(x) < d.Info.InChannels {
		return 0
	}
	return int(C.nm_read(d.c, (*C.float)(&x[0]), C.uint32_t(len(x)/d.Info.InChannels)))
}

// ClockOut returns when device frame 0 was heard, in seconds of Now, and a
// counter that changes with every new measurement. Frames count from the first
// callback and include silence played while the engine was late.
func (d *Device) ClockOut() (zero float64, n uint32) {
	var z C.double
	n = uint32(C.nm_clock_out(d.c, &z))
	return float64(z), n
}

// ClockIn returns when captured frame 0 reached the microphone.
func (d *Device) ClockIn() (zero float64, n uint32) {
	var z C.double
	n = uint32(C.nm_clock_in(d.c, &z))
	return float64(z), n
}

// Stats reads the counters.
func (d *Device) Stats() Stats {
	var s C.nm_stats
	C.nm_get_stats(d.c, &s)
	return Stats{Played: uint64(s.played), Silence: uint64(s.silence), Captured: uint64(s.captured), Lost: uint64(s.lost),
		Underruns: uint64(s.underruns), Overruns: uint64(s.overruns), MaxRequest: int(s.max_request),
		Stopped: s.stopped != 0, Rerouted: s.rerouted != 0, OutTID: int(s.out_tid), InTID: int(s.in_tid)}
}

// DeviceInfo is one playback or capture device.
type DeviceInfo struct {
	ID       string `json:"id"` // backend:name, as used in settings
	Name     string `json:"name"`
	Backend  string `json:"backend"`
	Default  bool   `json:"default,omitempty"`
	Channels int    `json:"channels,omitempty"`
	Rate     int    `json:"rate,omitempty"`
	Virtual  bool   `json:"virtual,omitempty"` // a monitor or null sink, not a real microphone or speaker
}

// Devices lists the devices of one backend.
func Devices(backend string, capture bool) ([]DeviceInfo, error) {
	b := backends[backend]
	if b == 0 {
		return nil, fmt.Errorf("unknown sound system %q", backend)
	}
	const max = 128
	list := (*[max]C.nm_devinfo)(C.calloc(max, C.sizeof_nm_devinfo))
	defer C.free(unsafe.Pointer(list))
	var buf [256]C.char
	cp := C.int(0)
	if capture {
		cp = 1
	}
	n := int(C.nm_list(b, cp, &list[0], max, &buf[0], 256))
	if n < 0 {
		return nil, errors.New(C.GoString(&buf[0]))
	}
	out := make([]DeviceInfo, 0, n)
	for i := 0; i < n; i++ {
		x := &list[i]
		id := C.GoString(&x.id[0])
		out = append(out, DeviceInfo{ID: backend + ":" + id, Name: C.GoString(&x.name[0]), Backend: backend, Default: x.is_default != 0,
			Channels: int(x.channels), Rate: int(x.rate), Virtual: strings.HasSuffix(id, ".monitor") || strings.Contains(id, "null")})
	}
	return out, nil
}

// Available says whether a backend can be used right now.
func Available(backend string) bool { return C.nm_backend_ok(backends[backend]) != 0 }

// SplitID separates "pulse:name" into backend and name.
func SplitID(id string) (backend, name string) {
	b, n, ok := strings.Cut(id, ":")
	if _, known := backends[b]; ok && known {
		return b, n
	}
	if _, known := backends[id]; known {
		return id, ""
	}
	return "", id
}

// Now is the monotonic clock that Clock values refer to, in seconds.
func Now() float64 { return float64(C.nm_now()) }

// Sem is a counting semaphore that wakes a locked thread without the Go scheduler's timers.
type Sem struct{ c *C.nm_sem }

// NewSem makes a semaphore at zero.
func NewSem() *Sem { return &Sem{C.nm_sem_new()} }

// Post adds one.
func (s *Sem) Post() { C.nm_sem_post(s.c) }

// Wait takes one, or returns false after ms.
func (s *Sem) Wait(ms int) bool { return C.nm_sem_wait(s.c, C.int(ms)) != 0 }
