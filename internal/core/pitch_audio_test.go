package core

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/store"
)

func TestSustainedPitchCorrectionExport(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "project.set", map[string]any{"tempo": 120.0, "key": "C", "scale": "major"})
	const sr = 48000
	raw := audio.NewBuffer(sr, 1, sr*3)
	var noise uint32 = 1
	for i := 0; i < raw.Frames(); i++ {
		sec := float64(i) / sr
		switch {
		case sec >= .2 && sec < 1.2:
			amp := .25 * min(1, (sec-.2)/.03, (1.2-sec)/.03)
			raw.Channels[0][i] = float32(amp * math.Sin(2*math.Pi*430*sec))
		case sec >= 1.9 && sec < 2.85:
			amp := .25 * min(1, (sec-1.9)/.03, (2.85-sec)/.03)
			raw.Channels[0][i] = float32(amp * math.Sin(2*math.Pi*550*sec))
		case sec > 1.4 && sec < 1.65:
			noise = noise*1664525 + 1013904223
			raw.Channels[0][i] = float32(.01 * (float64(noise)/2147483648 - 1))
		}
	}
	src := filepath.Join(t.TempDir(), "take.wav")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := audio.EncodeWAV(f, raw, audio.EncodeOptions{BitDepth: 24}); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	aid := idOfResult(t, ex(t, e, "asset.import", map[string]any{"path": src}))
	tid := idOfResult(t, ex(t, e, "track.add", map[string]any{"kind": "audio"}))
	cid := idOfResult(t, ex(t, e, "clip.add", map[string]any{"track": tid, "asset": aid, "start": 0.0, "length": 6.0}))
	assetPath := filepath.Join(e.Store.Dir, e.Project().Assets[0].File)
	original, err := os.ReadFile(assetPath)
	if err != nil {
		t.Fatal(err)
	}
	getMix := func(e *Engine, name string) *audio.Buffer {
		t.Helper()
		ex(t, e, "render.export", map[string]any{"name": name})
		f, err := os.Open(filepath.Join(e.Store.Dir, "renders", name, "mix.wav"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		mix, _, err := audio.DecodeWAV(f, audio.DefaultLimits)
		if err != nil {
			t.Fatal(err)
		}
		return mix
	}
	getPitch := func(b *audio.Buffer, from, to float64) float64 {
		ch := b.Channels[0]
		var first, last float64
		n := 0
		for i := int(from * float64(b.SampleRate)); i < int(to*float64(b.SampleRate)); i++ {
			if ch[i-1] < 0 && ch[i] >= 0 {
				pos := float64(i-1) - float64(ch[i-1])/float64(ch[i]-ch[i-1])
				if n == 0 {
					first = pos
				}
				last = pos
				n++
			}
		}
		if n < 2 {
			t.Fatal("no measurable sustained pitch")
		}
		return float64(n-1) * float64(b.SampleRate) / (last - first)
	}
	dry := getMix(e, "dry")
	ex(t, e, "clip.set", map[string]any{"clip": cid, "pitchTarget": 69, "pitchAmount": 1.0})
	rev := e.Revision()
	r := e.Exec(context.Background(), Request{Command: "clip.set", Args: map[string]any{"clip": cid, "pitch": 1.0}})
	if r.OK || e.Revision() != rev {
		t.Fatal("incompatible varispeed edit did not fail atomically")
	}
	st, p, err := store.Open(e.Store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	e = New(st, p)
	full := getMix(e, "full")
	ex(t, e, "clip.set", map[string]any{"clip": cid, "pitchAmount": .5})
	half := getMix(e, "half")
	cents := func(b *audio.Buffer) float64 { return 1200 * math.Log2(getPitch(b, .5, 1)/440) }
	d, h, w := cents(dry), cents(half), cents(full)
	t.Logf("relative to A4: dry %.2f cents, half %.2f cents, full %.2f cents", d, h, w)
	if math.Abs(d+39.8) > 1 || math.Abs(h-d/2) > 4 || math.Abs(w) > 4 {
		t.Fatalf("correction missed target: %.1f → %.1f → %.1f cents", d, h, w)
	}
	rms := func(b *audio.Buffer) float64 {
		total := 0.0
		for _, v := range b.Channels[0][sr/2 : sr] {
			total += float64(v) * float64(v)
		}
		return math.Sqrt(total / (sr / 2))
	}
	if db := 20 * math.Log10(rms(full)/rms(dry)); math.Abs(db) > 1 {
		t.Fatalf("unexpected level change after correction: %.2f dB", db)
	}
	if full.Frames() != dry.Frames() || half.Frames() != dry.Frames() {
		t.Fatal("correction changed exported duration")
	}
	for _, span := range [][2]float64{{0, .15}, {1.43, 1.62}, {1.7, 1.9}} {
		for i := int(span[0] * sr); i < int(span[1]*sr); i++ {
			if math.Abs(float64(full.Channels[0][i]-dry.Channels[0][i])) > 0.00007 {
				t.Fatal("silence or unvoiced tail changed")
			}
		}
	}
	ex(t, e, "undo", nil) // half → full
	ex(t, e, "undo", nil) // full → bypass
	if cl := e.Project().Tracks[0].Clips[0]; cl.PitchAmount != 0 || cl.Start != 0 || cl.Length != 6 || cl.Offset != 0 {
		t.Fatalf("undo changed placement or failed to bypass: %+v", cl)
	}
	if hz := getPitch(full, 2.15, 2.45); math.Abs(hz-550) > 1 {
		t.Fatalf("single-note mode unexpectedly touched second note: %.2f Hz", hz)
	}
	ex(t, e, "clip.set", map[string]any{"clip": cid, "pitchMode": "scale", "pitchAmount": 1.0})
	st, p, err = store.Open(e.Store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	e = New(st, p)
	scale := getMix(e, "scale")
	hz := getPitch(scale, 2.15, 2.45)
	diff := 1200 * math.Log2(hz/(440*math.Exp2(3.0/12)))
	t.Logf("C-major second note: %.2f Hz → %.2f Hz (%.2f cents from C5)", getPitch(dry, 2.15, 2.45), hz, diff)
	if math.Abs(diff) > 5 || math.Abs(cents(scale)) > 5 || scale.Frames() != dry.Frames() {
		t.Fatal("scale did not correct separate regions without changing duration")
	}
	for i := int(1.43 * sr); i < int(1.62*sr); i++ {
		if math.Abs(float64(scale.Channels[0][i]-dry.Channels[0][i])) > 0.00007 {
			t.Fatal("scale tuning changed the unvoiced gap")
		}
	}
	ex(t, e, "undo", nil)
	if e.Project().Tracks[0].Clips[0].PitchAmount != 0 {
		t.Fatal("undo did not disable scale tuning")
	}
	ex(t, e, "clip.set", map[string]any{"clip": cid, "pitchMode": "scale", "pitchAmount": 1.0, "tuneStart": 1.8, "tuneEnd": 2.9})
	st, p, err = store.Open(e.Store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	e = New(st, p)
	scoped := getMix(e, "scoped")
	if scoped.Frames() != dry.Frames() || math.Abs(cents(scoped)-d) > 1 ||
		math.Abs(1200*math.Log2(getPitch(scoped, 2.15, 2.45)/(440*math.Exp2(3.0/12)))) > 5 {
		t.Fatal("range did not isolate the selected note without changing duration")
	}
	for i := 0; i < int(1.8*sr); i++ {
		if math.Abs(float64(scoped.Channels[0][i]-dry.Channels[0][i])) > 0.00007 {
			t.Fatalf("sample %d changed outside tuning range", i)
		}
	}
	ex(t, e, "undo", nil)
	if c := e.Project().Tracks[0].Clips[0]; c.TuneStart != 0 || c.TuneEnd != 0 {
		t.Fatal("undo did not clear tuning bounds")
	}
	ex(t, e, "clip.set", map[string]any{"clip": cid, "pitchMode": "scale", "pitchAmount": 1.0, "pitchScale": "chromatic"})
	overridden := getMix(e, "chromatic")
	if e.Project().Scale != "major" || math.Abs(getPitch(overridden, 2.15, 2.45)-554.365) > 1.5 {
		t.Fatal("clip scale failed to override project locally")
	}
	ex(t, e, "clip.set", map[string]any{"clip": cid, "pitchScale": "project"})
	inherited := getMix(e, "inherited")
	if getPitch(inherited, 2.15, 2.45) != hz {
		t.Fatal("reset did not restore project scale")
	}
	ex(t, e, "undo", nil)
	ex(t, e, "undo", nil)
	marker := func(at float64, target int) map[string]any { return map[string]any{"at": at, "target": target} }
	for _, bad := range [][]map[string]any{{marker(.5, 85)}, {marker(.6, 69), marker(.5, 68)}, {marker(.5, 69), marker(.5, 68)}} {
		rev := e.Revision()
		if e.Exec(context.Background(), Request{Command: "clip.set", Args: map[string]any{"clip": cid, "pitchMarkers": bad}}).OK || e.Revision() != rev {
			t.Fatal("invalid marker edit accepted")
		}
	}
	ex(t, e, "clip.set", map[string]any{"clip": cid, "pitchMode": "markers", "pitchAmount": 1.0, "pitchMarkers": []map[string]any{marker(.65, 68), marker(1.5, 69), marker(2.3, 73)}})
	st, p, err = store.Open(e.Store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	e = New(st, p)
	marked := getMix(e, "marked")
	h1, h2 := getPitch(marked, .5, 1), getPitch(marked, 2.15, 2.45)
	t.Logf("marker export: %.2f Hz, %.2f Hz", h1, h2)
	if math.Abs(h1-415.305) > 1.5 || math.Abs(h2-554.365) > 1.5 || marked.Frames() != dry.Frames() {
		t.Fatal("marked notes missed targets or changed duration")
	}
	for ch, samples := range marked.Channels {
		for i := int(1.43 * sr); i < int(1.62*sr); i++ {
			if samples[i] != dry.Channels[ch][i] {
				t.Fatalf("marked unvoiced gap changed at sample %d", i)
			}
		}
	}
	ex(t, e, "clip.set", map[string]any{"clip": cid, "pitchMarkers": []map[string]any{marker(2.3, 73)}, "tuneStart": 1.8})
	one := getMix(e, "one")
	if math.Abs(cents(one)-d) > 1 || math.Abs(getPitch(one, 2.15, 2.45)-554.365) > 1.5 {
		t.Fatal("marker misaligned in padded window")
	}
	ex(t, e, "undo", nil)
	if len(e.Project().Tracks[0].Clips[0].PitchMarkers) != 3 {
		t.Fatal("undo lost markers")
	}
	ex(t, e, "undo", nil)
	if len(e.Project().Tracks[0].Clips[0].PitchMarkers) != 0 {
		t.Fatal("undo retained markers")
	}
	after, err := os.ReadFile(assetPath)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("correction changed the stored source asset")
	}
}
