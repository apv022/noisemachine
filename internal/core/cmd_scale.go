package core

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	Register(&Command{Name: "tuning.set", Summary: "Set a Scala tuning for tuning-aware instruments, or reset to standard pitch", UI: []string{"library:scale", "library:equal"}, Mutates: true,
		Params: []Param{pStr("scl", "Scala .scl contents"), def(pPitch("root", "Reference MIDI note"), 69.0), def(pNum("hz", "Reference frequency", 10, 20000), 440.0), pBool("reset", "Return to standard tuning")},
		Run: func(c *Ctx) (any, error) {
			if c.Args.Bool("reset") {
				c.P.Tuning = nil
				return map[string]bool{"reset": true}, nil
			}
			t, err := readScale(c.Args.String("scl"))
			if err != nil {
				return nil, Errf("invalid", "%v", err)
			}
			t.RefNote = c.Args.Int("root")
			t.RefHz = c.Args.Float("hz")
			c.P.Tuning = t
			return t, nil
		}})
}

// Scala integer degrees denote ratios, decimal degrees denote cents.
func readScale(text string) (*model.Tuning, error) {
	if len(text) > 65536 {
		return nil, fmt.Errorf("scale exceeds 64 KiB")
	}
	var lines []string
	for _, s := range strings.Split(text, "\n") {
		line, _, _ := strings.Cut(s, "!")
		if v := strings.TrimSpace(line); v != "" {
			lines = append(lines, v)
		}
	}
	if len(lines) < 3 {
		return nil, fmt.Errorf("expected a scale name, count and degrees")
	}
	n, err := strconv.Atoi(lines[1])
	if err != nil || n < 1 || n > 256 || len(lines) != n+2 {
		return nil, fmt.Errorf("expected 1 to 256 degrees matching the count")
	}
	t := &model.Tuning{Name: lines[0]}
	for i, s := range lines[2:] {
		v := strings.Fields(s)[0]
		var cents float64
		if strings.Contains(v, ".") {
			cents, err = strconv.ParseFloat(v, 64)
		} else {
			a, b, ratio := strings.Cut(v, "/")
			if !ratio {
				b = "1"
			}
			x, e1 := strconv.ParseUint(a, 10, 32)
			y, e2 := strconv.ParseUint(b, 10, 32)
			if e1 != nil || e2 != nil || x == 0 || y == 0 {
				return nil, fmt.Errorf("invalid ratio at degree %d", i+1)
			}
			cents = 1200 * math.Log2(float64(x)/float64(y))
		}
		if err != nil || !(cents > 0 && cents <= 9600) || i > 0 && cents <= t.Cents[i-1] {
			return nil, fmt.Errorf("expected ascending degrees up to 9600 cents at degree %d", i+1)
		}
		t.Cents = append(t.Cents, cents)
	}
	return t, nil
}
