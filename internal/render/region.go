package render

import (
	"container/list"
	"math"
	"sort"
	"sync"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

func sampleZone(z *model.Zone, b *audio.Buffer, fs float64) dsp.SampleZone {
	sz := dsp.SampleZone{Buf: b, Root: z.Root, Low: z.Low, High: z.High, Gain: z.Gain,
		Start: int(z.Start * fs), End: int(z.End * fs), LoopStart: int(z.LoopStart * fs), LoopEnd: int(z.LoopEnd * fs),
		VelLow: z.VelLow, VelHigh: z.VelHigh, Seq: z.Seq, SeqLen: z.SeqLen, RandLow: z.RandLow, RandHigh: z.RandHigh,
		Choke: z.Choke, Tune: z.Tune, Pan: z.Pan, Crossfade: int(z.Crossfade * fs), OneShot: z.OneShot, Release: z.Trigger == "release",
		KeyTrack: 100, Env: z.Env}
	if z.KeyTrack != nil {
		sz.KeyTrack = *z.KeyTrack
	}
	return sz
}

func fadeGain(x float64, shape string) float64 {
	x = math.Max(0, math.Min(1, x))
	switch shape {
	case "equal-power":
		return math.Sin(x * math.Pi / 2)
	case "exp":
		return x * x * x
	case "log":
		return 1 - (1-x)*(1-x)*(1-x)
	case "s-curve":
		return x * x * (3 - 2*x)
	}
	return x
}

// EnvelopeDB evaluates a clip gain envelope at sec, in dB.
func EnvelopeDB(pts []model.GainPoint, sec float64) float64 {
	if sec <= pts[0].At {
		return pts[0].DB
	}
	if last := pts[len(pts)-1]; sec >= last.At {
		return last.DB
	}
	i := sort.Search(len(pts), func(i int) bool { return pts[i].At > sec }) - 1
	a, b := pts[i], pts[i+1]
	if b.At == a.At {
		return b.DB
	}
	return a.DB + (b.DB-a.DB)*(sec-a.At)/(b.At-a.At)
}

func mixRegion(rg *region, l, r []float32, f0, n int) {
	if rg.endF <= f0 || rg.startF >= f0+n {
		return
	}
	bl, br := rg.buf.Channels[0], rg.buf.Channels[1]
	length := rg.endF - rg.startF
	envG := 1.0
	for i := max(0, rg.startF-f0); i < min(n, rg.endF-f0); i++ {
		f := f0 + i
		rel := f - rg.startF
		// Read the destination at unity rate. Destination takes precedence
		// when the two ranges overlap. The vacated part contributes silence.
		if rg.hitShift != 0 {
			src := rel - rg.hitShift
			if src >= rg.hitStart && src < rg.hitEnd {
				rel = src
			} else if rel >= rg.hitStart && rel < rg.hitEnd {
				continue
			}
		}
		if rg.loopF > 0 {
			rel %= rg.loopF
		}
		var pos float64
		if rg.reverse {
			span := length
			if rg.loopF > 0 {
				span = rg.loopF
			}
			pos = rg.offsetF + float64(span-1-rel)*rg.rate
		} else {
			pos = rg.offsetF + float64(rel)*rg.rate
		}
		if pos < 0 || pos >= float64(len(bl)-1) {
			continue
		}
		g := rg.gain
		pf := f - rg.startF
		if rg.fadeIn > 0 && pf < rg.fadeIn {
			g *= fadeGain(float64(pf)/float64(rg.fadeIn), rg.shapeIn)
		}
		if rg.fadeOut > 0 && rg.endF-f <= rg.fadeOut {
			g *= fadeGain(float64(rg.endF-f-1)/float64(rg.fadeOut), rg.shapeOut)
		}
		if len(rg.env) > 0 {
			if pf%32 == 0 || i == max(0, rg.startF-f0) {
				envG = dsp.DBToGain(EnvelopeDB(rg.env, float64(pf)/rg.envFS))
			}
			g *= envG
		}
		var xl, xr float64
		if rg.rate == 1 && pos == math.Trunc(pos) {
			xl, xr = float64(bl[int(pos)]), float64(br[int(pos)])
		} else {
			xl, xr = cubicAt(bl, pos), cubicAt(br, pos)
		}
		if rg.tuned != nil && pos >= float64(rg.tuneLo) && pos < float64(rg.tuneHi) {
			p := pos - float64(rg.tunedFrom)
			if p >= 1 && p < float64(rg.tuned.Frames()-2) {
				mix := min(1, min(pos-float64(rg.tuneLo), float64(rg.tuneHi)-pos)/float64(rg.tuneFade))
				xl += mix * (cubicAt(rg.tuned.Channels[0], p) - xl)
				xr += mix * (cubicAt(rg.tuned.Channels[1], p) - xr)
			}
		}
		xl -= rg.dc[0]
		xr -= rg.dc[1]
		switch rg.mode {
		case "left":
			xr = xl
		case "right":
			xl = xr
		case "swap":
			xl, xr = xr, xl
		case "mono":
			m := (xl + xr) * 0.5
			xl, xr = m, m
		}
		if rg.invert {
			g = -g
		}
		l[i] += float32(xl * g)
		r[i] += float32(xr * g)
	}
}

func dcOf(b *audio.Buffer) (d [2]float64) {
	for c := 0; c < 2; c++ {
		s := 0.0
		for _, x := range b.Channels[c] {
			s += float64(x)
		}
		if n := b.Frames(); n > 0 {
			d[c] = s / float64(n)
		}
	}
	return
}

func metronomeClicks(p *model.Project, start, end float64, toFrame func(float64) int) []clickEv {
	var out []clickEv
	for b := math.Ceil(start - 1e-9); b < end; b++ {
		bar := math.Floor(b/p.BeatsPerBar()) * p.BeatsPerBar()
		if b >= 0 {
			bar, _ = p.BarStart(b)
		}
		out = append(out, clickEv{frame: toFrame(b), accent: b-bar < 1e-6})
	}
	return out
}

// resampled returns a stereo copy of an asset at rate, cached across renders
// by content hash.
func resampled(p *model.Project, id string, rate int, load AssetLoader) *audio.Buffer {
	key := cacheKey{rate: rate}
	if a := p.Asset(id); a != nil {
		key.sha = a.SHA256
	}
	if key.sha != "" {
		if b := assetCache.get(key); b != nil {
			return b
		}
	}
	raw, err := load(id)
	if err != nil || raw == nil {
		return nil
	}
	b := audio.Resample(raw.Stereo(), rate)
	if key.sha != "" {
		assetCache.put(key, b)
	}
	return b
}

type cacheKey struct {
	sha  string
	rate int
}

type bufCache struct {
	mu    sync.Mutex
	m     map[cacheKey]*list.Element
	order list.List
	bytes int
}

type cacheEntry struct {
	key cacheKey
	buf *audio.Buffer
}

const cacheMax = 768 << 20

var assetCache = &bufCache{m: map[cacheKey]*list.Element{}}

func (c *bufCache) get(k cacheKey) *audio.Buffer {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.m[k]; e != nil {
		c.order.MoveToFront(e)
		return e.Value.(*cacheEntry).buf
	}
	return nil
}

func (c *bufCache) put(k cacheKey, b *audio.Buffer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m[k] != nil {
		return
	}
	c.m[k] = c.order.PushFront(&cacheEntry{k, b})
	c.bytes += b.Frames() * 8
	for c.bytes > cacheMax && c.order.Len() > 1 {
		e := c.order.Back()
		x := c.order.Remove(e).(*cacheEntry)
		delete(c.m, x.key)
		c.bytes -= x.buf.Frames() * 8
	}
}
