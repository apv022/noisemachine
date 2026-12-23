package core

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/model"
)

// A preset supplies a complete starting point. Explicit arguments override it.
type renderPreset struct {
	Name    string  `json:"name"`
	Formats string  `json:"formats"`
	Rate    int     `json:"rate"`
	Bits    int     `json:"bits"`
	LUFS    float64 `json:"lufs,omitempty"`
	Ceiling float64 `json:"ceiling,omitempty"`
}

var exportPresets = []renderPreset{
	{"streaming", "wav,flac", 48000, 24, -14, -1},
	{"archive", "flac", 48000, 24, 0, 0},
	{"review", "mp3", 44100, 16, -16, -2},
	{"cd", "wav", 44100, 16, 0, 0},
}

func init() {
	Register(&Command{Name: "render.presets", Summary: "List built-in export settings", UI: []string{"export:presets"}, Example: "noisemachine render presets", Run: func(c *Ctx) (any, error) { return exportPresets, nil }})
}

func exportSettings(a Args, p *model.Project) error {
	if name := a.String("preset"); name != "" {
		found := false
		for _, x := range exportPresets {
			if x.Name != name {
				continue
			}
			found = true
			if !a.Has("formats") {
				a["formats"] = x.Formats
			}
			if !a.Has("bits") {
				a["bits"] = float64(x.Bits)
			}
			if a.Int("rate") == 0 {
				a["rate"] = float64(x.Rate)
			}
			if x.LUFS != 0 {
				if !a.Has("lufs") {
					a["lufs"] = x.LUFS
				}
				if !a.Has("ceiling") {
					a["ceiling"] = x.Ceiling
				}
			}
		}
		if !found {
			return Errf("invalid", "unknown preset %s, see render presets", name)
		}
	}
	if !a.Has("formats") {
		a["formats"] = "wav"
	}
	if !a.Has("bits") {
		a["bits"] = 24.0
	}
	if !a.Has("ceiling") {
		a["ceiling"] = -1.0
	}
	if !a.Has("section") && !a.Has("marker") {
		return nil
	}
	if a.Has("start") || a.Has("end") || a.Bool("loop") || a.Has("section") && a.Has("marker") {
		return Errf("invalid", "choose one range: start/end, loop, section or marker")
	}
	if a.Has("section") {
		for _, s := range p.Sections {
			if s.ID == a.String("section") {
				a["start"], a["end"] = s.Start, s.Start+s.Length
				return nil
			}
		}
		return Errf("not_found", "unknown section %s", a.String("section"))
	}
	for _, m := range p.Markers {
		if m.ID != a.String("marker") {
			continue
		}
		end := p.SongEnd()
		for _, next := range p.Markers {
			if next.Beat > m.Beat && next.Beat < end {
				end = next.Beat
			}
		}
		if end <= m.Beat {
			return Errf("invalid", "no music after this marker")
		}
		a["start"], a["end"] = m.Beat, end
		return nil
	}
	return Errf("not_found", "unknown marker %s", a.String("marker"))
}

type bounds struct{ first, end, head, tail, in, out int }

func exportBounds(b *audio.Buffer, a Args) (bounds, error) {
	frames := func(k string) int { return int(math.Round(a.Float(k) * float64(b.SampleRate))) }
	w := bounds{0, b.Frames(), frames("padStart"), frames("padEnd"), frames("fadeIn"), frames("fadeOut")}
	if a.Has("trimDb") {
		threshold := math.Pow(10, a.Float("trimDb")/20)
		w.first, w.end = b.Frames(), 0
		for _, ch := range b.Channels {
			for i, x := range ch {
				if math.Abs(float64(x)) > threshold {
					w.first = min(w.first, i)
					w.end = max(w.end, i+1)
				}
			}
		}
		if w.end <= w.first {
			return w, Errf("invalid", "the mix is below the silence threshold")
		}
	}
	return w, nil
}

// Use the same frame boundaries and fades for every stem, even a silent one.
func (w bounds) apply(b *audio.Buffer) *audio.Buffer {
	if w.first == 0 && w.end == b.Frames() && w.head+w.tail+w.in+w.out == 0 {
		return b
	}
	n := w.end - w.first
	out := audio.NewBuffer(b.SampleRate, len(b.Channels), n+w.head+w.tail)
	for j, ch := range b.Channels {
		for i, x := range ch[w.first:w.end] {
			gain := 1.
			if w.in > 0 {
				gain *= min(1., float64(i)/float64(w.in))
			}
			if w.out > 0 {
				gain *= min(1., float64(n-1-i)/float64(w.out))
			}
			out.Channels[j][w.head+i] = x * float32(gain)
		}
	}
	return out
}

func checksums(dir string) error {
	var buf strings.Builder
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		hash := sha256.New()
		if _, err = io.Copy(hash, f); err != nil {
			return err
		}
		fmt.Fprintf(&buf, "%s  %s\n", hex.EncodeToString(hash.Sum(nil)), filepath.ToSlash(name))
		return nil
	})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(buf.String()), 0644)
}
