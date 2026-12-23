package cli

import (
	"context"
	"fmt"
	"github.com/apv022/noisemachine/internal/window"
	"os"
	"path/filepath"
	"strings"
)

func (g *globals) waitUI(ctx context.Context, url string, open bool) int {
	if g.desktop {
		err := window.Run(ctx, url)
		if err == nil {
			return ExitOK
		}
		if err != window.Unavailable {
			fmt.Fprintln(g.stderr, "app window failed:", err, "Try noisemachine serve")
			return ExitFail
		}
		fmt.Fprintln(g.stderr, "Using default browser. Stop the server with Ctrl-C.")
	}
	if open {
		openBrowser(url)
	}
	<-ctx.Done()
	return ExitOK
}
func (g *globals) install() int {
	root := os.Getenv("XDG_DATA_HOME")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintln(g.stderr, err)
			return ExitFail
		}
		root = filepath.Join(home, ".local/share")
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(g.stderr, err)
		return ExitFail
	}
	path, err := window.Install(root, exe)
	if err != nil {
		fmt.Fprintln(g.stderr, err)
		return ExitFail
	}
	if g.json {
		return g.printJSON(map[string]string{"entry": path, "executable": exe})
	}
	fmt.Fprintln(g.stdout, path)
	return ExitOK
}
func (g *globals) doctor() int {
	report := map[string]string{"audio": "No device opened. Run audio status against a live project to inspect dropouts.", "realtime": "If the realtime limit is zero, check the distribution audio group limits before low latency playback."}
	for key, path := range map[string]string{"limits": "/proc/self/limits", "governor": "/sys/devices/system/cpu/cpu0/cpufreq/scaling_governor"} {
		data, err := os.ReadFile(path)
		if err != nil {
			report[key] = "unavailable"
			continue
		}
		report[key] = strings.TrimSpace(string(data))
	}
	for _, name := range []string{"PIPEWIRE_LATENCY", "PIPEWIRE_QUANTUM", "PULSE_LATENCY_MSEC"} {
		v := os.Getenv(name)
		if v == "" {
			v = "unset"
		}
		report[name] = v
	}
	for _, name := range []string{"chromium", "google-chrome", "pw-cli", "pactl", "parec"} {
		path, err := lookPath(name)
		if err != nil {
			path = "not on PATH"
		}
		report[name] = path
	}
	if g.json {
		return g.printJSON(report)
	}
	for _, key := range []string{"limits", "governor", "realtime", "audio", "PIPEWIRE_LATENCY", "PIPEWIRE_QUANTUM", "PULSE_LATENCY_MSEC", "chromium", "google-chrome", "pw-cli", "pactl", "parec"} {
		fmt.Fprintf(g.stdout, "%s  %s\n", key, report[key])
	}
	return ExitOK
}
