package samplebank

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestSFZ(t *testing.T) {
	for _, file := range []string{"key.wav", "../key.wav", "missing.wav"} {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		f, _ := w.Create("kit.sfz")
		f.Write([]byte("<group> lovel=32 hivel=127\n<region> key=C4 sample=" + file + " seq_length=2 seq_position=1"))
		name := file
		if file == "missing.wav" {
			name = "key.wav"
		}
		f, _ = w.Create(name)
		f.Write([]byte("data"))
		w.Close()
		b, err := Parse(buf.Bytes())
		if file != "key.wav" {
			if err == nil {
				t.Fatal(file)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		z := b.Zones[0]
		if z.Low != 60 || z.High != 60 || z.SeqLen != 2 || z.VelLow != 32./127 {
			t.Fatal(z)
		}
	}
}
func FuzzParse(f *testing.F) {
	f.Add([]byte("RIFF\x04\x00\x00\x00sfbk"))
	f.Add([]byte("PK"))
	f.Fuzz(func(t *testing.T, v []byte) { Parse(v) })
}
