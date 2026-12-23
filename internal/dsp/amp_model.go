package dsp

import (
	"encoding/json"
	"fmt"
	"github.com/apv022/noisemachine/internal/audio"
	"math"
)

func init() { RegisterEffect("nam", func(fs float64, _ uint64) Effect { return &modelAmp{fs: fs} }) }

type modelAmp struct {
	fs, input, output float64
	ch                [2]modelChannel
}
type modelChannel struct {
	network      *ampNetwork
	fir, history []float64
	pos          int
	bias         float64
	layers       []recurrentLayer
	head         []float64
}
type recurrentLayer struct {
	w, b, x, c, g []float64
}
type ampFile struct {
	Architecture string
	raw          json.RawMessage
	Rate         float64 `json:"sample_rate"`
	Config       struct {
		Size   int `json:"receptive_field"`
		Bias   bool
		Layers int `json:"num_layers"`
		Input  int `json:"input_size"`
		Hidden int `json:"hidden_size"`
		In     int `json:"in_channels"`
		Out    int `json:"out_channels"`
	}
	Weights []float64
}

func parseAmp(data []byte, fs float64) (*ampFile, error) {
	var f ampFile
	if len(data) > 4<<20 || json.Unmarshal(data, &f) != nil {
		return nil, fmt.Errorf("expected a NAM file up to 4 MiB")
	}
	if f.Rate != 0 && f.Rate != fs {
		return nil, fmt.Errorf("NAM model requires %.0f Hz, rendering at %.0f Hz", f.Rate, fs)
	}
	c := f.Config
	if c.In > 1 || c.Out > 1 {
		return nil, fmt.Errorf("only mono NAM models are supported")
	}
	n := 0
	switch f.Architecture {
	case "Linear":
		if c.Size < 1 || c.Size > 4096 {
			return nil, fmt.Errorf("expected 1 to 4096 taps")
		}
		n = c.Size
		if c.Bias {
			n++
		}
	case "LSTM":
		h := c.Hidden
		if h < 1 || h > 32 || c.Input != 1 || c.Layers < 1 || c.Layers > 4 {
			return nil, fmt.Errorf("expected mono LSTM, 1-4 layers and 1-32 hidden units")
		}
		n = h + 1
		for i := 0; i < c.Layers; i++ {
			inputs := h
			if i == 0 {
				inputs = 1
			}
			n += 4*h*(inputs+h+1) + 2*h
		}
	case "ConvNet", "WaveNet":
		var src struct{ Config json.RawMessage }
		if err := json.Unmarshal(data, &src); err != nil {
			return nil, err
		}
		f.raw = src.Config
		if _, err := newAmpNetwork(f.raw, f.Weights, f.Architecture == "WaveNet"); err != nil {
			return nil, err
		}
		n = len(f.Weights)
	default:
		return nil, fmt.Errorf("unsupported NAM architecture %q", f.Architecture)
	}
	if len(f.Weights) != n {
		return nil, fmt.Errorf("expected %d weights, got %d", n, len(f.Weights))
	}
	for _, w := range f.Weights {
		if math.Abs(w) > 1e4 {
			return nil, fmt.Errorf("model weight out of range")
		}
	}
	return &f, nil
}
func ValidateAmp(data []byte, fs float64) error { _, err := parseAmp(data, fs); return err }
func (e *modelAmp) SetAssets(_ map[string]*audio.Buffer, blobs map[string][]byte) error {
	f, err := parseAmp(blobs["model"], e.fs)
	if err != nil {
		return err
	}
	for i := range e.ch {
		m := modelChannel{}
		weights := f.Weights
		take := func(n int) []float64 { a := weights[:n]; weights = weights[n:]; return a }
		if f.raw != nil {
			m.network, err = newAmpNetwork(f.raw, weights, f.Architecture == "WaveNet")
			if err != nil {
				return err
			}
			weights = nil
		} else if f.Architecture == "Linear" {
			m.fir = take(f.Config.Size)
			m.history = make([]float64, len(m.fir))
		} else {
			h, inputs := f.Config.Hidden, 1
			for j := 0; j < f.Config.Layers; j++ {
				layer := recurrentLayer{w: take(4 * h * (inputs + h)), b: take(4 * h), x: make([]float64, inputs+h), g: make([]float64, 4*h)}
				copy(layer.x[inputs:], take(h))
				layer.c = append([]float64(nil), take(h)...)
				m.layers = append(m.layers, layer)
				inputs = h
			}
			m.head = take(h)
		}
		if len(weights) > 0 {
			m.bias = weights[0]
		}
		// The reference resets recurrent state with half a second of silence.
		if len(m.layers) > 0 {
			for j := 0; j < int(e.fs/2); j++ {
				m.sample(0)
			}
		}
		e.ch[i] = m
	}
	return nil
}
func (e *modelAmp) SetParams(p Params, _ float64) {
	e.input = DBToGain(p.Get("input", 0))
	e.output = DBToGain(p.Get("output", 0))
}
func (e *modelAmp) Tail() float64  { return .5 }
func ampSigmoid(x float64) float64 { return 1 / (1 + math.Exp(-x)) }
func (m *modelChannel) sample(x float64) float64 {
	if m.network != nil {
		return m.network.run(x, false)
	}
	y := m.bias
	if len(m.fir) > 0 {
		m.history[m.pos] = x
		pos := m.pos
		for _, w := range m.fir {
			y += w * m.history[pos]
			pos--
			if pos < 0 {
				pos = len(m.history) - 1
			}
		}
		m.pos = (m.pos + 1) % len(m.history)
		return y
	}
	if len(m.layers) == 0 {
		return x
	}
	var prev []float64
	for i, l := range m.layers {
		h := len(l.c)
		offset := len(l.x) - h
		if i == 0 {
			l.x[0] = x
		} else {
			copy(l.x[:offset], prev)
		}
		for row, b := range l.b {
			w := l.w[row*len(l.x):]
			for j, v := range l.x {
				b += w[j] * v
			}
			l.g[row] = b
		}
		prev = l.x[offset:]
		for j := range l.c {
			l.c[j] = ampSigmoid(l.g[j+h])*l.c[j] + ampSigmoid(l.g[j])*math.Tanh(l.g[j+2*h])
			prev[j] = ampSigmoid(l.g[j+3*h]) * math.Tanh(l.c[j])
		}
	}
	for j, w := range m.head {
		y += prev[j] * w
	}
	return y
}
func (e *modelAmp) Process(l, r []float32) {
	for i, x := range [2][]float32{l, r} {
		for j, v := range x {
			x[j] = float32(clamp(e.ch[i].sample(e.input*float64(v))*e.output, -8, 8))
		}
	}
}
