// Package capture records and plays audio on the local machine through a
// fixed whitelist of system helpers (PulseAudio/PipeWire/ALSA tools, sox,
// afplay). Noise Machine never runs a shell: each helper is started directly
// with arguments it builds itself, and device names are validated.
//
// Supported helpers, in preference order:
//
//	capture:  parec (PulseAudio/PipeWire), pw-record, arecord (ALSA), rec (sox)
//	playback: paplay, pw-play, aplay, afplay (macOS), play (sox)
package capture

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/apv022/noisemachine/internal/audio"
)

// MaxSeconds bounds a single capture.
const MaxSeconds = 30 * 60

var deviceRe = regexp.MustCompile(`^[A-Za-z0-9_.:,@=+-]{1,200}$`)

// IO implements core.DeviceIO.
type IO struct{}

func look(name string) string {
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}

// Helpers reports which helpers are installed.
func Helpers() map[string]string {
	out := map[string]string{}
	for _, n := range []string{"parec", "pw-record", "arecord", "rec", "paplay", "pw-play", "aplay", "afplay", "play", "pactl"} {
		if p := look(n); p != "" {
			out[n] = p
		}
	}
	return out
}

// Device is one capture source.
type Device struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Helper  string `json:"helper"`
	Virtual bool   `json:"virtual"` // a monitor or null sink, not a microphone
}

// Devices lists capture sources and playback helpers.
func (IO) Devices() map[string]any {
	h := Helpers()
	var devs []Device
	notes := []string{}
	if h["pactl"] != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		out, err := exec.CommandContext(ctx, h["pactl"], "list", "short", "sources").Output()
		cancel()
		if err == nil {
			sc := bufio.NewScanner(bytes.NewReader(out))
			for sc.Scan() {
				f := strings.Fields(sc.Text())
				if len(f) >= 2 {
					virt := strings.Contains(f[1], ".monitor") || strings.Contains(f[1], "null")
					devs = append(devs, Device{ID: "pulse:" + f[1], Name: f[1], Helper: "parec", Virtual: virt})
				}
			}
		} else {
			notes = append(notes, "pactl is installed but no PulseAudio/PipeWire server answered")
		}
	}
	if h["arecord"] != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		out, _ := exec.CommandContext(ctx, h["arecord"], "-l").Output()
		cancel()
		re := regexp.MustCompile(`card (\d+): ([^ ]+).*device (\d+):`)
		for _, m := range re.FindAllStringSubmatch(string(out), -1) {
			devs = append(devs, Device{ID: "alsa:hw:" + m[1] + "," + m[3], Name: m[2], Helper: "arecord"})
		}
	}
	if len(devs) == 0 {
		notes = append(notes, "no capture device found; use `noisemachine record --stdin` with PCM/WAV, import a WAV, or record in the browser")
	}
	var players []string
	for _, n := range []string{"paplay", "pw-play", "aplay", "afplay", "play"} {
		if h[n] != "" {
			players = append(players, n)
		}
	}
	if len(players) == 0 {
		notes = append(notes, "no local playback helper found; headless previews are rendered to WAV but cannot be heard from the CLI")
	}
	return map[string]any{"os": runtime.GOOS, "capture": devs, "playbackHelpers": players, "helpers": h, "notes": notes,
		"stdin": "PCM s16le/f32le or WAV on stdin is always supported (record.capture --device stdin)"}
}

// Capture records seconds of audio from device ("default", "pulse:<source>",
// "alsa:hw:X,Y"). progress receives 0..1. Cancelling ctx stops early and
// returns what was captured.
func (IO) Capture(ctx context.Context, device string, seconds float64, rate, channels int, progress func(float64)) (*audio.Buffer, error) {
	if seconds <= 0 || seconds > MaxSeconds {
		return nil, fmt.Errorf("seconds must be between 0 and %d", MaxSeconds)
	}
	if rate < 8000 || rate > 192000 {
		return nil, fmt.Errorf("rate %d out of range", rate)
	}
	if channels < 1 || channels > 2 {
		return nil, errors.New("channels must be 1 or 2")
	}
	if device == "" {
		device = "default"
	}
	if !deviceRe.MatchString(device) {
		return nil, fmt.Errorf("invalid device name %q", device)
	}
	h := Helpers()
	var name string
	var args []string
	sr, ch := strconv.Itoa(rate), strconv.Itoa(channels)
	switch {
	case strings.HasPrefix(device, "pulse:") || (device == "default" && h["parec"] != ""):
		if h["parec"] == "" {
			return nil, errors.New("parec (pulseaudio-utils) is not installed")
		}
		name = h["parec"]
		args = []string{"--raw", "--format=s16le", "--rate=" + sr, "--channels=" + ch, "--latency-msec=20"}
		if d := strings.TrimPrefix(device, "pulse:"); d != "default" {
			args = append(args, "--device="+d)
		}
	case strings.HasPrefix(device, "alsa:") || (device == "default" && h["arecord"] != ""):
		if h["arecord"] == "" {
			return nil, errors.New("arecord (alsa-utils) is not installed")
		}
		name = h["arecord"]
		args = []string{"-q", "-t", "raw", "-f", "S16_LE", "-r", sr, "-c", ch}
		if d := strings.TrimPrefix(device, "alsa:"); d != "default" {
			args = append(args, "-D", d)
		}
	case device == "default" && h["pw-record"] != "":
		name = h["pw-record"]
		args = []string{"--format=s16", "--rate=" + sr, "--channels=" + ch, "-"}
	case device == "default" && h["rec"] != "":
		name = h["rec"]
		args = []string{"-q", "-t", "raw", "-e", "signed", "-b", "16", "-r", sr, "-c", ch, "-"}
	default:
		return nil, fmt.Errorf("no capture helper for device %q on %s; install pulseaudio-utils or alsa-utils (Linux) or sox, or pipe PCM/WAV on stdin", device, runtime.GOOS)
	}
	cctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(cctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("could not start %s: %w", name, err)
	}
	want := int(seconds*float64(rate)) * channels * 2
	data := make([]byte, 0, want)
	tmp := make([]byte, 8192)
	done := make(chan error, 1)
	go func() {
		for len(data) < want {
			n, err := stdout.Read(tmp)
			if n > 0 {
				m := n
				if len(data)+m > want {
					m = want - len(data)
				}
				data = append(data, tmp[:m]...)
				if progress != nil {
					progress(float64(len(data)) / float64(want))
				}
			}
			if err != nil {
				if err == io.EOF {
					err = nil
				}
				done <- err
				return
			}
		}
		done <- nil
	}()
	var rerr error
	select {
	case rerr = <-done:
	case <-ctx.Done():
	}
	cancel()
	cmd.Wait()
	if ctx.Err() == nil {
		// reader may still be running if we were cancelled; it exits when the pipe closes
	} else {
		<-done
	}
	if rerr != nil {
		return nil, rerr
	}
	if len(data) < channels*2*rate/100 {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = "no audio arrived"
		}
		return nil, fmt.Errorf("%s captured nothing: %s", strings.TrimPrefix(name, "/usr/bin/"), msg)
	}
	data = data[:len(data)/(channels*2)*(channels*2)]
	return audio.DecodePCM(bytes.NewReader(data), "s16le", rate, channels, audio.DefaultLimits)
}

// PlayFile plays a WAV through the first available helper and blocks until it
// finishes or ctx is cancelled.
func (IO) PlayFile(ctx context.Context, path string) (string, error) {
	h := Helpers()
	for _, n := range []string{"paplay", "pw-play", "aplay", "afplay", "play"} {
		p := h[n]
		if p == "" {
			continue
		}
		var args []string
		switch n {
		case "aplay":
			args = []string{"-q", path}
		case "play":
			args = []string{"-q", path}
		default:
			args = []string{path}
		}
		cmd := exec.CommandContext(ctx, p, args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		if ctx.Err() != nil {
			return n, nil
		}
		if err != nil {
			return n, fmt.Errorf("%s failed: %s", n, strings.TrimSpace(stderr.String()))
		}
		return n, nil
	}
	return "", errors.New("no playback helper (paplay, pw-play, aplay, afplay or sox play) is installed, so the preview was rendered but cannot be played from here")
}
