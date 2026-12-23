package dsp

import (
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/catalog"
	"testing"
)

func TestLibraryLevels(t *testing.T) {
	lo, hi, peak := 0., -200., -200.
	count := 0
	for _, pr := range catalog.Presets("") {
		if _, ok := catalog.Instrument(pr.Kind); !ok {
			continue
		}
		in, _ := mkInst(t, pr.Kind, 48000, pr.Params)
		if s, ok := in.(*Sampler); ok {
			s.ReverseFromEnd = true
		}
		if d, ok := in.(DataUser); ok {
			d.SetData(pr.Data)
		}
		if m, ok := in.(ModUser); ok {
			var routes []ModRoute
			for _, v := range pr.Mods {
				routes = append(routes, ModRoute{Source: v.Source, Target: v.Target, Amount: v.Amount, Via: v.Via})
			}
			m.SetMods(routes)
		}
		notes := []tnote{{off: .85, pitch: 60, vel: .85}, {off: .85, pitch: 64, vel: .85}, {off: .85, pitch: 67, vel: .85}}
		switch pr.Kind {
		case "drums", "drumkit2":
			notes = nil
			for i, pitch := range []int{36, 42, 38, 42, 36, 42, 38, 46} {
				at := float64(i) * .125
				notes = append(notes, tnote{at: at, off: at + .1, pitch: pitch, vel: .85})
			}
		case "bass", "sub808":
			notes = []tnote{{off: .85, pitch: 36, vel: .85}}
		}
		l, r := play(in, 48000, 1.2, notes)
		b := &audio.Buffer{Channels: [][]float32{l, r}, SampleRate: 48000}
		trim, ok := catalog.PresetTrim(pr.Name)
		if !ok {
			t.Fatalf("missing measurement: %s", pr.Name)
		}
		for _, ch := range b.Channels {
			for j := range ch {
				ch[j] *= float32(DBToGain(trim))
			}
		}
		st := audio.Analyze(b)
		if !(st.LUFS > -28.5 && st.LUFS < -25.5 && st.TruePeakDBFS < -1) {
			t.Errorf("%s: %+v", pr.Name, st)
		}
		t.Logf("measure %s %.3f %.3f", pr.Name, st.LUFS, st.TruePeakDBFS)
		lo = min(lo, st.LUFS)
		hi = max(hi, st.LUFS)
		peak = max(peak, st.TruePeakDBFS)
		count++
	}
	t.Log(count, lo, hi, peak)
	if count < 239 || hi-lo > 3 || peak >= 0 {
		t.Fail()
	}
}
