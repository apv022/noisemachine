package audio

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// MaxFileBytes bounds one audio file read for import (1 GiB).
const MaxFileBytes = 1 << 30

// FileFormat is a decoder for one kind of file.
type FileFormat struct {
	Name   string
	Exts   []string
	Sniff  func(head []byte) bool // looks at the start of the file
	Decode func(data []byte, name string, lim Limits) (*Buffer, Info, error)
}

var fileFormats = []FileFormat{{Name: "WAV", Exts: []string{".wav", ".wave", ".bwf", ".rf64"},
	Sniff: func(h []byte) bool {
		return len(h) >= 12 && string(h[8:12]) == "WAVE" && (string(h[:4]) == "RIFF" || string(h[:4]) == "RF64" || string(h[:4]) == "BW64")
	},
	Decode: func(data []byte, _ string, lim Limits) (*Buffer, Info, error) {
		return DecodeWAV(bytes.NewReader(data), lim)
	}}}

// Fallback decodes what no registered format recognises, or nil.
var Fallback func(data []byte, name string, lim Limits) (*Buffer, Info, error)

// RegisterFormat adds a decoder. internal/codec registers the compressed ones.
func RegisterFormat(f FileFormat) { fileFormats = append(fileFormats, f) }

// FileExts lists the extensions of the registered decoders.
func FileExts() []string {
	var out []string
	for _, f := range fileFormats {
		out = append(out, f.Exts...)
	}
	return out
}

// Decode reads an audio file held in memory. The content decides the format,
// not the name.
func Decode(data []byte, name string, lim Limits) (*Buffer, Info, error) {
	return decodeFileData(data, name, lim, true)
}

// DecodeNative uses only in-process decoders. Project assets and browser
// uploads never trigger an external process, even on malformed input.
func DecodeNative(data []byte, name string, lim Limits) (*Buffer, Info, error) {
	return decodeFileData(data, name, lim, false)
}

func decodeFileData(data []byte, name string, lim Limits, external bool) (*Buffer, Info, error) {
	var first error
	for _, f := range fileFormats {
		if !f.Sniff(data[:min(len(data), 1<<16)]) {
			continue
		}
		b, info, err := f.Decode(data, name, lim)
		if err == nil {
			if b.Frames() == 0 {
				return nil, info, fmt.Errorf("the %s file contains no audio", f.Name)
			}
			return b, info, nil
		}
		if first == nil {
			first = err
		}
	}
	if external && Fallback != nil {
		b, info, err := Fallback(data, name, lim)
		if err == nil && b.Frames() > 0 {
			return b, info, nil
		}
		if first == nil {
			first = err
		}
	}
	if first == nil {
		first = errors.New("not an audio file this app can read")
	}
	return nil, Info{}, first
}

// DecodeFile reads an audio file. name is only used for error messages and
// hints.
func DecodeFile(r io.Reader, name string) (*Buffer, Info, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxFileBytes+1))
	if err != nil {
		return nil, Info{}, err
	}
	if len(data) > MaxFileBytes {
		return nil, Info{}, fmt.Errorf("%s is larger than %d MB", name, MaxFileBytes>>20)
	}
	return Decode(data, name, DefaultLimits)
}

// DecodePath opens and reads an audio file.
func DecodePath(path string) (*Buffer, Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, Info{}, err
	}
	defer f.Close()
	return DecodeFile(f, strings.ToLower(filepath.Base(path)))
}
