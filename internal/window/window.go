// Package window opens the loopback studio in an isolated Chromium app process.
package window

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var Unavailable = errors.New("no Chromium app window available")

func Run(ctx context.Context, url string) error {
	for _, exe := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable"} {
		path, err := exec.LookPath(exe)
		if err != nil {
			continue
		}
		dir, err := os.MkdirTemp("", "noisemachine-window-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		cmd := exec.CommandContext(ctx, path, "--no-first-run", "--no-default-browser-check", "--disable-background-networking", "--user-data-dir="+dir, "--app="+url)
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
		cmd.WaitDelay = 4 * time.Second
		err = cmd.Run()
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	return Unavailable
}

const icon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">
<rect width="64" height="64" rx="14" fill="#182036"/>
<path d="M10 32h7l5-16 9 34 8-40 6 31 4-9h5" fill="none" stroke="#72efcb" stroke-width="5" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`

// Install creates user-local launch files. Never replace existing files.
func Install(root, exe string) (string, error) {
	if !filepath.IsAbs(root) || !filepath.IsAbs(exe) || strings.ContainsAny(exe, "\n\r") {
		return "", errors.New("absolute paths required")
	}
	quoted := strings.NewReplacer("\\", "\\\\\\\\", "\"", "\\\\\"", "$", "\\\\$", "`", "\\\\`", "%", "%%").Replace(exe)
	desktop := "[Desktop Entry]\nType=Application\nName=Noise Machine\nExec=\"" + quoted + "\" desktop\nIcon=noisemachine\nTerminal=false\nCategories=AudioVideo;Audio;Music;\n"
	paths := []string{filepath.Join(root, "icons/hicolor/scalable/apps/noisemachine.svg"), filepath.Join(root, "applications/noisemachine.desktop")}
	var created []string
	for i, path := range paths {
		content := []string{icon, desktop}[i]
		err := os.MkdirAll(filepath.Dir(path), 0755)
		if err == nil {
			var f *os.File
			f, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
			if err == nil {
				created = append(created, path)
				_, err = f.WriteString(content)
				if closeErr := f.Close(); err == nil {
					err = closeErr
				}
			} else if errors.Is(err, os.ErrExist) {
				if b, readErr := os.ReadFile(path); readErr == nil && string(b) == content {
					continue
				}
			}
		}
		if err != nil {
			for _, p := range created {
				os.Remove(p)
			}
			return "", fmt.Errorf("cannot install %s: %w", path, err)
		}
	}
	return paths[1], nil
}
