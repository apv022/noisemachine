package core

import (
	"github.com/apv022/noisemachine/internal/model"
	"math"
	"testing"
)

func TestResponse(t *testing.T) {
	for _, kind := range []string{"eq", "filter", "parameq", "graphiceq", "matcheq", "tilteq", "passiveeq", "dyneq", "compressor"} {
		e := newEngine(t)
		id := ex(t, e, "fx.add", Args{"track": "master", "type": kind}).Result.(*model.Effect).ID
		r := ex(t, e, "fx.response", Args{"effect": id}).Result.(deviceCurve)
		if kind == "compressor" {
			if math.Abs(r.DB["Output"][60]+12) > 1e-6 {
				t.Fatal(r)
			}
			continue
		}
		if len(r.X) != 181 || math.Abs(r.X[180]-20000) > 1e-6 {
			t.Fatal(kind)
		}
		for _, curve := range r.DB {
			for _, v := range curve {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					t.Fatal(kind, v)
				}
			}
		}
	}
}
