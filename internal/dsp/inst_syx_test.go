package dsp

import (
	"reflect"
	"testing"
)

func TestFMVoiceFormats(t *testing.T) {
	// Operator 6, fixed frequency, coarse 13, detune +2. Algorithm 32.
	single := make([]byte, 155)
	single[16], single[17], single[18], single[20] = 91, 1, 13, 9
	single[134] = 31
	copy(single[145:], "Glass")
	bank := make([]byte, 4096)
	last := bank[31*128:]
	last[14], last[15], last[12] = 91, 13<<1|1, 9<<3
	last[110] = 31
	copy(last[118:], "Glass")
	voices, err := ParseFMBank(single)
	if err != nil || len(voices) != 1 {
		t.Fatalf("single: %v, %d voices", err, len(voices))
	}
	v := voices[0]
	if v.Name != "Glass" || v.Params["algorithm"] != 32 || v.Params["op6.detune"] != 2 || v.Params["op6.level"] != 91 || v.Params["op6.fixed"] != 1 || v.Params["op6.coarse"] != 13 {
		t.Fatalf("unexpected voice: %+v", v)
	}
	var checksum byte
	for _, b := range bank {
		checksum -= b
	}
	dump := append([]byte{0xf0, 0x43, 0, 9, 32, 0}, bank...)
	dump = append(dump, checksum&127, 0xf7)
	for _, data := range [][]byte{bank, dump} {
		got, err := ParseFMBank(data)
		if err != nil || len(got) != 32 || !reflect.DeepEqual(v, got[31]) {
			t.Fatalf("packed voice mismatch: %v, %d voices", err, len(got))
		}
	}
	if _, err := ParseFMBank(single[:154]); err == nil {
		t.Fatal("accepted short voice")
	}
}
