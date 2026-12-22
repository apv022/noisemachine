package repair

import (
	"context"
	"math"
	"sort"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/vfft"
)

// ProfileBins is the resolution of a stored noise profile.
const ProfileBins = 257

// ProfileMaxHz is the frequency of the last profile value. Values are evenly
// spaced from 0 Hz.
const ProfileMaxHz = 24000

// Learn measures the average noise spectrum of a stretch without music or
// voice: the power density in dB per Hz at ProfileBins evenly spaced frequencies.
func Learn(b *audio.Buffer) []float64 {
	psd, fs := meanPSD(b, 2048, 0.5)
	return toProfile(psd, fs)
}

// LearnQuiet builds a profile from the quietest parts of a whole recording.
func LearnQuiet(b *audio.Buffer) []float64 {
	psd, fs := meanPSD(b, 2048, 0.08)
	return toProfile(psd, fs)
}

// meanPSD returns power per Hz at each bin. q picks the quantile over time:
// 0.5 for a sample of pure noise, lower to look under the programme.
func meanPSD(b *audio.Buffer, n int, q float64) ([]float64, float64) {
	f := vfft.New(n)
	w := vfft.Hann(n)
	fs := float64(b.SampleRate)
	hop := n / 4
	total := b.Frames()
	x, X := make([]float64, n), make([]complex128, f.Bins())
	step := max(1, (total/hop)/4000)
	rows := make([][]float32, f.Bins())
	for _, ch := range b.Channels {
		for s := 0; s == 0 || s+n <= total; s += hop * step {
			clear(x)
			live := false
			for i := range x {
				if s+i < total {
					x[i] = float64(ch[s+i]) * w[i]
					live = live || ch[s+i] != 0
				}
			}
			if !live {
				continue // digital silence says nothing about the noise
			}
			f.Forward(x, X)
			for k := range X {
				rows[k] = append(rows[k], float32(vfft.Pow2(X[k])))
			}
		}
	}
	out := make([]float64, f.Bins())
	norm := 1 / (fs * 0.375 * float64(n)) * 2
	// a quantile of an exponential distribution under-reads its mean
	fix := 1 / -math.Log(1-q)
	if q >= 0.5 {
		fix = 1 / math.Ln2
	}
	for k, r := range rows {
		if len(r) == 0 {
			continue
		}
		sort.Slice(r, func(i, j int) bool { return r[i] < r[j] })
		out[k] = float64(r[int(float64(len(r)-1)*q)]) * fix * norm
	}
	return out, fs
}

func toProfile(psd []float64, fs float64) []float64 {
	p := make([]float64, ProfileBins)
	for i := range p {
		hz := float64(i) * ProfileMaxHz / (ProfileBins - 1)
		x := hz / fs * 2 * float64(len(psd)-1)
		k := int(x)
		v := 0.0
		if k+1 < len(psd) {
			// average the bins this step covers
			c := 0.0
			for j := max(0, k-1); j <= min(len(psd)-1, k+2); j++ {
				v += psd[j]
				c++
			}
			v /= c
		} else {
			v = psd[len(psd)-1]
		}
		p[i] = math.Round(10*math.Log10(v+1e-20)*100) / 100
	}
	return p
}

// Hum is mains hum found in a recording.
type Hum struct {
	Hz        float64 // 0 when none was found
	Harmonics int
	LevelDB   float64 // strength of the hum tones together, dBFS
	OverDB    float64 // how far the tones stand out of their surroundings
}

// FindHum looks for 50 or 60 Hz and its harmonics.
func FindHum(b *audio.Buffer) Hum {
	fs := float64(b.SampleRate)
	n := vfft.Size(int(fs * 0.7))
	psd, _ := meanPSD(b, n, 0.25)
	bin := fs / float64(n)
	best := Hum{}
	score := func(f0 float64) (over, level float64, count int) {
		for h := 1; h <= 12; h++ {
			c := f0 * float64(h) / bin
			k := int(math.Round(c))
			if k+14 >= len(psd) {
				break
			}
			pk := 0.0
			for j := k - 1; j <= k+1; j++ {
				pk = math.Max(pk, psd[j])
			}
			var side []float64
			for j := 5; j <= 13; j++ {
				if k-j > 0 {
					side = append(side, psd[k-j])
				}
				side = append(side, psd[k+j])
			}
			sort.Float64s(side)
			d := 10 * math.Log10((pk+1e-20)/(side[len(side)/2]+1e-20))
			if d > 9 {
				count = h
				level += pk * bin * 1.5
			}
			over += math.Min(30, math.Max(0, d-4))
		}
		return
	}
	for _, m := range []float64{50, 60} {
		for d := -0.6; d <= 0.6; d += 0.1 {
			o, l, c := score(m + d)
			if o > best.OverDB && c > 0 {
				best = Hum{Hz: math.Round((m+d)*10) / 10, Harmonics: c, LevelDB: 10 * math.Log10(l+1e-20), OverDB: o}
			}
		}
	}
	if best.OverDB < 22 || best.LevelDB < -85 {
		return Hum{LevelDB: -120}
	}
	// read the exact frequency from the peaks, higher harmonics get more votes
	var est []float64
	for h := 1; h <= best.Harmonics; h++ {
		k := int(math.Round(best.Hz * float64(h) / bin))
		for s := 0; s < 4 && psd[k+1] > psd[k]; s++ {
			k++
		}
		for s := 0; s < 4 && k > 1 && psd[k-1] > psd[k]; s++ {
			k--
		}
		x, y, z := math.Log(psd[k-1]+1e-20), math.Log(psd[k]+1e-20), math.Log(psd[k+1]+1e-20)
		if d := x - 2*y + z; d < -0.5 {
			e := (float64(k) + 0.5*(x-z)/d) * bin / float64(h)
			for i := 0; i < h; i++ {
				est = append(est, e)
			}
		}
	}
	sort.Float64s(est)
	if len(est) > 0 && math.Abs(est[len(est)/2]-best.Hz) < 0.7 {
		best.Hz = math.Round(est[len(est)/2]*100) / 100
	}
	return best
}

// ClipRun is a stretch of samples flattened at the ceiling.
type ClipRun struct{ From, To int }

// FindClipping returns the level at which a channel was clipped (0 = clean) and
// the flattened stretches. Clipping shows as samples piled up on one value,
// where a clean peak spreads them out.
func FindClipping(x []float32) (float64, []ClipRun) {
	var top, bottom float64
	for _, v := range x {
		top, bottom = math.Max(top, float64(v)), math.Max(bottom, -float64(v))
	}
	level := func(pk, sign float64) float64 {
		if pk < 0.05 {
			return 0
		}
		at, near := 0, 0
		for _, v := range x {
			a := float64(v) * sign
			if a > pk*0.94 {
				near++
				if a > pk*0.9985 {
					at++
				}
			}
		}
		if at < 10 || at*2 < near {
			return 0
		}
		return pk * 0.998
	}
	hi, lo := level(top, 1), level(bottom, -1)
	if hi == 0 && lo == 0 {
		return 0, nil
	}
	var runs []ClipRun
	for i := 0; i < len(x); i++ {
		sign, lim := 1.0, hi
		if x[i] < 0 {
			sign, lim = -1, lo
		}
		if lim == 0 || float64(x[i])*sign < lim {
			continue
		}
		j := i + 1
		for j < len(x) && float64(x[j])*sign >= lim {
			j++
		}
		runs = append(runs, ClipRun{i, j})
		i = j
	}
	return math.Max(hi, lo), runs
}

// Declip rebuilds clipped peaks. It returns the number of peaks and the new
// peak level of the whole buffer.
func Declip(ctx context.Context, b *audio.Buffer, progress func(float64)) (*audio.Buffer, int, float64, error) {
	out := &audio.Buffer{SampleRate: b.SampleRate}
	fixed, peak := 0, 0.0
	for c, ch := range b.Channels {
		y := append([]float32{}, ch...)
		lim, runs := FindClipping(ch)
		lim *= 0.98 // the two polarities may differ a little
		if lim > 0 {
			ar := NewAR(4096, 400)
			for i := 0; i < len(runs); {
				if ctx.Err() != nil {
					return nil, 0, 0, ctx.Err()
				}
				// work on groups of runs that share one block
				j := i
				for j < len(runs) && runs[j].To-runs[i].From < 1200 {
					j++
				}
				if j == i {
					j++
				}
				fixed += ar.declipBlock(y, runs[i:j], lim)
				i = j
				if progress != nil {
					progress((float64(c) + float64(i)/float64(len(runs))) / float64(len(b.Channels)))
				}
			}
		}
		for _, v := range y {
			peak = math.Max(peak, math.Abs(float64(v)))
		}
		out.Channels = append(out.Channels, y)
	}
	return out, fixed, peak, nil
}

func (m *AR) declipBlock(y []float32, runs []ClipRun, lim float64) int {
	from, to := runs[0].From, runs[len(runs)-1].To
	a, b := max(0, from-1024), min(len(y), to+1024)
	if b-a > m.n || b-a < 8*Order {
		return 0
	}
	x := make([]float64, b-a)
	for i := range x {
		x[i] = float64(y[a+i])
	}
	done := 0
	for it := 0; it < 5; it++ {
		if !m.fit(x) {
			return 0
		}
		done = 0
		for _, r := range runs {
			p, q := r.From-a, r.To-a
			sign := 1.0
			if y[r.From] < 0 {
				sign = -1
			}
			keep := append([]float64{}, x[p:q]...)
			if !m.fill(x, p, q) {
				continue
			}
			ok := true
			for k := p; k < q; k++ {
				v := x[k] * sign
				if !(v < 6*lim) {
					ok = false
				}
				if v < lim {
					x[k] = lim * sign // the truth was at least this loud
				}
			}
			if !ok {
				copy(x[p:q], keep)
				continue
			}
			done++
		}
	}
	for _, r := range runs {
		for k := r.From; k < r.To; k++ {
			y[k] = float32(x[k-a])
		}
	}
	return done
}

// CountClicks estimates clicks per second without changing anything.
func CountClicks(b *audio.Buffer) (count int, perSec float64) {
	const n = 2048
	ar := NewAR(n, 128)
	x := make([]float64, n)
	m := b.Mono()
	// at most a minute of listening, spread over the file
	blocks := max(1, len(m)/(n/2))
	step := max(1, blocks/3000)
	seen := 0
	for k := 0; k < blocks; k += step {
		s := k * n / 2
		clear(x)
		for i := range x {
			if s+i < len(m) {
				x[i] = float64(m[s+i])
			}
		}
		count += ar.Clicks(x, n/4, n*3/4, ClickOptions{Threshold: 14, MaxLen: 80, Passes: 1})
		seen++
	}
	sec := float64(seen) * n / 2 / float64(b.SampleRate)
	return count * step, float64(count) / math.Max(0.1, sec)
}

// Levels describes speech and background level.
type Levels struct {
	VoiceDB, NoiseDB float64
}

// Measure finds the loud (95th percentile) and quiet (5th) levels over time.
func Measure(b *audio.Buffer) Levels {
	m := b.Mono()
	n := max(1, b.SampleRate/25)
	var db []float64
	for s := 0; s+n <= len(m); s += n {
		e := 0.0
		for _, v := range m[s : s+n] {
			e += float64(v) * float64(v)
		}
		if e > 0 {
			db = append(db, 10*math.Log10(e/float64(n)))
		}
	}
	if len(db) == 0 {
		return Levels{-120, -120}
	}
	sort.Float64s(db)
	return Levels{db[int(float64(len(db)-1)*0.95)], db[int(float64(len(db)-1)*0.05)]}
}
