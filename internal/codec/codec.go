// Package codec writes and reads audio files: WAV, AIFF, FLAC, MP3, Ogg Opus
// and Ogg Vorbis. Importing it also registers its decoders with
// audio.DecodeFile.
package codec

import (
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/apv022/noisemachine/internal/codec/lame"
	"github.com/apv022/noisemachine/internal/codec/opus"
	"github.com/apv022/noisemachine/internal/codec/vorbis"
)

// Options choose a file format and its quality.
type Options struct {
	Comments []string `json:"-"`
	Picture  []byte   `json:"-"`
	ID3      []byte   `json:"-"`
	Format   string   `json:"format"`            // wav, aiff, flac, mp3, opus, ogg
	Bits     int      `json:"bits,omitempty"`    // 16, 24, or 32 = float (wav, aiff, flac)
	Dither   string   `json:"dither,omitempty"`  // see Dithers
	Mode     string   `json:"mode,omitempty"`    // cbr, vbr, abr (mp3, opus); vbr, abr (ogg)
	Bitrate  int      `json:"bitrate,omitempty"` // kbit/s
	Quality  float64  `json:"quality,omitempty"` // mp3 V0 best to V9; ogg -1 to 10 best
	Level    int      `json:"level,omitempty"`   // flac effort 0 to 8

	Seed   uint64  `json:"-"`
	Frames int64   `json:"-"` // total frames when known
	Chunks []Chunk `json:"-"` // extra WAV chunks placed before the audio
}

// Encoder writes one file. Close finishes the file but not the writer below it.
type Encoder interface {
	Write(ch [][]float32) error // planar, any length
	Close() error
	Clipped() int // samples above full scale in integer formats
}

// Format describes a file type this build can write.
type Format struct {
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	Ext      string   `json:"ext"`
	Lossless bool     `json:"lossless"`
	Bits     []int    `json:"bits,omitempty"`
	Rates    []int    `json:"rates,omitempty"` // empty = any
	Modes    []string `json:"modes,omitempty"`
	Bitrates []int    `json:"bitrates,omitempty"`
	Quality  string   `json:"quality,omitempty"`
	Channels int      `json:"maxChannels"`
	Encoder  string   `json:"encoder"`
	Default  Options  `json:"default"`
}

var mp3Rates = []int{8000, 11025, 12000, 16000, 22050, 24000, 32000, 44100, 48000}
var mp3Bitrates = []int{32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}

// Formats lists everything NewEncoder accepts.
func Formats() []Format {
	return []Format{
		{Name: "wav", Label: "WAV", Ext: ".wav", Lossless: true, Bits: []int{16, 24, 32}, Channels: 8, Encoder: "Noise Machine", Default: Options{Format: "wav", Bits: 24}},
		{Name: "aiff", Label: "AIFF", Ext: ".aiff", Lossless: true, Bits: []int{16, 24, 32}, Channels: 8, Encoder: "Noise Machine", Default: Options{Format: "aiff", Bits: 24}},
		{Name: "flac", Label: "FLAC", Ext: ".flac", Lossless: true, Bits: []int{16, 24}, Channels: 8, Quality: "effort 0 (fastest) to 8 (smallest), same sound", Encoder: "Noise Machine", Default: Options{Format: "flac", Bits: 24, Level: 5}},
		{Name: "mp3", Label: "MP3", Ext: ".mp3", Rates: mp3Rates, Modes: []string{"vbr", "cbr", "abr"}, Bitrates: mp3Bitrates, Channels: 2, Quality: "V0 (best) to V9 (smallest) for vbr", Encoder: "LAME " + lame.Version(), Default: Options{Format: "mp3", Mode: "cbr", Bitrate: 320}},
		{Name: "opus", Label: "Ogg Opus", Ext: ".opus", Rates: []int{48000}, Modes: []string{"vbr", "cvbr", "cbr"}, Bitrates: []int{32, 48, 64, 96, 128, 160, 192, 256, 320, 450, 510}, Channels: 2, Encoder: opus.Version(), Default: Options{Format: "opus", Mode: "vbr", Bitrate: 160}},
		{Name: "ogg", Label: "Ogg Vorbis", Ext: ".ogg", Modes: []string{"vbr", "abr"}, Bitrates: []int{64, 96, 128, 160, 192, 256, 320, 450}, Channels: 2, Quality: "-1 (smallest) to 10 (best) for vbr", Encoder: vorbis.Version(), Default: Options{Format: "ogg", Mode: "vbr", Quality: 7}},
	}
}

// FormatByName finds a format by name or file extension.
func FormatByName(name string) (Format, bool) {
	n := strings.ToLower(strings.TrimPrefix(name, "."))
	switch n {
	case "wave":
		n = "wav"
	case "aif":
		n = "aiff"
	case "vorbis", "oga":
		n = "ogg"
	}
	for _, f := range Formats() {
		if f.Name == n {
			return f, true
		}
	}
	return Format{}, false
}

// EncodeRate returns the rate the format will use for audio at rate.
func EncodeRate(format string, rate int) int {
	switch format {
	case "opus":
		return opus.Rate
	case "ogg":
		return max(8000, min(192000, rate))
	case "mp3":
		best := mp3Rates[0]
		for _, r := range mp3Rates {
			if r <= rate {
				best = r
			}
		}
		// Stay in the same family so 88.2 and 176.4 kHz become 44.1.
		if rate > 48000 && rate%11025 == 0 {
			best = 44100
		}
		return best
	}
	return rate
}

// Check fills defaults and validates the options.
func (o Options) Check() (Options, error) {
	f, ok := FormatByName(o.Format)
	if !ok {
		var names []string
		for _, x := range Formats() {
			names = append(names, x.Name)
		}
		return o, fmt.Errorf("unknown format %q (use %s)", o.Format, strings.Join(names, ", "))
	}
	o.Format = f.Name
	if f.Lossless {
		if o.Bits == 0 {
			o.Bits = f.Default.Bits
		}
		good := false
		for _, b := range f.Bits {
			good = good || b == o.Bits
		}
		if !good {
			return o, fmt.Errorf("%s cannot be %d-bit", f.Label, o.Bits)
		}
		if o.Level < 0 || o.Level > 8 {
			return o, fmt.Errorf("FLAC level must be 0 to 8")
		}
		if o.Dither == "" {
			o.Dither = "tpdf"
		}
		known := false
		for _, d := range Dithers {
			known = known || d == o.Dither
		}
		if !known {
			return o, fmt.Errorf("unknown dither %q (use %s)", o.Dither, strings.Join(Dithers, ", "))
		}
		if o.Bits == 32 {
			o.Dither = "none"
		}
		return o, nil
	}
	if o.Mode == "" {
		if o.Bitrate > 0 && f.Name == "mp3" {
			o.Mode = "cbr"
		} else if o.Bitrate > 0 && f.Name == "ogg" {
			o.Mode = "abr"
		} else {
			o.Mode = f.Default.Mode
		}
	}
	good := false
	for _, m := range f.Modes {
		good = good || m == o.Mode
	}
	if !good {
		return o, fmt.Errorf("%s has no %q mode (use %s)", f.Label, o.Mode, strings.Join(f.Modes, ", "))
	}
	if o.Bitrate == 0 && (f.Name == "opus" || o.Mode != "vbr") {
		o.Bitrate = f.Default.Bitrate
		if o.Bitrate == 0 {
			o.Bitrate = 192
		}
	}
	if math.IsNaN(o.Quality) {
		o.Quality = 0
	}
	switch f.Name {
	case "mp3":
		if o.Mode == "vbr" && (o.Quality < 0 || o.Quality > 9.999) {
			return o, fmt.Errorf("MP3 VBR quality must be 0 to 9")
		}
		if o.Mode == "cbr" {
			ok := false
			for _, b := range mp3Bitrates {
				ok = ok || b == o.Bitrate
			}
			if !ok {
				return o, fmt.Errorf("MP3 has no %d kbit/s rate", o.Bitrate)
			}
		} else if o.Mode == "abr" && (o.Bitrate < 32 || o.Bitrate > 310) {
			return o, fmt.Errorf("MP3 average bitrate must be 32 to 310")
		}
	case "opus":
		if o.Bitrate < 6 || o.Bitrate > 510 {
			return o, fmt.Errorf("Opus bitrate must be 6 to 510")
		}
	case "ogg":
		if o.Mode == "vbr" && (o.Quality < -1 || o.Quality > 10) {
			return o, fmt.Errorf("Vorbis quality must be -1 to 10")
		}
		if o.Mode == "abr" && (o.Bitrate < 32 || o.Bitrate > 500) {
			return o, fmt.Errorf("Vorbis bitrate must be 32 to 500")
		}
	}
	return o, nil
}

// Describe names the settings in a few words, such as "FLAC 24-bit".
func (o Options) Describe() string {
	f, _ := FormatByName(o.Format)
	switch {
	case o.Bits == 32:
		return f.Label + " 32-bit float"
	case f.Lossless:
		return fmt.Sprintf("%s %d-bit", f.Label, o.Bits)
	case f.Name == "mp3" && o.Mode == "vbr":
		return fmt.Sprintf("MP3 V%g", o.Quality)
	case f.Name == "ogg" && o.Mode == "vbr":
		return fmt.Sprintf("Ogg Vorbis q%g", o.Quality)
	}
	return fmt.Sprintf("%s %d kbit/s %s", f.Label, o.Bitrate, strings.ToUpper(o.Mode))
}

// NewEncoder starts writing a file at w's current position. The rate must be
// one that EncodeRate returns unchanged.
func NewEncoder(w io.WriteSeeker, rate, channels int, o Options) (Encoder, error) {
	o, err := o.Check()
	if err != nil {
		return nil, err
	}
	f, _ := FormatByName(o.Format)
	if channels < 1 || channels > f.Channels {
		return nil, fmt.Errorf("%s cannot hold %d channels", f.Label, channels)
	}
	if rate < 4000 || rate > 384000 || EncodeRate(o.Format, rate) != rate {
		return nil, fmt.Errorf("%s cannot use a sample rate of %d Hz", f.Label, rate)
	}
	switch o.Format {
	case "wav":
		return newWAV(w, rate, channels, o)
	case "aiff":
		return newAIFF(w, rate, channels, o)
	case "flac":
		return newFLAC(w, rate, channels, o)
	case "mp3":
		return newMP3(w, rate, channels, o)
	case "opus":
		return newOpus(w, channels, o)
	}
	return newVorbis(w, rate, channels, o)
}
