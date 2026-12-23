package dsp

import (
	"math"
	"testing"
)

func TestAmpModels(t *testing.T) {
	for _, tc := range []struct {
		src           string
		first, second float64
	}{
		{`{"architecture":"Linear","config":{"receptive_field":2,"bias":true},"weights":[0.5,0.25,0.125]}`, .625, .375},
		{`{"architecture":"LSTM","config":{"input_size":1,"hidden_size":1,"num_layers":1},"weights":[0,0,0,0,1,0,0,0,0,0,0,0,0,0,1,0]}`, .5 * math.Tanh(.5*math.Tanh(1)), .5 * math.Tanh(.25*math.Tanh(1))},
	} {
		e := spcMake(t, "nam", nil)
		if err := e.(AssetUser).SetAssets(nil, map[string][]byte{"model": []byte(tc.src)}); err != nil {
			t.Fatal(err)
		}
		l, r := []float32{1, 0}, []float32{0, 1}
		e.Process(l, r)
		if math.Abs(float64(l[0])-tc.first) > 1e-6 || math.Abs(float64(l[1])-tc.second) > 1e-6 || l[0] != r[1] {
			t.Fatal(l, r)
		}
		if testing.AllocsPerRun(50, func() { e.Process(l, r) }) != 0 {
			t.Fatal("allocated")
		}
	}
	for _, bad := range []string{"{}", `{"architecture":"Linear","config":{"receptive_field":1},"weights":[]}`, `{"architecture":"Linear","sample_rate":44100,"config":{"receptive_field":1},"weights":[1]}`} {
		if ValidateAmp([]byte(bad), 48000) == nil {
			t.Fatal(bad)
		}
	}
}
