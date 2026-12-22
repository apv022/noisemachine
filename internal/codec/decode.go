package codec

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/codec/mp3dec"
	"github.com/apv022/noisemachine/internal/codec/ogg"
	"github.com/apv022/noisemachine/internal/codec/opus"
	"github.com/apv022/noisemachine/internal/codec/vorbis"
)

func init() {
	audio.RegisterFormat(audio.FileFormat{Name: "AIFF", Exts: []string{".aiff", ".aif", ".aifc"},
		Sniff: func(h []byte) bool {
			return len(h) >= 12 && string(h[:4]) == "FORM" && (string(h[8:12]) == "AIFF" || string(h[8:12]) == "AIFC")
		}, Decode: named(decodeAIFF)})
	audio.RegisterFormat(audio.FileFormat{Name: "FLAC", Exts: []string{".flac"},
		Sniff:  func(h []byte) bool { return bytes.HasPrefix(h[min(len(h), skipID3(h)):], []byte("fLaC")) },
		Decode: named(decodeFLAC)})
	audio.RegisterFormat(audio.FileFormat{Name: "Ogg", Exts: []string{".ogg", ".oga", ".opus"},
		Sniff: func(h []byte) bool { return bytes.HasPrefix(h, []byte("OggS")) }, Decode: named(decodeOgg)})
	audio.RegisterFormat(audio.FileFormat{Name: "MP3", Exts: []string{".mp3", ".mp2"}, Sniff: looksLikeMP3, Decode: named(decodeMP3)})
	audio.Fallback = decodeFFmpeg
}

func named(f func([]byte, audio.Limits) (*audio.Buffer, audio.Info, error)) func([]byte, string, audio.Limits) (*audio.Buffer, audio.Info, error) {
	return func(b []byte, _ string, l audio.Limits) (*audio.Buffer, audio.Info, error) { return f(b, l) }
}

func errTooLong(lim audio.Limits) error {
	return fmt.Errorf("the file is too long (limit %d frames)", lim.MaxFrames)
}

func errTooMany(ch int) error { return fmt.Errorf("unsupported channel count %d", ch) }

// skipID3 returns the size of ID3v2 tags at the start.
func skipID3(b []byte) int {
	at := 0
	for len(b) >= at+10 && string(b[at:at+3]) == "ID3" {
		n := int(b[at+6]&0x7f)<<21 | int(b[at+7]&0x7f)<<14 | int(b[at+8]&0x7f)<<7 | int(b[at+9]&0x7f)
		if b[at+5]&0x10 != 0 {
			n += 10
		}
		at += 10 + n
	}
	return at
}

func looksLikeMP3(h []byte) bool {
	if len(h) >= 3 && string(h[:3]) == "ID3" {
		return true
	}
	// A frame header followed by a second one at the right distance.
	for i := 0; i+4 < len(h) && i < 8192; i++ {
		n := mpegFrame(h[i:])
		if n == 0 {
			continue
		}
		if i+n+4 > len(h) {
			return i == 0
		}
		if m := mpegFrame(h[i+n:]); m > 0 {
			return true
		}
	}
	return false
}

// mpegFrame returns the size of the MPEG audio frame starting at b, or 0.
func mpegFrame(b []byte) int {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe0 != 0xe0 {
		return 0
	}
	ver, layer := b[1]>>3&3, b[1]>>1&3
	br, sr := int(b[2]>>4), int(b[2]>>2&3)
	if ver == 1 || layer == 0 || br == 0 || br == 15 || sr == 3 {
		return 0
	}
	rate := []int{44100, 48000, 32000}[sr]
	if ver == 2 {
		rate /= 2
	} else if ver == 0 {
		rate /= 4
	}
	v1 := ver == 3
	var kb int
	switch {
	case v1 && layer == 3:
		kb = br * 32
	case v1 && layer == 2:
		kb = []int{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384}[br]
	case v1:
		kb = []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[br]
	case layer == 3:
		kb = []int{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256}[br]
	default:
		kb = []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[br]
	}
	pad := int(b[2] >> 1 & 1)
	switch {
	case layer == 3:
		return (12000*kb/rate + pad) * 4
	case layer == 1 && !v1:
		return 72000*kb/rate + pad
	}
	return 144000*kb/rate + pad
}

func decodeMP3(data []byte, lim audio.Limits) (*audio.Buffer, audio.Info, error) {
	info := audio.Info{Container: "MP3", Format: "mp3", Lossy: true}
	d, err := mp3dec.New(data)
	if err != nil {
		return nil, info, err
	}
	defer d.Free()
	info.SampleRate, info.Channels = d.Rate, d.Channels
	if d.Rate < 4000 {
		return nil, info, errors.New("mp3: no audio frames found")
	}
	out := &audio.Buffer{SampleRate: d.Rate, Channels: make([][]float32, d.Channels)}
	pcm := make([]float32, 4096*d.Channels)
	for {
		n := d.Read(pcm)
		if n <= 0 {
			break
		}
		if err := appendInterleaved(out, pcm[:n*d.Channels], lim); err != nil {
			return nil, info, err
		}
	}
	info.Frames = out.Frames()
	return out, info, nil
}

func appendInterleaved(out *audio.Buffer, pcm []float32, lim audio.Limits) error {
	ch := len(out.Channels)
	if out.Frames()+len(pcm)/ch > lim.MaxFrames {
		return errTooLong(lim)
	}
	for c := range out.Channels {
		for i := c; i < len(pcm); i += ch {
			v := pcm[i]
			if v != v || v > 1e6 || v < -1e6 {
				v = 0
			}
			out.Channels[c] = append(out.Channels[c], v)
		}
	}
	return nil
}

func decodeOgg(data []byte, lim audio.Limits) (*audio.Buffer, audio.Info, error) {
	r := ogg.NewReader(bytes.NewReader(data))
	p, err := r.Next()
	// Use the first audio stream; skip pictures and video multiplexed with it.
	for err == nil && p.Flags&ogg.First != 0 {
		switch {
		case bytes.HasPrefix(p.Body, []byte("OpusHead")):
			return decodeOpus(r, p, lim)
		case bytes.HasPrefix(p.Body, []byte("\x01vorbis")):
			return decodeVorbis(r, p, lim)
		}
		p, err = r.Next()
	}
	return nil, audio.Info{Container: "Ogg"}, errors.New("ogg: no Vorbis or Opus audio found")
}

const maxOggPacket = 64 << 20 // comment packets may hold large pictures

func decodeOpus(r *ogg.Reader, p *ogg.Page, lim audio.Limits) (*audio.Buffer, audio.Info, error) {
	info := audio.Info{Container: "Ogg Opus", Format: "opus", Lossy: true, SampleRate: opus.Rate}
	h := p.Body
	if len(h) < 19 {
		return nil, info, errors.New("opus: bad header")
	}
	ch, skip := int(h[9]), int(binary.LittleEndian.Uint16(h[10:]))
	gain := math.Pow(10, float64(int16(binary.LittleEndian.Uint16(h[16:])))/256/20)
	streams, coupled, mapping := 1, ch-1, []byte{0, 1}
	if h[18] != 0 {
		if len(h) < 21+ch {
			return nil, info, errors.New("opus: bad header")
		}
		streams, coupled, mapping = int(h[19]), int(h[20]), h[21:21+ch]
	} else if ch > 2 {
		return nil, info, errors.New("opus: bad header")
	}
	info.Channels = ch
	if ch < 1 || ch > lim.MaxChannels || ch > 8 {
		return nil, info, errTooMany(ch)
	}
	d, err := opus.NewDecoder(ch, streams, coupled, mapping)
	if err != nil {
		return nil, info, err
	}
	defer d.Free()
	out := &audio.Buffer{SampleRate: opus.Rate, Channels: make([][]float32, ch)}
	pcm := make([]float32, 5760*ch)
	ps := &ogg.Packets{MaxPacket: maxOggPacket}
	n, decoded, first, end := 0, int64(0), int64(-1), int64(-1)
	for ; err == nil; p, err = r.Next() {
		if p.Serial != 0 && n > 0 && p.Flags&ogg.First != 0 {
			break // a chained second song
		}
		pkts, perr := ps.Add(p)
		if perr != nil {
			break
		}
		var here int64
		for _, k := range pkts {
			n++
			if n <= 2 {
				continue
			}
			if k.Lost {
				d.Decode(nil, pcm[:opusFrame*ch])
			}
			got, derr := d.Decode(k.Data, pcm)
			if derr != nil {
				continue
			}
			for i := range pcm[:got*ch] {
				pcm[i] *= float32(gain)
			}
			if e := appendInterleaved(out, pcm[:got*ch], lim); e != nil {
				return nil, info, e
			}
			decoded += int64(got)
			here += int64(got)
		}
		if p.Granule >= 0 && here > 0 {
			if first < 0 {
				first = max(0, p.Granule-here) // where the stream starts
				if p.Flags&ogg.Last != 0 {
					first = 0
				}
			}
			if p.Flags&ogg.Last != 0 {
				end = p.Granule - first
			}
		}
	}
	n2 := decoded
	if end >= 0 && end < n2 {
		n2 = end
	}
	if int64(skip) > n2 {
		skip = int(n2)
	}
	for c := range out.Channels {
		out.Channels[c] = out.Channels[c][skip:n2]
	}
	if out.Frames() == 0 {
		return nil, info, errors.New("opus: no audio could be read")
	}
	info.Frames = out.Frames()
	return out, info, nil
}

func decodeVorbis(r *ogg.Reader, p *ogg.Page, lim audio.Limits) (*audio.Buffer, audio.Info, error) {
	info := audio.Info{Container: "Ogg Vorbis", Format: "vorbis", Lossy: true}
	d := vorbis.NewDecoder()
	defer d.Free()
	var out *audio.Buffer
	var pcm []float32
	ps := &ogg.Packets{MaxPacket: maxOggPacket}
	serial := p.Serial
	n := 0
	var err error
	start, end := int64(-1), int64(-1)
	for ; err == nil; p, err = r.Next() {
		if p.Serial != serial {
			if p.Flags&ogg.First != 0 && n > 3 {
				break
			}
			continue
		}
		pkts, perr := ps.Add(p)
		if perr != nil {
			break
		}
		for _, k := range pkts {
			n++
			if n <= 3 {
				if err := d.Header(k.Data); err != nil {
					return nil, info, err
				}
				if n == 1 {
					info.Channels, info.SampleRate = d.Info()
					if info.Channels < 1 || info.Channels > lim.MaxChannels {
						return nil, info, errTooMany(info.Channels)
					}
					if info.SampleRate < 4000 || info.SampleRate > 384000 {
						return nil, info, fmt.Errorf("vorbis: unsupported sample rate %d", info.SampleRate)
					}
					out = &audio.Buffer{SampleRate: info.SampleRate, Channels: make([][]float32, info.Channels)}
					pcm = make([]float32, 8192*info.Channels)
				}
				continue
			}
			if d.Packet(k.Data) != nil {
				continue
			}
			for {
				got := d.Read(pcm)
				if got == 0 {
					break
				}
				if e := appendInterleaved(out, pcm[:got*info.Channels], lim); e != nil {
					return nil, info, e
				}
			}
		}
		if n > 3 && p.Granule >= 0 {
			if start < 0 && p.Flags&ogg.Last == 0 {
				start = p.Granule - int64(out.Frames())
			}
			if p.Flags&ogg.Last != 0 {
				end = p.Granule - max(0, start)
			}
		}
	}
	if out == nil || out.Frames() == 0 {
		return nil, info, errors.New("vorbis: no audio could be read")
	}
	from, to := int64(0), int64(out.Frames())
	if start < 0 && start > -8192 && end >= 0 {
		from = min(-start, to) // the encoder asked for the start to be trimmed
		if start == -1 {
			from = 0
		}
	}
	if end >= 0 {
		to = min(to, from+end)
	}
	for c := range out.Channels {
		out.Channels[c] = out.Channels[c][from:max(from, to)]
	}
	info.Frames = out.Frames()
	return out, info, nil
}

func decodeAIFF(data []byte, lim audio.Limits) (*audio.Buffer, audio.Info, error) {
	info := audio.Info{Container: "AIFF", Format: "pcm"}
	be := binary.BigEndian
	comp := "NONE"
	frames := 0
	found := false
	var snd []byte
	for at := 12; at+8 <= len(data); {
		id, n := string(data[at:at+4]), int(be.Uint32(data[at+4:]))
		at += 8
		body := data[at:min(len(data), at+n)]
		switch id {
		case "COMM":
			if len(body) < 18 {
				return nil, info, errors.New("aiff: bad header")
			}
			info.Channels, frames, info.BitDepth = int(be.Uint16(body)), int(be.Uint32(body[2:])), int(be.Uint16(body[6:]))
			info.SampleRate = int(math.Round(math.Min(1e9, fromExtended(body[8:18]))))
			if string(data[8:12]) == "AIFC" && len(body) >= 22 {
				comp = string(body[18:22])
			}
			found = true
		case "SSND":
			if len(body) >= 8 {
				snd = body[min(len(body), 8+int(be.Uint32(body))):]
			}
		}
		at += n + n%2
	}
	if !found || snd == nil {
		return nil, info, errors.New("aiff: missing audio or header chunk")
	}
	if info.Channels < 1 || info.Channels > lim.MaxChannels {
		return nil, info, errTooMany(info.Channels)
	}
	if info.SampleRate < 4000 || info.SampleRate > 384000 {
		return nil, info, fmt.Errorf("aiff: unsupported sample rate %d", info.SampleRate)
	}
	bps := (info.BitDepth + 7) / 8
	little := false
	switch comp {
	case "NONE", "twos", "in24", "in32":
	case "sowt":
		little = true
	case "fl32", "FL32":
		info.Float, info.Format, bps = true, "float", 4
	case "fl64", "FL64":
		info.Float, info.Format, bps = true, "float", 8
	default:
		return nil, info, fmt.Errorf("aiff: unsupported compression %q", comp)
	}
	if bps < 1 || bps > 4 && !info.Float {
		return nil, info, fmt.Errorf("aiff: unsupported bit depth %d", info.BitDepth)
	}
	step := bps * info.Channels
	n := min(frames, len(snd)/step)
	if n > lim.MaxFrames {
		return nil, info, errTooLong(lim)
	}
	out := audio.NewBuffer(info.SampleRate, info.Channels, n)
	for c, x := range out.Channels {
		for i := range x {
			b := snd[i*step+c*bps:][:bps]
			switch {
			case bps == 8:
				x[i] = finite(float32(math.Float64frombits(be.Uint64(b))))
			case info.Float:
				x[i] = finite(math.Float32frombits(be.Uint32(b)))
			default:
				var v uint32
				for k := range b {
					j := k
					if little {
						j = bps - 1 - k
					}
					v |= uint32(b[j]) << (24 - 8*k)
				}
				x[i] = float32(float64(int32(v)) / (1 << 31))
			}
		}
	}
	info.Frames = n
	return out, info, nil
}

func finite(v float32) float32 {
	if v != v || math.IsInf(float64(v), 0) {
		return 0
	}
	return v
}

// ffmpegDemuxers are the containers handed to ffmpeg. Playlist and script
// formats, which can point at other files, are left out.
const ffmpegDemuxers = "mov,mp4,m4a,3gp,3g2,mj2,aac,asf,matroska,webm,ape,wv,tta,caf,ac3,eac3,dts,amr,au,w64,mpc,mpc8,avi,ogg,mp3,flac,wav,aiff,flv,voc,shn"

// FFmpegPath returns an installed ffmpeg, or "".
func FFmpegPath() string {
	p, err := exec.LookPath("ffmpeg")
	if err != nil {
		return ""
	}
	return p
}

type capped struct {
	bytes.Buffer
	max int
}

func (c *capped) Write(b []byte) (int, error) {
	if c.Len()+len(b) > c.max {
		return 0, errors.New("too much output")
	}
	return c.Buffer.Write(b)
}

// decodeFFmpeg hands other formats (M4A, WMA, video soundtracks ...) to an
// installed ffmpeg. Fixed arguments, no shell; the file goes in on stdin and
// float WAV comes out on stdout.
func decodeFFmpeg(data []byte, name string, lim audio.Limits) (*audio.Buffer, audio.Info, error) {
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(name), "."))
	if ext == "" || len(ext) > 6 {
		ext = "this"
	}
	info := audio.Info{Container: ext, Format: "ffmpeg", Lossy: true}
	bin := FFmpegPath()
	if bin == "" {
		return nil, info, fmt.Errorf("reading %s files needs ffmpeg, which is not installed (sudo apt install ffmpeg)", ext)
	}
	// MP4 files need to seek, so stdin is an unlinked temporary file.
	f, err := os.CreateTemp("", "noisemachine-import-*")
	if err != nil {
		return nil, info, err
	}
	defer f.Close()
	os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		return nil, info, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, info, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-hide_banner", "-nostdin", "-loglevel", "error",
		"-protocol_whitelist", "file,fd,pipe", "-format_whitelist", ffmpegDemuxers, "-i", "file:/dev/stdin",
		"-map", "0:a:0", "-vn", "-sn", "-dn", "-c:a", "pcm_f32le", "-fs", strconv.Itoa(2<<30), "-f", "wav", "pipe:1")
	cmd.Stdin = f
	out := &capped{max: 2<<30 + 1<<20}
	msg := &capped{max: 1 << 16}
	cmd.Stdout, cmd.Stderr = out, msg
	if err := cmd.Run(); err != nil {
		line, _, _ := strings.Cut(strings.TrimSpace(msg.String()), "\n")
		if line == "" {
			line = err.Error()
		}
		return nil, info, fmt.Errorf("ffmpeg could not read this file: %s", line)
	}
	b, wi, err := audio.DecodeWAV(&out.Buffer, lim)
	if err != nil {
		return nil, info, err
	}
	wi.Container, wi.Format, wi.Lossy, wi.Float, wi.BitDepth = ext, "ffmpeg", true, false, 0
	return b, wi, nil
}
