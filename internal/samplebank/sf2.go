package samplebank

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/model"
	"maps"
	"strings"
)

// Import the first playable instrument in an uncompressed SF2. Preset
// generators, modulators, linked stereo and sm24 extensions are not applied.
func soundfont(data []byte) (*Bank, error) {
	bad := fmt.Errorf("invalid or unsupported SoundFont instrument")
	le := binary.LittleEndian
	if len(data) < 12 || string(data[8:12]) != "sfbk" || int(le.Uint32(data[4:]))+8 != len(data) {
		return nil, bad
	}
	chunks := map[string][]byte{}
	walk := func(buf []byte, fn func(string, []byte) error) error {
		for len(buf) > 0 {
			if len(buf) < 8 {
				return bad
			}
			n := int(le.Uint32(buf[4:]))
			if n < 0 || n > len(buf)-8 {
				return bad
			}
			if err := fn(string(buf[:4]), buf[8:8+n]); err != nil {
				return err
			}
			next := 8 + n + n%2
			if next > len(buf) {
				return bad
			}
			buf = buf[next:]
		}
		return nil
	}
	err := walk(data[12:], func(k string, v []byte) error {
		if k != "LIST" || len(v) < 4 {
			return nil
		}
		return walk(v[4:], func(k string, v []byte) error {
			switch k {
			case "inst", "ibag", "igen", "shdr", "smpl", "ICOP":
				chunks[k] = v
			}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	inst, bag, gen, hdr, pcm := chunks["inst"], chunks["ibag"], chunks["igen"], chunks["shdr"], chunks["smpl"]
	if len(inst) < 44 || len(inst)%22 != 0 || len(hdr)%46 != 0 || len(bag)%4 != 0 || len(gen)%4 != 0 || len(chunks["ICOP"]) > 4096 {
		return nil, bad
	}
	str := func(b []byte) string { return strings.TrimRight(string(b), "\x00 ") }
	b := &Bank{Files: map[string][]byte{}, License: str(chunks["ICOP"])}
	left := MaxBytes
	for i := 0; i+44 <= len(inst); i += 22 {
		b.Name = str(inst[i : i+20])
		first, last := int(le.Uint16(inst[i+20:])), int(le.Uint16(inst[i+42:]))
		if first > last || last >= len(bag)/4 || last-first > 1024 {
			return nil, bad
		}
		global := map[uint16]uint16{}
		for j := first; j < last; j++ {
			low, high := int(le.Uint16(bag[j*4:])), int(le.Uint16(bag[j*4+4:]))
			if low > high || high > len(gen)/4 || high-low > 128 {
				return nil, bad
			}
			g := maps.Clone(global)
			for p := low; p < high; p++ {
				g[le.Uint16(gen[p*4:])] = le.Uint16(gen[p*4+2:])
			}
			id, ok := g[53]
			if !ok {
				global = g
				continue
			}
			offset := int(id) * 46
			if offset+92 > len(hdr) {
				return nil, bad
			}
			h := hdr[offset : offset+46]
			start, end, rate := int(le.Uint32(h[20:])), int(le.Uint32(h[24:])), int(le.Uint32(h[36:]))
			if start < 0 || end <= start || end > len(pcm)/2 || rate < 8000 || rate > 192000 || le.Uint16(h[44:])&0x8000 != 0 {
				return nil, bad
			}
			key := fmt.Sprintf("sample-%d.wav", id)
			if b.Files[key] == nil {
				left -= (end - start) * 2
				if left < 0 {
					return nil, bad
				}
				buf := audio.NewBuffer(rate, 1, end-start)
				for n := range buf.Channels[0] {
					buf.Channels[0][n] = float32(int16(le.Uint16(pcm[2*(start+n):]))) / 32768
				}
				var w bytes.Buffer
				if _, err := audio.EncodeWAV(&w, buf, audio.EncodeOptions{BitDepth: 16}); err != nil {
					return nil, err
				}
				b.Files[key] = w.Bytes()
			}
			z := &model.Zone{Asset: key, Root: int(h[40]), High: 127, Tune: float64(int8(h[41])) + 100*float64(int16(g[51])) + float64(int16(g[52])), Gain: float64(-int(g[48])) / 10, Pan: float64(int16(g[17])) / 500}
			if x, ok := g[58]; ok {
				z.Root = int(x)
			}
			if x, ok := g[43]; ok {
				z.Low = int(x & 255)
				z.High = int(x >> 8)
			}
			if x, ok := g[44]; ok {
				z.VelLow = float64(x&255) / 127
				z.VelHigh = float64(x>>8) / 127
			}
			if g[54]&1 != 0 {
				ls, ln := int(le.Uint32(h[28:])), int(le.Uint32(h[32:]))
				if ls >= start && ln > ls && ln <= end {
					z.LoopStart = float64(ls-start) / float64(rate)
					z.LoopEnd = float64(ln-start) / float64(rate)
				}
			}
			b.Zones = append(b.Zones, z)
		}
		if len(b.Zones) > 0 {
			return b, nil
		}
	}
	return nil, bad
}
