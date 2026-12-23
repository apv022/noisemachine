package dsp

import (
	"github.com/apv022/noisemachine/internal/catalog"
	"math"
	"testing"
)

func TestSpectralMemory(t *testing.T) {
	for _, typ := range []string{"spectralfreeze", "spectralblur", "talkbox"} {
		e := spcMake(t, typ, nil)
		run := func(tone bool) float64 {
			l := make([]float32, 4800)
			r := make([]float32, len(l))
			if tone {
				for i := range l {
					l[i] = float32(.2 * math.Sin(float64(i)*.06))
				}
			}
			e.Process(l, r)
			var energy float64
			for _, x := range l[2048:] {
				energy += float64(x * x)
			}
			for _, x := range r {
				if x != 0 {
					t.Fatal("crosstalk", typ, x)
				}
			}
			return energy
		}
		if run(false) != 0 || run(true) < .01 {
			t.Fatal(typ)
		}
		after := run(false)
		if typ == "talkbox" {
			if after > 1e-9 {
				t.Fatal(after)
			}
		} else if after < .01 {
			t.Fatal(typ, after)
		}
		if typ == "spectralfreeze" {
			e.SetParams(Params{"hold": 0}, 120)
			if run(false) > 1e-9 {
				t.Fatal("failed release")
			}
		}
	}
}
func TestFactoryEffects(t *testing.T) {
	count := 0
	for _, p := range catalog.Presets("") {
		if _, ok := catalog.Effect(p.Kind); !ok {
			continue
		}
		count++
		e := spcMake(t, p.Kind, p.Params)
		l, r := spcNoise(1, .2, 96000), spcNoise(2, .2, 96000)
		spcRun(e, l, r, 64)
		var power float64
		for _, v := range l {
			power += float64(v * v)
		}
		if !(power > 0 && power < 1e9) {
			t.Error(p.Name, power)
		}
	}
	t.Log(count)
	if count < 86 {
		t.Fail()
	}
}
