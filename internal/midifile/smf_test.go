package midifile

import (
	"bytes"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	s := &Song{PPQ: 480, TimeNum: 3, TimeDen: 4, Tempos: []Tempo{{0, 96}, {1920, 140}},
		Tracks: []Track{{Name: "lead", Notes: []Note{{0, 480, 60, 100, 0}, {480, 480, 60, 90, 0}, {960, 240, 67, 127, 0}}},
			{Name: "drums", Notes: []Note{{0, 60, 36, 120, 9}}}}}
	var b bytes.Buffer
	if err := Write(&b, s); err != nil {
		t.Fatal(err)
	}
	got, err := Read(&b)
	if err != nil {
		t.Fatal(err)
	}
	if got.PPQ != 480 || got.TimeNum != 3 || got.TimeDen != 4 || len(got.Tempos) != 2 || got.Tempos[1].BPM != 140 {
		t.Fatalf("header/tempo: %+v", got)
	}
	if len(got.Tracks) != 2 || got.Tracks[0].Name != "lead" || len(got.Tracks[0].Notes) != 3 {
		t.Fatalf("tracks: %+v", got.Tracks)
	}
	for i, n := range got.Tracks[0].Notes {
		if n != s.Tracks[0].Notes[i] {
			t.Fatalf("note %d: got %+v want %+v", i, n, s.Tracks[0].Notes[i])
		}
	}
	if got.Tracks[1].Notes[0].Channel != 9 {
		t.Fatal("channel lost")
	}
}

func TestMalformed(t *testing.T) {
	cases := [][]byte{
		nil,
		[]byte("RIFF0000"),
		[]byte("MThd\x00\x00\x00\x06\x00\x01\x00\x01\x80\x00"),                                 // SMPTE
		[]byte("MThd\x00\x00\x00\x06\x00\x01\x00\x01\x01\xe0MTrk\xff\xff\xff\xff"),             // chunk past end
		[]byte("MThd\x00\x00\x00\x06\x00\x01\x00\x01\x01\xe0MTrk\x00\x00\x00\x03\x00\x40\x40"), // running status w/o status
	}
	for i, c := range cases {
		if _, err := Read(bytes.NewReader(c)); err == nil {
			t.Errorf("case %d: expected an error", i)
		}
	}
}
