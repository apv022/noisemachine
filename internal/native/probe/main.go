package main

import (
	"fmt"
	"github.com/apv022/noisemachine/internal/native"
	"os"
	"strconv"
)

func main() {
	p, _ := strconv.Atoi(os.Args[1])
	for run := 0; run < 4; run++ {
		d, err := native.Open(native.Config{Backend: native.Pulse, Rate: 48000, Period: p, Periods: 2, InChannels: 1})
		if err != nil {
			panic(err)
		}
		target := p * 2
		blk := make([]float32, p*2)
		written := 0
		clicks := []int{}
		var cap []float32
		in := make([]float32, 65536)
		fill := func() {
			for d.FillOut() < max(target, d.Stats().MaxRequest+p) {
				clear(blk)
				if written/p%200 == 199 {
					blk[0] = 0.9
					blk[1] = 0.9
					clicks = append(clicks, written)
				}
				d.Write(blk)
				written += p
			}
		}
		fill()
		d.Start()
		var a, b []float64
		var ln, lm uint32
		for len(cap) < 48000*5 {
			d.Wait(100)
			fill()
			n := d.Read(in)
			cap = append(cap, in[:n]...)
			if z, n := d.ClockOut(); n != ln {
				ln = n
				a = append(a, z)
			}
			if z, n := d.ClockIn(); n != lm {
				lm = n
				b = append(b, z)
			}
		}
		st := d.Stats()
		mean := func(x []float64) (m, sd float64) {
			x = x[len(x)/2:]
			for _, v := range x {
				m += v
			}
			m /= float64(len(x))
			for _, v := range x {
				sd = max(sd, abs(v-m))
			}
			return
		}
		ma, sa := mean(a)
		mb, sb := mean(b)
		D := (ma - mb) * 48000
		var pos []int
		for i := 0; i < len(cap); i++ {
			if cap[i] > 0.3 {
				pos = append(pos, i)
				i += 4000
			}
		}
		fmt.Printf("%+v\nstats %+v\nD=%.1f spread out %.3fms in %.3fms n=%d/%d\n", d.Info, st, D, sa*1000, sb*1000, len(a), len(b))
		for i, c := range clicks {
			if i < len(pos) {
				fmt.Printf(" click %d at %d: diff %d, predicted err %.1f\n", c, pos[i], pos[i]-c, float64(pos[i]-c)-D-float64(st.Silence))
			}
		}
		d.Close()
	}
}
func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
