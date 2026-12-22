package dsp

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"runtime"
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/catalog"
)

const goldenFile = "testdata/inst_golden.json"

func goldenZones() []SampleZone {
	b := audio.NewBuffer(44100, 2, 30000)
	r := NewRand(5)
	for i := range b.Channels[0] {
		t := float64(i) / 44100
		b.Channels[0][i] = float32(0.5*math.Sin(2*math.Pi*261.6*t)*math.Exp(-t) + 0.02*r.Bipolar())
		b.Channels[1][i] = float32(0.5 * math.Sin(2*math.Pi*263*t) * math.Exp(-t))
	}
	// the second and third zones overlap: old songs play the first match
	return []SampleZone{
		{Buf: b, Root: 60, Low: 0, High: 63, LoopStart: 5000, LoopEnd: 20000, KeyTrack: 100},
		{Buf: b, Root: 72, Low: 64, High: 127, Start: 300, End: 25000, Gain: -3, KeyTrack: 100},
		{Buf: b, Root: 50, Low: 60, High: 80, KeyTrack: 100},
	}
}

// goldenRender plays one phrase the way the engine does, in 64-frame blocks.
func goldenRender(t *testing.T, typ string, params map[string]float64) string {
	k, _ := catalog.Instrument(typ)
	base := Params(k.Defaults())
	for n, v := range params {
		base[n] = v
	}
	in, err := NewInstrument(typ, 48000, 1234, goldenZones())
	if err != nil {
		t.Fatal(err)
	}
	in.SetParams(base)
	notes := []struct{ at, off, id, pitch int }{
		{0, 24000, 1, 36}, {4800, 30000, 3, 60}, {9600, 12000, 5, 42}, {12000, 13000, 7, 46}, {14400, 20000, 9, 67},
		{14464, 40000, 11, 72}, {20032, 40000, 13, 38}, {24064, 41000, 15, 39}, {26000, 26500, 17, 42}, {28000, 33000, 19, 49}, {30016, 33000, 21, 61},
	}
	h := sha256.New()
	var l, r [64]float32
	for f := 0; f < 72000; f += 64 {
		for _, n := range notes {
			if n.off/64*64 == f {
				in.NoteOff(n.id)
			}
		}
		for i, n := range notes {
			if n.at/64*64 == f {
				in.NoteOn(n.id, n.pitch, 0.4+0.05*float64(i))
			}
		}
		clear(l[:])
		clear(r[:])
		in.Process(l[:], r[:])
		binary.Write(h, binary.LittleEndian, l)
		binary.Write(h, binary.LittleEndian, r)
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

// Songs saved before the instrument upgrade must render bit for bit the same.
func TestOriginalInstrumentsUnchanged(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("hashes are for amd64 arithmetic")
	}
	cases := map[string]func() string{}
	for _, typ := range []string{"keys", "bass", "lead", "pad", "drums", "sampler"} {
		for _, p := range catalog.Presets(typ) {
			cases[p.Name] = func() string { return goldenRender(t, typ, p.Params) }
		}
	}
	cases["sampler+loop"] = func() string {
		return goldenRender(t, "sampler", map[string]float64{"loop": 1, "tune": 3, "filter.type": 1, "filter.cutoff": 3000, "polyphony": 3})
	}
	cases["sampler+oneshot"] = func() string { return goldenRender(t, "sampler", map[string]float64{"oneShot": 1, "start": 0.2}) }
	want := map[string]string{}
	raw, err := os.ReadFile(goldenFile)
	if os.Getenv("NM_GOLDEN") != "" || err != nil {
		for n, f := range cases {
			want[n] = f()
		}
		b, _ := json.MarshalIndent(want, "", " ")
		os.MkdirAll("testdata", 0o755)
		os.WriteFile(goldenFile, append(b, '\n'), 0o644)
		t.Skip("wrote " + goldenFile)
	}
	json.Unmarshal(raw, &want)
	for n, w := range want {
		f := cases[n]
		if f == nil {
			t.Errorf("preset %s is gone", n)
		} else if got := f(); got != w {
			t.Errorf("%s changed: %s, want %s", n, got, w)
		}
	}
}
