package dsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
)

// Classic mono NAM arrays. Reject newer routing options rather than interpreting
// the same coefficient count as a different network.
type ampArray struct {
	Input      int `json:"input_size"`
	Condition  int `json:"condition_size"`
	Head       int `json:"head_size"`
	Channels   int
	Kernel     int `json:"kernel_size"`
	Dilations  []int
	Activation string
	Gated      bool
	HeadBias   bool `json:"head_bias"`
}
type ampNetwork struct {
	arrays []ampStack
	scale  float64
	wave   bool
}
type ampStack struct {
	input, skip, head, project, matrix, bias []float64
	blocks                                   []ampBlock
}
type ampBlock struct {
	history, weights, bias, condition, residual, offset, values []float64
	pos, step, k                                                int
	relu                                                        bool
}

func newAmpNetwork(raw []byte, w []float64, wave bool) (*ampNetwork, error) {
	var cfg struct {
		Layers           []ampArray
		Head             *json.RawMessage
		Scale            float64 `json:"head_scale"`
		In               int     `json:"in_channels"`
		Out              int     `json:"out_channels"`
		Channels, Groups int
		Dilations        []int
		BatchNorm        bool
		Activation       string
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, err
	}
	invalid := fmt.Errorf("expected classic mono NAM arrays, 1–32 channels, Tanh or ReLU and matching weights")
	if cfg.Head != nil || cfg.In > 1 || cfg.Out > 1 || cfg.Groups > 1 {
		return nil, invalid
	}
	if !wave {
		cfg.Layers = []ampArray{{Input: 1, Condition: 1, Head: 1, Channels: cfg.Channels, Kernel: 2, Dilations: cfg.Dilations, Activation: cfg.Activation, HeadBias: true}}
	}
	if len(cfg.Layers) < 1 || len(cfg.Layers) > 4 || len(w) > 32768 {
		return nil, invalid
	}
	n := &ampNetwork{wave: wave, scale: 1}
	width, mem := 1, 0
	for i, a := range cfg.Layers {
		c, k := a.Channels, a.Kernel
		h := 1
		if i+1 < len(cfg.Layers) {
			h = cfg.Layers[i+1].Channels
		}
		if a.Input != width || a.Condition != 1 || a.Head != h || h < 1 || h > 32 || c < 1 || c > 32 || k < 1 || k > 8 || len(a.Dilations) < 1 || len(a.Dilations) > 32 || (a.Activation != "Tanh" && a.Activation != "ReLU") {
			return nil, invalid
		}
		s := ampStack{skip: make([]float64, c), head: make([]float64, h)}
		if wave {
			if len(w) < c*width {
				return nil, invalid
			}
			s.input = make([]float64, c)
			s.project, w = w[:c*width], w[c*width:]
			width = c
		}
		rows := c
		if a.Gated {
			rows *= 2
		}
		for _, d := range a.Dilations {
			if d < 1 || d > 8192 {
				return nil, invalid
			}
			size := ((k-1)*d + 1) * width
			mem += size
			if mem > 1<<20 {
				return nil, invalid
			}
			count := rows * width * k
			extra := rows
			if wave {
				extra += rows + c*c + c
			} else if cfg.BatchNorm {
				extra = 4*c + 1
			}
			if len(w) < count+extra {
				return nil, invalid
			}
			b := ampBlock{k: k, step: width * d, history: make([]float64, size), weights: w[:count], values: make([]float64, rows), relu: a.Activation == "ReLU"}
			w = w[count:]
			if cfg.BatchNorm && !wave {
				b.weights = append([]float64(nil), b.weights...)
				b.bias = make([]float64, c)
				for j := 0; j < c; j++ {
					variance := w[c+j] + w[4*c]
					if variance < 1e-12 {
						return nil, invalid
					}
					gain := w[2*c+j] / math.Sqrt(variance)
					b.bias[j] = w[3*c+j] - gain*w[j]
					for t := j * width * k; t < (j+1)*width*k; t++ {
						b.weights[t] *= gain
					}
				}
			} else {
				b.bias = w[:rows]
			}
			if wave {
				b.condition = w[rows : 2*rows]
				b.residual = w[2*rows : extra-c]
				b.offset = w[extra-c : extra]
			}
			w = w[extra:]
			s.blocks = append(s.blocks, b)
			width = c
		}
		if len(w) < h*c {
			return nil, invalid
		}
		s.matrix = w[:h*c]
		w = w[h*c:]
		if a.HeadBias {
			if len(w) < h {
				return nil, invalid
			}
			s.bias, w = w[:h], w[h:]
		}
		n.arrays = append(n.arrays, s)
	}
	if wave && len(w) == 1 {
		n.scale = w[0]
	} else if wave || len(w) != 0 {
		return nil, invalid
	}
	n.run(0, true)
	return n, nil
}
func ampDot(w, x []float64) float64 {
	v := 0.
	for i, a := range x {
		v += a * w[i]
	}
	return v
}
func (n *ampNetwork) run(input float64, warm bool) float64 {
	x := []float64{input}
	var head []float64
	for ai := range n.arrays {
		s := &n.arrays[ai]
		c := len(s.skip)
		if n.wave {
			clear(s.skip)
			copy(s.skip, head)
			for j := range s.input {
				s.input[j] = ampDot(s.project[j*len(x):], x)
			}
			x = s.input
		}
		for bi := range s.blocks {
			b := &s.blocks[bi]
			if warm {
				for j := 0; j < len(b.history); j += len(x) {
					copy(b.history[j:], x)
				}
			}
			copy(b.history[b.pos:], x)
			// Each temporal kernel is stored oldest tap first, per input channel.
			for r, y := range b.bias {
				if n.wave {
					y += input * b.condition[r]
				}
				idx := r * len(x) * b.k
				for j := range x {
					p := b.pos + j
					for z := b.k - 1; z >= 0; z-- {
						y += b.weights[idx+z] * b.history[p]
						p -= b.step
						if p < 0 {
							p += len(b.history)
						}
					}
					idx += b.k
				}
				if r >= c {
					b.values[r] = ampSigmoid(y)
				} else if b.relu {
					b.values[r] = max(0, y)
				} else {
					b.values[r] = math.Tanh(y)
				}
			}
			b.pos = (b.pos + len(x)) % len(b.history)
			if !n.wave {
				x = b.values
				continue
			}
			v := b.values[:c]
			for j := range v {
				if len(b.values) > c {
					v[j] *= b.values[c+j]
				}
				s.skip[j] += v[j]
			}
			for j := range x {
				x[j] += b.offset[j] + ampDot(b.residual[j*c:], v)
			}
		}
		if !n.wave {
			copy(s.skip, x)
		}
		head = s.head
		for j := range head {
			head[j] = ampDot(s.matrix[j*c:], s.skip)
			if s.bias != nil {
				head[j] += s.bias[j]
			}
		}
	}
	return head[0] * n.scale
}
