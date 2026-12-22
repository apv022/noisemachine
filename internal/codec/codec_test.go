package codec

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
)

// song is a dense, music-like test signal.
func song(rate, ch int, sec float64) *audio.Buffer {
	r := rand.New(rand.NewSource(11))
	b := audio.NewBuffer(rate, ch, int(sec*float64(rate)))
	notes := []float64{110, 138.59, 164.81, 220, 277.18, 329.63}
	var lp [8]float64
	for i := range b.Channels[0] {
		t := float64(i) / float64(rate)
		beat := math.Mod(t, .5)
		kick := .5 * math.Sin(2*math.Pi*(50*beat+30*(1-math.Exp(-beat*30))/30)) * math.Exp(-beat*9)
		hat := r.NormFloat64() * .08 * math.Exp(-math.Mod(t, .125)*60)
		for c := range b.Channels {
			x := kick + hat*(1-.4*float64(c))
			for k, f := range notes {
				f *= 1 + .0007*float64(c)*float64(k%3)
				for h := 1.; h < 6; h++ {
					if f*h < float64(rate)*.45 {
						x += .05 / h * math.Sin(2*math.Pi*f*h*t+float64(k)+float64(c)*.3) * (.5 + .5*math.Exp(-math.Mod(t+float64(k)*.11, 1)*3))
					}
				}
			}
			lp[c] += .2 * (r.NormFloat64()*.02 - lp[c])
			b.Channels[c][i] = float32(math.Tanh(x + lp[c]))
		}
	}
	return b
}

func encode(t testing.TB, b *audio.Buffer, o Options) string {
	t.Helper()
	f, _ := FormatByName(o.Format)
	p := filepath.Join(t.TempDir(), "x"+f.Ext)
	w, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if o.Frames == 0 {
		o.Frames = int64(b.Frames())
	}
	e, err := NewEncoder(w, b.SampleRate, len(b.Channels), o)
	if err != nil {
		t.Fatalf("%s: %v", o.Format, err)
	}
	r := rand.New(rand.NewSource(3))
	view := make([][]float32, len(b.Channels))
	for i := 0; i < b.Frames(); {
		n := min(b.Frames()-i, 1+r.Intn(9000))
		for c := range view {
			view[c] = b.Channels[c][i : i+n]
		}
		if err := e.Write(view); err != nil {
			t.Fatal(err)
		}
		i += n
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func tool(t testing.TB, name string, args ...string) []byte {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s is not installed", name)
	}
	var out, msg bytes.Buffer
	cmd := exec.Command(p, args...)
	cmd.Stdout, cmd.Stderr = &out, &msg
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, msg.String())
	}
	return out.Bytes()
}

func size(p string) int64 { st, _ := os.Stat(p); return st.Size() }

func decode(t testing.TB, p string) (*audio.Buffer, audio.Info) {
	t.Helper()
	b, info, err := audio.DecodePath(p)
	if err != nil {
		t.Fatalf("%s: %v", filepath.Base(p), err)
	}
	return b, info
}

// quantised returns what an exact round trip should give.
func quantised(b *audio.Buffer, bits int) *audio.Buffer {
	out := audio.NewBuffer(b.SampleRate, len(b.Channels), b.Frames())
	full := math.Exp2(float64(bits - 1))
	for c := range out.Channels {
		for i, v := range b.Channels[c] {
			out.Channels[c][i] = float32(math.Min(full-1, math.RoundToEven(float64(v)*full)) / full)
		}
	}
	return out
}

func same(t testing.TB, what string, got, want *audio.Buffer) {
	t.Helper()
	if got.SampleRate != want.SampleRate || len(got.Channels) != len(want.Channels) || got.Frames() != want.Frames() {
		t.Fatalf("%s: got %d Hz %d ch %d frames, want %d Hz %d ch %d frames", what, got.SampleRate, len(got.Channels), got.Frames(), want.SampleRate, len(want.Channels), want.Frames())
	}
	for c := range want.Channels {
		for i, v := range want.Channels[c] {
			if got.Channels[c][i] != v {
				t.Fatalf("%s: channel %d sample %d is %v, want %v", what, c, i, got.Channels[c][i], v)
			}
		}
	}
}

func TestLosslessRoundTrip(t *testing.T) {
	for _, f := range []string{"wav", "aiff", "flac"} {
		for _, rate := range []int{44100, 48000, 96000, 11025, 47999} {
			for _, ch := range []int{1, 2, 6} {
				for _, bits := range []int{16, 24, 32} {
					if f == "flac" && bits == 32 {
						continue
					}
					src := song(rate, ch, .31)
					p := encode(t, src, Options{Format: f, Bits: bits, Dither: "none", Level: 5})
					want := src
					if bits < 32 {
						want = quantised(src, bits)
					}
					got, info := decode(t, p)
					name := fmt.Sprintf("%s %d Hz %d ch %d-bit", f, rate, ch, bits)
					same(t, name, got, want)
					if info.BitDepth != bits {
						t.Errorf("%s: read back as %d-bit", name, info.BitDepth)
					}
				}
			}
		}
	}
}

// ffPCM decodes with ffmpeg to float samples.
func ffPCM(t testing.TB, p string, rate, ch int) *audio.Buffer {
	raw := tool(t, "ffmpeg", "-v", "error", "-i", p, "-f", "f32le", "-c:a", "pcm_f32le", "-")
	b, err := audio.DecodePCM(bytes.NewReader(raw), "f32le", rate, ch, audio.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLosslessWithOtherTools(t *testing.T) {
	src := song(48000, 2, 2)
	for _, f := range []string{"wav", "aiff", "flac"} {
		for _, bits := range []int{16, 24, 32} {
			if f == "flac" && bits == 32 {
				continue
			}
			p := encode(t, src, Options{Format: f, Bits: bits, Dither: "none", Level: 8})
			want := src
			if bits < 32 {
				want = quantised(src, bits)
			}
			same(t, fmt.Sprintf("ffmpeg reading %s %d", f, bits), ffPCM(t, p, 48000, 2), want)
			if info := string(tool(t, "ffprobe", "-v", "error", "-show_entries", "stream=sample_rate,channels", "-of", "csv=p=0", p)); strings.TrimSpace(info) != "48000,2" {
				t.Errorf("ffprobe: %q", info)
			}
			if f != "flac" {
				tool(t, "sox", p, "-n", "stat")
			}
		}
	}
}

func TestFLACAgainstReference(t *testing.T) {
	src := song(44100, 2, 20)
	for _, bits := range []int{16, 24} {
		wav := encode(t, src, Options{Format: "wav", Bits: bits, Dither: "tpdf"})
		plain, _ := decode(t, wav)
		ref := filepath.Join(t.TempDir(), "ref.flac")
		tool(t, "flac", "-s", "-5", "-f", "-o", ref, wav)
		for _, level := range []int{0, 3, 5, 8} {
			p := encode(t, plain, Options{Format: "flac", Bits: bits, Dither: "none", Level: level})
			tool(t, "flac", "-s", "-t", p) // checks CRCs and the MD5
			back := filepath.Join(t.TempDir(), "b.wav")
			tool(t, "flac", "-s", "-d", "-f", "-o", back, p)
			got, _ := decode(t, back)
			same(t, "flac -d", got, plain)
			ratio := float64(size(p)) / float64(size(ref))
			t.Logf("%d-bit level %d: %d bytes, %.2f%% of flac -5", bits, level, size(p), ratio*100)
			if level == 5 && ratio > 1.02 {
				t.Errorf("%d-bit: %.1f%% larger than flac -5", bits, ratio*100-100)
			}
		}
		// And their file through our decoder.
		got, _ := decode(t, ref)
		same(t, "our decoder on flac -5", got, plain)
		best := filepath.Join(t.TempDir(), "best.flac")
		tool(t, "flac", "-s", "-8", "-e", "-p", "-f", "-o", best, wav)
		got, _ = decode(t, best)
		same(t, "our decoder on flac -8ep", got, plain)
	}
}

func TestFLACEdgeCases(t *testing.T) {
	sig := map[string]*audio.Buffer{"silence": audio.NewBuffer(44100, 2, 10000), "one sample": song(44100, 2, 1.0/44100), "short": song(44100, 1, .003), "exact block": song(4096, 2, 1)}
	loud := audio.NewBuffer(48000, 2, 9000)
	r := rand.New(rand.NewSource(1))
	for i := range loud.Channels[0] {
		loud.Channels[0][i] = float32(1 - 2*(i&1))
		loud.Channels[1][i] = float32(2*(i&1) - 1)
		if i > 5000 {
			loud.Channels[0][i], loud.Channels[1][i] = r.Float32()*2-1, r.Float32()*2-1
		}
	}
	sig["full scale"] = loud
	pad := quantised(song(44100, 2, .5), 16) // 16-bit audio in a 24-bit file has unused low bits
	sig["padded"] = pad
	for name, b := range sig {
		for _, bits := range []int{16, 24} {
			for level := 0; level <= 8; level++ {
				p := encode(t, b, Options{Format: "flac", Bits: bits, Dither: "none", Level: level})
				got, _ := decode(t, p)
				same(t, name, got, quantised(b, bits))
				if _, err := exec.LookPath("flac"); err == nil {
					tool(t, "flac", "-s", "-t", p)
				}
			}
		}
	}
	a := size(encode(t, pad, Options{Format: "flac", Bits: 16, Dither: "none", Level: 5}))
	b := size(encode(t, pad, Options{Format: "flac", Bits: 24, Dither: "none", Level: 5}))
	if float64(b) > float64(a)*1.03 {
		t.Errorf("unused bits are not removed: %d bytes at 24-bit, %d at 16-bit", b, a)
	}
}

// snr aligns got to want within a few samples and returns the match in dB.
func snr(got, want *audio.Buffer) (db float64, shift int) {
	db = -200
	n := min(got.Frames(), want.Frames())
	for d := -60; d <= 60; d++ {
		var e, s float64
		for i := n / 4; i < n*3/4; i += 5 {
			w, g := float64(want.Channels[0][i]), float64(got.Channels[0][i+d])
			s += w * w
			e += (w - g) * (w - g)
		}
		if r := 10 * math.Log10(s/(e+1e-20)); r > db {
			db, shift = r, d
		}
	}
	return
}

func TestLossyFormats(t *testing.T) {
	cases := []struct {
		o    Options
		rate int
		db   float64
		kbps [2]float64
	}{
		{Options{Format: "mp3", Mode: "cbr", Bitrate: 320}, 44100, 20, [2]float64{318, 324}},
		{Options{Format: "mp3", Mode: "cbr", Bitrate: 128}, 48000, 12, [2]float64{127, 131}},
		{Options{Format: "mp3", Mode: "vbr", Quality: 0}, 44100, 18, [2]float64{120, 325}},
		{Options{Format: "mp3", Mode: "vbr", Quality: 9}, 44100, 3, [2]float64{30, 120}},
		{Options{Format: "mp3", Mode: "abr", Bitrate: 192}, 44100, 14, [2]float64{140, 230}},
		{Options{Format: "mp3", Mode: "cbr", Bitrate: 64}, 22050, 10, [2]float64{62, 67}},
		{Options{Format: "ogg", Quality: 6}, 44100, 14, [2]float64{90, 320}},
		{Options{Format: "ogg", Quality: 10}, 96000, 20, [2]float64{150, 900}},
		{Options{Format: "ogg", Mode: "abr", Bitrate: 160}, 48000, 12, [2]float64{90, 230}},
		{Options{Format: "opus", Bitrate: 160}, 48000, 10, [2]float64{110, 230}},
		{Options{Format: "opus", Bitrate: 256, Mode: "cbr"}, 48000, 12, [2]float64{250, 264}},
	}
	for _, c := range cases {
		for _, ch := range []int{1, 2} {
			src := song(c.rate, ch, 6.0137)
			p := encode(t, src, c.o)
			o, _ := c.o.Check()
			name := fmt.Sprintf("%s %d Hz %d ch", o.Describe(), c.rate, ch)
			got, info := decode(t, p)
			// Gapless: the length is exact and nothing is shifted.
			if got.Frames() != src.Frames() || got.SampleRate != src.SampleRate || !info.Lossy {
				t.Errorf("%s: %d frames at %d Hz, want %d", name, got.Frames(), got.SampleRate, src.Frames())
				continue
			}
			db, shift := snr(got, src)
			kbps := float64(size(p)) * 8 / src.Duration() / 1000
			t.Logf("%-32s %6.1f kbit/s, match %.1f dB, shift %d", name, kbps, db, shift)
			if shift != 0 || db < c.db {
				t.Errorf("%s: match %.1f dB with a shift of %d", name, db, shift)
			}
			if ch == 2 && (kbps < c.kbps[0] || kbps > c.kbps[1]) {
				t.Errorf("%s: %.0f kbit/s", name, kbps)
			}
			if _, err := exec.LookPath("ffmpeg"); err != nil {
				continue
			}
			ff := ffPCM(t, p, c.rate, ch)
			if d := ff.Frames() - src.Frames(); d < 0 || d > 1200 {
				t.Errorf("%s: ffmpeg reads %d frames, want %d", name, ff.Frames(), src.Frames())
			}
			db, shift = snr(ff, got)
			if shift != 0 || db < 50 {
				t.Errorf("%s: our decoder and ffmpeg agree only to %.1f dB, shift %d", name, db, shift)
			}
		}
	}
}

func TestReferenceDecoders(t *testing.T) {
	src := song(48000, 2, 3)
	dir := t.TempDir()
	out := filepath.Join(dir, "o.wav")
	check := func(name string) {
		got, _ := decode(t, out)
		if got.Frames() != src.Frames() {
			t.Errorf("%s: %d frames, want %d", name, got.Frames(), src.Frames())
		}
		if db, shift := snr(got, src); db < 10 || shift != 0 {
			t.Errorf("%s: match %.1f dB, shift %d", name, db, shift)
		}
	}
	tool(t, "opusdec", "--quiet", encode(t, src, Options{Format: "opus"}), out)
	check("opusdec")
	tool(t, "oggdec", "-Q", "-o", out, encode(t, src, Options{Format: "ogg", Quality: 7}))
	check("oggdec")
	tool(t, "lame", "--quiet", "--decode", encode(t, src, Options{Format: "mp3", Mode: "vbr", Quality: 2}), out)
	check("lame --decode")
	info := string(tool(t, "ffprobe", "-v", "error", "-show_entries", "stream_tags=encoder", "-of", "csv=p=0", encode(t, src, Options{Format: "mp3"})))
	if !strings.Contains(info, "LAME3.100") {
		t.Errorf("no LAME header: %q", info)
	}
}

func TestReadsOtherEncoders(t *testing.T) {
	src := song(44100, 2, 3)
	wav := encode(t, src, Options{Format: "wav", Bits: 16})
	dir := t.TempDir()
	p := func(n string) string { return filepath.Join(dir, n) }
	tool(t, "oggenc", "-Q", "-q", "6", "-o", p("a.ogg"), wav)
	tool(t, "lame", "--quiet", "-V2", wav, p("a.mp3"))
	tool(t, "sox", wav, p("a.aiff"))
	tool(t, "ffmpeg", "-v", "error", "-i", wav, "-c:a", "aac", "-b:a", "192k", p("a.m4a"))
	tool(t, "ffmpeg", "-v", "error", "-i", wav, "-c:a", "wavpack", p("a.wv"))
	for _, f := range []string{"a.ogg", "a.mp3", "a.aiff", "a.m4a", "a.wv"} {
		got, info := decode(t, p(f))
		db, shift := snr(got, src)
		t.Logf("%s: %+v, match %.1f dB", f, info, db)
		if db < 10 || shift != 0 || got.SampleRate != 44100 || (f != "a.m4a" && got.Frames() != src.Frames()) {
			t.Errorf("%s: match %.1f dB, shift %d, %d frames of %d", f, db, shift, got.Frames(), src.Frames())
		}
	}
	wav48 := encode(t, song(48000, 2, 3), Options{Format: "wav", Bits: 16})
	tool(t, "opusenc", "--quiet", wav48, p("a.opus"))
	got, _ := decode(t, p("a.opus"))
	if db, shift := snr(got, song(48000, 2, 3)); db < 8 || shift != 0 || got.Frames() != 144000 {
		t.Errorf("opusenc file: match %.1f dB, shift %d, %d frames", db, shift, got.Frames())
	}
}

func TestMissingFFmpegMessage(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, _, err := audio.Decode([]byte("not audio at all, really"), "song.m4a", audio.DefaultLimits)
	if err == nil || !strings.Contains(err.Error(), "ffmpeg") || !strings.Contains(err.Error(), "M4A") {
		t.Errorf("unhelpful error: %v", err)
	}
}

// sparse pretends to be a huge file.
type sparse struct {
	head []byte
	pos  int64
	size int64
}

func (s *sparse) Write(b []byte) (int, error) {
	if s.pos < 1<<16 {
		for i, x := range b {
			if at := s.pos + int64(i); at < 1<<16 {
				s.head[at] = x
			}
		}
	}
	s.pos += int64(len(b))
	s.size = max(s.size, s.pos)
	return len(b), nil
}

func (s *sparse) Seek(o int64, w int) (int64, error) {
	if w == io.SeekStart {
		s.pos = o
	}
	return s.pos, nil
}

func TestRF64(t *testing.T) {
	if testing.Short() {
		t.Skip("writes 4.5 GB of samples")
	}
	s := &sparse{head: make([]byte, 1<<16)}
	const block = 1 << 20
	want := int64(1<<32/8 + 3*block)
	e, err := NewEncoder(s, 192000, 2, Options{Format: "wav", Bits: 32, Frames: want})
	if err != nil {
		t.Fatal(err)
	}
	z := [][]float32{make([]float32, block), make([]float32, block)}
	for n := int64(0); n < want; n += block {
		if err := e.Write(z); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	h := s.head
	le := binary.LittleEndian
	if string(h[:4]) != "RF64" || le.Uint32(h[4:]) != 0xffffffff || string(h[12:16]) != "ds64" {
		t.Fatalf("header %q", h[:16])
	}
	if got := int64(le.Uint64(h[20:])); got != s.size-8 {
		t.Errorf("riff size %d, want %d", got, s.size-8)
	}
	if got := int64(le.Uint64(h[28:])); got != want*8 {
		t.Errorf("data size %d, want %d", got, want*8)
	}
	at := bytes.Index(h, []byte("data"))
	if int64(at)+8+want*8 != s.size || le.Uint32(h[at+4:]) != 0xffffffff {
		t.Errorf("data chunk at %d does not reach the end", at)
	}
	// A reader takes the size from ds64: check with a cut-down file.
	small := append([]byte{}, h[:at+8]...)
	le.PutUint64(small[28:], 80)
	b, _, err := audio.Decode(append(small, make([]byte, 800)...), "x.wav", audio.DefaultLimits)
	if err != nil || b.Frames() != 10 {
		t.Errorf("RF64 read: %v, %d frames", err, b.Frames())
	}
}

func TestUnknownLengthFLACAndWAV(t *testing.T) {
	src := song(44100, 2, 1.3)
	for _, f := range []string{"wav", "flac"} {
		p := encode(t, src, Options{Format: f, Bits: 24, Dither: "none", Frames: -1})
		got, _ := decode(t, p)
		same(t, f, got, quantised(src, 24))
	}
}

func TestDamagedFiles(t *testing.T) {
	src := song(44100, 2, .7)
	src48 := song(48000, 2, .7)
	lim := audio.Limits{MaxFrames: 1 << 20, MaxChannels: 8}
	r := rand.New(rand.NewSource(5))
	for _, o := range []Options{{Format: "wav", Bits: 24}, {Format: "aiff", Bits: 16}, {Format: "flac", Bits: 16, Level: 5}, {Format: "mp3", Mode: "vbr", Quality: 4}, {Format: "opus"}, {Format: "ogg", Quality: 4}} {
		s := src
		if o.Format == "opus" {
			s = src48
		}
		good, _ := os.ReadFile(encode(t, s, o))
		var df audio.FileFormat
		switch o.Format {
		case "wav":
			df.Decode = func(b []byte, _ string, l audio.Limits) (*audio.Buffer, audio.Info, error) {
				return audio.DecodeWAV(bytes.NewReader(b), l)
			}
		case "aiff":
			df.Decode = named(decodeAIFF)
		case "flac":
			df.Decode = named(decodeFLAC)
		case "mp3":
			df.Decode = named(decodeMP3)
		default:
			df.Decode = named(decodeOgg)
		}
		rounds := 400
		if testing.Short() {
			rounds = 60
		}
		for k := 0; k < rounds; k++ {
			b := append([]byte{}, good...)
			switch k % 4 {
			case 0:
				b = b[:r.Intn(len(b))]
			case 1: // scattered damage
				for j := 0; j < 1+r.Intn(30); j++ {
					b[r.Intn(len(b))] ^= byte(1 << r.Intn(8))
				}
			case 2: // damage in the header
				for j := 0; j < 1+r.Intn(8); j++ {
					b[r.Intn(min(len(b), 400))] = byte(r.Intn(256))
				}
			case 3: // a hole
				a := r.Intn(len(b))
				b = append(b[:a], b[a+r.Intn(len(b)-a):]...)
			}
			got, _, err := df.Decode(b, "x", lim)
			if err == nil {
				if got.Frames() > lim.MaxFrames || len(got.Channels) > lim.MaxChannels {
					t.Fatalf("%s: limits ignored", o.Format)
				}
				for _, ch := range got.Channels {
					for _, v := range ch {
						if v != v || math.IsInf(float64(v), 0) {
							t.Fatalf("%s: bad sample", o.Format)
						}
					}
				}
			}
			if o.Format == "ogg" || o.Format == "opus" { // past the page checksums
				fixOgg(b)
				df.Decode(b, "x", lim)
			}
		}
		if o.Format == "flac" { // one bad frame costs only that frame
			b := append([]byte{}, good...)
			b[len(b)/2] ^= 0xff
			got, _, err := df.Decode(b, "x", lim)
			if err != nil || got.Frames() != s.Frames() {
				t.Errorf("damaged FLAC: %v", err)
			}
		}
	}
}

// fixOgg repairs page checksums so the damage reaches the decoders.
func fixOgg(b []byte) {
	for i := 0; i+27 < len(b); i++ {
		if string(b[i:i+4]) != "OggS" {
			continue
		}
		n := int(b[i+26])
		if i+27+n > len(b) {
			return
		}
		size := 27 + n
		for _, l := range b[i+27 : i+27+n] {
			size += int(l)
		}
		if i+size > len(b) {
			continue
		}
		copy(b[i+22:], []byte{0, 0, 0, 0})
		var c uint32
		for _, x := range b[i : i+size] {
			c ^= uint32(x) << 24
			for k := 0; k < 8; k++ {
				if c&0x80000000 != 0 {
					c = c<<1 ^ 0x04c11db7
				} else {
					c <<= 1
				}
			}
		}
		binary.LittleEndian.PutUint32(b[i+22:], c)
	}
}

func FuzzDecode(f *testing.F) {
	for _, o := range []Options{{Format: "wav", Bits: 16}, {Format: "aiff", Bits: 24}, {Format: "flac", Bits: 16}, {Format: "mp3"}, {Format: "ogg"}} {
		b, _ := os.ReadFile(encode(f, song(44100, 2, .1), o))
		f.Add(b)
	}
	audio.Fallback = nil
	f.Fuzz(func(t *testing.T, b []byte) {
		audio.Decode(b, "x", audio.Limits{MaxFrames: 1 << 20, MaxChannels: 8})
	})
}

func BenchmarkEncode(b *testing.B) {
	src := song(48000, 2, 10)
	for _, o := range []Options{{Format: "flac", Bits: 24, Level: 5}, {Format: "flac", Bits: 24, Level: 8}, {Format: "mp3", Mode: "cbr", Bitrate: 320}, {Format: "opus"}, {Format: "ogg", Quality: 7}, {Format: "wav", Bits: 16, Dither: "shaped"}} {
		c, _ := o.Check()
		b.Run(c.Describe(), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				encode(b, src, o)
			}
			b.ReportMetric(10*float64(b.N)/b.Elapsed().Seconds(), "x-realtime")
		})
	}
}
