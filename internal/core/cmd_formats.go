package core

import (
	"context"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/codec"
)

func init() {
	Register(&Command{Name: "render.formats", UI: []string{"export:formats"}, Summary: "List built-in audio encoders, rates and quality settings", Example: "noisemachine render formats", Run: func(c *Ctx) (any, error) { return codec.Formats(), nil }})
}

func encoders(c *Ctx, bits int) ([]codec.Options, error) {
	meta, err := projectMetadata(c)
	if err != nil {
		return nil, Errf("invalid", "%v", err)
	}
	var opts []codec.Options
	seen := map[string]bool{}
	for _, name := range strings.Split(c.Args.String("formats"), ",") {
		f, ok := codec.FormatByName(strings.TrimSpace(name))
		if !ok || seen[f.Name] {
			return nil, Errf("invalid", "choose distinct formats from wav,aiff,flac,mp3,opus,ogg")
		}
		seen[f.Name] = true
		o := f.Default
		if f.Lossless {
			o.Bits = bits
			if bits == 32 && f.Name == "flac" {
				return nil, Errf("invalid", "FLAC supports 16 or 24 bits")
			}
			o.Dither = c.Args.String("dither")
			if bits == 32 {
				o.Dither = "none"
			}
		}
		if f.Name == "mp3" && c.Args.Has("mp3Quality") {
			if c.Args.Has("mp3Kbps") {
				return nil, Errf("invalid", "choose MP3 bitrate or VBR quality")
			}
			o.Mode, o.Bitrate, o.Quality = "vbr", 0, c.Args.Float("mp3Quality")
		}
		if f.Name == "mp3" && c.Args.Has("mp3Kbps") {
			o.Bitrate = c.Args.Int("mp3Kbps")
		}
		if f.Name == "opus" && c.Args.Has("opusKbps") {
			o.Bitrate = c.Args.Int("opusKbps")
		}
		if f.Name == "ogg" && c.Args.Has("vorbisQuality") {
			o.Quality = c.Args.Float("vorbisQuality")
		}
		checked, err := o.Check()
		if err != nil {
			return nil, Errf("invalid", "%s: %v", name, err)
		}
		if c.P.Tags != nil {
			switch f.Name {
			case "mp3":
				checked.ID3 = meta.ID3()
			case "wav":
				checked.Chunks = []codec.Chunk{{ID: "LIST", Data: meta.INFO()}, {ID: "id3 ", Data: meta.ID3()}}
			case "aiff":
				checked.Chunks = []codec.Chunk{{ID: "ID3 ", Data: meta.ID3()}}
			case "flac":
				checked.Comments = meta.Comments(false)
				checked.Picture = meta.Picture
			case "ogg", "opus":
				checked.Comments = meta.Comments(true)
			}
		}
		opts = append(opts, checked)
	}
	return opts, nil
}

func encodeFile(ctx context.Context, path string, b *audio.Buffer, o codec.Options) (err error) {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	}()
	o.Frames = int64(b.Frames())
	enc, err := codec.NewEncoder(f, b.SampleRate, len(b.Channels), o)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := enc.Close(); err == nil {
			err = closeErr
		}
	}()
	block := make([][]float32, len(b.Channels))
	for i := 0; i < b.Frames(); i += 8192 {
		if err := ctx.Err(); err != nil {
			return err
		}
		for j, ch := range b.Channels {
			block[j] = ch[i:min(i+8192, len(ch))]
		}
		if err := enc.Write(block); err != nil {
			return err
		}
	}
	return nil
}

// normalizeMix iterates from the original signal. Limiting the result
// of a prior attempt would compound the gain reduction.
func normalizeMix(ctx context.Context, b *audio.Buffer, target, ceiling float64) (*audio.Buffer, error) {
	stats := audio.Analyze(b)
	if stats.LUFS <= -70 || b.Duration() < .4 {
		return nil, fmt.Errorf("loudness needs at least 400 ms of audible signal")
	}
	gain := target - stats.LUFS
	for attempt := 0; attempt < 7; attempt++ {
		lim := audio.NewPeakLimiter(b.SampleRate, len(b.Channels), ceiling-.08, 100)
		out := audio.NewBuffer(b.SampleRate, len(b.Channels), b.Frames())
		scale := float32(math.Pow(10, gain/20))
		pos := 0
		write := func(block [][]float32) {
			for j, ch := range block {
				copy(out.Channels[j][pos:], ch)
			}
			pos += len(block[0])
		}
		in := audio.NewBuffer(b.SampleRate, len(b.Channels), 4096)
		for i := 0; i < b.Frames(); i += 4096 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			for j, ch := range b.Channels {
				in.Channels[j] = in.Channels[j][:min(4096, len(ch)-i)]
				for k := range in.Channels[j] {
					in.Channels[j][k] = ch[i+k] * scale
				}
			}
			write(lim.Process(in.Channels))
		}
		write(lim.Flush())
		if pos != b.Frames() {
			return nil, fmt.Errorf("limiter changed the frame count")
		}
		measured := audio.Analyze(out)
		delta := target - measured.LUFS
		if measured.TruePeakDBFS > ceiling {
			ceiling -= measured.TruePeakDBFS - ceiling + .05
		} else if math.Abs(delta) < .15 {
			return out, nil
		}
		gain += delta
	}
	return nil, fmt.Errorf("cannot reach %.1f LUFS within the peak ceiling", target)
}

func exportVersions(c *Ctx, opts []codec.Options, path string, b *audio.Buffer, kind, id string, relF func(string) string) ([]fileStat, error) {
	var files []fileStat
	keepWAV := false
	for _, o := range opts {
		f, _ := codec.FormatByName(o.Format)
		dest := strings.TrimSuffix(path, ".wav") + f.Ext
		keepWAV = keepWAV || dest == path
		rate := codec.EncodeRate(o.Format, b.SampleRate)
		src := audio.Resample(b, rate)
		if err := encodeFile(c.Context, dest, src, o); err != nil {
			return nil, err
		}
		data, err := os.ReadFile(dest)
		if err != nil {
			return nil, err
		}
		decoded, _, err := audio.DecodeNative(data, dest, audio.DefaultLimits)
		if err != nil {
			return nil, fmt.Errorf("verify %s: %w", f.Name, err)
		}
		stats := audio.Analyze(decoded)
		if kind == "mix" && c.Args.Has("lufs") && (math.Abs(stats.LUFS-c.Args.Float("lufs")) > .3 || stats.TruePeakDBFS > c.Args.Float("ceiling")) {
			c.Warn("%s measured %.2f LUFS and %.2f dBTP after encoding, outside target", o.Format, stats.LUFS, stats.TruePeakDBFS)
		}
		files = append(files, fileStat{Kind: kind, Track: id, Path: relF(dest), Stats: stats, Rate: rate})
	}
	if !keepWAV {
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	return files, nil
}
