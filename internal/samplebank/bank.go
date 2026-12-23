// Package samplebank reads self-contained sample maps without extracting files.
package samplebank

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"fmt"
	"github.com/apv022/noisemachine/internal/model"
	"io"
	"io/fs"
	"maps"
	"path"
	"strconv"
	"strings"
)

const MaxBytes = 128 << 20

type Bank struct {
	Name    string
	Files   map[string][]byte
	Zones   []*model.Zone // Asset is a bank-relative key until imported
	License string
}

func clean(name string) string { return path.Clean(strings.ReplaceAll(name, "\\", "/")) }

func Parse(data []byte) (*Bank, error) {
	if len(data) > MaxBytes {
		return nil, fmt.Errorf("bank exceeds 128 MiB")
	}
	if bytes.HasPrefix(data, []byte("RIFF")) {
		return soundfont(data)
	}
	b := &Bank{Files: map[string][]byte{}}
	left := int64(MaxBytes)
	var manifest string
	add := func(name string, r io.Reader) error {
		name = clean(name)
		if !fs.ValidPath(name) || len(name) > 1024 || len(b.Files) >= 2048 || b.Files[name] != nil {
			return fmt.Errorf("invalid bank entry %q", name)
		}
		v, err := io.ReadAll(io.LimitReader(r, left+1))
		if err != nil {
			return err
		}
		left -= int64(len(v))
		if left < 0 {
			return fmt.Errorf("expanded bank exceeds 128 MiB")
		}
		if strings.HasSuffix(strings.ToLower(name), ".sfz") || path.Base(name) == "drumkit.xml" {
			if manifest != "" || len(v) > 1<<20 {
				return fmt.Errorf("expected one map up to 1 MiB")
			}
			manifest = name
		}
		b.Files[name] = v
		return nil
	}
	if bytes.HasPrefix(data, []byte("PK")) {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		for _, f := range z.File {
			if f.FileInfo().IsDir() {
				continue
			}
			r, err := f.Open()
			if err != nil {
				return nil, err
			}
			err = add(f.Name, r)
			r.Close()
			if err != nil {
				return nil, err
			}
		}
	} else {
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		t := tar.NewReader(io.LimitReader(gz, MaxBytes+4<<20))
		for {
			h, err := t.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if h.Typeflag == tar.TypeDir {
				continue
			}
			if h.Typeflag != tar.TypeReg {
				return nil, fmt.Errorf("expected regular sample files")
			}
			if err := add(h.Name, t); err != nil {
				return nil, err
			}
		}
	}
	if manifest == "" {
		return nil, fmt.Errorf("expected a zipped SFZ or Hydrogen drumkit")
	}
	b.Name = strings.TrimSuffix(path.Base(manifest), path.Ext(manifest))
	var err error
	if path.Base(manifest) == "drumkit.xml" {
		err = b.hydrogen(b.Files[manifest])
	} else {
		err = b.sfz(string(b.Files[manifest]))
	}
	if err != nil {
		return nil, err
	}
	if len(b.Zones) == 0 || len(b.Zones) > 1024 {
		return nil, fmt.Errorf("expected 1 to 1024 regions")
	}
	for _, z := range b.Zones {
		z.Asset = path.Join(path.Dir(manifest), clean(z.Asset))
		if len(b.Files[z.Asset]) == 0 || z.Asset == manifest {
			return nil, fmt.Errorf("missing sample %q", z.Asset)
		}
	}
	return b, nil
}

type layer struct {
	File  string  `xml:"filename"`
	Min   float64 `xml:"min"`
	Max   float64 `xml:"max"`
	Pitch float64 `xml:"pitch"`
}

func (b *Bank) hydrogen(data []byte) error {
	var kit struct {
		Name    string `xml:"name"`
		License string `xml:"license"`
		Pieces  []struct {
			File      string  `xml:"filename"`
			Key       *int    `xml:"midiOutNote"`
			Layers    []layer `xml:"layer"`
			Component []layer `xml:"instrumentComponent>layer"`
		} `xml:"instrumentList>instrument"`
	}
	if err := xml.Unmarshal(data, &kit); err != nil {
		return err
	}
	b.Name = kit.Name
	b.License = kit.License
	for i, p := range kit.Pieces {
		key := 36 + i
		if p.Key != nil && *p.Key >= 0 {
			key = *p.Key
		}
		if p.File != "" {
			p.Layers = append(p.Layers, layer{File: p.File})
		}
		for _, l := range append(p.Layers, p.Component...) {
			if l.File != "" {
				b.Zones = append(b.Zones, &model.Zone{Asset: l.File, Low: key, Root: key, High: key, VelLow: l.Min, VelHigh: l.Max, Tune: 100 * l.Pitch, OneShot: true})
			}
		}
	}
	return nil
}

// The portable subset has a single sample path per region and inherits global/group values.
func (b *Bank) sfz(text string) error {
	global := map[string]string{}
	group := map[string]string{}
	current := global
	region := false
	finish := func() error {
		if !region {
			return nil
		}
		if len(b.Zones) >= 1024 {
			return fmt.Errorf("too many regions")
		}
		z := &model.Zone{Root: 60, High: 127, Asset: current["sample"], OneShot: current["loop_mode"] == "one_shot", Trigger: current["trigger"]}
		for _, k := range []string{"key", "lokey", "hikey", "pitch_keycenter"} {
			if v, ok := current[k]; ok {
				n, err := model.ParsePitch(v)
				if err != nil {
					return err
				}
				switch k {
				case "key":
					z.Low, z.Root, z.High = n, n, n
				case "hikey":
					z.High = n
				case "lokey":
					z.Low = n
				default:
					z.Root = n
				}
			}
		}
		for k, d := range map[string]*float64{"lovel": &z.VelLow, "hivel": &z.VelHigh, "pan": &z.Pan, "tune": &z.Tune, "volume": &z.Gain, "lorand": &z.RandLow, "hirand": &z.RandHigh} {
			if v, ok := current[k]; ok {
				n, err := strconv.ParseFloat(v, 64)
				if err != nil {
					return err
				}
				*d = n
			}
		}
		z.VelLow /= 127
		z.VelHigh /= 127
		z.Pan /= 100
		for k, d := range map[string]*int{"seq_position": &z.Seq, "seq_length": &z.SeqLen} {
			if v, ok := current[k]; ok {
				n, err := strconv.Atoi(v)
				if err != nil {
					return err
				}
				*d = n
			}
		}
		b.Zones = append(b.Zones, z)
		return nil
	}
	for _, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "//")
		for _, token := range strings.Fields(line) {
			if strings.HasPrefix(token, "<") {
				if err := finish(); err != nil {
					return err
				}
				region = token == "<region>"
				switch token {
				case "<global>":
					current = global
					group = global
				case "<group>":
					group = maps.Clone(global)
					current = group
				case "<region>":
					current = maps.Clone(group)
				default:
					return fmt.Errorf("unsupported SFZ header %q", token)
				}
			} else {
				k, v, ok := strings.Cut(token, "=")
				if !ok || len(current) > 128 {
					return fmt.Errorf("invalid SFZ token %q", token)
				}
				current[k] = v
			}
		}
	}
	return finish()
}
