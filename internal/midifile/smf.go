// Package midifile reads and writes Standard MIDI Files (format 0 and 1).
//
// It works in ticks; callers convert to beats with the file's PPQ. Only the
// events Noise Machine uses are kept on read (notes, tempo, time signature,
// track names); everything else is skipped safely.
package midifile

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
)

// Limits bound what a file may contain when read.
const (
	MaxBytes  = 16 << 20
	MaxTracks = 256
	MaxNotes  = 200000
)

// Note is one note in ticks.
type Note struct {
	Tick     int64
	Dur      int64
	Pitch    int
	Velocity int // 1..127
	Channel  int // 0..15
}

// Tempo is a tempo change.
type Tempo struct {
	Tick int64
	BPM  float64
}

// Track is one MTrk chunk.
type Track struct {
	Name  string
	Notes []Note
}

// Song is the whole file.
type Song struct {
	PPQ      int
	Tempos   []Tempo
	TimeNum  int
	TimeDen  int
	Tracks   []Track
	Warnings []string
}

// Write encodes s as a format-1 SMF. Track 0 is the conductor track.
func Write(w io.Writer, s *Song) error {
	if s.PPQ <= 0 || s.PPQ > 0x7fff {
		return fmt.Errorf("bad PPQ %d", s.PPQ)
	}
	var out bytes.Buffer
	out.WriteString("MThd")
	binary.Write(&out, binary.BigEndian, uint32(6))
	binary.Write(&out, binary.BigEndian, uint16(1))
	binary.Write(&out, binary.BigEndian, uint16(len(s.Tracks)+1))
	binary.Write(&out, binary.BigEndian, uint16(s.PPQ))

	// conductor
	var evs []ev
	num, den := s.TimeNum, s.TimeDen
	if num <= 0 {
		num = 4
	}
	if den <= 0 {
		den = 4
	}
	dd := 0
	for (1 << dd) < den {
		dd++
	}
	evs = append(evs, ev{0, 0, []byte{0xFF, 0x58, 4, byte(num), byte(dd), 24, 8}})
	tempos := append([]Tempo(nil), s.Tempos...)
	if len(tempos) == 0 {
		tempos = []Tempo{{0, 120}}
	}
	for _, t := range tempos {
		us := int(math.Round(60e6 / t.BPM))
		evs = append(evs, ev{t.Tick, 0, []byte{0xFF, 0x51, 3, byte(us >> 16), byte(us >> 8), byte(us)}})
	}
	writeTrack(&out, "", evs)

	for _, tr := range s.Tracks {
		evs = evs[:0]
		for _, n := range tr.Notes {
			ch := byte(n.Channel & 15)
			v := n.Velocity
			if v < 1 {
				v = 1
			}
			if v > 127 {
				v = 127
			}
			d := n.Dur
			if d < 1 {
				d = 1
			}
			// note-offs sort before note-ons at the same tick so repeated notes retrigger
			evs = append(evs, ev{n.Tick, 1, []byte{0x90 | ch, byte(n.Pitch & 127), byte(v)}})
			evs = append(evs, ev{n.Tick + d, 0, []byte{0x80 | ch, byte(n.Pitch & 127), 64}})
		}
		writeTrack(&out, tr.Name, evs)
	}
	_, err := w.Write(out.Bytes())
	return err
}

type ev struct {
	tick int64
	ord  int
	data []byte
}

func writeTrack(out *bytes.Buffer, name string, evs []ev) {
	sort.SliceStable(evs, func(i, j int) bool {
		if evs[i].tick != evs[j].tick {
			return evs[i].tick < evs[j].tick
		}
		return evs[i].ord < evs[j].ord
	})
	var body bytes.Buffer
	if name != "" {
		if len(name) > 127 {
			name = name[:127]
		}
		body.Write([]byte{0, 0xFF, 0x03, byte(len(name))})
		body.WriteString(name)
	}
	var last int64
	for _, e := range evs {
		writeVLQ(&body, e.tick-last)
		last = e.tick
		body.Write(e.data)
	}
	body.Write([]byte{0, 0xFF, 0x2F, 0})
	out.WriteString("MTrk")
	binary.Write(out, binary.BigEndian, uint32(body.Len()))
	out.Write(body.Bytes())
}

func writeVLQ(b *bytes.Buffer, v int64) {
	if v < 0 {
		v = 0
	}
	var tmp [5]byte
	i := 4
	tmp[i] = byte(v & 0x7f)
	for v >>= 7; v > 0; v >>= 7 {
		i--
		tmp[i] = byte(v&0x7f) | 0x80
	}
	b.Write(tmp[i:])
}

// Read decodes a format 0 or 1 SMF. Format 0 files come back as one track
// per used channel.
func Read(r io.Reader) (*Song, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, fmt.Errorf("MIDI file is larger than %d bytes", MaxBytes)
	}
	br := bytes.NewReader(data)
	id, body, err := chunk(br)
	if err != nil || id != "MThd" || len(body) < 6 {
		return nil, errors.New("not a Standard MIDI File (missing MThd header)")
	}
	format := int(binary.BigEndian.Uint16(body[0:]))
	ntr := int(binary.BigEndian.Uint16(body[2:]))
	div := int(binary.BigEndian.Uint16(body[4:]))
	if div&0x8000 != 0 {
		return nil, errors.New("SMPTE time division is not supported; re-export with ticks per quarter note")
	}
	if div == 0 {
		return nil, errors.New("MIDI file has zero ticks per quarter note")
	}
	if format > 1 {
		return nil, fmt.Errorf("MIDI format %d is not supported (use format 0 or 1)", format)
	}
	if ntr > MaxTracks {
		return nil, fmt.Errorf("MIDI file has %d tracks (limit %d)", ntr, MaxTracks)
	}
	s := &Song{PPQ: div, TimeNum: 4, TimeDen: 4}
	total := 0
	for i := 0; i < ntr; i++ {
		id, body, err := chunk(br)
		if err == io.EOF {
			s.Warnings = append(s.Warnings, fmt.Sprintf("file declares %d tracks but has %d", ntr, i))
			break
		}
		if err != nil {
			return nil, err
		}
		if id != "MTrk" {
			i--
			continue
		}
		trs, err := parseTrack(body, s, format == 0)
		if err != nil {
			return nil, fmt.Errorf("track %d: %w", i, err)
		}
		for _, t := range trs {
			total += len(t.Notes)
			if total > MaxNotes {
				return nil, fmt.Errorf("MIDI file has more than %d notes", MaxNotes)
			}
			s.Tracks = append(s.Tracks, t)
		}
	}
	sort.SliceStable(s.Tempos, func(i, j int) bool { return s.Tempos[i].Tick < s.Tempos[j].Tick })
	return s, nil
}

func chunk(r *bytes.Reader) (string, []byte, error) {
	var hdr [8]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		if err == io.ErrUnexpectedEOF {
			return "", nil, io.EOF
		}
		return "", nil, err
	}
	n := binary.BigEndian.Uint32(hdr[4:])
	if int64(n) > int64(r.Len()) {
		return "", nil, errors.New("chunk runs past the end of the file")
	}
	b := make([]byte, n)
	io.ReadFull(r, b)
	return string(hdr[:4]), b, nil
}

func parseTrack(body []byte, s *Song, split bool) ([]Track, error) {
	r := bufio.NewReader(bytes.NewReader(body))
	var tick int64
	var status byte
	name := ""
	type key struct{ ch, p int }
	open := map[key][]Note{}
	byCh := map[int]*Track{}
	var notes []Note
	add := func(n Note) {
		if split {
			t := byCh[n.Channel]
			if t == nil {
				t = &Track{}
				byCh[n.Channel] = t
			}
			t.Notes = append(t.Notes, n)
		} else {
			notes = append(notes, n)
		}
	}
	for {
		d, err := readVLQ(r)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		tick += d
		b, err := r.ReadByte()
		if err != nil {
			break
		}
		if b < 0x80 {
			if status == 0 {
				return nil, errors.New("running status without a previous status byte")
			}
			r.UnreadByte()
			b = status
		}
		switch {
		case b == 0xFF:
			typ, _ := r.ReadByte()
			l, err := readVLQ(r)
			if err != nil || l > int64(len(body)) {
				return nil, errors.New("bad meta event length")
			}
			m := make([]byte, l)
			if _, err := io.ReadFull(r, m); err != nil {
				return nil, errors.New("truncated meta event")
			}
			switch typ {
			case 0x03:
				name = string(m)
			case 0x51:
				if len(m) == 3 {
					us := int(m[0])<<16 | int(m[1])<<8 | int(m[2])
					if us > 0 {
						s.Tempos = append(s.Tempos, Tempo{tick, math.Round(60e6/float64(us)*1000) / 1000})
					}
				}
			case 0x58:
				if len(m) >= 2 && tick == 0 {
					s.TimeNum, s.TimeDen = int(m[0]), 1<<int(m[1]&7)
				}
			case 0x2F:
				goto done
			}
		case b == 0xF0 || b == 0xF7:
			l, err := readVLQ(r)
			if err != nil || l > int64(len(body)) {
				return nil, errors.New("bad sysex length")
			}
			r.Discard(int(l))
		default:
			status = b
			ch := int(b & 15)
			nd := 2
			if b&0xF0 == 0xC0 || b&0xF0 == 0xD0 {
				nd = 1
			}
			var dd [2]byte
			for i := 0; i < nd; i++ {
				dd[i], err = r.ReadByte()
				if err != nil {
					return nil, errors.New("truncated channel event")
				}
			}
			k := key{ch, int(dd[0] & 127)}
			switch b & 0xF0 {
			case 0x90:
				if dd[1] > 0 {
					open[k] = append(open[k], Note{Tick: tick, Pitch: k.p, Velocity: int(dd[1]), Channel: ch})
					continue
				}
				fallthrough
			case 0x80:
				if q := open[k]; len(q) > 0 {
					n := q[0]
					open[k] = q[1:]
					n.Dur = tick - n.Tick
					add(n)
				}
			}
		}
	}
done:
	dangling := 0
	for _, q := range open {
		for _, n := range q {
			n.Dur = tick - n.Tick
			if n.Dur <= 0 {
				n.Dur = int64(s.PPQ) / 4
			}
			add(n)
			dangling++
		}
	}
	if dangling > 0 {
		s.Warnings = append(s.Warnings, fmt.Sprintf("%d notes had no note-off and were ended at the track end", dangling))
	}
	sortNotes := func(ns []Note) {
		sort.SliceStable(ns, func(i, j int) bool {
			if ns[i].Tick != ns[j].Tick {
				return ns[i].Tick < ns[j].Tick
			}
			return ns[i].Pitch < ns[j].Pitch
		})
	}
	if split {
		var out []Track
		for ch := 0; ch < 16; ch++ {
			if t := byCh[ch]; t != nil {
				sortNotes(t.Notes)
				t.Name = fmt.Sprintf("%s ch%d", name, ch+1)
				out = append(out, *t)
			}
		}
		return out, nil
	}
	sortNotes(notes)
	if len(notes) == 0 {
		return nil, nil // conductor or empty track
	}
	return []Track{{Name: name, Notes: notes}}, nil
}

func readVLQ(r *bufio.Reader) (int64, error) {
	var v int64
	for i := 0; i < 4; i++ {
		b, err := r.ReadByte()
		if err != nil {
			if i == 0 {
				return 0, io.EOF
			}
			return 0, errors.New("truncated variable-length value")
		}
		v = v<<7 | int64(b&0x7f)
		if b&0x80 == 0 {
			return v, nil
		}
	}
	return 0, errors.New("variable-length value longer than 4 bytes")
}
