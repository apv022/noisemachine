package dsp

import (
	"errors"
	"strconv"
	"strings"
)

// FMVoice is one six-operator voice from a DX7 system-exclusive file, as fm6
// parameter values.
type FMVoice struct {
	Name   string
	Params map[string]float64
}

// ParseFMBank reads DX7 voice data: a 32-voice bulk dump (packed), a single
// voice dump, or the bare 4096 or 155 data bytes.
func ParseFMBank(b []byte) ([]FMVoice, error) {
	var out []FMVoice
	for i := 0; i+6 < len(b); i++ {
		if b[i] != 0xF0 || b[i+1] != 0x43 {
			continue
		}
		format := b[i+3]
		n := int(b[i+4]&0x7F)<<7 | int(b[i+5]&0x7F)
		body := b[i+6:]
		switch {
		case format == 9 && n == 4096 && len(body) >= 4096:
			for v := 0; v < 32; v++ {
				out = append(out, voiceOf(unpackVMEM(body[v*128:v*128+128])))
			}
			i += 6 + 4096
		case format == 0 && n == 155 && len(body) >= 155:
			out = append(out, voiceOf(body[:155]))
			i += 6 + 155
		}
		if len(out) >= 1024 {
			break
		}
	}
	if len(out) > 0 {
		return out, nil
	}
	switch len(b) {
	case 4096:
		for v := 0; v < 32; v++ {
			out = append(out, voiceOf(unpackVMEM(b[v*128:v*128+128])))
		}
	case 155, 156:
		out = append(out, voiceOf(b[:155]))
	default:
		return nil, errors.New("no DX7 voices found in this file")
	}
	return out, nil
}

// unpackVMEM expands a packed 128-byte voice to the 155 single-voice bytes.
func unpackVMEM(p []byte) []byte {
	o := make([]byte, 155)
	for op := 0; op < 6; op++ {
		s, d := p[op*17:], o[op*21:]
		copy(d[:11], s[:11]) // rates, levels, break point, depths
		d[11] = s[11] & 3
		d[12] = s[11] >> 2 & 3
		d[13] = s[12] & 7
		d[20] = s[12] >> 3 & 15
		d[14] = s[13] & 3
		d[15] = s[13] >> 2 & 7
		d[16] = s[14]
		d[17] = s[15] & 1
		d[18] = s[15] >> 1 & 31
		d[19] = s[16]
	}
	s, d := p[102:], o[126:]
	copy(d[:8], s[:8]) // pitch envelope
	d[8] = s[8] & 31
	d[9] = s[9] & 7
	d[10] = s[9] >> 3 & 1
	copy(d[11:15], s[10:14])
	d[15] = s[14] & 1
	d[16] = s[14] >> 1 & 7
	d[17] = s[14] >> 4 & 7
	d[18] = s[15]
	copy(d[19:29], s[16:26])
	return o
}

func voiceOf(d []byte) FMVoice {
	m := map[string]float64{"program": 0}
	set := func(name string, b byte, hi float64) { m[name] = clamp(float64(b&0x7F), 0, hi) }
	for op := 0; op < 6; op++ {
		s := d[op*21:]
		p := "op" + strconv.Itoa(6-op) + "." // stored last operator first
		for i := 0; i < 4; i++ {
			set(p+"rate"+strconv.Itoa(i+1), s[i], 99)
			set(p+"level"+strconv.Itoa(i+1), s[4+i], 99)
		}
		set(p+"break", s[8], 99)
		set(p+"leftdepth", s[9], 99)
		set(p+"rightdepth", s[10], 99)
		set(p+"leftcurve", s[11], 3)
		set(p+"rightcurve", s[12], 3)
		set(p+"ratescale", s[13], 7)
		set(p+"ampmod", s[14], 3)
		set(p+"velocity", s[15], 7)
		set(p+"level", s[16], 99)
		set(p+"fixed", s[17], 1)
		set(p+"coarse", s[18], 31)
		set(p+"fine", s[19], 99)
		m[p+"detune"] = clamp(float64(s[20]&0x7F)-7, -7, 7)
		m[p+"on"] = 1
	}
	g := d[126:]
	for i := 0; i < 4; i++ {
		set("pitch.rate"+strconv.Itoa(i+1), g[i], 99)
		set("pitch.level"+strconv.Itoa(i+1), g[4+i], 99)
	}
	m["algorithm"] = clamp(float64(g[8]&0x7F), 0, 31) + 1
	set("feedback", g[9], 7)
	set("keysync", g[10], 1)
	set("lfo.speed", g[11], 99)
	set("lfo.delay", g[12], 99)
	set("lfo.pitch", g[13], 99)
	set("lfo.amp", g[14], 99)
	set("lfo.sync", g[15], 1)
	set("lfo.wave", g[16], 5)
	set("lfo.pitchSens", g[17], 7)
	m["transpose"] = clamp(float64(g[18]&0x7F)-24, -24, 24)
	name := strings.Map(func(r rune) rune {
		if r < 32 || r > 126 {
			return ' '
		}
		return r
	}, string(g[19:29]))
	return FMVoice{Name: strings.TrimSpace(name), Params: m}
}
