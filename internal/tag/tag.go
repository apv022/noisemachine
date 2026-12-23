// Package tag serializes project metadata for new audio files.
package tag

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"sort"
	"strconv"
	"strings"

	"github.com/apv022/noisemachine/internal/model"
)

type Field struct{ Key, ID, RIFF, Value string }
type Metadata struct {
	Fields         []Field
	Picture, Image []byte
	MIME           string
}

func Build(p *model.Project, cover []byte) (Metadata, error) {
	var m Metadata
	t := p.Tags
	if t == nil {
		return m, nil
	}
	add := func(key, id, riff, value string) {
		if value != "" {
			m.Fields = append(m.Fields, Field{key, id, riff, value})
		}
	}
	add("TITLE", "TIT2", "INAM", t.Title)
	add("ARTIST", "TPE1", "IART", t.Artist)
	add("ALBUM", "TALB", "IPRD", t.Album)
	add("ALBUMARTIST", "TPE2", "", t.AlbumArtist)
	num := func(n, total int) string {
		if n <= 0 {
			return ""
		}
		v := strconv.Itoa(n)
		if total > 0 {
			v += "/" + strconv.Itoa(total)
		}
		return v
	}
	add("TRACKNUMBER", "TRCK", "ITRK", num(t.Track, t.TrackTotal))
	add("DISCNUMBER", "TPOS", "", num(t.Disc, t.DiscTotal))
	add("DATE", "TDRC", "ICRD", t.Date)
	add("GENRE", "TCON", "IGNR", t.Genre)
	add("COMPOSER", "TCOM", "IMUS", t.Composer)
	add("LYRICIST", "TEXT", "", t.Lyricist)
	add("PRODUCER", "", "", t.Producer)
	add("PUBLISHER", "TPUB", "", t.Publisher)
	add("COPYRIGHT", "TCOP", "ICOP", t.Copyright)
	add("ISRC", "TSRC", "", t.ISRC)
	add("BARCODE", "", "", t.Barcode)
	add("LANGUAGE", "TLAN", "ILNG", t.Language)
	add("MOOD", "TMOO", "", t.Mood)
	add("COMMENT", "COMM", "ICMT", t.Comment)
	add("WEBSITE", "", "", t.Website)
	if t.Explicit {
		add("EXPLICIT", "", "", "1")
	}
	if t.Compilation {
		add("COMPILATION", "TCMP", "", "1")
	}
	add("BPM", "TBPM", "", strconv.FormatFloat(p.Tempo, 'f', -1, 64))
	key := []string{"C", "C#", "D", "Eb", "E", "F", "F#", "G", "Ab", "A", "Bb", "B"}[p.KeyRoot]
	if p.Scale == "minor" {
		key += "m"
	}
	if p.Scale == "major" || p.Scale == "minor" {
		add("INITIALKEY", "TKEY", "", key)
	}
	add("LYRICS", "USLT", "", p.Lyrics)
	keys := make([]string, 0, len(t.Extra))
	for k := range t.Extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		add(k, "", "", t.Extra[k])
	}
	size := 0
	for _, f := range m.Fields {
		size += len(f.Key) + len(f.Value)
		if strings.ContainsRune(f.Value, 0) || strings.ContainsAny(f.Key, "=\x00") || size > 1<<20 {
			return m, fmt.Errorf("invalid or oversized metadata")
		}
	}
	if len(cover) != 0 {
		if len(cover) > 4<<20 {
			return m, fmt.Errorf("cover exceeds 4 MiB")
		}
		cfg, kind, err := image.DecodeConfig(bytes.NewReader(cover))
		if err != nil || (kind != "jpeg" && kind != "png") || cfg.Width > 8192 || cfg.Height > 8192 {
			return m, fmt.Errorf("choose a PNG or JPEG cover up to 8192 pixels per side")
		}
		m.Image, m.MIME = cover, "image/"+kind
		put := func(i int) { m.Picture = binary.BigEndian.AppendUint32(m.Picture, uint32(i)) }
		put(3)
		put(len(m.MIME))
		m.Picture = append(m.Picture, m.MIME...)
		put(0)
		put(cfg.Width)
		put(cfg.Height)
		put(24)
		put(0)
		put(len(cover))
		m.Picture = append(m.Picture, cover...)
	}
	return m, nil
}

func (m Metadata) Comments(picture bool) []string {
	var v []string
	for _, f := range m.Fields {
		v = append(v, f.Key+"="+f.Value)
	}
	if picture && len(m.Picture) > 0 {
		v = append(v, "METADATA_BLOCK_PICTURE="+base64.StdEncoding.EncodeToString(m.Picture))
	}
	return v
}

func syncSize(n int) []byte {
	return []byte{byte(n>>21) & 127, byte(n>>14) & 127, byte(n>>7) & 127, byte(n) & 127}
}

// ID3 writes v2.4 with UTF-8 text and synchsafe frame sizes.
func (m Metadata) ID3() []byte {
	var body []byte
	frame := func(id string, data []byte) {
		body = append(body, id...)
		body = append(body, syncSize(len(data))...)
		body = append(body, 0, 0)
		body = append(body, data...)
	}
	for _, f := range m.Fields {
		id := f.ID
		data := []byte{3}
		switch id {
		case "":
			id = "TXXX"
			data = append(data, f.Key...)
			data = append(data, 0)
		case "COMM", "USLT":
			data = append(data, 'e', 'n', 'g', 0)
		}
		frame(id, append(data, f.Value...))
	}
	if len(m.Image) > 0 {
		d := append([]byte{3}, m.MIME...)
		d = append(d, 0, 3, 0)
		frame("APIC", append(d, m.Image...))
	}
	if len(body) == 0 {
		return nil
	}
	return append(append([]byte{'I', 'D', '3', 4, 0, 0}, syncSize(len(body))...), body...)
}

func (m Metadata) INFO() []byte {
	data := []byte("INFO")
	for _, f := range m.Fields {
		if f.RIFF == "" {
			continue
		}
		data = append(data, f.RIFF...)
		data = binary.LittleEndian.AppendUint32(data, uint32(len(f.Value)+1))
		data = append(data, f.Value...)
		data = append(data, 0)
		if len(data)%2 != 0 {
			data = append(data, 0)
		}
	}
	return data
}
