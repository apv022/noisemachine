package live

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

// recTrack is one armed track's file.
type recTrack struct {
	Track string `json:"track"`
	Name  string `json:"name"`
	File  string `json:"file"`
	A     int    `json:"a"`
	B     int    `json:"b"` // -1 = mono
	f     *os.File
	data  int64
}

func (t *recTrack) channels() int {
	if t.B >= 0 {
		return 2
	}
	return 1
}

// take is one pass of a recording: song frames f0 to f1 start at frame off of
// the recorded file.
type take struct {
	F0   int   `json:"f0"`
	F1   int   `json:"f1"`
	Off  int64 `json:"off"`
	Pass int   `json:"pass"`
}

// recorder streams captured audio to disk. The audio goroutine writes into a
// ring; a writer goroutine turns it into 32-bit float WAV files whose headers
// are always valid, so a crash loses less than a second.
type recorder struct {
	dir    string
	rate   int
	ch     int
	tracks []*recTrack
	ring   []float32
	w, r   atomic.Int64 // frames
	lost   atomic.Int64
	j0     int64 // captured index of the first frame in the files
	begun  bool
	endJ   atomic.Int64 // stop after this captured frame, 0 = keep going
	done   atomic.Bool
	startK int64
	xruns  uint64
	quit   chan struct{}
	ended  chan error
	buf    []byte
	raw    []float32
}

func newRecorder(dir string, rate, ch int, tracks []*recTrack) (*recorder, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	r := &recorder{dir: dir, rate: rate, ch: ch, tracks: tracks, ring: make([]float32, 1<<int(math.Ceil(math.Log2(float64(rate*6))))*ch),
		quit: make(chan struct{}), ended: make(chan error, 1), raw: make([]float32, 16384*ch), buf: make([]byte, 16384*8)}
	for _, t := range tracks {
		t.File = t.Track + ".wav"
		f, err := os.OpenFile(filepath.Join(dir, t.File), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if err != nil {
			r.closeFiles()
			return nil, err
		}
		t.f = f
		if _, err := f.Write(wavHeader(rate, t.channels(), 0)); err != nil {
			r.closeFiles()
			return nil, err
		}
	}
	go func() { r.ended <- r.writeLoop() }()
	return r, nil
}

func wavHeader(rate, ch int, data int64) []byte {
	b := make([]byte, 0, 58)
	le := binary.LittleEndian
	b = append(b, "RIFF"...)
	b = le.AppendUint32(b, uint32(min(data+50, math.MaxUint32)))
	b = append(b, "WAVEfmt "...)
	b = le.AppendUint32(b, 18)
	b = le.AppendUint16(b, 3)
	b = le.AppendUint16(b, uint16(ch))
	b = le.AppendUint32(b, uint32(rate))
	b = le.AppendUint32(b, uint32(rate*ch*4))
	b = le.AppendUint16(b, uint16(ch*4))
	b = le.AppendUint16(b, 32)
	b = le.AppendUint16(b, 0)
	b = append(b, "fact"...)
	b = le.AppendUint32(b, 4)
	b = le.AppendUint32(b, uint32(data/int64(ch*4)))
	b = append(b, "data"...)
	return le.AppendUint32(b, uint32(min(data, math.MaxUint32)))
}

const wavHeaderLen = 58

// begin starts at captured frame j, taking what the retro buffer still holds
// of the moment before.
func (r *recorder) begin(in *input, j int64) {
	size := int64(len(in.retro) / in.ch)
	from := max(j, in.j-size, 0)
	from = min(from, in.j)
	r.j0, r.begun = from, true
	for at := from; at < in.j; {
		o := at % size
		n := min(size-o, in.j-at)
		r.push(in.retro[o*int64(in.ch) : (o+n)*int64(in.ch)])
		at += n
	}
}

func (r *recorder) push(x []float32) {
	n := int64(len(x) / r.ch)
	size := int64(len(r.ring) / r.ch)
	w := r.w.Load()
	if free := size - (w - r.r.Load()); n > free {
		r.lost.Add(n - free)
		n = free
	}
	ringPut(r.ring, w, x[:n*int64(r.ch)], r.ch)
	r.w.Store(w + n)
}

func (r *recorder) feed(j int64, x []float32, ch int) {
	if !r.begun || r.done.Load() || ch != r.ch {
		return
	}
	r.push(x)
	if e := r.endJ.Load(); e > 0 && j+int64(len(x)/ch) >= e {
		r.done.Store(true)
	}
}

func (r *recorder) writeLoop() error {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	head := time.Now()
	for {
		stop := false
		select {
		case <-tick.C:
		case <-r.quit:
			stop = true
		}
		finished := r.done.Load()
		if err := r.drain(); err != nil {
			return err
		}
		if stop || finished {
			return r.headers(true)
		}
		if time.Since(head) > time.Second {
			head = time.Now()
			if err := r.headers(false); err != nil {
				return err
			}
		}
	}
}

func (r *recorder) drain() error {
	size := int64(len(r.ring) / r.ch)
	for {
		at, w := r.r.Load(), r.w.Load()
		if at == w {
			return nil
		}
		o := at % size
		n := min(w-at, size-o, int64(len(r.raw)/r.ch))
		copy(r.raw, r.ring[o*int64(r.ch):(o+n)*int64(r.ch)])
		r.r.Store(at + n)
		for _, t := range r.tracks {
			b := r.buf[:0]
			for i := int64(0); i < n; i++ {
				b = binary.LittleEndian.AppendUint32(b, math.Float32bits(r.raw[i*int64(r.ch)+int64(t.A)]))
				if t.B >= 0 {
					b = binary.LittleEndian.AppendUint32(b, math.Float32bits(r.raw[i*int64(r.ch)+int64(t.B)]))
				}
			}
			r.buf = b
			if _, err := t.f.Write(b); err != nil {
				return fmt.Errorf("could not write the recording: %w", err)
			}
			t.data += int64(len(b))
		}
	}
}

func (r *recorder) headers(last bool) error {
	for _, t := range r.tracks {
		if _, err := t.f.WriteAt(wavHeader(r.rate, t.channels(), t.data), 0); err != nil {
			return err
		}
		if last {
			if err := t.f.Sync(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *recorder) closeFiles() {
	for _, t := range r.tracks {
		if t.f != nil {
			t.f.Close()
			t.f = nil
		}
	}
}

// finish waits for the tail, closes the files and returns any write error.
func (r *recorder) finish() error {
	var err error
	select {
	case err = <-r.ended:
	case <-time.After(3 * time.Second): // the device stopped delivering
		close(r.quit)
		err = <-r.ended
	}
	r.closeFiles()
	return err
}

// session is written beside the files so a recording survives a crash.
type session struct {
	dir      string
	MIDI     map[string][]recNote `json:"midi,omitempty"`
	Beat     float64              `json:"beat"`
	Finished bool                 `json:"finished"`
	Rate     int                  `json:"rate"`
	Started  string               `json:"started"`
	Tracks   []*recTrack          `json:"tracks"`
	Takes    []take               `json:"takes"`
	Lost     int64                `json:"lost,omitempty"`
}

func (s *session) save(dir string) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "session.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "session.json"))
}

// makeTakes cuts a recording into passes. segs describe what the engine
// played, endK is its last frame, lat its latency. Only song frames from..to
// are kept.
func makeTakes(segs []seg, endK int64, lat int, from, to int, inputFor func(k int64, silence uint64) int64, j0 int64) []take {
	var out []take
	for i, s := range segs {
		if !s.rolling || s.pre {
			continue
		}
		k1 := endK
		if i+1 < len(segs) {
			k1 = min(k1, segs[i+1].k)
		}
		f0, f1 := s.f, s.f+int(k1-s.k)
		a, b := max(f0, from), min(f1, to)
		if b <= a {
			continue
		}
		off := inputFor(s.k+int64(a-s.f)+int64(lat), s.silence) - j0
		if n := len(out); n > 0 && out[n-1].Pass == s.pass && out[n-1].F1 == a && math.Abs(float64(out[n-1].Off+int64(a-out[n-1].F0)-off)) < 512 {
			out[n-1].F1 = b
			continue
		}
		out = append(out, take{F0: a, F1: b, Off: off, Pass: s.pass})
	}
	return out
}

// startRecording arms the recorder at the current output position.
func (p *player) startRecording(r *recorder, from int, lookback int64) {
	p.recording, p.recFrom = true, from
	if r != nil && p.in.ch > 0 {
		r.startK = p.k
		r.begin(&p.in, p.inputFor(p.k, p.tm.silence)-lookback)
		p.in.rec = r
	}
	p.notes.recStart(p)
	p.monitorEdges()
}

type recResult struct {
	takes   []take
	segs    []seg
	endK    int64
	lat     int
	from    int
	to      int
	offsetK int64
	notes   []noteLog
	proj    projectTimes
}

// recState snapshots the running recording; the transport keeps going.
func (p *player) recState(offset int64) recResult {
	res := recResult{endK: p.k, lat: p.s.Latency(), from: p.recFrom, to: math.MaxInt, offsetK: offset}
	if p.punchOn {
		res.from, res.to = max(res.from, p.punchA), p.punchB
	}
	start := p.notes.startK
	if r := p.in.rec; r != nil {
		start = r.startK // audio starts at arm time, before any delayed MIDI timestamps
		res.segs = p.segsFrom(start)
		res.takes = makeTakes(res.segs, p.k, res.lat, res.from, res.to, func(k int64, sil uint64) int64 { return p.inputFor(k, sil) + offset }, r.j0)
	} else {
		res.segs = p.segsFrom(start)
	}
	res.notes = p.notes.since(start)
	res.proj = projectTimes{p.s.FrameAt, p.s.BeatAt}
	return res
}

type projectTimes struct {
	frame func(float64) int
	beat  func(int) float64
}

// stopRecording ends the take but leaves the transport as it is.
func (p *player) stopRecording(offset int64) recResult {
	res := p.recState(offset)
	if r := p.in.rec; r != nil {
		r.endJ.Store(max(1, p.inputFor(p.k+int64(res.lat), p.tm.silence)+offset+int64(p.fs/20)))
	}
	p.recording = false
	p.monitorEdges()
	return res
}
