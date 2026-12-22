package native

/*
#include "device.h"
*/
import "C"

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Priorities below jackd and PipeWire's own threads, in the range Ardour uses.
const (
	PrioDevice = 75
	PrioEngine = 74
	PrioWorker = 73
)

var rt struct {
	sync.Mutex
	kit     *rtkit
	kitDead bool
	tids    map[int]bool
	watch   sync.Once
	mode    string
	why     string
}

// NoDenormals makes the calling thread flush tiny numbers to zero. Lock the
// goroutine to its thread first.
func NoDenormals() { C.nm_ftz() }

// Realtime raises the calling thread. It tries the direct way (needs an
// rtprio limit), then asks rtkit, which a normal Ubuntu desktop runs. The
// result says how it went: "fifo", "rtkit" or "".
func Realtime(prio int) string {
	tid := int(C.nm_tid())
	mode := raise(tid, prio, func() error {
		if e := C.nm_set_rt(C.int(prio)); e != 0 {
			return syscall.Errno(e)
		}
		return nil
	})
	return mode
}

// RealtimeTID raises another thread of this process through rtkit, unless it
// already runs in real time.
func RealtimeTID(tid, prio int) string {
	if tid <= 0 {
		return ""
	}
	if p, _, e := syscall.RawSyscall(syscall.SYS_SCHED_GETSCHEDULER, uintptr(tid), 0, 0); e == 0 && p&0xff == 1 {
		rt.Lock()
		defer rt.Unlock()
		if rt.mode == "" {
			rt.mode = "fifo"
		}
		return "fifo"
	}
	return raise(tid, prio, func() error { return syscall.EPERM })
}

func raise(tid, prio int, direct func() error) string {
	rt.Lock()
	defer rt.Unlock()
	if rt.tids == nil {
		rt.tids = map[int]bool{}
	}
	if err := direct(); err == nil {
		rt.mode = "fifo"
		rt.tids[tid] = true
		return "fifo"
	}
	if rt.kitDead {
		return ""
	}
	if rt.kit == nil {
		k, err := dialRTKit()
		if err != nil {
			rt.kitDead, rt.why = true, err.Error()
			return ""
		}
		rt.kit = k
	}
	// rtkit only helps processes that cap their own real-time CPU use. Past
	// the soft cap the kernel sends SIGXCPU, and we step back to normal.
	lim := uint64(200000)
	if rt.kit.maxUsec > 0 && uint64(rt.kit.maxUsec) < lim {
		lim = uint64(rt.kit.maxUsec)
	}
	rt.watch.Do(func() {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGXCPU)
		go func() {
			for range ch {
				dropRealtime()
			}
		}()
	})
	rl := syscall.Rlimit{Cur: lim * 3 / 4, Max: lim}
	const rlimitRTTIME = 15
	if err := syscall.Setrlimit(rlimitRTTIME, &rl); err != nil {
		var cur syscall.Rlimit
		if syscall.Getrlimit(rlimitRTTIME, &cur) != nil || cur.Max > lim {
			rt.why = "could not cap real-time CPU use: " + err.Error()
			return ""
		}
	}
	p := prio - (PrioDevice - rt.kit.maxPrio)
	if p < 1 {
		p = 1
	}
	if err := rt.kit.raise(tid, p); err != nil {
		rt.why = err.Error()
		return ""
	}
	rt.tids[tid] = true
	rt.mode = "rtkit"
	return "rtkit"
}

func dropRealtime() {
	rt.Lock()
	defer rt.Unlock()
	for tid := range rt.tids {
		C.nm_unset_rt(C.int(tid))
	}
	rt.mode, rt.why = "", "an audio thread used too much CPU without a pause, so real-time priority was switched off"
	rt.kitDead = true
}

// RealtimeState reports how audio threads run and, if they don't, why.
func RealtimeState() (mode, why string) {
	rt.Lock()
	defer rt.Unlock()
	return rt.mode, rt.why
}

// LockMemory keeps the process in RAM when the limit allows it.
func LockMemory() error {
	if e := C.nm_lock_memory(); e != 0 {
		return syscall.Errno(e)
	}
	return nil
}

// TuneProcess raises the open-file limit and makes the garbage collector run
// less often, in the background, so it does not compete with audio.
func TuneProcess() {
	var l syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &l) == nil && l.Cur < l.Max {
		l.Cur = l.Max
		syscall.Setrlimit(syscall.RLIMIT_NOFILE, &l)
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(300)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		if mb := memTotalMB(); mb > 0 {
			debug.SetMemoryLimit(int64(mb) << 20 * 6 / 10)
		}
	}
}

func memTotalMB() int {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) < 2 {
		return 0
	}
	kb, _ := strconv.Atoi(f[1])
	return kb / 1024
}

// ---- rtkit over the system D-Bus ----

type rtkit struct {
	c       net.Conn
	r       *bufio.Reader
	serial  uint32
	maxPrio int
	maxUsec int64
}

const rtkitName = "org.freedesktop.RealtimeKit1"

func dialRTKit() (*rtkit, error) {
	addr := "/run/dbus/system_bus_socket"
	if a := os.Getenv("DBUS_SYSTEM_BUS_ADDRESS"); strings.HasPrefix(a, "unix:path=") {
		addr = strings.Split(strings.TrimPrefix(a, "unix:path="), ",")[0]
	}
	c, err := net.DialTimeout("unix", addr, time.Second)
	if err != nil {
		return nil, errors.New("no system message bus, so rtkit can't be asked")
	}
	k := &rtkit{c: c, r: bufio.NewReader(c), maxPrio: 20, maxUsec: 200000}
	c.SetDeadline(time.Now().Add(2 * time.Second))
	uid := hex.EncodeToString([]byte(strconv.Itoa(os.Getuid())))
	fmt.Fprintf(c, "\x00AUTH EXTERNAL %s\r\n", uid)
	line, err := k.r.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "OK") {
		c.Close()
		return nil, errors.New("the message bus refused the connection")
	}
	io.WriteString(c, "BEGIN\r\n")
	if _, err := k.call("org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "Hello", "", nil); err != nil {
		c.Close()
		return nil, err
	}
	if v, err := k.prop("MaxRealtimePriority"); err != nil {
		c.Close()
		return nil, errors.New("rtkit is not running")
	} else if v > 0 {
		k.maxPrio = int(v)
	}
	if v, err := k.prop("RTTimeUSecMax"); err == nil && v > 0 {
		k.maxUsec = v
	}
	return k, nil
}

func (k *rtkit) prop(name string) (int64, error) {
	var b dbusBuf
	b.str(rtkitName)
	b.str(name)
	body, err := k.call(rtkitName, "/org/freedesktop/RealtimeKit1", "org.freedesktop.DBus.Properties", "Get", "ss", b.b)
	if err != nil {
		return 0, err
	}
	// a variant: signature length, signature, NUL, then the aligned value
	if len(body) >= 8 && body[0] == 1 && (body[1] == 'i' || body[1] == 'u') {
		return int64(int32(binary.LittleEndian.Uint32(body[4:]))), nil
	}
	if len(body) >= 16 && body[0] == 1 && (body[1] == 'x' || body[1] == 't') {
		return int64(binary.LittleEndian.Uint64(body[8:])), nil
	}
	return 0, errors.New("unexpected answer from rtkit")
}

func (k *rtkit) raise(tid, prio int) error {
	var b dbusBuf
	b.b = binary.LittleEndian.AppendUint64(b.b, uint64(tid))
	b.b = binary.LittleEndian.AppendUint32(b.b, uint32(prio))
	_, err := k.call(rtkitName, "/org/freedesktop/RealtimeKit1", rtkitName, "MakeThreadRealtime", "tu", b.b)
	return err
}

type dbusBuf struct{ b []byte }

func (d *dbusBuf) align(n int) {
	for len(d.b)%n != 0 {
		d.b = append(d.b, 0)
	}
}
func (d *dbusBuf) str(s string) {
	d.align(4)
	d.b = binary.LittleEndian.AppendUint32(d.b, uint32(len(s)))
	d.b = append(append(d.b, s...), 0)
}
func (d *dbusBuf) field(code byte, sig, v string) {
	d.align(8)
	d.b = append(d.b, code, 1, sig[0], 0)
	if sig == "g" {
		d.b = append(append(append(d.b, byte(len(v))), v...), 0)
		return
	}
	d.str(v)
}

func (k *rtkit) call(dest, path, iface, member, sig string, body []byte) ([]byte, error) {
	k.c.SetDeadline(time.Now().Add(2 * time.Second))
	k.serial++
	var f dbusBuf // header fields, aligned as if they start at a multiple of 8
	f.field(1, "o", path)
	f.field(2, "s", iface)
	f.field(3, "s", member)
	f.field(6, "s", dest)
	if sig != "" {
		f.field(8, "g", sig)
	}
	var h dbusBuf
	h.b = append(h.b, 'l', 1, 0, 1)
	h.b = binary.LittleEndian.AppendUint32(h.b, uint32(len(body)))
	h.b = binary.LittleEndian.AppendUint32(h.b, k.serial)
	h.b = binary.LittleEndian.AppendUint32(h.b, uint32(len(f.b)))
	h.b = append(h.b, f.b...)
	h.align(8)
	if _, err := k.c.Write(append(h.b, body...)); err != nil {
		return nil, err
	}
	for {
		var hd [16]byte
		if _, err := io.ReadFull(k.r, hd[:]); err != nil {
			return nil, err
		}
		if hd[0] != 'l' {
			return nil, errors.New("unexpected message bus byte order")
		}
		nBody, nField := binary.LittleEndian.Uint32(hd[4:]), binary.LittleEndian.Uint32(hd[12:])
		if nBody > 1<<20 || nField > 1<<20 {
			return nil, errors.New("message bus answer too long")
		}
		fields := make([]byte, (nField+7)&^7)
		if _, err := io.ReadFull(k.r, fields); err != nil {
			return nil, err
		}
		b := make([]byte, nBody)
		if _, err := io.ReadFull(k.r, b); err != nil {
			return nil, err
		}
		if hd[1] != 2 && hd[1] != 3 {
			continue // a signal
		}
		if replySerial(fields[:nField]) != k.serial {
			continue
		}
		if hd[1] == 3 {
			msg := "rtkit refused"
			if len(b) > 4 {
				if n := int(binary.LittleEndian.Uint32(b)); n > 0 && 4+n <= len(b) {
					msg += ": " + string(b[4:4+n])
				}
			}
			return nil, errors.New(msg)
		}
		return b, nil
	}
}

func replySerial(f []byte) uint32 {
	for i := 0; i+4 <= len(f); {
		i = (i + 7) &^ 7
		if i+4 > len(f) {
			break
		}
		code, sig := f[i], f[i+2]
		i += 4
		switch sig {
		case 'u':
			if i+4 > len(f) {
				return 0
			}
			if code == 5 {
				return binary.LittleEndian.Uint32(f[i:])
			}
			i += 4
		case 'g':
			i += int(f[i]) + 2
		default:
			if i+4 > len(f) {
				return 0
			}
			i += 4 + int(binary.LittleEndian.Uint32(f[i:])) + 1
		}
	}
	return 0
}
