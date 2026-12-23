package core

import (
	"math"
	"math/rand/v2"
	"strings"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	Register(&Command{Name: "clip.generate", Summary: "Generate a sound on an audio track", Mutates: true, Long: true, UI: []string{"track:generate"}, Params: []Param{
		req(pID("track", "Audio track")), req(pEnum("type", "Signal", "tone", "noise", "chirp", "dtmf", "silence", "click", "riser")), pBeats("start", "Start beat"), def(pNum("length", "Duration in beats", .01, 256), 4.), def(pNum("hz", "Start frequency in Hz", 20, 16000), 440.), def(pNum("endHz", "Final sweep frequency in Hz", 20, 16000), 1760.), def(pNum("level", "Peak level in dBFS", -70, 0), -12.), def(pStr("digits", "DTMF keys 0–9, * and #"), "123"), def(pInt("seed", "Noise seed", 0, 2147483647), 1.),
	}, Run: generateSignal})
}

func generateSignal(c *Ctx) (any, error) {
	t, err := track(c, "track")
	if err != nil {
		return nil, err
	}
	if t.Kind != "audio" || t.Locked || t.Frozen != "" {
		return nil, Errf("invalid", "choose an unlocked, unfrozen audio track")
	}
	a, p := c.Args, c.P
	kind := a.String("type")
	start, length := a.Float("start"), a.Float("length")
	fs := float64(p.SampleRate)
	tm := p.TempoMap()
	begin := tm.Seconds(start)
	n := int(math.Round((tm.Seconds(start+length) - begin) * fs))
	if n < 1 || n > 120*p.SampleRate {
		return nil, Errf("invalid", "generate up to 120 seconds at a time")
	}
	digits := a.String("digits")
	const pad = "123456789*0#"
	if kind == "dtmf" {
		if len(digits) == 0 || len(digits) > n/(p.SampleRate/10) {
			return nil, Errf("invalid", "allow at least 0.1 s per DTMF key")
		}
		for _, key := range digits {
			if !strings.ContainsRune(pad, key) {
				return nil, Errf("invalid", "use 0–9, * or #")
			}
		}
	}
	b := audio.NewBuffer(p.SampleRate, 1, n)
	seed := uint64(a.Int("seed"))
	rng := rand.New(rand.NewPCG(seed, 42))
	hz, endHz := a.Float("hz"), a.Float("endHz")
	if (kind == "tone" || kind == "click" || kind == "chirp" || kind == "riser") && (hz >= fs/2 || (kind == "chirp" || kind == "riser") && endHz >= fs/2) {
		return nil, Errf("invalid", "choose frequencies below half the sample rate")
	}
	gain := math.Pow(10, a.Float("level")/20)
	phase := 0.
	click, next, beat := 0, 0, 0
	for i := range n {
		if i%4096 == 0 && c.Err() != nil {
			return nil, Errf("cancelled", "generation cancelled")
		}
		u := float64(i) / float64(n)
		envelope := min(1., float64(min(i, n-i-1))/(fs*.003))
		var x float64
		switch kind {
		case "tone":
			x = math.Sin(2 * math.Pi * hz * float64(i) / fs)
		case "noise":
			x = rng.Float64()*2 - 1
		case "chirp", "riser":
			x = math.Sin(phase)
			phase += 2 * math.Pi * hz * math.Pow(endHz/hz, u) / fs
			if kind == "riser" {
				x *= u * u
			}
		case "dtmf":
			k := i * len(digits) / n
			idx := strings.IndexByte(pad, digits[k])
			sec := float64(i-(k*n+len(digits)-1)/len(digits)) / fs
			remain := .8*float64(n)/(fs*float64(len(digits))) - sec
			lo := [4]float64{697, 770, 852, 941}[idx/3]
			hi := [3]float64{1209, 1336, 1477}[idx%3]
			x = .5 * (math.Sin(2*math.Pi*lo*sec) + math.Sin(2*math.Pi*hi*sec)) * min(1., max(0., min(sec, remain)/.003))
		case "click":
			if i >= next {
				click = next
				beat++
				next = int(math.Round((tm.Seconds(start+float64(beat)) - begin) * fs))
			}
			s := float64(i-click) / fs
			x = math.Sin(2*math.Pi*hz*s) * math.Exp(-100*s)
		}
		b.Channels[0][i] = float32(x * gain * envelope)
	}
	asset, err := c.Store().ImportBuffer(p, b, kind, "rendered", "")
	if err != nil {
		return nil, Errf("io", "%v", err)
	}
	cl := &model.Clip{Kind: "audio", ID: p.NewID("c"), Name: kind, Start: start, Length: length, Asset: asset.Asset.ID}
	t.Clips = append(t.Clips, cl)
	sortClips(t)
	return cl, nil
}
