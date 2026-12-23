package core

import (
	"math"
	"testing"
)

func TestScalaScale(t *testing.T) {
	for _, v := range []string{"empty", "bad\n2\n2/1", "bad\n1\n1/0", "bad\n2\n201.2\n100.0"} {
		if _, err := readScale(v); err == nil {
			t.Fatal(v)
		}
	}
	e := newEngine(t)
	ex(t, e, "tuning.set", map[string]any{"scl": "! demo\nFifths\n3\n100.0\n3/2 ! fifth\n2"})
	tn := e.Project().Tuning
	if tn.Name != "Fifths" || math.Abs(tn.Hz(71)-660) > .001 {
		t.Fatal(tn)
	}
	ex(t, e, "tuning.set", map[string]any{"reset": true})
	if e.Project().Tuning != nil {
		t.Fatal("reset")
	}
	ex(t, e, "undo", nil)
	if e.Project().Tuning == nil {
		t.Fatal("undo")
	}
}
