package dsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/apv022/noisemachine/internal/audio"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAmpReference(t *testing.T) {
	models := map[string][]byte{}
	for _, tc := range []struct {
		name, config string
		n            int
	}{
		{"Linear", `{"receptive_field":3,"bias":true}`, 4},
		{"LSTM", `{"input_size":1,"hidden_size":2,"num_layers":1}`, 39},
		{"ConvNet", `{"channels":2,"dilations":[1,3],"batchnorm":true,"activation":"Tanh"}`, 33},
		{"WaveNet", `{"layers":[{"input_size":1,"condition_size":1,"head_size":1,"channels":2,"kernel_size":3,"dilations":[1,3],"activation":"Tanh","gated":true,"head_bias":true}],"head":null,"head_scale":0.5}`, 82},
	} {
		w := make([]float64, tc.n)
		for i := range w {
			w[i] = .3 * math.Sin(float64(i)+.4)
		}
		if tc.name == "WaveNet" {
			w[len(w)-1] = .5
		}
		if tc.name == "ConvNet" {
			for _, i := range []int{6, 7, 12, 23, 24, 29} {
				w[i] = .1
			}
		}
		weights, _ := json.Marshal(w)
		models[tc.name] = []byte(fmt.Sprintf(`{"version":"0.5.4","architecture":%q,"sample_rate":48000,"metadata":{},"config":%s,"weights":%s}`, tc.name, tc.config, weights))
	}
	if dir := os.Getenv("NM_NAM_EXAMPLES"); dir != "" {
		for _, name := range []string{"lstm.nam", "wavenet.nam", "my_model.nam"} {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			models[name] = data
		}
	}
	for name, data := range models {
		t.Run(name, func(t *testing.T) {
			e := spcMake(t, "nam", nil)
			if err := e.(AssetUser).SetAssets(nil, map[string][]byte{"model": data}); err != nil {
				t.Fatal(err)
			}
			x := make([]float32, 4096)
			for i := 512; i < len(x); i++ {
				x[i] = float32(.4 * math.Sin(float64(i*i)*.00003))
			}
			x[512] = .75
			y := append([]float32(nil), x...)
			e.Process(y[:713], nil)
			e.Process(y[713:], nil)
			if y[700] == y[800] || math.IsNaN(float64(y[700])) {
				t.Fatal("invalid output")
			}
			left, right := make([]float32, 64), make([]float32, 64)
			if a := testing.AllocsPerRun(10, func() { e.Process(left, right) }); a != 0 {
				t.Fatal(a)
			}
			render := os.Getenv("NM_NAM_RENDER")
			if render == "" {
				return
			}
			dir := t.TempDir()
			var wav bytes.Buffer
			if _, err := audio.EncodeWAV(&wav, &audio.Buffer{SampleRate: 48000, Channels: [][]float32{x}}, audio.EncodeOptions{BitDepth: 32}); err != nil {
				t.Fatal(err)
			}
			for path, content := range map[string][]byte{"x.wav": wav.Bytes(), "m.nam": data} {
				if err := os.WriteFile(filepath.Join(dir, path), content, 0600); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command(render, "m.nam", "x.wav", "y.wav")
			cmd.Dir = dir
			if log, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s %s", err, log)
			}
			out, err := os.ReadFile(filepath.Join(dir, "y.wav"))
			if err != nil {
				t.Fatal(err)
			}
			ref, _, err := audio.DecodeWAV(bytes.NewReader(out), audio.DefaultLimits)
			if err != nil {
				t.Fatal(err)
			}
			if ref.Frames() != len(x) {
				t.Fatal(ref.Frames())
			}
			worst, at := 0., 0
			for i := 0; i < len(x); i++ {
				d := math.Abs(float64(y[i] - ref.Channels[0][i]))
				if d > worst {
					worst, at = d, i
				}
			}
			t.Log(worst, at, y[at], ref.Channels[0][at])
			if worst > 1e-5 {
				t.Fail()
			}
		})
	}
}

func TestRejectAmpNetworks(t *testing.T) {
	for _, config := range []string{
		`{"channels":1,"activation":"ReLU","dilations":[-1]}`,
		`{"channels":1,"activation":"ReLU","dilations":[999999999]}`,
		`{"channels":1,"activation":"ReLU","dilations":[1],"groups":2}`,
		`{"channels":1,"activation":"ReLU","dilations":[1],"film":true}`,
		`{"channels":2,"activation":"ReLU","dilations":[1]}`,
	} {
		if ValidateAmp([]byte(`{"architecture":"ConvNet","config":`+config+`,"weights":[1,2,3,4,5]}`), 48000) == nil {
			t.Fatal(config)
		}
	}
}
